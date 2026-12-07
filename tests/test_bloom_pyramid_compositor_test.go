package task

import (
	"errors"
	"math"
	"reflect"
	"testing"

	impl "gsb/batch65-go-game-render-06"
)

func bloomApprox(got, want float64) bool {
	return math.Abs(got-want) <= 1e-9
}

func mustPublishBloom(t *testing.T, c *impl.BloomPyramidCompositor, frame impl.BloomFrame) {
	t.Helper()
	if err := c.Publish(frame); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
}

func TestKneeWeightQuadraticRamp(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{Threshold: 0.5, KneeWidth: 0.4, ClipCeiling: 8})
	if got := c.KneeWeight(0.2); got != 0 {
		t.Fatalf("KneeWeight(0.2) = %v, want 0", got)
	}
	if got := c.KneeWeight(0.7); !bloomApprox(got, 0.25) {
		t.Fatalf("KneeWeight(0.7) = %v, want 0.25", got)
	}
	if got := c.KneeWeight(0.9); !bloomApprox(got, 1) {
		t.Fatalf("KneeWeight(0.9) = %v, want 1", got)
	}
	if got := c.KneeWeight(1.5); !bloomApprox(got, 1) {
		t.Fatalf("KneeWeight(1.5) = %v, want 1", got)
	}
}

func TestThresholdFrameAppliesSoftKneeAndCeiling(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0.5,
		KneeWidth:         0.4,
		ClipCeiling:       1.0,
		MaxLevels:         1,
		MaxPixelsPerFrame: 16,
		LevelWeights:      []float64{1},
	})
	frame := impl.BloomFrame{Width: 3, Height: 1, Luma: []float64{0.3, 0.7, 1.3}}
	level, err := c.ThresholdFrame(frame)
	if err != nil {
		t.Fatalf("ThresholdFrame failed: %v", err)
	}
	if level.Index != 0 || level.Width != 3 || level.Height != 1 || !bloomApprox(level.Weight, 1) {
		t.Fatalf("level header = %+v, want index 0, size 3x1, weight 1", level)
	}
	want := []float64{0, 0.05, 0.5}
	for i := range want {
		if !bloomApprox(level.Pixels[i], want[i]) {
			t.Fatalf("level pixel %d = %v, want %v", i, level.Pixels[i], want[i])
		}
	}
}

func TestThresholdFrameRejectsInvalidFrames(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0.5,
		KneeWidth:         0.4,
		ClipCeiling:       1,
		MaxLevels:         1,
		MaxPixelsPerFrame: 16,
	})
	cases := []impl.BloomFrame{
		{Width: 0, Height: 1, Luma: []float64{1}},
		{Width: 2, Height: 2, Luma: []float64{1, 2}},
		{Width: 1, Height: 1, Luma: []float64{math.NaN()}},
		{Width: 1, Height: 1, Luma: []float64{-1}},
	}
	for i, frame := range cases {
		if _, err := c.ThresholdFrame(frame); !errors.Is(err, impl.ErrInvalidFrame) {
			t.Fatalf("case %d error = %v, want ErrInvalidFrame", i, err)
		}
	}
	if err := c.Publish(impl.BloomFrame{Width: 1, Height: 1, Luma: []float64{1}}); err != nil {
		t.Fatalf("valid frame rejected: %v", err)
	}
}

func TestBuildPyramidDownsamplesByAveragingFourTexels(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0,
		KneeWidth:         0,
		ClipCeiling:       100,
		MaxLevels:         4,
		MaxPixelsPerFrame: 64,
		LevelWeights:      []float64{1, 1, 1, 1},
	})
	luma := make([]float64, 16)
	for i := range luma {
		luma[i] = float64(i + 1)
	}
	levels, err := c.BuildPyramid(impl.BloomFrame{Width: 4, Height: 4, Luma: luma})
	if err != nil {
		t.Fatalf("BuildPyramid failed: %v", err)
	}
	if len(levels) != 3 {
		t.Fatalf("levels = %d, want 3", len(levels))
	}
	if levels[1].Width != 2 || levels[1].Height != 2 {
		t.Fatalf("level 1 size = %dx%d, want 2x2", levels[1].Width, levels[1].Height)
	}
	if !bloomApprox(levels[1].Pixels[0], 3.5) || !bloomApprox(levels[1].Pixels[3], 13.5) {
		t.Fatalf("level 1 pixels = %v, want first 3.5 and last 13.5", levels[1].Pixels)
	}
	if levels[2].Width != 1 || levels[2].Height != 1 || !bloomApprox(levels[2].Pixels[0], 8.5) {
		t.Fatalf("level 2 = %+v, want 1x1 with 8.5", levels[2])
	}
}

func TestBuildPyramidStopsBelowTwoByTwo(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0,
		KneeWidth:         0,
		ClipCeiling:       100,
		MaxLevels:         5,
		MaxPixelsPerFrame: 64,
		LevelWeights:      []float64{1, 1, 1, 1, 1},
	})
	levels, err := c.BuildPyramid(impl.BloomFrame{Width: 3, Height: 1, Luma: []float64{1, 2, 3}})
	if err != nil {
		t.Fatalf("BuildPyramid failed: %v", err)
	}
	if len(levels) != 1 {
		t.Fatalf("levels = %d, want 1 because the next level would be 1x0", len(levels))
	}
	if levels[0].Width != 3 || levels[0].Height != 1 {
		t.Fatalf("level 0 size = %dx%d, want 3x1", levels[0].Width, levels[0].Height)
	}
}

func TestBuildPyramidRespectsLevelBudget(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0,
		KneeWidth:         0,
		ClipCeiling:       100,
		MaxLevels:         2,
		MaxPixelsPerFrame: 64,
		LevelWeights:      []float64{1, 1},
	})
	luma := []float64{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}
	levels, err := c.BuildPyramid(impl.BloomFrame{Width: 4, Height: 4, Luma: luma})
	if err != nil {
		t.Fatalf("BuildPyramid failed: %v", err)
	}
	if len(levels) != 2 {
		t.Fatalf("levels = %d, want 2 under the level budget", len(levels))
	}
	if levels[0].Width != 4 || levels[1].Width != 2 {
		t.Fatalf("level widths = %d/%d, want 4/2", levels[0].Width, levels[1].Width)
	}
}

func TestComposeNormalizesByWeightSum(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0.5,
		KneeWidth:         0,
		ClipCeiling:       10,
		MaxLevels:         3,
		MaxPixelsPerFrame: 64,
		LevelWeights:      []float64{1, 1, 2},
	})
	luma := make([]float64, 16)
	for i := range luma {
		luma[i] = 1.5
	}
	out, err := c.Compose(impl.BloomFrame{Width: 4, Height: 4, Luma: luma})
	if err != nil {
		t.Fatalf("Compose failed: %v", err)
	}
	if out.Width != 4 || out.Height != 4 {
		t.Fatalf("composed size = %dx%d, want 4x4", out.Width, out.Height)
	}
	for i, got := range out.Luma {
		if !bloomApprox(got, 1) {
			t.Fatalf("composed pixel %d = %v, want 1 after dividing by weight sum 4", i, got)
		}
	}
}

func TestComposeUpsamplesCoarseLevels(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0.5,
		KneeWidth:         0,
		ClipCeiling:       10,
		MaxLevels:         2,
		MaxPixelsPerFrame: 64,
		LevelWeights:      []float64{2, 2},
	})
	frame := impl.BloomFrame{Width: 2, Height: 2, Luma: []float64{1.5, 1.5, 1.5, 2.5}}
	out, err := c.Compose(frame)
	if err != nil {
		t.Fatalf("Compose failed: %v", err)
	}
	want := []float64{1.125, 1.125, 1.125, 1.625}
	for i := range want {
		if !bloomApprox(out.Luma[i], want[i]) {
			t.Fatalf("composed pixel %d = %v, want %v", i, out.Luma[i], want[i])
		}
	}
}

func TestComposeRejectsInvalidAndOverBudgetFrames(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0.5,
		KneeWidth:         0.2,
		ClipCeiling:       10,
		MaxLevels:         2,
		MaxPixelsPerFrame: 4,
		LevelWeights:      []float64{1, 1},
	})
	if _, err := c.Compose(impl.BloomFrame{Width: 1, Height: 1}); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("missing luma error = %v, want ErrInvalidFrame", err)
	}
	if _, err := c.Compose(impl.BloomFrame{Width: 3, Height: 3, Luma: make([]float64, 9)}); !errors.Is(err, impl.ErrFrameBudget) {
		t.Fatalf("over budget error = %v, want ErrFrameBudget", err)
	}
}

func TestPublishStoresWholeFrameAndCopiesSlices(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0,
		KneeWidth:         0,
		ClipCeiling:       100,
		MaxLevels:         1,
		MaxPixelsPerFrame: 16,
		LevelWeights:      []float64{1},
	})
	frame := impl.BloomFrame{Width: 2, Height: 2, Luma: []float64{1, 2, 3, 4}}
	mustPublishBloom(t, c, frame)
	current, ok := c.Current()
	if !ok || current.Width != 2 || current.Height != 2 {
		t.Fatalf("Current = %+v/%v, want a 2x2 frame", current, ok)
	}
	for i, want := range []float64{1, 2, 3, 4} {
		if !bloomApprox(current.Luma[i], want) {
			t.Fatalf("published pixel %d = %v, want %v", i, current.Luma[i], want)
		}
	}
	frame.Luma[0] = 99
	if got, _ := c.Current(); !bloomApprox(got.Luma[0], 1) {
		t.Fatalf("mutating the input changed the stored frame: %v", got.Luma[0])
	}
	current.Luma[0] = 42
	if got, _ := c.Current(); !bloomApprox(got.Luma[0], 1) {
		t.Fatalf("mutating the returned frame changed the stored frame: %v", got.Luma[0])
	}
}

func TestPublishRejectsOverBudgetFrameAtomically(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0,
		KneeWidth:         0,
		ClipCeiling:       100,
		MaxLevels:         1,
		MaxPixelsPerFrame: 4,
		LevelWeights:      []float64{1},
	})
	first := impl.BloomFrame{Width: 2, Height: 2, Luma: []float64{1, 1, 1, 1}}
	mustPublishBloom(t, c, first)
	big := impl.BloomFrame{Width: 3, Height: 3, Luma: make([]float64, 9)}
	if err := c.Publish(big); !errors.Is(err, impl.ErrFrameBudget) {
		t.Fatalf("over budget publish error = %v, want ErrFrameBudget", err)
	}
	current, ok := c.Current()
	if !ok || current.Width != 2 || current.Height != 2 {
		t.Fatalf("Current after rejected publish = %+v/%v, want the earlier 2x2 frame", current, ok)
	}
	for i, got := range current.Luma {
		if !bloomApprox(got, 1) {
			t.Fatalf("pixel %d after rejected publish = %v, want 1", i, got)
		}
	}
}

func TestLevelsExposeLastPublishedPyramid(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0,
		KneeWidth:         0,
		ClipCeiling:       100,
		MaxLevels:         2,
		MaxPixelsPerFrame: 64,
		LevelWeights:      []float64{1, 1},
	})
	luma := make([]float64, 16)
	for i := range luma {
		luma[i] = 2
	}
	mustPublishBloom(t, c, impl.BloomFrame{Width: 4, Height: 4, Luma: luma})
	levels, ok := c.Levels()
	if !ok || len(levels) != 2 {
		t.Fatalf("Levels = %d/%v, want 2 levels", len(levels), ok)
	}
	if levels[0].Width != 4 || levels[1].Width != 2 || levels[1].Height != 2 {
		t.Fatalf("level sizes = %dx%d and %dx%d, want 4x4 and 2x2",
			levels[0].Width, levels[0].Height, levels[1].Width, levels[1].Height)
	}
	if !bloomApprox(levels[1].Weight, 1) {
		t.Fatalf("level 1 weight = %v, want 1", levels[1].Weight)
	}
}

func TestStatsCountFramesLevelsAndPixels(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0,
		KneeWidth:         0,
		ClipCeiling:       100,
		MaxLevels:         1,
		MaxPixelsPerFrame: 16,
		LevelWeights:      []float64{1},
	})
	frame := impl.BloomFrame{Width: 2, Height: 2, Luma: []float64{1, 1, 1, 1}}
	mustPublishBloom(t, c, frame)
	mustPublishBloom(t, c, frame)
	stats := c.Stats()
	if stats.Frames != 2 || stats.LevelsBuilt != 2 || stats.PixelsRead != 8 {
		t.Fatalf("Stats = %+v, want two frames, two levels and eight pixels", stats)
	}
}

func TestSnapshotRestorePreservesPublishedFrame(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0,
		KneeWidth:         0,
		ClipCeiling:       100,
		MaxLevels:         2,
		MaxPixelsPerFrame: 16,
		LevelWeights:      []float64{1, 1},
	})
	frame := impl.BloomFrame{Width: 2, Height: 2, Luma: []float64{1, 2, 3, 4}}
	mustPublishBloom(t, c, frame)
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewBloomPyramidCompositor(impl.BloomConfig{Threshold: 9, MaxLevels: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(restored.Config(), c.Config()) {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), c.Config())
	}
	got, ok := restored.Current()
	want, _ := c.Current()
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("restored current = %+v/%v, want %+v", got, ok, want)
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	c := impl.NewBloomPyramidCompositor(impl.BloomConfig{
		Threshold:         0,
		KneeWidth:         0,
		ClipCeiling:       100,
		MaxLevels:         1,
		MaxPixelsPerFrame: 16,
		LevelWeights:      []float64{1},
	})
	mustPublishBloom(t, c, impl.BloomFrame{Width: 1, Height: 1, Luma: []float64{3}})
	before, _ := c.Current()
	if err := c.Restore([]byte("not-a-bloom-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := c.Current()
	if !ok || !reflect.DeepEqual(after, before) {
		t.Fatalf("current after malformed restore = %+v/%v, want %+v", after, ok, before)
	}
}
