package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch65-go-safety-net-07"
)

var budgetNow = time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)

const budgetProof = "proof-ok"

func newBudget(maxSources int) *impl.AmplificationBudget {
	b := impl.NewAmplificationBudget(impl.BudgetConfig{
		Multiplier:         3,
		VerifiedMultiplier: 10,
		Window:             time.Minute,
		MaxSources:         maxSources,
		VerificationToken:  budgetProof,
	})
	b.SetNow(budgetNow)
	return b
}

func submit(t *testing.T, b *impl.AmplificationBudget, source string, requestBytes int) impl.Quota {
	t.Helper()
	quota, err := b.SubmitRequest(impl.Request{
		ObservedSource: source,
		DeclaredSource: source,
		RequestBytes:   requestBytes,
		RequestedReply: requestBytes * 10,
	})
	if err != nil {
		t.Fatalf("SubmitRequest(%q, %d) failed: %v", source, requestBytes, err)
	}
	return quota
}

func TestSubmitRequestValidatesInput(t *testing.T) {
	b := newBudget(4)
	cases := []struct {
		name string
		req  impl.Request
	}{
		{"blank source", impl.Request{ObservedSource: " ", DeclaredSource: "198.51.100.1", RequestBytes: 100}},
		{"zero bytes", impl.Request{ObservedSource: "198.51.100.1", DeclaredSource: "198.51.100.1", RequestBytes: 0}},
		{"oversized request", impl.Request{ObservedSource: "198.51.100.1", DeclaredSource: "198.51.100.1", RequestBytes: 70000}},
	}
	for _, tc := range cases {
		if _, err := b.SubmitRequest(tc.req); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("%s error = %v, want ErrInvalidRequest", tc.name, err)
		}
	}
	if stats := b.Stats(); stats.Sources != 0 || stats.Requests != 0 {
		t.Fatalf("stats after rejected requests = %+v, want an empty budget", stats)
	}
}

func TestSubmitRequestAccumulatesPerSource(t *testing.T) {
	b := newBudget(4)
	first := submit(t, b, "198.51.100.1", 100)
	if first.Source != "198.51.100.1" || first.RequestBytes != 100 || first.AllowedTotal != 300 || first.Remaining != 300 {
		t.Fatalf("first quota = %+v, want 198.51.100.1/100/300/300", first)
	}
	if first.Verified {
		t.Fatal("fresh source is already verified")
	}
	second := submit(t, b, "198.51.100.1", 100)
	if second.RequestBytes != 200 || second.AllowedTotal != 600 || second.Remaining != 600 {
		t.Fatalf("second quota = %+v, want cumulative 200/600/600", second)
	}
	account, ok := b.SourceState("198.51.100.1")
	if !ok || account.RequestBytes != 200 || account.ReplyBytes != 0 || account.Verified {
		t.Fatalf("account = %+v/%v, want 200 request bytes and no replies", account, ok)
	}
	if !account.WindowStart.Equal(budgetNow) {
		t.Fatalf("window start = %v, want %v", account.WindowStart, budgetNow)
	}
	if stats := b.Stats(); stats.Sources != 1 || stats.Requests != 2 || stats.RequestBytes != 200 {
		t.Fatalf("stats = %+v, want one source and two requests", stats)
	}
}

func TestSourceBudgetLimit(t *testing.T) {
	b := newBudget(1)
	submit(t, b, "198.51.100.1", 50)
	if _, err := b.SubmitRequest(impl.Request{ObservedSource: "198.51.100.2", DeclaredSource: "198.51.100.2", RequestBytes: 50}); !errors.Is(err, impl.ErrSourceBudget) {
		t.Fatalf("second source error = %v, want ErrSourceBudget", err)
	}
	if stats := b.Stats(); stats.Sources != 1 {
		t.Fatalf("sources = %d, want 1", stats.Sources)
	}
	submit(t, b, "198.51.100.1", 50)
	if stats := b.Stats(); stats.Requests != 2 || stats.RequestBytes != 100 {
		t.Fatalf("stats after existing source = %+v, want two requests and 100 bytes", stats)
	}
}

func TestRespondTruncatesToAmplificationCap(t *testing.T) {
	b := newBudget(4)
	submit(t, b, "198.51.100.1", 100)
	plan, err := b.Respond("198.51.100.1", 1000)
	if err != nil {
		t.Fatalf("Respond failed: %v", err)
	}
	if plan.Source != "198.51.100.1" || plan.RequestedBytes != 1000 || plan.AllowedBytes != 300 {
		t.Fatalf("plan = %+v, want 1000 requested and 300 allowed", plan)
	}
	if !plan.Truncated {
		t.Fatal("oversized reply was not marked truncated")
	}
	if plan.RequiresVerification {
		t.Fatal("reply with positive remaining budget asked for verification")
	}
	if stats := b.Stats(); stats.TruncatedReplies != 1 {
		t.Fatalf("truncated replies = %d, want 1", stats.TruncatedReplies)
	}
}

func TestRespondConsumesRemainingBudget(t *testing.T) {
	b := newBudget(4)
	submit(t, b, "198.51.100.1", 100)
	first, err := b.Respond("198.51.100.1", 200)
	if err != nil {
		t.Fatalf("first Respond failed: %v", err)
	}
	if first.AllowedBytes != 200 || first.Truncated {
		t.Fatalf("first plan = %+v, want 200 bytes without truncation", first)
	}
	second, err := b.Respond("198.51.100.1", 200)
	if err != nil {
		t.Fatalf("second Respond failed: %v", err)
	}
	if second.AllowedBytes != 100 || !second.Truncated {
		t.Fatalf("second plan = %+v, want 100 bytes truncated", second)
	}
}

func TestRespondRequiresKnownSource(t *testing.T) {
	b := newBudget(4)
	if _, err := b.Respond("203.0.113.9", 100); !errors.Is(err, impl.ErrSourceUnknown) {
		t.Fatalf("unknown source reply error = %v, want ErrSourceUnknown", err)
	}
	submit(t, b, "198.51.100.1", 100)
	if _, err := b.Respond("198.51.100.1", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative reply error = %v, want ErrInvalidRequest", err)
	}
	if stats := b.Stats(); stats.RejectedReplies != 2 {
		t.Fatalf("rejected replies = %d, want 2", stats.RejectedReplies)
	}
}

func TestVerifySourceUsesVerifiedMultiplier(t *testing.T) {
	b := newBudget(4)
	submit(t, b, "198.51.100.1", 100)
	if err := b.VerifySource("198.51.100.1", "wrong-proof"); !errors.Is(err, impl.ErrInvalidVerification) {
		t.Fatalf("wrong proof error = %v, want ErrInvalidVerification", err)
	}
	if err := b.VerifySource("198.51.100.1", budgetProof); err != nil {
		t.Fatalf("VerifySource failed: %v", err)
	}
	account, ok := b.SourceState("198.51.100.1")
	if !ok || !account.Verified {
		t.Fatalf("account = %+v/%v, want verified", account, ok)
	}
	plan, err := b.Respond("198.51.100.1", 1000)
	if err != nil {
		t.Fatalf("verified Respond failed: %v", err)
	}
	if plan.AllowedBytes != 1000 || plan.Truncated {
		t.Fatalf("verified plan = %+v, want 1000 bytes without truncation", plan)
	}
	if stats := b.Stats(); stats.VerifiedSources != 1 {
		t.Fatalf("verified sources = %d, want 1", stats.VerifiedSources)
	}
}

func TestForgedVerificationStaysUnverified(t *testing.T) {
	b := newBudget(4)
	submit(t, b, "198.51.100.1", 100)
	if err := b.VerifySource("198.51.100.1", "forged-marker"); !errors.Is(err, impl.ErrInvalidVerification) {
		t.Fatalf("forged proof error = %v, want ErrInvalidVerification", err)
	}
	account, ok := b.SourceState("198.51.100.1")
	if !ok || account.Verified {
		t.Fatalf("account = %+v/%v, want still unverified", account, ok)
	}
	plan, err := b.Respond("198.51.100.1", 1000)
	if err != nil {
		t.Fatalf("Respond failed: %v", err)
	}
	if plan.AllowedBytes != 300 || !plan.Truncated {
		t.Fatalf("unverified plan = %+v, want the unverified cap of 300", plan)
	}
}

func TestReapWindowsDropsStaleAccounts(t *testing.T) {
	b := newBudget(4)
	submit(t, b, "198.51.100.1", 100)
	submit(t, b, "198.51.100.2", 100)
	b.SetNow(budgetNow.Add(2 * time.Minute))
	if removed := b.ReapWindows(); removed != 2 {
		t.Fatalf("reaped accounts = %d, want 2", removed)
	}
	if _, ok := b.SourceState("198.51.100.1"); ok {
		t.Fatal("expired source still has an account")
	}
	stats := b.Stats()
	if stats.Sources != 0 || stats.ReclaimedWindows != 2 {
		t.Fatalf("stats after reap = %+v, want no sources and two reclamations", stats)
	}
	fresh := submit(t, b, "198.51.100.1", 50)
	if fresh.RequestBytes != 50 || fresh.AllowedTotal != 150 || fresh.Remaining != 150 {
		t.Fatalf("fresh quota = %+v, want a new window of 50 request bytes", fresh)
	}
}

func TestCloseSourceRemovesAccount(t *testing.T) {
	b := newBudget(4)
	if err := b.CloseSource("203.0.113.9"); !errors.Is(err, impl.ErrSourceUnknown) {
		t.Fatalf("close unknown source error = %v, want ErrSourceUnknown", err)
	}
	submit(t, b, "198.51.100.1", 100)
	if err := b.CloseSource("198.51.100.1"); err != nil {
		t.Fatalf("CloseSource failed: %v", err)
	}
	if _, ok := b.SourceState("198.51.100.1"); ok {
		t.Fatal("closed source still has an account")
	}
	if stats := b.Stats(); stats.Sources != 0 {
		t.Fatalf("sources = %d, want 0", stats.Sources)
	}
	fresh := submit(t, b, "198.51.100.1", 40)
	if fresh.RequestBytes != 40 {
		t.Fatalf("reopened quota = %+v, want 40 request bytes", fresh)
	}
}

func TestConcurrentSubmitRequestIsAtomic(t *testing.T) {
	b := newBudget(4)
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.SubmitRequest(impl.Request{
				ObservedSource: "198.51.100.1",
				DeclaredSource: "198.51.100.1",
				RequestBytes:   10,
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent SubmitRequest error = %v, want nil", err)
		}
	}
	account, ok := b.SourceState("198.51.100.1")
	if !ok || account.RequestBytes != workers*10 {
		t.Fatalf("account = %+v/%v, want %d request bytes", account, ok, workers*10)
	}
	if stats := b.Stats(); stats.Requests != workers || stats.RequestBytes != workers*10 {
		t.Fatalf("stats = %+v, want %d requests", stats, workers)
	}
}

func TestSnapshotRestorePreservesAccounts(t *testing.T) {
	b := newBudget(4)
	submit(t, b, "198.51.100.1", 100)
	if err := b.VerifySource("198.51.100.1", budgetProof); err != nil {
		t.Fatalf("VerifySource failed: %v", err)
	}
	first, err := b.Respond("198.51.100.1", 150)
	if err != nil || first.AllowedBytes != 150 {
		t.Fatalf("first Respond = %+v/%v, want 150 bytes", first, err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBudget(4)
	restored.SetNow(budgetNow.Add(30 * time.Second))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != b.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), b.Config())
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	account, ok := restored.SourceState("198.51.100.1")
	if !ok || account.RequestBytes != 100 || account.ReplyBytes != 150 || !account.Verified {
		t.Fatalf("restored account = %+v/%v, want 100/150 and verified", account, ok)
	}
	if !account.WindowStart.Equal(budgetNow) {
		t.Fatalf("restored window start = %v, want %v", account.WindowStart, budgetNow)
	}
	next, err := restored.Respond("198.51.100.1", 500)
	if err != nil {
		t.Fatalf("Respond after restore failed: %v", err)
	}
	if next.AllowedBytes != 500 || next.Truncated {
		t.Fatalf("plan after restore = %+v, want 500 bytes from the remaining verified quota", next)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	b := newBudget(4)
	submit(t, b, "198.51.100.1", 100)
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	account, ok := b.SourceState("198.51.100.1")
	if !ok || account.RequestBytes != 100 {
		t.Fatalf("account after bad restore = %+v/%v, want 100 request bytes", account, ok)
	}
	next := submit(t, b, "198.51.100.1", 50)
	if next.RequestBytes != 150 {
		t.Fatalf("accumulated request bytes = %d, want 150", next.RequestBytes)
	}
}

func TestStatsTrackTruncationAndRejection(t *testing.T) {
	b := newBudget(4)
	submit(t, b, "198.51.100.1", 100)
	if _, err := b.Respond("198.51.100.1", 1000); err != nil {
		t.Fatalf("Respond failed: %v", err)
	}
	if _, err := b.Respond("203.0.113.9", 10); !errors.Is(err, impl.ErrSourceUnknown) {
		t.Fatalf("unknown source error = %v, want ErrSourceUnknown", err)
	}
	stats := b.Stats()
	if stats.Sources != 1 || stats.Requests != 1 || stats.RequestBytes != 100 {
		t.Fatalf("stats = %+v, want one source and one request of 100 bytes", stats)
	}
	if stats.TruncatedReplies != 1 || stats.RejectedReplies != 1 {
		t.Fatalf("reply counters = %+v, want one truncated and one rejected", stats)
	}
}

func TestConfigAndWindowStart(t *testing.T) {
	b := newBudget(8)
	cfg := b.Config()
	if cfg.Multiplier != 3 || cfg.VerifiedMultiplier != 10 || cfg.Window != time.Minute || cfg.MaxSources != 8 || cfg.VerificationToken != budgetProof {
		t.Fatalf("config = %+v, want the configured caps", cfg)
	}
	submit(t, b, "198.51.100.1", 100)
	account, ok := b.SourceState("198.51.100.1")
	if !ok || !account.WindowStart.Equal(budgetNow) {
		t.Fatalf("account = %+v/%v, want a window starting at %v", account, ok, budgetNow)
	}
	b.SetNow(budgetNow.Add(30 * time.Second))
	submit(t, b, "198.51.100.1", 10)
	account, ok = b.SourceState("198.51.100.1")
	if !ok || !account.WindowStart.Equal(budgetNow) {
		t.Fatalf("window start moved to %v, want it to stay at %v", account.WindowStart, budgetNow)
	}
}
