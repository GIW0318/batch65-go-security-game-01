package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Errors reported while sending, claiming, withdrawing and returning gifts.
var (
	ErrInvalidConfig   = errors.New("invalid gift config")
	ErrInvalidGift     = errors.New("invalid gift request")
	ErrBudgetExhausted = errors.New("daily gift budget exhausted")
	ErrClaimQuotaFull  = errors.New("receiver claim quota full")
	ErrGiftNotFound    = errors.New("gift not found")
	ErrGiftReturned    = errors.New("gift already returned")
	ErrGiftClaimed     = errors.New("gift already claimed")
	ErrNotSender       = errors.New("actor is not the sender")
	ErrFrameOrder      = errors.New("frame order violated")
	ErrAdvanceLimit    = errors.New("advance exceeds the frame limit")
	ErrBadSnapshot     = errors.New("malformed gift snapshot")
)

// GiftState is the settlement position of one gift instance.
type GiftState string

// Gift states.
const (
	GiftPending  GiftState = "pending"
	GiftClaimed  GiftState = "claimed"
	GiftReturned GiftState = "returned"
)

// GiftConfig holds the hard bounds of one warden.
type GiftConfig struct {
	DailyBudget      int
	ClaimQuota       int
	WindowFrames     int64
	FramesPerDay     int64
	TaxRate          int
	MaxAdvanceFrames int64
}

// SendRequest asks for one gift instance.
type SendRequest struct {
	SenderID   string
	ReceiverID string
	ItemID     string
	Quantity   int
}

// Gift is one immutable-after-send gift instance with its claim window.
type Gift struct {
	GiftID        string
	Seq           int
	SenderID      string
	ReceiverID    string
	ItemID        string
	Quantity      int
	Tax           int
	SentFrame     int64
	Remaining     int64
	State         GiftState
	ClaimedFrame  int64
	ReturnedFrame int64
}

// GiftStats reports how many gifts were sent and where they settled.
type GiftStats struct {
	Sent     int
	Pending  int
	Claimed  int
	Returned int
}

// GiftParcelWarden owns the frame clock, the daily budgets, the receiver claim
// counters, the gift instances and the id counter.
type GiftParcelWarden struct {
	cfg GiftConfig
	mu  sync.Mutex

	frame     int64
	nextSeq   int
	gifts     map[string]*Gift
	giftOrder []string
	spent     map[string]map[int64]int
	claims    map[string]map[int64]int
}

// NewGiftParcelWarden builds an empty warden with the given bounds.
func NewGiftParcelWarden(cfg GiftConfig) *GiftParcelWarden {
	return &GiftParcelWarden{
		cfg:    cfg,
		gifts:  make(map[string]*Gift),
		spent:  make(map[string]map[int64]int),
		claims: make(map[string]map[int64]int),
	}
}

// Config returns the limits the warden was built with.
func (w *GiftParcelWarden) Config() GiftConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cfg
}

// Now returns the frame the warden currently stands on.
func (w *GiftParcelWarden) Now() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frame
}

func (w *GiftParcelWarden) validateConfig() error {
	if w.cfg.DailyBudget <= 0 ||
		w.cfg.ClaimQuota <= 0 ||
		w.cfg.WindowFrames <= 0 ||
		w.cfg.FramesPerDay <= 0 ||
		w.cfg.MaxAdvanceFrames <= 0 ||
		w.cfg.TaxRate < 0 || w.cfg.TaxRate > 100 {
		return ErrInvalidConfig
	}
	return nil
}

func (w *GiftParcelWarden) dayOf(frame int64) int64 {
	return frame / w.cfg.FramesPerDay
}

func (w *GiftParcelWarden) senderSpent(senderID string, day int64) int {
	if days, ok := w.spent[senderID]; ok {
		return days[day]
	}
	return 0
}

func (w *GiftParcelWarden) addSenderSpent(senderID string, day int64, delta int) {
	days, ok := w.spent[senderID]
	if !ok {
		days = make(map[int64]int)
		w.spent[senderID] = days
	}
	days[day] += delta
}

func (w *GiftParcelWarden) receiverClaimed(receiverID string, day int64) int {
	if days, ok := w.claims[receiverID]; ok {
		return days[day]
	}
	return 0
}

func (w *GiftParcelWarden) addReceiverClaimed(receiverID string, day int64, delta int) {
	days, ok := w.claims[receiverID]
	if !ok {
		days = make(map[int64]int)
		w.claims[receiverID] = days
	}
	days[day] += delta
}

// settleReturn moves a pending gift back to its sender. The quantity is
// refunded to the budget of the day the gift was sent on; the tax is kept.
func (w *GiftParcelWarden) settleReturn(gift *Gift, atFrame int64) {
	gift.State = GiftReturned
	gift.ReturnedFrame = atFrame
	gift.Remaining = 0
	w.addSenderSpent(gift.SenderID, w.dayOf(gift.SentFrame), -gift.Quantity)
}

// AdvanceTo settles every frame up to the given one and moves the clock.
func (w *GiftParcelWarden) AdvanceTo(frame int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.validateConfig(); err != nil {
		return err
	}
	if frame <= w.frame {
		return ErrFrameOrder
	}
	if frame-w.frame > w.cfg.MaxAdvanceFrames {
		return ErrAdvanceLimit
	}
	for w.frame < frame {
		next := w.frame + 1
		day := w.dayOf(next)
		for _, giftID := range w.giftOrder {
			gift := w.gifts[giftID]
			if gift.State != GiftPending {
				continue
			}
			// A frame only counts down while the receiver still has claim
			// quota on that day; the window freezes while the quota is full.
			if w.receiverClaimed(gift.ReceiverID, day) >= w.cfg.ClaimQuota {
				continue
			}
			gift.Remaining--
			if gift.Remaining == 0 {
				w.settleReturn(gift, next)
			}
		}
		w.frame = next
	}
	return nil
}

// Send charges the sender daily budget and creates one gift instance.
func (w *GiftParcelWarden) Send(req SendRequest) (Gift, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.validateConfig(); err != nil {
		return Gift{}, err
	}
	if req.SenderID == "" || req.ReceiverID == "" || req.ItemID == "" || req.Quantity <= 0 {
		return Gift{}, ErrInvalidGift
	}
	if req.SenderID == req.ReceiverID {
		return Gift{}, ErrInvalidGift
	}
	day := w.dayOf(w.frame)
	tax := req.Quantity * w.cfg.TaxRate / 100
	charge := req.Quantity + tax
	if w.senderSpent(req.SenderID, day)+charge > w.cfg.DailyBudget {
		return Gift{}, ErrBudgetExhausted
	}

	// The budget charge and the gift creation happen in the same critical
	// section so concurrent sends can never overdraw the daily budget.
	w.addSenderSpent(req.SenderID, day, charge)
	w.nextSeq++
	gift := &Gift{
		GiftID:     fmt.Sprintf("g-%d", w.nextSeq),
		Seq:        w.nextSeq,
		SenderID:   req.SenderID,
		ReceiverID: req.ReceiverID,
		ItemID:     req.ItemID,
		Quantity:   req.Quantity,
		Tax:        tax,
		SentFrame:  w.frame,
		Remaining:  w.cfg.WindowFrames,
		State:      GiftPending,
	}
	w.gifts[gift.GiftID] = gift
	w.giftOrder = append(w.giftOrder, gift.GiftID)
	return *gift, nil
}

// Claim hands one pending gift to its receiver. A repeated claim returns the
// first settlement without counting twice.
func (w *GiftParcelWarden) Claim(giftID string) (Gift, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.validateConfig(); err != nil {
		return Gift{}, err
	}
	gift, ok := w.gifts[giftID]
	if !ok {
		return Gift{}, ErrGiftNotFound
	}
	switch gift.State {
	case GiftReturned:
		return Gift{}, ErrGiftReturned
	case GiftClaimed:
		return *gift, nil
	}
	day := w.dayOf(w.frame)
	if w.receiverClaimed(gift.ReceiverID, day) >= w.cfg.ClaimQuota {
		return Gift{}, ErrClaimQuotaFull
	}
	gift.State = GiftClaimed
	gift.ClaimedFrame = w.frame
	gift.Remaining = 0
	w.addReceiverClaimed(gift.ReceiverID, day, 1)
	return *gift, nil
}

// Withdraw returns one pending gift to its sender.
func (w *GiftParcelWarden) Withdraw(giftID, senderID string) (Gift, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.validateConfig(); err != nil {
		return Gift{}, err
	}
	gift, ok := w.gifts[giftID]
	if !ok {
		return Gift{}, ErrGiftNotFound
	}
	if gift.SenderID != senderID {
		return Gift{}, ErrNotSender
	}
	switch gift.State {
	case GiftReturned:
		return *gift, nil
	case GiftClaimed:
		return *gift, nil
	}
	w.settleReturn(gift, w.frame)
	return *gift, nil
}

// Gift returns one gift by id.
func (w *GiftParcelWarden) Gift(giftID string) (Gift, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	gift, ok := w.gifts[giftID]
	if !ok {
		return Gift{}, false
	}
	return *gift, true
}

// Inbox lists the pending gifts of one receiver ordered by send frame and
// send sequence.
func (w *GiftParcelWarden) Inbox(receiverID string) []Gift {
	w.mu.Lock()
	defer w.mu.Unlock()
	inbox := make([]Gift, 0)
	for _, giftID := range w.giftOrder {
		gift := w.gifts[giftID]
		if gift.ReceiverID == receiverID && gift.State == GiftPending {
			inbox = append(inbox, *gift)
		}
	}
	sort.SliceStable(inbox, func(i, j int) bool {
		if inbox[i].SentFrame != inbox[j].SentFrame {
			return inbox[i].SentFrame < inbox[j].SentFrame
		}
		return inbox[i].Seq < inbox[j].Seq
	})
	return inbox
}

// Stats reports sent, pending, claimed and returned gift counts.
func (w *GiftParcelWarden) Stats() GiftStats {
	w.mu.Lock()
	defer w.mu.Unlock()
	stats := GiftStats{Sent: len(w.giftOrder)}
	for _, giftID := range w.giftOrder {
		switch w.gifts[giftID].State {
		case GiftPending:
			stats.Pending++
		case GiftClaimed:
			stats.Claimed++
		case GiftReturned:
			stats.Returned++
		}
	}
	return stats
}

// wardenSnapshot is the on-wire representation of the whole warden state.
type wardenSnapshot struct {
	Frame   int64                    `json:"frame"`
	NextSeq int                      `json:"next_seq"`
	Gifts   []Gift                   `json:"gifts"`
	Spent   map[string]map[int64]int `json:"spent"`
	Claims  map[string]map[int64]int `json:"claims"`
}

// Snapshot exports the frame clock, budget counters, claim counters, gifts and
// the id counter.
func (w *GiftParcelWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.validateConfig(); err != nil {
		return nil, err
	}
	snap := wardenSnapshot{
		Frame:   w.frame,
		NextSeq: w.nextSeq,
		Gifts:   make([]Gift, 0, len(w.giftOrder)),
		Spent:   w.spent,
		Claims:  w.claims,
	}
	for _, giftID := range w.giftOrder {
		snap.Gifts = append(snap.Gifts, *w.gifts[giftID])
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole warden state from a snapshot.
func (w *GiftParcelWarden) Restore(data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap wardenSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Frame < 0 || snap.NextSeq < 0 {
		return ErrBadSnapshot
	}

	gifts := make(map[string]*Gift, len(snap.Gifts))
	order := make([]string, 0, len(snap.Gifts))
	seenIDs := make(map[string]struct{}, len(snap.Gifts))
	seenSeq := make(map[int]struct{}, len(snap.Gifts))
	for i := range snap.Gifts {
		gift := snap.Gifts[i]
		if gift.GiftID == "" || gift.Seq <= 0 {
			return ErrBadSnapshot
		}
		if _, dup := seenIDs[gift.GiftID]; dup {
			return ErrBadSnapshot
		}
		if _, dup := seenSeq[gift.Seq]; dup {
			return ErrBadSnapshot
		}
		seenIDs[gift.GiftID] = struct{}{}
		seenSeq[gift.Seq] = struct{}{}
		giftCopy := gift
		gifts[gift.GiftID] = &giftCopy
		order = append(order, gift.GiftID)
	}

	spent := make(map[string]map[int64]int, len(snap.Spent))
	for senderID, days := range snap.Spent {
		spent[senderID] = make(map[int64]int, len(days))
		for day, amount := range days {
			if amount < 0 || day < 0 {
				return ErrBadSnapshot
			}
			spent[senderID][day] = amount
		}
	}
	claims := make(map[string]map[int64]int, len(snap.Claims))
	for receiverID, days := range snap.Claims {
		claims[receiverID] = make(map[int64]int, len(days))
		for day, amount := range days {
			if amount < 0 || day < 0 {
				return ErrBadSnapshot
			}
			claims[receiverID][day] = amount
		}
	}

	// The live state is replaced only after the whole payload is accepted.
	w.frame = snap.Frame
	w.nextSeq = snap.NextSeq
	w.gifts = gifts
	w.giftOrder = order
	w.spent = spent
	w.claims = claims
	return nil
}
