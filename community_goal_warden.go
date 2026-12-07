package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while accumulating contributions and claiming stages.
var (
	ErrInvalidConfig       = errors.New("invalid goal config")
	ErrInvalidContribution = errors.New("invalid contribution")
	ErrStageNotFound       = errors.New("stage not found")
	ErrStageLocked         = errors.New("stage still locked")
	ErrStageClaimed        = errors.New("stage already claimed")
	ErrClaimOrder          = errors.New("earlier stage not claimed")
	ErrBadSnapshot         = errors.New("malformed goal snapshot")
)

// GoalConfig holds the ordered stage thresholds and the per player
// contribution cap.
type GoalConfig struct {
	Thresholds  []int64
	PersonalCap int64
}

// Contribution is one reported community event.
type Contribution struct {
	EventID  string
	PlayerID string
	Amount   int64
	Frame    int64
}

// StageState is the unlock and claim position of one stage.
type StageState string

// Stage states.
const (
	StageLocked   StageState = "locked"
	StageUnlocked StageState = "unlocked"
	StageClaimed  StageState = "claimed"
)

// GoalStage is one threshold of the community goal.
type GoalStage struct {
	Index         int
	Threshold     int64
	State         StageState
	UnlockedFrame int64
	ClaimedFrame  int64
}

// GoalView is the current public view of the goal.
type GoalView struct {
	Total  int64
	Sealed bool
	Stages []GoalStage
}

// GoalStats reports the accumulated goal population.
type GoalStats struct {
	Total         int64
	Players       int
	Contributions int
	Unlocked      int
	Claimed       int
	Sealed        bool
}

const (
	snapshotMagic   = "gsb/batch65-go-game-other-03/community-goal-warden"
	snapshotVersion = 1
)

// snapshotPayload is the serialised form of CommunityGoalWarden.
type snapshotPayload struct {
	Magic        string           `json:"magic"`
	Version      int              `json:"version"`
	Config       GoalConfig       `json:"config"`
	Total        int64            `json:"total"`
	Sealed       bool             `json:"sealed"`
	PlayerTotals map[string]int64 `json:"player_totals"`
	PlayerCounts map[string]int   `json:"player_counts"`
	SeenEvents   []string         `json:"seen_events"`
	Stages       []GoalStage      `json:"stages"`
}

// CommunityGoalWarden owns the accumulated total, the per player totals, the
// seen event ids and the stage states. Every read-modify-write cycle in
// Contribute and ClaimStage is performed under mu, so concurrent reports
// can neither lose nor double count an event.
type CommunityGoalWarden struct {
	cfg GoalConfig

	mu sync.Mutex

	total        int64
	sealed       bool
	seenEvents   map[string]struct{}
	playerTotals map[string]int64
	playerCounts map[string]int
	stages       []GoalStage
}

// NewCommunityGoalWarden builds an empty warden with the given thresholds and
// personal cap. The configuration is validated on the first contribution.
func NewCommunityGoalWarden(cfg GoalConfig) *CommunityGoalWarden {
	w := &CommunityGoalWarden{
		cfg:          cfg,
		seenEvents:   make(map[string]struct{}),
		playerTotals: make(map[string]int64),
		playerCounts: make(map[string]int),
	}
	w.stages = newStages(cfg.Thresholds)
	return w
}

func newStages(thresholds []int64) []GoalStage {
	stages := make([]GoalStage, len(thresholds))
	for i, threshold := range thresholds {
		stages[i] = GoalStage{
			Index:     i,
			Threshold: threshold,
			State:     StageLocked,
		}
	}
	return stages
}

// validateConfig requires a non empty list of positive, strictly increasing
// thresholds and a positive personal cap.
func validateConfig(cfg GoalConfig) error {
	if len(cfg.Thresholds) == 0 {
		return ErrInvalidConfig
	}
	previous := int64(0)
	for i, threshold := range cfg.Thresholds {
		if threshold <= 0 {
			return ErrInvalidConfig
		}
		if i > 0 && threshold <= previous {
			return ErrInvalidConfig
		}
		previous = threshold
	}
	if cfg.PersonalCap <= 0 {
		return ErrInvalidConfig
	}
	return nil
}

// Config returns the thresholds and cap the warden was built with. The
// returned threshold slice is a copy so callers cannot mutate warden state.
func (w *CommunityGoalWarden) Config() GoalConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	cfg := w.cfg
	cfg.Thresholds = append([]int64(nil), w.cfg.Thresholds...)
	return cfg
}

// Contribute accumulates one community event after de-duplicating its event
// id, caps the per player amount and unlocks every crossed stage in
// ascending threshold order. The de-duplication check, accumulation and
// stage unlocking run in one critical section, so concurrent reports are
// atomic and idempotent per event id.
func (w *CommunityGoalWarden) Contribute(c Contribution) (GoalView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if err := validateConfig(w.cfg); err != nil {
		return GoalView{}, err
	}

	eventID := strings.TrimSpace(c.EventID)
	playerID := strings.TrimSpace(c.PlayerID)
	if eventID == "" || playerID == "" || c.Amount <= 0 {
		return GoalView{}, ErrInvalidContribution
	}

	// An event id is accumulated at most once. A replay returns the current
	// view with totals and stage state untouched, even when the reported
	// amount differs.
	if _, seen := w.seenEvents[eventID]; seen {
		return w.viewLocked(), nil
	}

	// Lifetime per player cap: only the remaining budget is counted towards
	// the server total; the event id is recorded regardless.
	admitted := c.Amount
	if remaining := w.cfg.PersonalCap - w.playerTotals[playerID]; admitted > remaining {
		admitted = remaining
	}
	if admitted < 0 {
		admitted = 0
	}

	w.seenEvents[eventID] = struct{}{}
	w.playerCounts[playerID]++
	w.playerTotals[playerID] += admitted
	w.total += admitted

	w.unlockReachedStagesLocked(c.Frame)
	if w.allStagesUnlockedLocked() {
		// Sealing is monotonic: later contributions still accumulate and
		// record events but can never move the flag back to unsealed.
		w.sealed = true
	}

	return w.viewLocked(), nil
}

// unlockReachedStagesLocked scans stages from low to high threshold and
// unlocks every still locked stage the total has reached. The ordered walk
// makes a single contribution crossing several thresholds unlock all of
// them in ascending order, each recording the report frame.
func (w *CommunityGoalWarden) unlockReachedStagesLocked(frame int64) {
	for i := range w.stages {
		stage := &w.stages[i]
		if stage.State != StageLocked || w.total < stage.Threshold {
			continue
		}
		stage.State = StageUnlocked
		stage.UnlockedFrame = frame
	}
}

func (w *CommunityGoalWarden) allStagesUnlockedLocked() bool {
	if len(w.stages) == 0 {
		return false
	}
	for _, stage := range w.stages {
		if stage.State == StageLocked {
			return false
		}
	}
	return true
}

// ClaimStage claims one unlocked stage. Claiming must follow unlock order:
// every earlier stage has to be claimed first. A stage can be claimed once.
func (w *CommunityGoalWarden) ClaimStage(index int, frame int64) (GoalStage, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if index < 0 || index >= len(w.stages) {
		return GoalStage{}, ErrStageNotFound
	}

	stage := &w.stages[index]
	switch stage.State {
	case StageClaimed:
		return GoalStage{}, ErrStageClaimed
	case StageLocked:
		return GoalStage{}, ErrStageLocked
	}

	for prior := 0; prior < index; prior++ {
		if w.stages[prior].State != StageClaimed {
			return GoalStage{}, ErrClaimOrder
		}
	}

	stage.State = StageClaimed
	stage.ClaimedFrame = frame
	return *stage, nil
}

// Stages returns the current stage states as a detached slice.
func (w *CommunityGoalWarden) Stages() []GoalStage {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stagesViewLocked()
}

// Total returns the community wide accumulated contribution.
func (w *CommunityGoalWarden) Total() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.total
}

// PersonalTotal returns how much one player has counted after the cap.
func (w *CommunityGoalWarden) PersonalTotal(playerID string) int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.playerTotals[playerID]
}

// Sealed reports whether every stage has been unlocked.
func (w *CommunityGoalWarden) Sealed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sealed
}

// PlayerContributionCount returns how many events of one player were recorded.
func (w *CommunityGoalWarden) PlayerContributionCount(playerID string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.playerCounts[playerID]
}

// Stats reports totals, participating players, recorded events and stage
// counts together with the sealed flag.
func (w *CommunityGoalWarden) Stats() GoalStats {
	w.mu.Lock()
	defer w.mu.Unlock()

	unlocked := 0
	claimed := 0
	for _, stage := range w.stages {
		if stage.State != StageLocked {
			unlocked++
		}
		if stage.State == StageClaimed {
			claimed++
		}
	}
	return GoalStats{
		Total:         w.total,
		Players:       len(w.playerTotals),
		Contributions: len(w.seenEvents),
		Unlocked:      unlocked,
		Claimed:       claimed,
		Sealed:        w.sealed,
	}
}

// Snapshot exports the total, per player totals and event counts, seen event
// ids, stage states and config as a self describing JSON payload.
func (w *CommunityGoalWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	seenEvents := make([]string, 0, len(w.seenEvents))
	for eventID := range w.seenEvents {
		seenEvents = append(seenEvents, eventID)
	}
	sort.Strings(seenEvents)

	playerTotals := make(map[string]int64, len(w.playerTotals))
	for playerID, total := range w.playerTotals {
		playerTotals[playerID] = total
	}
	playerCounts := make(map[string]int, len(w.playerCounts))
	for playerID, count := range w.playerCounts {
		playerCounts[playerID] = count
	}

	cfg := w.cfg
	cfg.Thresholds = append([]int64(nil), w.cfg.Thresholds...)

	payload := snapshotPayload{
		Magic:        snapshotMagic,
		Version:      snapshotVersion,
		Config:       cfg,
		Total:        w.total,
		Sealed:       w.sealed,
		PlayerTotals: playerTotals,
		PlayerCounts: playerCounts,
		SeenEvents:   seenEvents,
		Stages:       w.stagesViewLocked(),
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole warden state from a snapshot. Empty, unknown or
// inconsistent payloads return ErrBadSnapshot without modifying the current
// state.
func (w *CommunityGoalWarden) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateConfig(payload.Config); err != nil {
		return ErrBadSnapshot
	}
	if len(payload.Stages) != len(payload.Config.Thresholds) {
		return ErrBadSnapshot
	}

	serverTotal := int64(0)
	for playerID, total := range payload.PlayerTotals {
		if playerID == "" || total < 0 {
			return ErrBadSnapshot
		}
		serverTotal += total
	}
	for playerID, count := range payload.PlayerCounts {
		if playerID == "" || count < 0 {
			return ErrBadSnapshot
		}
	}
	if payload.Total < 0 || payload.Total != serverTotal {
		return ErrBadSnapshot
	}

	seenEvents := make(map[string]struct{}, len(payload.SeenEvents))
	for _, eventID := range payload.SeenEvents {
		if eventID == "" {
			return ErrBadSnapshot
		}
		seenEvents[eventID] = struct{}{}
	}
	if len(seenEvents) != len(payload.SeenEvents) {
		return ErrBadSnapshot
	}

	hasLockedStage := false
	for i, stage := range payload.Stages {
		if stage.Index != i || stage.Threshold != payload.Config.Thresholds[i] {
			return ErrBadSnapshot
		}
		switch stage.State {
		case StageLocked:
			hasLockedStage = true
		case StageUnlocked, StageClaimed:
		default:
			return ErrBadSnapshot
		}
		if stage.State == StageClaimed {
			for prior := 0; prior < i; prior++ {
				if payload.Stages[prior].State != StageClaimed {
					return ErrBadSnapshot
				}
			}
		}
	}
	if payload.Sealed == hasLockedStage {
		return ErrBadSnapshot
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	cfg := payload.Config
	cfg.Thresholds = append([]int64(nil), payload.Config.Thresholds...)
	w.cfg = cfg
	w.total = payload.Total
	w.sealed = payload.Sealed
	w.seenEvents = seenEvents
	w.playerTotals = make(map[string]int64, len(payload.PlayerTotals))
	for playerID, total := range payload.PlayerTotals {
		w.playerTotals[playerID] = total
	}
	w.playerCounts = make(map[string]int, len(payload.PlayerCounts))
	for playerID, count := range payload.PlayerCounts {
		w.playerCounts[playerID] = count
	}
	w.stages = make([]GoalStage, len(payload.Stages))
	copy(w.stages, payload.Stages)
	return nil
}

// viewLocked builds a detached GoalView. The caller must hold mu.
func (w *CommunityGoalWarden) viewLocked() GoalView {
	return GoalView{
		Total:  w.total,
		Sealed: w.sealed,
		Stages: w.stagesViewLocked(),
	}
}

// stagesViewLocked returns a detached copy of the stage slice. The caller
// must hold mu.
func (w *CommunityGoalWarden) stagesViewLocked() []GoalStage {
	stages := make([]GoalStage, len(w.stages))
	copy(stages, w.stages)
	return stages
}
