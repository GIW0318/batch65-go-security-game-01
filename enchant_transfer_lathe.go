package task

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while binding enchants, starting a transfer and settling it.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrEquipmentExists   = errors.New("equipment already registered")
	ErrEquipmentNotFound = errors.New("equipment not found")
	ErrSlotOccupied      = errors.New("enchant slot already occupied")
	ErrSlotBudget        = errors.New("enchant slot budget exhausted")
	ErrNoEnchant         = errors.New("no enchant in the source slot")
	ErrBindingMismatch   = errors.New("equipment is bound to another player")
	ErrEquipmentLocked   = errors.New("equipment is locked")
	ErrTransferLimit     = errors.New("transfer chain limit reached")
	ErrSlotConflict      = errors.New("target slot holds an exclusive enchant")
	ErrTransferUnknown   = errors.New("transfer request not found")
	ErrDuplicateRequest  = errors.New("request sequence already used")
	ErrBadSnapshot       = errors.New("malformed lathe snapshot")
)

// TransferConfig carries the hard bounds and decay parameters of the lathe.
type TransferConfig struct {
	SlotBudget       int
	MaxRank          int
	DecayPerRank     int
	DecayPerTransfer int
	MinStrength      int
	MaxTransferChain int
}

// Enchantment is one enchant instance carried by an equipment slot.
type Enchantment struct {
	EnchantID   string
	Rank        int
	Strength    int
	Extractions int
}

// Equipment is one piece of gear with its enchant slots and binding.
type Equipment struct {
	ItemID   string
	BoundTo  string
	Locked   bool
	Enchants map[string]Enchantment
}

// TransferPreview is the state of one started but not yet committed transfer.
type TransferPreview struct {
	RequestSeq   int64
	PlayerID     string
	SourceItemID string
	SourceSlot   string
	TargetItemID string
	TargetSlot   string
	EnchantID    string
	Rank         int
	Strength     int
	Extractions  int
}

// TransferResult reports the committed enchant plus the stripped target one.
type TransferResult struct {
	Preview  TransferPreview
	Stripped *Enchantment
}

// LatheStats reports the lathe occupancy.
type LatheStats struct {
	Equipment int
	Enchants  int
	Pending   int
	Transfers int
	Conflicts int
}

type transferStatus uint8

const (
	requestPending transferStatus = iota + 1
	requestCommitted
	requestCancelled
	requestAborted
)

type transferRequest struct {
	preview  TransferPreview
	original Enchantment
	status   transferStatus
	result   TransferResult
}

// EnchantTransferLathe owns equipment, their enchants and the two-phase
// transfer requests.
type EnchantTransferLathe struct {
	cfg TransferConfig

	mu        sync.Mutex
	equipment map[string]*Equipment
	requests  map[int64]*transferRequest
	transfers int
	conflicts int
}

// NewEnchantTransferLathe builds an empty lathe with the given configuration.
func NewEnchantTransferLathe(cfg TransferConfig) *EnchantTransferLathe {
	return &EnchantTransferLathe{
		cfg:       cfg,
		equipment: make(map[string]*Equipment),
		requests:  make(map[int64]*transferRequest),
	}
}

// Config returns the configuration the lathe was built with.
func (l *EnchantTransferLathe) Config() TransferConfig {
	return l.cfg
}

// RegisterEquipment adds one piece of equipment bound to a player.
func (l *EnchantTransferLathe) RegisterEquipment(itemID, ownerID string) error {
	if !isNonBlank(itemID) || !isNonBlank(ownerID) {
		return ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if _, ok := l.equipment[itemID]; ok {
		return ErrEquipmentExists
	}
	l.equipment[itemID] = &Equipment{
		ItemID:   itemID,
		BoundTo:  ownerID,
		Enchants: make(map[string]Enchantment),
	}
	return nil
}

// Equip places one enchant into an empty slot of a registered equipment.
func (l *EnchantTransferLathe) Equip(itemID, slot string, enchant Enchantment) error {
	if !isNonBlank(itemID) || !isNonBlank(slot) || !l.validEnchant(enchant) {
		return ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	equipment, ok := l.equipment[itemID]
	if !ok {
		return ErrEquipmentNotFound
	}
	if equipment.Locked {
		return ErrEquipmentLocked
	}
	if _, occupied := equipment.Enchants[slot]; occupied {
		return ErrSlotOccupied
	}
	if len(equipment.Enchants) >= l.slotBudget() {
		return ErrSlotBudget
	}
	equipment.Enchants[slot] = enchant
	return nil
}

// Inspect returns one equipment by identifier.
func (l *EnchantTransferLathe) Inspect(itemID string) (Equipment, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	equipment, ok := l.equipment[itemID]
	if !ok {
		return Equipment{}, false
	}
	return copyEquipment(equipment), true
}

// BeginTransfer validates a transfer, settles the extraction decay and locks
// the source equipment.
func (l *EnchantTransferLathe) BeginTransfer(requestSeq int64, playerID, sourceItemID, sourceSlot, targetItemID, targetSlot string) (TransferPreview, error) {
	if requestSeq <= 0 ||
		!isNonBlank(playerID) ||
		!isNonBlank(sourceItemID) ||
		!isNonBlank(sourceSlot) ||
		!isNonBlank(targetItemID) ||
		!isNonBlank(targetSlot) {
		return TransferPreview{}, ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if request, ok := l.requests[requestSeq]; ok {
		if sameTransferParams(request.preview, playerID, sourceItemID, sourceSlot, targetItemID, targetSlot) {
			return request.preview, nil
		}
		return TransferPreview{}, ErrDuplicateRequest
	}

	source, ok := l.equipment[sourceItemID]
	if !ok {
		return TransferPreview{}, ErrEquipmentNotFound
	}
	target, ok := l.equipment[targetItemID]
	if !ok {
		return TransferPreview{}, ErrEquipmentNotFound
	}
	if source.BoundTo != playerID || target.BoundTo != playerID {
		return TransferPreview{}, ErrBindingMismatch
	}
	if source.Locked {
		return TransferPreview{}, ErrEquipmentLocked
	}

	enchant, ok := source.Enchants[sourceSlot]
	if !ok {
		return TransferPreview{}, ErrNoEnchant
	}
	if enchant.Extractions >= l.cfg.MaxTransferChain {
		return TransferPreview{}, ErrTransferLimit
	}

	targetEnchant, targetOccupied := target.Enchants[targetSlot]
	if targetOccupied && targetEnchant.EnchantID != enchant.EnchantID {
		l.conflicts++
		return TransferPreview{}, ErrSlotConflict
	}
	if !targetOccupied && l.targetSlotWouldExceedBudget(source, target, sourceItemID, targetItemID, sourceSlot, targetSlot) {
		return TransferPreview{}, ErrSlotBudget
	}

	retained := enchant.Strength -
		enchant.Rank*l.cfg.DecayPerRank -
		enchant.Extractions*l.cfg.DecayPerTransfer
	if retained < l.cfg.MinStrength {
		retained = l.cfg.MinStrength
	}

	preview := TransferPreview{
		RequestSeq:   requestSeq,
		PlayerID:     playerID,
		SourceItemID: sourceItemID,
		SourceSlot:   sourceSlot,
		TargetItemID: targetItemID,
		TargetSlot:   targetSlot,
		EnchantID:    enchant.EnchantID,
		Rank:         enchant.Rank,
		Strength:     retained,
		Extractions:  enchant.Extractions,
	}

	l.requests[requestSeq] = &transferRequest{
		preview:  preview,
		original: enchant,
		status:   requestPending,
	}

	delete(source.Enchants, sourceSlot)
	source.Locked = true
	return preview, nil
}

// CommitTransfer writes a started transfer into the target slot, rolling the
// source back when the target conflicts.
func (l *EnchantTransferLathe) CommitTransfer(requestSeq int64) (TransferResult, error) {
	if requestSeq <= 0 {
		return TransferResult{}, ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	request, ok := l.requests[requestSeq]
	if !ok {
		return TransferResult{}, ErrTransferUnknown
	}
	switch request.status {
	case requestCommitted:
		return request.result, nil
	case requestPending:
	default:
		return TransferResult{}, ErrTransferUnknown
	}

	source, ok := l.equipment[request.preview.SourceItemID]
	if !ok {
		l.abortRequest(request)
		return TransferResult{}, ErrEquipmentNotFound
	}
	target, ok := l.equipment[request.preview.TargetItemID]
	if !ok {
		l.rollbackRequest(request, requestAborted)
		return TransferResult{}, ErrEquipmentNotFound
	}

	existing, occupied := target.Enchants[request.preview.TargetSlot]
	if occupied && existing.EnchantID != request.preview.EnchantID {
		l.conflicts++
		l.rollbackRequest(request, requestAborted)
		return TransferResult{}, ErrSlotConflict
	}
	if !occupied && len(target.Enchants) >= l.slotBudget() {
		l.rollbackRequest(request, requestAborted)
		return TransferResult{}, ErrSlotBudget
	}

	var stripped *Enchantment
	if occupied {
		old := existing
		stripped = &old
	}
	target.Enchants[request.preview.TargetSlot] = Enchantment{
		EnchantID:   request.preview.EnchantID,
		Rank:        request.preview.Rank,
		Strength:    request.preview.Strength,
		Extractions: request.preview.Extractions + 1,
	}
	delete(source.Enchants, request.preview.SourceSlot)

	source.Locked = false
	request.status = requestCommitted
	request.result = TransferResult{
		Preview:  request.preview,
		Stripped: stripped,
	}
	l.transfers++
	return request.result, nil
}

// CancelTransfer restores the source enchant of a started transfer.
func (l *EnchantTransferLathe) CancelTransfer(requestSeq int64) error {
	if requestSeq <= 0 {
		return ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	request, ok := l.requests[requestSeq]
	if !ok || request.status != requestPending {
		return ErrTransferUnknown
	}
	l.rollbackRequest(request, requestCancelled)
	return nil
}

// Pending returns one started but not yet committed transfer.
func (l *EnchantTransferLathe) Pending(requestSeq int64) (TransferPreview, bool) {
	if requestSeq <= 0 {
		return TransferPreview{}, false
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	request, ok := l.requests[requestSeq]
	if !ok || request.status != requestPending {
		return TransferPreview{}, false
	}
	return request.preview, true
}

// Stats reports equipment, enchant, pending and settlement counts.
func (l *EnchantTransferLathe) Stats() LatheStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	stats := LatheStats{
		Equipment: len(l.equipment),
		Transfers: l.transfers,
		Conflicts: l.conflicts,
	}
	for _, equipment := range l.equipment {
		stats.Enchants += len(equipment.Enchants)
	}
	for _, request := range l.requests {
		if request.status == requestPending {
			stats.Pending++
		}
	}
	return stats
}

const latheSnapshotVersion = "enchant-transfer-lathe/v1"

type snapshotRequest struct {
	Preview  TransferPreview `json:"preview"`
	Original Enchantment     `json:"original"`
	Status   transferStatus  `json:"status"`
	Result   TransferResult  `json:"result"`
}

type latheSnapshot struct {
	Version   string                     `json:"version"`
	Equipment map[string]Equipment       `json:"equipment"`
	Requests  map[string]snapshotRequest `json:"requests"`
	Transfers int                        `json:"transfers"`
	Conflicts int                        `json:"conflicts"`
}

// Snapshot exports equipment, enchants, locks and pending transfers.
func (l *EnchantTransferLathe) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snapshot := latheSnapshot{
		Version:   latheSnapshotVersion,
		Equipment: make(map[string]Equipment, len(l.equipment)),
		Requests:  make(map[string]snapshotRequest, len(l.requests)),
		Transfers: l.transfers,
		Conflicts: l.conflicts,
	}
	for itemID, equipment := range l.equipment {
		snapshot.Equipment[itemID] = copyEquipment(equipment)
	}
	for requestSeq, request := range l.requests {
		snapshot.Requests[strconv.FormatInt(requestSeq, 10)] = snapshotRequest{
			Preview:  request.preview,
			Original: request.original,
			Status:   request.status,
			Result:   request.result,
		}
	}

	return json.Marshal(snapshot)
}

// Restore replaces the whole lathe state from a snapshot.
func (l *EnchantTransferLathe) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot latheSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != latheSnapshotVersion ||
		snapshot.Equipment == nil ||
		snapshot.Requests == nil ||
		snapshot.Transfers < 0 ||
		snapshot.Conflicts < 0 {
		return ErrBadSnapshot
	}

	equipment := make(map[string]*Equipment, len(snapshot.Equipment))
	for itemID, stored := range snapshot.Equipment {
		if !isNonBlank(itemID) || !isNonBlank(stored.ItemID) || itemID != stored.ItemID || !isNonBlank(stored.BoundTo) {
			return ErrBadSnapshot
		}
		restored := stored
		restored.Enchants = make(map[string]Enchantment, len(stored.Enchants))
		for slot, enchant := range stored.Enchants {
			if !isNonBlank(slot) || !l.validEnchant(enchant) {
				return ErrBadSnapshot
			}
			restored.Enchants[slot] = enchant
		}
		if len(restored.Enchants) > l.slotBudget() {
			return ErrBadSnapshot
		}
		equipment[itemID] = &restored
	}

	requests := make(map[int64]*transferRequest, len(snapshot.Requests))
	pendingSources := make(map[string]bool)
	for key, stored := range snapshot.Requests {
		requestSeq, err := strconv.ParseInt(key, 10, 64)
		if err != nil || requestSeq <= 0 || stored.Preview.RequestSeq != requestSeq {
			return ErrBadSnapshot
		}
		if !l.validSnapshotRequest(stored) {
			return ErrBadSnapshot
		}
		source, ok := equipment[stored.Preview.SourceItemID]
		if !ok {
			return ErrBadSnapshot
		}
		target, ok := equipment[stored.Preview.TargetItemID]
		if !ok {
			return ErrBadSnapshot
		}
		if source.BoundTo != stored.Preview.PlayerID || target.BoundTo != stored.Preview.PlayerID {
			return ErrBadSnapshot
		}
		if stored.Status == requestPending {
			if !source.Locked {
				return ErrBadSnapshot
			}
			if pendingSources[stored.Preview.SourceItemID] {
				return ErrBadSnapshot
			}
			pendingSources[stored.Preview.SourceItemID] = true
			if _, occupied := source.Enchants[stored.Preview.SourceSlot]; occupied {
				return ErrBadSnapshot
			}
			if stored.Original.Extractions >= l.cfg.MaxTransferChain {
				return ErrBadSnapshot
			}
			if stored.Preview.Extractions != stored.Original.Extractions {
				return ErrBadSnapshot
			}
			retained := stored.Original.Strength -
				stored.Original.Rank*l.cfg.DecayPerRank -
				stored.Original.Extractions*l.cfg.DecayPerTransfer
			if retained < l.cfg.MinStrength {
				retained = l.cfg.MinStrength
			}
			if stored.Preview.Strength != retained {
				return ErrBadSnapshot
			}
		}
		requests[requestSeq] = &transferRequest{
			preview:  stored.Preview,
			original: stored.Original,
			status:   stored.Status,
			result:   stored.Result,
		}
	}
	for itemID, stored := range equipment {
		if stored.Locked && !pendingSources[itemID] {
			return ErrBadSnapshot
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.equipment = equipment
	l.requests = requests
	l.transfers = snapshot.Transfers
	l.conflicts = snapshot.Conflicts
	return nil
}

func (l *EnchantTransferLathe) slotBudget() int {
	if l.cfg.SlotBudget < 0 {
		return 0
	}
	return l.cfg.SlotBudget
}

func (l *EnchantTransferLathe) validEnchant(enchant Enchantment) bool {
	return isNonBlank(enchant.EnchantID) &&
		enchant.Rank >= 1 &&
		enchant.Rank <= l.cfg.MaxRank &&
		enchant.Strength > 0 &&
		enchant.Extractions >= 0
}

func (l *EnchantTransferLathe) validSnapshotRequest(stored snapshotRequest) bool {
	if stored.Status < requestPending || stored.Status > requestAborted {
		return false
	}
	preview := stored.Preview
	if !isNonBlank(preview.PlayerID) ||
		!isNonBlank(preview.SourceItemID) ||
		!isNonBlank(preview.SourceSlot) ||
		!isNonBlank(preview.TargetItemID) ||
		!isNonBlank(preview.TargetSlot) ||
		!isNonBlank(preview.EnchantID) ||
		preview.Rank < 1 ||
		preview.Rank > l.cfg.MaxRank ||
		preview.Strength <= 0 ||
		preview.Extractions < 0 {
		return false
	}
	original := stored.Original
	if !l.validEnchant(original) ||
		original.EnchantID != preview.EnchantID ||
		original.Rank != preview.Rank {
		return false
	}
	if stored.Status == requestCommitted {
		if stored.Result.Preview != preview {
			return false
		}
		if stored.Result.Stripped != nil && !l.validEnchant(*stored.Result.Stripped) {
			return false
		}
	}
	return true
}

func (l *EnchantTransferLathe) targetSlotWouldExceedBudget(source, target *Equipment, sourceItemID, targetItemID, sourceSlot, targetSlot string) bool {
	slots := len(target.Enchants)
	if sourceItemID == targetItemID {
		if _, sourceOccupied := source.Enchants[sourceSlot]; sourceOccupied {
			slots--
		}
	}
	return slots >= l.slotBudget()
}

func (l *EnchantTransferLathe) rollbackRequest(request *transferRequest, status transferStatus) {
	if source, ok := l.equipment[request.preview.SourceItemID]; ok {
		if source.Enchants == nil {
			source.Enchants = make(map[string]Enchantment)
		}
		source.Enchants[request.preview.SourceSlot] = request.original
		source.Locked = false
	}
	request.status = status
}

func (l *EnchantTransferLathe) abortRequest(request *transferRequest) {
	request.status = requestAborted
}

func sameTransferParams(preview TransferPreview, playerID, sourceItemID, sourceSlot, targetItemID, targetSlot string) bool {
	return preview.PlayerID == playerID &&
		preview.SourceItemID == sourceItemID &&
		preview.SourceSlot == sourceSlot &&
		preview.TargetItemID == targetItemID &&
		preview.TargetSlot == targetSlot
}

func copyEquipment(equipment *Equipment) Equipment {
	copied := *equipment
	copied.Enchants = make(map[string]Enchantment, len(equipment.Enchants))
	for slot, enchant := range equipment.Enchants {
		copied.Enchants[slot] = enchant
	}
	return copied
}

func isNonBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}
