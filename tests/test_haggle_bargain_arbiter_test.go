package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-16"
)

func newHaggleArbiter() *impl.HaggleBargainArbiter {
	return impl.NewHaggleBargainArbiter(impl.HaggleConfig{BaseStep: 10, MinStep: 3, StepDecay: 2})
}

func mustOpenSession(t *testing.T, a *impl.HaggleBargainArbiter, sessionID string, spec impl.HaggleSpec) {
	t.Helper()
	if err := a.OpenSession(sessionID, spec); err != nil {
		t.Fatalf("OpenSession(%q) failed: %v", sessionID, err)
	}
}

func mustSubmitOffer(t *testing.T, a *impl.HaggleBargainArbiter, sessionID string, seq, offer int) {
	t.Helper()
	if _, err := a.SubmitOffer(sessionID, seq, offer); err != nil {
		t.Fatalf("SubmitOffer(%q, %d, %d) failed: %v", sessionID, seq, offer, err)
	}
}

func mustSettleRound(t *testing.T, a *impl.HaggleBargainArbiter, sessionID string) impl.RoundVerdict {
	t.Helper()
	verdict, err := a.SettleRound(sessionID)
	if err != nil {
		t.Fatalf("SettleRound(%q) failed: %v", sessionID, err)
	}
	return verdict
}

func TestOpenSessionValidatesLadderAndBudgets(t *testing.T) {
	a := newHaggleArbiter()
	spec := impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5}
	if err := a.OpenSession(" ", spec); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	badFloor := spec
	badFloor.FloorPrice = 120
	if err := a.OpenSession("s1", badFloor); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("floor above ask error = %v, want ErrInvalidConfig", err)
	}
	badRounds := spec
	badRounds.MaxRounds = 0
	if err := a.OpenSession("s1", badRounds); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero round budget error = %v, want ErrInvalidConfig", err)
	}
	badPatience := spec
	badPatience.Patience = 0
	if err := a.OpenSession("s1", badPatience); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero patience error = %v, want ErrInvalidConfig", err)
	}
	mustOpenSession(t, a, "s1", spec)
	if err := a.OpenSession("s1", spec); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
}

func TestSubmitOfferValidatesSessionAndInput(t *testing.T) {
	a := newHaggleArbiter()
	if _, err := a.SubmitOffer("ghost", 1, 90); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session error = %v, want ErrSessionNotFound", err)
	}
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	if _, err := a.SubmitOffer("s1", 0, 90); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero sequence error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.SubmitOffer("s1", 1, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero offer error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.SubmitOffer("s1", -3, 90); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative sequence error = %v, want ErrInvalidRequest", err)
	}
}

func TestOfferAtAskWritesOrderAtAsk(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	mustSubmitOffer(t, a, "s1", 1, 100)
	verdict := mustSettleRound(t, a, "s1")
	if !verdict.Dealt || verdict.DealPrice != 100 || verdict.Ask != 100 || verdict.Round != 1 {
		t.Fatalf("verdict = %+v, want a deal at the 100 ask in round 1", verdict)
	}
	order, ok := a.Deal("s1")
	if !ok || order.OrderID != "s1#1" || order.Price != 100 || order.Round != 1 {
		t.Fatalf("order = %+v/%v, want s1#1 at 100 in round 1", order, ok)
	}
}

func TestOfferAboveAskStillDealsAtAsk(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	mustSubmitOffer(t, a, "s1", 1, 140)
	verdict := mustSettleRound(t, a, "s1")
	if !verdict.Dealt || verdict.DealPrice != 100 {
		t.Fatalf("verdict = %+v, want a deal at 100 rather than the 140 offer", verdict)
	}
	order, ok := a.Deal("s1")
	if !ok || order.Price != 100 {
		t.Fatalf("order = %+v/%v, want price 100", order, ok)
	}
}

func TestConcessionStepsShrinkEveryRound(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 50, MaxRounds: 10, Patience: 10})
	offers := []int{90, 80, 70, 70, 70}
	for i, offer := range offers {
		mustSubmitOffer(t, a, "s1", i+1, offer)
		if verdict := mustSettleRound(t, a, "s1"); verdict.Dealt || verdict.Closed {
			t.Fatalf("round %d verdict = %+v, want an open negotiation", i+1, verdict)
		}
	}
	ladder, ok := a.Ladder("s1")
	if !ok {
		t.Fatal("Ladder reported a missing session")
	}
	want := []int{100, 90, 82, 76, 72, 69}
	if len(ladder) != len(want) {
		t.Fatalf("ladder = %v, want %v", ladder, want)
	}
	for i := range want {
		if ladder[i] != want[i] {
			t.Fatalf("ladder = %v, want %v", ladder, want)
		}
	}
	if patience, ok := a.Patience("s1"); !ok || patience != 5 {
		t.Fatalf("patience = %d/%v, want 5", patience, ok)
	}
}

func TestConcessionNeverDropsBelowFloor(t *testing.T) {
	a := impl.NewHaggleBargainArbiter(impl.HaggleConfig{BaseStep: 25, MinStep: 1, StepDecay: 0})
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 65, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	mustSubmitOffer(t, a, "s1", 1, 64)
	verdict := mustSettleRound(t, a, "s1")
	if verdict.Dealt || verdict.Ask != 60 {
		t.Fatalf("verdict = %+v, want the ask clamped to the 60 floor", verdict)
	}
	ladder, ok := a.Ladder("s1")
	if !ok || len(ladder) != 2 || ladder[1] != 60 {
		t.Fatalf("ladder = %v/%v, want a floor-clamped second rung", ladder, ok)
	}
	mustSubmitOffer(t, a, "s1", 2, 60)
	if deal := mustSettleRound(t, a, "s1"); !deal.Dealt || deal.DealPrice != 60 {
		t.Fatalf("floor deal = %+v, want a deal at 60", deal)
	}
}

func TestRoundBudgetClosesSessionWithoutOrder(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 50, MaxRounds: 2, Patience: 5})
	mustSubmitOffer(t, a, "s1", 1, 90)
	mustSettleRound(t, a, "s1")
	mustSubmitOffer(t, a, "s1", 2, 80)
	verdict := mustSettleRound(t, a, "s1")
	if verdict.Dealt || !verdict.Closed {
		t.Fatalf("verdict = %+v, want the round budget to close the session", verdict)
	}
	if order, ok := a.Deal("s1"); ok {
		t.Fatalf("closed session produced order %+v", order)
	}
	state, ok := a.Session("s1")
	if !ok || !state.Closed || state.Rounds != 2 {
		t.Fatalf("state = %+v/%v, want a closed session after two rounds", state, ok)
	}
}

func TestSettleWithoutPendingOfferFails(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	if _, err := a.SettleRound("s1"); !errors.Is(err, impl.ErrNoPendingOffer) {
		t.Fatalf("empty settle error = %v, want ErrNoPendingOffer", err)
	}
	if stats := a.Stats(); stats.SettledRounds != 0 {
		t.Fatalf("settled rounds after rejected settle = %d, want 0", stats.SettledRounds)
	}
	mustSubmitOffer(t, a, "s1", 1, 100)
	if verdict := mustSettleRound(t, a, "s1"); !verdict.Dealt || verdict.Round != 1 {
		t.Fatalf("verdict = %+v, want a first-round deal", verdict)
	}
}

func TestHigherSequenceReplacesPendingOffer(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	mustSubmitOffer(t, a, "s1", 1, 90)
	mustSubmitOffer(t, a, "s1", 3, 100)
	verdict := mustSettleRound(t, a, "s1")
	if verdict.Offer != 100 || !verdict.Dealt || verdict.DealPrice != 100 {
		t.Fatalf("verdict = %+v, want the sequence-3 offer of 100 to settle", verdict)
	}
}

func TestLowerSequenceIsRejectedAsStale(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	mustSubmitOffer(t, a, "s1", 5, 90)
	if _, err := a.SubmitOffer("s1", 4, 100); !errors.Is(err, impl.ErrStaleOffer) {
		t.Fatalf("lower sequence error = %v, want ErrStaleOffer", err)
	}
	if _, err := a.SubmitOffer("s1", 5, 100); !errors.Is(err, impl.ErrStaleOffer) {
		t.Fatalf("equal sequence error = %v, want ErrStaleOffer", err)
	}
	verdict := mustSettleRound(t, a, "s1")
	if verdict.Offer != 90 || verdict.Ask != 90 || verdict.Dealt {
		t.Fatalf("verdict = %+v, want the sequence-5 offer of 90 to settle", verdict)
	}
}

func TestAccessorsReportCurrentNegotiation(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	if ask, ok := a.Ask("s1"); !ok || ask != 100 {
		t.Fatalf("initial ask = %d/%v, want 100", ask, ok)
	}
	mustSubmitOffer(t, a, "s1", 1, 85)
	mustSettleRound(t, a, "s1")
	if ask, ok := a.Ask("s1"); !ok || ask != 90 {
		t.Fatalf("ask after concession = %d/%v, want 90", ask, ok)
	}
	if patience, ok := a.Patience("s1"); !ok || patience != 4 {
		t.Fatalf("patience = %d/%v, want 4", patience, ok)
	}
	state, ok := a.Session("s1")
	if !ok || state.Rounds != 1 || state.Patience != 4 || state.PendingOffer != 0 {
		t.Fatalf("state = %+v/%v, want one settled round and no pending offer", state, ok)
	}
	if _, ok := a.Deal("s1"); ok {
		t.Fatal("open negotiation reported a deal order")
	}
}

func TestStatsTrackSessionsAndRounds(t *testing.T) {
	a := newHaggleArbiter()
	spec := impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5}
	mustOpenSession(t, a, "s1", spec)
	mustOpenSession(t, a, "s2", spec)
	mustSubmitOffer(t, a, "s1", 1, 100)
	mustSettleRound(t, a, "s1")
	stats := a.Stats()
	if stats.Sessions != 2 || stats.DealtSessions != 1 || stats.OpenSessions != 1 || stats.ClosedSessions != 0 {
		t.Fatalf("stats = %+v, want two sessions with one dealt and one open", stats)
	}
	if stats.SettledRounds != 1 {
		t.Fatalf("stats = %+v, want one settled round", stats)
	}
}

func TestSnapshotRestoreMidSession(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	mustSubmitOffer(t, a, "s1", 1, 90)
	mustSettleRound(t, a, "s1")
	mustSubmitOffer(t, a, "s1", 2, 85)
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewHaggleBargainArbiter(impl.HaggleConfig{BaseStep: 1, MinStep: 1, StepDecay: 0})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	if ask, ok := restored.Ask("s1"); !ok || ask != 90 {
		t.Fatalf("restored ask = %d/%v, want 90", ask, ok)
	}
	if patience, ok := restored.Patience("s1"); !ok || patience != 4 {
		t.Fatalf("restored patience = %d/%v, want 4", patience, ok)
	}
	state, ok := restored.Session("s1")
	if !ok || state.PendingOffer != 85 {
		t.Fatalf("restored state = %+v/%v, want pending offer 85", state, ok)
	}
	verdict := mustSettleRound(t, restored, "s1")
	if verdict.Offer != 85 || verdict.Ask != 82 || verdict.Round != 2 {
		t.Fatalf("verdict after restore = %+v, want offer 85 and ask 82 in round 2", verdict)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore([]byte("not-a-haggle-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if ask, ok := a.Ask("s1"); !ok || ask != 100 {
		t.Fatalf("ask after bad restore = %d/%v, want 100", ask, ok)
	}
}

func TestConcurrentSettleYieldsSingleOrder(t *testing.T) {
	a := newHaggleArbiter()
	mustOpenSession(t, a, "s1", impl.HaggleSpec{InitialPrice: 100, FloorPrice: 60, MaxRounds: 5, Patience: 5})
	mustSubmitOffer(t, a, "s1", 1, 100)
	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	deals := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			verdict, err := a.SettleRound("s1")
			if err == nil && verdict.Dealt {
				mu.Lock()
				deals++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if deals != 1 {
		t.Fatalf("deals = %d, want exactly one settled deal", deals)
	}
	order, ok := a.Deal("s1")
	if !ok || order.Price != 100 {
		t.Fatalf("order = %+v/%v, want the single 100 deal", order, ok)
	}
	if stats := a.Stats(); stats.SettledRounds != 1 {
		t.Fatalf("settled rounds = %d, want 1", stats.SettledRounds)
	}
}
