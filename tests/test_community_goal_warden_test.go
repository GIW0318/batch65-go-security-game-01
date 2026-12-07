package task

import (
	"errors"
	"reflect"
	"strconv"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-other-03"
)

func newGoalWarden(cfg impl.GoalConfig) *impl.CommunityGoalWarden {
	return impl.NewCommunityGoalWarden(cfg)
}

func contribution(eventID, playerID string, amount, frame int64) impl.Contribution {
	return impl.Contribution{EventID: eventID, PlayerID: playerID, Amount: amount, Frame: frame}
}

func mustContribute(t *testing.T, w *impl.CommunityGoalWarden, c impl.Contribution) impl.GoalView {
	t.Helper()
	view, err := w.Contribute(c)
	if err != nil {
		t.Fatalf("Contribute(%+v) failed: %v", c, err)
	}
	return view
}

func TestConfigValidation(t *testing.T) {
	cases := []impl.GoalConfig{
		{},
		{Thresholds: []int64{10, 10}, PersonalCap: 100},
		{Thresholds: []int64{20, 10}, PersonalCap: 100},
		{Thresholds: []int64{0, 10}, PersonalCap: 100},
		{Thresholds: []int64{10, 20}, PersonalCap: 0},
	}
	for _, cfg := range cases {
		w := newGoalWarden(cfg)
		if _, err := w.Contribute(contribution("e1", "p1", 1, 0)); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("Contribute with %+v error = %v, want ErrInvalidConfig", cfg, err)
		}
	}
}

func TestContributeAccumulates(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{50, 100}, PersonalCap: 100})
	view := mustContribute(t, w, contribution("e1", "p1", 30, 5))
	if view.Total != 30 || view.Sealed {
		t.Fatalf("view = %+v, want total 30 and not sealed", view)
	}
	if len(view.Stages) != 2 {
		t.Fatalf("stage count = %d, want 2", len(view.Stages))
	}
	for _, stage := range view.Stages {
		if stage.State != impl.StageLocked {
			t.Fatalf("stage %d = %+v, want locked", stage.Index, stage)
		}
	}
	if got := w.PersonalTotal("p1"); got != 30 {
		t.Fatalf("PersonalTotal = %d, want 30", got)
	}
	if got := w.PlayerContributionCount("p1"); got != 1 {
		t.Fatalf("PlayerContributionCount = %d, want 1", got)
	}
	stats := w.Stats()
	if stats.Total != 30 || stats.Players != 1 || stats.Contributions != 1 || stats.Unlocked != 0 || stats.Claimed != 0 || stats.Sealed {
		t.Fatalf("stats = %+v, want one player with 30 and no stage", stats)
	}
}

func TestDuplicateEventIsIgnored(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{50, 100}, PersonalCap: 100})
	mustContribute(t, w, contribution("e1", "p1", 30, 5))
	view := mustContribute(t, w, contribution("e1", "p1", 99, 6))
	if view.Total != 30 {
		t.Fatalf("total after duplicate = %d, want 30", view.Total)
	}
	if got := w.PersonalTotal("p1"); got != 30 {
		t.Fatalf("personal total after duplicate = %d, want 30", got)
	}
	if got := w.PlayerContributionCount("p1"); got != 1 {
		t.Fatalf("event count after duplicate = %d, want 1", got)
	}
}

func TestInvalidContributionRejected(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{10}, PersonalCap: 100})
	cases := []impl.Contribution{
		{EventID: " ", PlayerID: "p1", Amount: 1, Frame: 0},
		{EventID: "e1", PlayerID: "", Amount: 1, Frame: 0},
		{EventID: "e1", PlayerID: "p1", Amount: 0, Frame: 0},
		{EventID: "e1", PlayerID: "p1", Amount: -5, Frame: 0},
	}
	for _, c := range cases {
		if _, err := w.Contribute(c); !errors.Is(err, impl.ErrInvalidContribution) {
			t.Fatalf("Contribute(%+v) error = %v, want ErrInvalidContribution", c, err)
		}
	}
	if got := w.Total(); got != 0 {
		t.Fatalf("total after rejected contributions = %d, want 0", got)
	}
	if got := w.Stats().Contributions; got != 0 {
		t.Fatalf("recorded events = %d, want 0", got)
	}
}

func TestPersonalCapTruncates(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{50, 100}, PersonalCap: 10})
	mustContribute(t, w, contribution("e1", "p1", 6, 0))
	if got := w.PersonalTotal("p1"); got != 6 {
		t.Fatalf("personal total = %d, want 6", got)
	}
	mustContribute(t, w, contribution("e2", "p1", 6, 1))
	if got := w.PersonalTotal("p1"); got != 10 {
		t.Fatalf("capped personal total = %d, want 10", got)
	}
	if got := w.PlayerContributionCount("p1"); got != 2 {
		t.Fatalf("event count = %d, want 2", got)
	}
}

func TestThresholdUnlocksStage(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{50, 100}, PersonalCap: 100})
	mustContribute(t, w, contribution("e1", "p1", 49, 6))
	stages := w.Stages()
	if stages[0].State != impl.StageLocked {
		t.Fatalf("stage 0 before the threshold = %+v, want locked", stages[0])
	}
	mustContribute(t, w, contribution("e2", "p2", 1, 7))
	stages = w.Stages()
	if stages[0].State != impl.StageUnlocked || stages[0].UnlockedFrame != 7 {
		t.Fatalf("stage 0 = %+v, want unlocked at frame 7", stages[0])
	}
	if stages[1].State != impl.StageLocked {
		t.Fatalf("stage 1 = %+v, want still locked", stages[1])
	}
	if w.Total() != 50 || w.Sealed() {
		t.Fatalf("total/sealed = %d/%v, want 50/false", w.Total(), w.Sealed())
	}
}

func TestClaimStageOnce(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{50, 100}, PersonalCap: 100})
	mustContribute(t, w, contribution("e1", "p1", 50, 5))
	stage, err := w.ClaimStage(0, 10)
	if err != nil {
		t.Fatalf("ClaimStage(0) failed: %v", err)
	}
	if stage.State != impl.StageClaimed || stage.ClaimedFrame != 10 {
		t.Fatalf("claimed stage = %+v, want claimed at frame 10", stage)
	}
	if _, err := w.ClaimStage(0, 11); !errors.Is(err, impl.ErrStageClaimed) {
		t.Fatalf("second claim error = %v, want ErrStageClaimed", err)
	}
}

func TestClaimLockedStageRejected(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{10, 20}, PersonalCap: 100})
	mustContribute(t, w, contribution("e1", "p1", 10, 0))
	if _, err := w.ClaimStage(1, 5); !errors.Is(err, impl.ErrStageLocked) {
		t.Fatalf("locked stage claim error = %v, want ErrStageLocked", err)
	}
	if _, err := w.ClaimStage(0, 5); err != nil {
		t.Fatalf("unlocked stage claim failed: %v", err)
	}
}

func TestClaimOrderEnforced(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{10, 20}, PersonalCap: 100})
	mustContribute(t, w, contribution("e1", "p1", 10, 0))
	mustContribute(t, w, contribution("e2", "p1", 10, 0))
	if _, err := w.ClaimStage(1, 20); !errors.Is(err, impl.ErrClaimOrder) {
		t.Fatalf("out of order claim error = %v, want ErrClaimOrder", err)
	}
	if _, err := w.ClaimStage(0, 20); err != nil {
		t.Fatalf("first claim failed: %v", err)
	}
	if _, err := w.ClaimStage(1, 21); err != nil {
		t.Fatalf("second claim failed: %v", err)
	}
}

func TestClaimRejectsUnknownStage(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{10}, PersonalCap: 100})
	mustContribute(t, w, contribution("e1", "p1", 10, 0))
	if len(w.Stages()) != 1 {
		t.Fatalf("stage count = %d, want 1", len(w.Stages()))
	}
	for _, index := range []int{-1, 1} {
		if _, err := w.ClaimStage(index, 5); !errors.Is(err, impl.ErrStageNotFound) {
			t.Fatalf("ClaimStage(%d) error = %v, want ErrStageNotFound", index, err)
		}
	}
}

func TestGoalSealsAfterLastStage(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{10, 20}, PersonalCap: 100})
	mustContribute(t, w, contribution("e1", "p1", 10, 0))
	if w.Sealed() {
		t.Fatal("goal sealed before the last stage was unlocked")
	}
	mustContribute(t, w, contribution("e2", "p1", 10, 1))
	if !w.Sealed() {
		t.Fatal("goal not sealed after the last stage was unlocked")
	}
	stages := w.Stages()
	if stages[1].State != impl.StageUnlocked {
		t.Fatalf("last stage = %+v, want unlocked", stages[1])
	}
	if stats := w.Stats(); !stats.Sealed {
		t.Fatalf("stats = %+v, want the sealed flag", stats)
	}
}

func TestStatsAfterClaims(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{10, 20}, PersonalCap: 100})
	mustContribute(t, w, contribution("e1", "p1", 10, 0))
	if _, err := w.ClaimStage(0, 5); err != nil {
		t.Fatalf("first claim failed: %v", err)
	}
	mustContribute(t, w, contribution("e2", "p1", 10, 1))
	if _, err := w.ClaimStage(1, 6); err != nil {
		t.Fatalf("second claim failed: %v", err)
	}
	stats := w.Stats()
	if stats.Total != 20 || stats.Players != 1 || stats.Contributions != 2 {
		t.Fatalf("stats = %+v, want total 20 from one player and two events", stats)
	}
	if stats.Unlocked != 2 || stats.Claimed != 2 || !stats.Sealed {
		t.Fatalf("stats = %+v, want two unlocked, two claimed and sealed", stats)
	}
}

func TestSnapshotRestoresEventDedup(t *testing.T) {
	cfg := impl.GoalConfig{Thresholds: []int64{10, 20}, PersonalCap: 100}
	w := newGoalWarden(cfg)
	mustContribute(t, w, contribution("e1", "p1", 10, 0))
	if _, err := w.ClaimStage(0, 5); err != nil {
		t.Fatalf("ClaimStage failed: %v", err)
	}
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGoalWarden(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(restored.Config(), cfg) {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), cfg)
	}
	replayed := mustContribute(t, restored, contribution("e1", "p1", 10, 6))
	if replayed.Total != 10 {
		t.Fatalf("total after replaying a seen event = %d, want 10", replayed.Total)
	}
	if got := restored.PlayerContributionCount("p1"); got != 1 {
		t.Fatalf("event count after replay = %d, want 1", got)
	}
	mustContribute(t, restored, contribution("e2", "p1", 10, 7))
	if !restored.Sealed() {
		t.Fatal("restored goal did not seal after the second stage")
	}
	if _, err := restored.ClaimStage(1, 8); err != nil {
		t.Fatalf("claim after restore failed: %v", err)
	}
	stats := restored.Stats()
	if stats.Total != 20 || stats.Contributions != 2 || stats.Claimed != 2 {
		t.Fatalf("stats = %+v, want total 20, two events, two claims", stats)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{10, 20}, PersonalCap: 100})
	mustContribute(t, w, contribution("e1", "p1", 10, 0))
	if err := w.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := w.Total(); got != 10 {
		t.Fatalf("total after bad restore = %d, want 10", got)
	}
	if stages := w.Stages(); stages[0].State != impl.StageUnlocked {
		t.Fatalf("stage 0 after bad restore = %+v, want unlocked", stages[0])
	}
}

func TestConcurrentContributionsAreAtomic(t *testing.T) {
	w := newGoalWarden(impl.GoalConfig{Thresholds: []int64{10, 20, 30, 40, 50}, PersonalCap: 50})
	const workers = 50
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			if _, err := w.Contribute(contribution("event-"+strconv.Itoa(n), "p1", 1, int64(n))); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent contribute error = %v, want nil", err)
	}
	if got := w.Total(); got != 50 {
		t.Fatalf("total = %d, want 50", got)
	}
	if !w.Sealed() {
		t.Fatal("goal not sealed after 50 distinct contributions")
	}
	for _, stage := range w.Stages() {
		if stage.State != impl.StageUnlocked {
			t.Fatalf("stage %d = %+v, want unlocked", stage.Index, stage)
		}
	}
	if stats := w.Stats(); stats.Contributions != workers {
		t.Fatalf("recorded events = %d, want %d", stats.Contributions, workers)
	}
}
