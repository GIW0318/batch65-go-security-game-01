package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering quests, dispatching them, resolving
// accepts and restoring snapshots.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrQuestExists      = errors.New("quest already registered")
	ErrQuestNotFound    = errors.New("quest not found")
	ErrGroupBudget      = errors.New("exclusivity group size budget exhausted")
	ErrQuestUnavailable = errors.New("quest is not available for accept")
	ErrGroupLocked      = errors.New("exclusivity group is locked")
	ErrGroupCooling     = errors.New("exclusivity group is cooling down")
	ErrActiveBudget     = errors.New("active quest budget exhausted")
	ErrNotAccepted      = errors.New("quest is not accepted by this player")
	ErrDuplicateRequest = errors.New("request sequence already used")
	ErrBadSnapshot      = errors.New("malformed quest snapshot")
)

// QuestStatus is one state of an entry on the quest board.
type QuestStatus string

// Quest entry states.
const (
	QuestDispatchable QuestStatus = "dispatchable"
	QuestDispatched   QuestStatus = "dispatched"
	QuestLocked       QuestStatus = "locked"
	QuestAccepted     QuestStatus = "accepted"
	QuestCooling      QuestStatus = "cooling"
	QuestWithdrawn    QuestStatus = "withdrawn"
	QuestCompleted    QuestStatus = "completed"
)

// QuestConfig carries the hard budgets applied to groups and players.
type QuestConfig struct {
	MaxGroupSize       int
	CooldownFrames     int
	MaxActivePerPlayer int
}

// QuestEntry is the visible state of one quest board entry.
type QuestEntry struct {
	QuestID       string
	GroupID       string
	Status        QuestStatus
	AcceptedBy    string
	CooldownUntil int
}

// QuestStats reports the current board composition.
type QuestStats struct {
	Groups       int
	Entries      int
	Dispatchable int
	Locked       int
	Cooling      int
	Completed    int
	Active       int
}

// QuestExclusivityBroker owns the quest board, its mutual exclusion groups
// and the dispatch locks derived from accepted entries.
type QuestExclusivityBroker struct {
	cfg QuestConfig
}

// NewQuestExclusivityBroker builds an empty broker with the given budgets.
func NewQuestExclusivityBroker(cfg QuestConfig) *QuestExclusivityBroker {
	return &QuestExclusivityBroker{cfg: cfg}
}

// Config returns the budgets the broker was built with.
func (b *QuestExclusivityBroker) Config() QuestConfig {
	return b.cfg
}

// SetFrame moves the deterministic frame counter used for cooldown math.
func (b *QuestExclusivityBroker) SetFrame(frame int) error {
	return errNotImplemented
}

// Frame returns the current frame counter.
func (b *QuestExclusivityBroker) Frame() int {
	return 0
}

// RegisterQuest adds one quest entry to a mutual exclusion group, creating
// the group when needed.
func (b *QuestExclusivityBroker) RegisterQuest(questID, groupID string) error {
	return errNotImplemented
}

// Dispatch hands out every dispatchable entry in registration order and
// marks the returned quests as dispatched.
func (b *QuestExclusivityBroker) Dispatch() ([]string, error) {
	return nil, errNotImplemented
}

// Accept resolves one accept request for a player. Requests are keyed by the
// player and the request sequence number.
func (b *QuestExclusivityBroker) Accept(playerID, questID string, requestSeq int64) error {
	return errNotImplemented
}

// Abandon gives back an accepted quest and starts the group cooldown.
func (b *QuestExclusivityBroker) Abandon(playerID, questID string) error {
	return errNotImplemented
}

// Complete finishes an accepted quest and retires it from its group.
func (b *QuestExclusivityBroker) Complete(playerID, questID string) error {
	return errNotImplemented
}

// Status returns one entry by quest identifier.
func (b *QuestExclusivityBroker) Status(questID string) (QuestEntry, bool) {
	return QuestEntry{}, false
}

// Board returns the entries currently visible on the board in registration
// order.
func (b *QuestExclusivityBroker) Board() []QuestEntry {
	return nil
}

// Stats reports groups, entries, dispatchable, locked, cooling, completed and
// active counts.
func (b *QuestExclusivityBroker) Stats() QuestStats {
	return QuestStats{}
}

// Snapshot exports frame, entries, group cooldowns and request records.
func (b *QuestExclusivityBroker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole broker state from a snapshot.
func (b *QuestExclusivityBroker) Restore(data []byte) error {
	return errNotImplemented
}
