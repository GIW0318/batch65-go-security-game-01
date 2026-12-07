package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while pacing presentation slots.
var (
	ErrInvalidConfig  = errors.New("invalid pacing configuration")
	ErrInvalidRequest = errors.New("invalid presentation request")
	ErrBadSnapshot    = errors.New("malformed pacing snapshot")
)

// PacingConfig carries the rational frame interval and the skip bound.
type PacingConfig struct {
	IntervalNum         int64
	IntervalDen         int64
	MaxConsecutiveSkips int
}

// Presentation is the immutable record of one presented frame.
type Presentation struct {
	FrameID        string
	Slot           int64
	BoundaryTicks  int64
	CompletedTicks int64
	Late           bool
	SkippedSlots   int64
	PhaseReset     bool
}

// PacingStats reports the presentation counters.
type PacingStats struct {
	Presented    int
	Late         int
	SkippedSlots int64
	PhaseResets  int
}

// FramePacingGovernor owns the ideal presentation phase, the current slot and
// the consecutive skip counter.
type FramePacingGovernor struct {
	cfg PacingConfig
	mu  sync.Mutex
}

// NewFramePacingGovernor builds a governor whose phase starts at tick zero.
func NewFramePacingGovernor(cfg PacingConfig) *FramePacingGovernor {
	return &FramePacingGovernor{cfg: cfg}
}

// Config returns the pacing configuration the governor was built with.
func (g *FramePacingGovernor) Config() PacingConfig {
	return g.cfg
}

// Present maps one render completion onto a presentation slot and commits it.
func (g *FramePacingGovernor) Present(frameID string, completedTicks int64) (Presentation, error) {
	return Presentation{}, errNotImplemented
}

// CurrentSlot returns the last slot that received a frame, or -1.
func (g *FramePacingGovernor) CurrentSlot() int64 {
	return 0
}

// SlotBoundary returns the integer boundary tick of one slot.
func (g *FramePacingGovernor) SlotBoundary(slot int64) (int64, error) {
	return 0, errNotImplemented
}

// PresentationOf returns the committed presentation of one frame.
func (g *FramePacingGovernor) PresentationOf(frameID string) (Presentation, bool) {
	return Presentation{}, false
}

// Presented returns the frame that occupies one slot.
func (g *FramePacingGovernor) Presented(slot int64) (Presentation, bool) {
	return Presentation{}, false
}

// SkipStreak returns the current consecutive skip count.
func (g *FramePacingGovernor) SkipStreak() int {
	return 0
}

// ResetPhase re-anchors the phase to the given tick without moving presented
// slots backwards.
func (g *FramePacingGovernor) ResetPhase(atTicks int64) error {
	return errNotImplemented
}

// Stats reports the presentation counters.
func (g *FramePacingGovernor) Stats() PacingStats {
	return PacingStats{}
}

// Snapshot exports the phase, the slot table and the counters.
func (g *FramePacingGovernor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the governor state from a snapshot.
func (g *FramePacingGovernor) Restore(data []byte) error {
	return errNotImplemented
}
