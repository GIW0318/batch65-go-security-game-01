package task

import (
	"errors"
	"sync"
)

// errNotImplemented is reported by every entry point whose budget accounting,
// claim window and return behaviour is still missing.
var errNotImplemented = errors.New("not implemented")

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
}

// NewGiftParcelWarden builds an empty warden with the given bounds.
func NewGiftParcelWarden(cfg GiftConfig) *GiftParcelWarden {
	return &GiftParcelWarden{cfg: cfg}
}

// Config returns the limits the warden was built with.
func (w *GiftParcelWarden) Config() GiftConfig {
	return w.cfg
}

// Now returns the frame the warden currently stands on.
func (w *GiftParcelWarden) Now() int64 {
	return 0
}

// AdvanceTo settles every frame up to the given one and moves the clock.
func (w *GiftParcelWarden) AdvanceTo(frame int64) error {
	return errNotImplemented
}

// Send charges the sender daily budget and creates one gift instance.
func (w *GiftParcelWarden) Send(req SendRequest) (Gift, error) {
	return Gift{}, errNotImplemented
}

// Claim hands one pending gift to its receiver. A repeated claim returns the
// first settlement without counting twice.
func (w *GiftParcelWarden) Claim(giftID string) (Gift, error) {
	return Gift{}, errNotImplemented
}

// Withdraw returns one pending gift to its sender.
func (w *GiftParcelWarden) Withdraw(giftID, senderID string) (Gift, error) {
	return Gift{}, errNotImplemented
}

// Gift returns one gift by id.
func (w *GiftParcelWarden) Gift(giftID string) (Gift, bool) {
	return Gift{}, false
}

// Inbox lists the pending gifts of one receiver ordered by send frame and
// send sequence.
func (w *GiftParcelWarden) Inbox(receiverID string) []Gift {
	return nil
}

// Stats reports sent, pending, claimed and returned gift counts.
func (w *GiftParcelWarden) Stats() GiftStats {
	return GiftStats{}
}

// Snapshot exports the frame clock, budget counters, claim counters, gifts and
// the id counter.
func (w *GiftParcelWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole warden state from a snapshot.
func (w *GiftParcelWarden) Restore(data []byte) error {
	return errNotImplemented
}
