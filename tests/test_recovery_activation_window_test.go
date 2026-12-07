package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-safety-auth-05"
)

func newWindow(cooldown int) *impl.RecoveryActivationWindow {
	return impl.NewRecoveryActivationWindow(impl.RecoveryConfig{CooldownSteps: cooldown})
}

func setStep(t *testing.T, w *impl.RecoveryActivationWindow, step int) {
	t.Helper()
	if err := w.SetStep(step); err != nil {
		t.Fatalf("SetStep(%d) failed: %v", step, err)
	}
}

func registerCredential(t *testing.T, w *impl.RecoveryActivationWindow, id string) impl.ActivationRecord {
	t.Helper()
	rec, err := w.RegisterCredential(id)
	if err != nil {
		t.Fatalf("RegisterCredential(%q) failed: %v", id, err)
	}
	return rec
}

func activateCredential(t *testing.T, w *impl.RecoveryActivationWindow, id string) impl.ActivationRecord {
	t.Helper()
	rec, err := w.Activate(id)
	if err != nil {
		t.Fatalf("Activate(%q) failed: %v", id, err)
	}
	return rec
}

func TestSetStepMonotonic(t *testing.T) {
	w := newWindow(3)
	if err := w.SetStep(-1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative step error = %v, want ErrInvalidRequest", err)
	}
	setStep(t, w, 4)
	if w.Step() != 4 {
		t.Fatalf("step = %d, want 4", w.Step())
	}
	if err := w.SetStep(3); !errors.Is(err, impl.ErrStepRollback) {
		t.Fatalf("rollback error = %v, want ErrStepRollback", err)
	}
	if w.Step() != 4 {
		t.Fatalf("step after rollback = %d, want 4", w.Step())
	}
	if err := w.SetStep(4); err != nil {
		t.Fatalf("same-step move failed: %v", err)
	}
}

func TestRegisterCreatesPendingRecord(t *testing.T) {
	w := newWindow(5)
	setStep(t, w, 10)
	rec := registerCredential(t, w, "rec-1")
	if rec.CredentialID != "rec-1" || rec.RegisteredStep != 10 || rec.ActivateAtStep != 15 {
		t.Fatalf("record = %+v, want registration at 10 and activation at 15", rec)
	}
	if rec.Revoked || rec.Superseded || rec.Dropped {
		t.Fatalf("new record = %+v, want no transition flags", rec)
	}
	if status := w.Status("rec-1"); status != impl.RecoveryPending {
		t.Fatalf("status = %q, want %q", status, impl.RecoveryPending)
	}
	if _, ok := w.ActiveCredential(); ok {
		t.Fatal("a pending registration produced an active credential")
	}
	if stats := w.Stats(); stats.Registered != 1 || stats.Activated != 0 {
		t.Fatalf("stats = %+v, want one registration and no activation", stats)
	}
}

func TestRegisterValidatesCredential(t *testing.T) {
	w := newWindow(5)
	setStep(t, w, 0)
	if _, err := w.RegisterCredential(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	registerCredential(t, w, "rec-1")
	if _, err := w.RegisterCredential("rec-1"); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("duplicate credential error = %v, want ErrCredentialExists", err)
	}
	if _, err := w.RegisterCredential("rec-2"); !errors.Is(err, impl.ErrPendingExists) {
		t.Fatalf("second pending error = %v, want ErrPendingExists", err)
	}
	if _, ok := w.Record("rec-2"); ok {
		t.Fatal("rejected registration created a record")
	}
}

func TestRegisterAfterActiveWaits(t *testing.T) {
	w := newWindow(5)
	setStep(t, w, 0)
	registerCredential(t, w, "rec-1")
	setStep(t, w, 6)
	activateCredential(t, w, "rec-1")
	registerCredential(t, w, "rec-2")
	active, ok := w.ActiveCredential()
	if !ok || active != "rec-1" {
		t.Fatalf("active credential = %q/%v, want rec-1", active, ok)
	}
	if status := w.Status("rec-2"); status != impl.RecoveryPending {
		t.Fatalf("status of new record = %q, want %q", status, impl.RecoveryPending)
	}
	if _, err := w.Activate("rec-2"); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("early activation error = %v, want ErrNotReady", err)
	}
}

func TestStatusTransitionsWithStep(t *testing.T) {
	w := newWindow(4)
	setStep(t, w, 2)
	registerCredential(t, w, "rec-1")
	if status := w.Status("rec-1"); status != impl.RecoveryPending {
		t.Fatalf("status at registration = %q, want %q", status, impl.RecoveryPending)
	}
	setStep(t, w, 5)
	if status := w.Status("rec-1"); status != impl.RecoveryPending {
		t.Fatalf("status before deadline = %q, want %q", status, impl.RecoveryPending)
	}
	setStep(t, w, 7)
	if status := w.Status("rec-1"); status != impl.RecoveryReady {
		t.Fatalf("status after deadline = %q, want %q", status, impl.RecoveryReady)
	}
	setStep(t, w, 8)
	activateCredential(t, w, "rec-1")
	if status := w.Status("rec-1"); status != impl.RecoveryActive {
		t.Fatalf("status after activation = %q, want %q", status, impl.RecoveryActive)
	}
}

func TestActivateBeforeDeadlineRejected(t *testing.T) {
	w := newWindow(5)
	setStep(t, w, 10)
	registerCredential(t, w, "rec-1")
	setStep(t, w, 14)
	if _, err := w.Activate("rec-1"); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("early activation error = %v, want ErrNotReady", err)
	}
	if _, ok := w.ActiveCredential(); ok {
		t.Fatal("early activation produced an active credential")
	}
	if status := w.Status("rec-1"); status != impl.RecoveryPending {
		t.Fatalf("status after early activation = %q, want %q", status, impl.RecoveryPending)
	}
	setStep(t, w, 16)
	rec := activateCredential(t, w, "rec-1")
	if rec.ActivatedStep != 16 {
		t.Fatalf("activated step = %d, want 16", rec.ActivatedStep)
	}
}

func TestActivateSwitchesActiveAtomically(t *testing.T) {
	w := newWindow(2)
	setStep(t, w, 0)
	registerCredential(t, w, "rec-1")
	setStep(t, w, 3)
	first := activateCredential(t, w, "rec-1")
	if first.ActivatedStep != 3 {
		t.Fatalf("first activated step = %d, want 3", first.ActivatedStep)
	}
	registerCredential(t, w, "rec-2")
	setStep(t, w, 6)
	activateCredential(t, w, "rec-2")
	if status := w.Status("rec-1"); status != impl.RecoverySuperseded {
		t.Fatalf("old credential status = %q, want %q", status, impl.RecoverySuperseded)
	}
	if status := w.Status("rec-2"); status != impl.RecoveryActive {
		t.Fatalf("new credential status = %q, want %q", status, impl.RecoveryActive)
	}
	active, ok := w.ActiveCredential()
	if !ok || active != "rec-2" {
		t.Fatalf("active credential = %q/%v, want rec-2", active, ok)
	}
	stats := w.Stats()
	if stats.Activated != 2 || stats.Superseded != 1 {
		t.Fatalf("stats = %+v, want two activations and one superseded record", stats)
	}
}

func TestActivateUnknownRevokedSuperseded(t *testing.T) {
	w := newWindow(1)
	setStep(t, w, 0)
	if _, err := w.Activate("rec-ghost"); !errors.Is(err, impl.ErrCredentialUnknown) {
		t.Fatalf("unknown activation error = %v, want ErrCredentialUnknown", err)
	}
	registerCredential(t, w, "rec-1")
	if err := w.Revoke("rec-1"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	setStep(t, w, 2)
	if _, err := w.Activate("rec-1"); !errors.Is(err, impl.ErrRevoked) {
		t.Fatalf("revoked activation error = %v, want ErrRevoked", err)
	}
	registerCredential(t, w, "rec-2")
	setStep(t, w, 4)
	activateCredential(t, w, "rec-2")
	registerCredential(t, w, "rec-3")
	setStep(t, w, 6)
	activateCredential(t, w, "rec-3")
	if _, err := w.Activate("rec-2"); !errors.Is(err, impl.ErrSuperseded) {
		t.Fatalf("superseded activation error = %v, want ErrSuperseded", err)
	}
}

func TestRevokePendingKeepsOldActive(t *testing.T) {
	w := newWindow(2)
	setStep(t, w, 0)
	registerCredential(t, w, "rec-1")
	setStep(t, w, 3)
	activateCredential(t, w, "rec-1")
	registerCredential(t, w, "rec-2")
	if err := w.Revoke("rec-2"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	active, ok := w.ActiveCredential()
	if !ok || active != "rec-1" {
		t.Fatalf("active credential = %q/%v, want rec-1", active, ok)
	}
	setStep(t, w, 10)
	if _, err := w.Activate("rec-2"); !errors.Is(err, impl.ErrRevoked) {
		t.Fatalf("revoked activation error = %v, want ErrRevoked", err)
	}
	if status := w.Status("rec-1"); status != impl.RecoveryActive {
		t.Fatalf("old credential status = %q, want %q", status, impl.RecoveryActive)
	}
}

func TestRevokeActiveRejected(t *testing.T) {
	w := newWindow(1)
	setStep(t, w, 0)
	registerCredential(t, w, "rec-1")
	setStep(t, w, 2)
	activateCredential(t, w, "rec-1")
	if err := w.Revoke("rec-1"); !errors.Is(err, impl.ErrAlreadyActive) {
		t.Fatalf("revoke active error = %v, want ErrAlreadyActive", err)
	}
	if stats := w.Stats(); stats.Revoked != 0 {
		t.Fatalf("revoked = %d, want 0", stats.Revoked)
	}
}

func TestDropActiveState(t *testing.T) {
	w := newWindow(1)
	setStep(t, w, 0)
	registerCredential(t, w, "rec-1")
	setStep(t, w, 2)
	activateCredential(t, w, "rec-1")
	if err := w.DropActive(); err != nil {
		t.Fatalf("DropActive failed: %v", err)
	}
	if _, ok := w.ActiveCredential(); ok {
		t.Fatal("dropped credential is still active")
	}
	if status := w.Status("rec-1"); status != impl.RecoveryDropped {
		t.Fatalf("status = %q, want %q", status, impl.RecoveryDropped)
	}
	if _, err := w.Activate("rec-1"); !errors.Is(err, impl.ErrDropped) {
		t.Fatalf("activation after drop error = %v, want ErrDropped", err)
	}
	if err := w.DropActive(); !errors.Is(err, impl.ErrNoActive) {
		t.Fatalf("second drop error = %v, want ErrNoActive", err)
	}
	if stats := w.Stats(); stats.Dropped != 1 {
		t.Fatalf("dropped = %d, want 1", stats.Dropped)
	}
}

func TestReRegisterAfterRevokedNeedsNewID(t *testing.T) {
	w := newWindow(1)
	setStep(t, w, 0)
	registerCredential(t, w, "rec-1")
	if err := w.Revoke("rec-1"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, err := w.RegisterCredential("rec-1"); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("reused identifier error = %v, want ErrCredentialExists", err)
	}
	registerCredential(t, w, "rec-2")
	setStep(t, w, 2)
	activateCredential(t, w, "rec-2")
	if status := w.Status("rec-1"); status != impl.RecoveryRevoked {
		t.Fatalf("revoked credential status = %q, want %q", status, impl.RecoveryRevoked)
	}
}

func TestSnapshotRestorePreservesWindow(t *testing.T) {
	w := newWindow(2)
	setStep(t, w, 0)
	registerCredential(t, w, "rec-1")
	setStep(t, w, 3)
	activateCredential(t, w, "rec-1")
	registerCredential(t, w, "rec-2")
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWindow(9)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != w.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), w.Config())
	}
	if restored.Step() != 3 {
		t.Fatalf("restored step = %d, want 3", restored.Step())
	}
	active, ok := restored.ActiveCredential()
	if !ok || active != "rec-1" {
		t.Fatalf("restored active credential = %q/%v, want rec-1", active, ok)
	}
	if status := restored.Status("rec-2"); status != impl.RecoveryPending {
		t.Fatalf("restored pending status = %q, want %q", status, impl.RecoveryPending)
	}
	rec, ok := restored.Record("rec-1")
	if !ok || rec.ActivatedStep != 3 {
		t.Fatalf("restored record = %+v/%v, want rec-1 activated at 3", rec, ok)
	}
	setStep(t, restored, 6)
	activateCredential(t, restored, "rec-2")
	if status := restored.Status("rec-1"); status != impl.RecoverySuperseded {
		t.Fatalf("status after restored activation = %q, want %q", status, impl.RecoverySuperseded)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	w := newWindow(2)
	setStep(t, w, 0)
	registerCredential(t, w, "rec-1")
	before, _ := w.Record("rec-1")
	if err := w.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if w.Step() != 0 {
		t.Fatalf("step after malformed restore = %d, want 0", w.Step())
	}
	after, ok := w.Record("rec-1")
	if !ok || after.ActivateAtStep != before.ActivateAtStep {
		t.Fatalf("record after malformed restore = %+v/%v, want %+v", after, ok, before)
	}
	if status := w.Status("rec-1"); status != impl.RecoveryPending {
		t.Fatalf("status after malformed restore = %q, want %q", status, impl.RecoveryPending)
	}
}

func TestStatsCounts(t *testing.T) {
	w := newWindow(1)
	setStep(t, w, 0)
	registerCredential(t, w, "rec-1")
	setStep(t, w, 2)
	activateCredential(t, w, "rec-1")
	registerCredential(t, w, "rec-2")
	if err := w.Revoke("rec-2"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	registerCredential(t, w, "rec-3")
	setStep(t, w, 6)
	activateCredential(t, w, "rec-3")
	if _, err := w.Activate("rec-ghost"); !errors.Is(err, impl.ErrCredentialUnknown) {
		t.Fatalf("unknown activation error = %v, want ErrCredentialUnknown", err)
	}
	stats := w.Stats()
	if stats.Registered != 3 || stats.Revoked != 1 || stats.Activated != 2 || stats.Superseded != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want three registrations, one revoke, two activations and one rejection", stats)
	}
}
