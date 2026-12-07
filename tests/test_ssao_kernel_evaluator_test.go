package task

import (
	"errors"
	"math"
	"reflect"
	"testing"

	impl "gsb/batch65-go-game-render-07"
)

func ssaoApprox(got, want float64) bool {
	return math.Abs(got-want) <= 1e-9
}

func ssaoConfig() impl.SsaoConfig {
	return impl.SsaoConfig{
		Radius:             0.5,
		Intensity:          2,
		MaxSamplesPerPixel: 4,
		MaxPixelsPerFrame:  64,
		BlurRadius:         1,
		DepthRange:         1,
		BackgroundDepth:    -1,
	}
}

func mustSetKernel(t *testing.T, e *impl.SsaoKernelEvaluator, samples []impl.KernelSample) {
	t.Helper()
	if err := e.SetKernel(samples); err != nil {
		t.Fatalf("SetKernel failed: %v", err)
	}
}

func flatDepth(width, height int, value float64) []float64 {
	depth := make([]float64, width*height)
	for i := range depth {
		depth[i] = value
	}
	return depth
}

func TestRotationQuarterDependsOnPixelAndFrame(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(impl.SsaoConfig{})
	cases := []struct {
		x, y, frame, want int
	}{
		{0, 0, 0, 0},
		{1, 0, 0, 1},
		{0, 0, 1, 1},
		{2, 3, 1, 2},
		{3, 3, 2, 0},
	}
	for _, c := range cases {
		if got := e.RotationQuarter(c.x, c.y, c.frame); got != c.want {
			t.Fatalf("RotationQuarter(%d,%d,%d) = %d, want %d", c.x, c.y, c.frame, got, c.want)
		}
	}
}

func TestSetKernelValidatesHemisphereSamples(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	if err := e.SetKernel(nil); !errors.Is(err, impl.ErrInvalidKernel) {
		t.Fatalf("empty kernel error = %v, want ErrInvalidKernel", err)
	}
	if err := e.SetKernel([]impl.KernelSample{{OffsetX: 1, DepthBias: 0.2}}); !errors.Is(err, impl.ErrInvalidKernel) {
		t.Fatalf("positive bias error = %v, want ErrInvalidKernel", err)
	}
	valid := []impl.KernelSample{
		{OffsetX: 1, OffsetY: 0, DepthBias: -0.2},
		{OffsetX: 0, OffsetY: 1, DepthBias: -0.3},
	}
	mustSetKernel(t, e, valid)
	got := e.Kernel()
	if !reflect.DeepEqual(got, valid) {
		t.Fatalf("Kernel = %+v, want %+v", got, valid)
	}
	got[0].OffsetX = 99
	if e.Kernel()[0].OffsetX != 1 {
		t.Fatal("mutating the returned kernel changed the stored kernel")
	}
}

func TestEvaluateRejectsInvalidFramesAndMissingKernel(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	if _, err := e.Evaluate(impl.SsaoFrame{Width: 1, Height: 1, Depth: []float64{1}}); !errors.Is(err, impl.ErrNoKernel) {
		t.Fatalf("no kernel error = %v, want ErrNoKernel", err)
	}
	mustSetKernel(t, e, []impl.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	if _, err := e.Evaluate(impl.SsaoFrame{Width: 2, Height: 2, Depth: []float64{1, 1, 1}}); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("short depth error = %v, want ErrInvalidFrame", err)
	}
	if _, err := e.Evaluate(impl.SsaoFrame{Width: 1, Height: 1, Depth: []float64{math.NaN()}}); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("nan depth error = %v, want ErrInvalidFrame", err)
	}
}

func TestEvaluateFlatPlaneHasNoOcclusion(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	mustSetKernel(t, e, []impl.KernelSample{
		{OffsetX: 1, OffsetY: 0, DepthBias: -0.2},
		{OffsetX: 0, OffsetY: 1, DepthBias: -0.3},
	})
	frame := impl.SsaoFrame{FrameID: 0, Width: 4, Height: 4, Depth: flatDepth(4, 4, 1)}
	result, err := e.Evaluate(frame)
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if result.Width != 4 || result.Height != 4 {
		t.Fatalf("result size = %dx%d, want 4x4", result.Width, result.Height)
	}
	for i, got := range result.Occlusion {
		if !ssaoApprox(got, 0) {
			t.Fatalf("flat plane pixel %d = %v, want no occlusion", i, got)
		}
		if !result.Evaluated[i] {
			t.Fatalf("flat plane pixel %d was not evaluated", i)
		}
	}
}

func TestEvaluateCountsOnlySamplesWithinDepthRange(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	mustSetKernel(t, e, []impl.KernelSample{
		{OffsetX: 1, OffsetY: 0, DepthBias: -0.2},
		{OffsetX: 0, OffsetY: 1, DepthBias: -0.2},
	})
	depth := flatDepth(4, 4, 1)
	depth[1] = 0.6 // neighbour to the right of pixel (0,0)
	frame := impl.SsaoFrame{FrameID: 0, Width: 4, Height: 4, Depth: depth}
	result, err := e.Evaluate(frame)
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	got, ok := e.OcclusionAt(result, 0, 0)
	if !ok || !ssaoApprox(got, 1) {
		t.Fatalf("occlusion at (0,0) = %v/%v, want 1 from one of two samples times intensity 2", got, ok)
	}
}

func TestEvaluateRespectsSamplesPerPixel(t *testing.T) {
	cfg := ssaoConfig()
	cfg.MaxSamplesPerPixel = 1
	e := impl.NewSsaoKernelEvaluator(cfg)
	mustSetKernel(t, e, []impl.KernelSample{
		{OffsetX: 1, OffsetY: 0, DepthBias: -0.2},
		{OffsetX: 0, OffsetY: 1, DepthBias: -0.2},
	})
	depth := flatDepth(4, 4, 1)
	depth[4] = 0.5 // only the second sample would be occluded
	frame := impl.SsaoFrame{FrameID: 0, Width: 4, Height: 4, Depth: depth}
	result, err := e.Evaluate(frame)
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if got, _ := e.OcclusionAt(result, 0, 0); !ssaoApprox(got, 0) {
		t.Fatalf("occlusion at (0,0) = %v, want 0 because only the first sample may be used", got)
	}
}

func TestEvaluateRespectsPixelBudget(t *testing.T) {
	cfg := ssaoConfig()
	cfg.MaxPixelsPerFrame = 2
	e := impl.NewSsaoKernelEvaluator(cfg)
	mustSetKernel(t, e, []impl.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	frame := impl.SsaoFrame{FrameID: 0, Width: 2, Height: 2, Depth: flatDepth(2, 2, 1)}
	result, err := e.Evaluate(frame)
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	wantEvaluated := []bool{true, true, false, false}
	if !reflect.DeepEqual(result.Evaluated, wantEvaluated) {
		t.Fatalf("Evaluated = %v, want %v", result.Evaluated, wantEvaluated)
	}
	if stats := e.Stats(); stats.BudgetSkipped != 2 || stats.PixelsEvaluated != 2 {
		t.Fatalf("Stats = %+v, want two evaluated and two skipped pixels", stats)
	}
}

func TestBlurAveragesNeighboursWithinDepthRange(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	frame := impl.SsaoFrame{FrameID: 0, Width: 3, Height: 1, Depth: []float64{1, 1, 1}}
	result := impl.SsaoResult{
		FrameID:   0,
		Width:     3,
		Height:    1,
		Occlusion: []float64{0, 1, 1},
		Evaluated: []bool{true, true, true},
	}
	out, err := e.Blur(frame, result)
	if err != nil {
		t.Fatalf("Blur failed: %v", err)
	}
	want := []float64{1, 0.5, 1}
	for i := range want {
		if !ssaoApprox(out.Occlusion[i], want[i]) {
			t.Fatalf("blurred pixel %d = %v, want %v", i, out.Occlusion[i], want[i])
		}
	}
}

func TestBlurWeightsNeighboursByDepthDifference(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	frame := impl.SsaoFrame{FrameID: 0, Width: 3, Height: 1, Depth: []float64{1, 1, 1.5}}
	result := impl.SsaoResult{
		FrameID:   0,
		Width:     3,
		Height:    1,
		Occlusion: []float64{0, 0, 1},
		Evaluated: []bool{true, true, true},
	}
	out, err := e.Blur(frame, result)
	if err != nil {
		t.Fatalf("Blur failed: %v", err)
	}
	if got := out.Occlusion[1]; !ssaoApprox(got, 1.0/3.0) {
		t.Fatalf("blurred centre = %v, want 1/3 from weights 1 and 0.5", got)
	}
	if got := out.Occlusion[0]; !ssaoApprox(got, 0) {
		t.Fatalf("blurred left = %v, want 0", got)
	}
}

func TestOcclusionAtAndLastResult(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	mustSetKernel(t, e, []impl.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	frame := impl.SsaoFrame{FrameID: 3, Width: 2, Height: 2, Depth: flatDepth(2, 2, 1)}
	result, err := e.Evaluate(frame)
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if got, ok := e.OcclusionAt(result, 0, 0); !ok || got != 0 {
		t.Fatalf("OcclusionAt(0,0) = %v/%v, want 0/true", got, ok)
	}
	if _, ok := e.OcclusionAt(result, 9, 9); ok {
		t.Fatal("OcclusionAt accepted an out-of-range pixel")
	}
	last, ok := e.LastResult()
	if !ok || !reflect.DeepEqual(last, result) {
		t.Fatalf("LastResult = %+v/%v, want %+v", last, ok, result)
	}
}

func TestStatsCountPixelsAndSamples(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	mustSetKernel(t, e, []impl.KernelSample{
		{OffsetX: 1, OffsetY: 0, DepthBias: -0.2},
		{OffsetX: 0, OffsetY: 1, DepthBias: -0.3},
	})
	frame := impl.SsaoFrame{FrameID: 1, Width: 3, Height: 2, Depth: flatDepth(3, 2, 1)}
	if _, err := e.Evaluate(frame); err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	stats := e.Stats()
	if stats.Frames != 1 || stats.PixelsEvaluated != 6 || stats.SamplesTaken != 12 {
		t.Fatalf("Stats = %+v, want one frame, six pixels and twelve samples", stats)
	}
}

func TestSnapshotRestorePreservesKernelAndResult(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	mustSetKernel(t, e, []impl.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	if _, err := e.Evaluate(impl.SsaoFrame{FrameID: 2, Width: 2, Height: 2, Depth: flatDepth(2, 2, 1)}); err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	data, err := e.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSsaoKernelEvaluator(impl.SsaoConfig{Radius: 9})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(restored.Kernel(), e.Kernel()) {
		t.Fatalf("restored kernel = %+v, want %+v", restored.Kernel(), e.Kernel())
	}
	if restored.Stats() != e.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), e.Stats())
	}
	want, _ := e.LastResult()
	got, ok := restored.LastResult()
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("restored result = %+v/%v, want %+v", got, ok, want)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	mustSetKernel(t, e, []impl.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	if _, err := e.Evaluate(impl.SsaoFrame{FrameID: 1, Width: 2, Height: 2, Depth: flatDepth(2, 2, 1)}); err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	before := e.Stats()
	if err := e.Restore([]byte("not-an-ssao-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if e.Stats() != before || len(e.Kernel()) != 1 {
		t.Fatalf("state after malformed restore = %+v kernel %d, want %+v kernel 1", e.Stats(), len(e.Kernel()), before)
	}
}

func TestEvaluateIsDeterministic(t *testing.T) {
	e := impl.NewSsaoKernelEvaluator(ssaoConfig())
	mustSetKernel(t, e, []impl.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	depth := flatDepth(3, 3, 1)
	depth[1] = 0.6
	frame := impl.SsaoFrame{FrameID: 4, Width: 3, Height: 3, Depth: depth}
	first, err := e.Evaluate(frame)
	if err != nil {
		t.Fatalf("first Evaluate failed: %v", err)
	}
	second, err := e.Evaluate(frame)
	if err != nil {
		t.Fatalf("second Evaluate failed: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("two evaluations of the same frame differ: %+v vs %+v", first, second)
	}
}

func TestIntensityScalesOcclusion(t *testing.T) {
	cfg := ssaoConfig()
	cfg.Intensity = 0.5
	e := impl.NewSsaoKernelEvaluator(cfg)
	mustSetKernel(t, e, []impl.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	depth := flatDepth(2, 2, 1)
	depth[1] = 0.6
	result, err := e.Evaluate(impl.SsaoFrame{FrameID: 0, Width: 2, Height: 2, Depth: depth})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if got, _ := e.OcclusionAt(result, 0, 0); !ssaoApprox(got, 0.5) {
		t.Fatalf("occlusion at (0,0) = %v, want 0.5", got)
	}
}
