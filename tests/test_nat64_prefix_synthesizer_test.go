package task

import (
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-net-10"
)

func newSynth(maxPrefixes, maxCache, maxPerPrefix int) *impl.Nat64PrefixSynthesizer {
	return impl.NewNat64PrefixSynthesizer(impl.SynthConfig{
		MaxPrefixes:           maxPrefixes,
		MaxCacheEntries:       maxCache,
		MaxSynthesesPerPrefix: maxPerPrefix,
	})
}

func prefixSpec(id, cidr string, preferred, valid uint64) impl.PrefixSpec {
	return impl.PrefixSpec{
		PrefixID:      id,
		Prefix:        netip.MustParsePrefix(cidr),
		PreferredSecs: preferred,
		ValidSecs:     valid,
	}
}

func mustAddPrefix(t *testing.T, s *impl.Nat64PrefixSynthesizer, id, cidr string, preferred, valid uint64) {
	t.Helper()
	if err := s.AddPrefix(prefixSpec(id, cidr, preferred, valid)); err != nil {
		t.Fatalf("AddPrefix(%s, %s) failed: %v", id, cidr, err)
	}
}

func TestAddPrefixValidation(t *testing.T) {
	s := newSynth(8, 8, 8)
	cases := []struct {
		name string
		spec impl.PrefixSpec
		want error
	}{
		{"blank identifier", impl.PrefixSpec{PrefixID: " ", Prefix: netip.MustParsePrefix("64:ff9b::/96"), PreferredSecs: 100, ValidSecs: 200}, impl.ErrInvalidPrefix},
		{"ipv4 prefix", impl.PrefixSpec{PrefixID: "p1", Prefix: netip.MustParsePrefix("192.0.2.0/24"), PreferredSecs: 100, ValidSecs: 200}, impl.ErrInvalidPrefix},
		{"unaligned length", impl.PrefixSpec{PrefixID: "p1", Prefix: netip.MustParsePrefix("64:ff9b::/95"), PreferredSecs: 100, ValidSecs: 200}, impl.ErrInvalidPrefix},
		{"host bits set", impl.PrefixSpec{PrefixID: "p1", Prefix: netip.MustParsePrefix("64:ff9b::1/96"), PreferredSecs: 100, ValidSecs: 200}, impl.ErrInvalidPrefix},
		{"zero valid lifetime", impl.PrefixSpec{PrefixID: "p1", Prefix: netip.MustParsePrefix("64:ff9b::/96"), PreferredSecs: 0, ValidSecs: 0}, impl.ErrInvalidLifetime},
		{"preferred above valid", impl.PrefixSpec{PrefixID: "p1", Prefix: netip.MustParsePrefix("64:ff9b::/96"), PreferredSecs: 300, ValidSecs: 200}, impl.ErrInvalidLifetime},
	}
	for _, tc := range cases {
		if err := s.AddPrefix(tc.spec); !errors.Is(err, tc.want) {
			t.Fatalf("%s error = %v, want %v", tc.name, err, tc.want)
		}
	}
	if stats := s.Stats(); stats.Prefixes != 0 || stats.Active != 0 {
		t.Fatalf("stats after rejected registrations = %+v, want an empty prefix set", stats)
	}
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	rec, ok := s.Prefix("p1")
	if !ok || rec.Generation != 1 || rec.Order != 0 || rec.State != impl.PrefixActive {
		t.Fatalf("registered prefix = %+v/%v, want active generation 1 order 0", rec, ok)
	}
	if stats := s.Stats(); stats.Prefixes != 1 || stats.Active != 1 {
		t.Fatalf("stats = %+v, want one active prefix", stats)
	}
}

func TestAddPrefixDuplicateAndBudget(t *testing.T) {
	s := newSynth(2, 0, 0)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	if err := s.AddPrefix(prefixSpec("p1", "64:ff9b::/96", 100, 200)); !errors.Is(err, impl.ErrPrefixExists) {
		t.Fatalf("duplicate error = %v, want ErrPrefixExists", err)
	}
	mustAddPrefix(t, s, "p2", "2001:db8:64::/96", 100, 200)
	if err := s.AddPrefix(prefixSpec("p3", "2001:db8:65::/96", 100, 200)); !errors.Is(err, impl.ErrPrefixBudget) {
		t.Fatalf("third prefix error = %v, want ErrPrefixBudget", err)
	}
	if stats := s.Stats(); stats.Prefixes != 2 {
		t.Fatalf("prefixes = %d, want 2", stats.Prefixes)
	}
	unlimited := newSynth(0, 0, 0)
	for i := 0; i < 4; i++ {
		mustAddPrefix(t, unlimited, fmt.Sprintf("p%d", i), fmt.Sprintf("2001:db8:%d::/96", i), 100, 200)
	}
	if stats := unlimited.Stats(); stats.Prefixes != 4 {
		t.Fatalf("unlimited prefixes = %d, want 4", stats.Prefixes)
	}
}

func TestRefreshPrefixLifetimeAndGeneration(t *testing.T) {
	s := newSynth(0, 0, 0)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	if err := s.RefreshPrefix(prefixSpec("p1", "2001:db8::/96", 300, 400)); !errors.Is(err, impl.ErrPrefixImmutable) {
		t.Fatalf("changed bytes error = %v, want ErrPrefixImmutable", err)
	}
	if err := s.RefreshPrefix(prefixSpec("missing", "64:ff9b::/96", 300, 400)); !errors.Is(err, impl.ErrPrefixNotFound) {
		t.Fatalf("unknown prefix error = %v, want ErrPrefixNotFound", err)
	}
	if err := s.RefreshPrefix(prefixSpec("p1", "64:ff9b::/96", 500, 400)); !errors.Is(err, impl.ErrInvalidLifetime) {
		t.Fatalf("invalid lifetime error = %v, want ErrInvalidLifetime", err)
	}
	before, _ := s.Prefix("p1")
	if err := s.RefreshPrefix(prefixSpec("p1", "64:ff9b::/96", 300, 400)); err != nil {
		t.Fatalf("RefreshPrefix failed: %v", err)
	}
	after, ok := s.Prefix("p1")
	if !ok {
		t.Fatal("refreshed prefix disappeared")
	}
	if after.Generation != before.Generation+1 {
		t.Fatalf("generation = %d, want %d", after.Generation, before.Generation+1)
	}
	if after.PreferredSecs != 300 || after.ValidSecs != 400 {
		t.Fatalf("lifetimes = %d/%d, want 300/400", after.PreferredSecs, after.ValidSecs)
	}
	if after.LeaseStart != s.Clock() {
		t.Fatalf("lease start = %d, want clock %d", after.LeaseStart, s.Clock())
	}
	if after.Prefix != before.Prefix || after.Order != before.Order {
		t.Fatalf("refresh changed bytes or order: before=%+v after=%+v", before, after)
	}
}

func TestSelectPrefixLongestMatch(t *testing.T) {
	s := newSynth(0, 0, 0)
	mustAddPrefix(t, s, "p64", "2001:db8:1:2::/64", 1000, 2000)
	mustAddPrefix(t, s, "p96", "64:ff9b::/96", 1000, 2000)
	selected, err := s.SelectPrefix()
	if err != nil {
		t.Fatalf("SelectPrefix failed: %v", err)
	}
	if selected.PrefixID != "p96" {
		t.Fatalf("selected %s, want the longest prefix p96", selected.PrefixID)
	}
	if err := s.RemovePrefix("p96"); err != nil {
		t.Fatalf("RemovePrefix failed: %v", err)
	}
	res, err := s.Synthesize(impl.DnsRecord{Name: "host.example", A: []string{"192.0.2.33"}})
	if err != nil {
		t.Fatalf("Synthesize under /64 failed: %v", err)
	}
	if res.PrefixID != "p64" || res.Prefix != "2001:db8:1:2::/64" {
		t.Fatalf("result = %+v, want the /64 prefix", res)
	}
	if len(res.AAAA) != 1 || res.AAAA[0] != "2001:db8:1:2::c000:221" {
		t.Fatalf("AAAA = %v, want [2001:db8:1:2::c000:221]", res.AAAA)
	}
}

func TestSelectPrefixSameLengthRegistrationOrder(t *testing.T) {
	s := newSynth(0, 0, 0)
	mustAddPrefix(t, s, "late", "2001:db8:200::/96", 1000, 2000)
	mustAddPrefix(t, s, "primary", "2001:db8:100::/96", 1000, 2000)
	for i := 0; i < 3; i++ {
		if err := s.RefreshPrefix(prefixSpec("primary", "2001:db8:100::/96", 1000, 2000)); err != nil {
			t.Fatalf("RefreshPrefix failed: %v", err)
		}
	}
	selected, err := s.SelectPrefix()
	if err != nil {
		t.Fatalf("SelectPrefix failed: %v", err)
	}
	if selected.PrefixID != "late" {
		t.Fatalf("selected %s, want the earlier registered prefix", selected.PrefixID)
	}
	if err := s.RemovePrefix("late"); err != nil {
		t.Fatalf("RemovePrefix failed: %v", err)
	}
	res, err := s.Synthesize(impl.DnsRecord{Name: "host.example", A: []string{"198.51.100.7"}})
	if err != nil {
		t.Fatalf("Synthesize failed: %v", err)
	}
	if res.PrefixID != "primary" || res.Generation != 4 {
		t.Fatalf("result = %+v, want primary generation 4", res)
	}
	if len(res.AAAA) != 1 || res.AAAA[0] != "2001:db8:100::c633:6407" {
		t.Fatalf("AAAA = %v, want [2001:db8:100::c633:6407]", res.AAAA)
	}
}

func TestSynthesizeNativeAAAATakesPrecedence(t *testing.T) {
	s := newSynth(0, 0, 0)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	res, err := s.Synthesize(impl.DnsRecord{
		Name: "www.example",
		A:    []string{"192.0.2.1"},
		AAAA: []string{"2001:db8::99"},
	})
	if err != nil {
		t.Fatalf("Synthesize failed: %v", err)
	}
	if !res.Native || res.Synthesized || res.Cached {
		t.Fatalf("result = %+v, want a native non-synthesized answer", res)
	}
	if len(res.AAAA) != 1 || res.AAAA[0] != "2001:db8::99" {
		t.Fatalf("AAAA = %v, want the native address", res.AAAA)
	}
	if res.PrefixID != "" || res.Generation != 0 {
		t.Fatalf("native answer carries prefix=%q generation=%d, want none", res.PrefixID, res.Generation)
	}
	stats := s.Stats()
	if stats.Native != 1 || stats.Synthesized != 0 || stats.CacheSize != 0 {
		t.Fatalf("stats = %+v, want one native answer and no cache", stats)
	}
	if _, ok := s.Lookup("www.example"); ok {
		t.Fatal("native answer was cached")
	}
}

func TestSynthesizeValidatesRecords(t *testing.T) {
	s := newSynth(0, 0, 0)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	bad := []struct {
		name string
		rec  impl.DnsRecord
		want error
	}{
		{"blank name", impl.DnsRecord{Name: " ", A: []string{"192.0.2.1"}}, impl.ErrInvalidRecord},
		{"bad a", impl.DnsRecord{Name: "a.example", A: []string{"not-an-address"}}, impl.ErrInvalidRecord},
		{"bad aaaa", impl.DnsRecord{Name: "a.example", AAAA: []string{"not-an-address"}}, impl.ErrInvalidRecord},
		{"no source", impl.DnsRecord{Name: "a.example"}, impl.ErrNoSynthesisSource},
	}
	for _, tc := range bad {
		if _, err := s.Synthesize(tc.rec); !errors.Is(err, tc.want) {
			t.Fatalf("%s error = %v, want %v", tc.name, err, tc.want)
		}
	}
	stats := s.Stats()
	if stats.Synthesized != 0 || stats.Native != 0 || stats.CacheSize != 0 {
		t.Fatalf("stats = %+v, want no accepted record", stats)
	}
}

func TestSynthesizeEmbedsPrefixAndGeneration(t *testing.T) {
	s := newSynth(0, 0, 0)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 1000, 2000)
	rec := impl.DnsRecord{Name: "host.example", A: []string{"192.0.2.1", "198.51.100.7"}}
	res, err := s.Synthesize(rec)
	if err != nil {
		t.Fatalf("Synthesize failed: %v", err)
	}
	if !res.Synthesized || res.Native || res.Cached {
		t.Fatalf("result = %+v, want a fresh synthesized answer", res)
	}
	if res.PrefixID != "p1" || res.Prefix != "64:ff9b::/96" || res.Generation != 1 {
		t.Fatalf("result = %+v, want p1 generation 1", res)
	}
	want := []string{"64:ff9b::c000:201", "64:ff9b::c633:6407"}
	if len(res.AAAA) != len(want) {
		t.Fatalf("AAAA = %v, want %v", res.AAAA, want)
	}
	for i := range want {
		if res.AAAA[i] != want[i] {
			t.Fatalf("AAAA[%d] = %s, want %s", i, res.AAAA[i], want[i])
		}
	}
	cached, ok := s.Lookup("host.example")
	if !ok {
		t.Fatal("synthesized answer is not cached")
	}
	if cached.PrefixID != "p1" || cached.Generation != 1 || !cached.Cached {
		t.Fatalf("cached result = %+v, want p1 generation 1 marked cached", cached)
	}
	stats := s.Stats()
	if stats.Synthesized != 1 || stats.CacheSize != 1 {
		t.Fatalf("stats = %+v, want one synthesis and one cache entry", stats)
	}
	prefix, _ := s.Prefix("p1")
	if prefix.Syntheses != 1 {
		t.Fatalf("prefix syntheses = %d, want 1", prefix.Syntheses)
	}
}

func TestDeprecatedPrefixBlocksNewSynthesis(t *testing.T) {
	s := newSynth(0, 0, 0)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	rec := impl.DnsRecord{Name: "a.example", A: []string{"192.0.2.1"}}
	if _, err := s.Synthesize(rec); err != nil {
		t.Fatalf("initial Synthesize failed: %v", err)
	}
	if err := s.Advance(100); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	prefix, ok := s.Prefix("p1")
	if !ok || prefix.State != impl.PrefixDeprecated {
		t.Fatalf("prefix = %+v/%v, want deprecated", prefix, ok)
	}
	cached, err := s.Synthesize(rec)
	if err != nil {
		t.Fatalf("cached Synthesize failed: %v", err)
	}
	if !cached.Cached || cached.PrefixID != "p1" {
		t.Fatalf("cached result = %+v, want the p1 cache entry", cached)
	}
	if _, err := s.Synthesize(impl.DnsRecord{Name: "b.example", A: []string{"192.0.2.2"}}); !errors.Is(err, impl.ErrNoActivePrefix) {
		t.Fatalf("new name error = %v, want ErrNoActivePrefix", err)
	}
	if _, err := s.SelectPrefix(); !errors.Is(err, impl.ErrNoActivePrefix) {
		t.Fatalf("SelectPrefix error = %v, want ErrNoActivePrefix", err)
	}
	stats := s.Stats()
	if stats.Deprecated != 1 || stats.Active != 0 || stats.Fallbacks != 1 {
		t.Fatalf("stats = %+v, want one deprecated prefix and one fallback", stats)
	}
}

func TestExpiredPrefixPurgesCacheAndFallsBack(t *testing.T) {
	s := newSynth(0, 0, 0)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	rec := impl.DnsRecord{Name: "a.example", A: []string{"192.0.2.1"}}
	if _, err := s.Synthesize(rec); err != nil {
		t.Fatalf("initial Synthesize failed: %v", err)
	}
	if err := s.Advance(200); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	if _, ok := s.Lookup("a.example"); ok {
		t.Fatal("expired prefix cache entry is still visible")
	}
	if _, err := s.Synthesize(rec); !errors.Is(err, impl.ErrNoActivePrefix) {
		t.Fatalf("synthesis after expiry error = %v, want ErrNoActivePrefix", err)
	}
	prefix, ok := s.Prefix("p1")
	if !ok || prefix.State != impl.PrefixExpired {
		t.Fatalf("prefix = %+v/%v, want expired", prefix, ok)
	}
	stats := s.Stats()
	if stats.CacheSize != 0 || stats.Evictions != 1 || stats.Expired != 1 || stats.Fallbacks != 1 {
		t.Fatalf("stats = %+v, want one eviction, one expired prefix and one fallback", stats)
	}
}

func TestSynthesisPerPrefixBudget(t *testing.T) {
	s := newSynth(0, 0, 1)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	if _, err := s.Synthesize(impl.DnsRecord{Name: "a.example", A: []string{"192.0.2.1"}}); err != nil {
		t.Fatalf("first Synthesize failed: %v", err)
	}
	if _, err := s.Synthesize(impl.DnsRecord{Name: "b.example", A: []string{"192.0.2.2"}}); !errors.Is(err, impl.ErrSynthesisBudget) {
		t.Fatalf("second name error = %v, want ErrSynthesisBudget", err)
	}
	stats := s.Stats()
	if stats.Synthesized != 1 || stats.CacheSize != 1 {
		t.Fatalf("stats = %+v, want one synthesis and one cache entry", stats)
	}
	prefix, _ := s.Prefix("p1")
	if prefix.Syntheses != 1 {
		t.Fatalf("prefix syntheses = %d, want 1", prefix.Syntheses)
	}
	if _, ok := s.Lookup("b.example"); ok {
		t.Fatal("budget-rejected name was cached")
	}
}

func TestCacheBudget(t *testing.T) {
	s := newSynth(0, 1, 0)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	mustAddPrefix(t, s, "p2", "2001:db8:64::/96", 100, 200)
	if _, err := s.Synthesize(impl.DnsRecord{Name: "a.example", A: []string{"192.0.2.1"}}); err != nil {
		t.Fatalf("first Synthesize failed: %v", err)
	}
	if _, err := s.Synthesize(impl.DnsRecord{Name: "b.example", A: []string{"192.0.2.2"}}); !errors.Is(err, impl.ErrCacheBudget) {
		t.Fatalf("second name error = %v, want ErrCacheBudget", err)
	}
	prefix, _ := s.Prefix("p1")
	if prefix.Syntheses != 1 {
		t.Fatalf("prefix syntheses = %d, want 1 after cache rejection", prefix.Syntheses)
	}
	stats := s.Stats()
	if stats.CacheSize != 1 || stats.Synthesized != 1 {
		t.Fatalf("stats = %+v, want one cache entry and one synthesis", stats)
	}
	res, err := s.Synthesize(impl.DnsRecord{Name: "a.example", A: []string{"192.0.2.1"}})
	if err != nil || !res.Cached {
		t.Fatalf("cache hit = %+v/%v, want the existing entry", res, err)
	}
}

func TestConcurrentSynthesizeAtomic(t *testing.T) {
	s := newSynth(0, 0, 0)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 1000, 2000)
	mustAddPrefix(t, s, "p2", "2001:db8:64::/96", 1000, 2000)
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan impl.SynthResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := s.Synthesize(impl.DnsRecord{Name: "host.example", A: []string{"203.0.113.9"}})
			results <- res
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Synthesize error = %v, want nil", err)
		}
	}
	for res := range results {
		if res.PrefixID != "p1" || len(res.AAAA) != 1 || res.AAAA[0] != "64:ff9b::cb00:7109" {
			t.Fatalf("concurrent result = %+v, want the p1 answer", res)
		}
	}
	stats := s.Stats()
	if stats.Synthesized != 1 || stats.CacheSize != 1 || stats.CacheHits != workers-1 {
		t.Fatalf("stats = %+v, want one synthesis and %d cache hits", stats, workers-1)
	}
	prefix, _ := s.Prefix("p1")
	if prefix.Syntheses != 1 {
		t.Fatalf("prefix syntheses = %d, want 1", prefix.Syntheses)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	s := newSynth(4, 4, 4)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	mustAddPrefix(t, s, "p2", "2001:db8:64::/96", 100, 200)
	if _, err := s.Synthesize(impl.DnsRecord{Name: "a.example", A: []string{"192.0.2.1"}}); err != nil {
		t.Fatalf("Synthesize a failed: %v", err)
	}
	if _, err := s.Synthesize(impl.DnsRecord{Name: "b.example", A: []string{"192.0.2.2"}}); err != nil {
		t.Fatalf("Synthesize b failed: %v", err)
	}
	if err := s.Advance(50); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSynth(1, 1, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != s.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), s.Config())
	}
	if restored.Clock() != 50 {
		t.Fatalf("restored clock = %d, want 50", restored.Clock())
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	for _, id := range []string{"p1", "p2"} {
		got, ok := restored.Prefix(id)
		want, wantOK := s.Prefix(id)
		if !ok || !wantOK || got != want {
			t.Fatalf("restored prefix %s = %+v/%v, want %+v/%v", id, got, ok, want, wantOK)
		}
	}
	cached, ok := restored.Lookup("a.example")
	if !ok || cached.PrefixID != "p1" || cached.Generation != 1 || !cached.Cached {
		t.Fatalf("restored lookup = %+v/%v, want the p1 cache entry", cached, ok)
	}
	if _, err := restored.Synthesize(impl.DnsRecord{Name: "c.example", A: []string{"192.0.2.3"}}); err != nil {
		t.Fatalf("Synthesize after restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.Synthesized != 3 || stats.CacheSize != 3 {
		t.Fatalf("stats after restore synthesis = %+v, want three entries", stats)
	}
	if err := restored.Advance(100); err != nil {
		t.Fatalf("Advance after restore failed: %v", err)
	}
	if _, err := restored.Synthesize(impl.DnsRecord{Name: "d.example", A: []string{"192.0.2.4"}}); !errors.Is(err, impl.ErrNoActivePrefix) {
		t.Fatalf("deprecated after restore error = %v, want ErrNoActivePrefix", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	s := newSynth(4, 4, 4)
	mustAddPrefix(t, s, "p1", "64:ff9b::/96", 100, 200)
	if _, err := s.Synthesize(impl.DnsRecord{Name: "a.example", A: []string{"192.0.2.1"}}); err != nil {
		t.Fatalf("Synthesize failed: %v", err)
	}
	before := s.Stats()
	for _, data := range [][]byte{nil, []byte("not-a-snapshot"), []byte(`{"version":99}`)} {
		if err := s.Restore(data); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", data, err)
		}
	}
	if _, ok := s.Prefix("p1"); !ok {
		t.Fatal("prefix disappeared after rejected restore")
	}
	if s.Stats() != before {
		t.Fatalf("stats after rejected restore = %+v, want %+v", s.Stats(), before)
	}
	if _, ok := s.Lookup("a.example"); !ok {
		t.Fatal("cache disappeared after rejected restore")
	}
	if res, err := s.Synthesize(impl.DnsRecord{Name: "a.example", A: []string{"192.0.2.1"}}); err != nil || !res.Cached {
		t.Fatalf("cache hit after rejected restore = %+v/%v, want a hit", res, err)
	}
}
