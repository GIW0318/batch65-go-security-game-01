package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while sampling clock pairs, estimating offsets and applying
// frame corrections.
var (
	ErrInvalidConfig       = errors.New("invalid clock config")
	ErrInvalidRequest      = errors.New("invalid clock request")
	ErrNotSynced           = errors.New("clock offset not established")
	ErrInsufficientSamples = errors.New("not enough clock samples")
	ErrJumpBudget          = errors.New("frame jump budget exceeded")
	ErrReestimateBudget    = errors.New("reestimate budget exhausted")
	ErrInvalidFrames       = errors.New("invalid frame count")
	ErrBadSnapshot         = errors.New("malformed clock snapshot")
)

// ClockConfig carries the sample window, drift threshold and jump budgets.
type ClockConfig struct {
	WindowSize           int
	MinSamples           int
	DriftThresholdFrames int64
	MaxJumpFrames        int64
	MaxReestimates       int
	MillisPerFrame       int64
}

// ClockEstimate reports the estimate after one sample.
type ClockEstimate struct {
	Offset  int64
	Samples int
	Ready   bool
	Drift   bool
}

// ReestimateResult reports one offset re-evaluation.
type ReestimateResult struct {
	Offset      int64
	Jump        int64
	Corrections int
	Samples     int
}

// ClockState is the outward view of the frame cursor and offset estimate.
type ClockState struct {
	Frame       int64
	Offset      int64
	Synced      bool
	Drift       bool
	Degraded    bool
	Samples     int
	Corrections int
	Reestimates int
	Rejected    int
}

// ClockDriftWarden owns the sample window, the median offset estimate and the
// monotonic frame cursor.
type ClockDriftWarden struct {
	cfg ClockConfig
	mu  sync.Mutex
}

// NewClockDriftWarden builds an empty warden with the given clock budgets.
func NewClockDriftWarden(cfg ClockConfig) *ClockDriftWarden {
	return &ClockDriftWarden{cfg: cfg}
}

// Config returns the sample window and budgets the warden was built with.
func (w *ClockDriftWarden) Config() ClockConfig {
	return w.cfg
}

// Sample adds one local frame and peer timestamp pair to the sample window and
// returns the current median estimate.
func (w *ClockDriftWarden) Sample(localFrame int64, peerMillis int64) (ClockEstimate, error) {
	return ClockEstimate{}, errNotImplemented
}

// Advance moves the frame cursor forward by a positive frame count.
func (w *ClockDriftWarden) Advance(frames int64) (int64, error) {
	return 0, errNotImplemented
}

// Frame returns the current monotonic frame cursor.
func (w *ClockDriftWarden) Frame() int64 {
	return 0
}

// Offset returns the locked offset estimate and whether it is established.
func (w *ClockDriftWarden) Offset() (int64, bool) {
	return 0, false
}

// Reestimate re-evaluates the offset from the sample window and applies at most
// one forward frame jump.
func (w *ClockDriftWarden) Reestimate() (ReestimateResult, error) {
	return ReestimateResult{}, errNotImplemented
}

// State reports the frame cursor, offset, flags and counters.
func (w *ClockDriftWarden) State() ClockState {
	return ClockState{}
}

// PeerToLocal converts one peer timestamp into a local frame number using the
// locked offset.
func (w *ClockDriftWarden) PeerToLocal(peerMillis int64) (int64, error) {
	return 0, errNotImplemented
}

// Snapshot exports the frame cursor, offset, flags, sample window and counters.
func (w *ClockDriftWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole warden state from a snapshot.
func (w *ClockDriftWarden) Restore(data []byte) error {
	return errNotImplemented
}
