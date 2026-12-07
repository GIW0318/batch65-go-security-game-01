package task

import (
	"errors"
	"sync"
)

// errNotImplemented is reported by every entry point whose contribution
// accumulation, stage unlocking and claiming behaviour is still missing.
var errNotImplemented = errors.New("not implemented")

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

// CommunityGoalWarden owns the accumulated total, the per player totals, the
// seen event ids and the stage states.
type CommunityGoalWarden struct {
	cfg GoalConfig
	mu  sync.Mutex
}

// NewCommunityGoalWarden builds an empty warden with the given thresholds and
// personal cap. The configuration is validated on the first contribution.
func NewCommunityGoalWarden(cfg GoalConfig) *CommunityGoalWarden {
	return &CommunityGoalWarden{cfg: cfg}
}

// Config returns the thresholds and cap the warden was built with.
func (w *CommunityGoalWarden) Config() GoalConfig {
	return w.cfg
}

// Contribute accumulates one community event after de-duplicating its event
// id, caps the per player amount, and unlocks every crossed stage in ascending
// threshold order.
func (w *CommunityGoalWarden) Contribute(c Contribution) (GoalView, error) {
	return GoalView{}, errNotImplemented
}

// ClaimStage claims one unlocked stage. Stages must be claimed in unlock
// order.
func (w *CommunityGoalWarden) ClaimStage(index int, frame int64) (GoalStage, error) {
	return GoalStage{}, errNotImplemented
}

// Stages returns the current stage states.
func (w *CommunityGoalWarden) Stages() []GoalStage {
	return nil
}

// Total returns the community wide accumulated contribution.
func (w *CommunityGoalWarden) Total() int64 {
	return 0
}

// PersonalTotal returns how much one player has contributed after the cap.
func (w *CommunityGoalWarden) PersonalTotal(playerID string) int64 {
	return 0
}

// Sealed reports whether every stage has been unlocked.
func (w *CommunityGoalWarden) Sealed() bool {
	return false
}

// PlayerContributionCount returns how many events of one player were recorded.
func (w *CommunityGoalWarden) PlayerContributionCount(playerID string) int {
	return 0
}

// Stats reports totals, players, events, unlocked and claimed stage counts.
func (w *CommunityGoalWarden) Stats() GoalStats {
	return GoalStats{}
}

// Snapshot exports the totals, per player totals, seen event ids, stage states
// and counters.
func (w *CommunityGoalWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole warden state from a snapshot.
func (w *CommunityGoalWarden) Restore(data []byte) error {
	return errNotImplemented
}
