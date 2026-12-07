package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while opening bargain sessions, recording counter-offers and
// settling merchant rounds.
var (
	ErrInvalidConfig   = errors.New("invalid haggle config")
	ErrInvalidRequest  = errors.New("invalid haggle request")
	ErrSessionNotFound = errors.New("bargain session not found")
	ErrSessionExists   = errors.New("bargain session already exists")
	ErrNoPendingOffer  = errors.New("no pending counter-offer")
	ErrStaleOffer      = errors.New("counter-offer sequence is stale")
	ErrAlreadyDealt    = errors.New("bargain session already dealt")
	ErrSessionClosed   = errors.New("bargain session closed by merchant")
	ErrBadSnapshot     = errors.New("malformed haggle snapshot")
)

// HaggleConfig carries the concession step policy used by every session.
type HaggleConfig struct {
	BaseStep  int
	MinStep   int
	StepDecay int
}

// HaggleSpec describes one merchant offer ladder and its budgets.
type HaggleSpec struct {
	InitialPrice int
	FloorPrice   int
	MaxRounds    int
	Patience     int
}

// HaggleSessionState is the outward view of one bargaining session.
type HaggleSessionState struct {
	SessionID    string
	Ask          int
	Rounds       int
	Patience     int
	Dealt        bool
	Closed       bool
	PendingOffer int
}

// OfferAck reports the sequence and round a counter-offer was filed under.
type OfferAck struct {
	SessionID string
	Sequence  int
	Round     int
	Pending   bool
}

// RoundVerdict is the merchant answer produced by settling one round.
type RoundVerdict struct {
	SessionID string
	Round     int
	Offer     int
	Ask       int
	Dealt     bool
	DealPrice int
	Patience  int
	Closed    bool
	Cause     string
}

// HaggleOrder is the immutable purchase order written when a session deals.
type HaggleOrder struct {
	SessionID string
	OrderID   string
	Price     int
	Round     int
}

// HaggleStats reports session and round occupancy.
type HaggleStats struct {
	Sessions       int
	OpenSessions   int
	DealtSessions  int
	ClosedSessions int
	SettledRounds  int
	AcceptedOffers int
}

// HaggleBargainArbiter owns merchant quote ladders, patience budgets and the
// single order produced by each session.
type HaggleBargainArbiter struct {
	cfg HaggleConfig
	mu  sync.Mutex
}

// NewHaggleBargainArbiter builds an empty arbiter with the given step policy.
func NewHaggleBargainArbiter(cfg HaggleConfig) *HaggleBargainArbiter {
	return &HaggleBargainArbiter{cfg: cfg}
}

// Config returns the concession policy the arbiter was built with.
func (a *HaggleBargainArbiter) Config() HaggleConfig {
	return a.cfg
}

// OpenSession registers a bargain session with its ladder and budgets.
func (a *HaggleBargainArbiter) OpenSession(sessionID string, spec HaggleSpec) error {
	return errNotImplemented
}

// Session reports the current ask, patience and pending offer of one session.
func (a *HaggleBargainArbiter) Session(sessionID string) (HaggleSessionState, bool) {
	return HaggleSessionState{}, false
}

// SubmitOffer files one counter-offer for the current round. Within a round the
// offer with the highest sequence wins; a lower or equal sequence is rejected
// as stale and changes nothing.
func (a *HaggleBargainArbiter) SubmitOffer(sessionID string, seq int, offer int) (OfferAck, error) {
	return OfferAck{}, errNotImplemented
}

// SettleRound has the merchant answer the pending counter-offer, consuming one
// patience unit, advancing the ladder or writing the deal order.
func (a *HaggleBargainArbiter) SettleRound(sessionID string) (RoundVerdict, error) {
	return RoundVerdict{}, errNotImplemented
}

// Ask returns the current merchant ask.
func (a *HaggleBargainArbiter) Ask(sessionID string) (int, bool) {
	return 0, false
}

// Ladder returns a copy of the merchant quote ladder, starting at the initial
// ask and keeping every accepted concession.
func (a *HaggleBargainArbiter) Ladder(sessionID string) ([]int, bool) {
	return nil, false
}

// Patience returns the remaining patience budget of one session.
func (a *HaggleBargainArbiter) Patience(sessionID string) (int, bool) {
	return 0, false
}

// Deal returns the immutable order written by a dealt session.
func (a *HaggleBargainArbiter) Deal(sessionID string) (HaggleOrder, bool) {
	return HaggleOrder{}, false
}

// Stats reports session states, settled rounds and accepted offers.
func (a *HaggleBargainArbiter) Stats() HaggleStats {
	return HaggleStats{}
}

// Snapshot exports the configured policy, every session and the round counters.
func (a *HaggleBargainArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *HaggleBargainArbiter) Restore(data []byte) error {
	return errNotImplemented
}
