package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-19"
)

func defaultHitstopConfig() impl.HitstopConfig {
	return impl.HitstopConfig{
		FreezeByBand:    []int{3, 6, 20},
		MaxFreezeFrames: 8,
		MinScale:        0.5,
		RecoveryStep:    0.25,
	}
}

func newWarden(cfg impl.HitstopConfig) *impl.HitstopDilationWarden {
	return impl.NewHitstopDilationWarden(cfg)
}

func mustRegisterEntity(t *testing.T, h *impl.HitstopDilationWarden, entityID string) {
	t.Helper()
	if err := h.RegisterEntity(entityID); err != nil {
		t.Fatalf("RegisterEntity(%q) failed: %v", entityID, err)
	}
}

func mustApplyHit(t *testing.T, h *impl.HitstopDilationWarden, entityID, hitID string, band int) impl.HitVerdict {
	t.Helper()
	verdict, err := h.ApplyHit(entityID, hitID, band)
	if err != nil {
		t.Fatalf("ApplyHit(%q, %q, %d) failed: %v", entityID, hitID, band, err)
	}
	return verdict
}

func mustStepFrames(t *testing.T, h *impl.HitstopDilationWarden, frames int) {
	t.Helper()
	if _, err := h.Step(frames); err != nil {
		t.Fatalf("Step(%d) failed: %v", frames, err)
	}
}

func mustEntityState(t *testing.T, h *impl.HitstopDilationWarden, entityID string) impl.EntityState {
	t.Helper()
	state, ok := h.State(entityID)
	if !ok {
		t.Fatalf("State(%q) reported a missing entity", entityID)
	}
	return state
}

func TestRegisterEntityValidatesConfigAndDuplicates(t *testing.T) {
	bad := newWarden(impl.HitstopConfig{FreezeByBand: []int{3}, MaxFreezeFrames: 0, MinScale: 0.5, RecoveryStep: 0.25})
	if err := bad.RegisterEntity("e1"); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero freeze ceiling error = %v, want ErrInvalidConfig", err)
	}
	emptyBands := newWarden(impl.HitstopConfig{FreezeByBand: nil, MaxFreezeFrames: 8, MinScale: 0.5, RecoveryStep: 0.25})
	if err := emptyBands.RegisterEntity("e1"); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("empty band table error = %v, want ErrInvalidConfig", err)
	}
	h := newWarden(defaultHitstopConfig())
	if err := h.RegisterEntity(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank entity error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterEntity(t, h, "e1")
	if err := h.RegisterEntity("e1"); !errors.Is(err, impl.ErrEntityExists) {
		t.Fatalf("duplicate entity error = %v, want ErrEntityExists", err)
	}
}

func TestApplyHitValidatesEntityAndBand(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	if _, err := h.ApplyHit("ghost", "h1", 1); !errors.Is(err, impl.ErrEntityNotFound) {
		t.Fatalf("unknown entity error = %v, want ErrEntityNotFound", err)
	}
	mustRegisterEntity(t, h, "e1")
	if _, err := h.ApplyHit("e1", " ", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank hit error = %v, want ErrInvalidRequest", err)
	}
	if _, err := h.ApplyHit("e1", "h1", 0); !errors.Is(err, impl.ErrInvalidHitBand) {
		t.Fatalf("zero band error = %v, want ErrInvalidHitBand", err)
	}
	if _, err := h.ApplyHit("e1", "h1", 4); !errors.Is(err, impl.ErrInvalidHitBand) {
		t.Fatalf("band above table error = %v, want ErrInvalidHitBand", err)
	}
}

func TestDuplicateHitIdentifierIsRejected(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	mustApplyHit(t, h, "e1", "h1", 1)
	if _, err := h.ApplyHit("e1", "h1", 1); !errors.Is(err, impl.ErrDuplicateHit) {
		t.Fatalf("duplicate hit error = %v, want ErrDuplicateHit", err)
	}
	state := mustEntityState(t, h, "e1")
	if state.Hits != 1 || state.FreezeRemaining != 3 {
		t.Fatalf("state = %+v, want one hit and three freeze frames", state)
	}
}

func TestHitFreezesEntityAtBandFrames(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	verdict := mustApplyHit(t, h, "e1", "h1", 2)
	if verdict.FreezeFrames != 6 || verdict.Ignored || verdict.Replaced {
		t.Fatalf("verdict = %+v, want a fresh six-frame freeze", verdict)
	}
	state := mustEntityState(t, h, "e1")
	if !state.Frozen || state.FreezeRemaining != 6 || state.Scale != 0.5 || state.Hits != 1 {
		t.Fatalf("state = %+v, want a six-frame freeze at the 0.5 scale", state)
	}
	if !h.Frozen("e1") || h.Scale("e1") != 0.5 {
		t.Fatalf("accessors = %v/%v, want a frozen entity at 0.5", h.Frozen("e1"), h.Scale("e1"))
	}
}

func TestFreezeFramesAreCapped(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	verdict := mustApplyHit(t, h, "e1", "h1", 3)
	if verdict.FreezeFrames != 8 {
		t.Fatalf("verdict = %+v, want the 20 band frames capped at 8", verdict)
	}
	if state := mustEntityState(t, h, "e1"); state.FreezeRemaining != 8 {
		t.Fatalf("state = %+v, want eight freeze frames", state)
	}
}

func TestStepConsumesFreezeFrames(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	mustApplyHit(t, h, "e1", "h1", 1)
	mustStepFrames(t, h, 2)
	if state := mustEntityState(t, h, "e1"); !state.Frozen || state.FreezeRemaining != 1 {
		t.Fatalf("state = %+v, want one freeze frame left", state)
	}
	mustStepFrames(t, h, 1)
	state := mustEntityState(t, h, "e1")
	if state.Frozen || state.FreezeRemaining != 0 || !state.Recovering || state.Scale != 0.5 {
		t.Fatalf("state = %+v, want the freeze to end and recovery to start at 0.5", state)
	}
}

func TestRecoveryRaisesScaleByStep(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	mustApplyHit(t, h, "e1", "h1", 1)
	mustStepFrames(t, h, 3)
	mustStepFrames(t, h, 1)
	if scale := h.Scale("e1"); scale != 0.75 {
		t.Fatalf("scale after one recovery frame = %v, want 0.75", scale)
	}
	mustStepFrames(t, h, 1)
	if scale := h.Scale("e1"); scale != 1 {
		t.Fatalf("scale after two recovery frames = %v, want 1", scale)
	}
	mustStepFrames(t, h, 1)
	if scale := h.Scale("e1"); scale != 1 {
		t.Fatalf("scale after recovery = %v, want it clamped at 1", scale)
	}
}

func TestRecoveryFlagClearsAtFullScale(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	mustApplyHit(t, h, "e1", "h1", 1)
	mustStepFrames(t, h, 3)
	mustStepFrames(t, h, 2)
	state := mustEntityState(t, h, "e1")
	if state.Recovering || state.Scale != 1 || state.Frozen {
		t.Fatalf("state = %+v, want recovery finished at scale 1", state)
	}
}

func TestHitAfterFullRecoveryFreezesAgain(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	mustApplyHit(t, h, "e1", "h1", 1)
	mustStepFrames(t, h, 5)
	if scale := h.Scale("e1"); scale != 1 {
		t.Fatalf("scale before second hit = %v, want 1", scale)
	}
	mustApplyHit(t, h, "e1", "h2", 2)
	state := mustEntityState(t, h, "e1")
	if !state.Frozen || state.FreezeRemaining != 6 || state.Scale != 0.5 || state.Hits != 2 {
		t.Fatalf("state = %+v, want a fresh six-frame freeze after recovery", state)
	}
}

func TestHitWhileFrozenResetsFreezeFrames(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	mustApplyHit(t, h, "e1", "h1", 1)
	mustStepFrames(t, h, 1)
	if state := mustEntityState(t, h, "e1"); state.FreezeRemaining != 2 {
		t.Fatalf("state = %+v, want two freeze frames left", state)
	}
	verdict := mustApplyHit(t, h, "e1", "h2", 2)
	if !verdict.Replaced || verdict.FreezeFrames != 6 {
		t.Fatalf("verdict = %+v, want the freeze reset to the six-frame band", verdict)
	}
	state := mustEntityState(t, h, "e1")
	if state.FreezeRemaining != 6 || state.Hits != 2 || state.Scale != 0.5 {
		t.Fatalf("state = %+v, want six freeze frames after the reset", state)
	}
}

func TestFrameAdvancesWithStepAndRejectsBadCounts(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	if frame := h.Frame(); frame != 0 {
		t.Fatalf("initial frame = %d, want 0", frame)
	}
	mustStepFrames(t, h, 5)
	if frame := h.Frame(); frame != 5 {
		t.Fatalf("frame after five steps = %d, want 5", frame)
	}
	if _, err := h.Step(0); !errors.Is(err, impl.ErrInvalidFrames) {
		t.Fatalf("zero frame step error = %v, want ErrInvalidFrames", err)
	}
	if _, err := h.Step(-1); !errors.Is(err, impl.ErrInvalidFrames) {
		t.Fatalf("negative frame step error = %v, want ErrInvalidFrames", err)
	}
	if frame := h.Frame(); frame != 5 {
		t.Fatalf("frame after rejected steps = %d, want 5", frame)
	}
}

func TestStatsReportEntitiesAndHits(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	mustRegisterEntity(t, h, "e2")
	mustApplyHit(t, h, "e1", "h1", 1)
	mustApplyHit(t, h, "e2", "h2", 2)
	stats := h.Stats()
	if stats.Entities != 2 || stats.Hits != 2 || stats.Freezes != 2 || stats.Ignored != 0 {
		t.Fatalf("stats = %+v, want two entities with two fresh freezes", stats)
	}
	if stats.Frame != 0 {
		t.Fatalf("frame = %d, want 0 before stepping", stats.Frame)
	}
}

func TestSnapshotRestorePreservesDilation(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	mustApplyHit(t, h, "e1", "h1", 2)
	mustStepFrames(t, h, 2)
	data, err := h.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWarden(impl.HitstopConfig{FreezeByBand: []int{1}, MaxFreezeFrames: 1, MinScale: 0.2, RecoveryStep: 0.1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(restored.Config(), h.Config()) {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), h.Config())
	}
	state := mustEntityState(t, restored, "e1")
	if state.FreezeRemaining != 4 || state.Scale != 0.5 || state.Hits != 1 {
		t.Fatalf("restored state = %+v, want four freeze frames at 0.5", state)
	}
	if _, err := restored.ApplyHit("e1", "h1", 1); !errors.Is(err, impl.ErrDuplicateHit) {
		t.Fatalf("restored duplicate hit error = %v, want ErrDuplicateHit", err)
	}
	mustStepFrames(t, restored, 4)
	if state := mustEntityState(t, restored, "e1"); state.Frozen || !state.Recovering {
		t.Fatalf("state = %+v, want the freeze to end after the restored frames", state)
	}
	mustStepFrames(t, restored, 2)
	if scale := restored.Scale("e1"); scale != 1 {
		t.Fatalf("scale after restore recovery = %v, want 1", scale)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	mustApplyHit(t, h, "e1", "h1", 2)
	mustStepFrames(t, h, 1)
	if err := h.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := h.Restore([]byte("not-a-hitstop-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	state := mustEntityState(t, h, "e1")
	if state.FreezeRemaining != 5 || state.Scale != 0.5 || !state.Frozen {
		t.Fatalf("state after bad restore = %+v, want the five-frame freeze kept", state)
	}
}

func TestConcurrentHitsAreSerialized(t *testing.T) {
	h := newWarden(defaultHitstopConfig())
	mustRegisterEntity(t, h, "e1")
	const workers = 20
	var wg sync.WaitGroup
	var mu sync.Mutex
	failures := 0
	for i := 0; i < workers; i++ {
		hitID := "hit-" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if _, err := h.ApplyHit("e1", id, 1); err != nil {
				mu.Lock()
				failures++
				mu.Unlock()
			}
		}(hitID)
	}
	wg.Wait()
	if failures != 0 {
		t.Fatalf("concurrent hit failures = %d, want 0", failures)
	}
	state := mustEntityState(t, h, "e1")
	if state.Hits < 1 || !state.Frozen || state.FreezeRemaining < 1 || state.FreezeRemaining > 3 {
		t.Fatalf("state = %+v, want recorded hits and a three-frame freeze", state)
	}
}
