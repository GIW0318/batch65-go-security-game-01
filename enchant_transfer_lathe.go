package task

import "errors"

var errNotImplemented = errors.New("not implemented")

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

// EnchantTransferLathe owns equipment, their enchants and the two-phase
// transfer requests.
type EnchantTransferLathe struct {
	cfg TransferConfig
}

// NewEnchantTransferLathe builds an empty lathe with the given configuration.
func NewEnchantTransferLathe(cfg TransferConfig) *EnchantTransferLathe {
	return &EnchantTransferLathe{cfg: cfg}
}

// Config returns the configuration the lathe was built with.
func (l *EnchantTransferLathe) Config() TransferConfig {
	return l.cfg
}

// RegisterEquipment adds one piece of equipment bound to a player.
func (l *EnchantTransferLathe) RegisterEquipment(itemID, ownerID string) error {
	return errNotImplemented
}

// Equip places one enchant into an empty slot of a registered equipment.
func (l *EnchantTransferLathe) Equip(itemID, slot string, enchant Enchantment) error {
	return errNotImplemented
}

// Inspect returns one equipment by identifier.
func (l *EnchantTransferLathe) Inspect(itemID string) (Equipment, bool) {
	return Equipment{}, false
}

// BeginTransfer validates a transfer, settles the extraction decay and locks
// the source equipment.
func (l *EnchantTransferLathe) BeginTransfer(requestSeq int64, playerID, sourceItemID, sourceSlot, targetItemID, targetSlot string) (TransferPreview, error) {
	return TransferPreview{}, errNotImplemented
}

// CommitTransfer writes a started transfer into the target slot, rolling the
// source back when the target conflicts.
func (l *EnchantTransferLathe) CommitTransfer(requestSeq int64) (TransferResult, error) {
	return TransferResult{}, errNotImplemented
}

// CancelTransfer restores the source enchant of a started transfer.
func (l *EnchantTransferLathe) CancelTransfer(requestSeq int64) error {
	return errNotImplemented
}

// Pending returns one started but not yet committed transfer.
func (l *EnchantTransferLathe) Pending(requestSeq int64) (TransferPreview, bool) {
	return TransferPreview{}, false
}

// Stats reports equipment, enchant, pending and settlement counts.
func (l *EnchantTransferLathe) Stats() LatheStats {
	return LatheStats{}
}

// Snapshot exports equipment, enchants, locks and pending transfers.
func (l *EnchantTransferLathe) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole lathe state from a snapshot.
func (l *EnchantTransferLathe) Restore(data []byte) error {
	return errNotImplemented
}
