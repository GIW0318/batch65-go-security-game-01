package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Errors reported while selling items into the buyback rack, while pricing
// them and while buying them back.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrInvalidConfig  = errors.New("invalid buyback config")
	ErrEntryNotFound  = errors.New("buyback entry not found")
	ErrEntryBought    = errors.New("buyback entry already bought")
	ErrEntryExpired   = errors.New("buyback entry expired")
	ErrEntryEvicted   = errors.New("buyback entry evicted")
	ErrBadSnapshot    = errors.New("malformed buyback snapshot")
)

// EntryStatus is the lifecycle stage of one buyback entry.
type EntryStatus int

const (
	// EntryOnRack means the entry can still be bought back.
	EntryOnRack EntryStatus = iota + 1
	// EntryBought means the entry was already bought back.
	EntryBought
	// EntryExpired means the entry outlived the hold window.
	EntryExpired
	// EntryEvicted means the entry was pushed out by a full rack.
	EntryEvicted
)

// String returns the entry status name.
func (s EntryStatus) String() string {
	switch s {
	case EntryOnRack:
		return "on-rack"
	case EntryBought:
		return "bought"
	case EntryExpired:
		return "expired"
	case EntryEvicted:
		return "evicted"
	default:
		return "unknown"
	}
}

// RackConfig carries the rack size, the price floor and the hold window.
type RackConfig struct {
	Slots         int
	FloorPrice    int
	MaxHoldFrames int
}

// SaleRequest records one item sold to the vendor.
type SaleRequest struct {
	RequestID string
	ItemID    string
	Price     int
	Frame     int
}

// RackEntry is one item waiting in the buyback rack.
type RackEntry struct {
	RequestID   string
	ItemID      string
	Price       int
	SaleFrame   int
	ExpireFrame int
	Slot        int
	Status      EntryStatus
}

// Receipt is the result of one buyback.
type Receipt struct {
	RequestID string
	ItemID    string
	Paid      int
	Frame     int
}

// RackStatus reports the rack occupancy at one frame.
type RackStatus struct {
	Slots    int
	Occupied int
	Records  int
}

// RackStats reports buyback rack activity.
type RackStats struct {
	Sold     int
	Bought   int
	Expired  int
	Evicted  int
	Rejected int
}

// VendorBuybackRack owns the buyback entries, the slot table and the price
// rules of one vendor.
type VendorBuybackRack struct {
	cfg     RackConfig
	entries map[string]*RackEntry
	slots   map[int]string
	stats   RackStats
	mu      sync.Mutex
}

type rackSnapshot struct {
	Version int                  `json:"version"`
	Config  RackConfig           `json:"config"`
	Entries map[string]RackEntry `json:"entries"`
	Slots   map[int]string       `json:"slots"`
	Stats   RackStats            `json:"stats"`
}

const snapshotVersion = 1

// NewVendorBuybackRack builds an empty rack with the given bounds.
func NewVendorBuybackRack(cfg RackConfig) *VendorBuybackRack {
	return &VendorBuybackRack{
		cfg:     cfg,
		entries: make(map[string]*RackEntry),
		slots:   make(map[int]string),
	}
}

// Config returns the bounds the rack was built with.
func (r *VendorBuybackRack) Config() RackConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// Sell puts one sold item into the rack, evicting the oldest entry when the
// rack is full.
func (r *VendorBuybackRack) Sell(req SaleRequest) (RackEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !validConfig(r.cfg) {
		r.stats.Rejected++
		return RackEntry{}, ErrInvalidConfig
	}
	if req.RequestID == "" || req.ItemID == "" || req.Price <= 0 || req.Frame < 0 {
		r.stats.Rejected++
		return RackEntry{}, ErrInvalidRequest
	}

	if existing, ok := r.entries[req.RequestID]; ok {
		return cloneEntry(existing), nil
	}

	entry := &RackEntry{
		RequestID:   req.RequestID,
		ItemID:      req.ItemID,
		Price:       req.Price,
		SaleFrame:   req.Frame,
		ExpireFrame: expiryFrame(req.Frame, r.cfg.MaxHoldFrames),
		Status:      EntryOnRack,
	}

	slot, ok := r.freeSlotLocked()
	if !ok {
		var oldest *RackEntry
		slot, oldest = r.oldestSlotLocked()
		entry.Slot = slot
		if entryComesBefore(entry, oldest) {
			// The late arrival is older than every entry already on the rack.
			// Evict it immediately so concurrent submissions have the same
			// result regardless of their arrival order.
			entry.Status = EntryEvicted
			r.entries[entry.RequestID] = entry
			r.stats.Sold++
			r.stats.Evicted++
			return cloneEntry(entry), nil
		}
		oldest.Status = EntryEvicted
		delete(r.slots, oldest.Slot)
		r.stats.Evicted++
	}

	entry.Slot = slot
	r.entries[entry.RequestID] = entry
	r.slots[slot] = entry.RequestID
	r.stats.Sold++

	return cloneEntry(entry), nil
}

// Query returns one live rack entry after clearing expired entries.
func (r *VendorBuybackRack) Query(requestID string, frame int) (RackEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if frame < 0 {
		return RackEntry{}, ErrInvalidRequest
	}
	r.expireLocked(frame)

	entry, ok := r.entries[requestID]
	if !ok {
		return RackEntry{}, ErrEntryNotFound
	}
	if err := entryStatusError(entry, frame); err != nil {
		return RackEntry{}, err
	}
	return cloneEntry(entry), nil
}

// Quote returns the buyback price of one live entry at the given frame.
func (r *VendorBuybackRack) Quote(requestID string, frame int) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if frame < 0 {
		return 0, ErrInvalidRequest
	}
	r.expireLocked(frame)

	entry, ok := r.entries[requestID]
	if !ok {
		return 0, ErrEntryNotFound
	}
	if err := entryStatusError(entry, frame); err != nil {
		return 0, err
	}
	return r.priceLocked(entry, frame), nil
}

// Buyback buys one live entry back and releases its slot.
func (r *VendorBuybackRack) Buyback(requestID string, frame int) (Receipt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if frame < 0 {
		return Receipt{}, ErrInvalidRequest
	}
	r.expireLocked(frame)

	entry, ok := r.entries[requestID]
	if !ok {
		return Receipt{}, ErrEntryNotFound
	}
	if err := entryStatusError(entry, frame); err != nil {
		return Receipt{}, err
	}

	paid := r.priceLocked(entry, frame)
	entry.Status = EntryBought
	delete(r.slots, entry.Slot)
	r.stats.Bought++

	return Receipt{
		RequestID: entry.RequestID,
		ItemID:    entry.ItemID,
		Paid:      paid,
		Frame:     frame,
	}, nil
}

// Entries returns every live entry after clearing expired entries.
func (r *VendorBuybackRack) Entries(frame int) []RackEntry {
	r.mu.Lock()
	defer r.mu.Unlock()

	if frame >= 0 {
		r.expireLocked(frame)
	}

	entries := make([]RackEntry, 0, len(r.slots))
	for _, requestID := range r.slots {
		entry := r.entries[requestID]
		if entry != nil && entry.Status == EntryOnRack {
			entries = append(entries, *entry)
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].SaleFrame != entries[j].SaleFrame {
			return entries[i].SaleFrame < entries[j].SaleFrame
		}
		return entries[i].RequestID < entries[j].RequestID
	})
	return entries
}

// Occupancy reports the rack occupancy at the given frame.
func (r *VendorBuybackRack) Occupancy(frame int) RackStatus {
	r.mu.Lock()
	defer r.mu.Unlock()

	if frame >= 0 {
		r.expireLocked(frame)
	}
	return RackStatus{
		Slots:    r.cfg.Slots,
		Occupied: len(r.slots),
		Records:  len(r.entries),
	}
}

// Lookup returns one raw entry without clearing expired entries.
func (r *VendorBuybackRack) Lookup(requestID string) (RackEntry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[requestID]
	if !ok {
		return RackEntry{}, false
	}
	return cloneEntry(entry), true
}

// Stats reports sale, buyback, expiry and eviction counters.
func (r *VendorBuybackRack) Stats() RackStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

// Snapshot exports entries, slots, statuses and counters.
func (r *VendorBuybackRack) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entries := make(map[string]RackEntry, len(r.entries))
	for requestID, entry := range r.entries {
		entries[requestID] = *entry
	}
	slots := make(map[int]string, len(r.slots))
	for slot, requestID := range r.slots {
		slots[slot] = requestID
	}

	data, err := json.Marshal(rackSnapshot{
		Version: snapshotVersion,
		Config:  r.cfg,
		Entries: entries,
		Slots:   slots,
		Stats:   r.stats,
	})
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole rack state from a snapshot.
func (r *VendorBuybackRack) Restore(data []byte) error {
	var snap rackSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(snap); err != nil {
		return err
	}

	entries := make(map[string]*RackEntry, len(snap.Entries))
	for requestID, entry := range snap.Entries {
		copied := entry
		if copied.RequestID != requestID {
			return ErrBadSnapshot
		}
		entries[requestID] = &copied
	}
	slots := make(map[int]string, len(snap.Slots))
	for slot, requestID := range snap.Slots {
		slots[slot] = requestID
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = snap.Config
	r.entries = entries
	r.slots = slots
	r.stats = snap.Stats
	return nil
}

func validConfig(cfg RackConfig) bool {
	return cfg.Slots > 0 && cfg.FloorPrice >= 0 && cfg.MaxHoldFrames > 0
}

func expiryFrame(saleFrame, maxHoldFrames int) int {
	const maxInt = int(^uint(0) >> 1)
	if saleFrame > maxInt-maxHoldFrames {
		return maxInt
	}
	return saleFrame + maxHoldFrames
}

func cloneEntry(entry *RackEntry) RackEntry {
	return *entry
}

func entryStatusError(entry *RackEntry, frame int) error {
	switch entry.Status {
	case EntryOnRack:
		if frame < entry.SaleFrame {
			return ErrInvalidRequest
		}
		return nil
	case EntryBought:
		return ErrEntryBought
	case EntryExpired:
		return ErrEntryExpired
	case EntryEvicted:
		return ErrEntryEvicted
	default:
		return ErrEntryNotFound
	}
}

func (r *VendorBuybackRack) priceLocked(entry *RackEntry, frame int) int {
	heldFor := frame - entry.SaleFrame
	if heldFor >= entry.Price {
		return r.cfg.FloorPrice
	}
	price := entry.Price - heldFor
	if price < r.cfg.FloorPrice {
		return r.cfg.FloorPrice
	}
	return price
}

func (r *VendorBuybackRack) expireLocked(frame int) {
	for _, entry := range r.entries {
		if entry.Status == EntryOnRack && frame > entry.ExpireFrame {
			entry.Status = EntryExpired
			delete(r.slots, entry.Slot)
			r.stats.Expired++
		}
	}
}

func (r *VendorBuybackRack) freeSlotLocked() (int, bool) {
	for slot := 0; slot < r.cfg.Slots; slot++ {
		if _, occupied := r.slots[slot]; !occupied {
			return slot, true
		}
	}
	return 0, false
}

func (r *VendorBuybackRack) oldestSlotLocked() (int, *RackEntry) {
	var oldest *RackEntry
	for _, requestID := range r.slots {
		entry := r.entries[requestID]
		if entry == nil || entry.Status != EntryOnRack {
			continue
		}
		if oldest == nil || entry.SaleFrame < oldest.SaleFrame ||
			(entry.SaleFrame == oldest.SaleFrame && entry.RequestID < oldest.RequestID) {
			oldest = entry
		}
	}
	if oldest == nil {
		return 0, nil
	}
	return oldest.Slot, oldest
}

func entryComesBefore(left, right *RackEntry) bool {
	if right == nil {
		return false
	}
	if left.SaleFrame != right.SaleFrame {
		return left.SaleFrame < right.SaleFrame
	}
	return left.RequestID < right.RequestID
}

func validateSnapshot(snap rackSnapshot) error {
	if snap.Version != snapshotVersion || !validConfig(snap.Config) {
		return ErrBadSnapshot
	}
	if snap.Entries == nil || snap.Slots == nil {
		return ErrBadSnapshot
	}
	if snap.Stats.Sold < 0 || snap.Stats.Bought < 0 || snap.Stats.Expired < 0 ||
		snap.Stats.Evicted < 0 || snap.Stats.Rejected < 0 {
		return ErrBadSnapshot
	}
	for requestID, entry := range snap.Entries {
		if requestID == "" || entry.RequestID != requestID || entry.ItemID == "" ||
			entry.Price <= 0 || entry.SaleFrame < 0 ||
			entry.ExpireFrame != expiryFrame(entry.SaleFrame, snap.Config.MaxHoldFrames) {
			return ErrBadSnapshot
		}
		switch entry.Status {
		case EntryOnRack:
			if entry.Slot < 0 || entry.Slot >= snap.Config.Slots {
				return ErrBadSnapshot
			}
		case EntryBought, EntryExpired, EntryEvicted:
		default:
			return ErrBadSnapshot
		}
	}

	seen := make(map[string]struct{}, len(snap.Slots))
	for slot, requestID := range snap.Slots {
		if slot < 0 || slot >= snap.Config.Slots {
			return ErrBadSnapshot
		}
		if requestID == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := seen[requestID]; duplicate {
			return ErrBadSnapshot
		}
		seen[requestID] = struct{}{}
		entry, ok := snap.Entries[requestID]
		if !ok || entry.Status != EntryOnRack || entry.Slot != slot {
			return ErrBadSnapshot
		}
	}
	onRack := 0
	for _, entry := range snap.Entries {
		if entry.Status != EntryOnRack {
			continue
		}
		onRack++
		if _, ok := snap.Slots[entry.Slot]; !ok {
			return ErrBadSnapshot
		}
	}
	if onRack != len(snap.Slots) {
		return ErrBadSnapshot
	}
	return nil
}
