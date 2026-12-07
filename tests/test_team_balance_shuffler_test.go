package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-11"
)

func shuffleCfg() impl.ShuffleConfig {
	return impl.ShuffleConfig{SwapBudget: 3, MaxTeamGap: 1, MaxSwapSide: 2}
}

func newShuffler() *impl.TeamBalanceShuffler {
	return impl.NewTeamBalanceShuffler(shuffleCfg())
}

func mustShufflePlayer(t *testing.T, r *impl.TeamBalanceShuffler, id string, power int) {
	t.Helper()
	if err := r.RegisterPlayer(impl.Player{ID: id, Power: power}); err != nil {
		t.Fatalf("RegisterPlayer(%q, %d) failed: %v", id, power, err)
	}
}

func mustSplit(t *testing.T, r *impl.TeamBalanceShuffler) impl.Draft {
	t.Helper()
	draft, err := r.Shuffle()
	if err != nil {
		t.Fatalf("Shuffle failed: %v", err)
	}
	return draft
}

func containsID(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func TestRegisterPlayerValidatesInput(t *testing.T) {
	r := newShuffler()
	if err := r.RegisterPlayer(impl.Player{ID: " ", Power: 10}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank id error = %v, want ErrInvalidRequest", err)
	}
	if err := r.RegisterPlayer(impl.Player{ID: "p1", Power: -1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative power error = %v, want ErrInvalidRequest", err)
	}
	mustShufflePlayer(t, r, "p1", 100)
	if err := r.RegisterPlayer(impl.Player{ID: "p1", Power: 90}); !errors.Is(err, impl.ErrPlayerExists) {
		t.Fatalf("duplicate player error = %v, want ErrPlayerExists", err)
	}
	p, ok := r.Player("p1")
	if !ok || p.Power != 100 {
		t.Fatalf("Player(p1) = %+v/%v, want power 100", p, ok)
	}
	if _, ok := r.Player("ghost"); ok {
		t.Fatal("Player(ghost) reported an unknown player")
	}
	if got := r.PlayerCount(); got != 1 {
		t.Fatalf("PlayerCount = %d, want 1", got)
	}
}

func TestRemovePlayerClearsDraft(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 90)
	mustSplit(t, r)
	if err := r.RemovePlayer("p1"); err != nil {
		t.Fatalf("RemovePlayer(p1) failed: %v", err)
	}
	if _, ok := r.Draft(); ok {
		t.Fatal("draft survived the removal of a player")
	}
	if got := r.PlayerCount(); got != 1 {
		t.Fatalf("PlayerCount after removal = %d, want 1", got)
	}
	if err := r.RemovePlayer("ghost"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown removal error = %v, want ErrPlayerNotFound", err)
	}
}

func TestShuffleNeedsTwoPlayers(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	if _, err := r.Shuffle(); !errors.Is(err, impl.ErrNotEnoughPlayers) {
		t.Fatalf("single player shuffle error = %v, want ErrNotEnoughPlayers", err)
	}
	mustShufflePlayer(t, r, "p2", 90)
	draft := mustSplit(t, r)
	if draft.Stage != impl.StageSplit {
		t.Fatalf("draft stage = %v, want StageSplit", draft.Stage)
	}
	if stats := r.Stats(); stats.Shuffles != 1 {
		t.Fatalf("shuffle count = %d, want 1", stats.Shuffles)
	}
}

func TestShuffleAlternatesByPower(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 90)
	mustShufflePlayer(t, r, "p3", 80)
	mustShufflePlayer(t, r, "p4", 70)
	draft := mustSplit(t, r)
	if len(draft.TeamA) != 2 || draft.TeamA[0] != "p1" || draft.TeamA[1] != "p3" {
		t.Fatalf("team A = %v, want [p1 p3]", draft.TeamA)
	}
	if len(draft.TeamB) != 2 || draft.TeamB[0] != "p2" || draft.TeamB[1] != "p4" {
		t.Fatalf("team B = %v, want [p2 p4]", draft.TeamB)
	}
	if draft.SumA != 180 || draft.SumB != 160 || draft.Gap != 20 {
		t.Fatalf("draft sums = %d/%d gap %d, want 180/160 gap 20", draft.SumA, draft.SumB, draft.Gap)
	}
}

func TestShuffleTieBreaksByPlayerID(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "d", 50)
	mustShufflePlayer(t, r, "b", 50)
	mustShufflePlayer(t, r, "a", 50)
	mustShufflePlayer(t, r, "c", 50)
	draft := mustSplit(t, r)
	if len(draft.TeamA) != 2 || draft.TeamA[0] != "a" || draft.TeamA[1] != "c" {
		t.Fatalf("team A = %v, want [a c]", draft.TeamA)
	}
	if len(draft.TeamB) != 2 || draft.TeamB[0] != "b" || draft.TeamB[1] != "d" {
		t.Fatalf("team B = %v, want [b d]", draft.TeamB)
	}
}

func TestSwapReducesGapAndRecords(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 90)
	mustShufflePlayer(t, r, "p3", 80)
	mustShufflePlayer(t, r, "p4", 70)
	mustSplit(t, r)
	res, err := r.Swap([]string{"p1"}, []string{"p2"})
	if err != nil {
		t.Fatalf("Swap failed: %v", err)
	}
	if res.Draft.Gap != 0 || res.Draft.SumA != 170 || res.Draft.SumB != 170 {
		t.Fatalf("draft after swap = %+v, want 170/170 gap 0", res.Draft)
	}
	if !containsID(res.Draft.TeamA, "p2") || containsID(res.Draft.TeamA, "p1") {
		t.Fatalf("team A after swap = %v, want p2 in and p1 out", res.Draft.TeamA)
	}
	if !containsID(res.Draft.TeamB, "p1") || containsID(res.Draft.TeamB, "p2") {
		t.Fatalf("team B after swap = %v, want p1 in and p2 out", res.Draft.TeamB)
	}
	if res.Record.Seq != 1 || res.Record.Before != 20 || res.Record.After != 0 {
		t.Fatalf("swap record = %+v, want seq 1 before 20 after 0", res.Record)
	}
	if len(r.Swaps()) != 1 {
		t.Fatalf("swap records = %d, want 1", len(r.Swaps()))
	}
	if stats := r.Stats(); stats.AcceptedSwaps != 1 || stats.RejectedSwaps != 0 {
		t.Fatalf("stats = %+v, want one accepted swap", stats)
	}
}

func TestSwapRejectsNotImproving(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 90)
	mustShufflePlayer(t, r, "p3", 80)
	mustShufflePlayer(t, r, "p4", 70)
	mustSplit(t, r)
	if _, err := r.Swap([]string{"p1"}, []string{"p4"}); !errors.Is(err, impl.ErrSwapNotImproving) {
		t.Fatalf("worse swap error = %v, want ErrSwapNotImproving", err)
	}
	draft, ok := r.Draft()
	if !ok || draft.Gap != 20 {
		t.Fatalf("draft after rejected swap = %+v/%v, want gap 20", draft, ok)
	}
	if draft.TeamA[0] != "p1" || draft.TeamA[1] != "p3" {
		t.Fatalf("team A after rejected swap = %v, want [p1 p3]", draft.TeamA)
	}
	if len(r.Swaps()) != 0 {
		t.Fatal("rejected swap left a record")
	}
	if stats := r.Stats(); stats.RejectedSwaps != 1 || stats.AcceptedSwaps != 0 {
		t.Fatalf("stats = %+v, want one rejected swap", stats)
	}
}

func TestSwapRejectsOversizedSide(t *testing.T) {
	r := newShuffler()
	for _, p := range []struct {
		id    string
		power int
	}{{"p1", 100}, {"p2", 90}, {"p3", 80}, {"p4", 70}, {"p5", 60}, {"p6", 50}} {
		mustShufflePlayer(t, r, p.id, p.power)
	}
	mustSplit(t, r)
	if _, err := r.Swap([]string{"p1", "p3", "p5"}, []string{"p2", "p4", "p6"}); !errors.Is(err, impl.ErrSwapSize) {
		t.Fatalf("oversized swap error = %v, want ErrSwapSize", err)
	}
	if _, err := r.Swap([]string{"p1"}, nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty side error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Swap([]string{"p1", "p1"}, []string{"p2", "p4"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate side error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Swap([]string{"p1"}, []string{"ghost"}); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player error = %v, want ErrPlayerNotFound", err)
	}
}

func TestSwapRejectsRepeatedPair(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 90)
	mustShufflePlayer(t, r, "p3", 80)
	mustShufflePlayer(t, r, "p4", 70)
	mustSplit(t, r)
	if _, err := r.Swap([]string{"p1"}, []string{"p2"}); err != nil {
		t.Fatalf("first swap failed: %v", err)
	}
	if _, err := r.Swap([]string{"p2"}, []string{"p1"}); !errors.Is(err, impl.ErrSwapRepeated) {
		t.Fatalf("repeated pair error = %v, want ErrSwapRepeated", err)
	}
	if stats := r.Stats(); stats.AcceptedSwaps != 1 {
		t.Fatalf("accepted swaps = %d, want 1", stats.AcceptedSwaps)
	}
}

func TestAutoRebalanceRespectsBudget(t *testing.T) {
	r := impl.NewTeamBalanceShuffler(impl.ShuffleConfig{SwapBudget: 1, MaxTeamGap: 1, MaxSwapSide: 2})
	for _, p := range []struct {
		id    string
		power int
	}{{"p1", 100}, {"p2", 90}, {"p3", 80}, {"p4", 10}, {"p5", 20}, {"p6", 30}} {
		mustShufflePlayer(t, r, p.id, p.power)
	}
	mustSplit(t, r)
	draft, err := r.AutoRebalance()
	if err != nil {
		t.Fatalf("AutoRebalance failed: %v", err)
	}
	if draft.Stage != impl.StageLocked {
		t.Fatalf("stage after AutoRebalance = %v, want StageLocked", draft.Stage)
	}
	if len(r.Swaps()) != 1 {
		t.Fatalf("swaps = %d, want exactly the one budgeted swap", len(r.Swaps()))
	}
	if draft.Gap != 30 {
		t.Fatalf("gap after one swap = %d, want 30", draft.Gap)
	}
	if stats := r.Stats(); stats.LockedCount != 1 || stats.AcceptedSwaps != 1 {
		t.Fatalf("stats = %+v, want one lock and one swap", stats)
	}
}

func TestAutoRebalanceCommitsWithoutImprovement(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 0)
	mustShufflePlayer(t, r, "p3", 0)
	mustShufflePlayer(t, r, "p4", 0)
	mustSplit(t, r)
	draft, err := r.AutoRebalance()
	if err != nil {
		t.Fatalf("AutoRebalance failed: %v", err)
	}
	if draft.Stage != impl.StageLocked {
		t.Fatalf("stage = %v, want StageLocked", draft.Stage)
	}
	if len(r.Swaps()) != 0 {
		t.Fatalf("swaps = %d, want none", len(r.Swaps()))
	}
	if draft.Gap != 100 {
		t.Fatalf("gap = %d, want 100", draft.Gap)
	}
}

func TestCommitLocksSplit(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 90)
	mustShufflePlayer(t, r, "p3", 80)
	mustShufflePlayer(t, r, "p4", 70)
	mustSplit(t, r)
	draft, err := r.Commit()
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if draft.Stage != impl.StageLocked {
		t.Fatalf("committed stage = %v, want StageLocked", draft.Stage)
	}
	if _, err := r.Commit(); !errors.Is(err, impl.ErrSplitLocked) {
		t.Fatalf("second commit error = %v, want ErrSplitLocked", err)
	}
	if _, err := r.Shuffle(); !errors.Is(err, impl.ErrSplitLocked) {
		t.Fatalf("shuffle after commit error = %v, want ErrSplitLocked", err)
	}
	if stats := r.Stats(); stats.LockedCount != 1 {
		t.Fatalf("lock count = %d, want 1", stats.LockedCount)
	}
}

func TestDraftAndSwapsReturnCopies(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 90)
	mustShufflePlayer(t, r, "p3", 80)
	mustShufflePlayer(t, r, "p4", 70)
	mustSplit(t, r)
	draft, ok := r.Draft()
	if !ok {
		t.Fatal("Draft not found")
	}
	draft.TeamA[0] = "hacked"
	again, _ := r.Draft()
	if again.TeamA[0] != "p1" {
		t.Fatalf("internal team A changed through a returned slice: %v", again.TeamA)
	}
	if _, err := r.Swap([]string{"p1"}, []string{"p2"}); err != nil {
		t.Fatalf("Swap failed: %v", err)
	}
	records := r.Swaps()
	records[0].TeamA[0] = "hacked"
	kept := r.Swaps()
	if kept[0].TeamA[0] != "p1" {
		t.Fatalf("swap record changed through a returned slice: %v", kept[0].TeamA)
	}
}

func TestSnapshotRestorePreservesSplit(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 90)
	mustShufflePlayer(t, r, "p3", 80)
	mustShufflePlayer(t, r, "p4", 70)
	mustSplit(t, r)
	if _, err := r.Swap([]string{"p1"}, []string{"p2"}); err != nil {
		t.Fatalf("Swap failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewTeamBalanceShuffler(shuffleCfg())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.PlayerCount(); got != 4 {
		t.Fatalf("restored player count = %d, want 4", got)
	}
	draft, ok := restored.Draft()
	if !ok || draft.Stage != impl.StageAdjusting || draft.Gap != 0 {
		t.Fatalf("restored draft = %+v/%v, want adjusting with gap 0", draft, ok)
	}
	if len(restored.Swaps()) != 1 {
		t.Fatalf("restored swaps = %d, want 1", len(restored.Swaps()))
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	if _, err := restored.Swap([]string{"p2"}, []string{"p1"}); !errors.Is(err, impl.ErrSwapRepeated) {
		t.Fatalf("repeated pair after restore error = %v, want ErrSwapRepeated", err)
	}
	final, err := restored.AutoRebalance()
	if err != nil || final.Stage != impl.StageLocked {
		t.Fatalf("AutoRebalance after restore = %+v/%v, want locked", final, err)
	}
}

func TestConcurrentSwapAppliesOnce(t *testing.T) {
	r := newShuffler()
	mustShufflePlayer(t, r, "p1", 100)
	mustShufflePlayer(t, r, "p2", 90)
	mustShufflePlayer(t, r, "p3", 80)
	mustShufflePlayer(t, r, "p4", 70)
	mustSplit(t, r)

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.Swap([]string{"p1"}, []string{"p2"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	accepted := 0
	repeated := 0
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrSwapRepeated):
			repeated++
		default:
			t.Fatalf("concurrent swap error = %v, want nil or ErrSwapRepeated", err)
		}
	}
	if accepted != 1 || repeated != workers-1 {
		t.Fatalf("accepted/repeated = %d/%d, want 1/%d", accepted, repeated, workers-1)
	}
	draft, ok := r.Draft()
	if !ok || draft.Gap != 0 {
		t.Fatalf("draft after concurrent swaps = %+v/%v, want gap 0", draft, ok)
	}
	if stats := r.Stats(); stats.AcceptedSwaps != 1 {
		t.Fatalf("accepted swaps = %d, want 1", stats.AcceptedSwaps)
	}
}
