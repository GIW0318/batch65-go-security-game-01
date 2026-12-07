package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while accounting unverified requests and authorizing
// connectionless replies.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrSourceBudget        = errors.New("source budget exhausted")
	ErrSourceUnknown       = errors.New("source account unknown")
	ErrInvalidVerification = errors.New("invalid source verification")
	ErrBadSnapshot         = errors.New("malformed budget snapshot")
)

// BudgetConfig carries the amplification caps, the accounting window and the
// proof required before a source is treated as verified.
type BudgetConfig struct {
	Multiplier         int
	VerifiedMultiplier int
	Window             time.Duration
	MaxSources         int
	VerificationToken  string
}

// Request is one connectionless request as seen by the service. The declared
// source is diagnostic only; accounting always uses the observed source.
type Request struct {
	ObservedSource string
	DeclaredSource string
	RequestBytes   int
	RequestedReply int
}

// Quota reports the accumulated request bytes of one source and the reply
// bytes still available before any reply is sent.
type Quota struct {
	Source       string
	RequestBytes int
	AllowedTotal int
	Remaining    int
	Verified     bool
}

// ReplyPlan is the outcome of one reply authorization. AllowedBytes is the
// number the caller may put on the wire; the same amount is charged at once.
type ReplyPlan struct {
	Source               string
	RequestedBytes       int
	AllowedBytes         int
	Truncated            bool
	RequiresVerification bool
}

// SourceAccount is the amplification account kept for one observed source.
type SourceAccount struct {
	Source       string
	RequestBytes int
	ReplyBytes   int
	Verified     bool
	WindowStart  time.Time
}

// BudgetStats reports source occupancy and byte counters.
type BudgetStats struct {
	Sources          int
	VerifiedSources  int
	Requests         int
	RequestBytes     int
	SentBytes        int
	TruncatedReplies int
	RejectedReplies  int
	ReclaimedWindows int
}

// AmplificationBudget owns per-source request and reply accounting for
// connectionless traffic.
type AmplificationBudget struct {
	cfg BudgetConfig
	now time.Time
	mu  sync.Mutex
}

// NewAmplificationBudget builds an empty budget with the given caps.
func NewAmplificationBudget(cfg BudgetConfig) *AmplificationBudget {
	return &AmplificationBudget{cfg: cfg}
}

// Config returns the caps the budget was built with.
func (b *AmplificationBudget) Config() BudgetConfig {
	return b.cfg
}

// SetNow moves the module clock used for window accounting.
func (b *AmplificationBudget) SetNow(now time.Time) {
	b.now = now
}

// SubmitRequest charges request bytes to the observed source and reports the
// reply bytes the source may still receive.
func (b *AmplificationBudget) SubmitRequest(req Request) (Quota, error) {
	return Quota{}, errNotImplemented
}

// Respond authorizes one reply and charges the bytes that are actually
// allowed to go on the wire.
func (b *AmplificationBudget) Respond(source string, replyBytes int) (ReplyPlan, error) {
	return ReplyPlan{}, errNotImplemented
}

// VerifySource marks a source as verified when the proof matches the
// configured verification token.
func (b *AmplificationBudget) VerifySource(source, proof string) error {
	return errNotImplemented
}

// SourceState returns the account kept for one observed source.
func (b *AmplificationBudget) SourceState(source string) (SourceAccount, bool) {
	return SourceAccount{}, false
}

// ReapWindows drops every account whose accounting window has expired.
func (b *AmplificationBudget) ReapWindows() int {
	return 0
}

// CloseSource removes the account of one source.
func (b *AmplificationBudget) CloseSource(source string) error {
	return errNotImplemented
}

// Stats reports source occupancy and byte counters.
func (b *AmplificationBudget) Stats() BudgetStats {
	return BudgetStats{}
}

// Snapshot exports every account and counter.
func (b *AmplificationBudget) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole budget state from a snapshot.
func (b *AmplificationBudget) Restore(data []byte) error {
	return errNotImplemented
}
