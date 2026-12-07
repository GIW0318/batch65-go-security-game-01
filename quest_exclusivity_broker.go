package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

// requestKey names one idempotent accept request inside a player namespace.
type requestKey struct {
	playerID   string
	requestSeq int64
}

// groupState holds the frame-driven cooldown deadline of one exclusivity group.
type groupState struct {
	cooldownUntil int
}

const (
	snapshotMagic   = "gsb-batch65-go-game-dev-06/quest-exclusivity-broker"
	snapshotVersion = 1
)

type snapshotFile struct {
	Magic    string            `json:"magic"`
	Version  int               `json:"version"`
	Frame    int               `json:"frame"`
	Config   QuestConfig       `json:"config"`
	Entries  []QuestEntry      `json:"entries"`
	Groups   []snapshotGroup   `json:"groups"`
	Requests []snapshotRequest `json:"requests"`
}

type snapshotGroup struct {
	GroupID       string `json:"group_id"`
	CooldownUntil int    `json:"cooldown_until"`
}

type snapshotRequest struct {
	PlayerID   string `json:"player_id"`
	RequestSeq int64  `json:"request_seq"`
	QuestID    string `json:"quest_id"`
}

// QuestExclusivityBroker owns the quest board, its mutual exclusion groups
// and the dispatch locks derived from accepted entries. Every adjudication
// runs under one mutex so a winning accept, the locking of sibling entries
// and the withdrawal of dispatched siblings commit as a single atomic step.
type QuestExclusivityBroker struct {
	cfg QuestConfig

	mu       sync.Mutex
	frame    int
	entries  []QuestEntry
	byQuest  map[string]int
	groups   map[string]*groupState
	requests map[requestKey]string
}

// NewQuestExclusivityBroker builds an empty broker with the given budgets.
func NewQuestExclusivityBroker(cfg QuestConfig) *QuestExclusivityBroker {
	return &QuestExclusivityBroker{
		cfg:      cfg,
		byQuest:  make(map[string]int),
		groups:   make(map[string]*groupState),
		requests: make(map[requestKey]string),
	}
}

// Config returns the budgets the broker was built with.
func (b *QuestExclusivityBroker) Config() QuestConfig {
	return b.cfg
}

// SetFrame moves the deterministic frame counter used for cooldown math.
func (b *QuestExclusivityBroker) SetFrame(frame int) error {
	if frame < 0 {
		return ErrInvalidRequest
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.frame = frame
	b.reconcileLocked()
	return nil
}

// Frame returns the current frame counter.
func (b *QuestExclusivityBroker) Frame() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.frame
}

// reconcileLocked applies frame-driven cooldown expiry. At the cutoff frame
// (abandon frame + CooldownFrames) every entry of the group that is still
// cooling or locked returns to the dispatchable pool; withdrawn and
// completed entries are never revived. Callers must hold b.mu.
func (b *QuestExclusivityBroker) reconcileLocked() {
	for groupID, group := range b.groups {
		if group.cooldownUntil == 0 || b.frame < group.cooldownUntil {
			continue
		}
		group.cooldownUntil = 0
		for i := range b.entries {
			entry := &b.entries[i]
			if entry.GroupID != groupID {
				continue
			}
			if entry.Status == QuestCooling || entry.Status == QuestLocked {
				entry.Status = QuestDispatchable
				entry.CooldownUntil = 0
			}
		}
	}
}

// RegisterQuest adds one quest entry to a mutual exclusion group, creating
// the group when needed.
func (b *QuestExclusivityBroker) RegisterQuest(questID, groupID string) error {
	if isBlankID(questID) || isBlankID(groupID) {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.reconcileLocked()

	if _, exists := b.byQuest[questID]; exists {
		return ErrQuestExists
	}

	memberCount := 0
	groupHeld := false
	for i := range b.entries {
		member := &b.entries[i]
		if member.GroupID != groupID {
			continue
		}
		memberCount++
		if member.Status == QuestAccepted {
			groupHeld = true
		}
	}
	if memberCount >= b.cfg.MaxGroupSize {
		return ErrGroupBudget
	}

	group, exists := b.groups[groupID]
	if !exists {
		group = &groupState{}
		b.groups[groupID] = group
	}

	status := QuestDispatchable
	if groupHeld || group.cooldownUntil > b.frame {
		status = QuestLocked
	}

	b.byQuest[questID] = len(b.entries)
	b.entries = append(b.entries, QuestEntry{
		QuestID: questID,
		GroupID: groupID,
		Status:  status,
	})
	return nil
}

// Dispatch hands out every dispatchable entry in registration order and
// marks the returned quests as dispatched.
func (b *QuestExclusivityBroker) Dispatch() ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reconcileLocked()

	dispatched := make([]string, 0)
	for i := range b.entries {
		entry := &b.entries[i]
		if entry.Status != QuestDispatchable {
			continue
		}
		entry.Status = QuestDispatched
		dispatched = append(dispatched, entry.QuestID)
	}
	return dispatched, nil
}

// Accept resolves one accept request for a player. Requests are keyed by the
// player and the request sequence number; the whole group cascade commits in
// the same critical section as the winning accept.
func (b *QuestExclusivityBroker) Accept(playerID, questID string, requestSeq int64) error {
	if isBlankID(playerID) || isBlankID(questID) || requestSeq <= 0 {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.reconcileLocked()

	index, exists := b.byQuest[questID]
	if !exists {
		return ErrQuestNotFound
	}
	entry := &b.entries[index]

	key := requestKey{playerID: playerID, requestSeq: requestSeq}
	if recordedQuest, seen := b.requests[key]; seen {
		if recordedQuest == questID {
			return nil
		}
		return ErrDuplicateRequest
	}

	group := b.groups[entry.GroupID]
	if group != nil && group.cooldownUntil > b.frame {
		return ErrGroupCooling
	}

	switch entry.Status {
	case QuestLocked:
		return ErrGroupLocked
	case QuestDispatched:
		// The entry is on the board and ready to be adjudicated.
	default:
		return ErrQuestUnavailable
	}

	active := 0
	for i := range b.entries {
		held := &b.entries[i]
		if held.Status == QuestAccepted && held.AcceptedBy == playerID {
			active++
		}
	}
	if active >= b.cfg.MaxActivePerPlayer {
		return ErrActiveBudget
	}

	// Single adjudication point: win the quest and settle every sibling in
	// the same group before the mutex is released, so no group can ever show
	// two concurrently acceptable entries.
	entry.Status = QuestAccepted
	entry.AcceptedBy = playerID

	for i := range b.entries {
		sibling := &b.entries[i]
		if sibling.GroupID != entry.GroupID || sibling.QuestID == questID {
			continue
		}
		switch sibling.Status {
		case QuestDispatchable:
			sibling.Status = QuestLocked
		case QuestDispatched:
			sibling.Status = QuestWithdrawn
		}
	}

	b.requests[key] = questID
	return nil
}

// Abandon gives back an accepted quest and starts the group cooldown.
func (b *QuestExclusivityBroker) Abandon(playerID, questID string) error {
	if isBlankID(playerID) || isBlankID(questID) {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.reconcileLocked()

	index, exists := b.byQuest[questID]
	if !exists {
		return ErrQuestNotFound
	}
	entry := &b.entries[index]
	if entry.Status != QuestAccepted || entry.AcceptedBy != playerID {
		return ErrNotAccepted
	}

	cutoff := b.frame + b.cfg.CooldownFrames
	entry.Status = QuestCooling
	entry.AcceptedBy = ""
	entry.CooldownUntil = cutoff
	if group, ok := b.groups[entry.GroupID]; ok {
		group.cooldownUntil = cutoff
	}
	return nil
}

// Complete finishes an accepted quest and retires it from its group,
// releasing the entries that were held locked by this group.
func (b *QuestExclusivityBroker) Complete(playerID, questID string) error {
	if isBlankID(playerID) || isBlankID(questID) {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.reconcileLocked()

	index, exists := b.byQuest[questID]
	if !exists {
		return ErrQuestNotFound
	}
	entry := &b.entries[index]
	if entry.Status != QuestAccepted || entry.AcceptedBy != playerID {
		return ErrNotAccepted
	}

	groupID := entry.GroupID
	entry.Status = QuestCompleted
	entry.AcceptedBy = ""
	entry.CooldownUntil = 0

	for i := range b.entries {
		sibling := &b.entries[i]
		if sibling.GroupID != groupID || sibling.Status != QuestLocked {
			continue
		}
		sibling.Status = QuestDispatchable
		sibling.CooldownUntil = 0
	}
	return nil
}

// Status returns one entry by quest identifier.
func (b *QuestExclusivityBroker) Status(questID string) (QuestEntry, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reconcileLocked()

	index, ok := b.byQuest[questID]
	if !ok {
		return QuestEntry{}, false
	}
	return b.entries[index], true
}

// Board returns every entry in registration order.
func (b *QuestExclusivityBroker) Board() []QuestEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reconcileLocked()

	board := make([]QuestEntry, len(b.entries))
	copy(board, b.entries)
	return board
}

// Stats reports groups, entries, dispatchable, locked, cooling, completed and
// active counts.
func (b *QuestExclusivityBroker) Stats() QuestStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reconcileLocked()

	stats := QuestStats{Groups: len(b.groups), Entries: len(b.entries)}
	for i := range b.entries {
		switch b.entries[i].Status {
		case QuestDispatchable:
			stats.Dispatchable++
		case QuestLocked:
			stats.Locked++
		case QuestCooling:
			stats.Cooling++
		case QuestCompleted:
			stats.Completed++
		case QuestAccepted:
			stats.Active++
		}
	}
	return stats
}

// Snapshot exports frame, entries, group cooldowns and request records.
func (b *QuestExclusivityBroker) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reconcileLocked()

	snapshot := snapshotFile{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Frame:    b.frame,
		Config:   b.cfg,
		Entries:  make([]QuestEntry, len(b.entries)),
		Groups:   make([]snapshotGroup, 0, len(b.groups)),
		Requests: make([]snapshotRequest, 0, len(b.requests)),
	}
	copy(snapshot.Entries, b.entries)

	for groupID, group := range b.groups {
		snapshot.Groups = append(snapshot.Groups, snapshotGroup{
			GroupID:       groupID,
			CooldownUntil: group.cooldownUntil,
		})
	}
	sort.Slice(snapshot.Groups, func(i, j int) bool {
		return snapshot.Groups[i].GroupID < snapshot.Groups[j].GroupID
	})

	for key, questID := range b.requests {
		snapshot.Requests = append(snapshot.Requests, snapshotRequest{
			PlayerID:   key.playerID,
			RequestSeq: key.requestSeq,
			QuestID:    questID,
		})
	}
	sort.Slice(snapshot.Requests, func(i, j int) bool {
		left := snapshot.Requests[i]
		right := snapshot.Requests[j]
		if left.PlayerID != right.PlayerID {
			return left.PlayerID < right.PlayerID
		}
		return left.RequestSeq < right.RequestSeq
	})

	payload, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// Restore replaces the whole broker state from a snapshot. Any
// unrecognizable payload is rejected with ErrBadSnapshot and leaves the
// current state untouched.
func (b *QuestExclusivityBroker) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion || snapshot.Frame < 0 {
		return ErrBadSnapshot
	}

	entries := make([]QuestEntry, len(snapshot.Entries))
	copy(entries, snapshot.Entries)
	byQuest := make(map[string]int, len(entries))
	for i, entry := range entries {
		if entry.QuestID == "" || entry.GroupID == "" || entry.CooldownUntil < 0 {
			return ErrBadSnapshot
		}
		if !isKnownStatus(entry.Status) {
			return ErrBadSnapshot
		}
		if _, duplicate := byQuest[entry.QuestID]; duplicate {
			return ErrBadSnapshot
		}
		byQuest[entry.QuestID] = i
	}

	groups := make(map[string]*groupState, len(snapshot.Groups))
	for _, group := range snapshot.Groups {
		if group.GroupID == "" || group.CooldownUntil < 0 {
			return ErrBadSnapshot
		}
		if _, duplicate := groups[group.GroupID]; duplicate {
			return ErrBadSnapshot
		}
		groups[group.GroupID] = &groupState{cooldownUntil: group.CooldownUntil}
	}
	for _, entry := range entries {
		if _, ok := groups[entry.GroupID]; !ok {
			return ErrBadSnapshot
		}
	}

	requests := make(map[requestKey]string, len(snapshot.Requests))
	for _, record := range snapshot.Requests {
		if record.PlayerID == "" || record.RequestSeq <= 0 || record.QuestID == "" {
			return ErrBadSnapshot
		}
		if _, ok := byQuest[record.QuestID]; !ok {
			return ErrBadSnapshot
		}
		key := requestKey{playerID: record.PlayerID, requestSeq: record.RequestSeq}
		if _, duplicate := requests[key]; duplicate {
			return ErrBadSnapshot
		}
		requests[key] = record.QuestID
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.frame = snapshot.Frame
	b.entries = entries
	b.byQuest = byQuest
	b.groups = groups
	b.requests = requests
	b.reconcileLocked()
	return nil
}

func isBlankID(id string) bool {
	return strings.TrimSpace(id) == ""
}

func isKnownStatus(status QuestStatus) bool {
	switch status {
	case QuestDispatchable, QuestDispatched, QuestLocked, QuestAccepted,
		QuestCooling, QuestWithdrawn, QuestCompleted:
		return true
	default:
		return false
	}
}
