package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-av-04"
)

func newGovernor(num, den int64, maxSkips int) *impl.FramePacingGovernor {
	return impl.NewFramePacingGovernor(impl.PacingConfig{IntervalNum: num, IntervalDen: den, MaxConsecutiveSkips: maxSkips})
}

func mustPresent(t *testing.T, g *impl.FramePacingGovernor, frameID string, completed int64) impl.Presentation {
	t.Helper()
	p, err := g.Present(frameID, completed)
	if err != nil {
		t.Fatalf("Present(%q, %d) failed: %v", frameID, completed, err)
	}
	return p
}

func TestConfigAndInvalidPresent(t *testing.T) {
	g := newGovernor(10, 1, 2)
	if got := g.Config(); got != (impl.PacingConfig{IntervalNum: 10, IntervalDen: 1, MaxConsecutiveSkips: 2}) {
		t.Fatalf("Config = %+v, want 10/1/2", got)
	}
	if _, err := newGovernor(0, 1, 2).Present("bad", 0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero numerator error = %v, want ErrInvalidConfig", err)
	}
	if _, err := newGovernor(10, 0, 2).Present("bad", 0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero denominator error = %v, want ErrInvalidConfig", err)
	}
	if _, err := newGovernor(10, 1, -1).Present("bad", 0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative skip bound error = %v, want ErrInvalidConfig", err)
	}
	if _, err := g.Present(" ", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank frame error = %v, want ErrInvalidRequest", err)
	}
	if stats := g.Stats(); stats.Presented != 0 {
		t.Fatalf("stats after rejected requests = %+v, want zero", stats)
	}
}

func TestFirstFrameLandsInSlotZero(t *testing.T) {
	g := newGovernor(10, 1, 2)
	p := mustPresent(t, g, "f0", 0)
	if p.Slot != 0 || p.BoundaryTicks != 0 {
		t.Fatalf("first presentation = %+v, want slot 0 at boundary 0", p)
	}
	if p.Late || p.SkippedSlots != 0 || p.PhaseReset {
		t.Fatalf("first presentation flags = %+v, want an on-time first slot", p)
	}
	if g.CurrentSlot() != 0 {
		t.Fatalf("CurrentSlot = %d, want 0", g.CurrentSlot())
	}
	if stats := g.Stats(); stats.Presented != 1 || stats.Late != 0 {
		t.Fatalf("stats = %+v, want one on-time frame", stats)
	}
}

func TestEarlyFrameHeldToSlot(t *testing.T) {
	g := newGovernor(10, 1, 2)
	mustPresent(t, g, "f0", 0)
	p := mustPresent(t, g, "f1", 6)
	if p.Slot != 1 || p.BoundaryTicks != 10 {
		t.Fatalf("early frame = %+v, want slot 1 at boundary 10", p)
	}
	if p.Late {
		t.Fatalf("early frame marked late: %+v", p)
	}
	if p.SkippedSlots != 0 {
		t.Fatalf("early frame skipped slots: %+v", p)
	}
}

func TestLateWithinOneInterval(t *testing.T) {
	g := newGovernor(10, 1, 2)
	mustPresent(t, g, "f0", 0)
	p := mustPresent(t, g, "f1", 14)
	if p.Slot != 1 || p.BoundaryTicks != 10 {
		t.Fatalf("late frame = %+v, want slot 1", p)
	}
	if !p.Late || p.SkippedSlots != 0 {
		t.Fatalf("late frame flags = %+v, want late without a skipped slot", p)
	}
}

func TestSkippedSlotsAdvancePhase(t *testing.T) {
	g := newGovernor(10, 1, 2)
	mustPresent(t, g, "f0", 0)
	p := mustPresent(t, g, "f1", 25)
	if p.Slot != 2 || p.BoundaryTicks != 20 {
		t.Fatalf("skipping frame = %+v, want slot 2 at boundary 20", p)
	}
	if p.SkippedSlots != 1 {
		t.Fatalf("skipped slots = %d, want 1", p.SkippedSlots)
	}
	if !p.Late {
		t.Fatalf("skipping frame is not marked late: %+v", p)
	}
}

func TestSameTickFramesUseDistinctSlots(t *testing.T) {
	g := newGovernor(10, 1, 2)
	for i := 0; i < 3; i++ {
		p := mustPresent(t, g, []string{"f0", "f1", "f2"}[i], 0)
		if p.Slot != int64(i) {
			t.Fatalf("frame %d slot = %d, want %d", i, p.Slot, i)
		}
		if p.BoundaryTicks != int64(i*10) {
			t.Fatalf("frame %d boundary = %d, want %d", i, p.BoundaryTicks, i*10)
		}
		if p.Late {
			t.Fatalf("frame %d on the same tick marked late: %+v", i, p)
		}
	}
	if stats := g.Stats(); stats.Presented != 3 || stats.SkippedSlots != 0 {
		t.Fatalf("stats = %+v, want three presentations without skips", stats)
	}
}

func TestLookupUnknownPresentation(t *testing.T) {
	g := newGovernor(10, 1, 2)
	if _, ok := g.PresentationOf("ghost"); ok {
		t.Fatal("PresentationOf reported an unknown frame")
	}
	if _, ok := g.Presented(42); ok {
		t.Fatal("Presented reported an empty slot")
	}
	mustPresent(t, g, "f0", 0)
	if p, ok := g.PresentationOf("f0"); !ok || p.Slot != 0 {
		t.Fatalf("PresentationOf(f0) = %+v/%v, want slot 0", p, ok)
	}
	if p, ok := g.Presented(0); !ok || p.FrameID != "f0" {
		t.Fatalf("Presented(0) = %+v/%v, want f0", p, ok)
	}
}

func TestSlotBoundaryAndCurrentSlot(t *testing.T) {
	g := newGovernor(10, 1, 2)
	mustPresent(t, g, "f0", 0)
	for slot, want := range map[int64]int64{0: 0, 1: 10, 3: 30} {
		got, err := g.SlotBoundary(slot)
		if err != nil {
			t.Fatalf("SlotBoundary(%d) failed: %v", slot, err)
		}
		if got != want {
			t.Fatalf("SlotBoundary(%d) = %d, want %d", slot, got, want)
		}
	}
	p := mustPresent(t, g, "f1", 12)
	if p.Slot != 1 || p.BoundaryTicks != 10 || g.CurrentSlot() != 1 {
		t.Fatalf("second presentation = %+v, current slot %d", p, g.CurrentSlot())
	}
}

func TestStatsCounts(t *testing.T) {
	g := newGovernor(10, 1, 2)
	mustPresent(t, g, "f0", 0)
	mustPresent(t, g, "f1", 14)
	mustPresent(t, g, "f2", 42)
	stats := g.Stats()
	if stats.Presented != 3 || stats.Late != 2 {
		t.Fatalf("stats = %+v, want three presentations and two late", stats)
	}
	if stats.SkippedSlots != 2 || stats.PhaseResets != 0 {
		t.Fatalf("stats = %+v, want two skipped slots and no phase reset", stats)
	}
}

func TestPhaseResetAfterConsecutiveSkips(t *testing.T) {
	g := newGovernor(10, 1, 2)
	mustPresent(t, g, "f0", 0)
	second := mustPresent(t, g, "f1", 25)
	if second.Slot != 2 || second.SkippedSlots != 1 {
		t.Fatalf("second presentation = %+v, want slot 2 with one skip", second)
	}
	third := mustPresent(t, g, "f2", 48)
	if third.Slot != 4 || third.SkippedSlots != 1 {
		t.Fatalf("third presentation = %+v, want slot 4 with one skip", third)
	}
	if !third.PhaseReset {
		t.Fatalf("third presentation did not report a phase reset: %+v", third)
	}
	if stats := g.Stats(); stats.PhaseResets != 1 {
		t.Fatalf("phase resets = %d, want 1", stats.PhaseResets)
	}
	fourth := mustPresent(t, g, "f3", 55)
	if fourth.Slot != 5 || fourth.BoundaryTicks != 98 {
		t.Fatalf("fourth presentation = %+v, want slot 5 at boundary 98", fourth)
	}
	if fourth.Late || fourth.SkippedSlots != 0 {
		t.Fatalf("fourth presentation flags = %+v, want an on-time frame after reset", fourth)
	}
}

func TestResetPhaseReanchorsBase(t *testing.T) {
	g := newGovernor(10, 1, 2)
	mustPresent(t, g, "f0", 0)
	if err := g.ResetPhase(-1); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative reset error = %v, want ErrInvalidConfig", err)
	}
	if err := g.ResetPhase(100); err != nil {
		t.Fatalf("ResetPhase(100) failed: %v", err)
	}
	if g.CurrentSlot() != 0 {
		t.Fatalf("CurrentSlot after reset = %d, want the presented slot 0", g.CurrentSlot())
	}
	p := mustPresent(t, g, "f1", 105)
	if p.Slot != 1 || p.BoundaryTicks != 110 || p.Late {
		t.Fatalf("presentation after reset = %+v, want slot 1 at boundary 110", p)
	}
}

func TestOneFramePerSlotMonotonic(t *testing.T) {
	g := newGovernor(10, 1, 4)
	for i := 0; i < 6; i++ {
		p := mustPresent(t, g, []string{"a", "b", "c", "d", "e", "f"}[i], 0)
		if p.Slot != int64(i) {
			t.Fatalf("frame %d slot = %d, want %d", i, p.Slot, i)
		}
	}
	for slot := int64(0); slot < 6; slot++ {
		if _, ok := g.Presented(slot); !ok {
			t.Fatalf("slot %d is empty after six same-tick frames", slot)
		}
	}
	if g.CurrentSlot() != 5 {
		t.Fatalf("CurrentSlot = %d, want 5", g.CurrentSlot())
	}
}

func TestSnapshotPreservesSlotsAndSkipStreak(t *testing.T) {
	g := newGovernor(10, 1, 2)
	mustPresent(t, g, "f0", 0)
	mustPresent(t, g, "f1", 25)
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGovernor(10, 1, 2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.CurrentSlot() != 2 {
		t.Fatalf("restored current slot = %d, want 2", restored.CurrentSlot())
	}
	if _, ok := restored.Presented(0); !ok {
		t.Fatal("restored slot 0 is empty")
	}
	if p, ok := restored.Presented(2); !ok || p.FrameID != "f1" {
		t.Fatalf("restored slot 2 = %+v/%v, want f1", p, ok)
	}
	if boundary, err := restored.SlotBoundary(1); err != nil || boundary != 10 {
		t.Fatalf("restored SlotBoundary(1) = %d/%v, want 10", boundary, err)
	}
	next := mustPresent(t, restored, "f2", 48)
	if next.Slot != 4 || !next.PhaseReset {
		t.Fatalf("presentation after restore = %+v, want slot 4 with the preserved skip streak", next)
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	g := newGovernor(10, 1, 2)
	mustPresent(t, g, "f0", 0)
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if g.CurrentSlot() != 0 {
		t.Fatalf("current slot after malformed restore = %d, want 0", g.CurrentSlot())
	}
	if p, ok := g.PresentationOf("f0"); !ok || p.Slot != 0 {
		t.Fatalf("presentation after malformed restore = %+v/%v", p, ok)
	}
	if stats := g.Stats(); stats.Presented != 1 {
		t.Fatalf("stats after malformed restore = %+v, want one presentation", stats)
	}
}

func TestRationalIntervalBoundaries(t *testing.T) {
	g := newGovernor(4, 2, 2)
	first := mustPresent(t, g, "f0", 0)
	if first.Slot != 0 || first.BoundaryTicks != 0 {
		t.Fatalf("first presentation = %+v, want slot 0", first)
	}
	second := mustPresent(t, g, "f1", 3)
	if second.Slot != 1 || second.BoundaryTicks != 2 {
		t.Fatalf("second presentation = %+v, want slot 1 at boundary 2", second)
	}
	if !second.Late {
		t.Fatalf("second presentation should be late: %+v", second)
	}
	for slot, want := range map[int64]int64{1: 2, 2: 4, 3: 6} {
		got, err := g.SlotBoundary(slot)
		if err != nil {
			t.Fatalf("SlotBoundary(%d) failed: %v", slot, err)
		}
		if got != want {
			t.Fatalf("SlotBoundary(%d) = %d, want %d", slot, got, want)
		}
	}
}
