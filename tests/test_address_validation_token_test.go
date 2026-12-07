package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch65-go-safety-net-03"
)

func newTokenService(lifetime int) *impl.AddressValidationToken {
	return impl.NewAddressValidationToken(impl.ValidationConfig{LifetimeSteps: lifetime})
}

func mustIssue(t *testing.T, svc *impl.AddressValidationToken, address, connectionID string) impl.AddressToken {
	t.Helper()
	token, err := svc.Issue(address, connectionID)
	if err != nil {
		t.Fatalf("Issue(%q, %q) failed: %v", address, connectionID, err)
	}
	return token
}

func mustRedeem(t *testing.T, svc *impl.AddressValidationToken, token impl.AddressToken, address, connectionID string) impl.ValidationGrant {
	t.Helper()
	grant, err := svc.Redeem(token.Blob, address, connectionID)
	if err != nil {
		t.Fatalf("Redeem(%q) failed: %v", token.Blob, err)
	}
	return grant
}

func TestIssueValidatesInputs(t *testing.T) {
	svc := newTokenService(4)
	if _, err := svc.Issue(" ", "conn-1"); !errors.Is(err, impl.ErrInvalidAddress) {
		t.Fatalf("blank address error = %v, want ErrInvalidAddress", err)
	}
	if _, err := svc.Issue("10.0.0.1", " "); !errors.Is(err, impl.ErrInvalidConnection) {
		t.Fatalf("blank connection error = %v, want ErrInvalidConnection", err)
	}
	if svc.Generation("10.0.0.1") != 0 {
		t.Fatalf("generation = %d, want 0", svc.Generation("10.0.0.1"))
	}
	if stats := svc.Stats(); stats.Issued != 0 {
		t.Fatalf("stats = %+v, want no issued token", stats)
	}
}

func TestIssueBindsTokenFields(t *testing.T) {
	svc := newTokenService(4)
	if err := svc.Advance(2); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	token := mustIssue(t, svc, "10.0.0.1", "conn-1")
	if token.Address != "10.0.0.1" || token.ConnectionID != "conn-1" {
		t.Fatalf("token binding = %+v, want address and connection", token)
	}
	if token.Generation != 1 || token.IssuedAtStep != 2 || token.ExpiresAtStep != 6 {
		t.Fatalf("token generations and steps = %+v, want gen 1 at step 2 expiring at 6", token)
	}
	if !strings.HasPrefix(token.Blob, "avt1.") || len(token.Blob) <= len("avt1.") {
		t.Fatalf("blob = %q, want an opaque avt1 payload", token.Blob)
	}
	current, ok := svc.Current("10.0.0.1")
	if !ok || current.Blob != token.Blob || current.Generation != 1 {
		t.Fatalf("Current = %+v/%v, want %+v", current, ok, token)
	}
	if svc.Config().LifetimeSteps != 4 {
		t.Fatalf("lifetime = %d, want 4", svc.Config().LifetimeSteps)
	}
}

func TestIssueIncrementsGeneration(t *testing.T) {
	svc := newTokenService(4)
	first := mustIssue(t, svc, "10.0.0.1", "conn-1")
	second := mustIssue(t, svc, "10.0.0.1", "conn-1")
	if first.Generation != 1 || second.Generation != 2 {
		t.Fatalf("generations = %d/%d, want 1/2", first.Generation, second.Generation)
	}
	if svc.Generation("10.0.0.1") != 2 {
		t.Fatalf("Generation = %d, want 2", svc.Generation("10.0.0.1"))
	}
	current, ok := svc.Current("10.0.0.1")
	if !ok || current.Blob != second.Blob {
		t.Fatalf("Current = %+v/%v, want the latest token", current, ok)
	}
	if stats := svc.Stats(); stats.Issued != 2 {
		t.Fatalf("stats = %+v, want two issued tokens", stats)
	}
}

func TestRedeemSucceeds(t *testing.T) {
	svc := newTokenService(4)
	if err := svc.Advance(3); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	token := mustIssue(t, svc, "10.0.0.1", "conn-1")
	grant := mustRedeem(t, svc, token, "10.0.0.1", "conn-1")
	if grant.Address != "10.0.0.1" || grant.ConnectionID != "conn-1" || grant.Generation != 1 || grant.VerifiedAtStep != 3 {
		t.Fatalf("grant = %+v, want the redeemed binding at step 3", grant)
	}
	if !svc.Verified("10.0.0.1") {
		t.Fatal("address is not verified after a successful redemption")
	}
	stats := svc.Stats()
	if stats.Redeemed != 1 || stats.Rejected != 0 || stats.Verified != 1 {
		t.Fatalf("stats = %+v, want one redemption and one verified address", stats)
	}
}

func TestRedeemRequiresMatchingConnection(t *testing.T) {
	svc := newTokenService(4)
	token := mustIssue(t, svc, "10.0.0.1", "conn-1")
	if _, err := svc.Redeem(token.Blob, "10.0.0.1", "conn-2"); !errors.Is(err, impl.ErrConnectionMismatch) {
		t.Fatalf("connection mismatch error = %v, want ErrConnectionMismatch", err)
	}
	if svc.Verified("10.0.0.1") {
		t.Fatal("connection mismatch left the address verified")
	}
	if stats := svc.Stats(); stats.Rejected != 1 || stats.Redeemed != 0 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
}

func TestRedeemOnceOnly(t *testing.T) {
	svc := newTokenService(4)
	token := mustIssue(t, svc, "10.0.0.1", "conn-1")
	mustRedeem(t, svc, token, "10.0.0.1", "conn-1")
	if _, err := svc.Redeem(token.Blob, "10.0.0.1", "conn-1"); !errors.Is(err, impl.ErrTokenReused) {
		t.Fatalf("second redemption error = %v, want ErrTokenReused", err)
	}
	if svc.Verified("10.0.0.1") {
		t.Fatal("reused token left the address verified")
	}
	stats := svc.Stats()
	if stats.Redeemed != 1 || stats.Reused != 1 || stats.Rejected != 1 || stats.Verified != 0 {
		t.Fatalf("stats = %+v, want one redemption and one reuse rejection", stats)
	}
}

func TestRedeemRejectsOldGeneration(t *testing.T) {
	svc := newTokenService(4)
	first := mustIssue(t, svc, "10.0.0.1", "conn-1")
	second := mustIssue(t, svc, "10.0.0.1", "conn-1")
	if _, err := svc.Redeem(first.Blob, "10.0.0.1", "conn-1"); !errors.Is(err, impl.ErrGenerationMismatch) {
		t.Fatalf("old generation error = %v, want ErrGenerationMismatch", err)
	}
	if svc.Verified("10.0.0.1") {
		t.Fatal("old generation left the address verified")
	}
	mustRedeem(t, svc, second, "10.0.0.1", "conn-1")
	if !svc.Verified("10.0.0.1") {
		t.Fatal("current generation was not accepted after the old one failed")
	}
}

func TestRedeemAfterExpiry(t *testing.T) {
	svc := newTokenService(2)
	token := mustIssue(t, svc, "10.0.0.1", "conn-1")
	if err := svc.Advance(2); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	if _, err := svc.Redeem(token.Blob, "10.0.0.1", "conn-1"); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("expired token error = %v, want ErrTokenExpired", err)
	}
	if svc.Verified("10.0.0.1") {
		t.Fatal("expired token left the address verified")
	}
	if stats := svc.Stats(); stats.Expired != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one expiry rejection", stats)
	}
	renewed := mustIssue(t, svc, "10.0.0.1", "conn-1")
	if renewed.Generation != 2 || renewed.ExpiresAtStep != 4 {
		t.Fatalf("renewed token = %+v, want generation 2 expiring at step 4", renewed)
	}
	mustRedeem(t, svc, renewed, "10.0.0.1", "conn-1")
}

func TestRedeemRejectsGarbage(t *testing.T) {
	svc := newTokenService(4)
	for _, blob := range []string{"not-a-token", "avt1.%%%", "avt2.AAAA"} {
		if _, err := svc.Redeem(blob, "10.0.0.1", "conn-1"); !errors.Is(err, impl.ErrTokenMalformed) {
			t.Fatalf("Redeem(%q) error = %v, want ErrTokenMalformed", blob, err)
		}
	}
	if stats := svc.Stats(); stats.Rejected != 3 || stats.Redeemed != 0 {
		t.Fatalf("stats = %+v, want three malformed rejections", stats)
	}
}

func TestIssueResetsVerification(t *testing.T) {
	svc := newTokenService(4)
	token := mustIssue(t, svc, "10.0.0.1", "conn-1")
	mustRedeem(t, svc, token, "10.0.0.1", "conn-1")
	if !svc.Verified("10.0.0.1") {
		t.Fatal("address is not verified after redemption")
	}
	reissued := mustIssue(t, svc, "10.0.0.1", "conn-1")
	if reissued.Generation != 2 {
		t.Fatalf("reissued generation = %d, want 2", reissued.Generation)
	}
	if svc.Verified("10.0.0.1") {
		t.Fatal("reissuing a token left the address verified")
	}
	if _, err := svc.Redeem(token.Blob, "10.0.0.1", "conn-1"); !errors.Is(err, impl.ErrGenerationMismatch) {
		t.Fatalf("previous token after reissue error = %v, want ErrGenerationMismatch", err)
	}
}

func TestRedeemValidatesInputs(t *testing.T) {
	svc := newTokenService(4)
	token := mustIssue(t, svc, "10.0.0.1", "conn-1")
	if _, err := svc.Redeem(token.Blob, " ", "conn-1"); !errors.Is(err, impl.ErrInvalidAddress) {
		t.Fatalf("blank address error = %v, want ErrInvalidAddress", err)
	}
	if _, err := svc.Redeem(token.Blob, "10.0.0.1", " "); !errors.Is(err, impl.ErrInvalidConnection) {
		t.Fatalf("blank connection error = %v, want ErrInvalidConnection", err)
	}
	if _, err := svc.Redeem("", "10.0.0.1", "conn-1"); !errors.Is(err, impl.ErrTokenMalformed) {
		t.Fatalf("empty blob error = %v, want ErrTokenMalformed", err)
	}
	if svc.Verified("10.0.0.1") {
		t.Fatal("invalid redemption marked the address verified")
	}
}

func TestStatsCounts(t *testing.T) {
	svc := newTokenService(4)
	first := mustIssue(t, svc, "10.0.0.1", "conn-1")
	second := mustIssue(t, svc, "10.0.0.2", "conn-2")
	mustRedeem(t, svc, first, "10.0.0.1", "conn-1")
	if _, err := svc.Redeem(second.Blob, "10.0.0.2", "conn-9"); !errors.Is(err, impl.ErrConnectionMismatch) {
		t.Fatalf("wrong connection error = %v, want ErrConnectionMismatch", err)
	}
	stats := svc.Stats()
	if stats.Issued != 2 || stats.Redeemed != 1 || stats.Rejected != 1 || stats.Verified != 1 {
		t.Fatalf("stats = %+v, want two issued, one redeemed, one rejected and one verified", stats)
	}
	if !svc.Verified("10.0.0.1") || svc.Verified("10.0.0.2") {
		t.Fatal("verified flags do not match the redeemed address")
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	svc := newTokenService(3)
	if err := svc.Advance(1); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	token := mustIssue(t, svc, "10.0.0.1", "conn-1")
	mustRedeem(t, svc, token, "10.0.0.1", "conn-1")
	other := mustIssue(t, svc, "10.0.0.2", "conn-2")
	data, err := svc.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newTokenService(1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Step() != svc.Step() || restored.Generation("10.0.0.1") != 1 {
		t.Fatalf("restored step/generation = %d/%d, want 1/1", restored.Step(), restored.Generation("10.0.0.1"))
	}
	if restored.Stats() != svc.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), svc.Stats())
	}
	current, ok := restored.Current("10.0.0.2")
	if !ok || current.Blob != other.Blob {
		t.Fatalf("restored current token = %+v/%v, want %+v", current, ok, other)
	}
	if !restored.Verified("10.0.0.1") {
		t.Fatal("restored state lost the verified address")
	}
	if _, err := restored.Redeem(token.Blob, "10.0.0.1", "conn-1"); !errors.Is(err, impl.ErrTokenReused) {
		t.Fatalf("reused token after restore error = %v, want ErrTokenReused", err)
	}
	if restored.Verified("10.0.0.1") {
		t.Fatal("reused token after restore left the address verified")
	}
	reissued := mustIssue(t, restored, "10.0.0.1", "conn-3")
	if reissued.Generation != 2 {
		t.Fatalf("generation after restore = %d, want 2", reissued.Generation)
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	svc := newTokenService(4)
	token := mustIssue(t, svc, "10.0.0.1", "conn-1")
	mustRedeem(t, svc, token, "10.0.0.1", "conn-1")
	for _, payload := range [][]byte{nil, {}, []byte("not-a-snapshot"), []byte(`{"step":-5}`)} {
		if err := svc.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", payload, err)
		}
	}
	if !svc.Verified("10.0.0.1") || svc.Generation("10.0.0.1") != 1 {
		t.Fatal("malformed restore changed the verification state or generation")
	}
	current, ok := svc.Current("10.0.0.1")
	if !ok || current.Blob != token.Blob {
		t.Fatalf("current token after malformed restore = %+v/%v, want %+v", current, ok, token)
	}
	if _, err := svc.Redeem(token.Blob, "10.0.0.1", "conn-1"); !errors.Is(err, impl.ErrTokenReused) {
		t.Fatalf("used token after malformed restore error = %v, want ErrTokenReused", err)
	}
}

func TestLifetimeNormalizationAndBoundary(t *testing.T) {
	zero := newTokenService(0)
	if zero.Config().LifetimeSteps != 5 {
		t.Fatalf("normalized lifetime = %d, want 5", zero.Config().LifetimeSteps)
	}
	token := mustIssue(t, zero, "10.0.0.1", "conn-1")
	if token.ExpiresAtStep != 5 {
		t.Fatalf("expiry = %d, want 5", token.ExpiresAtStep)
	}
	if err := zero.Advance(4); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	mustRedeem(t, zero, token, "10.0.0.1", "conn-1")
	renewed := mustIssue(t, zero, "10.0.0.1", "conn-1")
	if renewed.ExpiresAtStep != 9 {
		t.Fatalf("renewed expiry = %d, want 9", renewed.ExpiresAtStep)
	}
	if err := zero.Advance(5); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	if _, err := zero.Redeem(renewed.Blob, "10.0.0.1", "conn-1"); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("boundary expiry error = %v, want ErrTokenExpired", err)
	}
	explicit := newTokenService(3)
	if explicit.Config().LifetimeSteps != 3 {
		t.Fatalf("explicit lifetime = %d, want 3", explicit.Config().LifetimeSteps)
	}
}
