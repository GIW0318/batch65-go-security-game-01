package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while starting, querying and interrupting a melee swing.
var (
	ErrInvalidSegments = errors.New("invalid melee segments")
	ErrTooManySegments = errors.New("segment budget exhausted")
	ErrSegmentTooLong  = errors.New("segment length budget exhausted")
	ErrSwingBusy       = errors.New("swing still busy")
	ErrNoSwing         = errors.New("no active swing")
	ErrFrameBackwards  = errors.New("frame moved backwards")
	ErrBadSnapshot     = errors.New("malformed melee snapshot")
)

// MeleeConfig carries the bounds applied to one swing. Non-positive values
// mean the corresponding bound is not enforced.
type MeleeConfig struct {
	MaxSegments        int
	MaxSegmentFrames   int
	RecoveryFrames     int
	MaxTargetsPerSwing int
}

// Segment is one activation window relative to the swing start frame.
type Segment struct {
	Start int
	End   int
}

// Target is one candidate inside the hitbox query.
type Target struct {
	ID       string
	Distance int
}

// HitEvent records one settled hit.
type HitEvent struct {
	Frame        int
	SwingID      int
	SegmentIndex int
	TargetID     string
	Damage       int
}

// SwingState reports the current swing at the internal frame.
type SwingState struct {
	SwingID      int
	Active       bool
	Phase        string
	SegmentIndex int
	Hits         int
	StartFrame   int
	RecoveryEnd  int
}

// MeleeStats reports the segmenter counters.
type MeleeStats struct {
	Swings     int
	Hits       int
	Damage     int
	Interrupts int
}

// MeleeHitboxSegmenter owns swing instances, activation windows and the hit
// records per segment.
type MeleeHitboxSegmenter struct {
	cfg MeleeConfig
	mu  sync.Mutex
}

// NewMeleeHitboxSegmenter builds an empty segmenter with the given bounds.
func NewMeleeHitboxSegmenter(cfg MeleeConfig) *MeleeHitboxSegmenter {
	return &MeleeHitboxSegmenter{cfg: cfg}
}

// Config returns the bounds the segmenter was built with.
func (m *MeleeHitboxSegmenter) Config() MeleeConfig {
	return m.cfg
}

// Frame reports the current segmenter frame.
func (m *MeleeHitboxSegmenter) Frame() int {
	return 0
}

// SetFrame moves the segmenter clock forward.
func (m *MeleeHitboxSegmenter) SetFrame(frame int) error {
	return errNotImplemented
}

// StartSwing opens one swing with the given activation windows at the current
// frame and returns its id.
func (m *MeleeHitboxSegmenter) StartSwing(segments []Segment) (int, error) {
	return 0, errNotImplemented
}

// Query settles every hit of one frame and returns the hit events in
// deterministic target order.
func (m *MeleeHitboxSegmenter) Query(frame int, targets []Target, radius, damage int) ([]HitEvent, error) {
	return nil, errNotImplemented
}

// Interrupt terminates the current swing at the current frame.
func (m *MeleeHitboxSegmenter) Interrupt() (SwingState, error) {
	return SwingState{}, errNotImplemented
}

// State reports the current swing.
func (m *MeleeHitboxSegmenter) State() SwingState {
	return SwingState{}
}

// Stats reports the segmenter counters.
func (m *MeleeHitboxSegmenter) Stats() MeleeStats {
	return MeleeStats{}
}

// Snapshot exports the clock, swing sequence, windows and hit records.
func (m *MeleeHitboxSegmenter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole segmenter state from a snapshot.
func (m *MeleeHitboxSegmenter) Restore(data []byte) error {
	return errNotImplemented
}
