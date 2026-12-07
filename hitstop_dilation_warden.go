package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering entities, applying hits and stepping the
// dilation clock.
var (
	ErrInvalidConfig  = errors.New("invalid hitstop config")
	ErrInvalidRequest = errors.New("invalid hitstop request")
	ErrEntityExists   = errors.New("hitstop entity already exists")
	ErrEntityNotFound = errors.New("hitstop entity not found")
	ErrInvalidHitBand = errors.New("invalid hit band")
	ErrDuplicateHit   = errors.New("duplicate hit identifier")
	ErrInvalidFrames  = errors.New("invalid frame count")
	ErrBadSnapshot    = errors.New("malformed hitstop snapshot")
)

// HitstopConfig carries the freeze table, freeze ceiling and recovery curve.
type HitstopConfig struct {
	FreezeByBand    []int
	MaxFreezeFrames int
	MinScale        float64
	RecoveryStep    float64
}

// HitVerdict reports what one hit request did to an entity.
type HitVerdict struct {
	EntityID     string
	HitID        string
	Band         int
	FreezeFrames int
	Replaced     bool
	Ignored      bool
}

// EntityState is the outward view of one entity's dilation state.
type EntityState struct {
	EntityID        string
	FreezeRemaining int
	Scale           float64
	Hits            int
	Frozen          bool
	Recovering      bool
}

// TickEvent reports one transition produced while stepping frames.
type TickEvent struct {
	Frame           int64
	EntityID        string
	Kind            string
	FreezeRemaining int
	Scale           float64
}

// HitstopStats reports entity and hit occupancy.
type HitstopStats struct {
	Entities int
	Hits     int
	Freezes  int
	Ignored  int
	Frame    int64
}

// HitstopDilationWarden owns per-entity freeze counters and time scale
// recovery while the global frame number keeps advancing.
type HitstopDilationWarden struct {
	cfg HitstopConfig
	mu  sync.Mutex
}

// NewHitstopDilationWarden builds an empty warden with the given freeze policy.
func NewHitstopDilationWarden(cfg HitstopConfig) *HitstopDilationWarden {
	return &HitstopDilationWarden{cfg: cfg}
}

// Config returns the freeze table, ceiling and recovery curve the warden was
// built with.
func (h *HitstopDilationWarden) Config() HitstopConfig {
	return h.cfg
}

// RegisterEntity registers one entity in the normal phase.
func (h *HitstopDilationWarden) RegisterEntity(entityID string) error {
	return errNotImplemented
}

// ApplyHit files one hit for an entity. The same hit identifier is only
// applied once; same-frame hits keep the highest band.
func (h *HitstopDilationWarden) ApplyHit(entityID, hitID string, band int) (HitVerdict, error) {
	return HitVerdict{}, errNotImplemented
}

// Step advances the global frame clock and consumes freeze frames and recovery
// increments in deterministic frame order.
func (h *HitstopDilationWarden) Step(frames int) ([]TickEvent, error) {
	return nil, errNotImplemented
}

// Frame returns the global frame number.
func (h *HitstopDilationWarden) Frame() int64 {
	return 0
}

// State reports one entity's freeze remaining, scale and hit count.
func (h *HitstopDilationWarden) State(entityID string) (EntityState, bool) {
	return EntityState{}, false
}

// Scale returns the current time scale of one entity, zero when unknown.
func (h *HitstopDilationWarden) Scale(entityID string) float64 {
	return 0
}

// Frozen reports whether one entity currently has freeze frames left.
func (h *HitstopDilationWarden) Frozen(entityID string) bool {
	return false
}

// Stats reports entities, hits, freezes, ignored hits and the frame number.
func (h *HitstopDilationWarden) Stats() HitstopStats {
	return HitstopStats{}
}

// Snapshot exports the global frame, configuration and every entity state.
func (h *HitstopDilationWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole warden state from a snapshot.
func (h *HitstopDilationWarden) Restore(data []byte) error {
	return errNotImplemented
}
