package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch65-go-game-render-09"
)

func fadeConfig() impl.FadeConfig {
	return impl.FadeConfig{FadeDistance: 0.8, MaxSamplesPerFrame: 4, BackgroundDepth: -1}
}

func flatFadeDepth(width, height int, value float64) []float64 {
	depth := make([]float64, width*height)
	for i := range depth {
		depth[i] = value
	}
	return depth
}

func mustBeginFadeFrame(t *testing.T, f *impl.SoftParticleDepthFader, frame impl.DepthFrame) {
	t.Helper()
	if err := f.BeginFrame(frame); err != nil {
		t.Fatalf("BeginFrame failed: %v", err)
	}
}

func TestBeginFrameValidatesDepthBuffer(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	bad := []impl.DepthFrame{
		{FrameID: 1, Width: 0, Height: 1, Depth: []float64{1}},
		{FrameID: 1, Width: 2, Height: 2, Depth: []float64{1}},
	}
	for i, frame := range bad {
		if err := f.BeginFrame(frame); !errors.Is(err, impl.ErrInvalidFrame) {
			t.Fatalf("case %d error = %v, want ErrInvalidFrame", i, err)
		}
	}
	if err := f.BeginFrame(impl.DepthFrame{FrameID: 1, Width: 2, Height: 2, Depth: []float64{1, 1, 1, 1}}); err != nil {
		t.Fatalf("valid frame rejected: %v", err)
	}
	if got := f.FrameID(); got != 1 {
		t.Fatalf("FrameID = %d, want 1", got)
	}
}

func TestFadeAtHalfDistanceHalvesOpacity(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	result, err := f.Fade(impl.ParticleFragment{ID: 1, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8})
	if err != nil {
		t.Fatalf("Fade failed: %v", err)
	}
	if result.Discarded || !result.Sampled {
		t.Fatalf("result = %+v, want a sampled non-discarded fragment", result)
	}
	if result.FadeFactor != 0.5 || result.Opacity != 0.4 {
		t.Fatalf("factor/opacity = %v/%v, want 0.5/0.4", result.FadeFactor, result.Opacity)
	}
}

func TestFadeBehindSurfaceDiscardsFragment(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	result, err := f.Fade(impl.ParticleFragment{ID: 1, X: 1, Y: 1, Depth: 2.5, Opacity: 0.8})
	if err != nil {
		t.Fatalf("Fade failed: %v", err)
	}
	if !result.Discarded || result.Opacity != 0 || result.FadeFactor != 0 {
		t.Fatalf("result = %+v, want a discarded fragment with zero opacity", result)
	}
}

func TestFadeBeyondDistanceKeepsOpacity(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	result, err := f.Fade(impl.ParticleFragment{ID: 1, X: 1, Y: 1, Depth: 0.5, Opacity: 0.7})
	if err != nil {
		t.Fatalf("Fade failed: %v", err)
	}
	if result.Discarded || result.FadeFactor != 1 || result.Opacity != 0.7 {
		t.Fatalf("result = %+v, want factor 1 and original opacity 0.7", result)
	}
}

func TestFadeRequiresLoadedFrame(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	if _, err := f.Fade(impl.ParticleFragment{ID: 1, X: 0, Y: 0, Depth: 1, Opacity: 1}); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("fade without frame error = %v, want ErrNoFrame", err)
	}
}

func TestFadeValidatesFragmentFields(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	bad := []impl.ParticleFragment{
		{ID: 1, X: 0, Y: 0, Depth: 1, Opacity: 1.2},
		{ID: 2, X: 0, Y: 0, Depth: -1, Opacity: 0.5},
		{ID: 3, X: 3, Y: 0, Depth: 1, Opacity: 0.5},
		{ID: 4, X: 0, Y: -1, Depth: 1, Opacity: 0.5},
	}
	for i, frag := range bad {
		if _, err := f.Fade(frag); !errors.Is(err, impl.ErrInvalidFragment) {
			t.Fatalf("case %d error = %v, want ErrInvalidFragment", i, err)
		}
	}
	if used := f.SamplesUsed(); used != 0 {
		t.Fatalf("SamplesUsed after rejected fragments = %d, want 0", used)
	}
}

func TestFadeBudgetMarksExtraFragmentsUnsampled(t *testing.T) {
	cfg := fadeConfig()
	cfg.MaxSamplesPerFrame = 2
	f := impl.NewSoftParticleDepthFader(cfg)
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	if _, err := f.Fade(impl.ParticleFragment{ID: 1, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8}); err != nil {
		t.Fatalf("first fade failed: %v", err)
	}
	if _, err := f.Fade(impl.ParticleFragment{ID: 2, X: 1, Y: 1, Depth: 1.7, Opacity: 0.8}); err != nil {
		t.Fatalf("second fade failed: %v", err)
	}
	third, err := f.Fade(impl.ParticleFragment{ID: 3, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8})
	if err != nil {
		t.Fatalf("third fade failed: %v", err)
	}
	if third.Sampled || third.Opacity != 0.8 || third.FadeFactor != 1 {
		t.Fatalf("third result = %+v, want unsampled original opacity", third)
	}
	if used := f.SamplesUsed(); used != 2 {
		t.Fatalf("SamplesUsed = %d, want 2", used)
	}
	if stats := f.Stats(); stats.Skipped != 1 {
		t.Fatalf("Stats.Skipped = %d, want 1", stats.Skipped)
	}
}

func TestFadeBatchAllocatesSlotsByFragmentID(t *testing.T) {
	cfg := fadeConfig()
	cfg.MaxSamplesPerFrame = 2
	f := impl.NewSoftParticleDepthFader(cfg)
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	batch := []impl.ParticleFragment{
		{ID: 3, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8},
		{ID: 1, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8},
		{ID: 2, X: 1, Y: 1, Depth: 1.7, Opacity: 0.8},
	}
	results, err := f.FadeBatch(batch)
	if err != nil {
		t.Fatalf("FadeBatch failed: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3", len(results))
	}
	for i, wantID := range []int{1, 2, 3} {
		if results[i].FragmentID != wantID {
			t.Fatalf("result %d id = %d, want %d", i, results[i].FragmentID, wantID)
		}
	}
	if !results[0].Sampled || !results[1].Sampled || results[2].Sampled {
		t.Fatalf("sampled flags = %v/%v/%v, want true/true/false by fragment identifier",
			results[0].Sampled, results[1].Sampled, results[2].Sampled)
	}
}

func TestFadeIsIdempotentPerFragment(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	frag := impl.ParticleFragment{ID: 1, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8}
	first, err := f.Fade(frag)
	if err != nil {
		t.Fatalf("first fade failed: %v", err)
	}
	second, err := f.Fade(frag)
	if err != nil {
		t.Fatalf("second fade failed: %v", err)
	}
	if first != second {
		t.Fatalf("second result = %+v, want %+v", second, first)
	}
	if used := f.SamplesUsed(); used != 1 {
		t.Fatalf("SamplesUsed = %d, want 1", used)
	}
}

func TestFadeBatchRejectsInvalidBatchAtomically(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	batch := []impl.ParticleFragment{
		{ID: 1, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8},
		{ID: 2, X: 1, Y: 1, Depth: 1.6, Opacity: -0.1},
	}
	if _, err := f.FadeBatch(batch); !errors.Is(err, impl.ErrInvalidFragment) {
		t.Fatalf("invalid batch error = %v, want ErrInvalidFragment", err)
	}
	if used := f.SamplesUsed(); used != 0 {
		t.Fatalf("SamplesUsed after rejected batch = %d, want 0", used)
	}
	if _, ok := f.Result(1); ok {
		t.Fatal("rejected batch cached a result")
	}
}

func TestSceneDepthAtAndFrameID(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	depth := flatFadeDepth(3, 3, 2)
	depth[4] = 1.5
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 7, Width: 3, Height: 3, Depth: depth})
	if got, ok := f.SceneDepthAt(1, 1); !ok || got != 1.5 {
		t.Fatalf("SceneDepthAt(1,1) = %v/%v, want 1.5/true", got, ok)
	}
	if _, ok := f.SceneDepthAt(3, 0); ok {
		t.Fatal("SceneDepthAt accepted an out-of-range position")
	}
	if got := f.FrameID(); got != 7 {
		t.Fatalf("FrameID = %d, want 7", got)
	}
}

func TestStatsCountFramesFragmentsAndDiscards(t *testing.T) {
	cfg := fadeConfig()
	cfg.MaxSamplesPerFrame = 2
	f := impl.NewSoftParticleDepthFader(cfg)
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	if _, err := f.Fade(impl.ParticleFragment{ID: 1, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8}); err != nil {
		t.Fatalf("first fade failed: %v", err)
	}
	if _, err := f.Fade(impl.ParticleFragment{ID: 2, X: 1, Y: 1, Depth: 2.5, Opacity: 0.8}); err != nil {
		t.Fatalf("second fade failed: %v", err)
	}
	if _, err := f.Fade(impl.ParticleFragment{ID: 3, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8}); err != nil {
		t.Fatalf("third fade failed: %v", err)
	}
	stats := f.Stats()
	if stats.Frames != 1 || stats.Fragments != 3 || stats.Sampled != 2 || stats.Skipped != 1 || stats.Discarded != 1 {
		t.Fatalf("Stats = %+v, want one frame, three fragments, two sampled, one skipped and one discarded", stats)
	}
}

func TestSnapshotRestoreContinuesFrame(t *testing.T) {
	base := fadeConfig()
	base.MaxSamplesPerFrame = 2
	f := impl.NewSoftParticleDepthFader(base)
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	first, err := f.Fade(impl.ParticleFragment{ID: 1, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8})
	if err != nil {
		t.Fatalf("Fade failed: %v", err)
	}
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSoftParticleDepthFader(impl.FadeConfig{FadeDistance: 2, MaxSamplesPerFrame: 5, BackgroundDepth: -1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != f.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), f.Config())
	}
	if restored.FrameID() != 1 || restored.SamplesUsed() != 1 {
		t.Fatalf("restored frame/slots = %d/%d, want 1/1", restored.FrameID(), restored.SamplesUsed())
	}
	cached, ok := restored.Result(1)
	if !ok || cached != first {
		t.Fatalf("restored result = %+v/%v, want %+v", cached, ok, first)
	}
	if _, err := restored.Fade(impl.ParticleFragment{ID: 2, X: 1, Y: 1, Depth: 1.7, Opacity: 0.8}); err != nil {
		t.Fatalf("fade after restore failed: %v", err)
	}
	if _, err := restored.Fade(impl.ParticleFragment{ID: 3, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8}); err != nil {
		t.Fatalf("second fade after restore failed: %v", err)
	}
	third, err := restored.Fade(impl.ParticleFragment{ID: 4, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8})
	if err != nil {
		t.Fatalf("third fade after restore failed: %v", err)
	}
	if third.Sampled {
		t.Fatal("restored budget was not exhausted after two further samples")
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	f := impl.NewSoftParticleDepthFader(fadeConfig())
	mustBeginFadeFrame(t, f, impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)})
	first, err := f.Fade(impl.ParticleFragment{ID: 1, X: 1, Y: 1, Depth: 1.6, Opacity: 0.8})
	if err != nil {
		t.Fatalf("Fade failed: %v", err)
	}
	if err := f.Restore([]byte("not-a-particle-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if used := f.SamplesUsed(); used != 1 {
		t.Fatalf("SamplesUsed after malformed restore = %d, want 1", used)
	}
	if got, ok := f.Result(1); !ok || got != first {
		t.Fatalf("cached result after malformed restore = %+v/%v, want %+v", got, ok, first)
	}
}

func TestFadeIsIndependentOfSubmissionOrder(t *testing.T) {
	makeFragment := func(id int, depth float64) impl.ParticleFragment {
		return impl.ParticleFragment{ID: id, X: 1, Y: 1, Depth: depth, Opacity: 0.8}
	}
	frame := impl.DepthFrame{FrameID: 1, Width: 3, Height: 3, Depth: flatFadeDepth(3, 3, 2)}
	one := impl.NewSoftParticleDepthFader(fadeConfig())
	two := impl.NewSoftParticleDepthFader(fadeConfig())
	mustBeginFadeFrame(t, one, frame)
	mustBeginFadeFrame(t, two, frame)
	left, err := one.FadeBatch([]impl.ParticleFragment{makeFragment(2, 1.7), makeFragment(1, 1.6)})
	if err != nil {
		t.Fatalf("first batch failed: %v", err)
	}
	right, err := two.FadeBatch([]impl.ParticleFragment{makeFragment(1, 1.6), makeFragment(2, 1.7)})
	if err != nil {
		t.Fatalf("second batch failed: %v", err)
	}
	if !reflect.DeepEqual(left, right) {
		t.Fatalf("results depend on submission order: %+v vs %+v", left, right)
	}
}
