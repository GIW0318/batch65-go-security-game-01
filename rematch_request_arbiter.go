package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while loading settlements, while requesting and confirming
// a rematch and while starting the new match.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrInvalidConfig   = errors.New("invalid arbitration config")
	ErrMatchExists     = errors.New("settlement already loaded")
	ErrMatchNotFound   = errors.New("settlement not found")
	ErrNoSettlement    = errors.New("no settlement for rematch")
	ErrRequestExists   = errors.New("rematch request already exists")
	ErrRequestNotFound = errors.New("rematch request not found")
	ErrTeamNotFound    = errors.New("team not found")
	ErrRosterTooSmall  = errors.New("roster smaller than the confirmation minimum")
	ErrNotRosterMember = errors.New("player not on the inherited roster")
	ErrSubstituteFull  = errors.New("substitute seats exhausted")
	ErrNotConfirmed    = errors.New("teams have not confirmed the rematch")
	ErrAlreadyStarted  = errors.New("rematch already started")
	ErrRequestVoided   = errors.New("rematch request was voided")
	ErrBadSnapshot     = errors.New("malformed rematch snapshot")
)

// Phase is the progress of one rematch request.
type Phase int

const (
	// PhaseNone means the request is unknown.
	PhaseNone Phase = iota
	// PhaseRequested means the request waits for team confirmations.
	PhaseRequested
	// PhaseConfirmed means every team met its confirmation minimum.
	PhaseConfirmed
	// PhaseStarted means the new match was loaded.
	PhaseStarted
	// PhaseVoided means the retention window elapsed without confirmations.
	PhaseVoided
)

// String returns the phase name.
func (p Phase) String() string {
	return ""
}

// ArbiterConfig carries the retention window, substitute seats and per-team
// confirmation minimum.
type ArbiterConfig struct {
	RetainFrames      int
	SubstituteSeats   int
	MinConfirmPerTeam int
}

// Member is one player of a settled match with its previous position.
type Member struct {
	PlayerID string
	Position int
}

// Team is one side of a settled match.
type Team struct {
	ID      string
	Members []Member
}

// Settlement is the result of one finished match.
type Settlement struct {
	MatchID string
	Frame   int
	Teams   []Team
}

// RematchRequest asks to replay the settled match.
type RematchRequest struct {
	RequestID string
	Frame     int
	TeamID    string
}

// TeamState is the inherited roster and confirmation progress of one team.
type TeamState struct {
	TeamID      string
	Members     []string
	Confirmed   int
	Substitutes []string
	MinConfirm  int
}

// RematchState is the public view of one rematch request.
type RematchState struct {
	RequestID   string
	MatchID     string
	Frame       int
	ExpireFrame int
	Phase       Phase
	Teams       []TeamState
}

// Seat is one seat of the new match.
type Seat struct {
	PlayerID   string
	Position   int
	Substitute bool
}

// SeatGroup is the seat list of one team.
type SeatGroup struct {
	TeamID string
	Seats  []Seat
}

// SeatTable is the inherited seat layout of one rematch request.
type SeatTable struct {
	RequestID string
	Groups    []SeatGroup
}

// MatchPlan is the loaded new match.
type MatchPlan struct {
	RequestID    string
	MatchID      string
	StartedFrame int
	Groups       []SeatGroup
}

// ArbiterStats reports rematch activity.
type ArbiterStats struct {
	Settlements int
	Requests    int
	Confirmed   int
	Started     int
	Voided      int
	Substitutes int
	Rejected    int
}

// RematchRequestArbiter owns settlements, rematch requests, team
// confirmations and the loaded match plans.
type RematchRequestArbiter struct {
	cfg         ArbiterConfig
	settlements map[string]Settlement
	requests    map[string]*RematchState
	stats       ArbiterStats
	mu          sync.Mutex
}

// NewRematchRequestArbiter builds an empty arbiter with the given bounds.
func NewRematchRequestArbiter(cfg ArbiterConfig) *RematchRequestArbiter {
	return &RematchRequestArbiter{
		cfg:         cfg,
		settlements: make(map[string]Settlement),
		requests:    make(map[string]*RematchState),
	}
}

// Config returns the bounds the arbiter was built with.
func (r *RematchRequestArbiter) Config() ArbiterConfig {
	return r.cfg
}

// LoadSettlement registers the result of one finished match.
func (r *RematchRequestArbiter) LoadSettlement(s Settlement) error {
	return errNotImplemented
}

// Settlement returns one loaded settlement.
func (r *RematchRequestArbiter) Settlement(matchID string) (Settlement, bool) {
	return Settlement{}, false
}

// Request opens a rematch request from one of the settled teams.
func (r *RematchRequestArbiter) Request(req RematchRequest) (RematchState, error) {
	return RematchState{}, errNotImplemented
}

// Confirm records one inherited member confirming the rematch.
func (r *RematchRequestArbiter) Confirm(requestID, playerID string) (RematchState, error) {
	return RematchState{}, errNotImplemented
}

// Leave removes one inherited member from the confirmation roster.
func (r *RematchRequestArbiter) Leave(requestID, playerID string) error {
	return errNotImplemented
}

// JoinSubstitute adds one new player to the substitute seats of a team.
func (r *RematchRequestArbiter) JoinSubstitute(requestID, teamID, playerID string) error {
	return errNotImplemented
}

// AdvanceFrame voids requests whose retention window elapsed without enough
// confirmations and returns the changed states.
func (r *RematchRequestArbiter) AdvanceFrame(frame int) []RematchState {
	return nil
}

// Start loads the new match from a fully confirmed request.
func (r *RematchRequestArbiter) Start(requestID string) (MatchPlan, error) {
	return MatchPlan{}, errNotImplemented
}

// Lookup returns one rematch request.
func (r *RematchRequestArbiter) Lookup(requestID string) (RematchState, bool) {
	return RematchState{}, false
}

// Seats returns the inherited seat table of one confirmed or started request.
func (r *RematchRequestArbiter) Seats(requestID string) (SeatTable, bool) {
	return SeatTable{}, false
}

// Snapshot exports settlements, requests, confirmations and counters.
func (r *RematchRequestArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (r *RematchRequestArbiter) Restore(data []byte) error {
	return errNotImplemented
}

// Stats reports settlement, request and start counters.
func (r *RematchRequestArbiter) Stats() ArbiterStats {
	return ArbiterStats{}
}
