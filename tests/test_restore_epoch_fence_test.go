package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-15"
)

func newFence() *impl.RestoreEpochFence {
	return impl.NewRestoreEpochFence()
}

func mustIssue(t *testing.T, f *impl.RestoreEpochFence, credentialID string) impl.CredentialRecord {
	t.Helper()
	record, err := f.Issue(credentialID)
	if err != nil {
		t.Fatalf("Issue(%q) failed: %v", credentialID, err)
	}
	return record
}

func TestIssueValidatesAndRejectsDuplicates(t *testing.T) {
	f := newFence()
	if _, err := f.Issue(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	mustIssue(t, f, "cred-1")
	if _, err := f.Issue("cred-1"); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("duplicate credential error = %v, want ErrCredentialExists", err)
	}
	if stats := f.Stats(); stats.Credentials != 1 || stats.IssuedSequence != 1 {
		t.Fatalf("stats = %+v, want one credential and one issuance", stats)
	}
}

func TestIssueRecordsEpochAndSequence(t *testing.T) {
	f := newFence()
	first := mustIssue(t, f, "cred-1")
	if first.Epoch != 1 || first.IssuedSeq != 1 || first.Fenced {
		t.Fatalf("first record = %+v, want epoch 1 sequence 1", first)
	}
	second := mustIssue(t, f, "cred-2")
	if second.Epoch != 1 || second.IssuedSeq != 2 {
		t.Fatalf("second record = %+v, want epoch 1 sequence 2", second)
	}
	stored, ok := f.Credential("cred-1")
	if !ok || stored != first {
		t.Fatalf("stored record = %+v/%v, want %+v", stored, ok, first)
	}
	if stats := f.Stats(); stats.Credentials != 2 || stats.IssuedSequence != 2 || stats.Fenced != 0 {
		t.Fatalf("stats = %+v, want two credentials and two issuances", stats)
	}
}

func TestAuthenticateUnknownCredential(t *testing.T) {
	f := newFence()
	if err := f.Authenticate("cred-ghost"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("unknown credential error = %v, want ErrCredentialNotFound", err)
	}
	if _, ok := f.Credential("cred-ghost"); ok {
		t.Fatal("Credential reported an unknown record")
	}
}

func TestAuthenticateAcceptsIssuedCredential(t *testing.T) {
	f := newFence()
	mustIssue(t, f, "cred-1")
	if err := f.Authenticate("cred-1"); err != nil {
		t.Fatalf("Authentication failed: %v", err)
	}
}

func TestReissueUsesCurrentEpoch(t *testing.T) {
	f := newFence()
	first := mustIssue(t, f, "cred-1")
	if err := f.LoadEpoch(3); err != nil {
		t.Fatalf("LoadEpoch(3) failed: %v", err)
	}
	record, err := f.Reissue("cred-1")
	if err != nil {
		t.Fatalf("Reissue failed: %v", err)
	}
	if record.CredentialID != "cred-1" || record.Epoch != 3 || record.IssuedSeq <= first.IssuedSeq || record.Fenced {
		t.Fatalf("reissued record = %+v, want epoch 3 with a fresh sequence", record)
	}
	if err := f.Authenticate("cred-1"); err != nil {
		t.Fatalf("Authentication after reissue failed: %v", err)
	}
	if _, err := f.Reissue("cred-ghost"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("reissue of unknown credential error = %v, want ErrCredentialNotFound", err)
	}
}

func TestLoadEpochIsMonotonic(t *testing.T) {
	f := newFence()
	if got := f.CurrentEpoch(); got != 1 {
		t.Fatalf("initial epoch = %d, want 1", got)
	}
	if err := f.LoadEpoch(5); err != nil {
		t.Fatalf("LoadEpoch(5) failed: %v", err)
	}
	if got := f.CurrentEpoch(); got != 5 {
		t.Fatalf("epoch = %d, want 5", got)
	}
	if err := f.LoadEpoch(5); err != nil {
		t.Fatalf("relaoding the same epoch failed: %v", err)
	}
	if err := f.LoadEpoch(4); !errors.Is(err, impl.ErrEpochRegression) {
		t.Fatalf("regressing epoch error = %v, want ErrEpochRegression", err)
	}
	if got := f.CurrentEpoch(); got != 5 {
		t.Fatalf("epoch after regression = %d, want 5", got)
	}
	if err := f.LoadEpoch(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero epoch error = %v, want ErrInvalidRequest", err)
	}
	if got := f.CurrentEpoch(); got != 5 {
		t.Fatalf("epoch after invalid load = %d, want 5", got)
	}
}

func TestMarkBackupCapturesWatermarks(t *testing.T) {
	f := newFence()
	mustIssue(t, f, "cred-1")
	mustIssue(t, f, "cred-2")
	mark := f.MarkBackup()
	if mark.Epoch != 1 || mark.Sequence != 2 {
		t.Fatalf("mark = %+v, want epoch 1 sequence 2", mark)
	}
	stored, ok := f.LastBackup()
	if !ok || stored != mark {
		t.Fatalf("last backup = %+v/%v, want %+v", stored, ok, mark)
	}
	if stats := f.Stats(); stats.Backups != 1 || stats.Restores != 0 {
		t.Fatalf("stats = %+v, want one backup", stats)
	}
}

func TestRestoreFromBackupRejectsZeroMark(t *testing.T) {
	f := newFence()
	if _, ok := f.LastBackup(); ok {
		t.Fatal("LastBackup reported a watermark before any backup")
	}
	if _, err := f.RestoreFromBackup(impl.BackupMark{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero mark error = %v, want ErrInvalidRequest", err)
	}
	if got := f.CurrentEpoch(); got != 1 {
		t.Fatalf("epoch after rejected restore = %d, want 1", got)
	}
}

func TestRestoreFromBackupAdvancesEpoch(t *testing.T) {
	f := newFence()
	first := mustIssue(t, f, "cred-1")
	mark := f.MarkBackup()
	report, err := f.RestoreFromBackup(mark)
	if err != nil {
		t.Fatalf("RestoreFromBackup failed: %v", err)
	}
	if report.PreviousEpoch != 1 || report.NewEpoch != 2 || report.Fenced != 0 {
		t.Fatalf("report = %+v, want epoch 1 to 2 without fenced credentials", report)
	}
	if got := f.CurrentEpoch(); got != 2 {
		t.Fatalf("epoch after restore = %d, want 2", got)
	}
	if err := f.Authenticate("cred-1"); err != nil {
		t.Fatalf("covered credential rejected after restore: %v", err)
	}
	stored, ok := f.Credential("cred-1")
	if !ok || stored != first {
		t.Fatalf("stored record after restore = %+v/%v, want %+v", stored, ok, first)
	}
	if stats := f.Stats(); stats.Restores != 1 || stats.Epoch != 2 {
		t.Fatalf("stats = %+v, want one restore at epoch 2", stats)
	}
}

func TestRestoreFromBackupRejectsInvalidWatermarks(t *testing.T) {
	f := newFence()
	mustIssue(t, f, "cred-1")
	mark := f.MarkBackup()
	for _, bad := range []impl.BackupMark{
		{Epoch: 0, Sequence: mark.Sequence},
		{Epoch: mark.Epoch, Sequence: -1},
		{Epoch: mark.Epoch, Sequence: 99},
	} {
		if _, err := f.RestoreFromBackup(bad); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("RestoreFromBackup(%+v) error = %v, want ErrInvalidRequest", bad, err)
		}
	}
	if got := f.CurrentEpoch(); got != 1 {
		t.Fatalf("epoch after rejected restores = %d, want 1", got)
	}
	if stats := f.Stats(); stats.Restores != 0 {
		t.Fatalf("restores = %d, want 0", stats.Restores)
	}
}

func TestIssueAfterRestoreUsesNewEpoch(t *testing.T) {
	f := newFence()
	mustIssue(t, f, "cred-1")
	mark := f.MarkBackup()
	if _, err := f.RestoreFromBackup(mark); err != nil {
		t.Fatalf("RestoreFromBackup failed: %v", err)
	}
	fresh := mustIssue(t, f, "cred-2")
	if fresh.Epoch != 2 || fresh.IssuedSeq != 2 {
		t.Fatalf("fresh record = %+v, want epoch 2 sequence 2", fresh)
	}
	if err := f.Authenticate("cred-2"); err != nil {
		t.Fatalf("fresh credential rejected: %v", err)
	}
	if err := f.Authenticate("cred-1"); err != nil {
		t.Fatalf("covered credential rejected: %v", err)
	}
}

func TestSnapshotRestorePreservesFence(t *testing.T) {
	f := newFence()
	mustIssue(t, f, "cred-1")
	mark := f.MarkBackup()
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newFence()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.CurrentEpoch(); got != 1 {
		t.Fatalf("restored epoch = %d, want 1", got)
	}
	storedMark, ok := restored.LastBackup()
	if !ok || storedMark != mark {
		t.Fatalf("restored backup = %+v/%v, want %+v", storedMark, ok, mark)
	}
	record, ok := restored.Credential("cred-1")
	if !ok || record.Epoch != 1 || record.IssuedSeq != 1 || record.Fenced {
		t.Fatalf("restored record = %+v/%v, want epoch 1 sequence 1", record, ok)
	}
	if restored.Stats() != f.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), f.Stats())
	}
	if _, err := restored.RestoreFromBackup(storedMark); err != nil {
		t.Fatalf("RestoreFromBackup after snapshot failed: %v", err)
	}
	if got := restored.CurrentEpoch(); got != 2 {
		t.Fatalf("epoch after restored backup = %d, want 2", got)
	}
}

func TestSnapshotRestoreRejectsEpochRegression(t *testing.T) {
	f := newFence()
	mustIssue(t, f, "cred-1")
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if err := f.LoadEpoch(5); err != nil {
		t.Fatalf("LoadEpoch(5) failed: %v", err)
	}
	if err := f.Restore(data); !errors.Is(err, impl.ErrEpochRegression) {
		t.Fatalf("regressing snapshot error = %v, want ErrEpochRegression", err)
	}
	if got := f.CurrentEpoch(); got != 5 {
		t.Fatalf("epoch after rejected snapshot = %d, want 5", got)
	}
	if err := f.Authenticate("cred-1"); err != nil {
		t.Fatalf("credential lost after rejected snapshot: %v", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	f := newFence()
	mustIssue(t, f, "cred-1")
	if err := f.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := f.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := f.CurrentEpoch(); got != 1 {
		t.Fatalf("epoch after bad restore = %d, want 1", got)
	}
	if err := f.Authenticate("cred-1"); err != nil {
		t.Fatalf("credential lost after bad restore: %v", err)
	}
}

func TestConcurrentIssueAssignsUniqueSequences(t *testing.T) {
	f := newFence()
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, err := f.Issue("cred-" + string(rune('a'+index%26)) + string(rune('a'+index/26)))
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent issue error = %v, want nil", err)
		}
	}
	stats := f.Stats()
	if stats.Credentials != workers || stats.IssuedSequence != workers || stats.Fenced != 0 {
		t.Fatalf("stats = %+v, want %d credentials", stats, workers)
	}
	seen := make(map[int64]bool, workers)
	for i := 0; i < workers; i++ {
		id := "cred-" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		record, ok := f.Credential(id)
		if !ok {
			t.Fatalf("missing credential %q", id)
		}
		if seen[record.IssuedSeq] {
			t.Fatalf("duplicate issuance sequence %d", record.IssuedSeq)
		}
		seen[record.IssuedSeq] = true
		if err := f.Authenticate(id); err != nil {
			t.Fatalf("authentication of %q failed: %v", id, err)
		}
	}
}
