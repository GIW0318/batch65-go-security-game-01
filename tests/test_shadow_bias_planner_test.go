package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch65-go-game-render-05"
)

func shadowConfig() impl.ShadowBiasConfig {
	return impl.ShadowBiasConfig{MaxSlopeFactor: 8}
}

func sunLight() impl.ShadowLight {
	return impl.ShadowLight{
		ID:             "sun",
		Resolution:     1024,
		Coverage:       1024,
		Direction:      impl.Vec3{Z: -1},
		MaxTotalOffset: 10,
		MaxDepthOffset: 10,
		NormalTexels:   1,
		DepthTexels:    1,
	}
}

func newBiasPlanner(t *testing.T, cfg impl.ShadowBiasConfig) *impl.ShadowBiasPlanner {
	t.Helper()
	return impl.NewShadowBiasPlanner(cfg)
}

func mustBiasLight(t *testing.T, p *impl.ShadowBiasPlanner, l impl.ShadowLight) {
	t.Helper()
	if err := p.RegisterLight(l); err != nil {
		t.Fatalf("RegisterLight(%q) failed: %v", l.ID, err)
	}
}

func mustBiasReceiver(t *testing.T, p *impl.ShadowBiasPlanner, r impl.ShadowReceiver) {
	t.Helper()
	if err := p.RegisterReceiver(r); err != nil {
		t.Fatalf("RegisterReceiver(%q) failed: %v", r.ID, err)
	}
}

func mustBiasEntry(t *testing.T, p *impl.ShadowBiasPlanner, id string) impl.BiasEntry {
	t.Helper()
	entry, err := p.PlanReceiver(id)
	if err != nil {
		t.Fatalf("PlanReceiver(%q) failed: %v", id, err)
	}
	return entry
}

func mustPlanAll(t *testing.T, p *impl.ShadowBiasPlanner) []impl.BiasEntry {
	t.Helper()
	entries, err := p.PlanAll()
	if err != nil {
		t.Fatalf("PlanAll failed: %v", err)
	}
	return entries
}

func parallelReceiver(id, lightID string) impl.ShadowReceiver {
	return impl.ShadowReceiver{ID: id, LightID: lightID, Normal: impl.Vec3{Z: 1}}
}

func biasWithin(got, want, tolerance float64) bool {
	return math.Abs(got-want) <= tolerance
}

func TestConfigAndLightValidation(t *testing.T) {
	badConfigs := []impl.ShadowBiasConfig{
		{MaxSlopeFactor: 0},
		{MaxSlopeFactor: -1},
		{MaxSlopeFactor: math.NaN()},
	}
	for i, cfg := range badConfigs {
		p := impl.NewShadowBiasPlanner(cfg)
		if err := p.RegisterLight(sunLight()); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("config %d: error = %v, want ErrInvalidConfig", i, err)
		}
	}
	p := newBiasPlanner(t, shadowConfig())
	noID := sunLight()
	noID.ID = " "
	noResolution := sunLight()
	noResolution.ID = "no-resolution"
	noResolution.Resolution = 0
	noCoverage := sunLight()
	noCoverage.ID = "no-coverage"
	noCoverage.Coverage = 0
	zeroDirection := sunLight()
	zeroDirection.ID = "zero-direction"
	zeroDirection.Direction = impl.Vec3{}
	noTotal := sunLight()
	noTotal.ID = "no-total"
	noTotal.MaxTotalOffset = 0
	negativeDepth := sunLight()
	negativeDepth.ID = "negative-depth"
	negativeDepth.MaxDepthOffset = -1
	negativeNormalTexels := sunLight()
	negativeNormalTexels.ID = "negative-normal"
	negativeNormalTexels.NormalTexels = -1
	negativeDepthTexels := sunLight()
	negativeDepthTexels.ID = "negative-texels"
	negativeDepthTexels.DepthTexels = -1
	for i, l := range []impl.ShadowLight{
		noID, noResolution, noCoverage, zeroDirection, noTotal, negativeDepth, negativeNormalTexels, negativeDepthTexels,
	} {
		if err := p.RegisterLight(l); !errors.Is(err, impl.ErrInvalidLight) {
			t.Fatalf("light %d: error = %v, want ErrInvalidLight", i, err)
		}
	}
	mustBiasLight(t, p, sunLight())
	if err := p.RegisterLight(sunLight()); !errors.Is(err, impl.ErrLightExists) {
		t.Fatalf("duplicate light error = %v, want ErrLightExists", err)
	}
	if p.LightCount() != 1 {
		t.Fatalf("LightCount = %d, want 1", p.LightCount())
	}
}

func TestRegisterReceiverValidation(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	mustBiasLight(t, p, sunLight())
	if err := p.RegisterReceiver(impl.ShadowReceiver{ID: " ", LightID: "sun", Normal: impl.Vec3{Z: 1}}); !errors.Is(err, impl.ErrInvalidReceiver) {
		t.Fatalf("blank receiver error = %v, want ErrInvalidReceiver", err)
	}
	if err := p.RegisterReceiver(impl.ShadowReceiver{ID: "r1", LightID: "moon", Normal: impl.Vec3{Z: 1}}); !errors.Is(err, impl.ErrLightNotFound) {
		t.Fatalf("unknown light error = %v, want ErrLightNotFound", err)
	}
	if err := p.RegisterReceiver(impl.ShadowReceiver{ID: "r2", LightID: "sun"}); !errors.Is(err, impl.ErrInvalidReceiver) {
		t.Fatalf("zero normal error = %v, want ErrInvalidReceiver", err)
	}
	if err := p.RegisterReceiver(impl.ShadowReceiver{ID: "r3", LightID: "sun", Normal: impl.Vec3{Z: 1}, Position: impl.Vec3{X: math.NaN()}}); !errors.Is(err, impl.ErrInvalidReceiver) {
		t.Fatalf("NaN position error = %v, want ErrInvalidReceiver", err)
	}
	mustBiasReceiver(t, p, parallelReceiver("r1", "sun"))
	if err := p.RegisterReceiver(parallelReceiver("r1", "sun")); !errors.Is(err, impl.ErrReceiverExists) {
		t.Fatalf("duplicate receiver error = %v, want ErrReceiverExists", err)
	}
	if p.ReceiverCount() != 1 {
		t.Fatalf("ReceiverCount = %d, want 1", p.ReceiverCount())
	}
}

func TestTexelScaleFromResolution(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	low := sunLight()
	low.ID = "low"
	low.Resolution = 1024
	low.Coverage = 100
	high := sunLight()
	high.ID = "high"
	high.Resolution = 4096
	high.Coverage = 100
	mustBiasLight(t, p, low)
	mustBiasLight(t, p, high)
	lowScale, err := p.TexelScale("low")
	if err != nil {
		t.Fatalf("TexelScale(low) failed: %v", err)
	}
	highScale, err := p.TexelScale("high")
	if err != nil {
		t.Fatalf("TexelScale(high) failed: %v", err)
	}
	if !biasWithin(lowScale, 100.0/1024.0, 1e-15) {
		t.Fatalf("low texel scale = %v, want %v", lowScale, 100.0/1024.0)
	}
	if !biasWithin(highScale, 100.0/4096.0, 1e-15) {
		t.Fatalf("high texel scale = %v, want %v", highScale, 100.0/4096.0)
	}
	if !biasWithin(lowScale, 4*highScale, 1e-15) {
		t.Fatalf("low scale = %v, want four times %v", lowScale, highScale)
	}
	if _, err := p.TexelScale("moon"); !errors.Is(err, impl.ErrLightNotFound) {
		t.Fatalf("unknown light scale error = %v, want ErrLightNotFound", err)
	}
}

func TestSlopeFactorFromAngle(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	mustBiasLight(t, p, sunLight())
	mustBiasReceiver(t, p, parallelReceiver("parallel", "sun"))
	mustBiasReceiver(t, p, impl.ShadowReceiver{ID: "half", LightID: "sun", Normal: impl.Vec3{X: 0.8660254037844386, Z: 0.5}})
	mustBiasReceiver(t, p, impl.ShadowReceiver{ID: "grazing", LightID: "sun", Normal: impl.Vec3{X: 0.99498743710662, Z: 0.1}})
	parallel, err := p.SlopeFactor("sun", "parallel")
	if err != nil {
		t.Fatalf("SlopeFactor(parallel) failed: %v", err)
	}
	if !biasWithin(parallel, 1, 1e-9) {
		t.Fatalf("parallel slope = %v, want 1", parallel)
	}
	half, err := p.SlopeFactor("sun", "half")
	if err != nil {
		t.Fatalf("SlopeFactor(half) failed: %v", err)
	}
	if !biasWithin(half, 2, 1e-9) {
		t.Fatalf("half slope = %v, want 2", half)
	}
	grazing, err := p.SlopeFactor("sun", "grazing")
	if err != nil {
		t.Fatalf("SlopeFactor(grazing) failed: %v", err)
	}
	if !biasWithin(grazing, 8, 1e-9) {
		t.Fatalf("grazing slope = %v, want the configured cap 8", grazing)
	}
	if _, err := p.SlopeFactor("moon", "parallel"); !errors.Is(err, impl.ErrLightNotFound) {
		t.Fatalf("unknown light slope error = %v, want ErrLightNotFound", err)
	}
	if _, err := p.SlopeFactor("sun", "ghost"); !errors.Is(err, impl.ErrReceiverNotFound) {
		t.Fatalf("unknown receiver slope error = %v, want ErrReceiverNotFound", err)
	}
	moon := sunLight()
	moon.ID = "moon"
	mustBiasLight(t, p, moon)
	mustBiasReceiver(t, p, parallelReceiver("moon-receiver", "moon"))
	if _, err := p.SlopeFactor("sun", "moon-receiver"); !errors.Is(err, impl.ErrReceiverNotFound) {
		t.Fatalf("cross light slope error = %v, want ErrReceiverNotFound", err)
	}
}

func TestLowResolutionGetsLargerOffset(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	low := sunLight()
	low.ID = "low"
	low.Resolution = 1024
	low.Coverage = 100
	high := sunLight()
	high.ID = "high"
	high.Resolution = 4096
	high.Coverage = 100
	mustBiasLight(t, p, low)
	mustBiasLight(t, p, high)
	mustBiasReceiver(t, p, parallelReceiver("low-receiver", "low"))
	mustBiasReceiver(t, p, parallelReceiver("high-receiver", "high"))
	lowEntry := mustBiasEntry(t, p, "low-receiver")
	highEntry := mustBiasEntry(t, p, "high-receiver")
	if lowEntry.TexelScale <= highEntry.TexelScale {
		t.Fatalf("texel scales = %v/%v, want the low resolution larger", lowEntry.TexelScale, highEntry.TexelScale)
	}
	if !biasWithin(lowEntry.NormalOffset, 4*highEntry.NormalOffset, 1e-12) {
		t.Fatalf("normal offsets = %v/%v, want a fourfold difference", lowEntry.NormalOffset, highEntry.NormalOffset)
	}
	if !biasWithin(lowEntry.DepthOffset, 4*highEntry.DepthOffset, 1e-12) {
		t.Fatalf("depth offsets = %v/%v, want a fourfold difference", lowEntry.DepthOffset, highEntry.DepthOffset)
	}
}

func TestNormalOffsetSurvivesTotalCap(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	light := sunLight()
	light.ID = "tight"
	light.Resolution = 1000
	light.Coverage = 1000
	light.MaxTotalOffset = 0.5
	light.MaxDepthOffset = 10
	light.NormalTexels = 1
	light.DepthTexels = 10
	mustBiasLight(t, p, light)
	mustBiasReceiver(t, p, parallelReceiver("receiver", "tight"))
	entry := mustBiasEntry(t, p, "receiver")
	if !biasWithin(entry.NormalOffset, 1, 1e-12) {
		t.Fatalf("normal offset = %v, want 1", entry.NormalOffset)
	}
	if entry.DepthOffset != 0 {
		t.Fatalf("depth offset = %v, want 0 when the normal offset consumes the total cap", entry.DepthOffset)
	}
	if !biasWithin(entry.TotalOffset, entry.NormalOffset, 1e-12) {
		t.Fatalf("total offset = %v, want the uncompressed normal offset %v", entry.TotalOffset, entry.NormalOffset)
	}
	if entry.TotalOffset <= light.MaxTotalOffset {
		t.Fatalf("total offset = %v, want it above the cap %v because the normal offset is preserved", entry.TotalOffset, light.MaxTotalOffset)
	}
}

func TestDepthOffsetCompressedToTotalCap(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	light := sunLight()
	light.ID = "compressed"
	light.Resolution = 1000
	light.Coverage = 1000
	light.MaxTotalOffset = 3
	light.MaxDepthOffset = 10
	light.NormalTexels = 1
	light.DepthTexels = 5
	mustBiasLight(t, p, light)
	mustBiasReceiver(t, p, parallelReceiver("receiver", "compressed"))
	entry := mustBiasEntry(t, p, "receiver")
	if !biasWithin(entry.NormalOffset, 1, 1e-12) {
		t.Fatalf("normal offset = %v, want 1", entry.NormalOffset)
	}
	if !biasWithin(entry.DepthOffset, 2, 1e-12) {
		t.Fatalf("depth offset = %v, want the remaining allowance 2", entry.DepthOffset)
	}
	if !biasWithin(entry.TotalOffset, 3, 1e-12) {
		t.Fatalf("total offset = %v, want the total cap 3", entry.TotalOffset)
	}
}

func TestDepthOffsetCappedSeparately(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	light := sunLight()
	light.ID = "shallow"
	light.Resolution = 1000
	light.Coverage = 1000
	light.MaxTotalOffset = 100
	light.MaxDepthOffset = 3
	light.NormalTexels = 1
	light.DepthTexels = 5
	mustBiasLight(t, p, light)
	mustBiasReceiver(t, p, parallelReceiver("receiver", "shallow"))
	entry := mustBiasEntry(t, p, "receiver")
	if !biasWithin(entry.DepthOffset, 3, 1e-12) {
		t.Fatalf("depth offset = %v, want the depth cap 3", entry.DepthOffset)
	}
	if !biasWithin(entry.TotalOffset, 4, 1e-12) {
		t.Fatalf("total offset = %v, want 4", entry.TotalOffset)
	}
}

func TestPlanAllKeepsOrderAndCaches(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	mustBiasLight(t, p, sunLight())
	for _, id := range []string{"r1", "r2", "r3"} {
		mustBiasReceiver(t, p, parallelReceiver(id, "sun"))
	}
	first := mustPlanAll(t, p)
	if len(first) != 3 {
		t.Fatalf("entries = %d, want 3", len(first))
	}
	for i, want := range []string{"r1", "r2", "r3"} {
		if first[i].ReceiverID != want || first[i].LightID != "sun" || first[i].Generation != 1 {
			t.Fatalf("entry %d = %+v, want receiver %q of generation 1", i, first[i], want)
		}
	}
	if stats := p.Stats(); stats.Planned != 3 {
		t.Fatalf("planned = %d, want 3", stats.Planned)
	}
	second := mustPlanAll(t, p)
	if len(second) != len(first) {
		t.Fatalf("second plan entries = %d, want %d", len(second), len(first))
	}
	for i := range first {
		if second[i] != first[i] {
			t.Fatalf("entry %d changed on the cached pass: %+v vs %+v", i, second[i], first[i])
		}
	}
	if stats := p.Stats(); stats.Planned != 3 {
		t.Fatalf("planned after cached pass = %d, want 3", stats.Planned)
	}
	stored, ok := p.Entry("r2")
	if !ok || stored != first[1] {
		t.Fatalf("Entry(r2) = %+v/%v, want %+v", stored, ok, first[1])
	}
}

func TestUpdateLightInvalidatesEntries(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	mustBiasLight(t, p, sunLight())
	for _, id := range []string{"r1", "r2", "r3"} {
		mustBiasReceiver(t, p, parallelReceiver(id, "sun"))
	}
	before := mustPlanAll(t, p)
	updated := sunLight()
	updated.Resolution = 2048
	generation, err := p.UpdateLight(updated)
	if err != nil {
		t.Fatalf("UpdateLight failed: %v", err)
	}
	if generation != 2 {
		t.Fatalf("generation = %d, want 2", generation)
	}
	if _, ok := p.Entry("r1"); ok {
		t.Fatal("Entry(r1) survived the light update")
	}
	if stats := p.Stats(); stats.Invalidations != 1 {
		t.Fatalf("invalidations = %d, want 1", stats.Invalidations)
	}
	after := mustPlanAll(t, p)
	if len(after) != 3 {
		t.Fatalf("entries = %d, want 3", len(after))
	}
	for i := range after {
		if after[i].Generation != 2 {
			t.Fatalf("entry %d = %+v, want generation 2", i, after[i])
		}
		if !biasWithin(after[i].NormalOffset, before[i].NormalOffset/2, 1e-12) {
			t.Fatalf("entry %d normal offset = %v, want half of %v", i, after[i].NormalOffset, before[i].NormalOffset)
		}
	}
	if stats := p.Stats(); stats.Planned != 6 {
		t.Fatalf("planned = %d, want 6 after the rebuild", stats.Planned)
	}
	if _, err := p.UpdateLight(impl.ShadowLight{ID: "moon"}); !errors.Is(err, impl.ErrLightNotFound) {
		t.Fatalf("unknown light update error = %v, want ErrLightNotFound", err)
	}
	invalid := sunLight()
	invalid.Coverage = 0
	if _, err := p.UpdateLight(invalid); !errors.Is(err, impl.ErrInvalidLight) {
		t.Fatalf("invalid light update error = %v, want ErrInvalidLight", err)
	}
	stored, ok := p.Entry("r1")
	if !ok || stored.Generation != 2 {
		t.Fatalf("entry after rejected update = %+v/%v, want generation 2 preserved", stored, ok)
	}
}

func TestUnknownReceiverLookups(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	mustBiasLight(t, p, sunLight())
	if _, err := p.PlanReceiver("ghost"); !errors.Is(err, impl.ErrReceiverNotFound) {
		t.Fatalf("unknown receiver plan error = %v, want ErrReceiverNotFound", err)
	}
	if _, err := p.PlanReceiver(" "); !errors.Is(err, impl.ErrReceiverNotFound) {
		t.Fatalf("blank receiver plan error = %v, want ErrReceiverNotFound", err)
	}
}

func TestDeterminismAcrossInstances(t *testing.T) {
	first := newBiasPlanner(t, shadowConfig())
	second := newBiasPlanner(t, shadowConfig())
	lights := []impl.ShadowLight{sunLight()}
	moon := sunLight()
	moon.ID = "moon"
	moon.Resolution = 2048
	moon.Coverage = 512
	lights = append(lights, moon)
	for _, p := range []*impl.ShadowBiasPlanner{first, second} {
		for _, l := range lights {
			mustBiasLight(t, p, l)
		}
		mustBiasReceiver(t, p, parallelReceiver("r1", "sun"))
		mustBiasReceiver(t, p, impl.ShadowReceiver{ID: "r2", LightID: "moon", Normal: impl.Vec3{X: 0.7071067811865476, Z: 0.7071067811865476}})
		mustBiasReceiver(t, p, impl.ShadowReceiver{ID: "r3", LightID: "sun", Normal: impl.Vec3{X: 0.5, Z: 0.8660254037844386}})
	}
	a := mustPlanAll(t, first)
	b := mustPlanAll(t, second)
	if len(a) != len(b) {
		t.Fatalf("entry counts = %d/%d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("entry %d = %+v vs %+v, want identical values", i, a[i], b[i])
		}
	}
}

func TestSnapshotRestorePreservesTables(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	mustBiasLight(t, p, sunLight())
	for _, id := range []string{"r1", "r2"} {
		mustBiasReceiver(t, p, parallelReceiver(id, "sun"))
	}
	mustPlanAll(t, p)
	updated := sunLight()
	updated.Resolution = 2048
	if _, err := p.UpdateLight(updated); err != nil {
		t.Fatalf("UpdateLight failed: %v", err)
	}
	mustPlanAll(t, p)
	before, ok := p.Entry("r1")
	if !ok {
		t.Fatal("Entry(r1) missing before the snapshot")
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBiasPlanner(t, shadowConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	after, ok := restored.Entry("r1")
	if !ok || after != before {
		t.Fatalf("restored Entry(r1) = %+v/%v, want %+v", after, ok, before)
	}
	stats := restored.Stats()
	if stats.Lights != 1 || stats.Receivers != 2 || stats.Planned != 4 || stats.Invalidations != 1 {
		t.Fatalf("restored stats = %+v, want one light, two receivers, four plans and one invalidation", stats)
	}
	generation, err := restored.UpdateLight(updated)
	if err != nil {
		t.Fatalf("UpdateLight after restore failed: %v", err)
	}
	if generation != 3 {
		t.Fatalf("generation after restore = %d, want 3", generation)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	mustBiasLight(t, p, sunLight())
	mustBiasReceiver(t, p, parallelReceiver("r1", "sun"))
	before := mustBiasEntry(t, p, "r1")
	if err := p.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := p.Entry("r1")
	if !ok || after != before {
		t.Fatalf("Entry(r1) after bad restore = %+v/%v, want %+v", after, ok, before)
	}
	if stats := p.Stats(); stats.Planned != 1 {
		t.Fatalf("planned after bad restore = %d, want 1", stats.Planned)
	}
}

func TestStatsAndReset(t *testing.T) {
	p := newBiasPlanner(t, shadowConfig())
	mustBiasLight(t, p, sunLight())
	moon := sunLight()
	moon.ID = "moon"
	mustBiasLight(t, p, moon)
	mustBiasReceiver(t, p, parallelReceiver("r1", "sun"))
	mustBiasReceiver(t, p, parallelReceiver("r2", "sun"))
	mustBiasReceiver(t, p, parallelReceiver("r3", "moon"))
	mustPlanAll(t, p)
	stats := p.Stats()
	if stats.Lights != 2 || stats.Receivers != 3 || stats.Planned != 3 || stats.Invalidations != 0 {
		t.Fatalf("stats = %+v, want two lights, three receivers and three plans", stats)
	}
	updated := sunLight()
	updated.Resolution = 2048
	if _, err := p.UpdateLight(updated); err != nil {
		t.Fatalf("UpdateLight failed: %v", err)
	}
	mustPlanAll(t, p)
	if stats := p.Stats(); stats.Planned != 5 || stats.Invalidations != 1 {
		t.Fatalf("stats after rebuild = %+v, want five plans and one invalidation", stats)
	}
	if err := p.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if p.LightCount() != 0 || p.ReceiverCount() != 0 {
		t.Fatalf("counts after reset = %d/%d, want zero", p.LightCount(), p.ReceiverCount())
	}
	if _, ok := p.Entry("r1"); ok {
		t.Fatal("Entry(r1) survived the reset")
	}
	if stats := p.Stats(); stats.Lights != 0 || stats.Receivers != 0 || stats.Planned != 0 || stats.Invalidations != 0 {
		t.Fatalf("stats after reset = %+v, want zero", stats)
	}
}
