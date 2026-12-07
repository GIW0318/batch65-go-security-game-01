package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-03"
)

func newRideWarden() *impl.MountedRideWarden {
	return impl.NewMountedRideWarden(impl.RideConfig{
		MaxMountsPerRider: 2,
		DismountThreshold: 10,
		RemountCooldown:   10,
		FallStunFrames:    3,
	})
}

func mustSummon(t *testing.T, w *impl.MountedRideWarden, riderID, mountID string) impl.Mount {
	t.Helper()
	mount, err := w.Summon(riderID, mountID)
	if err != nil {
		t.Fatalf("Summon(%q, %q) failed: %v", riderID, mountID, err)
	}
	return mount
}

func mustRide(t *testing.T, w *impl.MountedRideWarden, riderID, mountID string) impl.RideState {
	t.Helper()
	state, err := w.Ride(riderID, mountID)
	if err != nil {
		t.Fatalf("Ride(%q, %q) failed: %v", riderID, mountID, err)
	}
	return state
}

func mustHit(t *testing.T, w *impl.MountedRideWarden, riderID string, damage int) impl.RideState {
	t.Helper()
	state, err := w.ApplyHit(riderID, damage)
	if err != nil {
		t.Fatalf("ApplyHit(%q, %d) failed: %v", riderID, damage, err)
	}
	return state
}

func TestSummonValidatesAndCapsMounts(t *testing.T) {
	w := newRideWarden()
	if _, err := w.Summon("", "mount-1"); !errors.Is(err, impl.ErrInvalidID) {
		t.Fatalf("blank rider error = %v, want ErrInvalidID", err)
	}
	if _, err := w.Summon("rider-1", " "); !errors.Is(err, impl.ErrInvalidID) {
		t.Fatalf("blank mount error = %v, want ErrInvalidID", err)
	}
	mustSummon(t, w, "rider-1", "mount-1")
	if _, err := w.Summon("rider-1", "mount-1"); !errors.Is(err, impl.ErrMountExists) {
		t.Fatalf("duplicate mount error = %v, want ErrMountExists", err)
	}
	mustSummon(t, w, "rider-1", "mount-2")
	if _, err := w.Summon("rider-1", "mount-3"); !errors.Is(err, impl.ErrRiderBudget) {
		t.Fatalf("third mount error = %v, want ErrRiderBudget", err)
	}
}

func TestSummonPutsMountInFollowingState(t *testing.T) {
	w := newRideWarden()
	if err := w.SetFrame(7); err != nil {
		t.Fatalf("SetFrame(7) failed: %v", err)
	}
	mount := mustSummon(t, w, "rider-1", "mount-1")
	if mount.MountID != "mount-1" || mount.RiderID != "rider-1" || mount.State != "following" {
		t.Fatalf("summoned mount = %+v, want mount-1 following rider-1", mount)
	}
	if mount.SummonFrame != 7 {
		t.Fatalf("summon frame = %d, want 7", mount.SummonFrame)
	}
	if stats := w.Stats(); stats.Summoned != 1 {
		t.Fatalf("summoned = %d, want 1", stats.Summoned)
	}
}

func TestRideBindsMountAndTransfersControl(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	state := mustRide(t, w, "rider-1", "mount-1")
	if !state.Riding || state.MountID != "mount-1" || state.MountState != "ridden" {
		t.Fatalf("ride state = %+v, want riding mount-1 in ridden state", state)
	}
	current, ok := w.Current("rider-1")
	if !ok || !current.Riding || current.MountID != "mount-1" {
		t.Fatalf("Current = %+v/%v, want the bound mount", current, ok)
	}
	if stats := w.Stats(); stats.Mounted != 1 {
		t.Fatalf("mounted = %d, want 1", stats.Mounted)
	}
}

func TestRideIsIdempotentForSameMount(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	mustSummon(t, w, "rider-1", "mount-2")
	first := mustRide(t, w, "rider-1", "mount-1")
	second := mustRide(t, w, "rider-1", "mount-1")
	if second.MountID != first.MountID || !second.Riding {
		t.Fatalf("repeat ride = %+v, want the first binding", second)
	}
	if stats := w.Stats(); stats.Mounted != 1 {
		t.Fatalf("mounted after repeat = %d, want 1", stats.Mounted)
	}
	if _, err := w.Ride("rider-1", "mount-2"); !errors.Is(err, impl.ErrAlreadyRiding) {
		t.Fatalf("switch mount error = %v, want ErrAlreadyRiding", err)
	}
	if state, ok := w.Current("rider-1"); !ok || state.MountID != "mount-1" {
		t.Fatalf("Current after rejected switch = %+v/%v, want mount-1", state, ok)
	}
}

func TestRideRejectsUnknownAndRoutedMounts(t *testing.T) {
	w := newRideWarden()
	if _, err := w.Ride("rider-1", "mount-ghost"); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("unknown mount error = %v, want ErrMountNotFound", err)
	}
	mustSummon(t, w, "rider-1", "mount-1")
	if _, err := w.DefeatMount("mount-1"); err != nil {
		t.Fatalf("DefeatMount failed: %v", err)
	}
	if _, err := w.Ride("rider-1", "mount-1"); !errors.Is(err, impl.ErrMountRouted) {
		t.Fatalf("routed mount error = %v, want ErrMountRouted", err)
	}
}

func TestHitsBelowThresholdKeepRiding(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	mustRide(t, w, "rider-1", "mount-1")
	state := mustHit(t, w, "rider-1", 4)
	if !state.Riding || state.Stunned || state.HitDamage != 4 {
		t.Fatalf("state after small hit = %+v, want riding with damage 4", state)
	}
	state = mustHit(t, w, "rider-1", 5)
	if !state.Riding || state.HitDamage != 9 {
		t.Fatalf("state after second hit = %+v, want riding with damage 9", state)
	}
	if stats := w.Stats(); stats.Dismounted != 0 {
		t.Fatalf("dismounted below threshold = %d, want 0", stats.Dismounted)
	}
}

func TestThresholdHitDismountsAndStuns(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	mustRide(t, w, "rider-1", "mount-1")
	state := mustHit(t, w, "rider-1", 10)
	if state.Riding {
		t.Fatalf("state at threshold = %+v, want dismounted", state)
	}
	if !state.Stunned || state.StunUntil != 3 || state.CooldownUntil != 10 {
		t.Fatalf("timers at threshold = %+v, want stun until 3 and cooldown until 10", state)
	}
	if state.MountID != "mount-1" || state.MountState != "following" {
		t.Fatalf("mount after dismount = %+v, want mount-1 back to following", state)
	}
	if state.HitDamage != 0 {
		t.Fatalf("hit damage after dismount = %d, want 0", state.HitDamage)
	}
	if stats := w.Stats(); stats.Dismounted != 1 {
		t.Fatalf("dismounted = %d, want 1", stats.Dismounted)
	}
}

func TestCooldownBlocksRemountUntilExpired(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	mustRide(t, w, "rider-1", "mount-1")
	mustHit(t, w, "rider-1", 10)
	if err := w.Advance(4); err != nil {
		t.Fatalf("Advance(4) failed: %v", err)
	}
	if _, err := w.Ride("rider-1", "mount-1"); !errors.Is(err, impl.ErrCooldown) {
		t.Fatalf("ride during cooldown error = %v, want ErrCooldown", err)
	}
	if err := w.Advance(10); err != nil {
		t.Fatalf("Advance(10) failed: %v", err)
	}
	state := mustRide(t, w, "rider-1", "mount-1")
	if !state.Riding || state.HitDamage != 0 {
		t.Fatalf("remount state = %+v, want riding with a fresh damage counter", state)
	}
}

func TestDefeatWhileRiddenForcesDismount(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	mustRide(t, w, "rider-1", "mount-1")
	state, err := w.DefeatMount("mount-1")
	if err != nil {
		t.Fatalf("DefeatMount failed: %v", err)
	}
	if state.Riding || !state.Stunned {
		t.Fatalf("state after defeat = %+v, want dismounted and stunned", state)
	}
	current, ok := w.Current("rider-1")
	if !ok || current.MountState != "routed" || current.Riding {
		t.Fatalf("Current after defeat = %+v/%v, want routed and not riding", current, ok)
	}
	if stats := w.Stats(); stats.Defeated != 1 || stats.Dismounted != 1 {
		t.Fatalf("stats after defeat = %+v, want one defeat and one dismount", stats)
	}
}

func TestDefeatWhileFollowingOnlyRoutes(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	state, err := w.DefeatMount("mount-1")
	if err != nil {
		t.Fatalf("DefeatMount failed: %v", err)
	}
	if state.Stunned || state.Riding {
		t.Fatalf("rider state after following defeat = %+v, want no stun and no ride", state)
	}
	current, ok := w.Current("rider-1")
	if !ok || current.MountState != "routed" {
		t.Fatalf("Current after following defeat = %+v/%v, want routed mount", current, ok)
	}
	if _, err := w.DefeatMount("mount-ghost"); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("unknown defeat error = %v, want ErrMountNotFound", err)
	}
}

func TestFrameCannotMoveBackwards(t *testing.T) {
	w := newRideWarden()
	if err := w.SetFrame(10); err != nil {
		t.Fatalf("SetFrame(10) failed: %v", err)
	}
	if err := w.SetFrame(9); !errors.Is(err, impl.ErrFrameBackwards) {
		t.Fatalf("backwards SetFrame error = %v, want ErrFrameBackwards", err)
	}
	if err := w.Advance(5); !errors.Is(err, impl.ErrFrameBackwards) {
		t.Fatalf("backwards Advance error = %v, want ErrFrameBackwards", err)
	}
	if w.Frame() != 10 {
		t.Fatalf("frame after rejected moves = %d, want 10", w.Frame())
	}
}

func TestStatsAggregateRideEvents(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	mustSummon(t, w, "rider-1", "mount-2")
	mustRide(t, w, "rider-1", "mount-1")
	mustHit(t, w, "rider-1", 10)
	if _, err := w.DefeatMount("mount-2"); err != nil {
		t.Fatalf("DefeatMount failed: %v", err)
	}
	stats := w.Stats()
	if stats.Summoned != 2 || stats.Mounted != 1 || stats.Dismounted != 1 || stats.Defeated != 1 {
		t.Fatalf("stats = %+v, want 2 summoned, 1 mounted, 1 dismounted and 1 defeated", stats)
	}
}

func TestSnapshotRestorePreservesRideState(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	mustRide(t, w, "rider-1", "mount-1")
	mustHit(t, w, "rider-1", 4)
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRideWarden()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	current, ok := restored.Current("rider-1")
	if !ok || !current.Riding || current.HitDamage != 4 {
		t.Fatalf("restored state = %+v/%v, want riding with damage 4", current, ok)
	}
	if err := restored.Advance(5); err != nil {
		t.Fatalf("Advance after restore failed: %v", err)
	}
	state, err := restored.ApplyHit("rider-1", 6)
	if err != nil {
		t.Fatalf("ApplyHit after restore failed: %v", err)
	}
	if state.Riding || !state.Stunned || state.StunUntil != 8 || state.CooldownUntil != 15 {
		t.Fatalf("state after restored threshold = %+v, want stun until 8 and cooldown until 15", state)
	}
}

func TestRestoreRejectsMalformedAndKeepsBinding(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	mustRide(t, w, "rider-1", "mount-1")
	if err := w.Restore([]byte("not-a-ride-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	current, ok := w.Current("rider-1")
	if !ok || !current.Riding || current.MountID != "mount-1" {
		t.Fatalf("binding after bad restore = %+v/%v, want mount-1 still ridden", current, ok)
	}
}

func TestConcurrentThresholdHitDismountsOnce(t *testing.T) {
	w := newRideWarden()
	mustSummon(t, w, "rider-1", "mount-1")
	mustRide(t, w, "rider-1", "mount-1")
	const workers = 32
	var wg sync.WaitGroup
	states := make(chan impl.RideState, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			state, err := w.ApplyHit("rider-1", 10)
			states <- state
			errs <- err
		}()
	}
	wg.Wait()
	close(states)
	close(errs)
	dismounts := 0
	for state := range states {
		if !state.Riding && state.Stunned {
			dismounts++
		}
	}
	for err := range errs {
		if err != nil && !errors.Is(err, impl.ErrNotRiding) {
			t.Fatalf("concurrent hit error = %v, want nil or ErrNotRiding", err)
		}
	}
	if dismounts != 1 {
		t.Fatalf("concurrent dismounts = %d, want exactly one", dismounts)
	}
	if stats := w.Stats(); stats.Dismounted != 1 {
		t.Fatalf("dismounted counter = %d, want 1", stats.Dismounted)
	}
}
