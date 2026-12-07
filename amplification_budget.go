package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Errors reported while accounting unverified requests and authorizing
// connectionless replies.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrSourceBudget        = errors.New("source budget exhausted")
	ErrSourceUnknown       = errors.New("source account unknown")
	ErrInvalidVerification = errors.New("invalid source verification")
	ErrBadSnapshot         = errors.New("malformed budget snapshot")
)

const (
	// maxRequestBytes bounds a single connectionless request.
	maxRequestBytes = 65535

	snapshotVersion = 1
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

// account is the internal bookkeeping record for one observed source. The
// declared source is retained for diagnostics only and never participates in
// quota calculation.
type account struct {
	SourceAccount
	declaredSource string
}

// AmplificationBudget owns per-source request and reply accounting for
// connectionless traffic. A single mutex serializes every account so that
// concurrent requests and replies from one source share one ledger.
type AmplificationBudget struct {
	cfg      BudgetConfig
	now      time.Time
	accounts map[string]*account

	requests         int
	requestBytes     int
	sentBytes        int
	truncatedReplies int
	rejectedReplies  int
	reclaimedWindows int

	mu sync.Mutex
}

// NewAmplificationBudget builds an empty budget with the given caps.
func NewAmplificationBudget(cfg BudgetConfig) *AmplificationBudget {
	return &AmplificationBudget{
		cfg:      cfg,
		accounts: make(map[string]*account),
	}
}

// Config returns the caps the budget was built with.
func (b *AmplificationBudget) Config() BudgetConfig {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// SetNow moves the module clock used for window accounting.
func (b *AmplificationBudget) SetNow(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.now = now
}

// SubmitRequest charges request bytes to the observed source and reports the
// reply bytes the source may still receive.
func (b *AmplificationBudget) SubmitRequest(req Request) (Quota, error) {
	if strings.TrimSpace(req.ObservedSource) == "" ||
		req.RequestBytes < 1 || req.RequestBytes > maxRequestBytes {
		return Quota{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	acc := b.lookupLocked(req.ObservedSource)
	if acc == nil {
		if b.cfg.MaxSources > 0 && len(b.accounts) >= b.cfg.MaxSources {
			return Quota{}, ErrSourceBudget
		}
		acc = &account{
			SourceAccount: SourceAccount{
				Source:      req.ObservedSource,
				WindowStart: b.now,
			},
			declaredSource: req.DeclaredSource,
		}
		b.accounts[req.ObservedSource] = acc
	}
	if req.DeclaredSource != "" {
		acc.declaredSource = req.DeclaredSource
	}

	acc.RequestBytes += req.RequestBytes
	b.requests++
	b.requestBytes += req.RequestBytes

	return b.quotaLocked(acc), nil
}

// Respond authorizes one reply and charges the bytes that are actually
// allowed to go on the wire. Truncation is decided before charging, and the
// allowed bytes are booked onto the source immediately.
func (b *AmplificationBudget) Respond(source string, replyBytes int) (ReplyPlan, error) {
	if replyBytes < 0 {
		b.mu.Lock()
		b.rejectedReplies++
		b.mu.Unlock()
		return ReplyPlan{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	acc := b.lookupLocked(source)
	if acc == nil {
		b.rejectedReplies++
		return ReplyPlan{}, ErrSourceUnknown
	}

	total := acc.RequestBytes * b.multiplierLocked(acc)
	remaining := total - acc.ReplyBytes
	if remaining < 0 {
		remaining = 0
	}

	plan := ReplyPlan{Source: source, RequestedBytes: replyBytes}
	switch {
	case remaining == 0:
		plan.RequiresVerification = true
	case replyBytes <= remaining:
		plan.AllowedBytes = replyBytes
	default:
		plan.AllowedBytes = remaining
		plan.Truncated = true
		b.truncatedReplies++
	}

	acc.ReplyBytes += plan.AllowedBytes
	b.sentBytes += plan.AllowedBytes

	return plan, nil
}

// VerifySource marks a source as verified when the proof matches the
// configured verification token.
func (b *AmplificationBudget) VerifySource(source, proof string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	acc := b.lookupLocked(source)
	if acc == nil || proof != b.cfg.VerificationToken {
		return ErrInvalidVerification
	}
	acc.Verified = true
	return nil
}

// SourceState returns the account kept for one observed source.
func (b *AmplificationBudget) SourceState(source string) (SourceAccount, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	acc := b.lookupLocked(source)
	if acc == nil {
		return SourceAccount{}, false
	}
	return acc.SourceAccount, true
}

// ReapWindows drops every account whose accounting window has expired.
func (b *AmplificationBudget) ReapWindows() int {
	b.mu.Lock()
	defer b.mu.Unlock()

	removed := 0
	for source, acc := range b.accounts {
		if b.expiredLocked(acc) {
			delete(b.accounts, source)
			removed++
		}
	}
	b.reclaimedWindows += removed
	return removed
}

// CloseSource removes the account of one source.
func (b *AmplificationBudget) CloseSource(source string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.lookupLocked(source) == nil {
		return ErrSourceUnknown
	}
	delete(b.accounts, source)
	return nil
}

// Stats reports source occupancy and byte counters.
func (b *AmplificationBudget) Stats() BudgetStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	stats := BudgetStats{
		Sources:          len(b.accounts),
		Requests:         b.requests,
		RequestBytes:     b.requestBytes,
		SentBytes:        b.sentBytes,
		TruncatedReplies: b.truncatedReplies,
		RejectedReplies:  b.rejectedReplies,
		ReclaimedWindows: b.reclaimedWindows,
	}
	for _, acc := range b.accounts {
		if acc.Verified {
			stats.VerifiedSources++
		}
	}
	return stats
}

type snapshotAccount struct {
	Source         string    `json:"source"`
	RequestBytes   int       `json:"request_bytes"`
	ReplyBytes     int       `json:"reply_bytes"`
	Verified       bool      `json:"verified"`
	WindowStart    time.Time `json:"window_start"`
	DeclaredSource string    `json:"declared_source,omitempty"`
}

type snapshotData struct {
	Version          int               `json:"version"`
	Config           BudgetConfig      `json:"config"`
	Now              time.Time         `json:"now"`
	Accounts         []snapshotAccount `json:"accounts"`
	Requests         int               `json:"requests"`
	RequestBytes     int               `json:"request_bytes_total"`
	SentBytes        int               `json:"sent_bytes"`
	TruncatedReplies int               `json:"truncated_replies"`
	RejectedReplies  int               `json:"rejected_replies"`
	ReclaimedWindows int               `json:"reclaimed_windows"`
}

// Snapshot exports every account and counter.
func (b *AmplificationBudget) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	snap := snapshotData{
		Version:          snapshotVersion,
		Config:           b.cfg,
		Now:              b.now,
		Accounts:         make([]snapshotAccount, 0, len(b.accounts)),
		Requests:         b.requests,
		RequestBytes:     b.requestBytes,
		SentBytes:        b.sentBytes,
		TruncatedReplies: b.truncatedReplies,
		RejectedReplies:  b.rejectedReplies,
		ReclaimedWindows: b.reclaimedWindows,
	}
	for _, acc := range b.accounts {
		snap.Accounts = append(snap.Accounts, snapshotAccount{
			Source:         acc.Source,
			RequestBytes:   acc.RequestBytes,
			ReplyBytes:     acc.ReplyBytes,
			Verified:       acc.Verified,
			WindowStart:    acc.WindowStart,
			DeclaredSource: acc.declaredSource,
		})
	}
	return json.Marshal(snap)
}

// Restore replaces the whole budget state from a snapshot. Empty or
// unrecognizable payloads return ErrBadSnapshot and leave the ledger intact.
func (b *AmplificationBudget) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	accounts := make(map[string]*account, len(snap.Accounts))
	for _, sa := range snap.Accounts {
		if sa.Source == "" {
			return ErrBadSnapshot
		}
		accounts[sa.Source] = &account{
			SourceAccount: SourceAccount{
				Source:       sa.Source,
				RequestBytes: sa.RequestBytes,
				ReplyBytes:   sa.ReplyBytes,
				Verified:     sa.Verified,
				WindowStart:  sa.WindowStart,
			},
			declaredSource: sa.DeclaredSource,
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.cfg = snap.Config
	b.now = snap.Now
	b.accounts = accounts
	b.requests = snap.Requests
	b.requestBytes = snap.RequestBytes
	b.sentBytes = snap.SentBytes
	b.truncatedReplies = snap.TruncatedReplies
	b.rejectedReplies = snap.RejectedReplies
	b.reclaimedWindows = snap.ReclaimedWindows
	return nil
}

// lookupLocked returns the account of source, reaping it first when its
// accounting window has expired.
func (b *AmplificationBudget) lookupLocked(source string) *account {
	acc, ok := b.accounts[source]
	if !ok {
		return nil
	}
	if b.expiredLocked(acc) {
		delete(b.accounts, source)
		b.reclaimedWindows++
		return nil
	}
	return acc
}

// expiredLocked reports whether an account's window has passed relative to
// the module clock. A non-positive window never expires.
func (b *AmplificationBudget) expiredLocked(acc *account) bool {
	if b.cfg.Window <= 0 {
		return false
	}
	return !b.now.Before(acc.WindowStart.Add(b.cfg.Window))
}

// multiplierLocked selects the cap applicable to an account. The unverified
// multiplier is floored at 1; the verified multiplier is used as configured.
func (b *AmplificationBudget) multiplierLocked(acc *account) int {
	if acc.Verified {
		return b.cfg.VerifiedMultiplier
	}
	if b.cfg.Multiplier < 1 {
		return 1
	}
	return b.cfg.Multiplier
}

// quotaLocked builds the Quota view of an account from its shared totals.
func (b *AmplificationBudget) quotaLocked(acc *account) Quota {
	allowedTotal := acc.RequestBytes * b.multiplierLocked(acc)
	remaining := allowedTotal - acc.ReplyBytes
	if remaining < 0 {
		remaining = 0
	}
	return Quota{
		Source:       acc.Source,
		RequestBytes: acc.RequestBytes,
		AllowedTotal: allowedTotal,
		Remaining:    remaining,
		Verified:     acc.Verified,
	}
}
