package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

const (
	maxHaggleRounds   = 1_000_000
	maxHagglePatience = 1_000_000
	maxConcessionStep = 1_000_000_000

	snapshotMagic   = "gsb.batch65.haggle-bargain-arbiter"
	snapshotVersion = 1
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

type haggleSession struct {
	id             string
	spec           HaggleSpec
	ask            int
	ladder         []int
	rounds         int
	patience       int
	pending        bool
	pendingSeq     int
	pendingOffer   int
	dealt          bool
	closed         bool
	cause          string
	order          *HaggleOrder
	acceptedOffers int
}

type snapshotSession struct {
	SessionID      string       `json:"session_id"`
	Spec           HaggleSpec   `json:"spec"`
	Ask            int          `json:"ask"`
	Ladder         []int        `json:"ladder"`
	Rounds         int          `json:"rounds"`
	Patience       int          `json:"patience"`
	Pending        bool         `json:"pending"`
	PendingSeq     int          `json:"pending_seq"`
	PendingOffer   int          `json:"pending_offer"`
	Dealt          bool         `json:"dealt"`
	Closed         bool         `json:"closed"`
	Cause          string       `json:"cause,omitempty"`
	Order          *HaggleOrder `json:"order,omitempty"`
	AcceptedOffers int          `json:"accepted_offers"`
}

type snapshotState struct {
	Magic    string            `json:"magic"`
	Version  int               `json:"version"`
	Config   HaggleConfig      `json:"config"`
	Sessions []snapshotSession `json:"sessions"`
}

// HaggleBargainArbiter owns merchant quote ladders, patience budgets and the
// single order produced by each session.
type HaggleBargainArbiter struct {
	cfg      HaggleConfig
	mu       sync.Mutex
	sessions map[string]*haggleSession
}

// NewHaggleBargainArbiter builds an empty arbiter with the given step policy.
func NewHaggleBargainArbiter(cfg HaggleConfig) *HaggleBargainArbiter {
	return &HaggleBargainArbiter{
		cfg:      cfg,
		sessions: make(map[string]*haggleSession),
	}
}

// Config returns the concession policy the arbiter was built with.
func (a *HaggleBargainArbiter) Config() HaggleConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// OpenSession registers a bargain session with its ladder and budgets.
func (a *HaggleBargainArbiter) OpenSession(sessionID string, spec HaggleSpec) error {
	if strings.TrimSpace(sessionID) == "" {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.sessions == nil {
		a.sessions = make(map[string]*haggleSession)
	}
	if _, exists := a.sessions[sessionID]; exists {
		return ErrSessionExists
	}
	if err := validateHaggleConfig(a.cfg); err != nil {
		return err
	}
	if err := validateHaggleSpec(spec); err != nil {
		return err
	}

	a.sessions[sessionID] = &haggleSession{
		id:       sessionID,
		spec:     spec,
		ask:      spec.InitialPrice,
		ladder:   []int{spec.InitialPrice},
		patience: spec.Patience,
	}
	return nil
}

// Session reports the current ask, patience and pending offer of one session.
func (a *HaggleBargainArbiter) Session(sessionID string) (HaggleSessionState, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	s, ok := a.sessions[sessionID]
	if !ok {
		return HaggleSessionState{}, false
	}

	pendingOffer := 0
	if s.pending {
		pendingOffer = s.pendingOffer
	}
	return HaggleSessionState{
		SessionID:    s.id,
		Ask:          s.ask,
		Rounds:       s.rounds,
		Patience:     s.patience,
		Dealt:        s.dealt,
		Closed:       s.closed,
		PendingOffer: pendingOffer,
	}, true
}

// SubmitOffer files one counter-offer for the current round. Within a round the
// offer with the highest sequence wins; a lower or equal sequence is rejected
// as stale and changes nothing.
func (a *HaggleBargainArbiter) SubmitOffer(sessionID string, seq int, offer int) (OfferAck, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	s, ok := a.sessions[sessionID]
	if !ok {
		return OfferAck{}, ErrSessionNotFound
	}
	if seq <= 0 || offer <= 0 {
		return OfferAck{}, ErrInvalidRequest
	}
	if s.dealt {
		return OfferAck{}, ErrAlreadyDealt
	}
	if s.closed {
		return OfferAck{}, ErrSessionClosed
	}
	if s.pending && seq <= s.pendingSeq {
		return OfferAck{}, ErrStaleOffer
	}

	s.pending = true
	s.pendingSeq = seq
	s.pendingOffer = offer
	s.acceptedOffers++

	return OfferAck{
		SessionID: s.id,
		Sequence:  seq,
		Round:     s.rounds + 1,
		Pending:   true,
	}, nil
}

// SettleRound has the merchant answer the pending counter-offer, consuming one
// patience unit, advancing the ladder or writing the deal order.
func (a *HaggleBargainArbiter) SettleRound(sessionID string) (RoundVerdict, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	s, ok := a.sessions[sessionID]
	if !ok {
		return RoundVerdict{}, ErrSessionNotFound
	}
	if s.dealt {
		return RoundVerdict{}, ErrAlreadyDealt
	}
	if s.closed {
		return RoundVerdict{}, ErrSessionClosed
	}
	if !s.pending {
		return RoundVerdict{}, ErrNoPendingOffer
	}

	offer := s.pendingOffer
	round := s.rounds + 1
	s.rounds = round
	s.patience--
	s.pending = false
	s.pendingSeq = 0
	s.pendingOffer = 0

	verdict := RoundVerdict{
		SessionID: s.id,
		Round:     round,
		Offer:     offer,
		Ask:       s.ask,
		Patience:  s.patience,
	}

	if offer >= s.ask {
		order := HaggleOrder{
			SessionID: s.id,
			OrderID:   s.id + "#1",
			Price:     s.ask,
			Round:     round,
		}
		s.order = &order
		s.dealt = true

		verdict.Dealt = true
		verdict.DealPrice = order.Price
		return verdict, nil
	}

	if offer >= s.spec.FloorPrice {
		step := a.concessionStep(len(s.ladder) - 1)
		nextAsk := s.ask - step
		if nextAsk < s.spec.FloorPrice {
			nextAsk = s.spec.FloorPrice
		}
		if nextAsk < s.ask {
			s.ask = nextAsk
			s.ladder = append(s.ladder, nextAsk)
		}
	}

	if s.patience <= 0 {
		s.closed = true
		s.cause = "patience_exhausted"
	} else if s.rounds >= s.spec.MaxRounds {
		s.closed = true
		s.cause = "round_budget_exhausted"
	}

	verdict.Ask = s.ask
	verdict.Closed = s.closed
	verdict.Cause = s.cause
	return verdict, nil
}

// Ask returns the current merchant ask.
func (a *HaggleBargainArbiter) Ask(sessionID string) (int, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	s, ok := a.sessions[sessionID]
	if !ok {
		return 0, false
	}
	return s.ask, true
}

// Ladder returns a copy of the merchant quote ladder, starting at the initial
// ask and keeping every accepted concession.
func (a *HaggleBargainArbiter) Ladder(sessionID string) ([]int, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	s, ok := a.sessions[sessionID]
	if !ok {
		return nil, false
	}
	ladder := make([]int, len(s.ladder))
	copy(ladder, s.ladder)
	return ladder, true
}

// Patience returns the remaining patience budget of one session.
func (a *HaggleBargainArbiter) Patience(sessionID string) (int, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	s, ok := a.sessions[sessionID]
	if !ok {
		return 0, false
	}
	return s.patience, true
}

// Deal returns the immutable order written by a dealt session.
func (a *HaggleBargainArbiter) Deal(sessionID string) (HaggleOrder, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	s, ok := a.sessions[sessionID]
	if !ok || !s.dealt || s.order == nil {
		return HaggleOrder{}, false
	}
	return *s.order, true
}

// Stats reports session states, settled rounds and accepted offers.
func (a *HaggleBargainArbiter) Stats() HaggleStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := HaggleStats{Sessions: len(a.sessions)}
	for _, s := range a.sessions {
		stats.SettledRounds += s.rounds
		stats.AcceptedOffers += s.acceptedOffers
		switch {
		case s.dealt:
			stats.DealtSessions++
		case s.closed:
			stats.ClosedSessions++
		default:
			stats.OpenSessions++
		}
	}
	return stats
}

// Snapshot exports the configured policy, every session and the round counters.
func (a *HaggleBargainArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ids := make([]string, 0, len(a.sessions))
	for id := range a.sessions {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	state := snapshotState{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Config:   a.cfg,
		Sessions: make([]snapshotSession, 0, len(ids)),
	}
	for _, id := range ids {
		s := a.sessions[id]
		entry := snapshotSession{
			SessionID:      s.id,
			Spec:           s.spec,
			Ask:            s.ask,
			Ladder:         append([]int(nil), s.ladder...),
			Rounds:         s.rounds,
			Patience:       s.patience,
			Pending:        s.pending,
			PendingSeq:     s.pendingSeq,
			PendingOffer:   s.pendingOffer,
			Dealt:          s.dealt,
			Closed:         s.closed,
			Cause:          s.cause,
			AcceptedOffers: s.acceptedOffers,
		}
		if s.order != nil {
			order := *s.order
			entry.Order = &order
		}
		state.Sessions = append(state.Sessions, entry)
	}
	return json.Marshal(state)
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *HaggleBargainArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Magic != snapshotMagic || state.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateHaggleConfig(state.Config); err != nil {
		return ErrBadSnapshot
	}

	sessions := make(map[string]*haggleSession, len(state.Sessions))
	for _, entry := range state.Sessions {
		if strings.TrimSpace(entry.SessionID) == "" {
			return ErrBadSnapshot
		}
		if _, exists := sessions[entry.SessionID]; exists {
			return ErrBadSnapshot
		}
		if err := validateHaggleSpec(entry.Spec); err != nil {
			return ErrBadSnapshot
		}
		if entry.Ask < entry.Spec.FloorPrice || entry.Ask > entry.Spec.InitialPrice {
			return ErrBadSnapshot
		}
		if len(entry.Ladder) == 0 || entry.Ladder[0] != entry.Spec.InitialPrice {
			return ErrBadSnapshot
		}
		if entry.Ladder[len(entry.Ladder)-1] != entry.Ask {
			return ErrBadSnapshot
		}
		for i, rung := range entry.Ladder {
			if rung < entry.Spec.FloorPrice || rung > entry.Spec.InitialPrice {
				return ErrBadSnapshot
			}
			if i > 0 && rung > entry.Ladder[i-1] {
				return ErrBadSnapshot
			}
		}
		if entry.Rounds < 0 || entry.Rounds > entry.Spec.MaxRounds {
			return ErrBadSnapshot
		}
		if entry.Patience < 0 || entry.Patience > entry.Spec.Patience {
			return ErrBadSnapshot
		}
		if entry.Pending {
			if entry.PendingSeq <= 0 || entry.PendingOffer <= 0 {
				return ErrBadSnapshot
			}
		} else if entry.PendingSeq != 0 || entry.PendingOffer != 0 {
			return ErrBadSnapshot
		}
		if entry.Dealt {
			if entry.Order == nil {
				return ErrBadSnapshot
			}
			order := *entry.Order
			if order.SessionID != entry.SessionID ||
				order.OrderID != entry.SessionID+"#1" ||
				order.Price != entry.Ask ||
				order.Round <= 0 ||
				order.Round > entry.Rounds {
				return ErrBadSnapshot
			}
			if entry.Pending {
				return ErrBadSnapshot
			}
		} else if entry.Order != nil {
			return ErrBadSnapshot
		}
		if entry.Closed && entry.Dealt {
			return ErrBadSnapshot
		}
		if !entry.Closed && !entry.Dealt && (entry.Patience <= 0 || entry.Rounds >= entry.Spec.MaxRounds) {
			return ErrBadSnapshot
		}
		if entry.AcceptedOffers < 0 {
			return ErrBadSnapshot
		}

		session := &haggleSession{
			id:             entry.SessionID,
			spec:           entry.Spec,
			ask:            entry.Ask,
			ladder:         append([]int(nil), entry.Ladder...),
			rounds:         entry.Rounds,
			patience:       entry.Patience,
			pending:        entry.Pending,
			pendingSeq:     entry.PendingSeq,
			pendingOffer:   entry.PendingOffer,
			dealt:          entry.Dealt,
			closed:         entry.Closed,
			cause:          entry.Cause,
			acceptedOffers: entry.AcceptedOffers,
		}
		if entry.Order != nil {
			order := *entry.Order
			session.order = &order
		}
		sessions[entry.SessionID] = session
	}

	a.cfg = state.Config
	a.sessions = sessions
	return nil
}

func (a *HaggleBargainArbiter) concessionStep(concessions int) int {
	step := int64(a.cfg.BaseStep) - int64(a.cfg.StepDecay)*int64(concessions)
	if step < int64(a.cfg.MinStep) {
		return a.cfg.MinStep
	}
	return int(step)
}

func validateHaggleConfig(cfg HaggleConfig) error {
	if cfg.BaseStep <= 0 || cfg.BaseStep > maxConcessionStep {
		return ErrInvalidConfig
	}
	if cfg.MinStep <= 0 || cfg.MinStep > maxConcessionStep || cfg.MinStep > cfg.BaseStep {
		return ErrInvalidConfig
	}
	if cfg.StepDecay < 0 || cfg.StepDecay > maxConcessionStep {
		return ErrInvalidConfig
	}
	return nil
}

func validateHaggleSpec(spec HaggleSpec) error {
	if spec.InitialPrice <= 0 || spec.FloorPrice < 0 || spec.FloorPrice > spec.InitialPrice {
		return ErrInvalidConfig
	}
	if spec.MaxRounds <= 0 || spec.MaxRounds > maxHaggleRounds {
		return ErrInvalidConfig
	}
	if spec.Patience <= 0 || spec.Patience > maxHagglePatience {
		return ErrInvalidConfig
	}
	return nil
}
