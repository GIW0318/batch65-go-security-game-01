package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-av-02"
)

func newResolver(maxLayers, maxZones int) *impl.MultisampleZoneResolver {
	return impl.NewMultisampleZoneResolver(impl.ResolverConfig{MaxLayersPerNote: maxLayers, MaxZones: maxZones})
}

func mustRegister(t *testing.T, r *impl.MultisampleZoneResolver, spec impl.ZoneSpec) int {
	t.Helper()
	gen, err := r.RegisterZone(spec)
	if err != nil {
		t.Fatalf("RegisterZone(%d) failed: %v", spec.ZoneID, err)
	}
	return gen
}

func mustSelect(t *testing.T, r *impl.MultisampleZoneResolver, req impl.NoteRequest) impl.NoteSelection {
	t.Helper()
	sel, err := r.Select(req)
	if err != nil {
		t.Fatalf("Select(%q) failed: %v", req.RequestID, err)
	}
	return sel
}

func layerZoneIDs(sel impl.NoteSelection) []int {
	ids := make([]int, 0, len(sel.Layers))
	for _, layer := range sel.Layers {
		ids = append(ids, layer.ZoneID)
	}
	return ids
}

func intsEqual(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestConfigAndInvalidZone(t *testing.T) {
	r := impl.NewMultisampleZoneResolver(impl.ResolverConfig{MaxLayersPerNote: 0, MaxZones: 4})
	if got := r.Config(); got != (impl.ResolverConfig{MaxLayersPerNote: 0, MaxZones: 4}) {
		t.Fatalf("Config = %+v, want 0/4", got)
	}
	bad := []impl.ZoneSpec{
		{ZoneID: 0, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60},
		{ZoneID: 1, LowPitch: 70, HighPitch: 60, LowVelocity: 1, HighVelocity: 127, RootPitch: 60},
		{ZoneID: 1, LowPitch: 55, HighPitch: 65, LowVelocity: 90, HighVelocity: 20, RootPitch: 60},
		{ZoneID: 1, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 200},
		{ZoneID: 1, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60, TuneCents: math.NaN()},
	}
	for i, spec := range bad {
		if _, err := r.RegisterZone(spec); !errors.Is(err, impl.ErrInvalidZone) {
			t.Fatalf("bad zone %d error = %v, want ErrInvalidZone", i, err)
		}
	}
	if r.Generation() != 0 || r.Stats().Zones != 0 {
		t.Fatalf("invalid zones changed the table: generation %d zones %d", r.Generation(), r.Stats().Zones)
	}
}

func TestRegisterZoneLookupAndDuplicate(t *testing.T) {
	r := newResolver(4, 8)
	spec := impl.ZoneSpec{ZoneID: 1, LowPitch: 48, HighPitch: 72, LowVelocity: 1, HighVelocity: 127, RootPitch: 60, RRGroup: "main"}
	if gen := mustRegister(t, r, spec); gen != 1 {
		t.Fatalf("first registration generation = %d, want 1", gen)
	}
	got, ok := r.LookupZone(1)
	if !ok || got != spec {
		t.Fatalf("LookupZone(1) = %+v/%v, want %+v", got, ok, spec)
	}
	duplicate := spec
	duplicate.LowPitch = 40
	if _, err := r.RegisterZone(duplicate); !errors.Is(err, impl.ErrZoneExists) {
		t.Fatalf("duplicate zone error = %v, want ErrZoneExists", err)
	}
	if r.Generation() != 1 {
		t.Fatalf("generation after duplicate = %d, want 1", r.Generation())
	}
	if gen := mustRegister(t, r, impl.ZoneSpec{ZoneID: 2, LowPitch: 50, HighPitch: 60, LowVelocity: 1, HighVelocity: 127, RootPitch: 55}); gen != 2 {
		t.Fatalf("second registration generation = %d, want 2", gen)
	}
}

func TestZoneTableBudget(t *testing.T) {
	r := newResolver(4, 2)
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 1, LowPitch: 50, HighPitch: 60, LowVelocity: 1, HighVelocity: 127, RootPitch: 55})
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 2, LowPitch: 61, HighPitch: 70, LowVelocity: 1, HighVelocity: 127, RootPitch: 65})
	if _, err := r.RegisterZone(impl.ZoneSpec{ZoneID: 3, LowPitch: 71, HighPitch: 80, LowVelocity: 1, HighVelocity: 127, RootPitch: 75}); !errors.Is(err, impl.ErrZoneTableFull) {
		t.Fatalf("over-budget zone error = %v, want ErrZoneTableFull", err)
	}
	if _, ok := r.LookupZone(3); ok {
		t.Fatal("over-budget zone was registered")
	}
	if stats := r.Stats(); stats.Zones != 2 || stats.Generation != 2 {
		t.Fatalf("stats = %+v, want two zones at generation 2", stats)
	}
}

func TestOverlappingZonesWeightNormalized(t *testing.T) {
	r := newResolver(4, 8)
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 1, LowPitch: 48, HighPitch: 72, LowVelocity: 1, HighVelocity: 127, RootPitch: 60})
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 2, LowPitch: 55, HighPitch: 68, LowVelocity: 1, HighVelocity: 127, RootPitch: 62})
	sel := mustSelect(t, r, impl.NoteRequest{RequestID: "overlap", Pitch: 60, Velocity: 100})
	if len(sel.Layers) != 2 {
		t.Fatalf("layer count = %d, want 2: %+v", len(sel.Layers), sel.Layers)
	}
	sum := 0.0
	for _, layer := range sel.Layers {
		sum += layer.Weight
	}
	if math.Abs(sum-1.0) > 1e-9 {
		t.Fatalf("weight sum = %v, want 1", sum)
	}
	if !intsEqual(layerZoneIDs(sel), []int{1, 2}) {
		t.Fatalf("layer order = %v, want [1 2]", layerZoneIDs(sel))
	}
	if sel.PrimaryZone != 1 {
		t.Fatalf("primary zone = %d, want 1", sel.PrimaryZone)
	}
	if sel.Generation != 2 {
		t.Fatalf("selection generation = %d, want 2", sel.Generation)
	}
}

func TestEqualWeightTieByZoneID(t *testing.T) {
	r := newResolver(4, 8)
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 7, LowPitch: 58, HighPitch: 62, LowVelocity: 1, HighVelocity: 127, RootPitch: 60})
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 3, LowPitch: 58, HighPitch: 62, LowVelocity: 1, HighVelocity: 127, RootPitch: 60})
	sel := mustSelect(t, r, impl.NoteRequest{RequestID: "tie", Pitch: 60, Velocity: 100})
	if !intsEqual(layerZoneIDs(sel), []int{3, 7}) {
		t.Fatalf("tie layer order = %v, want [3 7]", layerZoneIDs(sel))
	}
	if len(sel.Layers) != 2 || math.Abs(sel.Layers[0].Weight-sel.Layers[1].Weight) > 1e-9 {
		t.Fatalf("tie weights = %+v, want equal layers", sel.Layers)
	}
	if sel.PrimaryZone != 3 {
		t.Fatalf("primary zone = %d, want the lower zone id 3", sel.PrimaryZone)
	}
}

func TestLayerLimitTruncatesByWeight(t *testing.T) {
	r := newResolver(2, 8)
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 1, LowPitch: 58, HighPitch: 62, LowVelocity: 1, HighVelocity: 127, RootPitch: 60})
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 2, LowPitch: 50, HighPitch: 66, LowVelocity: 1, HighVelocity: 127, RootPitch: 58})
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 3, LowPitch: 55, HighPitch: 75, LowVelocity: 1, HighVelocity: 127, RootPitch: 65})
	sel := mustSelect(t, r, impl.NoteRequest{RequestID: "limit", Pitch: 60, Velocity: 100})
	if !intsEqual(layerZoneIDs(sel), []int{1, 2}) {
		t.Fatalf("truncated layers = %v, want [1 2]", layerZoneIDs(sel))
	}
	sum := 0.0
	for _, layer := range sel.Layers {
		sum += layer.Weight
	}
	if math.Abs(sum-1.0) > 1e-9 {
		t.Fatalf("truncated weight sum = %v, want 1", sum)
	}
	for _, layer := range sel.Layers {
		if layer.ZoneID == 3 {
			t.Fatalf("truncated layer kept zone 3: %+v", sel.Layers)
		}
	}
}

func TestRequestMaxLayersIsStricter(t *testing.T) {
	r := newResolver(4, 8)
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 1, LowPitch: 58, HighPitch: 62, LowVelocity: 1, HighVelocity: 127, RootPitch: 60})
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 2, LowPitch: 50, HighPitch: 66, LowVelocity: 1, HighVelocity: 127, RootPitch: 58})
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 3, LowPitch: 55, HighPitch: 75, LowVelocity: 1, HighVelocity: 127, RootPitch: 65})
	sel := mustSelect(t, r, impl.NoteRequest{RequestID: "single", Pitch: 60, Velocity: 100, MaxLayers: 1})
	if !intsEqual(layerZoneIDs(sel), []int{1}) {
		t.Fatalf("layers = %v, want [1]", layerZoneIDs(sel))
	}
	if math.Abs(sel.Layers[0].Weight-1.0) > 1e-9 {
		t.Fatalf("single layer weight = %v, want 1", sel.Layers[0].Weight)
	}
}

func TestRoundRobinAdvancesAcrossRequests(t *testing.T) {
	r := newResolver(4, 8)
	for _, id := range []int{11, 12, 13} {
		mustRegister(t, r, impl.ZoneSpec{ZoneID: id, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60, RRGroup: "snare"})
	}
	for i, want := range []int{11, 12, 13} {
		sel := mustSelect(t, r, impl.NoteRequest{RequestID: []string{"hit-1", "hit-2", "hit-3"}[i], Pitch: 60, Velocity: 100})
		if !intsEqual(layerZoneIDs(sel), []int{want}) {
			t.Fatalf("hit %d layers = %v, want [%d]", i, layerZoneIDs(sel), want)
		}
		if sel.RRGroup != "snare" {
			t.Fatalf("hit %d group = %q, want snare", i, sel.RRGroup)
		}
	}
	if pos, ok := r.RRPosition("snare"); !ok || pos != 13 {
		t.Fatalf("RRPosition(snare) = %d/%v, want 13/true", pos, ok)
	}
}

func TestRoundRobinWraps(t *testing.T) {
	r := newResolver(4, 8)
	for _, id := range []int{11, 12, 13} {
		mustRegister(t, r, impl.ZoneSpec{ZoneID: id, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60, RRGroup: "hat"})
	}
	prev := 99
	for i := 0; i < 4; i++ {
		sel := mustSelect(t, r, impl.NoteRequest{RequestID: []string{"wrap-1", "wrap-2", "wrap-3", "wrap-4"}[i], Pitch: 60, Velocity: 90})
		got := sel.PrimaryZone
		if i == 3 {
			if got != 11 {
				t.Fatalf("wrapped selection = %d, want 11", got)
			}
			continue
		}
		if got == prev {
			t.Fatalf("selection %d repeated zone %d", i, got)
		}
		prev = got
	}
}

func TestSameRequestIDReplaysWithoutAdvancing(t *testing.T) {
	r := newResolver(4, 8)
	for _, id := range []int{11, 12, 13} {
		mustRegister(t, r, impl.ZoneSpec{ZoneID: id, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60, RRGroup: "tom"})
	}
	first := mustSelect(t, r, impl.NoteRequest{RequestID: "n1", Pitch: 60, Velocity: 100})
	again := mustSelect(t, r, impl.NoteRequest{RequestID: "n1", Pitch: 61, Velocity: 110})
	if first.PrimaryZone != 11 || again.PrimaryZone != 11 {
		t.Fatalf("replay primary = %d/%d, want 11/11", first.PrimaryZone, again.PrimaryZone)
	}
	if !intsEqual(layerZoneIDs(first), layerZoneIDs(again)) {
		t.Fatalf("replay layers = %v vs %v", layerZoneIDs(first), layerZoneIDs(again))
	}
	next := mustSelect(t, r, impl.NoteRequest{RequestID: "n2", Pitch: 60, Velocity: 100})
	if next.PrimaryZone != 12 {
		t.Fatalf("next request primary = %d, want 12", next.PrimaryZone)
	}
	if stats := r.Stats(); stats.Requests != 2 || stats.Replays < 1 {
		t.Fatalf("stats = %+v, want two requests and at least one replay", stats)
	}
}

func TestZoneUpdateKeepsSoundedSelection(t *testing.T) {
	r := newResolver(4, 8)
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 11, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60})
	first := mustSelect(t, r, impl.NoteRequest{RequestID: "old", Pitch: 60, Velocity: 100})
	if first.Generation != 1 {
		t.Fatalf("first generation = %d, want 1", first.Generation)
	}
	gen, err := r.ReplaceZones([]impl.ZoneSpec{{ZoneID: 20, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60}})
	if err != nil {
		t.Fatalf("ReplaceZones failed: %v", err)
	}
	if gen != 2 {
		t.Fatalf("replacement generation = %d, want 2", gen)
	}
	sounded, ok := r.Sounded("old")
	if !ok || sounded.Generation != 1 || !intsEqual(layerZoneIDs(sounded), []int{11}) {
		t.Fatalf("Sounded(old) = %+v/%v, want the generation 1 snapshot", sounded, ok)
	}
	second := mustSelect(t, r, impl.NoteRequest{RequestID: "new", Pitch: 60, Velocity: 100})
	if second.Generation != 2 || !intsEqual(layerZoneIDs(second), []int{20}) {
		t.Fatalf("new selection = %+v, want generation 2 zone 20", second)
	}
}

func TestExplainCoverageSorted(t *testing.T) {
	r := newResolver(4, 8)
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 5, LowPitch: 50, HighPitch: 70, LowVelocity: 1, HighVelocity: 127, RootPitch: 60})
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 9, LowPitch: 58, HighPitch: 62, LowVelocity: 1, HighVelocity: 127, RootPitch: 60})
	mustRegister(t, r, impl.ZoneSpec{ZoneID: 2, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60})
	got, err := r.ExplainCoverage(60, 64)
	if err != nil {
		t.Fatalf("ExplainCoverage failed: %v", err)
	}
	if !intsEqual(got, []int{2, 5, 9}) {
		t.Fatalf("coverage = %v, want [2 5 9]", got)
	}
}

func TestSnapshotRestoreCursorsAndZones(t *testing.T) {
	r := newResolver(4, 8)
	for _, id := range []int{11, 12, 13} {
		mustRegister(t, r, impl.ZoneSpec{ZoneID: id, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60, RRGroup: "hat"})
	}
	first := mustSelect(t, r, impl.NoteRequest{RequestID: "a", Pitch: 60, Velocity: 100})
	if first.PrimaryZone != 11 {
		t.Fatalf("first primary = %d, want 11", first.PrimaryZone)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newResolver(4, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Generation() != 3 {
		t.Fatalf("restored generation = %d, want 3", restored.Generation())
	}
	if _, ok := restored.LookupZone(12); !ok {
		t.Fatal("restored zone table lost zone 12")
	}
	if pos, ok := restored.RRPosition("hat"); !ok || pos != 11 {
		t.Fatalf("restored RRPosition = %d/%v, want 11/true", pos, ok)
	}
	sounded, ok := restored.Sounded("a")
	if !ok || sounded.PrimaryZone != 11 {
		t.Fatalf("restored Sounded(a) = %+v/%v, want zone 11", sounded, ok)
	}
	next := mustSelect(t, restored, impl.NoteRequest{RequestID: "b", Pitch: 60, Velocity: 100})
	if next.PrimaryZone != 12 {
		t.Fatalf("selection after restore = %d, want 12", next.PrimaryZone)
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	r := newResolver(4, 8)
	for _, id := range []int{11, 12, 13} {
		mustRegister(t, r, impl.ZoneSpec{ZoneID: id, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60, RRGroup: "snare"})
	}
	mustSelect(t, r, impl.NoteRequest{RequestID: "hit", Pitch: 60, Velocity: 100})
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := r.LookupZone(11); !ok {
		t.Fatal("zone table changed after malformed restore")
	}
	if pos, ok := r.RRPosition("snare"); !ok || pos != 11 {
		t.Fatalf("cursor after malformed restore = %d/%v, want 11/true", pos, ok)
	}
	if stats := r.Stats(); stats.Zones != 3 || stats.Requests != 1 {
		t.Fatalf("stats after malformed restore = %+v", stats)
	}
}

func TestConcurrentSameRequestIsIdempotent(t *testing.T) {
	r := newResolver(4, 8)
	for _, id := range []int{11, 12, 13} {
		mustRegister(t, r, impl.ZoneSpec{ZoneID: id, LowPitch: 55, HighPitch: 65, LowVelocity: 1, HighVelocity: 127, RootPitch: 60, RRGroup: "rr"})
	}
	req := impl.NoteRequest{RequestID: "same", Pitch: 60, Velocity: 100}
	const workers = 24
	var wg sync.WaitGroup
	results := make(chan impl.NoteSelection, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sel, err := r.Select(req)
			results <- sel
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Select error = %v, want nil", err)
		}
	}
	for sel := range results {
		if sel.PrimaryZone != 11 || !intsEqual(layerZoneIDs(sel), []int{11}) {
			t.Fatalf("concurrent selection = %+v, want zone 11", sel)
		}
	}
	if stats := r.Stats(); stats.Requests != 1 {
		t.Fatalf("stats requests = %d, want 1", stats.Requests)
	}
	next := mustSelect(t, r, impl.NoteRequest{RequestID: "next", Pitch: 60, Velocity: 100})
	if next.PrimaryZone != 12 {
		t.Fatalf("request after the concurrent burst = %d, want 12", next.PrimaryZone)
	}
}
