package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"sync"
)

const (
	defaultFragmentSpaceSize = 65536
	defaultFragmentHoldSteps = 30
	maxFragmentSpaceSize     = int64(1) << 32

	fragmentSnapshotMagic   = "gsb.batch65.fragment-id-space"
	fragmentSnapshotVersion = 1
)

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

type fragmentSnapshot struct {
	Magic   string             `json:"magic"`
	Version int                `json:"version"`
	Config  FragmentConfig     `json:"config"`
	Step    int                `json:"step"`
	Stats   FragmentStats      `json:"stats"`
	Keys    []keySpaceSnapshot `json:"keys"`
}

type keySpaceSnapshot struct {
	Key    FragmentKey     `json:"key"`
	Cursor uint32          `json:"cursor"`
	Wraps  uint32          `json:"wraps"`
	Leases []FragmentLease `json:"leases"`
}

// NewFragmentIdSpace builds an empty identifier space with normalized limits.
func NewFragmentIdSpace(cfg FragmentConfig) *FragmentIdSpace {
	return &FragmentIdSpace{
		cfg:  normalizeFragmentConfig(cfg),
		keys: make(map[FragmentKey]*keySpace),
	}
}

// Config returns the effective space size and hold steps.
func (f *FragmentIdSpace) Config() FragmentConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureInitializedLocked()
	return f.cfg
}

// Advance moves the logical step and releases identifiers whose expiry step
// was reached.
func (f *FragmentIdSpace) Advance(steps int) error {
	if steps < 0 {
		return ErrInvalidAdvance
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureInitializedLocked()

	f.step += steps
	expired := 0
	for _, space := range f.keys {
		for id, lease := range space.leases {
			if lease.ExpiresAtStep <= f.step {
				delete(space.leases, id)
				expired++
			}
		}
	}
	f.stats.Expired += expired
	f.stats.InUse -= expired
	if f.stats.InUse < 0 {
		f.stats.InUse = 0
	}
	return nil
}

// Step returns the current logical step.
func (f *FragmentIdSpace) Step() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.step
}

// Allocate reserves the next free identifier for one key.
func (f *FragmentIdSpace) Allocate(key FragmentKey) (FragmentLease, error) {
	if key.Source == "" || key.Destination == "" {
		return FragmentLease{}, ErrInvalidFragmentKey
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureInitializedLocked()

	space, ok := f.keys[key]
	if !ok {
		space = &keySpace{leases: make(map[uint32]FragmentLease)}
		f.keys[key] = space
		f.stats.Keys = len(f.keys)
	}

	size := uint64(f.cfg.SpaceSize)
	start := uint64(space.cursor)

	if len(space.leases) >= int(size) {
		f.stats.Exhausted++
		return FragmentLease{}, ErrIdSpaceExhausted
	}

	for offset := uint64(0); offset < size; offset++ {
		id := uint32((start + offset) % size)
		if _, occupied := space.leases[id]; occupied {
			continue
		}

		lease := FragmentLease{
			Key:           key,
			ID:            id,
			AllocatedStep: f.step,
			ExpiresAtStep: f.step + f.cfg.HoldSteps,
		}
		space.leases[id] = lease

		next := (uint64(id) + 1) % size
		if start+offset+1 >= size {
			space.wraps++
		}
		space.cursor = uint32(next)
		f.stats.Allocated++
		f.stats.InUse++
		return lease, nil
	}

	f.stats.Exhausted++
	return FragmentLease{}, ErrIdSpaceExhausted
}

// Lookup returns the unexpired lease of one identifier.
func (f *FragmentIdSpace) Lookup(key FragmentKey, id uint32) (FragmentLease, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureInitializedLocked()

	space, ok := f.keys[key]
	if !ok {
		return FragmentLease{}, false
	}
	lease, ok := space.leases[id]
	if !ok || lease.ExpiresAtStep <= f.step {
		return FragmentLease{}, false
	}
	return lease, true
}

// Occupied returns the number of unexpired leases of one key.
func (f *FragmentIdSpace) Occupied(key FragmentKey) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureInitializedLocked()

	space, ok := f.keys[key]
	if !ok {
		return 0
	}
	return f.activeLeasesLocked(space)
}

// KeyStats returns the state of one key.
func (f *FragmentIdSpace) KeyStats(key FragmentKey) (KeyStats, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureInitializedLocked()

	space, ok := f.keys[key]
	if !ok {
		return KeyStats{}, false
	}
	inUse := f.activeLeasesLocked(space)
	return KeyStats{
		InUse:     inUse,
		Cursor:    space.cursor,
		Wraps:     space.wraps,
		Exhausted: inUse >= f.cfg.SpaceSize,
	}, true
}

// Keys returns every known key in deterministic order.
func (f *FragmentIdSpace) Keys() []FragmentKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureInitializedLocked()

	keys := make([]FragmentKey, 0, len(f.keys))
	for key := range f.keys {
		keys = append(keys, key)
	}
	sortFragmentKeys(keys)
	return keys
}

// Stats returns the counters kept for all keys.
func (f *FragmentIdSpace) Stats() FragmentStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureInitializedLocked()

	stats := f.stats
	stats.Keys = len(f.keys)
	stats.InUse = 0
	for _, space := range f.keys {
		stats.InUse += f.activeLeasesLocked(space)
	}
	return stats
}

// Snapshot exports the logical step, every cursor and every unexpired lease.
func (f *FragmentIdSpace) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureInitializedLocked()

	snapshot := fragmentSnapshot{
		Magic:   fragmentSnapshotMagic,
		Version: fragmentSnapshotVersion,
		Config:  f.cfg,
		Step:    f.step,
		Stats:   f.stats,
		Keys:    make([]keySpaceSnapshot, 0, len(f.keys)),
	}
	snapshot.Stats.Keys = len(f.keys)
	snapshot.Stats.InUse = 0

	keys := make([]FragmentKey, 0, len(f.keys))
	for key := range f.keys {
		keys = append(keys, key)
	}
	sortFragmentKeys(keys)
	for _, key := range keys {
		space := f.keys[key]
		leases := make([]FragmentLease, 0, len(space.leases))
		for _, lease := range space.leases {
			leases = append(leases, lease)
		}
		sort.Slice(leases, func(i, j int) bool {
			return leases[i].ID < leases[j].ID
		})
		snapshot.Stats.InUse += len(leases)
		snapshot.Keys = append(snapshot.Keys, keySpaceSnapshot{
			Key:    key,
			Cursor: space.cursor,
			Wraps:  space.wraps,
			Leases: leases,
		})
	}

	return json.Marshal(snapshot)
}

// Restore replaces the whole identifier space from a snapshot.
func (f *FragmentIdSpace) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot fragmentSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.Magic != fragmentSnapshotMagic || snapshot.Version != fragmentSnapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Step < 0 || snapshot.Config.SpaceSize <= 0 || snapshot.Config.HoldSteps <= 0 {
		return ErrBadSnapshot
	}
	if int64(snapshot.Config.SpaceSize) > maxFragmentSpaceSize {
		return ErrBadSnapshot
	}
	if snapshot.Config != normalizeFragmentConfig(snapshot.Config) {
		return ErrBadSnapshot
	}
	if snapshot.Stats.Keys < 0 || snapshot.Stats.InUse < 0 || snapshot.Stats.Allocated < 0 ||
		snapshot.Stats.Expired < 0 || snapshot.Stats.Exhausted < 0 {
		return ErrBadSnapshot
	}

	keys := make(map[FragmentKey]*keySpace, len(snapshot.Keys))
	inUse := 0
	for _, saved := range snapshot.Keys {
		if saved.Key.Source == "" || saved.Key.Destination == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := keys[saved.Key]; duplicate {
			return ErrBadSnapshot
		}
		size := uint64(snapshot.Config.SpaceSize)
		if uint64(saved.Cursor) >= size || len(saved.Leases) > snapshot.Config.SpaceSize {
			return ErrBadSnapshot
		}

		space := &keySpace{
			cursor: saved.Cursor,
			wraps:  saved.Wraps,
			leases: make(map[uint32]FragmentLease, len(saved.Leases)),
		}
		for _, lease := range saved.Leases {
			if lease.Key != saved.Key || uint64(lease.ID) >= size {
				return ErrBadSnapshot
			}
			if lease.AllocatedStep < 0 || lease.AllocatedStep > snapshot.Step ||
				lease.ExpiresAtStep <= snapshot.Step {
				return ErrBadSnapshot
			}
			if lease.AllocatedStep > int(^uint(0)>>1)-snapshot.Config.HoldSteps ||
				lease.ExpiresAtStep != lease.AllocatedStep+snapshot.Config.HoldSteps {
				return ErrBadSnapshot
			}
			if _, duplicate := space.leases[lease.ID]; duplicate {
				return ErrBadSnapshot
			}
			space.leases[lease.ID] = lease
			inUse++
		}
		keys[saved.Key] = space
	}
	if snapshot.Stats.Keys != len(keys) || snapshot.Stats.InUse != inUse {
		return ErrBadSnapshot
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg = snapshot.Config
	f.step = snapshot.Step
	f.keys = keys
	f.stats = snapshot.Stats
	return nil
}

func normalizeFragmentConfig(cfg FragmentConfig) FragmentConfig {
	if cfg.SpaceSize <= 0 {
		cfg.SpaceSize = defaultFragmentSpaceSize
	} else if int64(cfg.SpaceSize) > maxFragmentSpaceSize {
		cfg.SpaceSize = int(maxFragmentSpaceSize)
	}
	if cfg.HoldSteps <= 0 {
		cfg.HoldSteps = defaultFragmentHoldSteps
	}
	return cfg
}

func (f *FragmentIdSpace) ensureInitializedLocked() {
	f.cfg = normalizeFragmentConfig(f.cfg)
	if f.keys == nil {
		f.keys = make(map[FragmentKey]*keySpace)
	}
}

func (f *FragmentIdSpace) activeLeasesLocked(space *keySpace) int {
	inUse := 0
	for _, lease := range space.leases {
		if lease.ExpiresAtStep > f.step {
			inUse++
		}
	}
	return inUse
}

func sortFragmentKeys(keys []FragmentKey) {
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Source != keys[j].Source {
			return keys[i].Source < keys[j].Source
		}
		if keys[i].Destination != keys[j].Destination {
			return keys[i].Destination < keys[j].Destination
		}
		return keys[i].Protocol < keys[j].Protocol
	})
}
