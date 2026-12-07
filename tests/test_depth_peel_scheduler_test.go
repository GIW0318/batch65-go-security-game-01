package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch65-go-game-render-10"
)

func peelConfig() impl.PeelConfig {
	return impl.PeelConfig{MaxRounds: 3, MaxLayers: 16, MaxPixels: 16}
}

func mustBeginPeelFrame(t *testing.T, s *impl.DepthPeelScheduler, frameID, width, height int) {
	t.Helper()
	if err := s.BeginFrame(frameID, width, height); err != nil {
		t.Fatalf("BeginFrame(%d,%d,%d) failed: %v", frameID, width, height, err)
	}
}

func mustSubmitPeel(t *testing.T, s *impl.DepthPeelScheduler, layers []impl.Layer) {
	t.Helper()
	if err := s.Submit(layers); err != nil {
		t.Fatalf("Submit(%d layers) failed: %v", len(layers), err)
	}
}

func findPixelPeel(t *testing.T, result impl.PeelResult, x, y int) impl.PixelPeel {
	t.Helper()
	for _, pixel := range result.Pixels {
		if pixel.X == x && pixel.Y == y {
			return pixel
		}
	}
	t.Fatalf("pixel (%d,%d) not found in result", x, y)
	return impl.PixelPeel{}
}

func TestBeginFrameValidatesGeometryAndPixelBudget(t *testing.T) {
	s := impl.NewDepthPeelScheduler(impl.PeelConfig{MaxRounds: 3, MaxLayers: 16, MaxPixels: 4})
	if err := s.BeginFrame(0, 3, 3); !errors.Is(err, impl.ErrFrameBudget) {
		t.Fatalf("pixel budget error = %v, want ErrFrameBudget", err)
	}
	if err := s.BeginFrame(0, 0, 2); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("zero width error = %v, want ErrInvalidFrame", err)
	}
	if err := s.BeginFrame(-1, 2, 2); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("negative frame id error = %v, want ErrInvalidFrame", err)
	}
	if err := s.BeginFrame(5, 2, 2); err != nil {
		t.Fatalf("valid frame rejected: %v", err)
	}
	if got := s.FrameID(); got != 5 {
		t.Fatalf("FrameID = %d, want 5", got)
	}
	if pending := s.PendingLayers(); pending != 0 {
		t.Fatalf("PendingLayers = %d, want 0", pending)
	}
}

func TestSubmitValidatesLayers(t *testing.T) {
	s := impl.NewDepthPeelScheduler(peelConfig())
	valid := impl.Layer{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5}
	if err := s.Submit([]impl.Layer{valid}); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("submit before frame error = %v, want ErrNoFrame", err)
	}
	mustBeginPeelFrame(t, s, 1, 3, 3)
	bad := []impl.Layer{
		{ID: 0, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5},
		{ID: 2, X: 3, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5},
		{ID: 2, X: 0, Y: 0, Depth: -1, Sequence: 0, Color: 1, Alpha: 0.5},
		{ID: 2, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 1.5},
		{ID: 2, X: 0, Y: 0, Depth: 1, Sequence: -1, Color: 1, Alpha: 0.5},
	}
	for i, layer := range bad {
		if err := s.Submit([]impl.Layer{layer}); !errors.Is(err, impl.ErrInvalidLayer) {
			t.Fatalf("case %d error = %v, want ErrInvalidLayer", i, err)
		}
	}
	duplicate := []impl.Layer{valid, {ID: 1, X: 1, Y: 1, Depth: 2, Sequence: 1, Color: 0, Alpha: 0.5}}
	if err := s.Submit(duplicate); !errors.Is(err, impl.ErrDuplicateLayer) {
		t.Fatalf("duplicate layer error = %v, want ErrDuplicateLayer", err)
	}
	if pending := s.PendingLayers(); pending != 0 {
		t.Fatalf("PendingLayers after rejected submissions = %d, want 0", pending)
	}
}

func TestSubmitRespectsLayerBudget(t *testing.T) {
	s := impl.NewDepthPeelScheduler(impl.PeelConfig{MaxRounds: 3, MaxLayers: 2, MaxPixels: 16})
	mustBeginPeelFrame(t, s, 1, 3, 3)
	three := []impl.Layer{
		{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5},
		{ID: 2, X: 0, Y: 0, Depth: 2, Sequence: 1, Color: 1, Alpha: 0.5},
		{ID: 3, X: 0, Y: 0, Depth: 3, Sequence: 2, Color: 1, Alpha: 0.5},
	}
	if err := s.Submit(three); !errors.Is(err, impl.ErrLayerBudget) {
		t.Fatalf("layer budget error = %v, want ErrLayerBudget", err)
	}
	if pending := s.PendingLayers(); pending != 0 {
		t.Fatalf("PendingLayers after budget rejection = %d, want 0", pending)
	}
	mustSubmitPeel(t, s, three[:2])
	if pending := s.PendingLayers(); pending != 2 {
		t.Fatalf("PendingLayers = %d, want 2", pending)
	}
}

func TestSubmitIsAtomicOnInvalidBatch(t *testing.T) {
	s := impl.NewDepthPeelScheduler(peelConfig())
	mustBeginPeelFrame(t, s, 1, 3, 3)
	batch := []impl.Layer{
		{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5},
		{ID: 2, X: 1, Y: 0, Depth: 1, Sequence: 1, Color: 1, Alpha: -0.1},
	}
	if err := s.Submit(batch); !errors.Is(err, impl.ErrInvalidLayer) {
		t.Fatalf("invalid batch error = %v, want ErrInvalidLayer", err)
	}
	if pending := s.PendingLayers(); pending != 0 {
		t.Fatalf("PendingLayers after invalid batch = %d, want 0", pending)
	}
}

func TestPeelSingleLayerComposites(t *testing.T) {
	s := impl.NewDepthPeelScheduler(peelConfig())
	mustBeginPeelFrame(t, s, 1, 3, 3)
	mustSubmitPeel(t, s, []impl.Layer{
		{ID: 1, X: 1, Y: 1, Depth: 1, Sequence: 0, Color: 0.5, Alpha: 0.5},
	})
	result, err := s.Peel()
	if err != nil {
		t.Fatalf("Peel failed: %v", err)
	}
	pixel := findPixelPeel(t, result, 1, 1)
	if pixel.Layers != 1 || pixel.Color != 0.25 || pixel.Alpha != 0.5 {
		t.Fatalf("pixel = %+v, want one layer with colour 0.25 and alpha 0.5", pixel)
	}
	if result.Width != 3 || result.Height != 3 || len(result.Pixels) != 9 {
		t.Fatalf("result = %dx%d with %d pixels, want 3x3 with 9", result.Width, result.Height, len(result.Pixels))
	}
}

func TestPeelTwoLayersFrontToBack(t *testing.T) {
	s := impl.NewDepthPeelScheduler(peelConfig())
	mustBeginPeelFrame(t, s, 1, 2, 1)
	mustSubmitPeel(t, s, []impl.Layer{
		{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5},
		{ID: 2, X: 0, Y: 0, Depth: 2, Sequence: 1, Color: 0, Alpha: 0.5},
	})
	result, err := s.Peel()
	if err != nil {
		t.Fatalf("Peel failed: %v", err)
	}
	pixel := findPixelPeel(t, result, 0, 0)
	if pixel.Layers != 2 || pixel.Color != 0.5 || pixel.Alpha != 0.75 {
		t.Fatalf("pixel = %+v, want two layers with colour 0.5 and alpha 0.75", pixel)
	}
}

func TestPeelOrdersByDepthNotSubmission(t *testing.T) {
	s := impl.NewDepthPeelScheduler(peelConfig())
	mustBeginPeelFrame(t, s, 1, 2, 1)
	mustSubmitPeel(t, s, []impl.Layer{
		{ID: 2, X: 0, Y: 0, Depth: 2, Sequence: 1, Color: 0, Alpha: 0.5},
		{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5},
	})
	result, err := s.Peel()
	if err != nil {
		t.Fatalf("Peel failed: %v", err)
	}
	pixel := findPixelPeel(t, result, 0, 0)
	if pixel.Layers != 2 || pixel.Color != 0.5 || pixel.Alpha != 0.75 {
		t.Fatalf("pixel = %+v, want depth order independent of submission", pixel)
	}
}

func TestPeelRespectsRoundBudget(t *testing.T) {
	s := impl.NewDepthPeelScheduler(impl.PeelConfig{MaxRounds: 2, MaxLayers: 16, MaxPixels: 16})
	mustBeginPeelFrame(t, s, 1, 2, 2)
	mustSubmitPeel(t, s, []impl.Layer{
		{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5},
		{ID: 2, X: 0, Y: 0, Depth: 2, Sequence: 1, Color: 0, Alpha: 0.5},
		{ID: 3, X: 0, Y: 0, Depth: 3, Sequence: 2, Color: 0, Alpha: 0.5},
	})
	result, err := s.Peel()
	if err != nil {
		t.Fatalf("Peel failed: %v", err)
	}
	pixel := findPixelPeel(t, result, 0, 0)
	if pixel.Layers != 2 {
		t.Fatalf("pixel layers = %d, want 2 under the round budget", pixel.Layers)
	}
	if result.LayersPeeled != 2 || result.Rounds != 2 || result.Converged {
		t.Fatalf("result rounds/peeled/converged = %d/%d/%v, want 2/2/false", result.Rounds, result.LayersPeeled, result.Converged)
	}
	if stats := s.Stats(); stats.LayersDropped != 1 {
		t.Fatalf("Stats.LayersDropped = %d, want 1", stats.LayersDropped)
	}
}

func TestPeelWithoutLayersKeepsCurrent(t *testing.T) {
	s := impl.NewDepthPeelScheduler(impl.PeelConfig{MaxRounds: 2, MaxLayers: 16, MaxPixels: 16})
	mustBeginPeelFrame(t, s, 1, 2, 2)
	mustSubmitPeel(t, s, []impl.Layer{{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5}})
	if _, err := s.Peel(); err != nil {
		t.Fatalf("first Peel failed: %v", err)
	}
	mustBeginPeelFrame(t, s, 2, 2, 2)
	if _, err := s.Peel(); !errors.Is(err, impl.ErrNoLayers) {
		t.Fatalf("empty peel error = %v, want ErrNoLayers", err)
	}
	current, ok := s.Current()
	if !ok || current.FrameID != 1 {
		t.Fatalf("Current after empty peel = %+v/%v, want frame 1", current, ok)
	}
	if pending := s.PendingLayers(); pending != 0 {
		t.Fatalf("PendingLayers = %d, want 0", pending)
	}
}

func TestPeelZeroRoundBudgetRejected(t *testing.T) {
	s := impl.NewDepthPeelScheduler(impl.PeelConfig{MaxRounds: 0, MaxLayers: 16, MaxPixels: 16})
	mustBeginPeelFrame(t, s, 1, 2, 2)
	mustSubmitPeel(t, s, []impl.Layer{{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5}})
	if _, err := s.Peel(); !errors.Is(err, impl.ErrRoundBudget) {
		t.Fatalf("zero round error = %v, want ErrRoundBudget", err)
	}
	if _, ok := s.Current(); ok {
		t.Fatal("a rejected peel committed a frame")
	}
	if pending := s.PendingLayers(); pending != 1 {
		t.Fatalf("PendingLayers = %d, want 1", pending)
	}
}

func TestPeelRequiresBegunFrame(t *testing.T) {
	s := impl.NewDepthPeelScheduler(peelConfig())
	if _, err := s.Peel(); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("peel without frame error = %v, want ErrNoFrame", err)
	}
}

func TestCurrentReturnsDeepCopy(t *testing.T) {
	s := impl.NewDepthPeelScheduler(peelConfig())
	mustBeginPeelFrame(t, s, 1, 2, 2)
	mustSubmitPeel(t, s, []impl.Layer{{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5}})
	if _, err := s.Peel(); err != nil {
		t.Fatalf("Peel failed: %v", err)
	}
	first, ok := s.Current()
	if !ok {
		t.Fatal("Current reported no frame after Peel")
	}
	first.Pixels[0].Color = 99
	second, _ := s.Current()
	if second.Pixels[0].Color == 99 {
		t.Fatal("mutating the returned result changed the committed frame")
	}
}

func TestStatsCountRoundsAndDroppedLayers(t *testing.T) {
	s := impl.NewDepthPeelScheduler(impl.PeelConfig{MaxRounds: 2, MaxLayers: 16, MaxPixels: 16})
	mustBeginPeelFrame(t, s, 1, 2, 1)
	mustSubmitPeel(t, s, []impl.Layer{
		{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5},
		{ID: 2, X: 0, Y: 0, Depth: 2, Sequence: 1, Color: 1, Alpha: 0.5},
		{ID: 3, X: 0, Y: 0, Depth: 3, Sequence: 2, Color: 1, Alpha: 0.5},
	})
	if _, err := s.Peel(); err != nil {
		t.Fatalf("Peel failed: %v", err)
	}
	stats := s.Stats()
	if stats.Frames != 1 || stats.RoundsRun != 2 || stats.LayersPeeled != 2 || stats.LayersDropped != 1 || stats.EarlyStops != 0 {
		t.Fatalf("Stats = %+v, want one frame, two rounds, two peeled, one dropped and no early stop", stats)
	}
}

func TestSnapshotRestorePreservesCurrentAndPending(t *testing.T) {
	cfg := impl.PeelConfig{MaxRounds: 2, MaxLayers: 16, MaxPixels: 16}
	s := impl.NewDepthPeelScheduler(cfg)
	mustBeginPeelFrame(t, s, 1, 3, 3)
	mustSubmitPeel(t, s, []impl.Layer{
		{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5},
		{ID: 2, X: 0, Y: 0, Depth: 2, Sequence: 1, Color: 0, Alpha: 0.5},
		{ID: 3, X: 0, Y: 0, Depth: 3, Sequence: 2, Color: 0, Alpha: 0.5},
	})
	committed, err := s.Peel()
	if err != nil {
		t.Fatalf("Peel failed: %v", err)
	}
	mustBeginPeelFrame(t, s, 2, 3, 3)
	mustSubmitPeel(t, s, []impl.Layer{{ID: 4, X: 2, Y: 2, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5}})
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewDepthPeelScheduler(impl.PeelConfig{MaxRounds: 1, MaxLayers: 1, MaxPixels: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	gotCurrent, ok := restored.Current()
	if !ok || !reflect.DeepEqual(gotCurrent, committed) {
		t.Fatalf("restored current = %+v/%v, want %+v", gotCurrent, ok, committed)
	}
	if got := restored.FrameID(); got != 2 {
		t.Fatalf("restored FrameID = %d, want 2", got)
	}
	if pending := restored.PendingLayers(); pending != 1 {
		t.Fatalf("restored PendingLayers = %d, want 1", pending)
	}
	result, err := restored.Peel()
	if err != nil {
		t.Fatalf("Peel after restore failed: %v", err)
	}
	if result.FrameID != 2 {
		t.Fatalf("peeled frame id = %d, want 2", result.FrameID)
	}
	if pixel := findPixelPeel(t, result, 2, 2); pixel.Layers != 1 {
		t.Fatalf("restored pending layer produced %d layers, want 1", pixel.Layers)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	s := impl.NewDepthPeelScheduler(peelConfig())
	mustBeginPeelFrame(t, s, 1, 2, 2)
	mustSubmitPeel(t, s, []impl.Layer{{ID: 1, X: 0, Y: 0, Depth: 1, Sequence: 0, Color: 1, Alpha: 0.5}})
	committed, err := s.Peel()
	if err != nil {
		t.Fatalf("Peel failed: %v", err)
	}
	if err := s.Restore([]byte("not-a-peel-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	current, ok := s.Current()
	if !ok || !reflect.DeepEqual(current, committed) {
		t.Fatalf("current after malformed restore = %+v/%v, want %+v", current, ok, committed)
	}
}
