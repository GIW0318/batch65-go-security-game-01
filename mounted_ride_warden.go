package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while summoning mounts, binding riders and settling hits.
var (
	ErrInvalidID      = errors.New("invalid rider or mount id")
	ErrInvalidHit     = errors.New("invalid hit damage")
	ErrMountExists    = errors.New("mount already summoned")
	ErrMountNotFound  = errors.New("mount not found")
	ErrRiderBudget    = errors.New("rider mount budget exhausted")
	ErrMountRouted    = errors.New("mount is routed")
	ErrNotFollowing   = errors.New("mount is not following")
	ErrMountBusy      = errors.New("mount is ridden by another rider")
	ErrAlreadyRiding  = errors.New("rider already riding another mount")
	ErrNotRiding      = errors.New("rider is not riding")
	ErrStunned        = errors.New("rider is in fall stun")
	ErrCooldown       = errors.New("remount cooldown active")
	ErrFrameBackwards = errors.New("frame moved backwards")
	ErrBadSnapshot    = errors.New("malformed ride snapshot")
)

// RideConfig carries the bounds applied to one rider and to one dismount.
// Non-positive values mean the corresponding bound is not enforced.
type RideConfig struct {
	MaxMountsPerRider int
	DismountThreshold int
	RemountCooldown   int
	FallStunFrames    int
}

// Mount is one summoned mount.
type Mount struct {
	MountID     string
	RiderID     string
	State       string
	SummonFrame int
}

// RideState reports the ride status of one rider.
type RideState struct {
	RiderID       string
	MountID       string
	MountState    string
	Riding        bool
	Stunned       bool
	StunUntil     int
	CooldownUntil int
	HitDamage     int
}

// RideStats reports the warden counters.
type RideStats struct {
	Summoned   int
	Mounted    int
	Dismounted int
	Defeated   int
}

// MountedRideWarden owns mounts, rider bindings and the dismount threshold
// accounting.
type MountedRideWarden struct {
	cfg RideConfig
	mu  sync.Mutex
}

// NewMountedRideWarden builds an empty warden with the given bounds.
func NewMountedRideWarden(cfg RideConfig) *MountedRideWarden {
	return &MountedRideWarden{cfg: cfg}
}

// Config returns the bounds the warden was built with.
func (w *MountedRideWarden) Config() RideConfig {
	return w.cfg
}

// Frame reports the current warden frame.
func (w *MountedRideWarden) Frame() int {
	return 0
}

// SetFrame moves the warden clock forward.
func (w *MountedRideWarden) SetFrame(frame int) error {
	return errNotImplemented
}

// Summon registers one mount for a rider in the following state.
func (w *MountedRideWarden) Summon(riderID, mountID string) (Mount, error) {
	return Mount{}, errNotImplemented
}

// Ride binds the rider to one following mount and transfers movement control.
func (w *MountedRideWarden) Ride(riderID, mountID string) (RideState, error) {
	return RideState{}, errNotImplemented
}

// ApplyHit accumulates damage on the rider and dismounts when the threshold is
// crossed.
func (w *MountedRideWarden) ApplyHit(riderID string, damage int) (RideState, error) {
	return RideState{}, errNotImplemented
}

// DefeatMount routes one mount and forces its rider down when it was ridden.
func (w *MountedRideWarden) DefeatMount(mountID string) (RideState, error) {
	return RideState{}, errNotImplemented
}

// Advance moves the warden clock forward.
func (w *MountedRideWarden) Advance(toFrame int) error {
	return errNotImplemented
}

// Current reports the ride status of one rider.
func (w *MountedRideWarden) Current(riderID string) (RideState, bool) {
	return RideState{}, false
}

// Stats reports the warden counters.
func (w *MountedRideWarden) Stats() RideStats {
	return RideStats{}
}

// Snapshot exports the clock, mounts, rider bindings and pending timers.
func (w *MountedRideWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole warden state from a snapshot.
func (w *MountedRideWarden) Restore(data []byte) error {
	return errNotImplemented
}
