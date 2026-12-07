package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-dev-06"
)

func newQuestBroker(groupSize, cooldown, active int) *impl.QuestExclusivityBroker {
	return impl.NewQuestExclusivityBroker(impl.QuestConfig{
		MaxGroupSize:       groupSize,
		CooldownFrames:     cooldown,
		MaxActivePerPlayer: active,
	})
}

func TestRegisterQuestValidatesAndRejectsDuplicates(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest(" ", "group-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank quest id error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterQuest("quest-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank group id error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-1, group-a) failed: %v", err)
	}
	if err := b.RegisterQuest("quest-1", "group-b"); !errors.Is(err, impl.ErrQuestExists) {
		t.Fatalf("duplicate quest error = %v, want ErrQuestExists", err)
	}
}

func TestRegisterQuestEnforcesGroupBudget(t *testing.T) {
	b := newQuestBroker(2, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("first registration failed: %v", err)
	}
	if err := b.RegisterQuest("quest-2", "group-a"); err != nil {
		t.Fatalf("second registration failed: %v", err)
	}
	if err := b.RegisterQuest("quest-3", "group-a"); !errors.Is(err, impl.ErrGroupBudget) {
		t.Fatalf("group overflow error = %v, want ErrGroupBudget", err)
	}
	stats := b.Stats()
	if stats.Groups != 1 || stats.Entries != 2 {
		t.Fatalf("stats = %+v, want one group and two entries", stats)
	}
}

func TestDispatchReturnsRegistrationOrder(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	quests := []struct {
		id    string
		group string
	}{
		{"quest-1", "group-a"},
		{"quest-2", "group-a"},
		{"quest-3", "group-b"},
	}
	for _, q := range quests {
		if err := b.RegisterQuest(q.id, q.group); err != nil {
			t.Fatalf("RegisterQuest(%q, %q) failed: %v", q.id, q.group, err)
		}
	}
	ids, err := b.Dispatch()
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if len(ids) != 3 || ids[0] != "quest-1" || ids[1] != "quest-2" || ids[2] != "quest-3" {
		t.Fatalf("dispatch order = %v, want [quest-1 quest-2 quest-3]", ids)
	}
	entry, ok := b.Status("quest-1")
	if !ok || entry.Status != impl.QuestDispatched {
		t.Fatalf("Status(quest-1) = %+v/%v, want dispatched", entry, ok)
	}
	again, err := b.Dispatch()
	if err != nil {
		t.Fatalf("second Dispatch failed: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("second dispatch = %v, want no entries", again)
	}
}

func TestAcceptRequiresDispatchedEntry(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest failed: %v", err)
	}
	if err := b.Accept("", "quest-1", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	if err := b.Accept("player-1", "quest-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero request sequence error = %v, want ErrInvalidRequest", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); !errors.Is(err, impl.ErrQuestUnavailable) {
		t.Fatalf("undispatched accept error = %v, want ErrQuestUnavailable", err)
	}
	if err := b.Accept("player-1", "quest-ghost", 2); !errors.Is(err, impl.ErrQuestNotFound) {
		t.Fatalf("unknown quest error = %v, want ErrQuestNotFound", err)
	}
}

func TestAcceptLocksSameGroupEntries(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-1) failed: %v", err)
	}
	if err := b.RegisterQuest("quest-3", "group-b"); err != nil {
		t.Fatalf("RegisterQuest(quest-3) failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("Accept(quest-1) failed: %v", err)
	}
	if err := b.RegisterQuest("quest-2", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-2) failed: %v", err)
	}
	entry, ok := b.Status("quest-2")
	if !ok || entry.Status != impl.QuestLocked {
		t.Fatalf("Status(quest-2) = %+v/%v, want locked", entry, ok)
	}
	if err := b.Accept("player-2", "quest-2", 2); !errors.Is(err, impl.ErrGroupLocked) {
		t.Fatalf("locked group accept error = %v, want ErrGroupLocked", err)
	}
	other, ok := b.Status("quest-3")
	if !ok || other.Status != impl.QuestDispatched {
		t.Fatalf("Status(quest-3) = %+v/%v, want dispatched and unaffected", other, ok)
	}
}

func TestAcceptReplayIsIdempotent(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-1) failed: %v", err)
	}
	if err := b.RegisterQuest("quest-2", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-2) failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 7); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	before := b.Stats()
	if err := b.Accept("player-1", "quest-1", 7); err != nil {
		t.Fatalf("replayed accept failed: %v", err)
	}
	if after := b.Stats(); after != before {
		t.Fatalf("stats after replay = %+v, want %+v", after, before)
	}
	if err := b.Accept("player-1", "quest-2", 7); !errors.Is(err, impl.ErrDuplicateRequest) {
		t.Fatalf("conflicting replay error = %v, want ErrDuplicateRequest", err)
	}
}

func TestAcceptEnforcesActiveBudget(t *testing.T) {
	b := newQuestBroker(4, 3, 1)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-1) failed: %v", err)
	}
	if err := b.RegisterQuest("quest-2", "group-b"); err != nil {
		t.Fatalf("RegisterQuest(quest-2) failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("first accept failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-2", 2); !errors.Is(err, impl.ErrActiveBudget) {
		t.Fatalf("second accept error = %v, want ErrActiveBudget", err)
	}
	if stats := b.Stats(); stats.Active != 1 {
		t.Fatalf("active count = %d, want 1", stats.Active)
	}
}

func TestAbandonStartsCooldownAndFreesSlot(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	if err := b.SetFrame(4); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := b.Abandon("player-1", "quest-1"); err != nil {
		t.Fatalf("Abandon failed: %v", err)
	}
	entry, ok := b.Status("quest-1")
	if !ok || entry.Status != impl.QuestCooling || entry.CooldownUntil != 7 {
		t.Fatalf("Status(quest-1) = %+v/%v, want cooling until frame 7", entry, ok)
	}
	if stats := b.Stats(); stats.Active != 0 {
		t.Fatalf("active count = %d, want 0", stats.Active)
	}
	if err := b.Accept("player-2", "quest-1", 2); !errors.Is(err, impl.ErrGroupCooling) {
		t.Fatalf("accept during cooldown error = %v, want ErrGroupCooling", err)
	}
}

func TestAcceptDuringCooldownLeavesEntriesUntouched(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-1) failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	if err := b.RegisterQuest("quest-2", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-2) failed: %v", err)
	}
	if err := b.SetFrame(0); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := b.Abandon("player-1", "quest-1"); err != nil {
		t.Fatalf("Abandon failed: %v", err)
	}
	before := b.Stats()
	if err := b.Accept("player-2", "quest-2", 2); !errors.Is(err, impl.ErrGroupCooling) {
		t.Fatalf("accept during cooldown error = %v, want ErrGroupCooling", err)
	}
	if after := b.Stats(); after != before {
		t.Fatalf("stats after rejected accept = %+v, want %+v", after, before)
	}
}

func TestAbandonRejectsForeignPlayer(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-1) failed: %v", err)
	}
	if err := b.RegisterQuest("quest-2", "group-b"); err != nil {
		t.Fatalf("RegisterQuest(quest-2) failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	if err := b.Abandon("player-2", "quest-1"); !errors.Is(err, impl.ErrNotAccepted) {
		t.Fatalf("foreign abandon error = %v, want ErrNotAccepted", err)
	}
	if err := b.Abandon("player-1", "quest-2"); !errors.Is(err, impl.ErrNotAccepted) {
		t.Fatalf("unaccepted abandon error = %v, want ErrNotAccepted", err)
	}
}

func TestCooldownExpiresAtBoundaryFrame(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-1) failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	if err := b.RegisterQuest("quest-2", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-2) failed: %v", err)
	}
	if err := b.SetFrame(0); err != nil {
		t.Fatalf("SetFrame(0) failed: %v", err)
	}
	if err := b.Abandon("player-1", "quest-1"); err != nil {
		t.Fatalf("Abandon failed: %v", err)
	}
	if err := b.SetFrame(2); err != nil {
		t.Fatalf("SetFrame(2) failed: %v", err)
	}
	entry, ok := b.Status("quest-1")
	if !ok || entry.Status != impl.QuestCooling {
		t.Fatalf("Status(quest-1) before cutoff = %+v/%v, want cooling", entry, ok)
	}
	if err := b.SetFrame(3); err != nil {
		t.Fatalf("SetFrame(3) failed: %v", err)
	}
	entry, ok = b.Status("quest-1")
	if !ok || entry.Status != impl.QuestDispatchable {
		t.Fatalf("Status(quest-1) at cutoff = %+v/%v, want dispatchable", entry, ok)
	}
	ids, err := b.Dispatch()
	if err != nil {
		t.Fatalf("Dispatch after cooldown failed: %v", err)
	}
	if len(ids) != 2 || ids[0] != "quest-1" || ids[1] != "quest-2" {
		t.Fatalf("dispatch after cooldown = %v, want [quest-1 quest-2]", ids)
	}
	if err := b.Accept("player-2", "quest-1", 2); err != nil {
		t.Fatalf("accept after cooldown failed: %v", err)
	}
}

func TestCompleteMarksQuestCompletedAndFreesSlot(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	if err := b.Complete("player-1", "quest-1"); err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	entry, ok := b.Status("quest-1")
	if !ok || entry.Status != impl.QuestCompleted {
		t.Fatalf("Status(quest-1) = %+v/%v, want completed", entry, ok)
	}
	if stats := b.Stats(); stats.Active != 0 || stats.Completed != 1 {
		t.Fatalf("stats = %+v, want zero active and one completed", stats)
	}
	if err := b.Accept("player-1", "quest-1", 2); !errors.Is(err, impl.ErrQuestUnavailable) {
		t.Fatalf("accept completed error = %v, want ErrQuestUnavailable", err)
	}
	if err := b.Abandon("player-1", "quest-1"); !errors.Is(err, impl.ErrNotAccepted) {
		t.Fatalf("abandon completed error = %v, want ErrNotAccepted", err)
	}
}

func TestCompleteRejectsForeignPlayerAndUnaccepted(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest(quest-1) failed: %v", err)
	}
	if err := b.RegisterQuest("quest-2", "group-b"); err != nil {
		t.Fatalf("RegisterQuest(quest-2) failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	if err := b.Complete("player-2", "quest-1"); !errors.Is(err, impl.ErrNotAccepted) {
		t.Fatalf("foreign complete error = %v, want ErrNotAccepted", err)
	}
	if err := b.Complete("player-1", "quest-2"); !errors.Is(err, impl.ErrNotAccepted) {
		t.Fatalf("unaccepted complete error = %v, want ErrNotAccepted", err)
	}
	if err := b.Complete("player-1", "quest-ghost"); !errors.Is(err, impl.ErrQuestNotFound) {
		t.Fatalf("unknown complete error = %v, want ErrQuestNotFound", err)
	}
}

func TestSnapshotRestorePreservesCooldownAndFrame(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.RegisterQuest("quest-1", "group-a"); err != nil {
		t.Fatalf("RegisterQuest failed: %v", err)
	}
	if _, err := b.Dispatch(); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := b.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	if err := b.SetFrame(4); err != nil {
		t.Fatalf("SetFrame(4) failed: %v", err)
	}
	if err := b.Abandon("player-1", "quest-1"); err != nil {
		t.Fatalf("Abandon failed: %v", err)
	}
	payload, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newQuestBroker(4, 3, 2)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if frame := restored.Frame(); frame != 4 {
		t.Fatalf("restored frame = %d, want 4", frame)
	}
	entry, ok := restored.Status("quest-1")
	if !ok || entry.Status != impl.QuestCooling || entry.CooldownUntil != 7 {
		t.Fatalf("restored Status = %+v/%v, want cooling until 7", entry, ok)
	}
	if got, want := restored.Stats(), b.Stats(); got != want {
		t.Fatalf("restored stats = %+v, want %+v", got, want)
	}
	if err := restored.Accept("player-1", "quest-1", 1); err != nil {
		t.Fatalf("replayed accept after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	b := newQuestBroker(4, 3, 2)
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil snapshot error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore([]byte("not a snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage snapshot error = %v, want ErrBadSnapshot", err)
	}
	if stats := b.Stats(); stats != (impl.QuestStats{}) {
		t.Fatalf("stats after failed restore = %+v, want zero", stats)
	}
}
