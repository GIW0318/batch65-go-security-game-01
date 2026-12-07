package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-20"
)

func defaultClockConfig() impl.ClockConfig {
	return impl.ClockConfig{
		WindowSize:           6,
		MinSamples:           3,
		DriftThresholdFrames: 5,
		MaxJumpFrames:        10,
		MaxReestimates:       4,
		MillisPerFrame:       10,
	}
}

func newClock(cfg impl.ClockConfig) *impl.ClockDriftWarden {
	return impl.NewClockDriftWarden(cfg)
}

func mustSampleClock(t *testing.T, w *impl.ClockDriftWarden, localFrame, peerMillis int64) impl.ClockEstimate {
	t.Helper()
	estimate, err := w.Sample(localFrame, peerMillis)
	if err != nil {
		t.Fatalf("Sample(%d, %d) failed: %v", localFrame, peerMillis, err)
	}
	return estimate
}

func mustReestimate(t *testing.T, w *impl.ClockDriftWarden) impl.ReestimateResult {
	t.Helper()
	result, err := w.Reestimate()
	if err != nil {
		t.Fatalf("Reestimate failed: %v", err)
	}
	return result
}

func mustAdvanceClock(t *testing.T, w *impl.ClockDriftWarden, frames int64) int64 {
	t.Helper()
	frame, err := w.Advance(frames)
	if err != nil {
		t.Fatalf("Advance(%d) failed: %v", frames, err)
	}
	return frame
}

func sampleRepeated(t *testing.T, w *impl.ClockDriftWarden, localFrame, peerMillis int64, times int) {
	t.Helper()
	for i := 0; i < times; i++ {
		mustSampleClock(t, w, localFrame, peerMillis)
	}
}

func TestSampleValidatesConfigAndTimestamps(t *testing.T) {
	badMillis := newClock(impl.ClockConfig{WindowSize: 6, MinSamples: 3, DriftThresholdFrames: 5, MaxJumpFrames: 10, MaxReestimates: 4, MillisPerFrame: 0})
	if _, err := badMillis.Sample(0, 0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero millis per frame error = %v, want ErrInvalidConfig", err)
	}
	badWindow := newClock(impl.ClockConfig{WindowSize: 2, MinSamples: 3, DriftThresholdFrames: 5, MaxJumpFrames: 10, MaxReestimates: 4, MillisPerFrame: 10})
	if _, err := badWindow.Sample(0, 0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("minimum above window error = %v, want ErrInvalidConfig", err)
	}
	w := newClock(defaultClockConfig())
	if _, err := w.Sample(-1, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative local frame error = %v, want ErrInvalidRequest", err)
	}
	if _, err := w.Sample(0, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative peer timestamp error = %v, want ErrInvalidRequest", err)
	}
}

func TestEstimateBecomesReadyAtMinimumSamples(t *testing.T) {
	w := newClock(defaultClockConfig())
	first := mustSampleClock(t, w, 10, 0)
	if first.Ready {
		t.Fatalf("first estimate = %+v, want not ready before the minimum", first)
	}
	if _, ok := w.Offset(); ok {
		t.Fatal("Offset reported an established offset before the minimum")
	}
	mustSampleClock(t, w, 20, 100)
	third := mustSampleClock(t, w, 30, 200)
	if !third.Ready || third.Samples != 3 || third.Offset != 10 {
		t.Fatalf("third estimate = %+v, want ready with three samples and offset 10", third)
	}
	if offset, ok := w.Offset(); !ok || offset != 10 {
		t.Fatalf("offset = %d/%v, want 10 established", offset, ok)
	}
	if state := w.State(); !state.Synced || state.Samples != 3 {
		t.Fatalf("state = %+v, want a synced three-sample window", state)
	}
}

func TestPeerToLocalUsesLockedOffset(t *testing.T) {
	cfg := defaultClockConfig()
	cfg.MinSamples = 1
	w := newClock(cfg)
	if _, err := w.PeerToLocal(50); !errors.Is(err, impl.ErrNotSynced) {
		t.Fatalf("unsynced conversion error = %v, want ErrNotSynced", err)
	}
	mustSampleClock(t, w, 10, 0)
	if local, err := w.PeerToLocal(50); err != nil || local != 15 {
		t.Fatalf("PeerToLocal(50) = %d/%v, want 15", local, err)
	}
	if _, err := w.PeerToLocal(-1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative peer conversion error = %v, want ErrInvalidRequest", err)
	}
}

func TestWindowKeepsOnlyRecentSamples(t *testing.T) {
	cfg := defaultClockConfig()
	cfg.WindowSize = 3
	cfg.MinSamples = 1
	w := newClock(cfg)
	for local := int64(10); local <= 50; local += 10 {
		mustSampleClock(t, w, local, 0)
	}
	state := w.State()
	if state.Samples != 3 {
		t.Fatalf("samples = %d, want the window capped at 3", state.Samples)
	}
	if estimate := mustSampleClock(t, w, 60, 0); estimate.Samples != 3 {
		t.Fatalf("estimate = %+v, want the window capped at 3", estimate)
	}
}

func TestAdvanceKeepsFrameMonotonic(t *testing.T) {
	w := newClock(defaultClockConfig())
	if frame := mustAdvanceClock(t, w, 5); frame != 5 {
		t.Fatalf("frame after five advances = %d, want 5", frame)
	}
	if frame := mustAdvanceClock(t, w, 2); frame != 7 {
		t.Fatalf("frame after seven advances = %d, want 7", frame)
	}
	if _, err := w.Advance(0); !errors.Is(err, impl.ErrInvalidFrames) {
		t.Fatalf("zero advance error = %v, want ErrInvalidFrames", err)
	}
	if _, err := w.Advance(-3); !errors.Is(err, impl.ErrInvalidFrames) {
		t.Fatalf("negative advance error = %v, want ErrInvalidFrames", err)
	}
	if frame := w.Frame(); frame != 7 {
		t.Fatalf("frame after rejected advances = %d, want 7", frame)
	}
}

func TestDriftThresholdMarksWindowForReestimate(t *testing.T) {
	w := newClock(defaultClockConfig())
	sampleRepeated(t, w, 10, 0, 3)
	sampleRepeated(t, w, 30, 0, 3)
	state := w.State()
	if !state.Drift || state.Samples != 6 {
		t.Fatalf("state = %+v, want a drifting six-sample window", state)
	}
	estimate := mustSampleClock(t, w, 30, 0)
	if !estimate.Drift || !estimate.Ready {
		t.Fatalf("estimate = %+v, want a ready drifting estimate", estimate)
	}
}

func TestReestimateAppliesForwardJump(t *testing.T) {
	w := newClock(defaultClockConfig())
	sampleRepeated(t, w, 10, 0, 3)
	sampleRepeated(t, w, 30, 0, 3)
	result := mustReestimate(t, w)
	if result.Jump != 10 || result.Offset != 20 || result.Corrections != 1 {
		t.Fatalf("result = %+v, want a ten-frame jump to offset 20", result)
	}
	if frame := w.Frame(); frame != 10 {
		t.Fatalf("frame = %d, want 10 after the jump", frame)
	}
	if offset, ok := w.Offset(); !ok || offset != 20 {
		t.Fatalf("offset = %d/%v, want 20", offset, ok)
	}
	if state := w.State(); state.Drift {
		t.Fatalf("state = %+v, want the drift flag cleared by the reestimate", state)
	}
}

func TestReestimateRejectsJumpBeyondBudget(t *testing.T) {
	cfg := defaultClockConfig()
	cfg.MaxJumpFrames = 5
	w := newClock(cfg)
	sampleRepeated(t, w, 100, 0, 3)
	sampleRepeated(t, w, 300, 0, 3)
	if _, err := w.Reestimate(); !errors.Is(err, impl.ErrJumpBudget) {
		t.Fatalf("oversized jump error = %v, want ErrJumpBudget", err)
	}
	if state := w.State(); state.Rejected != 1 {
		t.Fatalf("state = %+v, want one rejected correction", state)
	}
}

func TestReestimateNeedsEnoughSamples(t *testing.T) {
	w := newClock(defaultClockConfig())
	mustSampleClock(t, w, 10, 0)
	if _, err := w.Reestimate(); !errors.Is(err, impl.ErrInsufficientSamples) {
		t.Fatalf("short window error = %v, want ErrInsufficientSamples", err)
	}
}

func TestReestimateBudgetIsEnforced(t *testing.T) {
	cfg := defaultClockConfig()
	cfg.MaxJumpFrames = 100
	cfg.MaxReestimates = 1
	w := newClock(cfg)
	sampleRepeated(t, w, 10, 0, 3)
	sampleRepeated(t, w, 30, 0, 3)
	if result := mustReestimate(t, w); result.Jump != 10 {
		t.Fatalf("first result = %+v, want a ten-frame jump", result)
	}
	sampleRepeated(t, w, 50, 0, 3)
	if _, err := w.Reestimate(); !errors.Is(err, impl.ErrReestimateBudget) {
		t.Fatalf("exhausted budget error = %v, want ErrReestimateBudget", err)
	}
}

func TestNegativeCandidateNeverRewindsFrame(t *testing.T) {
	w := newClock(defaultClockConfig())
	sampleRepeated(t, w, 100, 0, 3)
	before := mustAdvanceClock(t, w, 10)
	sampleRepeated(t, w, 0, 0, 3)
	result := mustReestimate(t, w)
	if result.Jump != 0 || result.Offset != 50 {
		t.Fatalf("result = %+v, want a zero jump with offset 50", result)
	}
	if frame := w.Frame(); frame < before {
		t.Fatalf("frame = %d, want it never below the committed %d", frame, before)
	}
}

func TestStateReportsCounters(t *testing.T) {
	w := newClock(defaultClockConfig())
	sampleRepeated(t, w, 10, 0, 3)
	sampleRepeated(t, w, 30, 0, 3)
	mustReestimate(t, w)
	mustAdvanceClock(t, w, 5)
	state := w.State()
	if !state.Synced || state.Drift || state.Degraded {
		t.Fatalf("state = %+v, want a synced healthy clock", state)
	}
	if state.Frame != 15 || state.Offset != 20 || state.Samples != 6 {
		t.Fatalf("state = %+v, want frame 15 at offset 20 over six samples", state)
	}
	if state.Corrections != 1 || state.Reestimates != 1 || state.Rejected != 0 {
		t.Fatalf("state = %+v, want one correction and one reestimate", state)
	}
}

func TestSnapshotRestorePreservesClock(t *testing.T) {
	w := newClock(defaultClockConfig())
	sampleRepeated(t, w, 10, 0, 3)
	mustAdvanceClock(t, w, 3)
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newClock(impl.ClockConfig{WindowSize: 1, MinSamples: 1, DriftThresholdFrames: 0, MaxJumpFrames: 1, MaxReestimates: 0, MillisPerFrame: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != w.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), w.Config())
	}
	state := restored.State()
	if state.Frame != 3 || state.Offset != 10 || !state.Synced || state.Samples != 3 {
		t.Fatalf("restored state = %+v, want frame 3 at offset 10 over three samples", state)
	}
	if local, err := restored.PeerToLocal(50); err != nil || local != 15 {
		t.Fatalf("restored conversion = %d/%v, want 15", local, err)
	}
	if frame := mustAdvanceClock(t, restored, 2); frame != 5 {
		t.Fatalf("frame after restored advance = %d, want 5", frame)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	w := newClock(defaultClockConfig())
	sampleRepeated(t, w, 10, 0, 3)
	mustAdvanceClock(t, w, 2)
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore([]byte("not-a-clock-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	state := w.State()
	if state.Frame != 2 || state.Offset != 10 || state.Samples != 3 || !state.Synced {
		t.Fatalf("state after bad restore = %+v, want the synced state kept", state)
	}
}

func TestConcurrentSamplingAndAdvance(t *testing.T) {
	w := newClock(defaultClockConfig())
	const workers = 10
	var wg sync.WaitGroup
	var mu sync.Mutex
	failures := 0
	for i := 0; i < workers; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := w.Advance(1); err != nil {
				mu.Lock()
				failures++
				mu.Unlock()
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := w.Sample(100, 0); err != nil {
				mu.Lock()
				failures++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if failures != 0 {
		t.Fatalf("concurrent failures = %d, want 0", failures)
	}
	state := w.State()
	if state.Frame != workers {
		t.Fatalf("frame = %d, want %d", state.Frame, workers)
	}
	if !state.Synced || state.Offset != 100 || state.Samples != 6 {
		t.Fatalf("state = %+v, want a synced six-sample window at offset 100", state)
	}
}
