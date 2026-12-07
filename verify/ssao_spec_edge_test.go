package verify_test

import (
	"errors"
	"math"
	"reflect"
	"testing"

	task "gsb/batch65-go-game-render-07"
)

func edgeConfig() task.SsaoConfig {
	return task.SsaoConfig{
		Radius:             0.5,
		Intensity:          1,
		MaxSamplesPerPixel: 8,
		MaxPixelsPerFrame:  64,
		BlurRadius:         1,
		DepthRange:         1,
		BackgroundDepth:    -1,
	}
}

func mustKernel(t *testing.T, e *task.SsaoKernelEvaluator, samples []task.KernelSample) {
	t.Helper()
	if err := e.SetKernel(samples); err != nil {
		t.Fatalf("SetKernel: %v", err)
	}
}

func TestEdgeRotationNormalisesNegativeArguments(t *testing.T) {
	e := task.NewSsaoKernelEvaluator(task.SsaoConfig{})
	cases := map[[3]int]int{
		{0, 0, 0}:   0,
		{-1, 0, 0}:  3,
		{0, -1, 0}:  3,
		{0, 0, -1}:  3,
		{-1, -1, 0}: 2,
		{-2, 0, 0}:  2,
		{1, 2, 3}:   2,
		{4, 0, 0}:   0,
	}
	for args, want := range cases {
		if got := e.RotationQuarter(args[0], args[1], args[2]); got != want {
			t.Fatalf("RotationQuarter%v = %d, want %d", args, got, want)
		}
	}
}

func TestEdgeKernelDegeneracyAndCopy(t *testing.T) {
	e := task.NewSsaoKernelEvaluator(edgeConfig())
	if err := e.SetKernel([]task.KernelSample{{}}); !errors.Is(err, task.ErrInvalidKernel) {
		t.Fatalf("zero sample error = %v, want ErrInvalidKernel", err)
	}
	if err := e.SetKernel([]task.KernelSample{
		{OffsetX: 0, OffsetY: 0, DepthBias: 0},
		{OffsetX: 0, OffsetY: 0, DepthBias: 0},
	}); !errors.Is(err, task.ErrInvalidKernel) {
		t.Fatalf("all-degenerate kernel error = %v, want ErrInvalidKernel", err)
	}
	valid := []task.KernelSample{
		{OffsetX: 0, OffsetY: 0, DepthBias: -0.1},
		{OffsetX: 1, OffsetY: 0, DepthBias: 0},
	}
	mustKernel(t, e, valid)
	got := e.Kernel()
	if !reflect.DeepEqual(got, valid) {
		t.Fatalf("Kernel copy = %+v, want %+v", got, valid)
	}
	got[0].DepthBias = -99
	if e.Kernel()[0].DepthBias != -0.1 {
		t.Fatal("Kernel() did not return an independent copy")
	}
}

func TestEdgeFrameValidation(t *testing.T) {
	e := task.NewSsaoKernelEvaluator(edgeConfig())
	mustKernel(t, e, []task.KernelSample{{OffsetX: 1, DepthBias: -0.1}})
	badFrames := []task.SsaoFrame{
		{Width: 0, Height: 1, Depth: []float64{1}},
		{Width: 1, Height: -1, Depth: []float64{1}},
		{Width: 2, Height: 2, Depth: []float64{1, 1, 1}},
		{Width: 1, Height: 1, Depth: []float64{math.NaN()}},
		{Width: 1, Height: 1, Depth: []float64{math.Inf(1)}},
		{Width: 1, Height: 1, Depth: []float64{math.Inf(-1)}},
		{Width: 1, Height: 1, Depth: []float64{-0.01}},
	}
	for i, frame := range badFrames {
		if _, err := e.Evaluate(frame); !errors.Is(err, task.ErrInvalidFrame) {
			t.Fatalf("bad frame %d error = %v, want ErrInvalidFrame", i, err)
		}
	}
}

func TestEdgeSampleCapZeroMeansNoSampling(t *testing.T) {
	cfg := edgeConfig()
	cfg.MaxSamplesPerPixel = 0
	e := task.NewSsaoKernelEvaluator(cfg)
	mustKernel(t, e, []task.KernelSample{
		{OffsetX: 1, DepthBias: -0.2},
		{OffsetX: 0, OffsetY: 1, DepthBias: -0.2},
	})
	frame := task.SsaoFrame{Width: 2, Height: 2, Depth: []float64{1, 0.5, 1, 1}}
	result, err := e.Evaluate(frame)
	if err != nil {
		t.Fatal(err)
	}
	for i, value := range result.Occlusion {
		if value != 0 || !result.Evaluated[i] {
			t.Fatalf("pixel %d = %v evaluated=%v, want 0/true with no samples", i, value, result.Evaluated[i])
		}
	}
	stats := e.Stats()
	if stats.SamplesTaken != 0 || stats.PixelsEvaluated != 4 {
		t.Fatalf("stats = %+v, want 4 evaluated and 0 samples", stats)
	}
}

func TestEdgePixelBudgetZeroSkipsAll(t *testing.T) {
	cfg := edgeConfig()
	cfg.MaxPixelsPerFrame = 0
	e := task.NewSsaoKernelEvaluator(cfg)
	mustKernel(t, e, []task.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	frame := task.SsaoFrame{Width: 2, Height: 2, Depth: []float64{1, 1, 1, 1}}
	result, err := e.Evaluate(frame)
	if err != nil {
		t.Fatal(err)
	}
	wantEvaluated := []bool{false, false, false, false}
	if !reflect.DeepEqual(result.Evaluated, wantEvaluated) {
		t.Fatalf("Evaluated = %v, want all false", result.Evaluated)
	}
	for _, value := range result.Occlusion {
		if value != 0 {
			t.Fatalf("skipped pixel occlusion = %v, want 0", value)
		}
	}
	stats := e.Stats()
	if stats.PixelsEvaluated != 0 || stats.BudgetSkipped != 4 || stats.SamplesTaken != 0 {
		t.Fatalf("stats = %+v, want 0 evaluated / 4 skipped / 0 samples", stats)
	}
}

func TestEdgeRadiusBoundaryAndOutOfRange(t *testing.T) {
	// Exact binary fractions keep the inclusive radius boundary exact:
	// centre depth 1.0 + bias -0.25 -> sample depth 0.75; neighbour depth
	// 0.5 -> delta 0.25 == Radius 0.25.
	boundaryCfg := edgeConfig()
	boundaryCfg.Radius = 0.25
	boundaryCfg.Intensity = 1
	boundary := task.NewSsaoKernelEvaluator(boundaryCfg)
	mustKernel(t, boundary, []task.KernelSample{{OffsetX: 1, OffsetY: 0, DepthBias: -0.25}})
	boundaryFrame := task.SsaoFrame{FrameID: 0, Width: 2, Height: 1, Depth: []float64{1, 0.5}}
	boundaryResult, err := boundary.Evaluate(boundaryFrame)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := boundary.OcclusionAt(boundaryResult, 0, 0); math.Abs(got-1) > 1e-12 {
		t.Fatalf("boundary occlusion = %v, want 1 (delta == radius inclusive)", got)
	}

	// delta 0.5 > Radius 0.25: the sample is zero occlusion, not full.
	beyondCfg := edgeConfig()
	beyondCfg.Radius = 0.25
	beyond := task.NewSsaoKernelEvaluator(beyondCfg)
	mustKernel(t, beyond, []task.KernelSample{{OffsetX: 1, OffsetY: 0, DepthBias: -0.25}})
	beyondFrame := task.SsaoFrame{FrameID: 0, Width: 2, Height: 1, Depth: []float64{1, 0.25}}
	beyondResult, err := beyond.Evaluate(beyondFrame)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := beyond.OcclusionAt(beyondResult, 0, 0); got != 0 {
		t.Fatalf("beyond-radius occlusion = %v, want 0", got)
	}

	// Single pixel: the rotated sample lands out of bounds; it still counts
	// in the pixel's sample total.
	oobCfg := edgeConfig()
	oob := task.NewSsaoKernelEvaluator(oobCfg)
	mustKernel(t, oob, []task.KernelSample{{OffsetX: 1, OffsetY: 0, DepthBias: -0.2}})
	solo := task.SsaoFrame{FrameID: 0, Width: 1, Height: 1, Depth: []float64{1}}
	if _, err := oob.Evaluate(solo); err != nil {
		t.Fatal(err)
	}
	if stats := oob.Stats(); stats.SamplesTaken != 1 {
		t.Fatalf("OOB SamplesTaken = %d, want 1", stats.SamplesTaken)
	}
}

func TestEdgeIntensityZeroKillsOcclusionButSamplesCount(t *testing.T) {
	cfg := edgeConfig()
	cfg.Intensity = 0
	e := task.NewSsaoKernelEvaluator(cfg)
	mustKernel(t, e, []task.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	frame := task.SsaoFrame{Width: 2, Height: 1, Depth: []float64{1, 0.6}}
	result, err := e.Evaluate(frame)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range result.Occlusion {
		if value != 0 {
			t.Fatalf("intensity zero occlusion = %v, want all zero", value)
		}
	}
	if stats := e.Stats(); stats.SamplesTaken != 2 {
		t.Fatalf("SamplesTaken = %d, want 2 despite zero intensity", stats.SamplesTaken)
	}
}

func TestEdgeBlurZeroWeightsAndUnevaluatedNeighbours(t *testing.T) {
	cfg := edgeConfig()
	cfg.DepthRange = 1
	e := task.NewSsaoKernelEvaluator(cfg)

	// All neighbour depth differences exceed the range -> every weight zero:
	// raw values must be preserved (no division by zero).
	frame := task.SsaoFrame{Width: 2, Height: 1, Depth: []float64{0, 10}}
	result := task.SsaoResult{
		Width:     2,
		Height:    1,
		Occlusion: []float64{0.5, 0.9},
		Evaluated: []bool{true, true},
	}
	out, err := e.Blur(frame, result)
	if err != nil {
		t.Fatal(err)
	}
	if out.Occlusion[0] != 0.5 || out.Occlusion[1] != 0.9 {
		t.Fatalf("zero-weight blur = %v, want preserved [0.5 0.9]", out.Occlusion)
	}

	// Unevaluated centre keeps its value and is excluded as a neighbour.
	frame3 := task.SsaoFrame{Width: 3, Height: 1, Depth: []float64{1, 1, 1}}
	result3 := task.SsaoResult{
		Width:     3,
		Height:    1,
		Occlusion: []float64{0, 1, 5},
		Evaluated: []bool{true, true, false},
	}
	out3, err := e.Blur(frame3, result3)
	if err != nil {
		t.Fatal(err)
	}
	want := []float64{1, 0, 5}
	for i := range want {
		if math.Abs(out3.Occlusion[i]-want[i]) > 1e-12 {
			t.Fatalf("unevaluated-aware blur[%d] = %v, want %v (full %v)", i, out3.Occlusion[i], want[i], out3.Occlusion)
		}
	}
}

func TestEdgeSnapshotRejectsBadPayloadsWithoutMutation(t *testing.T) {
	e := task.NewSsaoKernelEvaluator(edgeConfig())
	mustKernel(t, e, []task.KernelSample{{OffsetX: 1, DepthBias: -0.2}})
	frame := task.SsaoFrame{FrameID: 11, Width: 2, Height: 2, Depth: []float64{1, 1, 1, 1}}
	if _, err := e.Evaluate(frame); err != nil {
		t.Fatal(err)
	}
	beforeStats := e.Stats()
	bad := [][]byte{
		nil,
		{},
		[]byte("not-an-ssao-snapshot"),
		[]byte(`{}`),
		[]byte(`{"magic":"unknown","version":1}`),
		[]byte(`{"magic":"gsb/batch65-go-game-render-07/ssao-snapshot","version":99}`),
		[]byte(`{"magic":"gsb/batch65-go-game-render-07/ssao-snapshot","version":1,"kernel":[]}`),
	}
	for i, payload := range bad {
		if err := e.Restore(payload); !errors.Is(err, task.ErrBadSnapshot) {
			t.Fatalf("bad payload %d error = %v, want ErrBadSnapshot", i, err)
		}
		if e.Stats() != beforeStats || len(e.Kernel()) != 1 {
			t.Fatalf("state mutated after bad payload %d: stats=%+v kernel=%d", i, e.Stats(), len(e.Kernel()))
		}
		if last, ok := e.LastResult(); !ok || last.FrameID != 11 {
			t.Fatalf("last result lost after bad payload %d: %+v ok=%v", i, last, ok)
		}
	}
}

func TestEdgeRestoreRoundTripThenEvaluateDoesNotReplay(t *testing.T) {
	cfg := edgeConfig()
	e := task.NewSsaoKernelEvaluator(cfg)
	kernel := []task.KernelSample{
		{OffsetX: 1, OffsetY: 0, DepthBias: -0.2},
		{OffsetX: 0, OffsetY: 1, DepthBias: -0.3},
	}
	mustKernel(t, e, kernel)
	frame := task.SsaoFrame{FrameID: 7, Width: 2, Height: 2, Depth: []float64{1, 0.6, 1, 1}}
	if _, err := e.Evaluate(frame); err != nil {
		t.Fatal(err)
	}
	snapshotStats := e.Stats()
	data, err := e.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	restored := task.NewSsaoKernelEvaluator(task.SsaoConfig{Radius: 99})
	if err := restored.Restore(data); err != nil {
		t.Fatal(err)
	}
	if restored.Stats() != snapshotStats {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), snapshotStats)
	}
	if !reflect.DeepEqual(restored.Kernel(), kernel) {
		t.Fatalf("restored kernel mismatch: %+v", restored.Kernel())
	}
	last, ok := restored.LastResult()
	if !ok || last.FrameID != 7 || len(last.Occlusion) != 4 {
		t.Fatalf("restored last result = %+v ok=%v", last, ok)
	}
	if restored.Config() != cfg {
		t.Fatalf("restored config = %+v, want snapshot config %+v", restored.Config(), cfg)
	}

	// A fresh evaluation after restore must add exactly one frame's worth of
	// counts; the restored snapshot must not be replayed.
	if _, err := restored.Evaluate(frame); err != nil {
		t.Fatal(err)
	}
	stats := restored.Stats()
	if stats.Frames != snapshotStats.Frames+1 {
		t.Fatalf("Frames = %d, want %d (no replay)", stats.Frames, snapshotStats.Frames+1)
	}
	if stats.SamplesTaken != snapshotStats.SamplesTaken+4*len(kernel) {
		t.Fatalf("SamplesTaken = %d, want %d + %d", stats.SamplesTaken, snapshotStats.SamplesTaken, 4*len(kernel))
	}
}
