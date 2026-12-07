package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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
	switch p {
	case PhaseRequested:
		return "requested"
	case PhaseConfirmed:
		return "confirmed"
	case PhaseStarted:
		return "started"
	case PhaseVoided:
		return "voided"
	default:
		return "none"
	}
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

type teamRecord struct {
	id          string
	members     []Member
	confirmed   map[string]bool
	substitutes []string
	minConfirm  int
}

type requestRecord struct {
	requestID         string
	matchID           string
	frame             int
	expireFrame       int
	phase             Phase
	teams             []teamRecord
	completionCounted bool
	startedFrame      int
}

// RematchRequestArbiter owns settlements, rematch requests, team
// confirmations and the loaded match plans.
type RematchRequestArbiter struct {
	cfg         ArbiterConfig
	settlements map[string]Settlement
	requests    map[string]*requestRecord
	stats       ArbiterStats
	mu          sync.Mutex
}

// NewRematchRequestArbiter builds an empty arbiter with the given bounds.
func NewRematchRequestArbiter(cfg ArbiterConfig) *RematchRequestArbiter {
	return &RematchRequestArbiter{
		cfg:         cfg,
		settlements: make(map[string]Settlement),
		requests:    make(map[string]*requestRecord),
	}
}

// Config returns the bounds the arbiter was built with.
func (r *RematchRequestArbiter) Config() ArbiterConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// LoadSettlement registers the result of one finished match.
func (r *RematchRequestArbiter) LoadSettlement(s Settlement) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if blank(s.MatchID) {
		return r.rejectLocked(ErrInvalidRequest)
	}
	if _, ok := r.settlements[s.MatchID]; ok {
		return r.rejectLocked(ErrMatchExists)
	}
	if err := validateSettlement(s); err != nil {
		return r.rejectLocked(err)
	}

	r.settlements[s.MatchID] = cloneSettlement(s)
	r.stats.Settlements++
	return nil
}

// Settlement returns one loaded settlement.
func (r *RematchRequestArbiter) Settlement(matchID string) (Settlement, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	s, ok := r.settlements[matchID]
	if !ok {
		return Settlement{}, false
	}
	return cloneSettlement(s), true
}

// Request opens a rematch request from one of the settled teams.
func (r *RematchRequestArbiter) Request(req RematchRequest) (RematchState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.requests[req.RequestID]; ok {
		return RematchState{}, r.rejectLocked(ErrRequestExists)
	}
	if !validConfig(r.cfg) {
		return RematchState{}, r.rejectLocked(ErrInvalidConfig)
	}
	if blank(req.RequestID) || req.Frame < 0 {
		return RematchState{}, r.rejectLocked(ErrInvalidRequest)
	}
	if len(r.settlements) == 0 {
		return RematchState{}, r.rejectLocked(ErrNoSettlement)
	}
	if ambiguousTeamOwner(r.settlements, req.TeamID) {
		return RematchState{}, r.rejectLocked(ErrInvalidRequest)
	}

	settlement, ok := r.findSettlementForTeam(req.TeamID)
	if !ok {
		return RematchState{}, r.rejectLocked(ErrTeamNotFound)
	}
	if req.Frame > maxInt()-r.cfg.RetainFrames {
		return RematchState{}, r.rejectLocked(ErrInvalidRequest)
	}

	teams := make([]teamRecord, 0, len(settlement.Teams))
	for _, team := range settlement.Teams {
		if len(team.Members) < r.cfg.MinConfirmPerTeam {
			return RematchState{}, r.rejectLocked(ErrRosterTooSmall)
		}
		members := make([]Member, len(team.Members))
		copy(members, team.Members)
		teams = append(teams, teamRecord{
			id:         team.ID,
			members:    members,
			confirmed:  make(map[string]bool),
			minConfirm: r.cfg.MinConfirmPerTeam,
		})
	}

	record := &requestRecord{
		requestID:   req.RequestID,
		matchID:     settlement.MatchID,
		frame:       req.Frame,
		expireFrame: req.Frame + r.cfg.RetainFrames,
		phase:       PhaseRequested,
		teams:       teams,
	}
	r.requests[record.requestID] = record
	r.stats.Requests++
	return requestState(record), nil
}

// Confirm records one inherited member confirming the rematch.
func (r *RematchRequestArbiter) Confirm(requestID, playerID string) (RematchState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.requests[requestID]
	if !ok {
		return RematchState{}, r.rejectLocked(ErrRequestNotFound)
	}
	switch record.phase {
	case PhaseVoided:
		return RematchState{}, r.rejectLocked(ErrRequestVoided)
	case PhaseStarted:
		return RematchState{}, r.rejectLocked(ErrAlreadyStarted)
	}

	teamIndex, member := findMember(record.teams, playerID)
	if teamIndex < 0 || member == nil {
		return RematchState{}, r.rejectLocked(ErrNotRosterMember)
	}
	team := &record.teams[teamIndex]
	if team.confirmed[playerID] {
		return requestState(record), nil
	}

	team.confirmed[playerID] = true
	if record.phase == PhaseRequested && allTeamsComplete(record.teams) {
		record.phase = PhaseConfirmed
		if !record.completionCounted {
			record.completionCounted = true
			r.stats.Confirmed++
		}
	}
	return requestState(record), nil
}

// Leave removes one inherited member from the confirmation roster.
func (r *RematchRequestArbiter) Leave(requestID, playerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.requests[requestID]
	if !ok {
		return r.rejectLocked(ErrRequestNotFound)
	}
	switch record.phase {
	case PhaseVoided:
		return r.rejectLocked(ErrRequestVoided)
	case PhaseStarted:
		return r.rejectLocked(ErrAlreadyStarted)
	}

	teamIndex, _ := findMember(record.teams, playerID)
	if teamIndex < 0 {
		return r.rejectLocked(ErrNotRosterMember)
	}
	team := &record.teams[teamIndex]
	for i, member := range team.members {
		if member.PlayerID == playerID {
			team.members = append(team.members[:i], team.members[i+1:]...)
			break
		}
	}
	delete(team.confirmed, playerID)

	if record.phase == PhaseConfirmed && !allTeamsComplete(record.teams) {
		record.phase = PhaseRequested
	}
	return nil
}

// JoinSubstitute adds one new player to the substitute seats of a team.
func (r *RematchRequestArbiter) JoinSubstitute(requestID, teamID, playerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.requests[requestID]
	if !ok {
		return r.rejectLocked(ErrRequestNotFound)
	}
	if !validConfig(r.cfg) {
		return r.rejectLocked(ErrInvalidConfig)
	}
	switch record.phase {
	case PhaseVoided:
		return r.rejectLocked(ErrRequestVoided)
	case PhaseStarted:
		return r.rejectLocked(ErrAlreadyStarted)
	}
	if blank(teamID) || blank(playerID) {
		return r.rejectLocked(ErrInvalidRequest)
	}
	teamIndex := findTeam(record.teams, teamID)
	if teamIndex < 0 {
		return r.rejectLocked(ErrTeamNotFound)
	}
	if owner := findRosterMember(record.teams, playerID); owner >= 0 {
		return r.rejectLocked(ErrInvalidRequest)
	}
	for i := range record.teams {
		for _, substitute := range record.teams[i].substitutes {
			if substitute == playerID {
				if i == teamIndex {
					return nil
				}
				return r.rejectLocked(ErrInvalidRequest)
			}
		}
	}
	if totalSubstitutes(record.teams) >= r.cfg.SubstituteSeats {
		return r.rejectLocked(ErrSubstituteFull)
	}

	record.teams[teamIndex].substitutes = append(record.teams[teamIndex].substitutes, playerID)
	r.stats.Substitutes++
	return nil
}

// AdvanceFrame voids requests whose retention window elapsed without enough
// confirmations and returns the changed states.
func (r *RematchRequestArbiter) AdvanceFrame(frame int) []RematchState {
	r.mu.Lock()
	defer r.mu.Unlock()

	ids := make([]string, 0, len(r.requests))
	for id := range r.requests {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var changed []RematchState
	for _, id := range ids {
		record := r.requests[id]
		if record.phase != PhaseRequested || frame < record.expireFrame {
			continue
		}
		record.phase = PhaseVoided
		record.teams = nil
		r.stats.Voided++
		changed = append(changed, requestState(record))
	}
	return changed
}

// Start loads the new match from a fully confirmed request.
func (r *RematchRequestArbiter) Start(requestID string) (MatchPlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.requests[requestID]
	if !ok {
		return MatchPlan{}, r.rejectLocked(ErrRequestNotFound)
	}
	switch record.phase {
	case PhaseVoided:
		return MatchPlan{}, r.rejectLocked(ErrRequestVoided)
	case PhaseStarted:
		return MatchPlan{}, r.rejectLocked(ErrAlreadyStarted)
	case PhaseRequested:
		return MatchPlan{}, r.rejectLocked(ErrNotConfirmed)
	}
	if record.phase != PhaseConfirmed || !allTeamsComplete(record.teams) {
		return MatchPlan{}, r.rejectLocked(ErrNotConfirmed)
	}
	if !validSeatLayout(record.teams) {
		return MatchPlan{}, r.rejectLocked(ErrNotConfirmed)
	}

	groups := seatGroups(record.teams)
	record.phase = PhaseStarted
	record.startedFrame = record.frame
	r.stats.Started++
	return MatchPlan{
		RequestID:    record.requestID,
		MatchID:      record.matchID,
		StartedFrame: record.startedFrame,
		Groups:       cloneSeatGroups(groups),
	}, nil
}

// Lookup returns one rematch request.
func (r *RematchRequestArbiter) Lookup(requestID string) (RematchState, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.requests[requestID]
	if !ok {
		return RematchState{}, false
	}
	return requestState(record), true
}

// Seats returns the inherited seat table of one confirmed or started request.
func (r *RematchRequestArbiter) Seats(requestID string) (SeatTable, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.requests[requestID]
	if !ok || (record.phase != PhaseConfirmed && record.phase != PhaseStarted) {
		return SeatTable{}, false
	}
	return SeatTable{RequestID: record.requestID, Groups: seatGroups(record.teams)}, true
}

type snapshotTeam struct {
	TeamID           string   `json:"team_id"`
	Members          []Member `json:"members"`
	ConfirmedPlayers []string `json:"confirmed_players"`
	Substitutes      []string `json:"substitutes"`
	MinConfirm       int      `json:"min_confirm"`
}

type snapshotRequest struct {
	RequestID         string         `json:"request_id"`
	MatchID           string         `json:"match_id"`
	Frame             int            `json:"frame"`
	ExpireFrame       int            `json:"expire_frame"`
	Phase             Phase          `json:"phase"`
	Teams             []snapshotTeam `json:"teams"`
	CompletionCounted bool           `json:"completion_counted"`
	StartedFrame      int            `json:"started_frame"`
}

type snapshotData struct {
	Version     int                        `json:"version"`
	Config      ArbiterConfig              `json:"config"`
	Settlements map[string]Settlement      `json:"settlements"`
	Requests    map[string]snapshotRequest `json:"requests"`
	Stats       ArbiterStats               `json:"stats"`
}

// Snapshot exports settlements, requests, confirmations and counters.
func (r *RematchRequestArbiter) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot := snapshotData{
		Version:     1,
		Config:      r.cfg,
		Settlements: make(map[string]Settlement, len(r.settlements)),
		Requests:    make(map[string]snapshotRequest, len(r.requests)),
		Stats:       r.stats,
	}
	for id, settlement := range r.settlements {
		snapshot.Settlements[id] = cloneSettlement(settlement)
	}
	requestIDs := make([]string, 0, len(r.requests))
	for id := range r.requests {
		requestIDs = append(requestIDs, id)
	}
	sort.Strings(requestIDs)
	for _, id := range requestIDs {
		record := r.requests[id]
		request := snapshotRequest{
			RequestID:         record.requestID,
			MatchID:           record.matchID,
			Frame:             record.frame,
			ExpireFrame:       record.expireFrame,
			Phase:             record.phase,
			CompletionCounted: record.completionCounted,
			StartedFrame:      record.startedFrame,
		}
		for _, team := range record.teams {
			members := make([]Member, len(team.members))
			copy(members, team.members)
			confirmed := make([]string, 0, len(team.confirmed))
			for playerID := range team.confirmed {
				confirmed = append(confirmed, playerID)
			}
			sort.Strings(confirmed)
			substitutes := make([]string, len(team.substitutes))
			copy(substitutes, team.substitutes)
			request.Teams = append(request.Teams, snapshotTeam{
				TeamID:           team.id,
				Members:          members,
				ConfirmedPlayers: confirmed,
				Substitutes:      substitutes,
				MinConfirm:       team.minConfirm,
			})
		}
		snapshot.Requests[id] = request
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, r.rejectLocked(err)
	}
	return data, nil
}

// Restore replaces the whole arbiter state from a snapshot.
func (r *RematchRequestArbiter) Restore(data []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return r.rejectLocked(ErrBadSnapshot)
	}
	if snapshot.Version != 1 || !validSnapshot(snapshot) {
		return r.rejectLocked(ErrBadSnapshot)
	}

	settlements := make(map[string]Settlement, len(snapshot.Settlements))
	for id, settlement := range snapshot.Settlements {
		settlements[id] = cloneSettlement(settlement)
	}
	requests := make(map[string]*requestRecord, len(snapshot.Requests))
	for id, request := range snapshot.Requests {
		record := &requestRecord{
			requestID:         request.RequestID,
			matchID:           request.MatchID,
			frame:             request.Frame,
			expireFrame:       request.ExpireFrame,
			phase:             request.Phase,
			completionCounted: request.CompletionCounted,
			startedFrame:      request.StartedFrame,
		}
		for _, team := range request.Teams {
			members := make([]Member, len(team.Members))
			copy(members, team.Members)
			confirmed := make(map[string]bool, len(team.ConfirmedPlayers))
			for _, playerID := range team.ConfirmedPlayers {
				confirmed[playerID] = true
			}
			substitutes := make([]string, len(team.Substitutes))
			copy(substitutes, team.Substitutes)
			record.teams = append(record.teams, teamRecord{
				id:          team.TeamID,
				members:     members,
				confirmed:   confirmed,
				substitutes: substitutes,
				minConfirm:  team.MinConfirm,
			})
		}
		requests[id] = record
	}

	r.cfg = snapshot.Config
	r.settlements = settlements
	r.requests = requests
	r.stats = snapshot.Stats
	return nil
}

// Stats reports settlement, request and start counters.
func (r *RematchRequestArbiter) Stats() ArbiterStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

func (r *RematchRequestArbiter) rejectLocked(err error) error {
	r.stats.Rejected++
	return err
}

func blank(s string) bool {
	return strings.TrimSpace(s) == ""
}

func validConfig(cfg ArbiterConfig) bool {
	return cfg.RetainFrames > 0 && cfg.SubstituteSeats >= 0 && cfg.MinConfirmPerTeam >= 1
}

func maxInt() int {
	return int(^uint(0) >> 1)
}

func validateSettlement(s Settlement) error {
	if s.Frame < 0 || len(s.Teams) != 2 {
		return ErrInvalidRequest
	}
	teamIDs := make(map[string]bool, len(s.Teams))
	players := make(map[string]bool)
	for _, team := range s.Teams {
		if blank(team.ID) || teamIDs[team.ID] || len(team.Members) == 0 {
			return ErrInvalidRequest
		}
		teamIDs[team.ID] = true
		positions := make(map[int]bool, len(team.Members))
		for _, member := range team.Members {
			if blank(member.PlayerID) || players[member.PlayerID] {
				return ErrInvalidRequest
			}
			if member.Position < 0 || positions[member.Position] {
				return ErrInvalidRequest
			}
			players[member.PlayerID] = true
			positions[member.Position] = true
		}
	}
	return nil
}

func cloneSettlement(s Settlement) Settlement {
	cloned := Settlement{MatchID: s.MatchID, Frame: s.Frame}
	cloned.Teams = make([]Team, len(s.Teams))
	for i, team := range s.Teams {
		cloned.Teams[i] = Team{ID: team.ID, Members: make([]Member, len(team.Members))}
		copy(cloned.Teams[i].Members, team.Members)
	}
	return cloned
}

func (r *RematchRequestArbiter) findSettlementForTeam(teamID string) (Settlement, bool) {
	var found Settlement
	ok := false
	ids := make([]string, 0, len(r.settlements))
	for id := range r.settlements {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		settlement := r.settlements[id]
		for _, team := range settlement.Teams {
			if team.ID == teamID {
				if ok {
					return Settlement{}, false
				}
				found = settlement
				ok = true
				break
			}
		}
	}
	return found, ok
}

func ambiguousTeamOwner(settlements map[string]Settlement, teamID string) bool {
	count := 0
	for _, settlement := range settlements {
		for _, team := range settlement.Teams {
			if team.ID == teamID {
				count++
				break
			}
		}
	}
	return count > 1
}

func requestState(record *requestRecord) RematchState {
	state := RematchState{
		RequestID:   record.requestID,
		MatchID:     record.matchID,
		Frame:       record.frame,
		ExpireFrame: record.expireFrame,
		Phase:       record.phase,
	}
	if len(record.teams) == 0 {
		return state
	}
	state.Teams = make([]TeamState, len(record.teams))
	for i, team := range record.teams {
		members := make([]string, len(team.members))
		for j, member := range team.members {
			members[j] = member.PlayerID
		}
		substitutes := make([]string, len(team.substitutes))
		copy(substitutes, team.substitutes)
		state.Teams[i] = TeamState{
			TeamID:      team.id,
			Members:     members,
			Confirmed:   len(team.confirmed),
			Substitutes: substitutes,
			MinConfirm:  team.minConfirm,
		}
	}
	return state
}

func findTeam(teams []teamRecord, teamID string) int {
	for i := range teams {
		if teams[i].id == teamID {
			return i
		}
	}
	return -1
}

func findMember(teams []teamRecord, playerID string) (int, *Member) {
	for i := range teams {
		for j := range teams[i].members {
			if teams[i].members[j].PlayerID == playerID {
				return i, &teams[i].members[j]
			}
		}
	}
	return -1, nil
}

func findRosterMember(teams []teamRecord, playerID string) int {
	teamIndex, _ := findMember(teams, playerID)
	return teamIndex
}

func totalSubstitutes(teams []teamRecord) int {
	total := 0
	for i := range teams {
		total += len(teams[i].substitutes)
	}
	return total
}

func allTeamsComplete(teams []teamRecord) bool {
	for i := range teams {
		if len(teams[i].confirmed) < teams[i].minConfirm {
			return false
		}
	}
	return len(teams) == 2
}

func validSeatLayout(teams []teamRecord) bool {
	players := make(map[string]bool)
	for i := range teams {
		for _, member := range teams[i].members {
			if member.Position < 0 || players[member.PlayerID] {
				return false
			}
			players[member.PlayerID] = true
		}
		for _, substitute := range teams[i].substitutes {
			if blank(substitute) || players[substitute] {
				return false
			}
			players[substitute] = true
		}
	}
	return true
}

func seatGroups(teams []teamRecord) []SeatGroup {
	groups := make([]SeatGroup, 0, len(teams))
	for i := range teams {
		group := SeatGroup{TeamID: teams[i].id}
		group.Seats = make([]Seat, 0, len(teams[i].members)+len(teams[i].substitutes))
		for _, member := range teams[i].members {
			group.Seats = append(group.Seats, Seat{
				PlayerID:   member.PlayerID,
				Position:   member.Position,
				Substitute: false,
			})
		}
		for _, substitute := range teams[i].substitutes {
			group.Seats = append(group.Seats, Seat{
				PlayerID:   substitute,
				Position:   -1,
				Substitute: true,
			})
		}
		groups = append(groups, group)
	}
	return groups
}

func cloneSeatGroups(groups []SeatGroup) []SeatGroup {
	cloned := make([]SeatGroup, len(groups))
	for i, group := range groups {
		cloned[i] = SeatGroup{TeamID: group.TeamID, Seats: make([]Seat, len(group.Seats))}
		copy(cloned[i].Seats, group.Seats)
	}
	return cloned
}

func validSnapshot(snapshot snapshotData) bool {
	if snapshot.Settlements == nil || snapshot.Requests == nil {
		return false
	}
	if snapshot.Stats.Settlements < 0 || snapshot.Stats.Requests < 0 || snapshot.Stats.Confirmed < 0 ||
		snapshot.Stats.Started < 0 || snapshot.Stats.Voided < 0 || snapshot.Stats.Substitutes < 0 ||
		snapshot.Stats.Rejected < 0 {
		return false
	}
	if snapshot.Stats.Settlements != len(snapshot.Settlements) || snapshot.Stats.Requests != len(snapshot.Requests) {
		return false
	}
	for id, settlement := range snapshot.Settlements {
		if id != settlement.MatchID || validateSettlement(settlement) != nil {
			return false
		}
	}
	for id, request := range snapshot.Requests {
		if id != request.RequestID || blank(request.RequestID) || blank(request.MatchID) ||
			request.Frame < 0 || request.ExpireFrame != request.Frame+snapshot.Config.RetainFrames {
			return false
		}
		if _, ok := snapshot.Settlements[request.MatchID]; !ok {
			return false
		}
		switch request.Phase {
		case PhaseRequested, PhaseConfirmed, PhaseStarted:
			if len(request.Teams) != 2 {
				return false
			}
		case PhaseVoided:
			if len(request.Teams) != 0 {
				return false
			}
		default:
			return false
		}
		players := make(map[string]bool)
		substitutes := 0
		allComplete := true
		for _, team := range request.Teams {
			if blank(team.TeamID) || team.MinConfirm < 1 {
				return false
			}
			positions := make(map[int]bool)
			memberIDs := make(map[string]bool)
			for _, member := range team.Members {
				if blank(member.PlayerID) || players[member.PlayerID] || member.Position < 0 || positions[member.Position] {
					return false
				}
				players[member.PlayerID] = true
				memberIDs[member.PlayerID] = true
				positions[member.Position] = true
			}
			confirmed := make(map[string]bool)
			for _, playerID := range team.ConfirmedPlayers {
				if !memberIDs[playerID] || confirmed[playerID] {
					return false
				}
				confirmed[playerID] = true
			}
			if len(team.Members) < team.MinConfirm || len(confirmed) < team.MinConfirm {
				allComplete = false
			}
			for _, substitute := range team.Substitutes {
				if blank(substitute) || players[substitute] {
					return false
				}
				players[substitute] = true
				substitutes++
			}
		}
		if substitutes > snapshot.Config.SubstituteSeats {
			return false
		}
		if request.Phase == PhaseConfirmed || request.Phase == PhaseStarted {
			if !allComplete || !request.CompletionCounted {
				return false
			}
		}
	}
	return true
}
