package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-net-14"
)

func baseConfig() impl.PdLeaseConfig {
	return impl.PdLeaseConfig{
		Pool:         []string{"2001:db8:100::/40", "2001:db8:200::/40"},
		MaxPool:      4,
		MaxLeases:    8,
		MaxPerClient: 2,
		MinPrefixLen: 48,
		MaxPrefixLen: 56,
		Preferred:    300,
		Valid:        600,
		T1:           150,
		T2:           480,
		Retirement:   120,
	}
}

func mustRequest(t *testing.T, arbiter *impl.Dhcpv6PdLeaseArbiter, client string, prefixLen int) impl.PdLease {
	t.Helper()
	lease, err := arbiter.Request(client, prefixLen)
	if err != nil {
		t.Fatalf("Request(%q, %d) failed: %v", client, prefixLen, err)
	}
	return lease
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestConstructorFiltersPoolAndAppliesCap(t *testing.T) {
	cfg := baseConfig()
	cfg.Pool = []string{
		"2001:db8:100::/40",
		"not-a-prefix",
		"10.0.0.0/8",
		"2001:db8:100::/40",
		"2001:db8:100:0::/48",
		"2001:db8:200::/40",
		"2001:db8:300::/40",
	}
	cfg.MaxPool = 2
	arbiter := impl.NewDhcpv6PdLeaseArbiter(cfg)
	if got := arbiter.Config().MaxPool; got != 2 {
		t.Fatalf("Config().MaxPool = %d, want 2", got)
	}
	free := arbiter.FreePrefixes()
	want := []string{"2001:db8:100::/40", "2001:db8:200::/40"}
	if !reflect.DeepEqual(free, want) {
		t.Fatalf("FreePrefixes() = %v, want %v", free, want)
	}
	stats := arbiter.Stats()
	if stats.Pool != 2 || stats.FreeBlocks != 2 || stats.Leases != 0 {
		t.Fatalf("Stats() = %+v, want two pool blocks and no leases", stats)
	}
}

func TestRequestCarvesLowestPrefixDeterministically(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	first := mustRequest(t, arbiter, "client-a", 48)
	if first.Prefix != "2001:db8:100::/48" || first.PrefixLen != 48 {
		t.Fatalf("first lease = %+v, want the lowest /48", first)
	}
	second := mustRequest(t, arbiter, "client-b", 48)
	if second.Prefix != "2001:db8:101::/48" {
		t.Fatalf("second lease = %+v, want 2001:db8:101::/48", second)
	}
	third := mustRequest(t, arbiter, "client-c", 48)
	if third.Prefix != "2001:db8:102::/48" {
		t.Fatalf("third lease = %+v, want 2001:db8:102::/48", third)
	}
	replay := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	for _, client := range []string{"client-a", "client-b", "client-c"} {
		if replayed := mustRequest(t, replay, client, 48); replayed.Prefix != map[string]string{
			"client-a": first.Prefix,
			"client-b": second.Prefix,
			"client-c": third.Prefix,
		}[client] {
			t.Fatalf("replayed lease for %q = %q", client, replayed.Prefix)
		}
	}
	if !reflect.DeepEqual(replay.FreePrefixes(), arbiter.FreePrefixes()) {
		t.Fatalf("replayed pool = %v, want %v", replay.FreePrefixes(), arbiter.FreePrefixes())
	}
}

func TestRequestRejectsPrefixLengthOutOfRange(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	if _, err := arbiter.Request("client-a", 47); !errors.Is(err, impl.ErrInvalidPrefixLen) {
		t.Fatalf("short length error = %v, want ErrInvalidPrefixLen", err)
	}
	if _, err := arbiter.Request("client-a", 57); !errors.Is(err, impl.ErrInvalidPrefixLen) {
		t.Fatalf("long length error = %v, want ErrInvalidPrefixLen", err)
	}
	if leases := arbiter.Leases(); len(leases) != 0 {
		t.Fatalf("Leases() = %+v, want no lease after rejected lengths", leases)
	}
}

func TestUnknownClientAndLeaseErrors(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	if _, err := arbiter.Request("   ", 48); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("blank client error = %v, want ErrInvalidArgument", err)
	}
	if _, err := arbiter.Renew("ghost", "2001:db8:100::/48"); !errors.Is(err, impl.ErrUnknownLease) {
		t.Fatalf("Renew unknown error = %v, want ErrUnknownLease", err)
	}
	if err := arbiter.Release("ghost", "2001:db8:100::/48"); !errors.Is(err, impl.ErrUnknownLease) {
		t.Fatalf("Release unknown error = %v, want ErrUnknownLease", err)
	}
	if _, ok := arbiter.Lease("ghost", "2001:db8:100::/48"); ok {
		t.Fatal("Lease reported a lease for an unknown client")
	}
	if _, ok := arbiter.Phase("ghost", "2001:db8:100::/48"); ok {
		t.Fatal("Phase reported a phase for an unknown lease")
	}
}

func TestRequestEnforcesPerClientLimits(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	mustRequest(t, arbiter, "client-a", 48)
	mustRequest(t, arbiter, "client-a", 52)
	if _, err := arbiter.Request("client-a", 56); !errors.Is(err, impl.ErrClientLimit) {
		t.Fatalf("third prefix error = %v, want ErrClientLimit", err)
	}
	if _, err := arbiter.Request("client-a", 48); !errors.Is(err, impl.ErrDuplicateLease) {
		t.Fatalf("duplicate length error = %v, want ErrDuplicateLease", err)
	}
	stats := arbiter.Stats()
	if stats.Clients != 1 || stats.Leases != 2 || stats.Granted != 2 {
		t.Fatalf("Stats() = %+v, want one client with two grants", stats)
	}
}

func TestRequestEnforcesLeaseLimitWithoutAllocating(t *testing.T) {
	cfg := baseConfig()
	cfg.MaxLeases = 1
	cfg.MaxPerClient = 4
	arbiter := impl.NewDhcpv6PdLeaseArbiter(cfg)
	mustRequest(t, arbiter, "client-a", 48)
	before := arbiter.FreePrefixes()
	if _, err := arbiter.Request("client-b", 48); !errors.Is(err, impl.ErrLeaseLimit) {
		t.Fatalf("over-limit error = %v, want ErrLeaseLimit", err)
	}
	if leases := arbiter.Leases(); len(leases) != 1 {
		t.Fatalf("Leases() = %+v, want one lease", leases)
	}
	if after := arbiter.FreePrefixes(); !reflect.DeepEqual(after, before) {
		t.Fatalf("free pool changed after a rejected request: %v -> %v", before, after)
	}
	if stats := arbiter.Stats(); stats.Granted != 1 {
		t.Fatalf("Stats().Granted = %d, want 1", stats.Granted)
	}
}

func TestPoolExhaustionFailsClosed(t *testing.T) {
	cfg := baseConfig()
	cfg.Pool = []string{"2001:db8:900::/48"}
	cfg.MinPrefixLen = 48
	cfg.MaxPrefixLen = 48
	cfg.MaxLeases = 4
	cfg.MaxPerClient = 1
	arbiter := impl.NewDhcpv6PdLeaseArbiter(cfg)
	first := mustRequest(t, arbiter, "client-a", 48)
	if first.Prefix != "2001:db8:900::/48" {
		t.Fatalf("first lease = %+v, want the only pool prefix", first)
	}
	if _, err := arbiter.Request("client-b", 48); !errors.Is(err, impl.ErrPoolExhausted) {
		t.Fatalf("exhausted request error = %v, want ErrPoolExhausted", err)
	}
	if leases := arbiter.Leases(); len(leases) != 1 {
		t.Fatalf("Leases() = %+v, want exactly one lease", leases)
	}
	if free := arbiter.FreePrefixes(); len(free) != 0 {
		t.Fatalf("FreePrefixes() = %v, want an empty pool", free)
	}
	if err := arbiter.Release("client-a", first.Prefix); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	reused := mustRequest(t, arbiter, "client-b", 48)
	if reused.Prefix != first.Prefix || reused.Generation != 1 {
		t.Fatalf("reused lease = %+v, want the released prefix with generation 1", reused)
	}
}

func TestRenewExtendsTheSamePrefix(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	lease := mustRequest(t, arbiter, "client-a", 48)
	if lease.Generation != 0 || lease.GrantedAt != 0 || lease.ExpiresAt != 600 {
		t.Fatalf("initial lease = %+v, want generation 0 and a 600 second lifetime", lease)
	}
	arbiter.Advance(200)
	if phase, ok := arbiter.Phase("client-a", lease.Prefix); !ok || phase != impl.LeasePhaseRenewing {
		t.Fatalf("phase = %q/%v, want renewing", phase, ok)
	}
	renewed, err := arbiter.Renew("client-a", lease.Prefix)
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if renewed.Prefix != lease.Prefix || renewed.GrantedAt != 200 || renewed.ExpiresAt != 800 {
		t.Fatalf("renewed lease = %+v, want the same prefix extended to 800", renewed)
	}
	if renewed.Generation != 0 || arbiter.Generation(lease.Prefix) != 0 {
		t.Fatalf("generation moved on renewal: lease=%d pool=%d", renewed.Generation, arbiter.Generation(lease.Prefix))
	}
	if stats := arbiter.Stats(); stats.Granted != 1 || stats.Renewed != 1 {
		t.Fatalf("Stats() = %+v, want one grant and one renewal", stats)
	}
	if phase, ok := arbiter.Phase("client-a", lease.Prefix); !ok || phase != impl.LeasePhaseSteady {
		t.Fatalf("phase after renewal = %q/%v, want steady", phase, ok)
	}
}

func TestRenewAfterT2FailsClosed(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	lease := mustRequest(t, arbiter, "client-a", 48)
	arbiter.Advance(500)
	if phase, ok := arbiter.Phase("client-a", lease.Prefix); !ok || phase != impl.LeasePhaseRebinding {
		t.Fatalf("phase = %q/%v, want rebinding", phase, ok)
	}
	if _, err := arbiter.Renew("client-a", lease.Prefix); !errors.Is(err, impl.ErrRenewWindowClosed) {
		t.Fatalf("late renewal error = %v, want ErrRenewWindowClosed", err)
	}
	current, ok := arbiter.Lease("client-a", lease.Prefix)
	if !ok || current.GrantedAt != 0 || current.ExpiresAt != 600 {
		t.Fatalf("lease after rejected renewal = %+v/%v, want it unchanged", current, ok)
	}
	if stats := arbiter.Stats(); stats.Renewed != 0 {
		t.Fatalf("Stats().Renewed = %d, want 0", stats.Renewed)
	}
}

func TestAdvanceExpiresLeaseAndReturnsPrefix(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	lease := mustRequest(t, arbiter, "client-a", 48)
	arbiter.Advance(600)
	if _, ok := arbiter.Lease("client-a", lease.Prefix); ok {
		t.Fatal("Lease still reported the expired lease")
	}
	if _, err := arbiter.Renew("client-a", lease.Prefix); !errors.Is(err, impl.ErrUnknownLease) {
		t.Fatalf("renew expired error = %v, want ErrUnknownLease", err)
	}
	if err := arbiter.Release("client-a", lease.Prefix); !errors.Is(err, impl.ErrUnknownLease) {
		t.Fatalf("release expired error = %v, want ErrUnknownLease", err)
	}
	if !containsString(arbiter.FreePrefixes(), lease.Prefix) {
		t.Fatalf("FreePrefixes() = %v, want the expired prefix back", arbiter.FreePrefixes())
	}
	if got := arbiter.Generation(lease.Prefix); got != 1 {
		t.Fatalf("Generation = %d, want 1", got)
	}
	if stats := arbiter.Stats(); stats.Expired != 1 || stats.Leases != 0 {
		t.Fatalf("Stats() = %+v, want one expiry and no lease", stats)
	}
}

func TestRebindRetiresTheOldPrefix(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	old := mustRequest(t, arbiter, "client-a", 48)
	replacement, err := arbiter.Rebind("client-a", old.Prefix, 48)
	if err != nil {
		t.Fatalf("Rebind failed: %v", err)
	}
	if replacement.Prefix == old.Prefix {
		t.Fatalf("replacement prefix = %q, want a different prefix", replacement.Prefix)
	}
	if replacement.Prefix != "2001:db8:101::/48" {
		t.Fatalf("replacement prefix = %q, want 2001:db8:101::/48", replacement.Prefix)
	}
	if _, ok := arbiter.Lease("client-a", old.Prefix); ok {
		t.Fatal("old lease is still readable after rebinding")
	}
	if _, ok := arbiter.Lease("client-a", replacement.Prefix); !ok {
		t.Fatal("replacement lease is missing after rebinding")
	}
	retired := arbiter.Retired()
	if len(retired) != 1 || retired[0].Prefix != old.Prefix || retired[0].ReleaseAt != 120 || retired[0].Generation != 1 {
		t.Fatalf("Retired() = %+v, want the old prefix retired at 120 with generation 1", retired)
	}
	if got := arbiter.Generation(old.Prefix); got != 1 {
		t.Fatalf("Generation(old) = %d, want 1", got)
	}
	other := mustRequest(t, arbiter, "client-b", 48)
	if other.Prefix != "2001:db8:102::/48" {
		t.Fatalf("other lease = %+v, want 2001:db8:102::/48", other)
	}
	if containsString(arbiter.FreePrefixes(), old.Prefix) {
		t.Fatalf("FreePrefixes() = %v, want the retired prefix withheld", arbiter.FreePrefixes())
	}
	if stats := arbiter.Stats(); stats.Rebound != 1 || stats.Retired != 1 {
		t.Fatalf("Stats() = %+v, want one rebind and one retirement", stats)
	}
}

func TestRetiredPrefixReturnsAfterRetirementPeriod(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	old := mustRequest(t, arbiter, "client-a", 48)
	if _, err := arbiter.Rebind("client-a", old.Prefix, 48); err != nil {
		t.Fatalf("Rebind failed: %v", err)
	}
	arbiter.Advance(119)
	if len(arbiter.Retired()) != 1 {
		t.Fatalf("Retired() = %+v, want the old prefix still retired", arbiter.Retired())
	}
	if containsString(arbiter.FreePrefixes(), old.Prefix) {
		t.Fatalf("FreePrefixes() = %v, want the retired prefix still withheld", arbiter.FreePrefixes())
	}
	if lease := mustRequest(t, arbiter, "client-b", 48); lease.Prefix == old.Prefix {
		t.Fatalf("client-b got the retired prefix %q", lease.Prefix)
	}
	arbiter.Advance(1)
	if retired := arbiter.Retired(); len(retired) != 0 {
		t.Fatalf("Retired() = %+v, want the queue drained", retired)
	}
	if !containsString(arbiter.FreePrefixes(), old.Prefix) {
		t.Fatalf("FreePrefixes() = %v, want the old prefix back after retirement", arbiter.FreePrefixes())
	}
	reused := mustRequest(t, arbiter, "client-c", 48)
	if reused.Prefix != old.Prefix {
		t.Fatalf("reused prefix = %q, want %q", reused.Prefix, old.Prefix)
	}
	if reused.Generation != 1 {
		t.Fatalf("reused generation = %d, want 1", reused.Generation)
	}
}

func TestReleaseReturnsPrefixAndBumpsGeneration(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	lease := mustRequest(t, arbiter, "client-a", 48)
	if err := arbiter.Release("client-a", lease.Prefix); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if _, ok := arbiter.Lease("client-a", lease.Prefix); ok {
		t.Fatal("Lease still reported the released lease")
	}
	if got := arbiter.Generation(lease.Prefix); got != 1 {
		t.Fatalf("Generation = %d, want 1", got)
	}
	if !containsString(arbiter.FreePrefixes(), lease.Prefix) {
		t.Fatalf("FreePrefixes() = %v, want the released prefix", arbiter.FreePrefixes())
	}
	if err := arbiter.Release("client-a", lease.Prefix); !errors.Is(err, impl.ErrUnknownLease) {
		t.Fatalf("second Release error = %v, want ErrUnknownLease", err)
	}
	reused := mustRequest(t, arbiter, "client-b", 48)
	if reused.Prefix != lease.Prefix || reused.Generation != 1 {
		t.Fatalf("reused lease = %+v, want the released prefix with generation 1", reused)
	}
	if stats := arbiter.Stats(); stats.Released != 1 || stats.Granted != 2 {
		t.Fatalf("Stats() = %+v, want one release and two grants", stats)
	}
}

func TestSnapshotRestorePreservesRuntimeState(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	first := mustRequest(t, arbiter, "client-a", 48)
	mustRequest(t, arbiter, "client-b", 52)
	if _, err := arbiter.Rebind("client-a", first.Prefix, 48); err != nil {
		t.Fatalf("Rebind failed: %v", err)
	}
	arbiter.Advance(90)
	data, err := arbiter.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot() = %dB, %v; want a payload", len(data), err)
	}
	restored := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(restored.Leases(), arbiter.Leases()) {
		t.Fatalf("restored leases = %+v, want %+v", restored.Leases(), arbiter.Leases())
	}
	if !reflect.DeepEqual(restored.FreePrefixes(), arbiter.FreePrefixes()) {
		t.Fatalf("restored free pool = %v, want %v", restored.FreePrefixes(), arbiter.FreePrefixes())
	}
	if !reflect.DeepEqual(restored.Retired(), arbiter.Retired()) {
		t.Fatalf("restored retirement queue = %+v, want %+v", restored.Retired(), arbiter.Retired())
	}
	if !reflect.DeepEqual(restored.Stats(), arbiter.Stats()) {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), arbiter.Stats())
	}
	if restored.Now() != 90 {
		t.Fatalf("restored clock = %d, want 90", restored.Now())
	}
	if got := restored.Generation(first.Prefix); got != 1 {
		t.Fatalf("restored generation = %d, want 1", got)
	}
	again, err := restored.Snapshot()
	if err != nil || !reflect.DeepEqual(again, data) {
		t.Fatalf("re-snapshot differs from the original: %v", err)
	}
	for _, payload := range [][]byte{nil, []byte("garbage"), []byte("{}")} {
		if err := restored.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", payload, err)
		}
	}
}

func TestConcurrentRequestsYieldOneLease(t *testing.T) {
	arbiter := impl.NewDhcpv6PdLeaseArbiter(baseConfig())
	const workers = 8
	results := make([]error, workers)
	var group sync.WaitGroup
	for index := 0; index < workers; index++ {
		group.Add(1)
		go func(slot int) {
			defer group.Done()
			_, results[slot] = arbiter.Request("client-x", 48)
		}(index)
	}
	group.Wait()
	successes := 0
	duplicates := 0
	for _, err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrDuplicateLease):
			duplicates++
		}
	}
	if successes != 1 || duplicates != workers-1 {
		t.Fatalf("successes=%d duplicates=%d, want 1 and %d", successes, duplicates, workers-1)
	}
	leases := arbiter.Leases()
	if len(leases) != 1 || leases[0].ClientID != "client-x" {
		t.Fatalf("Leases() = %+v, want exactly one lease for client-x", leases)
	}
	if stats := arbiter.Stats(); stats.Granted != 1 {
		t.Fatalf("Stats().Granted = %d, want 1", stats.Granted)
	}
}
