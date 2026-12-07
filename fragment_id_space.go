package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while allocating fragment identifiers.
var (
	ErrInvalidFragmentKey = errors.New("invalid fragment key")
	ErrIdSpaceExhausted   = errors.New("fragment identifier space exhausted")
	ErrInvalidAdvance     = errors.New("invalid step count")
	ErrBadSnapshot        = errors.New("malformed fragment identifier snapshot")
)

// FragmentKey identifies one source, destination and protocol combination.
type FragmentKey struct {
	Source      string
	Destination string
	Protocol    uint8
}

// FragmentConfig carries the identifier space size and the number of steps an
// identifier stays reserved. Non-positive values are normalized.
type FragmentConfig struct {
	SpaceSize int
	HoldSteps int
}

// FragmentLease is one allocated fragment identifier.
type FragmentLease struct {
	Key           FragmentKey
	ID            uint32
	AllocatedStep int
	ExpiresAtStep int
}

// FragmentStats reports the counters kept for all keys.
type FragmentStats struct {
	Keys      int
	InUse     int
	Allocated int
	Expired   int
	Exhausted int
}

// KeyStats reports the state of one key.
type KeyStats struct {
	InUse     int
	Cursor    uint32
	Wraps     uint32
	Exhausted bool
}

type keySpace struct {
	cursor uint32
	wraps  uint32
	leases map[uint32]FragmentLease
}

// FragmentIdSpace owns one identifier cursor and one unexpired lease table per
// four-tuple key.
type FragmentIdSpace struct {
	mu    sync.Mutex
	cfg   FragmentConfig
	step  int
	keys  map[FragmentKey]*keySpace
	stats FragmentStats
}

// NewFragmentIdSpace builds an empty identifier space with normalized limits.
func NewFragmentIdSpace(cfg FragmentConfig) *FragmentIdSpace {
	return &FragmentIdSpace{cfg: cfg}
}

// Config returns the effective space size and hold steps.
func (f *FragmentIdSpace) Config() FragmentConfig {
	return FragmentConfig{}
}

// Advance moves the logical step and releases identifiers whose expiry step
// was reached.
func (f *FragmentIdSpace) Advance(steps int) error {
	return errNotImplemented
}

// Step returns the current logical step.
func (f *FragmentIdSpace) Step() int {
	return 0
}

// Allocate reserves the next free identifier for one key.
func (f *FragmentIdSpace) Allocate(key FragmentKey) (FragmentLease, error) {
	return FragmentLease{}, errNotImplemented
}

// Lookup returns the unexpired lease of one identifier.
func (f *FragmentIdSpace) Lookup(key FragmentKey, id uint32) (FragmentLease, bool) {
	return FragmentLease{}, false
}

// Occupied returns the number of unexpired leases of one key.
func (f *FragmentIdSpace) Occupied(key FragmentKey) int {
	return 0
}

// KeyStats returns the state of one key.
func (f *FragmentIdSpace) KeyStats(key FragmentKey) (KeyStats, bool) {
	return KeyStats{}, false
}

// Keys returns every known key in deterministic order.
func (f *FragmentIdSpace) Keys() []FragmentKey {
	return nil
}

// Stats returns the counters kept for all keys.
func (f *FragmentIdSpace) Stats() FragmentStats {
	return FragmentStats{}
}

// Snapshot exports the logical step, every cursor and every unexpired lease.
func (f *FragmentIdSpace) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole identifier space from a snapshot.
func (f *FragmentIdSpace) Restore(data []byte) error {
	return errNotImplemented
}
