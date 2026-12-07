package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering carryover items, loading a cleared save
// and settling its carryover list.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrInvalidItem      = errors.New("invalid carryover item")
	ErrItemExists       = errors.New("carryover item already registered")
	ErrItemNotFound     = errors.New("carryover item not found")
	ErrItemUnknown      = errors.New("item not registered for carryover")
	ErrInvalidSave      = errors.New("invalid carryover save")
	ErrSaveExists       = errors.New("carryover save already loaded")
	ErrSaveNotFound     = errors.New("carryover save not found")
	ErrInvalidConfig    = errors.New("invalid carryover config")
	ErrStripRecordLimit = errors.New("strip record budget exhausted")
	ErrBadSnapshot      = errors.New("malformed carryover snapshot")
)

// Kind distinguishes stack items from currencies.
type Kind int

const (
	// KindItem is a stackable backpack item.
	KindItem Kind = iota + 1
	// KindCurrency is a currency converted at a fixed rate.
	KindCurrency
)

// CarryoverConfig carries the new-cycle currency cap and the strip record
// bound. A non-positive MaxStripRecords means no record bound.
type CarryoverConfig struct {
	NewCurrencyCap  int
	MaxStripRecords int
}

// ItemSpec declares how one item is handled by the next-cycle carryover.
type ItemSpec struct {
	ID          string
	Kind        Kind
	Inheritable bool
	MaxCarry    int
	StripReason string
	ConvertRate int
}

// ItemStack is one quantity of one item in a cleared save.
type ItemStack struct {
	ItemID   string
	Quantity int
}

// StripRecord explains one stripped stack in the carryover report.
type StripRecord struct {
	ItemID   string
	Quantity int
	Reason   string
}

// CarryoverReport is the one-shot result of carrying a cleared save into the
// next cycle.
type CarryoverReport struct {
	SaveID   string
	Cycle    int
	Carried  []ItemStack
	Stripped []StripRecord
	Currency int
}

// CarryoverStats reports carryover activity.
type CarryoverStats struct {
	Items       int
	Saves       int
	Settled     int
	Carried     int
	Stripped    int
	Conversions int
	Rejected    int
}

// NewGamePlusCarryover owns the carryover registry, loaded saves and their
// one-shot reports.
type NewGamePlusCarryover struct {
	cfg     CarryoverConfig
	items   map[string]ItemSpec
	order   []string
	saves   map[string]*carryoverSave
	reports map[string]CarryoverReport
	stats   CarryoverStats
	mu      sync.Mutex
}

type carryoverSave struct {
	saveID string
	cycle  int
	stacks []ItemStack
}

// NewNewGamePlusCarryover builds an empty carryover module with the given
// bounds.
func NewNewGamePlusCarryover(cfg CarryoverConfig) *NewGamePlusCarryover {
	return &NewGamePlusCarryover{
		cfg:     cfg,
		items:   make(map[string]ItemSpec),
		saves:   make(map[string]*carryoverSave),
		reports: make(map[string]CarryoverReport),
	}
}

// Config returns the bounds the module was built with.
func (r *NewGamePlusCarryover) Config() CarryoverConfig {
	return r.cfg
}

// RegisterItem adds one carryover rule and keeps the registration order.
func (r *NewGamePlusCarryover) RegisterItem(spec ItemSpec) error {
	return errNotImplemented
}

// Item returns one carryover rule.
func (r *NewGamePlusCarryover) Item(id string) (ItemSpec, bool) {
	return ItemSpec{}, false
}

// Items returns the carryover rules in registration order.
func (r *NewGamePlusCarryover) Items() []ItemSpec {
	return nil
}

// LoadSave loads one cleared save and its backpack stacks.
func (r *NewGamePlusCarryover) LoadSave(saveID string, cycle int, stacks []ItemStack) error {
	return errNotImplemented
}

// SaveStacks returns the loaded stacks of one cleared save.
func (r *NewGamePlusCarryover) SaveStacks(saveID string) ([]ItemStack, bool) {
	return nil, false
}

// Settle carries one cleared save into the next cycle exactly once.
func (r *NewGamePlusCarryover) Settle(saveID string) (CarryoverReport, error) {
	return CarryoverReport{}, errNotImplemented
}

// Report returns the carryover report of one settled save.
func (r *NewGamePlusCarryover) Report(saveID string) (CarryoverReport, bool) {
	return CarryoverReport{}, false
}

// Stripped returns the strip records of one settled save.
func (r *NewGamePlusCarryover) Stripped(saveID string) ([]StripRecord, bool) {
	return nil, false
}

// Stats reports registry, save and settlement counters.
func (r *NewGamePlusCarryover) Stats() CarryoverStats {
	return CarryoverStats{}
}

// Snapshot exports the registry, saves, reports and counters.
func (r *NewGamePlusCarryover) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole carryover state from a snapshot.
func (r *NewGamePlusCarryover) Restore(data []byte) error {
	return errNotImplemented
}
