package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-dev-04"
)

func newDialogueArbiter() *impl.DialogueInterruptArbiter {
	return impl.NewDialogueInterruptArbiter(impl.DialogueConfig{
		MaxSuspensions:   2,
		SuspendRetention: 5,
	})
}

func dialogueLines() []impl.Line {
	return []impl.Line{
		{Text: "abcd", Interruptible: true},
		{Text: "efgh", Interruptible: true},
		{Text: "ij", Interruptible: false},
	}
}

func mustBegin(t *testing.T, a *impl.DialogueInterruptArbiter, lines []impl.Line) {
	t.Helper()
	if err := a.Begin(lines); err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
}

func mustPost(t *testing.T, a *impl.DialogueInterruptArbiter, id string, priority int) {
	t.Helper()
	if err := a.Post(id, priority); err != nil {
		t.Fatalf("Post(%q, %d) failed: %v", id, priority, err)
	}
}

func stepN(t *testing.T, a *impl.DialogueInterruptArbiter, n int) impl.StepResult {
	t.Helper()
	var result impl.StepResult
	for i := 0; i < n; i++ {
		next, err := a.Step()
		if err != nil {
			t.Fatalf("Step %d failed: %v", i+1, err)
		}
		result = next
	}
	return result
}

func TestBeginValidatesLinesAndSession(t *testing.T) {
	a := newDialogueArbiter()
	if err := a.Begin(nil); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("empty lines error = %v, want ErrInvalidLine", err)
	}
	if err := a.Begin([]impl.Line{{Text: "", Interruptible: true}}); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("blank line error = %v, want ErrInvalidLine", err)
	}
	mustBegin(t, a, dialogueLines())
	if err := a.Begin(dialogueLines()); !errors.Is(err, impl.ErrSessionActive) {
		t.Fatalf("second begin error = %v, want ErrSessionActive", err)
	}
}

func TestBeginStartsAtFirstLine(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	status := a.Status()
	if status.State != "running" || status.LineIndex != 0 || status.Cursor != 0 {
		t.Fatalf("status after begin = %+v, want running at line 0 cursor 0", status)
	}
	if stats := a.Stats(); stats.Begun != 1 || stats.Steps != 0 {
		t.Fatalf("stats after begin = %+v, want one begin and no steps", stats)
	}
}

func TestStepAdvancesLineCursor(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	result := stepN(t, a, 3)
	if result.Cursor != 3 || result.LineIndex != 0 || result.State != "running" {
		t.Fatalf("result after 3 steps = %+v, want line 0 cursor 3", result)
	}
	if status := a.Status(); status.Cursor != 3 || status.LineIndex != 0 {
		t.Fatalf("status after 3 steps = %+v, want cursor 3 on line 0", status)
	}
	if stats := a.Stats(); stats.Steps != 3 {
		t.Fatalf("steps = %d, want 3", stats.Steps)
	}
}

func TestStepCrossesLineBoundary(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	result := stepN(t, a, 5)
	if result.LineIndex != 1 || result.Cursor != 0 || result.State != "running" {
		t.Fatalf("result after crossing = %+v, want line 1 cursor 0", result)
	}
	if status := a.Status(); status.LineIndex != 1 || status.Cursor != 0 {
		t.Fatalf("status after crossing = %+v, want line 1 cursor 0", status)
	}
}

func TestStepEndsAfterLastLine(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	result := stepN(t, a, 10)
	if result.State != "ended" {
		t.Fatalf("result after last line = %+v, want ended", result)
	}
	if status := a.Status(); status.State != "ended" {
		t.Fatalf("status after last line = %+v, want ended", status)
	}
	if stats := a.Stats(); stats.Ended != 1 {
		t.Fatalf("ended = %d, want 1", stats.Ended)
	}
}

func TestPostValidatesInterrupt(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	if err := a.Post("", impl.PrioritySuspend); !errors.Is(err, impl.ErrInvalidInterrupt) {
		t.Fatalf("blank interrupt error = %v, want ErrInvalidInterrupt", err)
	}
	if err := a.Post("i1", 0); !errors.Is(err, impl.ErrInvalidInterrupt) {
		t.Fatalf("priority zero error = %v, want ErrInvalidInterrupt", err)
	}
	if err := a.Post("i1", 3); !errors.Is(err, impl.ErrInvalidInterrupt) {
		t.Fatalf("priority three error = %v, want ErrInvalidInterrupt", err)
	}
	mustPost(t, a, "i1", impl.PrioritySuspend)
	if err := a.Post("i1", impl.PrioritySuspend); !errors.Is(err, impl.ErrDuplicateInterrupt) {
		t.Fatalf("duplicate interrupt error = %v, want ErrDuplicateInterrupt", err)
	}
}

func TestSuspendSavesPositionAndState(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	mustPost(t, a, "i1", impl.PrioritySuspend)
	result, err := a.Step()
	if err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	if result.State != "suspended" {
		t.Fatalf("step result = %+v, want suspended", result)
	}
	if len(result.Events) != 1 || result.Events[0].Kind != "suspended" || result.Events[0].InterruptID != "i1" {
		t.Fatalf("events = %+v, want one suspended event for i1", result.Events)
	}
	status := a.Status()
	if status.State != "suspended" || status.Suspensions != 1 {
		t.Fatalf("status after suspend = %+v, want suspended with one suspension", status)
	}
	if stats := a.Stats(); stats.Suspended != 1 {
		t.Fatalf("suspended = %d, want 1", stats.Suspended)
	}
}

func TestResumeContinuesFromSavedCursor(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	mustPost(t, a, "i1", impl.PrioritySuspend)
	if _, err := a.Step(); err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	saved := a.Status()
	if err := a.Resume(); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if status := a.Status(); status.State != "running" {
		t.Fatalf("status after resume = %+v, want running", status)
	}
	result, err := a.Step()
	if err != nil {
		t.Fatalf("Step after resume failed: %v", err)
	}
	if result.LineIndex != saved.LineIndex || result.Cursor != saved.Cursor+1 {
		t.Fatalf("post-resume step = line %d cursor %d, want line %d cursor %d", result.LineIndex, result.Cursor, saved.LineIndex, saved.Cursor+1)
	}
	if stats := a.Stats(); stats.Resumed != 1 {
		t.Fatalf("resumed = %d, want 1", stats.Resumed)
	}
}

func TestResumeRequiresSuspendedSession(t *testing.T) {
	fresh := newDialogueArbiter()
	if err := fresh.Resume(); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("resume without session error = %v, want ErrNoSession", err)
	}
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	if err := a.Resume(); !errors.Is(err, impl.ErrNotSuspended) {
		t.Fatalf("resume while running error = %v, want ErrNotSuspended", err)
	}
}

func TestSuspendOnNonInterruptibleLineIsDiscarded(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	stepN(t, a, 8)
	if status := a.Status(); status.LineIndex != 2 {
		t.Fatalf("line before discard = %+v, want line 2", status)
	}
	mustPost(t, a, "low", impl.PrioritySuspend)
	result, err := a.Step()
	if err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	if result.State != "running" {
		t.Fatalf("state after discarded interrupt = %q, want running", result.State)
	}
	if stats := a.Stats(); stats.Discarded != 1 || stats.Suspended != 0 {
		t.Fatalf("stats after discard = %+v, want one discard and no suspension", stats)
	}
}

func TestSuspensionBudgetAbandonsDialogue(t *testing.T) {
	a := impl.NewDialogueInterruptArbiter(impl.DialogueConfig{
		MaxSuspensions:   1,
		SuspendRetention: 5,
	})
	mustBegin(t, a, dialogueLines())
	mustPost(t, a, "s1", impl.PrioritySuspend)
	if _, err := a.Step(); err != nil {
		t.Fatalf("first suspend failed: %v", err)
	}
	if err := a.Resume(); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	mustPost(t, a, "s2", impl.PrioritySuspend)
	result, err := a.Step()
	if err != nil {
		t.Fatalf("second suspend step failed: %v", err)
	}
	if result.State != "abandoned" {
		t.Fatalf("state after exhausted suspensions = %q, want abandoned", result.State)
	}
	if stats := a.Stats(); stats.Abandoned != 1 || stats.Suspended != 1 {
		t.Fatalf("stats after exhausted suspensions = %+v, want one suspension and one abandon", stats)
	}
}

func TestEndInterruptTerminatesDialogue(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	mustPost(t, a, "stop", impl.PriorityEnd)
	result, err := a.Step()
	if err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	if result.State != "ended" {
		t.Fatalf("state after end interrupt = %q, want ended", result.State)
	}
	if len(result.Events) != 1 || result.Events[0].Kind != "ended" {
		t.Fatalf("events = %+v, want one ended event", result.Events)
	}
	if stats := a.Stats(); stats.Ended != 1 || stats.Suspended != 0 {
		t.Fatalf("stats after end interrupt = %+v, want one end and no suspension", stats)
	}
}

func TestStatsAggregateSessionEvents(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	stepN(t, a, 2)
	mustPost(t, a, "s1", impl.PrioritySuspend)
	if _, err := a.Step(); err != nil {
		t.Fatalf("suspend step failed: %v", err)
	}
	if err := a.Resume(); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	mustPost(t, a, "stop", impl.PriorityEnd)
	if _, err := a.Step(); err != nil {
		t.Fatalf("end step failed: %v", err)
	}
	stats := a.Stats()
	if stats.Begun != 1 || stats.Steps != 4 || stats.Suspended != 1 || stats.Resumed != 1 || stats.Ended != 1 {
		t.Fatalf("stats = %+v, want 1 begin, 4 steps, 1 suspend, 1 resume and 1 end", stats)
	}
}

func TestSnapshotRestorePreservesSuspension(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	mustPost(t, a, "i1", impl.PrioritySuspend)
	if _, err := a.Step(); err != nil {
		t.Fatalf("suspend step failed: %v", err)
	}
	saved := a.Status()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDialogueArbiter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	status := restored.Status()
	if status.State != "suspended" || status.SavedLine != saved.SavedLine || status.SavedCursor != saved.SavedCursor {
		t.Fatalf("restored status = %+v, want suspended at line %d cursor %d", status, saved.SavedLine, saved.SavedCursor)
	}
	if err := restored.Resume(); err != nil {
		t.Fatalf("Resume after restore failed: %v", err)
	}
	if _, err := restored.Step(); err != nil {
		t.Fatalf("Step after restore failed: %v", err)
	}
	if status := restored.Status(); status.State != "running" || status.Cursor <= saved.SavedCursor {
		t.Fatalf("status after resumed step = %+v, want running past the saved cursor", status)
	}
}

func TestRestoreRejectsMalformedAndKeepsSession(t *testing.T) {
	a := newDialogueArbiter()
	mustBegin(t, a, dialogueLines())
	if err := a.Restore([]byte("not-a-dialogue-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	status := a.Status()
	if status.State != "running" || status.LineIndex != 0 || status.Cursor != 0 {
		t.Fatalf("status after bad restore = %+v, want the session unchanged", status)
	}
}
