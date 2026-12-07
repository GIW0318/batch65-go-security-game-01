package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch65-go-game-render-03"
)

func transmissionConfig() impl.TransmissionConfig {
	return impl.TransmissionConfig{
		IncidentEnergy:     1,
		MaxScatterRadius:   16,
		MaxSamplesPerFrame: 4,
	}
}

func uniformMap(value float64, count int) []float64 {
	values := make([]float64, count)
	for i := range values {
		values[i] = value
	}
	return values
}

func newTransmissionEvaluator(t *testing.T, cfg impl.TransmissionConfig) *impl.SubsurfaceTransmissionEvaluator {
	t.Helper()
	return impl.NewSubsurfaceTransmissionEvaluator(cfg)
}

func mustThicknessMap(t *testing.T, e *impl.SubsurfaceTransmissionEvaluator, width, height int, values []float64) {
	t.Helper()
	if err := e.SetThicknessMap(width, height, values); err != nil {
		t.Fatalf("SetThicknessMap(%d, %d, %d values) failed: %v", width, height, len(values), err)
	}
}

func mustTransmissionMaterial(t *testing.T, e *impl.SubsurfaceTransmissionEvaluator, m impl.SubsurfaceMaterial) {
	t.Helper()
	if err := e.RegisterMaterial(m); err != nil {
		t.Fatalf("RegisterMaterial(%q) failed: %v", m.ID, err)
	}
}

func skinMaterial() impl.SubsurfaceMaterial {
	return impl.SubsurfaceMaterial{
		ID:             "skin",
		ScatterColor:   impl.RGB{R: 1, G: 1, B: 1},
		ScatterRadius:  4,
		ThicknessScale: 1,
	}
}

func backlitRequest() impl.SampleRequest {
	return impl.SampleRequest{
		MaterialID: "skin",
		PixelX:     0,
		PixelY:     0,
		Normal:     impl.Vec3{Z: 1},
		Light:      impl.Vec3{Z: -1},
	}
}

func mustEvaluate(t *testing.T, e *impl.SubsurfaceTransmissionEvaluator, req impl.SampleRequest) impl.TransmissionSample {
	t.Helper()
	sample, err := e.Evaluate(req)
	if err != nil {
		t.Fatalf("Evaluate(%q) failed: %v", req.MaterialID, err)
	}
	return sample
}

func within(got, want, tolerance float64) bool {
	return math.Abs(got-want) <= tolerance
}

func TestTransmissionConfigValidation(t *testing.T) {
	bad := []impl.TransmissionConfig{
		{IncidentEnergy: 0, MaxScatterRadius: 1, MaxSamplesPerFrame: 1},
		{IncidentEnergy: 1, MaxScatterRadius: 0, MaxSamplesPerFrame: 1},
		{IncidentEnergy: 1, MaxScatterRadius: 1, MaxSamplesPerFrame: 0},
		{IncidentEnergy: math.NaN(), MaxScatterRadius: 1, MaxSamplesPerFrame: 1},
	}
	for i, cfg := range bad {
		e := impl.NewSubsurfaceTransmissionEvaluator(cfg)
		if err := e.SetThicknessMap(1, 1, []float64{1}); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("configuration %d: error = %v, want ErrInvalidConfig", i, err)
		}
	}
	good := newTransmissionEvaluator(t, transmissionConfig())
	if err := good.SetThicknessMap(1, 1, []float64{1}); err != nil {
		t.Fatalf("valid configuration failed: %v", err)
	}
}

func TestThicknessMapValidation(t *testing.T) {
	e := newTransmissionEvaluator(t, transmissionConfig())
	badValues := [][]float64{nil, nil, {1, 1, 1}, {1, 1, 1, -1}, {1, 1, 1, math.NaN()}, {1, 1, 1, math.Inf(1)}}
	badWidths := []int{0, 1, 2, 2, 2, 2}
	badHeights := []int{1, 0, 2, 2, 2, 2}
	for i := range badValues {
		if err := e.SetThicknessMap(badWidths[i], badHeights[i], badValues[i]); !errors.Is(err, impl.ErrInvalidThicknessMap) {
			t.Fatalf("map %d: error = %v, want ErrInvalidThicknessMap", i, err)
		}
	}
	if err := e.SetThicknessMap(2, 2, uniformMap(1, 4)); err != nil {
		t.Fatalf("valid map failed: %v", err)
	}
	if e.ThicknessGeneration() != 1 {
		t.Fatalf("generation = %d, want 1", e.ThicknessGeneration())
	}
}

func TestThicknessGenerationIncrements(t *testing.T) {
	e := newTransmissionEvaluator(t, transmissionConfig())
	mustThicknessMap(t, e, 2, 2, uniformMap(1, 4))
	if e.ThicknessGeneration() != 1 {
		t.Fatalf("generation = %d, want 1", e.ThicknessGeneration())
	}
	mustThicknessMap(t, e, 1, 1, uniformMap(2, 1))
	if e.ThicknessGeneration() != 2 {
		t.Fatalf("generation = %d, want 2", e.ThicknessGeneration())
	}
	if err := e.SetThicknessMap(0, 0, nil); !errors.Is(err, impl.ErrInvalidThicknessMap) {
		t.Fatalf("invalid map error = %v, want ErrInvalidThicknessMap", err)
	}
	if e.ThicknessGeneration() != 2 {
		t.Fatalf("generation after rejection = %d, want 2", e.ThicknessGeneration())
	}
}

func TestRegisterMaterialValidation(t *testing.T) {
	e := newTransmissionEvaluator(t, transmissionConfig())
	invalid := []impl.SubsurfaceMaterial{
		{ScatterColor: impl.RGB{R: 1}, ScatterRadius: 1, ThicknessScale: 1},
		{ID: "wide", ScatterColor: impl.RGB{R: 1.5}, ScatterRadius: 1, ThicknessScale: 1},
		{ID: "dark", ScatterColor: impl.RGB{G: -0.1}, ScatterRadius: 1, ThicknessScale: 1},
		{ID: "negative", ScatterColor: impl.RGB{R: 1}, ScatterRadius: -1, ThicknessScale: 1},
		{ID: "scale", ScatterColor: impl.RGB{R: 1}, ScatterRadius: 1, ThicknessScale: -0.5},
		{ID: "nan", ScatterColor: impl.RGB{R: 1}, ScatterRadius: math.NaN(), ThicknessScale: 1},
	}
	for i, m := range invalid {
		if err := e.RegisterMaterial(m); !errors.Is(err, impl.ErrInvalidMaterial) {
			t.Fatalf("material %d: error = %v, want ErrInvalidMaterial", i, err)
		}
	}
	mustTransmissionMaterial(t, e, skinMaterial())
	mustTransmissionMaterial(t, e, impl.SubsurfaceMaterial{
		ID:             "leaf",
		ScatterColor:   impl.RGB{R: 0.4, G: 0.8, B: 0.2},
		ScatterRadius:  2,
		ThicknessScale: 0.5,
	})
	if e.MaterialCount() != 2 {
		t.Fatalf("MaterialCount = %d, want 2", e.MaterialCount())
	}
	if err := e.RegisterMaterial(skinMaterial()); !errors.Is(err, impl.ErrMaterialExists) {
		t.Fatalf("duplicate material error = %v, want ErrMaterialExists", err)
	}
	if e.MaterialCount() != 2 {
		t.Fatalf("MaterialCount after duplicate = %d, want 2", e.MaterialCount())
	}
}

func TestEvaluateRequiresMaterialAndMap(t *testing.T) {
	e := newTransmissionEvaluator(t, transmissionConfig())
	mustTransmissionMaterial(t, e, skinMaterial())
	if _, err := e.Evaluate(backlitRequest()); !errors.Is(err, impl.ErrNoThicknessMap) {
		t.Fatalf("evaluate without map error = %v, want ErrNoThicknessMap", err)
	}
	mustThicknessMap(t, e, 2, 2, uniformMap(1, 4))
	ghost := backlitRequest()
	ghost.MaterialID = "ghost"
	if _, err := e.Evaluate(ghost); !errors.Is(err, impl.ErrMaterialNotFound) {
		t.Fatalf("unknown material error = %v, want ErrMaterialNotFound", err)
	}
	if err := e.SubmitSamples([]impl.SampleRequest{ghost}); !errors.Is(err, impl.ErrMaterialNotFound) {
		t.Fatalf("submit unknown material error = %v, want ErrMaterialNotFound", err)
	}
	if e.PendingCount() != 0 {
		t.Fatalf("PendingCount = %d, want 0 after a rejected submission", e.PendingCount())
	}
}

func TestThicknessScalesTransmission(t *testing.T) {
	e := newTransmissionEvaluator(t, transmissionConfig())
	mustTransmissionMaterial(t, e, skinMaterial())
	mustThicknessMap(t, e, 4, 4, uniformMap(2, 16))
	thick := mustEvaluate(t, e, backlitRequest())
	if !within(thick.Transmission.R, math.Exp(-0.5), 1e-6) {
		t.Fatalf("transmission at thickness 2 = %v, want exp(-0.5)", thick.Transmission.R)
	}
	if !within(thick.PathLength, 2, 1e-9) {
		t.Fatalf("path length = %v, want 2", thick.PathLength)
	}
	mustThicknessMap(t, e, 4, 4, uniformMap(1, 16))
	thin := mustEvaluate(t, e, backlitRequest())
	if !within(thin.Transmission.R, math.Exp(-0.25), 1e-6) {
		t.Fatalf("transmission at thickness 1 = %v, want exp(-0.25)", thin.Transmission.R)
	}
	if !within(thin.PathLength, 1, 1e-9) {
		t.Fatalf("path length = %v, want 1", thin.PathLength)
	}
	if thin.Transmission.R <= thick.Transmission.R {
		t.Fatalf("thinner material transmitted %v, want more than %v", thin.Transmission.R, thick.Transmission.R)
	}
}

func TestFrontLitHasNoTransmission(t *testing.T) {
	e := newTransmissionEvaluator(t, transmissionConfig())
	mustTransmissionMaterial(t, e, skinMaterial())
	mustThicknessMap(t, e, 2, 2, uniformMap(1, 4))
	req := backlitRequest()
	req.Light = impl.Vec3{Z: 1}
	sample := mustEvaluate(t, e, req)
	if sample.Backlit {
		t.Fatal("front lit sample reported as backlit")
	}
	if sample.Transmission != (impl.RGB{}) {
		t.Fatalf("front lit transmission = %+v, want zero", sample.Transmission)
	}
	if sample.Phase != 0 {
		t.Fatalf("front lit phase = %v, want 0", sample.Phase)
	}
	if !within(sample.Diffuse.R, 1, 1e-12) || !within(sample.Diffuse.G, 1, 1e-12) {
		t.Fatalf("front lit diffuse = %+v, want the full incident energy", sample.Diffuse)
	}
}

func TestBacklitPhaseWeightsTransmission(t *testing.T) {
	e := newTransmissionEvaluator(t, transmissionConfig())
	mustTransmissionMaterial(t, e, skinMaterial())
	mustThicknessMap(t, e, 2, 2, uniformMap(1, 4))
	full := mustEvaluate(t, e, backlitRequest())
	partial := backlitRequest()
	partial.Light = impl.Vec3{X: 0.5, Z: -0.8660254037844386}
	grazing := mustEvaluate(t, e, partial)
	const phase = 0.8660254037844386
	if !within(grazing.Phase, phase, 1e-9) {
		t.Fatalf("phase = %v, want %v", grazing.Phase, phase)
	}
	if !within(grazing.Transmission.R, full.Transmission.R*phase, 1e-9) {
		t.Fatalf("grazing transmission = %v, want %v", grazing.Transmission.R, full.Transmission.R*phase)
	}
}

func TestZeroThicknessHasNoTransmission(t *testing.T) {
	e := newTransmissionEvaluator(t, transmissionConfig())
	mustTransmissionMaterial(t, e, skinMaterial())
	mustThicknessMap(t, e, 2, 2, uniformMap(0, 4))
	sample := mustEvaluate(t, e, backlitRequest())
	if sample.PathLength != 0 || sample.Transmission != (impl.RGB{}) {
		t.Fatalf("sample = %+v, want a zero path and zero transmission", sample)
	}
	if !sample.Backlit {
		t.Fatal("zero thickness sample lost its backlit flag")
	}
	if !within(sample.Diffuse.R, 1, 1e-12) {
		t.Fatalf("diffuse = %v, want the full incident energy", sample.Diffuse.R)
	}
}

func TestDiffuseAndTransmissionStayWithinEnergy(t *testing.T) {
	e := newTransmissionEvaluator(t, transmissionConfig())
	material := skinMaterial()
	material.ScatterRadius = 10
	mustTransmissionMaterial(t, e, material)
	for _, thickness := range []float64{0.001, 0.5, 3} {
		mustThicknessMap(t, e, 1, 1, uniformMap(thickness, 1))
		sample := mustEvaluate(t, e, backlitRequest())
		for _, channel := range [][2]float64{
			{sample.Transmission.R, sample.Diffuse.R},
			{sample.Transmission.G, sample.Diffuse.G},
			{sample.Transmission.B, sample.Diffuse.B},
		} {
			if channel[0] < 0 || channel[1] < 0 {
				t.Fatalf("thickness %v produced a negative channel: %v", thickness, channel)
			}
			if !within(channel[0]+channel[1], 1, 1e-9) {
				t.Fatalf("thickness %v: transmission+diffuse = %v, want the incident energy", thickness, channel[0]+channel[1])
			}
		}
		if thickness == 0.001 && sample.Diffuse.R > 1e-3 {
			t.Fatalf("near full transmission left diffuse = %v, want almost zero", sample.Diffuse.R)
		}
	}
}

func TestScatterRadiusClampedToMax(t *testing.T) {
	cfg := transmissionConfig()
	cfg.MaxScatterRadius = 1
	e := newTransmissionEvaluator(t, cfg)
	material := skinMaterial()
	material.ScatterRadius = 100
	mustTransmissionMaterial(t, e, material)
	mustThicknessMap(t, e, 1, 1, uniformMap(1, 1))
	sample := mustEvaluate(t, e, backlitRequest())
	if !within(sample.Transmission.R, math.Exp(-1), 1e-9) {
		t.Fatalf("transmission = %v, want exp(-1) from the radius cap", sample.Transmission.R)
	}
}

func TestProcessFrameHonorsSampleBudget(t *testing.T) {
	cfg := transmissionConfig()
	cfg.MaxSamplesPerFrame = 2
	e := newTransmissionEvaluator(t, cfg)
	mustTransmissionMaterial(t, e, skinMaterial())
	mustThicknessMap(t, e, 8, 8, uniformMap(1, 64))
	reqs := make([]impl.SampleRequest, 5)
	for i := range reqs {
		reqs[i] = backlitRequest()
		reqs[i].PixelX = i
	}
	if err := e.SubmitSamples(reqs); err != nil {
		t.Fatalf("SubmitSamples failed: %v", err)
	}
	if e.PendingCount() != 5 {
		t.Fatalf("PendingCount = %d, want 5", e.PendingCount())
	}
	first, err := e.ProcessFrame()
	if err != nil {
		t.Fatalf("first ProcessFrame failed: %v", err)
	}
	if first.Frame != 1 || first.Processed != 2 || first.Remaining != 3 || len(first.Samples) != 5 {
		t.Fatalf("first frame = %+v, want 2 processed and 3 remaining", first)
	}
	wantUpdated := []bool{true, true, false, false, false}
	for i, want := range wantUpdated {
		if first.Samples[i].Updated != want {
			t.Fatalf("sample %d updated = %v, want %v", i, first.Samples[i].Updated, want)
		}
	}
	second, err := e.ProcessFrame()
	if err != nil {
		t.Fatalf("second ProcessFrame failed: %v", err)
	}
	if second.Processed != 2 || second.Remaining != 1 {
		t.Fatalf("second frame = %+v, want 2 processed and 1 remaining", second)
	}
	third, err := e.ProcessFrame()
	if err != nil {
		t.Fatalf("third ProcessFrame failed: %v", err)
	}
	if third.Processed != 1 || third.Remaining != 0 {
		t.Fatalf("third frame = %+v, want 1 processed and 0 remaining", third)
	}
	if e.PendingCount() != 0 {
		t.Fatalf("PendingCount = %d, want 0", e.PendingCount())
	}
	if stats := e.Stats(); stats.Processed != 5 || stats.Frames != 3 {
		t.Fatalf("stats = %+v, want 5 processed samples over 3 frames", stats)
	}
}

func TestSnapshotRestoreContinuesCursor(t *testing.T) {
	cfg := transmissionConfig()
	cfg.MaxSamplesPerFrame = 2
	e := newTransmissionEvaluator(t, cfg)
	mustTransmissionMaterial(t, e, skinMaterial())
	mustThicknessMap(t, e, 4, 4, uniformMap(1, 16))
	reqs := make([]impl.SampleRequest, 4)
	for i := range reqs {
		reqs[i] = backlitRequest()
		reqs[i].PixelX = i
	}
	if err := e.SubmitSamples(reqs); err != nil {
		t.Fatalf("SubmitSamples failed: %v", err)
	}
	if _, err := e.ProcessFrame(); err != nil {
		t.Fatalf("first ProcessFrame failed: %v", err)
	}
	data, err := e.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newTransmissionEvaluator(t, cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.PendingCount() != 2 {
		t.Fatalf("restored pending = %d, want 2", restored.PendingCount())
	}
	original, err := e.ProcessFrame()
	if err != nil {
		t.Fatalf("original continuation failed: %v", err)
	}
	resumed, err := restored.ProcessFrame()
	if err != nil {
		t.Fatalf("restored continuation failed: %v", err)
	}
	if original.Processed != 2 || original.Remaining != 0 || resumed.Processed != 2 || resumed.Remaining != 0 {
		t.Fatalf("continuation = %+v vs %+v, want two processed samples each", original, resumed)
	}
	for i := range original.Samples {
		if !original.Samples[i].Updated || !resumed.Samples[i].Updated {
			t.Fatalf("sample %d was not marked updated", i)
		}
		if !within(original.Samples[i].Transmission.R, resumed.Samples[i].Transmission.R, 1e-9) {
			t.Fatalf("sample %d transmission = %v vs %v", i, original.Samples[i].Transmission.R, resumed.Samples[i].Transmission.R)
		}
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	cfg := transmissionConfig()
	cfg.MaxSamplesPerFrame = 2
	e := newTransmissionEvaluator(t, cfg)
	mustTransmissionMaterial(t, e, skinMaterial())
	mustThicknessMap(t, e, 2, 2, uniformMap(1, 4))
	reqs := []impl.SampleRequest{backlitRequest(), backlitRequest(), backlitRequest()}
	reqs[1].PixelX = 1
	reqs[2].PixelY = 1
	if err := e.SubmitSamples(reqs); err != nil {
		t.Fatalf("SubmitSamples failed: %v", err)
	}
	if _, err := e.ProcessFrame(); err != nil {
		t.Fatalf("ProcessFrame failed: %v", err)
	}
	if err := e.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := e.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if e.PendingCount() != 1 {
		t.Fatalf("pending after bad restore = %d, want 1", e.PendingCount())
	}
	if stats := e.Stats(); stats.Frames != 1 {
		t.Fatalf("frames after bad restore = %d, want 1", stats.Frames)
	}
	res, err := e.ProcessFrame()
	if err != nil {
		t.Fatalf("continuation after bad restore failed: %v", err)
	}
	if res.Processed != 1 || res.Remaining != 0 {
		t.Fatalf("continuation = %+v, want the remaining sample", res)
	}
}

func TestStatsAndReset(t *testing.T) {
	cfg := transmissionConfig()
	cfg.MaxSamplesPerFrame = 2
	e := newTransmissionEvaluator(t, cfg)
	mustTransmissionMaterial(t, e, skinMaterial())
	mustTransmissionMaterial(t, e, impl.SubsurfaceMaterial{
		ID:             "leaf",
		ScatterColor:   impl.RGB{R: 0.4, G: 0.8, B: 0.2},
		ScatterRadius:  2,
		ThicknessScale: 0.5,
	})
	mustThicknessMap(t, e, 2, 2, uniformMap(1, 4))
	if err := e.SubmitSamples([]impl.SampleRequest{backlitRequest(), backlitRequest()}); err != nil {
		t.Fatalf("SubmitSamples failed: %v", err)
	}
	if _, err := e.ProcessFrame(); err != nil {
		t.Fatalf("ProcessFrame failed: %v", err)
	}
	stats := e.Stats()
	if stats.Materials != 2 || stats.Pending != 0 || stats.Processed != 2 || stats.Frames != 1 || stats.ThicknessGeneration != 1 {
		t.Fatalf("stats = %+v, want two materials and two processed samples", stats)
	}
	if err := e.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	cleared := e.Stats()
	if cleared.Materials != 0 || cleared.Pending != 0 || cleared.Processed != 0 || cleared.Frames != 0 || cleared.ThicknessGeneration != 0 {
		t.Fatalf("stats after reset = %+v, want zero", cleared)
	}
	if e.MaterialCount() != 0 || e.PendingCount() != 0 {
		t.Fatalf("counts after reset = %d/%d, want zero", e.MaterialCount(), e.PendingCount())
	}
	if e.Config() != cfg {
		t.Fatalf("Config after reset = %+v, want %+v", e.Config(), cfg)
	}
}
