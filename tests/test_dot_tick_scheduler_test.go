package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-01"
)

func newDotScheduler(maxPerTarget, maxTicks int) *impl.DotTickScheduler {
	return impl.NewDotTickScheduler(impl.DotConfig{
		MaxInstancesPerTarget: maxPerTarget,
		MaxTicksPerInstance:   maxTicks,
	})
}

func dotSpec(source, target string, damage, interval, duration int) impl.DotSpec {
	return impl.DotSpec{
		SourceKey: source,
		TargetID:  target,
		Damage:    damage,
		Interval:  interval,
		Duration:  duration,
	}
}

func mustApplyDot(t *testing.T, s *impl.DotTickScheduler, spec impl.DotSpec) impl.DotInstance {
	t.Helper()
	instance, err := s.Apply(spec)
	if err != nil {
		t.Fatalf("Apply(%+v) failed: %v", spec, err)
	}
	return instance
}

func TestApplyValidatesSpec(t *testing.T) {
	s := newDotScheduler(4, 0)
	bad := []impl.DotSpec{
		dotSpec("", "target-1", 5, 10, 20),
		dotSpec("source-1", "", 5, 10, 20),
		dotSpec("source-1", "target-1", 0, 10, 20),
		dotSpec("source-1", "target-1", 5, 0, 20),
		dotSpec("source-1", "target-1", 5, 10, 0),
	}
	for _, spec := range bad {
		if _, err := s.Apply(spec); !errors.Is(err, impl.ErrInvalidSpec) {
			t.Fatalf("Apply(%+v) error = %v, want ErrInvalidSpec", spec, err)
		}
	}
	if stats := s.Stats(); stats.Active != 0 || stats.Applied != 0 {
		t.Fatalf("stats after rejected specs = %+v, want empty", stats)
	}
}

func TestApplyCreatesInstanceWithPhase(t *testing.T) {
	s := newDotScheduler(4, 0)
	instance := mustApplyDot(t, s, dotSpec("source-1", "target-1", 7, 10, 30))
	if instance.InstanceID != 1 || instance.SourceKey != "source-1" || instance.TargetID != "target-1" {
		t.Fatalf("instance identity = %+v, want id 1 on source-1/target-1", instance)
	}
	if instance.Phase != 0 || instance.ApplyFrame != 0 || instance.ExpireFrame != 30 || instance.TicksDone != 0 {
		t.Fatalf("instance timing = %+v, want phase 0, apply 0, expire 30 and no ticks", instance)
	}
	active := s.Active("target-1")
	if len(active) != 1 || active[0].InstanceID != 1 {
		t.Fatalf("Active = %+v, want the single new instance", active)
	}
	if stats := s.Stats(); stats.Active != 1 || stats.Applied != 1 || stats.Refreshes != 0 {
		t.Fatalf("stats = %+v, want one active and one applied", stats)
	}
}

func TestAdvanceBeforePhaseSettlesNothing(t *testing.T) {
	s := newDotScheduler(4, 0)
	mustApplyDot(t, s, dotSpec("source-1", "target-1", 7, 10, 30))
	ticks, err := s.Advance(9)
	if err != nil {
		t.Fatalf("Advance(9) failed: %v", err)
	}
	if len(ticks) != 0 {
		t.Fatalf("Advance(9) settled %+v, want no ticks before the phase", ticks)
	}
	active := s.Active("target-1")
	if len(active) != 1 || active[0].TicksDone != 0 {
		t.Fatalf("active after frame 9 = %+v, want no settled ticks", active)
	}
	if stats := s.Stats(); stats.Ticks != 0 || stats.Damage != 0 {
		t.Fatalf("stats after frame 9 = %+v, want no ticks and no damage", stats)
	}
}

func TestAdvanceSettlesFirstTickOnPhaseFrame(t *testing.T) {
	s := newDotScheduler(4, 0)
	mustApplyDot(t, s, dotSpec("source-1", "target-1", 7, 10, 30))
	ticks, err := s.Advance(10)
	if err != nil {
		t.Fatalf("Advance(10) failed: %v", err)
	}
	if len(ticks) != 1 {
		t.Fatalf("Advance(10) settled %d ticks, want exactly one", len(ticks))
	}
	tick := ticks[0]
	if tick.Frame != 10 || tick.Amount != 7 || tick.TickIndex != 1 || tick.SourceKey != "source-1" {
		t.Fatalf("first tick = %+v, want frame 10, amount 7 and index 1", tick)
	}
	if active := s.Active("target-1"); len(active) != 1 || active[0].TicksDone != 1 {
		t.Fatalf("active after first tick = %+v, want one tick done", active)
	}
	if stats := s.Stats(); stats.Ticks != 1 || stats.Damage != 7 {
		t.Fatalf("stats after first tick = %+v, want one tick and damage 7", stats)
	}
}

func TestAdvanceSettlesRepeatedTicksUntilExpiry(t *testing.T) {
	s := newDotScheduler(4, 0)
	mustApplyDot(t, s, dotSpec("source-1", "target-1", 7, 10, 25))
	ticks, err := s.Advance(35)
	if err != nil {
		t.Fatalf("Advance(35) failed: %v", err)
	}
	if len(ticks) != 2 {
		t.Fatalf("Advance(35) settled %d ticks, want 2", len(ticks))
	}
	if ticks[0].Frame != 10 || ticks[1].Frame != 20 {
		t.Fatalf("tick frames = %d/%d, want 10/20", ticks[0].Frame, ticks[1].Frame)
	}
	if stats := s.Stats(); stats.Ticks != 2 || stats.Damage != 14 || stats.Active != 0 {
		t.Fatalf("stats after expiry = %+v, want 2 ticks, damage 14 and no active", stats)
	}
}

func TestSameSourceRefreshKeepsSingleInstance(t *testing.T) {
	s := newDotScheduler(4, 0)
	first := mustApplyDot(t, s, dotSpec("source-1", "target-1", 7, 10, 10))
	if err := s.SetFrame(5); err != nil {
		t.Fatalf("SetFrame(5) failed: %v", err)
	}
	second := mustApplyDot(t, s, dotSpec("source-1", "target-1", 7, 10, 10))
	if second.InstanceID != first.InstanceID {
		t.Fatalf("refresh instance id = %d, want %d", second.InstanceID, first.InstanceID)
	}
	if second.ExpireFrame != 15 {
		t.Fatalf("refresh expire frame = %d, want 15", second.ExpireFrame)
	}
	if active := s.Active("target-1"); len(active) != 1 {
		t.Fatalf("active after refresh = %+v, want one instance", active)
	}
	if stats := s.Stats(); stats.Active != 1 || stats.Applied != 1 || stats.Refreshes != 1 {
		t.Fatalf("stats after refresh = %+v, want one applied and one refresh", stats)
	}
}

func TestTargetBudgetRejectsThirdInstance(t *testing.T) {
	s := newDotScheduler(2, 0)
	mustApplyDot(t, s, dotSpec("source-1", "target-1", 5, 10, 20))
	mustApplyDot(t, s, dotSpec("source-2", "target-1", 5, 10, 20))
	if _, err := s.Apply(dotSpec("source-3", "target-1", 5, 10, 20)); !errors.Is(err, impl.ErrTargetBudget) {
		t.Fatalf("third apply error = %v, want ErrTargetBudget", err)
	}
	if active := s.Active("target-1"); len(active) != 2 {
		t.Fatalf("active at budget = %+v, want two instances", active)
	}
	if stats := s.Stats(); stats.Applied != 2 {
		t.Fatalf("applied at budget = %d, want 2", stats.Applied)
	}
}

func TestDispelRemovesTargetInstances(t *testing.T) {
	s := newDotScheduler(4, 0)
	mustApplyDot(t, s, dotSpec("source-1", "target-1", 5, 10, 20))
	mustApplyDot(t, s, dotSpec("source-2", "target-1", 5, 10, 20))
	mustApplyDot(t, s, dotSpec("source-3", "target-2", 5, 10, 20))
	removed, err := s.Dispel("target-1")
	if err != nil {
		t.Fatalf("Dispel(target-1) failed: %v", err)
	}
	if len(removed) != 2 || removed[0].InstanceID != 1 || removed[1].InstanceID != 2 {
		t.Fatalf("dispelled instances = %+v, want ids 1 and 2 in order", removed)
	}
	if active := s.Active("target-1"); len(active) != 0 {
		t.Fatalf("active after dispel = %+v, want none", active)
	}
	if active := s.Active("target-2"); len(active) != 1 {
		t.Fatalf("other target after dispel = %+v, want its instance intact", active)
	}
	if stats := s.Stats(); stats.Dispelled != 2 || stats.Active != 1 {
		t.Fatalf("stats after dispel = %+v, want two dispelled and one active", stats)
	}
}

func TestExpiryRemovesWithoutExtraTick(t *testing.T) {
	s := newDotScheduler(4, 0)
	mustApplyDot(t, s, dotSpec("source-1", "target-1", 7, 10, 5))
	ticks, err := s.Advance(6)
	if err != nil {
		t.Fatalf("Advance(6) failed: %v", err)
	}
	if len(ticks) != 0 {
		t.Fatalf("Advance(6) settled %+v, want no tick before expiry", ticks)
	}
	if active := s.Active("target-1"); len(active) != 0 {
		t.Fatalf("active after expiry = %+v, want none", active)
	}
	more, err := s.Advance(30)
	if err != nil {
		t.Fatalf("Advance(30) failed: %v", err)
	}
	if len(more) != 0 {
		t.Fatalf("Advance(30) settled %+v after expiry, want none", more)
	}
}

func TestSameFrameTicksFollowCreationOrder(t *testing.T) {
	s := newDotScheduler(4, 0)
	first := mustApplyDot(t, s, dotSpec("source-b", "target-b", 3, 10, 20))
	second := mustApplyDot(t, s, dotSpec("source-a", "target-a", 4, 10, 20))
	ticks, err := s.Advance(10)
	if err != nil {
		t.Fatalf("Advance(10) failed: %v", err)
	}
	if len(ticks) != 2 {
		t.Fatalf("Advance(10) settled %d ticks, want 2", len(ticks))
	}
	if ticks[0].SourceKey != "source-b" || ticks[0].InstanceID != first.InstanceID {
		t.Fatalf("first settled tick = %+v, want the earlier instance", ticks[0])
	}
	if ticks[1].SourceKey != "source-a" || ticks[1].InstanceID != second.InstanceID {
		t.Fatalf("second settled tick = %+v, want the later instance", ticks[1])
	}
	if ticks[0].Frame != 10 || ticks[1].Frame != 10 {
		t.Fatalf("tick frames = %d/%d, want 10/10", ticks[0].Frame, ticks[1].Frame)
	}
}

func TestMaxTicksRemovesInstance(t *testing.T) {
	s := newDotScheduler(4, 2)
	mustApplyDot(t, s, dotSpec("source-1", "target-1", 3, 5, 100))
	ticks, err := s.Advance(30)
	if err != nil {
		t.Fatalf("Advance(30) failed: %v", err)
	}
	if len(ticks) != 2 {
		t.Fatalf("Advance(30) settled %d ticks, want the tick bound of 2", len(ticks))
	}
	if ticks[1].TickIndex != 2 {
		t.Fatalf("last tick index = %d, want 2", ticks[1].TickIndex)
	}
	if active := s.Active("target-1"); len(active) != 0 {
		t.Fatalf("active after tick bound = %+v, want none", active)
	}
	if stats := s.Stats(); stats.Ticks != 2 || stats.Damage != 6 {
		t.Fatalf("stats after tick bound = %+v, want 2 ticks and damage 6", stats)
	}
}

func TestSnapshotRestorePreservesPhase(t *testing.T) {
	s := newDotScheduler(4, 0)
	first := mustApplyDot(t, s, dotSpec("source-1", "target-1", 4, 10, 30))
	if err := s.SetFrame(8); err != nil {
		t.Fatalf("SetFrame(8) failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDotScheduler(4, 0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Frame() != 8 {
		t.Fatalf("restored frame = %d, want 8", restored.Frame())
	}
	active := restored.Active("target-1")
	if len(active) != 1 {
		t.Fatalf("restored active = %+v, want one instance", active)
	}
	if active[0].InstanceID != first.InstanceID || active[0].Phase != 0 || active[0].ExpireFrame != 30 {
		t.Fatalf("restored instance = %+v, want id %d, phase 0 and expire 30", active[0], first.InstanceID)
	}
	ticks, err := restored.Advance(10)
	if err != nil || len(ticks) != 1 || ticks[0].Frame != 10 {
		t.Fatalf("restored Advance(10) = %+v/%v, want one tick at frame 10", ticks, err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	s := newDotScheduler(4, 0)
	mustApplyDot(t, s, dotSpec("source-1", "target-1", 4, 10, 30))
	if err := s.Restore([]byte("not-a-dot-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if active := s.Active("target-1"); len(active) != 1 || active[0].InstanceID != 1 {
		t.Fatalf("active after bad restore = %+v, want the original instance", active)
	}
}

func TestFrameCannotMoveBackwards(t *testing.T) {
	s := newDotScheduler(4, 0)
	if err := s.SetFrame(10); err != nil {
		t.Fatalf("SetFrame(10) failed: %v", err)
	}
	if err := s.SetFrame(9); !errors.Is(err, impl.ErrFrameBackwards) {
		t.Fatalf("SetFrame(9) error = %v, want ErrFrameBackwards", err)
	}
	if _, err := s.Advance(5); !errors.Is(err, impl.ErrFrameBackwards) {
		t.Fatalf("Advance(5) error = %v, want ErrFrameBackwards", err)
	}
	if s.Frame() != 10 {
		t.Fatalf("frame after rejected moves = %d, want 10", s.Frame())
	}
}

func TestConcurrentSameSourceApplyKeepsOneInstance(t *testing.T) {
	s := newDotScheduler(4, 0)
	const workers = 32
	var wg sync.WaitGroup
	ids := make(chan int, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			instance, err := s.Apply(dotSpec("source-1", "target-1", 5, 10, 30))
			errs <- err
			ids <- instance.InstanceID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent apply error = %v, want nil", err)
		}
	}
	var want int
	for id := range ids {
		if id == 0 {
			t.Fatal("concurrent apply returned an empty instance id")
		}
		if want == 0 {
			want = id
		}
		if id != want {
			t.Fatalf("instance ids diverged: %d vs %d", id, want)
		}
	}
	if stats := s.Stats(); stats.Active != 1 || stats.Applied != 1 || stats.Refreshes != workers-1 {
		t.Fatalf("stats after concurrent apply = %+v, want one instance and %d refreshes", stats, workers-1)
	}
}
