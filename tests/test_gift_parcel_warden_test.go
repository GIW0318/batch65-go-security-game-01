package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-other-02"
)

func newGiftWarden(cfg impl.GiftConfig) *impl.GiftParcelWarden {
	return impl.NewGiftParcelWarden(cfg)
}

func sendGift(t *testing.T, w *impl.GiftParcelWarden, sender, receiver, item string, quantity int) impl.Gift {
	t.Helper()
	g, err := w.Send(impl.SendRequest{SenderID: sender, ReceiverID: receiver, ItemID: item, Quantity: quantity})
	if err != nil {
		t.Fatalf("Send(%q -> %q, %q, %d) failed: %v", sender, receiver, item, quantity, err)
	}
	return g
}

func TestConfigValidation(t *testing.T) {
	cases := []impl.GiftConfig{
		{},
		{DailyBudget: 10, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 101, MaxAdvanceFrames: 50},
		{DailyBudget: 10, ClaimQuota: 3, WindowFrames: 0, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 50},
		{DailyBudget: 10, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 0, TaxRate: 0, MaxAdvanceFrames: 50},
		{DailyBudget: 10, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 0},
	}
	for _, cfg := range cases {
		w := newGiftWarden(cfg)
		_, err := w.Send(impl.SendRequest{SenderID: "s", ReceiverID: "r", ItemID: "flower", Quantity: 1})
		if !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("Send with %+v error = %v, want ErrInvalidConfig", cfg, err)
		}
	}
}

func TestSendCreatesNumberedGifts(t *testing.T) {
	cfg := impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 50}
	w := newGiftWarden(cfg)
	first := sendGift(t, w, "s", "r", "sword", 2)
	if first.GiftID != "g-1" || first.Seq != 1 {
		t.Fatalf("first gift = %+v, want g-1 with sequence 1", first)
	}
	if first.State != impl.GiftPending || first.SentFrame != 0 || first.Remaining != 10 {
		t.Fatalf("first gift = %+v, want pending at frame 0 with ten frames left", first)
	}
	if first.Quantity != 2 || first.Tax != 0 {
		t.Fatalf("first gift quantity/tax = %d/%d, want 2/0", first.Quantity, first.Tax)
	}
	second := sendGift(t, w, "s", "r", "shield", 1)
	if second.GiftID != "g-2" {
		t.Fatalf("second gift id = %q, want g-2", second.GiftID)
	}
	inbox := w.Inbox("r")
	if len(inbox) != 2 || inbox[0].GiftID != "g-1" || inbox[1].GiftID != "g-2" {
		t.Fatalf("inbox = %+v, want g-1 then g-2", inbox)
	}
	if got, ok := w.Gift(first.GiftID); !ok || got.GiftID != first.GiftID {
		t.Fatalf("Gift(%q) = %+v/%v", first.GiftID, got, ok)
	}
	if stats := w.Stats(); stats.Sent != 2 || stats.Pending != 2 {
		t.Fatalf("stats = %+v, want two pending gifts", stats)
	}
	if w.Now() != 0 {
		t.Fatalf("Now = %d, want 0", w.Now())
	}
}

func TestBudgetExhausted(t *testing.T) {
	cfg := impl.GiftConfig{DailyBudget: 10, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 20, MaxAdvanceFrames: 50}
	w := newGiftWarden(cfg)
	first := sendGift(t, w, "s", "r", "ring", 6)
	if first.Tax != 1 {
		t.Fatalf("tax = %d, want 1 for six units at twenty percent", first.Tax)
	}
	if _, err := w.Send(impl.SendRequest{SenderID: "s", ReceiverID: "r", ItemID: "ring", Quantity: 4}); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("over budget error = %v, want ErrBudgetExhausted", err)
	}
	if stats := w.Stats(); stats.Sent != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want only the first gift", stats)
	}
}

func TestBudgetResetsNextDay(t *testing.T) {
	cfg := impl.GiftConfig{DailyBudget: 10, ClaimQuota: 3, WindowFrames: 1000, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 200}
	w := newGiftWarden(cfg)
	sendGift(t, w, "s", "r", "cake", 10)
	if _, err := w.Send(impl.SendRequest{SenderID: "s", ReceiverID: "r", ItemID: "cake", Quantity: 1}); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("same day over budget error = %v, want ErrBudgetExhausted", err)
	}
	if err := w.AdvanceTo(100); err != nil {
		t.Fatalf("AdvanceTo(100) failed: %v", err)
	}
	sendGift(t, w, "s", "r", "cake", 1)
	if w.Now() != 100 {
		t.Fatalf("Now = %d, want 100", w.Now())
	}
}

func TestClaimHandsGiftToReceiver(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 50})
	g := sendGift(t, w, "s", "r", "sword", 1)
	claimed, err := w.Claim(g.GiftID)
	if err != nil {
		t.Fatalf("Claim failed: %v", err)
	}
	if claimed.State != impl.GiftClaimed || claimed.ClaimedFrame != 0 {
		t.Fatalf("claimed gift = %+v, want claimed at frame 0", claimed)
	}
	if len(w.Inbox("r")) != 0 {
		t.Fatal("a claimed gift is still listed in the receiver inbox")
	}
	if _, err := w.Claim("g-404"); !errors.Is(err, impl.ErrGiftNotFound) {
		t.Fatalf("unknown gift claim error = %v, want ErrGiftNotFound", err)
	}
	if _, ok := w.Gift("g-404"); ok {
		t.Fatal("Gift reported an unknown gift")
	}
}

func TestDuplicateClaimReturnsFirstResult(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 50})
	g := sendGift(t, w, "s", "r", "sword", 1)
	first, err := w.Claim(g.GiftID)
	if err != nil {
		t.Fatalf("first Claim failed: %v", err)
	}
	second, err := w.Claim(g.GiftID)
	if err != nil {
		t.Fatalf("second Claim failed: %v", err)
	}
	if second.State != impl.GiftClaimed || second.ClaimedFrame != first.ClaimedFrame {
		t.Fatalf("second claim = %+v, want the first settlement", second)
	}
	if stats := w.Stats(); stats.Claimed != 1 {
		t.Fatalf("claimed count = %d, want 1", stats.Claimed)
	}
}

func TestClaimQuotaRejectsSecondGift(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 20, ClaimQuota: 1, WindowFrames: 10, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 50})
	first := sendGift(t, w, "s", "r", "sword", 1)
	second := sendGift(t, w, "s", "r", "shield", 1)
	if _, err := w.Claim(first.GiftID); err != nil {
		t.Fatalf("first Claim failed: %v", err)
	}
	if _, err := w.Claim(second.GiftID); !errors.Is(err, impl.ErrClaimQuotaFull) {
		t.Fatalf("over quota claim error = %v, want ErrClaimQuotaFull", err)
	}
	if got, ok := w.Gift(second.GiftID); !ok || got.State != impl.GiftPending {
		t.Fatalf("second gift after rejected claim = %+v/%v, want pending", got, ok)
	}
}

func TestWindowExpiryReturnsGift(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 5, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 10})
	g := sendGift(t, w, "s", "r", "sword", 1)
	if err := w.AdvanceTo(4); err != nil {
		t.Fatalf("AdvanceTo(4) failed: %v", err)
	}
	mid, ok := w.Gift(g.GiftID)
	if !ok || mid.State != impl.GiftPending || mid.Remaining != 1 {
		t.Fatalf("gift at frame 4 = %+v/%v, want pending with one frame left", mid, ok)
	}
	if err := w.AdvanceTo(5); err != nil {
		t.Fatalf("AdvanceTo(5) failed: %v", err)
	}
	expired, ok := w.Gift(g.GiftID)
	if !ok || expired.State != impl.GiftReturned || expired.ReturnedFrame != 5 {
		t.Fatalf("gift at frame 5 = %+v/%v, want returned at 5", expired, ok)
	}
	if len(w.Inbox("r")) != 0 {
		t.Fatal("an expired gift is still listed in the receiver inbox")
	}
}

func TestWithdrawOnlyBySender(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 50})
	g := sendGift(t, w, "s", "r", "sword", 1)
	withdrawn, err := w.Withdraw(g.GiftID, "s")
	if err != nil {
		t.Fatalf("Withdraw failed: %v", err)
	}
	if withdrawn.State != impl.GiftReturned || withdrawn.ReturnedFrame != 0 {
		t.Fatalf("withdrawn gift = %+v, want returned at frame 0", withdrawn)
	}
	again, err := w.Withdraw(g.GiftID, "s")
	if err != nil || again.State != impl.GiftReturned {
		t.Fatalf("repeated withdraw = %+v/%v, want the returned gift", again, err)
	}
	second := sendGift(t, w, "s", "r", "shield", 1)
	if _, err := w.Withdraw(second.GiftID, "intruder"); !errors.Is(err, impl.ErrNotSender) {
		t.Fatalf("third party withdraw error = %v, want ErrNotSender", err)
	}
	if got, ok := w.Gift(second.GiftID); !ok || got.State != impl.GiftPending {
		t.Fatalf("gift after rejected withdraw = %+v/%v, want pending", got, ok)
	}
	if _, err := w.Withdraw("g-404", "s"); !errors.Is(err, impl.ErrGiftNotFound) {
		t.Fatalf("unknown gift withdraw error = %v, want ErrGiftNotFound", err)
	}
}

func TestFrameOrderAndAdvanceLimit(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 100, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 10})
	if err := w.AdvanceTo(0); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backwards advance error = %v, want ErrFrameOrder", err)
	}
	if err := w.AdvanceTo(11); !errors.Is(err, impl.ErrAdvanceLimit) {
		t.Fatalf("oversized advance error = %v, want ErrAdvanceLimit", err)
	}
	if err := w.AdvanceTo(10); err != nil {
		t.Fatalf("AdvanceTo(10) failed: %v", err)
	}
	if err := w.AdvanceTo(9); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backwards advance error = %v, want ErrFrameOrder", err)
	}
}

func TestInboxOrdersByFrameThenSequence(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 100, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 50})
	sendGift(t, w, "s1", "r", "a", 1)
	sendGift(t, w, "s2", "r", "b", 1)
	if err := w.AdvanceTo(1); err != nil {
		t.Fatalf("AdvanceTo(1) failed: %v", err)
	}
	sendGift(t, w, "s3", "r", "c", 1)
	inbox := w.Inbox("r")
	if len(inbox) != 3 {
		t.Fatalf("inbox size = %d, want 3", len(inbox))
	}
	want := []string{"g-1", "g-2", "g-3"}
	for i, id := range want {
		if inbox[i].GiftID != id {
			t.Fatalf("inbox[%d] = %q, want %q", i, inbox[i].GiftID, id)
		}
	}
}

func TestSnapshotRestoresWindowAndCounter(t *testing.T) {
	cfg := impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 20}
	w := newGiftWarden(cfg)
	first := sendGift(t, w, "s", "r", "a", 1)
	second := sendGift(t, w, "s", "r", "b", 1)
	if err := w.AdvanceTo(3); err != nil {
		t.Fatalf("AdvanceTo(3) failed: %v", err)
	}
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGiftWarden(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != cfg {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), cfg)
	}
	if restored.Now() != 3 {
		t.Fatalf("restored Now = %d, want 3", restored.Now())
	}
	mid, ok := restored.Gift(first.GiftID)
	if !ok || mid.Remaining != 7 || mid.State != impl.GiftPending {
		t.Fatalf("restored first gift = %+v/%v, want pending with seven frames left", mid, ok)
	}
	if len(restored.Inbox("r")) != 2 {
		t.Fatalf("restored inbox size = %d, want 2", len(restored.Inbox("r")))
	}
	third := sendGift(t, restored, "s", "r", "c", 1)
	if third.GiftID != "g-3" {
		t.Fatalf("gift id after restore = %q, want g-3", third.GiftID)
	}
	if err := restored.AdvanceTo(10); err != nil {
		t.Fatalf("AdvanceTo(10) failed: %v", err)
	}
	for _, id := range []string{first.GiftID, second.GiftID} {
		g, ok := restored.Gift(id)
		if !ok || g.State != impl.GiftReturned || g.ReturnedFrame != 10 {
			t.Fatalf("gift %q = %+v/%v, want returned at 10", id, g, ok)
		}
	}
	if got, ok := restored.Gift(third.GiftID); !ok || got.State != impl.GiftPending || got.Remaining != 3 {
		t.Fatalf("third gift = %+v/%v, want pending with three frames left", got, ok)
	}
	stats := restored.Stats()
	if stats.Sent != 3 || stats.Returned != 2 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want 3 sent, 2 returned, 1 pending", stats)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 50})
	g := sendGift(t, w, "s", "r", "sword", 1)
	before := w.Stats()
	if err := w.Restore([]byte("broken-payload")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := w.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if got, ok := w.Gift(g.GiftID); !ok || got.State != impl.GiftPending {
		t.Fatalf("gift after bad restore = %+v/%v, want pending", got, ok)
	}
}

func TestStatsAfterMixedSettlements(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 20, ClaimQuota: 3, WindowFrames: 10, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 20})
	first := sendGift(t, w, "s", "r", "a", 1)
	sendGift(t, w, "s", "r", "b", 1)
	if _, err := w.Claim(first.GiftID); err != nil {
		t.Fatalf("Claim failed: %v", err)
	}
	if err := w.AdvanceTo(10); err != nil {
		t.Fatalf("AdvanceTo(10) failed: %v", err)
	}
	sendGift(t, w, "s", "r", "c", 1)
	stats := w.Stats()
	if stats.Sent != 3 || stats.Claimed != 1 || stats.Returned != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want 3 sent, 1 claimed, 1 returned, 1 pending", stats)
	}
}

func TestConcurrentSendsRespectBudget(t *testing.T) {
	w := newGiftWarden(impl.GiftConfig{DailyBudget: 10, ClaimQuota: 100, WindowFrames: 100, FramesPerDay: 100, TaxRate: 0, MaxAdvanceFrames: 50})
	const workers = 20
	var wg sync.WaitGroup
	okCount := make(chan struct{}, workers)
	budgetErrs := make(chan struct{}, workers)
	otherErrs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.Send(impl.SendRequest{SenderID: "s", ReceiverID: "r", ItemID: "token", Quantity: 1})
			switch {
			case err == nil:
				okCount <- struct{}{}
			case errors.Is(err, impl.ErrBudgetExhausted):
				budgetErrs <- struct{}{}
			default:
				otherErrs <- err
			}
		}()
	}
	wg.Wait()
	close(okCount)
	close(budgetErrs)
	close(otherErrs)
	for err := range otherErrs {
		t.Fatalf("unexpected send error = %v", err)
	}
	if got := len(okCount); got != 10 {
		t.Fatalf("successful sends = %d, want 10", got)
	}
	if got := len(budgetErrs); got != 10 {
		t.Fatalf("budget rejections = %d, want 10", got)
	}
	stats := w.Stats()
	if stats.Sent != 10 || stats.Pending != 10 {
		t.Fatalf("stats = %+v, want 10 sent and 10 pending", stats)
	}
}
