package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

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
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// RegisterItem adds one carryover rule and keeps the registration order.
func (r *NewGamePlusCarryover) RegisterItem(spec ItemSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if spec.ID == "" {
		return r.reject(ErrInvalidRequest)
	}
	if _, ok := r.items[spec.ID]; ok {
		return r.reject(ErrItemExists)
	}
	if err := validateItemSpec(spec); err != nil {
		return r.reject(err)
	}

	r.items[spec.ID] = spec
	r.order = append(r.order, spec.ID)
	r.stats.Items = len(r.order)
	return nil
}

// Item returns one carryover rule.
func (r *NewGamePlusCarryover) Item(id string) (ItemSpec, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	spec, ok := r.items[id]
	return spec, ok
}

// Items returns the carryover rules in registration order.
func (r *NewGamePlusCarryover) Items() []ItemSpec {
	r.mu.Lock()
	defer r.mu.Unlock()

	items := make([]ItemSpec, 0, len(r.order))
	for _, id := range r.order {
		items = append(items, r.items[id])
	}
	return items
}

// LoadSave loads one cleared save and its backpack stacks.
func (r *NewGamePlusCarryover) LoadSave(saveID string, cycle int, stacks []ItemStack) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if saveID == "" || cycle < 1 || len(stacks) == 0 {
		return r.reject(ErrInvalidRequest)
	}
	if _, ok := r.saves[saveID]; ok {
		return r.reject(ErrSaveExists)
	}

	seen := make(map[string]struct{}, len(stacks))
	for _, stack := range stacks {
		if stack.Quantity <= 0 {
			return r.reject(ErrInvalidSave)
		}
		if _, ok := r.items[stack.ItemID]; !ok {
			return r.reject(ErrItemUnknown)
		}
		if _, ok := seen[stack.ItemID]; ok {
			return r.reject(ErrInvalidSave)
		}
		seen[stack.ItemID] = struct{}{}
	}

	r.saves[saveID] = &carryoverSave{
		saveID: saveID,
		cycle:  cycle,
		stacks: cloneStacks(stacks),
	}
	r.stats.Saves = len(r.saves)
	return nil
}

// SaveStacks returns the loaded stacks of one cleared save.
func (r *NewGamePlusCarryover) SaveStacks(saveID string) ([]ItemStack, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	save, ok := r.saves[saveID]
	if !ok {
		return nil, false
	}
	return cloneStacks(save.stacks), true
}

// Settle carries one cleared save into the next cycle exactly once.
func (r *NewGamePlusCarryover) Settle(saveID string) (CarryoverReport, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if report, ok := r.reports[saveID]; ok {
		return cloneReport(report), nil
	}
	if r.cfg.NewCurrencyCap < 0 || r.cfg.MaxStripRecords < 0 {
		return CarryoverReport{}, r.reject(ErrInvalidConfig)
	}

	save, ok := r.saves[saveID]
	if !ok {
		return CarryoverReport{}, r.reject(ErrSaveNotFound)
	}

	quantities := make(map[string]int, len(save.stacks))
	for _, stack := range save.stacks {
		quantities[stack.ItemID] = stack.Quantity
	}

	var carried []ItemStack
	var stripped []StripRecord
	currency := 0
	conversions := 0

	for _, id := range r.order {
		quantity, ok := quantities[id]
		if !ok {
			continue
		}
		spec := r.items[id]

		switch spec.Kind {
		case KindItem:
			if !spec.Inheritable {
				stripped = append(stripped, StripRecord{
					ItemID:   id,
					Quantity: quantity,
					Reason:   spec.StripReason,
				})
				if r.cfg.MaxStripRecords > 0 && len(stripped) > r.cfg.MaxStripRecords {
					return CarryoverReport{}, r.reject(ErrStripRecordLimit)
				}
				continue
			}

			kept := quantity
			if kept > spec.MaxCarry {
				kept = spec.MaxCarry
			}
			if kept > 0 {
				carried = append(carried, ItemStack{ItemID: id, Quantity: kept})
			}

		case KindCurrency:
			conversions++
			remaining := r.cfg.NewCurrencyCap - currency
			if remaining <= 0 {
				continue
			}

			converted := quantity / spec.ConvertRate
			if converted > remaining {
				converted = remaining
			}
			currency += converted
		}
	}

	report := CarryoverReport{
		SaveID:   save.saveID,
		Cycle:    save.cycle,
		Carried:  cloneStacks(carried),
		Stripped: cloneStrips(stripped),
		Currency: currency,
	}

	r.reports[saveID] = cloneReport(report)
	r.stats.Settled++
	r.stats.Carried += len(carried)
	r.stats.Stripped += len(stripped)
	r.stats.Conversions += conversions
	return cloneReport(report), nil
}

// Report returns the carryover report of one settled save.
func (r *NewGamePlusCarryover) Report(saveID string) (CarryoverReport, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	report, ok := r.reports[saveID]
	if !ok {
		return CarryoverReport{}, false
	}
	return cloneReport(report), true
}

// Stripped returns the strip records of one settled save.
func (r *NewGamePlusCarryover) Stripped(saveID string) ([]StripRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	report, ok := r.reports[saveID]
	if !ok {
		return nil, false
	}
	return cloneStrips(report.Stripped), true
}

// Stats reports registry, save and settlement counters.
func (r *NewGamePlusCarryover) Stats() CarryoverStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := r.stats
	stats.Items = len(r.order)
	stats.Saves = len(r.saves)
	return stats
}

// Snapshot exports the registry, saves, reports and counters.
func (r *NewGamePlusCarryover) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	items := make([]ItemSpec, 0, len(r.order))
	for _, id := range r.order {
		items = append(items, r.items[id])
	}

	saves := make([]snapshotSave, 0, len(r.saves))
	for _, save := range r.saves {
		saves = append(saves, snapshotSave{
			SaveID: save.saveID,
			Cycle:  save.cycle,
			Stacks: cloneStacks(save.stacks),
		})
	}
	sort.Slice(saves, func(i, j int) bool { return saves[i].SaveID < saves[j].SaveID })

	reports := make([]CarryoverReport, 0, len(r.reports))
	for _, report := range r.reports {
		reports = append(reports, cloneReport(report))
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].SaveID < reports[j].SaveID })

	data, err := json.Marshal(carryoverSnapshot{
		Version: carryoverSnapshotVersion,
		Config:  r.cfg,
		Order:   append([]string(nil), r.order...),
		Items:   items,
		Saves:   saves,
		Reports: reports,
		Stats:   r.stats,
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole carryover state from a snapshot.
func (r *NewGamePlusCarryover) Restore(data []byte) error {
	var snapshot carryoverSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != carryoverSnapshotVersion {
		return ErrBadSnapshot
	}

	items := make(map[string]ItemSpec, len(snapshot.Items))
	if len(snapshot.Order) != len(snapshot.Items) {
		return ErrBadSnapshot
	}
	for i, id := range snapshot.Order {
		spec := snapshot.Items[i]
		if id == "" || spec.ID != id {
			return ErrBadSnapshot
		}
		if err := validateItemSpec(spec); err != nil {
			return ErrBadSnapshot
		}
		if _, ok := items[id]; ok {
			return ErrBadSnapshot
		}
		items[id] = spec
	}

	saves := make(map[string]*carryoverSave, len(snapshot.Saves))
	for _, saved := range snapshot.Saves {
		if saved.SaveID == "" || saved.Cycle < 1 || len(saved.Stacks) == 0 {
			return ErrBadSnapshot
		}
		if _, ok := saves[saved.SaveID]; ok {
			return ErrBadSnapshot
		}

		seen := make(map[string]struct{}, len(saved.Stacks))
		for _, stack := range saved.Stacks {
			if stack.Quantity <= 0 {
				return ErrBadSnapshot
			}
			if _, ok := items[stack.ItemID]; !ok {
				return ErrBadSnapshot
			}
			if _, ok := seen[stack.ItemID]; ok {
				return ErrBadSnapshot
			}
			seen[stack.ItemID] = struct{}{}
		}
		saves[saved.SaveID] = &carryoverSave{
			saveID: saved.SaveID,
			cycle:  saved.Cycle,
			stacks: cloneStacks(saved.Stacks),
		}
	}

	reports := make(map[string]CarryoverReport, len(snapshot.Reports))
	for _, report := range snapshot.Reports {
		save, ok := saves[report.SaveID]
		if !ok || report.Cycle != save.cycle {
			return ErrBadSnapshot
		}
		if _, ok := reports[report.SaveID]; ok {
			return ErrBadSnapshot
		}
		reports[report.SaveID] = cloneReport(report)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.cfg = snapshot.Config
	r.items = items
	r.order = append([]string(nil), snapshot.Order...)
	r.saves = saves
	r.reports = reports
	r.stats = snapshot.Stats
	r.stats.Items = len(r.order)
	r.stats.Saves = len(r.saves)
	return nil
}

const carryoverSnapshotVersion = 1

type carryoverSnapshot struct {
	Version int               `json:"version"`
	Config  CarryoverConfig   `json:"config"`
	Order   []string          `json:"order"`
	Items   []ItemSpec        `json:"items"`
	Saves   []snapshotSave    `json:"saves"`
	Reports []CarryoverReport `json:"reports"`
	Stats   CarryoverStats    `json:"stats"`
}

type snapshotSave struct {
	SaveID string      `json:"save_id"`
	Cycle  int         `json:"cycle"`
	Stacks []ItemStack `json:"stacks"`
}

func validateItemSpec(spec ItemSpec) error {
	switch spec.Kind {
	case KindItem:
		if spec.Inheritable {
			if spec.MaxCarry < 0 {
				return ErrInvalidItem
			}
			return nil
		}
		if spec.StripReason == "" {
			return ErrInvalidItem
		}
		return nil
	case KindCurrency:
		if spec.ConvertRate < 1 {
			return ErrInvalidItem
		}
		return nil
	default:
		return ErrInvalidItem
	}
}

func cloneStacks(stacks []ItemStack) []ItemStack {
	if stacks == nil {
		return nil
	}
	cloned := make([]ItemStack, len(stacks))
	copy(cloned, stacks)
	return cloned
}

func cloneStrips(strips []StripRecord) []StripRecord {
	if strips == nil {
		return nil
	}
	cloned := make([]StripRecord, len(strips))
	copy(cloned, strips)
	return cloned
}

func cloneReport(report CarryoverReport) CarryoverReport {
	report.Carried = cloneStacks(report.Carried)
	report.Stripped = cloneStrips(report.Stripped)
	return report
}

// reject records one rejected operation and returns the original error.
// The caller must hold r.mu.
func (r *NewGamePlusCarryover) reject(err error) error {
	r.stats.Rejected++
	return err
}
