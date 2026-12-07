package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-11"
)

func newDormancyClock(threshold int64) *impl.CredentialDormancyClock {
	return impl.NewCredentialDormancyClock(impl.DormancyConfig{DefaultThreshold: threshold})
}

func mustRegister(t *testing.T, c *impl.CredentialDormancyClock, id, secret, proof string) {
	t.Helper()
	if err := c.Register(id, secret, proof); err != nil {
		t.Fatalf("Register(%q) failed: %v", id, err)
	}
}

func TestRegisterValidatesAndAppliesDefaultThreshold(t *testing.T) {
	c := newDormancyClock(3)
	if err := c.Register("", "secret", "proof"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank identifier error = %v, want ErrInvalidRequest", err)
	}
	if err := c.Register("cred-1", " ", "proof"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank secret error = %v, want ErrInvalidRequest", err)
	}
	if err := c.Register("cred-1", "secret", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank recovery proof error = %v, want ErrInvalidRequest", err)
	}
	if err := c.RegisterWithThreshold("cred-1", "secret", "proof", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative threshold error = %v, want ErrInvalidRequest", err)
	}
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	if err := c.Register("cred-1", "secret-2", "proof-2"); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("duplicate registration error = %v, want ErrCredentialExists", err)
	}
	status, ok := c.Status("cred-1")
	if !ok {
		t.Fatal("Status missed the registered credential")
	}
	if status.State != impl.StateActive || status.Threshold != 3 || status.Generation == 0 {
		t.Fatalf("status = %+v, want an active credential with threshold 3", status)
	}
	if status.LastUsedStep != 0 {
		t.Fatalf("last used step = %d, want 0", status.LastUsedStep)
	}
	stats := c.Stats()
	if stats.Credentials != 1 || stats.Active != 1 || stats.Dormant != 0 || stats.Disabled != 0 {
		t.Fatalf("stats = %+v, want one active credential", stats)
	}
}

func TestSetStepRejectsRegression(t *testing.T) {
	c := newDormancyClock(3)
	if err := c.SetStep(5); err != nil {
		t.Fatalf("SetStep(5) failed: %v", err)
	}
	if got := c.CurrentStep(); got != 5 {
		t.Fatalf("CurrentStep = %d, want 5", got)
	}
	if err := c.SetStep(4); !errors.Is(err, impl.ErrStepRegression) {
		t.Fatalf("regressing step error = %v, want ErrStepRegression", err)
	}
	if got := c.CurrentStep(); got != 5 {
		t.Fatalf("CurrentStep after regression = %d, want 5", got)
	}
	if err := c.SetStep(5); err != nil {
		t.Fatalf("SetStep(5) again failed: %v", err)
	}
}

func TestDormancyStartsOnlyAboveThreshold(t *testing.T) {
	c := newDormancyClock(3)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	if err := c.SetStep(3); err != nil {
		t.Fatalf("SetStep(3) failed: %v", err)
	}
	status, ok := c.Status("cred-1")
	if !ok || status.State != impl.StateActive {
		t.Fatalf("status at threshold = %+v/%v, want active", status, ok)
	}
	if _, err := c.Authenticate("cred-1", "secret-1"); err != nil {
		t.Fatalf("authentication at threshold failed: %v", err)
	}
	if err := c.SetStep(6); err != nil {
		t.Fatalf("SetStep(6) failed: %v", err)
	}
	status, _ = c.Status("cred-1")
	if status.State != impl.StateActive {
		t.Fatalf("status after refresh = %+v, want active", status)
	}
	if err := c.SetStep(7); err != nil {
		t.Fatalf("SetStep(7) failed: %v", err)
	}
	status, _ = c.Status("cred-1")
	if status.State != impl.StateDormant {
		t.Fatalf("status above threshold = %+v, want dormant", status)
	}
	if _, err := c.Authenticate("cred-1", "secret-1"); !errors.Is(err, impl.ErrCredentialDormant) {
		t.Fatalf("dormant authentication error = %v, want ErrCredentialDormant", err)
	}
	stats := c.Stats()
	if stats.Dormant != 1 || stats.Active != 0 || stats.Denials != 1 || stats.Authentications != 1 {
		t.Fatalf("stats = %+v, want one dormant credential and one denial", stats)
	}
}

func TestAuthenticationRefreshesLastUsedStep(t *testing.T) {
	c := newDormancyClock(2)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	for _, step := range []int64{2, 4, 6, 8} {
		if err := c.SetStep(step); err != nil {
			t.Fatalf("SetStep(%d) failed: %v", step, err)
		}
		if _, err := c.Authenticate("cred-1", "secret-1"); err != nil {
			t.Fatalf("authentication at step %d failed: %v", step, err)
		}
	}
	status, ok := c.Status("cred-1")
	if !ok || status.State != impl.StateActive || status.LastUsedStep != 8 {
		t.Fatalf("status = %+v/%v, want active with last used step 8", status, ok)
	}
	if stats := c.Stats(); stats.Authentications != 4 {
		t.Fatalf("authentications = %d, want 4", stats.Authentications)
	}
}

func TestReadsDoNotRefreshLastUsedStep(t *testing.T) {
	c := newDormancyClock(1)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	if err := c.SetStep(2); err != nil {
		t.Fatalf("SetStep(2) failed: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, ok := c.Status("cred-1"); !ok {
			t.Fatalf("Status missed the credential on read %d", i)
		}
		if list := c.List(); len(list) != 1 {
			t.Fatalf("List length = %d, want 1", len(list))
		}
		_ = c.Stats()
	}
	status, _ := c.Status("cred-1")
	if status.State != impl.StateDormant || status.LastUsedStep != 0 {
		t.Fatalf("status after reads = %+v, want dormant with last used step 0", status)
	}
	if _, err := c.Authenticate("cred-1", "secret-1"); !errors.Is(err, impl.ErrCredentialDormant) {
		t.Fatalf("authentication after reads error = %v, want ErrCredentialDormant", err)
	}
	if stats := c.Stats(); stats.Denials != 1 {
		t.Fatalf("denials = %d, want 1", stats.Denials)
	}
}

func TestWrongSecretDoesNotRefreshLastUsedStep(t *testing.T) {
	c := newDormancyClock(5)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	if err := c.SetStep(2); err != nil {
		t.Fatalf("SetStep(2) failed: %v", err)
	}
	if _, err := c.Authenticate("cred-1", "secret-wrong"); !errors.Is(err, impl.ErrSecretMismatch) {
		t.Fatalf("wrong secret error = %v, want ErrSecretMismatch", err)
	}
	status, _ := c.Status("cred-1")
	if status.LastUsedStep != 0 || status.State != impl.StateActive {
		t.Fatalf("status after wrong secret = %+v, want active with last used step 0", status)
	}
	if _, err := c.Authenticate("cred-1", "secret-1"); err != nil {
		t.Fatalf("correct authentication failed: %v", err)
	}
	status, _ = c.Status("cred-1")
	if status.LastUsedStep != 2 {
		t.Fatalf("last used step after success = %d, want 2", status.LastUsedStep)
	}
	if stats := c.Stats(); stats.Denials != 1 || stats.Authentications != 1 {
		t.Fatalf("stats = %+v, want one denial and one authentication", stats)
	}
}

func TestUnknownCredentialPaths(t *testing.T) {
	c := newDormancyClock(3)
	if _, err := c.Authenticate("cred-ghost", "secret"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("authentication of unknown credential error = %v, want ErrCredentialNotFound", err)
	}
	if _, err := c.BeginRestore("cred-ghost"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("restore of unknown credential error = %v, want ErrCredentialNotFound", err)
	}
	if err := c.Disable("cred-ghost"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("disabling unknown credential error = %v, want ErrCredentialNotFound", err)
	}
	if _, ok := c.Status("cred-ghost"); ok {
		t.Fatal("Status reported an unknown credential")
	}
	if stats := c.Stats(); stats.Denials != 1 || stats.Credentials != 0 {
		t.Fatalf("stats = %+v, want one denial and no credentials", stats)
	}
}

func TestDisabledCredentialCannotAuthenticate(t *testing.T) {
	c := newDormancyClock(10)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	if err := c.SetStep(1); err != nil {
		t.Fatalf("SetStep(1) failed: %v", err)
	}
	if err := c.Disable("cred-1"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	status, _ := c.Status("cred-1")
	if status.State != impl.StateDisabled {
		t.Fatalf("status = %+v, want disabled", status)
	}
	if _, err := c.Authenticate("cred-1", "secret-1"); !errors.Is(err, impl.ErrCredentialDisabled) {
		t.Fatalf("disabled authentication error = %v, want ErrCredentialDisabled", err)
	}
	if err := c.Disable("cred-1"); err != nil {
		t.Fatalf("second Disable failed: %v", err)
	}
	if stats := c.Stats(); stats.Disabled != 1 || stats.Denials != 1 {
		t.Fatalf("stats = %+v, want one disabled credential and one denial", stats)
	}
}

func TestBeginRestoreNeedsDormancyAndIsIdempotent(t *testing.T) {
	c := newDormancyClock(2)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	if err := c.SetStep(1); err != nil {
		t.Fatalf("SetStep(1) failed: %v", err)
	}
	if _, err := c.BeginRestore("cred-1"); !errors.Is(err, impl.ErrRestoreNotNeeded) {
		t.Fatalf("active restore error = %v, want ErrRestoreNotNeeded", err)
	}
	if err := c.SetStep(3); err != nil {
		t.Fatalf("SetStep(3) failed: %v", err)
	}
	first, err := c.BeginRestore("cred-1")
	if err != nil {
		t.Fatalf("BeginRestore failed: %v", err)
	}
	if first.ChallengeID == "" || first.Step != 3 || first.CredentialID != "cred-1" {
		t.Fatalf("challenge = %+v, want a challenge at step 3", first)
	}
	status, _ := c.Status("cred-1")
	if status.State != impl.StatePendingRestore || !status.PendingRestore || status.ChallengeID != first.ChallengeID {
		t.Fatalf("status = %+v, want a pending restoration", status)
	}
	second, err := c.BeginRestore("cred-1")
	if err != nil {
		t.Fatalf("second BeginRestore failed: %v", err)
	}
	if second.ChallengeID != first.ChallengeID {
		t.Fatalf("second challenge = %q, want the outstanding %q", second.ChallengeID, first.ChallengeID)
	}
	if stats := c.Stats(); stats.PendingRestores != 1 {
		t.Fatalf("pending restorations = %d, want 1", stats.PendingRestores)
	}
}

func TestCompleteRestoreConsumesChallenge(t *testing.T) {
	c := newDormancyClock(2)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	before, _ := c.Status("cred-1")
	if err := c.SetStep(3); err != nil {
		t.Fatalf("SetStep(3) failed: %v", err)
	}
	challenge, err := c.BeginRestore("cred-1")
	if err != nil {
		t.Fatalf("BeginRestore failed: %v", err)
	}
	if err := c.CompleteRestore("cred-1", challenge.ChallengeID, "proof-1"); err != nil {
		t.Fatalf("CompleteRestore failed: %v", err)
	}
	status, _ := c.Status("cred-1")
	if status.PendingRestore || status.ChallengeID != "" {
		t.Fatalf("status after completion = %+v, want no outstanding challenge", status)
	}
	if status.Generation != before.Generation {
		t.Fatalf("generation after completion = %d, want %d", status.Generation, before.Generation)
	}
	stats := c.Stats()
	if stats.Restores != 1 || stats.RestoreFailures != 0 || stats.PendingRestores != 0 {
		t.Fatalf("stats = %+v, want one completed restoration", stats)
	}
}

func TestCompleteRestoreRejectsBadChallengeAndProof(t *testing.T) {
	c := newDormancyClock(2)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	if err := c.SetStep(3); err != nil {
		t.Fatalf("SetStep(3) failed: %v", err)
	}
	challenge, err := c.BeginRestore("cred-1")
	if err != nil {
		t.Fatalf("BeginRestore failed: %v", err)
	}
	if err := c.CompleteRestore("cred-1", "rc-unknown", "proof-1"); !errors.Is(err, impl.ErrNoRestore) {
		t.Fatalf("unknown challenge error = %v, want ErrNoRestore", err)
	}
	status, _ := c.Status("cred-1")
	if !status.PendingRestore || status.ChallengeID != challenge.ChallengeID {
		t.Fatalf("status after bad challenge = %+v, want the pending challenge intact", status)
	}
	if err := c.CompleteRestore("cred-1", challenge.ChallengeID, "proof-wrong"); !errors.Is(err, impl.ErrRestoreMismatch) {
		t.Fatalf("wrong proof error = %v, want ErrRestoreMismatch", err)
	}
	status, _ = c.Status("cred-1")
	if status.PendingRestore || status.ChallengeID != "" || status.State != impl.StateDormant {
		t.Fatalf("status after wrong proof = %+v, want dormant without a challenge", status)
	}
	if err := c.CompleteRestore("cred-1", challenge.ChallengeID, "proof-1"); !errors.Is(err, impl.ErrNoRestore) {
		t.Fatalf("consumed challenge error = %v, want ErrNoRestore", err)
	}
	if stats := c.Stats(); stats.RestoreFailures != 1 || stats.Restores != 0 {
		t.Fatalf("stats = %+v, want one failed restoration", stats)
	}
}

func TestSnapshotRestorePreservesDormancyState(t *testing.T) {
	c := newDormancyClock(2)
	mustRegister(t, c, "cred-a", "secret-a", "proof-a")
	if err := c.RegisterWithThreshold("cred-b", "secret-b", "proof-b", 1); err != nil {
		t.Fatalf("RegisterWithThreshold failed: %v", err)
	}
	if err := c.SetStep(2); err != nil {
		t.Fatalf("SetStep(2) failed: %v", err)
	}
	challenge, err := c.BeginRestore("cred-b")
	if err != nil {
		t.Fatalf("BeginRestore failed: %v", err)
	}
	beforeA, _ := c.Status("cred-a")
	beforeB, _ := c.Status("cred-b")
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDormancyClock(2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.CurrentStep(); got != 2 {
		t.Fatalf("restored step = %d, want 2", got)
	}
	if restored.Config().DefaultThreshold != 2 {
		t.Fatalf("restored config = %+v, want default threshold 2", restored.Config())
	}
	gotA, ok := restored.Status("cred-a")
	if !ok || gotA.State != impl.StateActive || gotA.Generation != beforeA.Generation {
		t.Fatalf("restored credential a = %+v/%v, want active generation %d", gotA, ok, beforeA.Generation)
	}
	gotB, ok := restored.Status("cred-b")
	if !ok || gotB.State != impl.StatePendingRestore || gotB.ChallengeID != challenge.ChallengeID || gotB.Generation != beforeB.Generation {
		t.Fatalf("restored credential b = %+v/%v, want pending restoration %q", gotB, ok, challenge.ChallengeID)
	}
	list := restored.List()
	if len(list) != 2 || list[0].CredentialID != "cred-a" || list[1].CredentialID != "cred-b" {
		t.Fatalf("restored list = %+v, want cred-a then cred-b", list)
	}
	if err := restored.CompleteRestore("cred-b", challenge.ChallengeID, "proof-b"); err != nil {
		t.Fatalf("CompleteRestore after snapshot failed: %v", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	c := newDormancyClock(3)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	if err := c.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if list := c.List(); len(list) != 1 || list[0].CredentialID != "cred-1" {
		t.Fatalf("list after bad restore = %+v, want the original credential", list)
	}
	if _, err := c.Authenticate("cred-1", "secret-1"); err != nil {
		t.Fatalf("authentication after bad restore failed: %v", err)
	}
}

func TestConcurrentAuthenticationSharesOneStep(t *testing.T) {
	c := newDormancyClock(10)
	mustRegister(t, c, "cred-1", "secret-1", "proof-1")
	if err := c.SetStep(5); err != nil {
		t.Fatalf("SetStep(5) failed: %v", err)
	}
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Authenticate("cred-1", "secret-1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent authentication error = %v, want nil", err)
		}
	}
	status, _ := c.Status("cred-1")
	if status.LastUsedStep != 5 || status.State != impl.StateActive {
		t.Fatalf("status after concurrent authentication = %+v, want active at step 5", status)
	}
	if stats := c.Stats(); stats.Authentications != workers || stats.Denials != 0 {
		t.Fatalf("stats = %+v, want %d authentications", stats, workers)
	}
}

func TestStatsReportStateCounts(t *testing.T) {
	c := newDormancyClock(1)
	mustRegister(t, c, "cred-a", "secret-a", "proof-a")
	mustRegister(t, c, "cred-b", "secret-b", "proof-b")
	if err := c.RegisterWithThreshold("cred-c", "secret-c", "proof-c", 5); err != nil {
		t.Fatalf("RegisterWithThreshold failed: %v", err)
	}
	if err := c.SetStep(2); err != nil {
		t.Fatalf("SetStep(2) failed: %v", err)
	}
	if _, err := c.BeginRestore("cred-a"); err != nil {
		t.Fatalf("BeginRestore failed: %v", err)
	}
	if err := c.Disable("cred-b"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	stats := c.Stats()
	if stats.Credentials != 3 || stats.Active != 1 || stats.Dormant != 0 || stats.PendingRestores != 1 || stats.Disabled != 1 {
		t.Fatalf("stats = %+v, want one active, one pending and one disabled", stats)
	}
	if _, err := c.Authenticate("cred-b", "secret-b"); !errors.Is(err, impl.ErrCredentialDisabled) {
		t.Fatalf("disabled authentication error = %v, want ErrCredentialDisabled", err)
	}
	if _, err := c.Authenticate("cred-c", "secret-c"); err != nil {
		t.Fatalf("active authentication failed: %v", err)
	}
	stats = c.Stats()
	if stats.Denials != 1 || stats.Authentications != 1 {
		t.Fatalf("stats = %+v, want one denial and one authentication", stats)
	}
}
