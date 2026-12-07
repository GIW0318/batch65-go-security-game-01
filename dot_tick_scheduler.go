package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while applying damage over time instances and while
// advancing the frame clock.
var (
	ErrInvalidSpec    = errors.New("invalid dot spec")
	ErrTargetBudget   = errors.New("target instance budget exhausted")
	ErrFrameBackwards = errors.New("frame moved backwards")
	ErrBadSnapshot    = errors.New("malformed dot snapshot")
)

// DotConfig carries the bounds applied to one target and to one instance.
// Non-positive values mean the corresponding bound is not enforced.
type DotConfig struct {
	MaxInstancesPerTarget int
	MaxTicksPerInstance   int
}

// DotSpec describes one damage over time application.
type DotSpec struct {
	SourceKey string
	TargetID  string
	Damage    int
	Interval  int
	Duration  int
}

// DotInstance is one active damage over time instance.
type DotInstance struct {
	InstanceID  int
	SourceKey   string
	TargetID    string
	Phase       int
	ApplyFrame  int
	ExpireFrame int
	TicksDone   int
}

// DotTick records one settled tick.
type DotTick struct {
	Frame      int
	InstanceID int
	SourceKey  string
	TargetID   string
	Amount     int
	TickIndex  int
}

// DotStats reports the scheduler counters.
type DotStats struct {
	Active    int
	Applied   int
	Refreshes int
	Ticks     int
	Damage    int
	Dispelled int
}

// DotTickScheduler owns damage over time instances, their tick phases and the
// per source key registration.
type DotTickScheduler struct {
	cfg DotConfig
	mu  sync.Mutex
}

// NewDotTickScheduler builds an empty scheduler with the given bounds.
func NewDotTickScheduler(cfg DotConfig) *DotTickScheduler {
	return &DotTickScheduler{cfg: cfg}
}

// Config returns the bounds the scheduler was built with.
func (s *DotTickScheduler) Config() DotConfig {
	return s.cfg
}

// Frame reports the current scheduler frame.
func (s *DotTickScheduler) Frame() int {
	return 0
}

// SetFrame moves the scheduler clock forward.
func (s *DotTickScheduler) SetFrame(frame int) error {
	return errNotImplemented
}

// Apply registers one damage over time application or refreshes the active
// instance of the same source key and target.
func (s *DotTickScheduler) Apply(spec DotSpec) (DotInstance, error) {
	return DotInstance{}, errNotImplemented
}

// Advance settles every tick due in (current frame, toFrame].
func (s *DotTickScheduler) Advance(toFrame int) ([]DotTick, error) {
	return nil, errNotImplemented
}

// Dispel removes every active instance of one target.
func (s *DotTickScheduler) Dispel(targetID string) ([]DotInstance, error) {
	return nil, errNotImplemented
}

// Active returns the active instances of one target ordered by instance id.
func (s *DotTickScheduler) Active(targetID string) []DotInstance {
	return nil
}

// Stats reports the scheduler counters.
func (s *DotTickScheduler) Stats() DotStats {
	return DotStats{}
}

// Snapshot exports the clock, instance sequence and every instance.
func (s *DotTickScheduler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole scheduler state from a snapshot.
func (s *DotTickScheduler) Restore(data []byte) error {
	return errNotImplemented
}
