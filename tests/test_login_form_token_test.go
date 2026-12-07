package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch65-go-safety-auth-16"
)

var loginNow = time.Date(2026, 10, 2, 9, 15, 0, 0, time.UTC)

func newLoginGuard(ttl time.Duration) *impl.LoginFormToken {
	g := impl.NewLoginFormToken(impl.LoginTokenConfig{TokenTTL: ttl})
	g.SetNow(loginNow)
	return g
}

func mustStartPreSession(t *testing.T, g *impl.LoginFormToken, id string) {
	t.Helper()
	if err := g.StartPreSession(id); err != nil {
		t.Fatalf("StartPreSession(%q) failed: %v", id, err)
	}
}

func mustIssueToken(t *testing.T, g *impl.LoginFormToken, id, destination string) impl.FormToken {
	t.Helper()
	token, err := g.IssueToken(id, destination)
	if err != nil {
		t.Fatalf("IssueToken(%q, %q) failed: %v", id, destination, err)
	}
	return token
}

func mustSubmitToken(t *testing.T, g *impl.LoginFormToken, token impl.FormToken) impl.SubmitResult {
	t.Helper()
	result, err := g.SubmitToken(token)
	if err != nil {
		t.Fatalf("SubmitToken(%q) failed: %v", token.Value, err)
	}
	return result
}

func TestStartPreSessionValidatesAndRejectsDuplicates(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	if err := g.StartPreSession("   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank pre-session error = %v, want ErrInvalidRequest", err)
	}
	mustStartPreSession(t, g, "ps-1")
	if err := g.StartPreSession("ps-1"); !errors.Is(err, impl.ErrPreSessionExists) {
		t.Fatalf("duplicate pre-session error = %v, want ErrPreSessionExists", err)
	}
	if stats := g.Stats(); stats.PreSessions != 1 {
		t.Fatalf("pre-sessions = %d, want 1", stats.PreSessions)
	}
}

func TestIssueTokenValidatesAndDescribesToken(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	if _, err := g.IssueToken("ps-1", "form-a"); !errors.Is(err, impl.ErrPreSessionUnknown) {
		t.Fatalf("unknown pre-session issue error = %v, want ErrPreSessionUnknown", err)
	}
	mustStartPreSession(t, g, "ps-1")
	if _, err := g.IssueToken("ps-1", "  "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank destination error = %v, want ErrInvalidRequest", err)
	}
	token := mustIssueToken(t, g, "ps-1", "form-a")
	if token.Value == "" || token.PreSessionID != "ps-1" || token.Destination != "form-a" {
		t.Fatalf("token identity = %+v, want bound to ps-1/form-a", token)
	}
	if token.Generation != 1 || token.Used {
		t.Fatalf("token generation/used = %d/%v, want 1/false", token.Generation, token.Used)
	}
	if !token.IssuedAt.Equal(loginNow) {
		t.Fatalf("issued at = %v, want %v", token.IssuedAt, loginNow)
	}
	if !token.ExpiresAt.Equal(loginNow.Add(10 * time.Minute)) {
		t.Fatalf("expires at = %v, want %v", token.ExpiresAt, loginNow.Add(10*time.Minute))
	}
}

func TestSubmitTokenAcceptsLatestToken(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	token := mustIssueToken(t, g, "ps-1", "form-a")
	result := mustSubmitToken(t, g, token)
	if !result.Accepted || result.PreSessionID != "ps-1" || result.Destination != "form-a" || result.Generation != 1 {
		t.Fatalf("submit result = %+v, want an accepted form-a generation 1 token", result)
	}
	if stats := g.Stats(); stats.UsedTokens != 1 || stats.IssuedTokens != 1 {
		t.Fatalf("stats = %+v, want one issued and one used token", stats)
	}
}

func TestSubmitTokenRejectsRepeatUse(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	token := mustIssueToken(t, g, "ps-1", "form-a")
	mustSubmitToken(t, g, token)
	if _, err := g.SubmitToken(token); !errors.Is(err, impl.ErrTokenUsed) {
		t.Fatalf("second submit error = %v, want ErrTokenUsed", err)
	}
	if stats := g.Stats(); stats.UsedTokens != 1 {
		t.Fatalf("used tokens = %d, want 1", stats.UsedTokens)
	}
	state, ok := g.Lookup("ps-1")
	if !ok || state.Authenticated {
		t.Fatalf("state after repeated submit = %+v/%v, want active and not authenticated", state, ok)
	}
}

func TestSubmitTokenRejectsDestinationMismatch(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	token := mustIssueToken(t, g, "ps-1", "form-a")
	tampered := token
	tampered.Destination = "form-b"
	if _, err := g.SubmitToken(tampered); !errors.Is(err, impl.ErrDestinationMismatch) {
		t.Fatalf("mismatched destination error = %v, want ErrDestinationMismatch", err)
	}
}

func TestIssueTokenSupersedesPreviousToken(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	first := mustIssueToken(t, g, "ps-1", "form-a")
	second := mustIssueToken(t, g, "ps-1", "form-a")
	if first.Value == second.Value {
		t.Fatalf("both issues returned %q, want distinct token values", first.Value)
	}
	if _, err := g.SubmitToken(first); !errors.Is(err, impl.ErrTokenSuperseded) {
		t.Fatalf("superseded token error = %v, want ErrTokenSuperseded", err)
	}
	result := mustSubmitToken(t, g, second)
	if !result.Accepted {
		t.Fatalf("latest token result = %+v, want accepted", result)
	}
}

func TestSubmitTokenRejectsExpiredToken(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	token := mustIssueToken(t, g, "ps-1", "form-a")
	g.SetNow(loginNow.Add(10*time.Minute + time.Second))
	if _, err := g.SubmitToken(token); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("expired token error = %v, want ErrTokenExpired", err)
	}
}

func TestAuthenticateRequiresConsumedToken(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	mustIssueToken(t, g, "ps-1", "form-a")
	if _, err := g.Authenticate("ps-1"); !errors.Is(err, impl.ErrNoConsumedToken) {
		t.Fatalf("authenticate error = %v, want ErrNoConsumedToken", err)
	}
	state, ok := g.Lookup("ps-1")
	if !ok || state.Authenticated || state.Generation != 1 {
		t.Fatalf("state after rejected authenticate = %+v/%v, want untouched generation 1", state, ok)
	}
}

func TestAuthenticateRotatesPreSession(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	token := mustIssueToken(t, g, "ps-1", "form-a")
	mustSubmitToken(t, g, token)
	outcome, err := g.Authenticate("ps-1")
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if outcome.PreSessionID == "ps-1" || outcome.Generation != 2 {
		t.Fatalf("rotated session = %+v, want a new identifier at generation 2", outcome)
	}
	if !outcome.Authenticated || !outcome.Active {
		t.Fatalf("rotated session flags = %+v, want authenticated and active", outcome)
	}
	if outcome.Token.Value == "" || outcome.Token.PreSessionID != outcome.PreSessionID || outcome.Token.Generation != 2 {
		t.Fatalf("rotation token = %+v, want a fresh token for the new pre-session", outcome.Token)
	}
	if _, ok := g.Lookup("ps-1"); ok {
		t.Fatal("retired pre-session is still reported as active")
	}
	state, ok := g.Lookup(outcome.PreSessionID)
	if !ok || !state.Authenticated {
		t.Fatalf("new pre-session state = %+v/%v, want authenticated", state, ok)
	}
	if stats := g.Stats(); stats.Rotations != 1 || stats.IssuedTokens != 2 {
		t.Fatalf("stats after rotation = %+v, want one rotation and two issued tokens", stats)
	}
	if _, err := g.Authenticate("ps-1"); !errors.Is(err, impl.ErrPreSessionUnknown) {
		t.Fatalf("authenticate retired pre-session error = %v, want ErrPreSessionUnknown", err)
	}
}

func TestRotatedPreSessionAcceptsFreshToken(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	mustSubmitToken(t, g, mustIssueToken(t, g, "ps-1", "form-a"))
	outcome, err := g.Authenticate("ps-1")
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	result := mustSubmitToken(t, g, outcome.Token)
	if !result.Accepted || result.PreSessionID != outcome.PreSessionID || result.Generation != 2 {
		t.Fatalf("fresh token result = %+v, want accepted at generation 2", result)
	}
}

func TestRevokePreSessionInvalidatesTokens(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	token := mustIssueToken(t, g, "ps-1", "form-a")
	if err := g.RevokePreSession("ps-1"); err != nil {
		t.Fatalf("RevokePreSession failed: %v", err)
	}
	if _, ok := g.Lookup("ps-1"); ok {
		t.Fatal("revoked pre-session is still reported as active")
	}
	if _, err := g.SubmitToken(token); !errors.Is(err, impl.ErrPreSessionUnknown) {
		t.Fatalf("submit after revoke error = %v, want ErrPreSessionUnknown", err)
	}
	if err := g.RevokePreSession("ps-1"); !errors.Is(err, impl.ErrPreSessionUnknown) {
		t.Fatalf("second revoke error = %v, want ErrPreSessionUnknown", err)
	}
	if stats := g.Stats(); stats.PreSessions != 0 {
		t.Fatalf("pre-sessions = %d, want 0", stats.PreSessions)
	}
}

func TestStatsTracksLifecycle(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	mustStartPreSession(t, g, "ps-2")
	mustSubmitToken(t, g, mustIssueToken(t, g, "ps-1", "form-a"))
	if _, err := g.Authenticate("ps-1"); err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if err := g.RevokePreSession("ps-2"); err != nil {
		t.Fatalf("RevokePreSession failed: %v", err)
	}
	stats := g.Stats()
	if stats.PreSessions != 1 || stats.Authenticated != 1 || stats.Rotations != 1 {
		t.Fatalf("stats = %+v, want one active authenticated session and one rotation", stats)
	}
	if stats.IssuedTokens != 2 || stats.UsedTokens != 1 {
		t.Fatalf("token counters = %+v, want two issued and one used", stats)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	mustSubmitToken(t, g, mustIssueToken(t, g, "ps-1", "form-a"))
	outcome, err := g.Authenticate("ps-1")
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLoginGuard(time.Minute)
	restored.SetNow(loginNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	state, ok := restored.Lookup(outcome.PreSessionID)
	if !ok || !state.Authenticated || state.Generation != 2 {
		t.Fatalf("restored session = %+v/%v, want authenticated at generation 2", state, ok)
	}
	if _, ok := restored.Lookup("ps-1"); ok {
		t.Fatal("restored guard revived the retired pre-session")
	}
	result := mustSubmitToken(t, restored, outcome.Token)
	if !result.Accepted || result.Generation != 2 {
		t.Fatalf("restored submit result = %+v, want accepted at generation 2", result)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	mustStartPreSession(t, g, "ps-1")
	token := mustIssueToken(t, g, "ps-1", "form-a")
	if err := g.Restore([]byte("not-a-login-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	result := mustSubmitToken(t, g, token)
	if !result.Accepted {
		t.Fatalf("submit after rejected restore = %+v, want accepted", result)
	}
}

func TestConcurrentStartPreSessions(t *testing.T) {
	g := newLoginGuard(10 * time.Minute)
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		id := fmt.Sprintf("ps-%02d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- g.StartPreSession(id)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent StartPreSession error = %v, want nil", err)
		}
	}
	if stats := g.Stats(); stats.PreSessions != workers {
		t.Fatalf("pre-sessions = %d, want %d", stats.PreSessions, workers)
	}
}
