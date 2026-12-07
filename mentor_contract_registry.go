package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Errors reported while forming, finishing and dissolving mentorship
// contracts.
var (
	ErrInvalidConfig    = errors.New("invalid mentor config")
	ErrInvalidRequest   = errors.New("invalid contract request")
	ErrInvalidPlayer    = errors.New("invalid player id")
	ErrInvalidRank      = errors.New("invalid rank")
	ErrRankUnknown      = errors.New("rank unknown")
	ErrRankGap          = errors.New("rank gap too small")
	ErrMentorQuota      = errors.New("mentor quota exhausted")
	ErrApprenticeBusy   = errors.New("apprentice already contracted")
	ErrRequestReused    = errors.New("request id reused with another payload")
	ErrCooldown         = errors.New("pair still cooling down")
	ErrContractNotFound = errors.New("contract not found")
	ErrNotParty         = errors.New("actor is not a party of the contract")
	ErrContractFinished = errors.New("contract already finished")
	ErrBadSnapshot      = errors.New("malformed mentor snapshot")
)

// ContractState is the lifecycle position of one mentorship contract.
type ContractState string

// Contract states. A graduated contract can never return to the active state.
const (
	ContractActive    ContractState = "active"
	ContractGraduated ContractState = "graduated"
	ContractDissolved ContractState = "dissolved"
)

// MentorConfig holds the hard bounds of one registry.
type MentorConfig struct {
	MinRankGap     int
	MentorQuota    int
	CooldownFrames int64
}

// ContractRequest asks for a contract between one mentor and one apprentice.
type ContractRequest struct {
	RequestID    string
	MentorID     string
	ApprenticeID string
	Frame        int64
}

// Contract is one mentorship relationship.
type Contract struct {
	ContractID   string
	RequestID    string
	MentorID     string
	ApprenticeID string
	State        ContractState
	StartedFrame int64
	EndedFrame   int64
}

// MentorStats reports the current contract population.
type MentorStats struct {
	Contracts int
	Active    int
	Graduated int
	Dissolved int
	Cooldowns int
}

// MentorContractRegistry owns ranks, contracts, request ids, the cooldown map
// and the permanent graduation records.
type MentorContractRegistry struct {
	cfg MentorConfig
	mu  sync.Mutex

	ranks              map[string]int
	contracts          map[string]*Contract
	order              []string
	byRequest          map[string]string
	activeByApprentice map[string]string
	latestByApprentice map[string]string
	cooldowns          map[mentorPair]int64
	graduations        map[string][]Contract
	nextID             int
}

// mentorPair identifies one mentor/apprentice pair for cooldown tracking.
type mentorPair struct {
	mentor     string
	apprentice string
}

// NewMentorContractRegistry builds an empty registry with the given bounds.
func NewMentorContractRegistry(cfg MentorConfig) *MentorContractRegistry {
	return &MentorContractRegistry{
		cfg:                cfg,
		ranks:              make(map[string]int),
		contracts:          make(map[string]*Contract),
		byRequest:          make(map[string]string),
		activeByApprentice: make(map[string]string),
		latestByApprentice: make(map[string]string),
		cooldowns:          make(map[mentorPair]int64),
		graduations:        make(map[string][]Contract),
		nextID:             1,
	}
}

// Config returns the limits the registry was built with.
func (r *MentorContractRegistry) Config() MentorConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// SetRank records the rank of one player. Ranks must be non negative.
func (r *MentorContractRegistry) SetRank(playerID string, rank int) error {
	if strings.TrimSpace(playerID) == "" {
		return ErrInvalidPlayer
	}
	if rank < 0 {
		return ErrInvalidRank
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ranks[playerID] = rank
	return nil
}

// Rank returns the recorded rank of one player.
func (r *MentorContractRegistry) Rank(playerID string) (int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rank, ok := r.ranks[playerID]
	return rank, ok
}

// Apply forms a contract after checking the rank gap, the mentor quota, the
// apprentice uniqueness and the pair cooldown. A repeated request id returns
// the contract that was formed the first time.
func (r *MentorContractRegistry) Apply(req ContractRequest) (Contract, error) {
	if strings.TrimSpace(req.RequestID) == "" {
		return Contract{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if contractID, ok := r.byRequest[req.RequestID]; ok {
		first := r.contracts[contractID]
		if first.MentorID != req.MentorID || first.ApprenticeID != req.ApprenticeID {
			return Contract{}, ErrRequestReused
		}
		return *first, nil
	}

	if req.MentorID == "" || req.ApprenticeID == "" {
		return Contract{}, ErrInvalidPlayer
	}
	if req.MentorID == req.ApprenticeID {
		return Contract{}, ErrInvalidRequest
	}
	mentorRank, ok := r.ranks[req.MentorID]
	if !ok {
		return Contract{}, ErrRankUnknown
	}
	apprenticeRank, ok := r.ranks[req.ApprenticeID]
	if !ok {
		return Contract{}, ErrRankUnknown
	}
	if mentorRank-apprenticeRank < r.cfg.MinRankGap {
		return Contract{}, ErrRankGap
	}
	if _, busy := r.activeByApprentice[req.ApprenticeID]; busy {
		return Contract{}, ErrApprenticeBusy
	}
	if r.activeCountOfLocked(req.MentorID) >= r.cfg.MentorQuota {
		return Contract{}, ErrMentorQuota
	}
	if start, ok := r.cooldowns[mentorPair{mentor: req.MentorID, apprentice: req.ApprenticeID}]; ok {
		if req.Frame-start < r.cfg.CooldownFrames {
			return Contract{}, ErrCooldown
		}
	}

	contract := &Contract{
		ContractID:   fmt.Sprintf("c-%d", r.nextID),
		RequestID:    req.RequestID,
		MentorID:     req.MentorID,
		ApprenticeID: req.ApprenticeID,
		State:        ContractActive,
		StartedFrame: req.Frame,
	}
	r.nextID++
	r.contracts[contract.ContractID] = contract
	r.order = append(r.order, contract.ContractID)
	r.byRequest[req.RequestID] = contract.ContractID
	r.activeByApprentice[req.ApprenticeID] = contract.ContractID
	r.latestByApprentice[req.ApprenticeID] = contract.ContractID
	return *contract, nil
}

// Dissolve ends an active contract at the given frame and starts the cooldown
// of the pair. Only the mentor or the apprentice may dissolve it.
func (r *MentorContractRegistry) Dissolve(contractID, actorID string, frame int64) (Contract, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	contract, ok := r.contracts[contractID]
	if !ok {
		return Contract{}, ErrContractNotFound
	}
	if actorID != contract.MentorID && actorID != contract.ApprenticeID {
		return Contract{}, ErrNotParty
	}
	if contract.State != ContractActive {
		return Contract{}, ErrContractFinished
	}
	contract.State = ContractDissolved
	contract.EndedFrame = frame
	delete(r.activeByApprentice, contract.ApprenticeID)
	r.cooldowns[mentorPair{mentor: contract.MentorID, apprentice: contract.ApprenticeID}] = frame
	return *contract, nil
}

// CompleteTraining graduates the active contract of one apprentice at the
// given frame and keeps a permanent graduation record.
func (r *MentorContractRegistry) CompleteTraining(apprenticeID string, frame int64) (Contract, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	contractID, ok := r.latestByApprentice[apprenticeID]
	if !ok {
		return Contract{}, ErrContractNotFound
	}
	contract := r.contracts[contractID]
	if contract.State != ContractActive {
		return Contract{}, ErrContractFinished
	}
	contract.State = ContractGraduated
	contract.EndedFrame = frame
	delete(r.activeByApprentice, apprenticeID)
	r.graduations[contract.MentorID] = append(r.graduations[contract.MentorID], *contract)
	return *contract, nil
}

// Contract returns one contract by id.
func (r *MentorContractRegistry) Contract(contractID string) (Contract, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	contract, ok := r.contracts[contractID]
	if !ok {
		return Contract{}, false
	}
	return *contract, true
}

// ActiveContractOf returns the active contract of one apprentice.
func (r *MentorContractRegistry) ActiveContractOf(apprenticeID string) (Contract, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	contractID, ok := r.activeByApprentice[apprenticeID]
	if !ok {
		return Contract{}, false
	}
	return *r.contracts[contractID], true
}

// ApprenticesOf lists the apprentices currently contracted to one mentor.
func (r *MentorContractRegistry) ApprenticesOf(mentorID string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var apprentices []string
	for _, contractID := range r.order {
		contract := r.contracts[contractID]
		if contract.MentorID == mentorID && contract.State == ContractActive {
			apprentices = append(apprentices, contract.ApprenticeID)
		}
	}
	return apprentices
}

// Graduations lists the permanent graduation records of one mentor.
func (r *MentorContractRegistry) Graduations(mentorID string) []Contract {
	r.mu.Lock()
	defer r.mu.Unlock()
	records := r.graduations[mentorID]
	out := make([]Contract, len(records))
	copy(out, records)
	return out
}

// Stats reports contract counts and the number of recorded cooldowns.
func (r *MentorContractRegistry) Stats() MentorStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	stats := MentorStats{Contracts: len(r.contracts), Cooldowns: len(r.cooldowns)}
	for _, contract := range r.contracts {
		switch contract.State {
		case ContractActive:
			stats.Active++
		case ContractGraduated:
			stats.Graduated++
		case ContractDissolved:
			stats.Dissolved++
		}
	}
	return stats
}

// activeCountOfLocked counts the active contracts of one mentor. The caller
// must hold the mutex.
func (r *MentorContractRegistry) activeCountOfLocked(mentorID string) int {
	count := 0
	for _, contract := range r.contracts {
		if contract.MentorID == mentorID && contract.State == ContractActive {
			count++
		}
	}
	return count
}

const snapshotVersion = 1

// cooldownRecord is one pair cooldown entry in a snapshot.
type cooldownRecord struct {
	MentorID     string `json:"mentor_id"`
	ApprenticeID string `json:"apprentice_id"`
	StartFrame   int64  `json:"start_frame"`
}

// snapshot is the serialized form of the whole registry state.
type snapshot struct {
	Version     int                   `json:"version"`
	Config      MentorConfig          `json:"config"`
	Ranks       map[string]int        `json:"ranks"`
	Contracts   []Contract            `json:"contracts"`
	Requests    map[string]string     `json:"requests"`
	Cooldowns   []cooldownRecord      `json:"cooldowns"`
	Graduations map[string][]Contract `json:"graduations"`
	NextID      int                   `json:"next_id"`
}

// Snapshot exports ranks, contracts, request ids, cooldowns, graduation
// records and the contract id counter.
func (r *MentorContractRegistry) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	snap := snapshot{
		Version:     snapshotVersion,
		Config:      r.cfg,
		Ranks:       make(map[string]int, len(r.ranks)),
		Contracts:   make([]Contract, 0, len(r.order)),
		Requests:    make(map[string]string, len(r.byRequest)),
		Cooldowns:   make([]cooldownRecord, 0, len(r.cooldowns)),
		Graduations: make(map[string][]Contract, len(r.graduations)),
		NextID:      r.nextID,
	}
	for playerID, rank := range r.ranks {
		snap.Ranks[playerID] = rank
	}
	for _, contractID := range r.order {
		snap.Contracts = append(snap.Contracts, *r.contracts[contractID])
	}
	for requestID, contractID := range r.byRequest {
		snap.Requests[requestID] = contractID
	}
	for pair, start := range r.cooldowns {
		snap.Cooldowns = append(snap.Cooldowns, cooldownRecord{
			MentorID:     pair.mentor,
			ApprenticeID: pair.apprentice,
			StartFrame:   start,
		})
	}
	for mentorID, records := range r.graduations {
		copied := make([]Contract, len(records))
		copy(copied, records)
		snap.Graduations[mentorID] = copied
	}
	return json.Marshal(snap)
}

// Restore replaces the whole registry state from a snapshot.
func (r *MentorContractRegistry) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion || snap.NextID < 1 {
		return ErrBadSnapshot
	}

	contracts := make(map[string]*Contract, len(snap.Contracts))
	order := make([]string, 0, len(snap.Contracts))
	activeByApprentice := make(map[string]string)
	latestByApprentice := make(map[string]string)
	for i := range snap.Contracts {
		contract := snap.Contracts[i]
		if contract.ContractID == "" || contract.RequestID == "" ||
			contract.MentorID == "" || contract.ApprenticeID == "" {
			return ErrBadSnapshot
		}
		switch contract.State {
		case ContractActive, ContractGraduated, ContractDissolved:
		default:
			return ErrBadSnapshot
		}
		if _, dup := contracts[contract.ContractID]; dup {
			return ErrBadSnapshot
		}
		copied := contract
		contracts[contract.ContractID] = &copied
		order = append(order, contract.ContractID)
		latestByApprentice[contract.ApprenticeID] = contract.ContractID
		if contract.State == ContractActive {
			if _, dup := activeByApprentice[contract.ApprenticeID]; dup {
				return ErrBadSnapshot
			}
			activeByApprentice[contract.ApprenticeID] = contract.ContractID
		}
	}

	byRequest := make(map[string]string, len(snap.Requests))
	for requestID, contractID := range snap.Requests {
		contract, ok := contracts[contractID]
		if !ok || contract.RequestID != requestID {
			return ErrBadSnapshot
		}
		byRequest[requestID] = contractID
	}

	ranks := make(map[string]int, len(snap.Ranks))
	for playerID, rank := range snap.Ranks {
		if playerID == "" || rank < 0 {
			return ErrBadSnapshot
		}
		ranks[playerID] = rank
	}

	cooldowns := make(map[mentorPair]int64, len(snap.Cooldowns))
	for _, record := range snap.Cooldowns {
		if record.MentorID == "" || record.ApprenticeID == "" {
			return ErrBadSnapshot
		}
		cooldowns[mentorPair{mentor: record.MentorID, apprentice: record.ApprenticeID}] = record.StartFrame
	}

	graduations := make(map[string][]Contract, len(snap.Graduations))
	for mentorID, records := range snap.Graduations {
		copied := make([]Contract, len(records))
		copy(copied, records)
		graduations[mentorID] = copied
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = snap.Config
	r.ranks = ranks
	r.contracts = contracts
	r.order = order
	r.byRequest = byRequest
	r.activeByApprentice = activeByApprentice
	r.latestByApprentice = latestByApprentice
	r.cooldowns = cooldowns
	r.graduations = graduations
	r.nextID = snap.NextID
	return nil
}
