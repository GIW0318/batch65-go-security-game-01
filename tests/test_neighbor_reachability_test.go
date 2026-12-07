package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch65-go-safety-net-02"
)

func newNeighborTable(probes, reachableSteps int) *impl.NeighborReachabilityTable {
	return impl.NewNeighborReachabilityTable(impl.ReachabilityConfig{
		ProbeLimit:     probes,
		ReachableSteps: reachableSteps,
	})
}

func advertisement(source, target, link string, router bool) impl.NeighborAdvertisement {
	return impl.NeighborAdvertisement{Source: source, Target: target, LinkAddress: link, Router: router}
}

func mustAdvertise(t *testing.T, table *impl.NeighborReachabilityTable, adv impl.NeighborAdvertisement) {
	t.Helper()
	if err := table.Advertise(adv); err != nil {
		t.Fatalf("Advertise(%+v) failed: %v", adv, err)
	}
}

func mustAdvance(t *testing.T, table *impl.NeighborReachabilityTable, steps int) {
	t.Helper()
	if err := table.Advance(steps); err != nil {
		t.Fatalf("Advance(%d) failed: %v", steps, err)
	}
}

func mustLookup(t *testing.T, table *impl.NeighborReachabilityTable, address string) impl.NeighborEntry {
	t.Helper()
	entry, ok := table.Lookup(address)
	if !ok {
		t.Fatalf("Lookup(%q) missed the entry", address)
	}
	return entry
}

func TestAdvanceRejectsNegativeStep(t *testing.T) {
	table := newNeighborTable(3, 5)
	mustAdvance(t, table, 2)
	if err := table.Advance(-1); !errors.Is(err, impl.ErrInvalidStep) {
		t.Fatalf("negative advance error = %v, want ErrInvalidStep", err)
	}
	if table.Step() != 2 {
		t.Fatalf("step after rejected advance = %d, want 2", table.Step())
	}
}

func TestConfigNormalizesLimits(t *testing.T) {
	zero := newNeighborTable(0, 0)
	if zero.Config().ProbeLimit != 3 || zero.Config().ReachableSteps != 10 {
		t.Fatalf("normalized config = %+v, want 3/10", zero.Config())
	}
	given := newNeighborTable(4, 7)
	if given.Config().ProbeLimit != 4 || given.Config().ReachableSteps != 7 {
		t.Fatalf("explicit config = %+v, want 4/7", given.Config())
	}
}

func TestAdvertiseRejectsInvalidFields(t *testing.T) {
	table := newNeighborTable(3, 5)
	cases := []impl.NeighborAdvertisement{
		{Target: "peer", LinkAddress: "aa:01"},
		{Source: "peer", LinkAddress: "aa:01"},
		{Source: "peer", Target: "peer"},
	}
	for _, adv := range cases {
		if err := table.Advertise(adv); !errors.Is(err, impl.ErrInvalidAdvertisement) {
			t.Fatalf("Advertise(%+v) error = %v, want ErrInvalidAdvertisement", adv, err)
		}
	}
	if stats := table.Stats(); stats.Entries != 0 || stats.Ignored != 0 {
		t.Fatalf("stats after rejected advertisements = %+v", stats)
	}
}

func TestAdvertiseIgnoresMismatchedAddresses(t *testing.T) {
	table := newNeighborTable(3, 5)
	mustAdvertise(t, table, advertisement("peer-a", "peer-b", "aa:01", false))
	if _, ok := table.Lookup("peer-b"); ok {
		t.Fatal("mismatched advertisement created an entry")
	}
	stats := table.Stats()
	if stats.Entries != 0 || stats.Ignored != 1 {
		t.Fatalf("stats = %+v, want no entries and one ignored advertisement", stats)
	}
}

func TestAdvertiseCreatesReachableEntry(t *testing.T) {
	table := newNeighborTable(3, 5)
	mustAdvance(t, table, 4)
	mustAdvertise(t, table, advertisement("peer", "peer", "aa:01", true))
	entry := mustLookup(t, table, "peer")
	if entry.State != impl.NeighborReachable {
		t.Fatalf("state = %q, want reachable", entry.State)
	}
	if entry.LinkAddress != "aa:01" || entry.LastConfirmedStep != 4 {
		t.Fatalf("entry = %+v, want link aa:01 confirmed at step 4", entry)
	}
	if entry.ProbesLeft != 3 || !entry.Router {
		t.Fatalf("entry = %+v, want three probes left and router set", entry)
	}
}

func TestMarkRouterKeepsFlagAgainstAdvertisement(t *testing.T) {
	table := newNeighborTable(3, 5)
	if err := table.MarkRouter("peer", true); err != nil {
		t.Fatalf("MarkRouter failed: %v", err)
	}
	entry := mustLookup(t, table, "peer")
	if entry.State != impl.NeighborIncomplete || !entry.Router {
		t.Fatalf("entry after router advertisement = %+v, want incomplete with router set", entry)
	}
	mustAdvertise(t, table, advertisement("peer", "peer", "aa:01", false))
	entry = mustLookup(t, table, "peer")
	if !entry.Router {
		t.Fatal("neighbor advertisement cleared the router flag")
	}
	if entry.State != impl.NeighborReachable {
		t.Fatalf("state = %q, want reachable", entry.State)
	}
	if err := table.MarkRouter("peer", false); err != nil {
		t.Fatalf("MarkRouter(false) failed: %v", err)
	}
	if mustLookup(t, table, "peer").Router {
		t.Fatal("router advertisement did not clear the router flag")
	}
}

func TestUseMissingCreatesIncompleteEntry(t *testing.T) {
	table := newNeighborTable(3, 5)
	entry, err := table.Use("peer")
	if err != nil {
		t.Fatalf("Use failed: %v", err)
	}
	if entry.State != impl.NeighborIncomplete || entry.LinkAddress != "" {
		t.Fatalf("entry = %+v, want incomplete without link address", entry)
	}
	if entry.ProbesLeft != 2 {
		t.Fatalf("probes left = %d, want 2 after the initial probe", entry.ProbesLeft)
	}
	stats := table.Stats()
	if stats.Incomplete != 1 || stats.ProbesSent != 1 {
		t.Fatalf("stats = %+v, want one incomplete entry and one probe", stats)
	}
}

func TestUseStaleEntersDelay(t *testing.T) {
	table := newNeighborTable(3, 2)
	mustAdvertise(t, table, advertisement("peer", "peer", "aa:01", false))
	mustAdvance(t, table, 2)
	entry := mustLookup(t, table, "peer")
	if entry.State != impl.NeighborStale {
		t.Fatalf("state = %q, want stale", entry.State)
	}
	used, err := table.Use("peer")
	if err != nil {
		t.Fatalf("Use failed: %v", err)
	}
	if used.State != impl.NeighborDelay {
		t.Fatalf("state after use = %q, want delay", used.State)
	}
	if used.LinkAddress != "aa:01" || used.LastConfirmedStep != 0 || used.ProbesLeft != 3 {
		t.Fatalf("entry after use = %+v, want unchanged confirmation data", used)
	}
	if table.Stats().ProbesSent != 0 {
		t.Fatalf("stats = %+v, want no probe before the delay step", table.Stats())
	}
}

func TestDelaySendsProbeOnNextStep(t *testing.T) {
	table := newNeighborTable(3, 2)
	mustAdvertise(t, table, advertisement("peer", "peer", "aa:01", false))
	mustAdvance(t, table, 2)
	if _, err := table.Use("peer"); err != nil {
		t.Fatalf("Use failed: %v", err)
	}
	mustAdvance(t, table, 1)
	entry := mustLookup(t, table, "peer")
	if entry.State != impl.NeighborProbe {
		t.Fatalf("state = %q, want probe", entry.State)
	}
	if entry.ProbesLeft != 2 {
		t.Fatalf("probes left = %d, want 2", entry.ProbesLeft)
	}
	stats := table.Stats()
	if stats.Probe != 1 || stats.ProbesSent != 1 {
		t.Fatalf("stats = %+v, want one probing entry and one probe sent", stats)
	}
}

func TestProbeBudgetExhaustion(t *testing.T) {
	table := newNeighborTable(1, 2)
	mustAdvertise(t, table, advertisement("peer", "peer", "aa:01", false))
	mustAdvance(t, table, 2)
	if _, err := table.Use("peer"); err != nil {
		t.Fatalf("Use failed: %v", err)
	}
	mustAdvance(t, table, 1)
	entry := mustLookup(t, table, "peer")
	if entry.State != impl.NeighborProbe || entry.ProbesLeft != 0 {
		t.Fatalf("entry = %+v, want probe with no probes left", entry)
	}
	mustAdvance(t, table, 1)
	entry = mustLookup(t, table, "peer")
	if entry.State != impl.NeighborUnreachable {
		t.Fatalf("state = %q, want unreachable", entry.State)
	}
	if entry.LinkAddress != "" {
		t.Fatalf("link address = %q, want it cleared", entry.LinkAddress)
	}
	mustAdvance(t, table, 1)
	if _, ok := table.Lookup("peer"); ok {
		t.Fatal("unreachable entry survived the next logical step")
	}
}

func TestAdvertisementRestoresReachableEntry(t *testing.T) {
	table := newNeighborTable(3, 2)
	mustAdvertise(t, table, advertisement("peer", "peer", "aa:01", false))
	mustAdvance(t, table, 2)
	if mustLookup(t, table, "peer").State != impl.NeighborStale {
		t.Fatal("entry did not become stale")
	}
	mustAdvertise(t, table, advertisement("peer", "peer", "aa:02", false))
	entry := mustLookup(t, table, "peer")
	if entry.State != impl.NeighborReachable {
		t.Fatalf("state = %q, want reachable", entry.State)
	}
	if entry.LinkAddress != "aa:02" || entry.LastConfirmedStep != 2 || entry.ProbesLeft != 3 {
		t.Fatalf("entry = %+v, want refreshed link, confirmation and probe budget", entry)
	}
}

func TestReachableBecomesStaleAfterSteps(t *testing.T) {
	table := newNeighborTable(3, 3)
	mustAdvertise(t, table, advertisement("peer", "peer", "aa:01", false))
	mustAdvance(t, table, 2)
	if entry := mustLookup(t, table, "peer"); entry.State != impl.NeighborReachable {
		t.Fatalf("state after two steps = %q, want reachable", entry.State)
	}
	mustAdvance(t, table, 1)
	if entry := mustLookup(t, table, "peer"); entry.State != impl.NeighborStale {
		t.Fatalf("state after three steps = %q, want stale", entry.State)
	}
	if table.Step() != 3 {
		t.Fatalf("step = %d, want 3", table.Step())
	}
}

func TestStatsCountsStates(t *testing.T) {
	table := newNeighborTable(3, 2)
	mustAdvertise(t, table, advertisement("peer-a", "peer-a", "aa:01", false))
	mustAdvertise(t, table, advertisement("peer-c", "peer-c", "aa:03", false))
	mustAdvance(t, table, 2)
	if _, err := table.Use("peer-c"); err != nil {
		t.Fatalf("Use failed: %v", err)
	}
	if _, err := table.Use("peer-b"); err != nil {
		t.Fatalf("Use failed: %v", err)
	}
	stats := table.Stats()
	if stats.Entries != 3 || stats.Stale != 1 || stats.Delay != 1 || stats.Incomplete != 1 || stats.Reachable != 0 {
		t.Fatalf("stats = %+v, want one stale, one delay and one incomplete entry", stats)
	}
	if stats.ProbesSent != 1 {
		t.Fatalf("probes sent = %d, want 1", stats.ProbesSent)
	}
	mustAdvance(t, table, 1)
	stats = table.Stats()
	if stats.Delay != 0 || stats.Probe != 1 || stats.ProbesSent != 2 {
		t.Fatalf("stats after delay step = %+v, want one probe and two probes sent", stats)
	}
}

func TestSnapshotRestorePreservesTable(t *testing.T) {
	table := newNeighborTable(2, 3)
	mustAdvertise(t, table, advertisement("peer-a", "peer-a", "aa:01", true))
	mustAdvertise(t, table, advertisement("peer-b", "peer-b", "aa:02", false))
	mustAdvertise(t, table, advertisement("peer-c", "peer-c", "aa:03", false))
	mustAdvertise(t, table, advertisement("peer-d", "peer-d", "aa:04", false))
	mustAdvance(t, table, 3)
	if _, err := table.Use("peer-b"); err != nil {
		t.Fatalf("Use failed: %v", err)
	}
	if _, err := table.Use("peer-c"); err != nil {
		t.Fatalf("Use failed: %v", err)
	}
	mustAdvance(t, table, 1)
	if _, err := table.Use("peer-d"); err != nil {
		t.Fatalf("Use failed: %v", err)
	}
	data, err := table.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newNeighborTable(2, 3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Step() != table.Step() {
		t.Fatalf("restored step = %d, want %d", restored.Step(), table.Step())
	}
	if restored.Stats() != table.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), table.Stats())
	}
	for _, address := range []string{"peer-a", "peer-b", "peer-c", "peer-d"} {
		want, ok := table.Lookup(address)
		if !ok {
			t.Fatalf("original table lost %q", address)
		}
		got, ok := restored.Lookup(address)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("restored entry %q = %+v/%v, want %+v", address, got, ok, want)
		}
	}
	mustAdvance(t, table, 1)
	mustAdvance(t, restored, 1)
	for _, address := range []string{"peer-a", "peer-b", "peer-c", "peer-d"} {
		want, _ := table.Lookup(address)
		got, _ := restored.Lookup(address)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("entry %q after step = %+v, want %+v", address, got, want)
		}
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	table := newNeighborTable(3, 2)
	mustAdvertise(t, table, advertisement("peer", "peer", "aa:01", true))
	before := mustLookup(t, table, "peer")
	for _, payload := range [][]byte{nil, {}, []byte("not-a-snapshot"), []byte(`{"step":-1}`)} {
		if err := table.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", payload, err)
		}
	}
	if after := mustLookup(t, table, "peer"); !reflect.DeepEqual(after, before) {
		t.Fatalf("entry after malformed restore = %+v, want %+v", after, before)
	}
	if table.Step() != 0 || table.Config().ProbeLimit != 3 {
		t.Fatalf("config/step after malformed restore = %+v/%d", table.Config(), table.Step())
	}
	mustAdvance(t, table, 2)
	if mustLookup(t, table, "peer").State != impl.NeighborStale {
		t.Fatal("entry did not become stale after malformed restore")
	}
}
