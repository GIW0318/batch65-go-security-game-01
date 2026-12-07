package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	return ""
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
	return r.cfg
}

// Sell puts one sold item into the rack, evicting the oldest entry when the
// rack is full.
func (r *VendorBuybackRack) Sell(req SaleRequest) (RackEntry, error) {
	return RackEntry{}, errNotImplemented
}

// Query returns one live rack entry after clearing expired entries.
func (r *VendorBuybackRack) Query(requestID string, frame int) (RackEntry, error) {
	return RackEntry{}, errNotImplemented
}

// Quote returns the buyback price of one live entry at the given frame.
func (r *VendorBuybackRack) Quote(requestID string, frame int) (int, error) {
	return 0, errNotImplemented
}

// Buyback buys one live entry back and releases its slot.
func (r *VendorBuybackRack) Buyback(requestID string, frame int) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// Entries returns every live entry after clearing expired entries.
func (r *VendorBuybackRack) Entries(frame int) []RackEntry {
	return nil
}

// Occupancy reports the rack occupancy at the given frame.
func (r *VendorBuybackRack) Occupancy(frame int) RackStatus {
	return RackStatus{}
}

// Lookup returns one raw entry without clearing expired entries.
func (r *VendorBuybackRack) Lookup(requestID string) (RackEntry, bool) {
	return RackEntry{}, false
}

// Stats reports sale, buyback, expiry and eviction counters.
func (r *VendorBuybackRack) Stats() RackStats {
	return RackStats{}
}

// Snapshot exports entries, slots, statuses and counters.
func (r *VendorBuybackRack) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole rack state from a snapshot.
func (r *VendorBuybackRack) Restore(data []byte) error {
	return errNotImplemented
}
