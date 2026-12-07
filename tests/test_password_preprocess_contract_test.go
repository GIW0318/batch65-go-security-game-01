package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-18"
)

func newPasswordContract(maxBytes, version int) *impl.PasswordPreprocessContract {
	return impl.NewPasswordPreprocessContract(impl.PasswordContractConfig{MaxBytes: maxBytes, ContractVersion: version})
}

func mustPrincipal(t *testing.T, p *impl.PasswordPreprocessContract, id string) {
	t.Helper()
	if err := p.RegisterPrincipal(id); err != nil {
		t.Fatalf("RegisterPrincipal(%q) failed: %v", id, err)
	}
}

func mustPassword(t *testing.T, p *impl.PasswordPreprocessContract, id, raw string) impl.PasswordRecord {
	t.Helper()
	record, err := p.RegisterPassword(id, raw)
	if err != nil {
		t.Fatalf("RegisterPassword(%q) failed: %v", id, err)
	}
	return record
}

func TestSetContractVersionOnlyMovesForward(t *testing.T) {
	p := newPasswordContract(32, 1)
	if err := p.SetContractVersion(2); err != nil {
		t.Fatalf("SetContractVersion(2) failed: %v", err)
	}
	if err := p.SetContractVersion(1); !errors.Is(err, impl.ErrVersionRegression) {
		t.Fatalf("version regression error = %v, want ErrVersionRegression", err)
	}
	if err := p.SetContractVersion(2); err != nil {
		t.Fatalf("same version error = %v, want nil", err)
	}
	if p.Config().ContractVersion != 2 {
		t.Fatalf("config version = %d, want 2", p.Config().ContractVersion)
	}
}

func TestRegisterPrincipalValidatesAndRejectsDuplicates(t *testing.T) {
	p := newPasswordContract(32, 1)
	if err := p.RegisterPrincipal("   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank principal error = %v, want ErrInvalidRequest", err)
	}
	mustPrincipal(t, p, "principal-a")
	if err := p.RegisterPrincipal("principal-a"); !errors.Is(err, impl.ErrPrincipalExists) {
		t.Fatalf("duplicate principal error = %v, want ErrPrincipalExists", err)
	}
	if stats := p.Stats(); stats.Principals != 1 {
		t.Fatalf("principals = %d, want 1", stats.Principals)
	}
}

func TestRegisterPasswordRequiresPrincipal(t *testing.T) {
	p := newPasswordContract(32, 1)
	if _, err := p.RegisterPassword("principal-ghost", "secret"); !errors.Is(err, impl.ErrPrincipalUnknown) {
		t.Fatalf("unknown principal error = %v, want ErrPrincipalUnknown", err)
	}
	mustPrincipal(t, p, "principal-a")
	record := mustPassword(t, p, "principal-a", "secret")
	if record.PrincipalID != "principal-a" || record.Digest == "" || record.Sequence != 1 || record.Version != 1 {
		t.Fatalf("record = %+v, want a first-version first-sequence digest", record)
	}
	result, err := p.VerifyPassword("principal-a", "secret")
	if err != nil || !result.Accepted || result.Version != 1 || result.Sequence != 1 {
		t.Fatalf("verify result = %+v/%v, want accepted version 1", result, err)
	}
}

func TestRegisterPasswordRejectsBlankAndDuplicate(t *testing.T) {
	p := newPasswordContract(32, 1)
	mustPrincipal(t, p, "principal-a")
	if _, err := p.RegisterPassword("principal-a", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty password error = %v, want ErrInvalidRequest", err)
	}
	if _, err := p.RegisterPassword("principal-a", "   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank password error = %v, want ErrInvalidRequest", err)
	}
	mustPassword(t, p, "principal-a", "secret")
	if _, err := p.RegisterPassword("principal-a", "another"); !errors.Is(err, impl.ErrPasswordExists) {
		t.Fatalf("duplicate password error = %v, want ErrPasswordExists", err)
	}
}

func TestNormalizeAppliesSingleContractForm(t *testing.T) {
	p := newPasswordContract(32, 1)
	normalized, err := p.Normalize("  AbC  ")
	if err != nil {
		t.Fatalf("Normalize failed: %v", err)
	}
	if normalized.Value != "abc" || normalized.Bytes != 3 || normalized.Version != 1 {
		t.Fatalf("normalized = %+v, want abc/3/version 1", normalized)
	}
	if _, err := p.Normalize("   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank normalization error = %v, want ErrInvalidRequest", err)
	}
}

func TestVerifyAcceptsRegisteredPassword(t *testing.T) {
	p := newPasswordContract(32, 1)
	mustPrincipal(t, p, "principal-a")
	mustPassword(t, p, "principal-a", "correct-horse")
	result, err := p.VerifyPassword("principal-a", "correct-horse")
	if err != nil {
		t.Fatalf("VerifyPassword failed: %v", err)
	}
	if !result.Accepted || result.Rewritten {
		t.Fatalf("result = %+v, want accepted without rewrite", result)
	}
	if stats := p.Stats(); stats.Rewrites != 0 || stats.Rejections != 0 {
		t.Fatalf("stats = %+v, want no rewrites or rejections", stats)
	}
}

func TestVerifyRejectsWrongPassword(t *testing.T) {
	p := newPasswordContract(32, 1)
	mustPrincipal(t, p, "principal-a")
	mustPassword(t, p, "principal-a", "correct-horse")
	result, err := p.VerifyPassword("principal-a", "wrong-horse")
	if !errors.Is(err, impl.ErrPasswordMismatch) {
		t.Fatalf("wrong password error = %v, want ErrPasswordMismatch", err)
	}
	if result.Accepted {
		t.Fatalf("result = %+v, want rejected", result)
	}
	if stats := p.Stats(); stats.Rejections != 1 {
		t.Fatalf("rejections = %d, want 1", stats.Rejections)
	}
}

func TestVerifyRejectsUnknownPrincipalAndMissingRecord(t *testing.T) {
	p := newPasswordContract(32, 1)
	if _, err := p.VerifyPassword("principal-ghost", "secret"); !errors.Is(err, impl.ErrPrincipalUnknown) {
		t.Fatalf("unknown principal verify error = %v, want ErrPrincipalUnknown", err)
	}
	mustPrincipal(t, p, "principal-a")
	if _, err := p.VerifyPassword("principal-a", "secret"); !errors.Is(err, impl.ErrPasswordMissing) {
		t.Fatalf("missing record error = %v, want ErrPasswordMissing", err)
	}
}

func TestChangePasswordSwitchesDigest(t *testing.T) {
	p := newPasswordContract(32, 1)
	mustPrincipal(t, p, "principal-a")
	mustPassword(t, p, "principal-a", "old-pass")
	if _, err := p.ChangePassword("principal-a", "not-old", "new-pass"); !errors.Is(err, impl.ErrPasswordMismatch) {
		t.Fatalf("wrong old password error = %v, want ErrPasswordMismatch", err)
	}
	if result, err := p.VerifyPassword("principal-a", "old-pass"); err != nil || !result.Accepted {
		t.Fatalf("old password after failed change = %+v/%v, want accepted", result, err)
	}
	record, err := p.ChangePassword("principal-a", "old-pass", "new-pass")
	if err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	if record.Sequence != 2 || record.Digest == "" {
		t.Fatalf("changed record = %+v, want sequence 2 with a digest", record)
	}
	if _, err := p.VerifyPassword("principal-a", "old-pass"); !errors.Is(err, impl.ErrPasswordMismatch) {
		t.Fatalf("retired password error = %v, want ErrPasswordMismatch", err)
	}
	if result, err := p.VerifyPassword("principal-a", "new-pass"); err != nil || !result.Accepted || result.Sequence != 2 {
		t.Fatalf("new password verify = %+v/%v, want accepted sequence 2", result, err)
	}
}

func TestRevokePasswordRemovesRecord(t *testing.T) {
	p := newPasswordContract(32, 1)
	mustPrincipal(t, p, "principal-a")
	mustPassword(t, p, "principal-a", "secret")
	if err := p.RevokePassword("principal-a"); err != nil {
		t.Fatalf("RevokePassword failed: %v", err)
	}
	if _, err := p.VerifyPassword("principal-a", "secret"); !errors.Is(err, impl.ErrPasswordMissing) {
		t.Fatalf("verify after revoke error = %v, want ErrPasswordMissing", err)
	}
	if err := p.RevokePassword("principal-a"); !errors.Is(err, impl.ErrPasswordMissing) {
		t.Fatalf("second revoke error = %v, want ErrPasswordMissing", err)
	}
	if stats := p.Stats(); stats.Principals != 1 || stats.Records != 0 {
		t.Fatalf("stats after revoke = %+v, want one principal and no record", stats)
	}
}

func TestByteLimitAcceptsExactLimit(t *testing.T) {
	p := newPasswordContract(4, 1)
	mustPrincipal(t, p, "principal-a")
	record := mustPassword(t, p, "principal-a", "abcd")
	if record.Digest == "" {
		t.Fatal("registration at the byte limit produced no digest")
	}
	if normalized, err := p.Normalize("abcd"); err != nil || normalized.Bytes != 4 {
		t.Fatalf("normalized = %+v/%v, want 4 bytes", normalized, err)
	}
	if result, err := p.VerifyPassword("principal-a", "abcd"); err != nil || !result.Accepted {
		t.Fatalf("verify at the byte limit = %+v/%v, want accepted", result, err)
	}
}

func TestStatsTracksRejectionsAndRecords(t *testing.T) {
	p := newPasswordContract(32, 1)
	mustPrincipal(t, p, "principal-a")
	mustPrincipal(t, p, "principal-b")
	mustPassword(t, p, "principal-a", "secret")
	if _, err := p.VerifyPassword("principal-b", "secret"); !errors.Is(err, impl.ErrPasswordMissing) {
		t.Fatalf("missing record error = %v, want ErrPasswordMissing", err)
	}
	if _, err := p.VerifyPassword("principal-a", "wrong"); !errors.Is(err, impl.ErrPasswordMismatch) {
		t.Fatalf("mismatch error = %v, want ErrPasswordMismatch", err)
	}
	want := impl.PasswordStats{Principals: 2, Records: 1, Rejections: 1, Rewrites: 0, Version: 1}
	if stats := p.Stats(); stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestSnapshotRestorePreservesContract(t *testing.T) {
	p := newPasswordContract(32, 1)
	mustPrincipal(t, p, "principal-a")
	mustPrincipal(t, p, "principal-b")
	mustPassword(t, p, "principal-a", "first-secret")
	if err := p.SetContractVersion(2); err != nil {
		t.Fatalf("SetContractVersion failed: %v", err)
	}
	mustPassword(t, p, "principal-b", "second-secret")
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPasswordContract(4, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	restoredConfig := restored.Config()
	if restoredConfig.MaxBytes != 32 || restoredConfig.ContractVersion != 2 {
		t.Fatalf("restored config = %+v, want 32 bytes at version 2", restoredConfig)
	}
	if restored.Stats() != p.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), p.Stats())
	}
	if result, err := restored.VerifyPassword("principal-b", "second-secret"); err != nil || !result.Accepted || result.Version != 2 {
		t.Fatalf("restored verify = %+v/%v, want accepted version 2", result, err)
	}
	if stats := restored.Stats(); stats.Records != 2 {
		t.Fatalf("records after restore = %d, want 2", stats.Records)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	p := newPasswordContract(32, 1)
	mustPrincipal(t, p, "principal-a")
	mustPassword(t, p, "principal-a", "secret")
	if err := p.Restore([]byte("not-a-password-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if result, err := p.VerifyPassword("principal-a", "secret"); err != nil || !result.Accepted {
		t.Fatalf("verify after rejected restore = %+v/%v, want accepted", result, err)
	}
}

func TestConcurrentRegisterPasswordKeepsOneRecord(t *testing.T) {
	const workers = 16
	p := newPasswordContract(32, 1)
	mustPrincipal(t, p, "principal-a")
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		raw := fmt.Sprintf("secret-%02d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.RegisterPassword("principal-a", raw)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrPasswordExists):
		default:
			t.Fatalf("concurrent registration error = %v, want ErrPasswordExists", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful registrations = %d, want 1", successes)
	}
	if stats := p.Stats(); stats.Records != 1 {
		t.Fatalf("records = %d, want 1", stats.Records)
	}
}
