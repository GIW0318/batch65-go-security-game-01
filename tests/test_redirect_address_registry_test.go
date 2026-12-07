package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-09"
)

const redirectCallback = "https://app.example/cb"

func newRedirects(max int, ttl int64) *impl.RedirectAddressRegistry {
	return impl.NewRedirectAddressRegistry(impl.RedirectConfig{MaxAddressesPerClient: max, CodeTTLSteps: ttl})
}

func mustClient(t *testing.T, r *impl.RedirectAddressRegistry, clientID string) {
	t.Helper()
	if err := r.RegisterClient(clientID); err != nil {
		t.Fatalf("RegisterClient(%q) failed: %v", clientID, err)
	}
}

func mustAddress(t *testing.T, r *impl.RedirectAddressRegistry, clientID, rawURL string) impl.AddressRecord {
	t.Helper()
	record, err := r.RegisterAddress(clientID, rawURL)
	if err != nil {
		t.Fatalf("RegisterAddress(%q, %q) failed: %v", clientID, rawURL, err)
	}
	return record
}

func mustAuthorize(t *testing.T, r *impl.RedirectAddressRegistry, clientID, redirectURL string) impl.AuthorizationCode {
	t.Helper()
	code, err := r.Authorize(clientID, redirectURL)
	if err != nil {
		t.Fatalf("Authorize(%q, %q) failed: %v", clientID, redirectURL, err)
	}
	return code
}

func mustRedeem(t *testing.T, r *impl.RedirectAddressRegistry, clientID, code, redirectURL string) impl.Grant {
	t.Helper()
	grant, err := r.Redeem(clientID, code, redirectURL)
	if err != nil {
		t.Fatalf("Redeem(%q, %q, %q) failed: %v", clientID, code, redirectURL, err)
	}
	return grant
}

func TestRegisterClientValidatesAndRejectsDuplicates(t *testing.T) {
	r := newRedirects(4, 10)
	if err := r.RegisterClient(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank client error = %v, want ErrInvalidRequest", err)
	}
	mustClient(t, r, "client-1")
	if err := r.RegisterClient("client-1"); !errors.Is(err, impl.ErrClientExists) {
		t.Fatalf("duplicate client error = %v, want ErrClientExists", err)
	}
	if _, err := r.RegisterAddress("client-ghost", redirectCallback); !errors.Is(err, impl.ErrClientNotFound) {
		t.Fatalf("address for unknown client error = %v, want ErrClientNotFound", err)
	}
	if _, err := r.ReplaceAddresses("client-ghost", []string{redirectCallback}); !errors.Is(err, impl.ErrClientNotFound) {
		t.Fatalf("replace for unknown client error = %v, want ErrClientNotFound", err)
	}
	if _, err := r.Authorize("client-ghost", redirectCallback); !errors.Is(err, impl.ErrClientNotFound) {
		t.Fatalf("authorize for unknown client error = %v, want ErrClientNotFound", err)
	}
	if stats := r.Stats(); stats.Clients != 1 || stats.Addresses != 0 {
		t.Fatalf("stats = %+v, want one client and no address", stats)
	}
}

func TestRegisterAddressNormalizesDefaultPort(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	first := mustAddress(t, r, "client-1", "HTTP://App.Example:80/cb")
	if first.Normalized != "http://app.example/cb" {
		t.Fatalf("normalized = %q, want http://app.example/cb", first.Normalized)
	}
	if first.Raw != "HTTP://App.Example:80/cb" {
		t.Fatalf("raw = %q, want the registered text", first.Raw)
	}
	if first.Generation != 1 {
		t.Fatalf("first generation = %d, want 1", first.Generation)
	}
	second := mustAddress(t, r, "client-1", "https://app.example:443/CB")
	if second.Normalized != "https://app.example/CB" {
		t.Fatalf("normalized = %q, want the path case preserved", second.Normalized)
	}
	if second.Generation != 2 {
		t.Fatalf("second generation = %d, want 2", second.Generation)
	}
}

func TestRegisterAddressRejectsInvalidURLs(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	invalid := []string{
		"ftp://app.example/cb",
		"/cb",
		"http://",
		"http://user:pw@app.example/cb",
		" ",
	}
	for _, raw := range invalid {
		if _, err := r.RegisterAddress("client-1", raw); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("RegisterAddress(%q) error = %v, want ErrInvalidRequest", raw, err)
		}
	}
	if stats := r.Stats(); stats.Addresses != 0 {
		t.Fatalf("address count = %d, want 0", stats.Addresses)
	}
}

func TestRegisterAddressBumpsGenerationAndEnforcesBudget(t *testing.T) {
	r := newRedirects(2, 10)
	mustClient(t, r, "client-1")
	if generation, ok := r.ClientGeneration("client-1"); !ok || generation != 0 {
		t.Fatalf("initial generation = %d/%v, want 0/true", generation, ok)
	}
	mustAddress(t, r, "client-1", "https://app.example/one")
	mustAddress(t, r, "client-1", "https://app.example/two")
	again := mustAddress(t, r, "client-1", "https://app.example/one")
	if again.Generation != 2 {
		t.Fatalf("generation after re-registering = %d, want 2", again.Generation)
	}
	if _, err := r.RegisterAddress("client-1", "https://app.example/three"); !errors.Is(err, impl.ErrAddressBudget) {
		t.Fatalf("over budget error = %v, want ErrAddressBudget", err)
	}
	count, err := r.ReplaceAddresses("client-1", []string{"https://app.example/new"})
	if err != nil || count != 1 {
		t.Fatalf("ReplaceAddresses = %d/%v, want 1/nil", count, err)
	}
	if generation, ok := r.ClientGeneration("client-1"); !ok || generation != 3 {
		t.Fatalf("generation after replace = %d/%v, want 3/true", generation, ok)
	}
	addresses, err := r.Addresses("client-1")
	if err != nil || len(addresses) != 1 || addresses[0].Normalized != "https://app.example/new" {
		t.Fatalf("Addresses = %+v/%v, want the replaced address", addresses, err)
	}
}

func TestAuthorizeMatchesRegisteredAddress(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustAddress(t, r, "client-1", redirectCallback)
	code := mustAuthorize(t, r, "client-1", redirectCallback)
	if code.Code == "" || code.ClientID != "client-1" {
		t.Fatalf("code = %+v, want a code for client-1", code)
	}
	if code.AddressGeneration != 1 || code.IssuedStep != 0 {
		t.Fatalf("code binding = %+v, want generation 1 at step 0", code)
	}
	record, ok := r.Inspect(code.Code)
	if !ok || record.Used || record.ClientID != "client-1" || record.AddressGeneration != 1 {
		t.Fatalf("Inspect = %+v/%v, want an unused code bound to generation 1", record, ok)
	}
	if stats := r.Stats(); stats.Codes != 1 || stats.Redeemed != 0 {
		t.Fatalf("stats = %+v, want one issued code", stats)
	}
}

func TestAuthorizeRejectsUnregisteredAddress(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustAddress(t, r, "client-1", redirectCallback)
	rejected := []string{
		"https://app.example/cb/extra",
		"https://sub.app.example/cb",
		"https://app.example:8443/cb",
		"https://other.example/cb",
	}
	for _, raw := range rejected {
		if _, err := r.Authorize("client-1", raw); !errors.Is(err, impl.ErrAddressNotRegistered) {
			t.Fatalf("Authorize(%q) error = %v, want ErrAddressNotRegistered", raw, err)
		}
	}
	if _, err := r.Authorize("client-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank address error = %v, want ErrInvalidRequest", err)
	}
	if stats := r.Stats(); stats.Codes != 0 || stats.Rejected != 5 {
		t.Fatalf("stats after rejections = %+v, want no code and five rejections", stats)
	}
}

func TestRedeemSucceedsWithBoundAddress(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustAddress(t, r, "client-1", redirectCallback)
	code := mustAuthorize(t, r, "client-1", redirectCallback)
	grant := mustRedeem(t, r, "client-1", code.Code, redirectCallback)
	if grant.Code != code.Code || grant.ClientID != "client-1" || grant.Address != code.Address {
		t.Fatalf("grant = %+v, want the code and its bound address", grant)
	}
	if grant.AddressGeneration != 1 || grant.RedeemedStep != 0 {
		t.Fatalf("grant steps = %+v, want generation 1 at step 0", grant)
	}
	record, ok := r.Inspect(code.Code)
	if !ok || !record.Used || record.ConsumedStep != 0 {
		t.Fatalf("Inspect after redeem = %+v/%v, want a used code", record, ok)
	}
	if stats := r.Stats(); stats.Redeemed != 1 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want one redemption", stats)
	}
}

func TestRedeemRejectsSecondUse(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustAddress(t, r, "client-1", redirectCallback)
	code := mustAuthorize(t, r, "client-1", redirectCallback)
	mustRedeem(t, r, "client-1", code.Code, redirectCallback)
	if _, err := r.Redeem("client-1", code.Code, redirectCallback); !errors.Is(err, impl.ErrCodeConsumed) {
		t.Fatalf("second redeem error = %v, want ErrCodeConsumed", err)
	}
	if stats := r.Stats(); stats.Redeemed != 1 || stats.Rejected != 1 {
		t.Fatalf("stats after second use = %+v, want one redemption and one rejection", stats)
	}
}

func TestReplaceAddressesStalesIssuedCodes(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustAddress(t, r, "client-1", redirectCallback)
	code := mustAuthorize(t, r, "client-1", redirectCallback)
	if _, err := r.ReplaceAddresses("client-1", []string{"https://app.example/next"}); err != nil {
		t.Fatalf("ReplaceAddresses failed: %v", err)
	}
	if _, err := r.Redeem("client-1", code.Code, redirectCallback); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale code redeem error = %v, want ErrStaleGeneration", err)
	}
	record, ok := r.Inspect(code.Code)
	if !ok || !record.Used {
		t.Fatalf("Inspect after stale redeem = %+v/%v, want the code invalidated", record, ok)
	}
	next := mustAuthorize(t, r, "client-1", "https://app.example/next")
	if next.AddressGeneration != 2 {
		t.Fatalf("next code generation = %d, want 2", next.AddressGeneration)
	}
	mustRedeem(t, r, "client-1", next.Code, "https://app.example/next")
}

func TestRedeemRejectsUnknownCodeAndClientMismatch(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustClient(t, r, "client-2")
	mustAddress(t, r, "client-1", redirectCallback)
	if _, err := r.Redeem("client-1", "code-ghost", redirectCallback); !errors.Is(err, impl.ErrCodeNotFound) {
		t.Fatalf("unknown code error = %v, want ErrCodeNotFound", err)
	}
	code := mustAuthorize(t, r, "client-1", redirectCallback)
	if _, err := r.Redeem("client-2", code.Code, redirectCallback); !errors.Is(err, impl.ErrClientMismatch) {
		t.Fatalf("wrong client error = %v, want ErrClientMismatch", err)
	}
	record, ok := r.Inspect(code.Code)
	if !ok || record.Used {
		t.Fatalf("Inspect after client mismatch = %+v/%v, want the code still unused", record, ok)
	}
	mustRedeem(t, r, "client-1", code.Code, redirectCallback)
}

func TestCodeExpiryAfterSteps(t *testing.T) {
	r := newRedirects(4, 4)
	mustClient(t, r, "client-1")
	mustAddress(t, r, "client-1", redirectCallback)
	code := mustAuthorize(t, r, "client-1", redirectCallback)
	if err := r.SetStep(5); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	if _, err := r.Redeem("client-1", code.Code, redirectCallback); !errors.Is(err, impl.ErrCodeExpired) {
		t.Fatalf("expired code error = %v, want ErrCodeExpired", err)
	}
	record, ok := r.Inspect(code.Code)
	if !ok || !record.Used {
		t.Fatalf("Inspect after expiry = %+v/%v, want the code invalidated", record, ok)
	}
	if stats := r.Stats(); stats.Expired != 1 {
		t.Fatalf("expired counter = %d, want 1", stats.Expired)
	}
	persistent := newRedirects(4, 0)
	mustClient(t, persistent, "client-1")
	mustAddress(t, persistent, "client-1", redirectCallback)
	forever := mustAuthorize(t, persistent, "client-1", redirectCallback)
	if err := persistent.SetStep(100); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	mustRedeem(t, persistent, "client-1", forever.Code, redirectCallback)
}

func TestAddressesAndStats(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustAddress(t, r, "client-1", redirectCallback)
	mustAddress(t, r, "client-1", "https://app.example/second")
	addresses, err := r.Addresses("client-1")
	if err != nil || len(addresses) != 2 {
		t.Fatalf("Addresses = %+v/%v, want two records", addresses, err)
	}
	if addresses[0].Normalized != redirectCallback || addresses[1].Normalized != "https://app.example/second" {
		t.Fatalf("address order = %+v, want registration order", addresses)
	}
	stats := r.Stats()
	if stats.Clients != 1 || stats.Addresses != 2 || stats.Codes != 0 || stats.CurrentStep != 0 {
		t.Fatalf("stats = %+v, want one client and two addresses", stats)
	}
	if r.Config().MaxAddressesPerClient != 4 || r.Config().CodeTTLSteps != 10 {
		t.Fatalf("Config = %+v, want bound 4 and ttl 10", r.Config())
	}
	if _, err := r.Addresses("client-ghost"); !errors.Is(err, impl.ErrClientNotFound) {
		t.Fatalf("unknown client addresses error = %v, want ErrClientNotFound", err)
	}
}

func TestSnapshotRestorePreservesRegistry(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustClient(t, r, "client-2")
	mustAddress(t, r, "client-1", redirectCallback)
	used := mustAuthorize(t, r, "client-1", redirectCallback)
	mustRedeem(t, r, "client-1", used.Code, redirectCallback)
	pending := mustAuthorize(t, r, "client-1", redirectCallback)
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRedirects(4, 10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	record, ok := restored.Inspect(used.Code)
	if !ok || !record.Used {
		t.Fatalf("restored used code = %+v/%v, want it consumed", record, ok)
	}
	if generation, ok := restored.ClientGeneration("client-1"); !ok || generation != 1 {
		t.Fatalf("restored generation = %d/%v, want 1/true", generation, ok)
	}
	mustRedeem(t, restored, "client-1", pending.Code, redirectCallback)
	next := mustAuthorize(t, restored, "client-1", redirectCallback)
	if next.Code == used.Code || next.Code == pending.Code {
		t.Fatalf("new code %q reused an earlier sequence", next.Code)
	}
	if stats := restored.Stats(); stats.Clients != 2 || stats.Redeemed != 2 {
		t.Fatalf("restored stats = %+v, want two clients and two redemptions", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustAddress(t, r, "client-1", redirectCallback)
	code := mustAuthorize(t, r, "client-1", redirectCallback)
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("malformed restore error = %v, want ErrSnapshotInvalid", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("nil restore error = %v, want ErrSnapshotInvalid", err)
	}
	mustRedeem(t, r, "client-1", code.Code, redirectCallback)
	if stats := r.Stats(); stats.Clients != 1 || stats.Addresses != 1 || stats.Codes != 1 {
		t.Fatalf("stats after bad restore = %+v, want the original registry", stats)
	}
}

func TestConcurrentRedeemAllowsOne(t *testing.T) {
	r := newRedirects(4, 10)
	mustClient(t, r, "client-1")
	mustAddress(t, r, "client-1", redirectCallback)
	code := mustAuthorize(t, r, "client-1", redirectCallback)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.Redeem("client-1", code.Code, redirectCallback)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	success := 0
	consumed := 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrCodeConsumed):
			consumed++
		default:
			t.Fatalf("concurrent redeem error = %v, want nil or ErrCodeConsumed", err)
		}
	}
	if success != 1 || consumed != workers-1 {
		t.Fatalf("concurrent redeem finished with %d successes and %d consumed, want 1/%d", success, consumed, workers-1)
	}
	record, ok := r.Inspect(code.Code)
	if !ok || !record.Used {
		t.Fatalf("Inspect after concurrent redeem = %+v/%v, want one used code", record, ok)
	}
	if stats := r.Stats(); stats.Redeemed != 1 || stats.Rejected != workers-1 {
		t.Fatalf("stats = %+v, want one redemption and %d rejections", stats, workers-1)
	}
}
