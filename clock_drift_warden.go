package task

import (
	"encoding/json"
	"errors"
	"sync"
)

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

// snapshotVersion tags the on-disk snapshot layout so unknown payloads are
// rejected instead of silently restoring an incompatible state.
const snapshotVersion = 1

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

// clockSnapshot is the serialized form of a warden.
type clockSnapshot struct {
	Version     int         `json:"version"`
	Config      ClockConfig `json:"config"`
	Frame       int64       `json:"frame"`
	Offset      int64       `json:"offset"`
	Synced      bool        `json:"synced"`
	Drift       bool        `json:"drift"`
	Degraded    bool        `json:"degraded"`
	Samples     []int64     `json:"samples"`
	Corrections int         `json:"corrections"`
	Reestimates int         `json:"reestimates"`
	Rejected    int         `json:"rejected"`
}

// ClockDriftWarden owns the sample window, the median offset estimate and the
// monotonic frame cursor. Every mutating step is applied under one lock so an
// offset update and its frame cursor jump commit atomically.
type ClockDriftWarden struct {
	cfg ClockConfig
	mu  sync.Mutex

	// samples holds the frame differences of the most recent WindowSize
	// pairs, oldest first.
	samples []int64

	frame       int64
	offset      int64
	synced      bool
	drift       bool
	degraded    bool
	corrections int
	reestimates int
	rejected    int
}

// NewClockDriftWarden builds an empty warden with the given clock budgets.
func NewClockDriftWarden(cfg ClockConfig) *ClockDriftWarden {
	return &ClockDriftWarden{
		cfg:     cfg,
		samples: make([]int64, 0, cfg.WindowSize),
	}
}

// Config returns the sample window and budgets the warden was built with.
func (w *ClockDriftWarden) Config() ClockConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cfg
}

// validConfig verifies the hard bounds: every window, budget and rate value is
// positive and the minimum sample count fits inside the window.
func (w *ClockDriftWarden) validConfig() bool {
	cfg := w.cfg
	if cfg.WindowSize <= 0 || cfg.MinSamples <= 0 {
		return false
	}
	if cfg.MinSamples > cfg.WindowSize {
		return false
	}
	if cfg.MaxJumpFrames <= 0 || cfg.MaxReestimates <= 0 || cfg.MillisPerFrame <= 0 {
		return false
	}
	return true
}

// medianOffset returns the median of the sample window. For an even sample
// count the two middle values are averaged with integer division; the input
// slice is never reordered.
func medianOffset(samples []int64) int64 {
	ordered := append([]int64(nil), samples...)
	for i := 1; i < len(ordered); i++ {
		value := ordered[i]
		j := i - 1
		for j >= 0 && ordered[j] > value {
			ordered[j+1] = ordered[j]
			j--
		}
		ordered[j+1] = value
	}
	middle := len(ordered) / 2
	if len(ordered)%2 == 1 {
		return ordered[middle]
	}
	return (ordered[middle-1] + ordered[middle]) / 2
}

// Sample adds one local frame and peer timestamp pair to the sample window and
// returns the current median estimate.
func (w *ClockDriftWarden) Sample(localFrame int64, peerMillis int64) (ClockEstimate, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.validConfig() {
		return ClockEstimate{}, ErrInvalidConfig
	}
	if localFrame < 0 || peerMillis < 0 {
		return ClockEstimate{}, ErrInvalidRequest
	}

	difference := localFrame - peerMillis/w.cfg.MillisPerFrame
	w.samples = append(w.samples, difference)
	if len(w.samples) > w.cfg.WindowSize {
		drop := len(w.samples) - w.cfg.WindowSize
		w.samples = append(w.samples[:0], w.samples[drop:]...)
	}

	estimate := ClockEstimate{Samples: len(w.samples)}
	if len(w.samples) < w.cfg.MinSamples {
		return estimate, nil
	}

	windowMedian := medianOffset(w.samples)
	estimate.Ready = true
	estimate.Offset = windowMedian

	if !w.synced {
		// First ready estimate locks the offset without moving the cursor.
		w.synced = true
		w.offset = windowMedian
		return estimate, nil
	}

	gap := windowMedian - w.offset
	if gap < 0 {
		gap = -gap
	}
	if gap > w.cfg.DriftThresholdFrames {
		// Drift is only flagged; the locked offset and frame cursor stay
		// untouched until an explicit re-estimate.
		w.drift = true
	} else {
		w.drift = false
	}
	estimate.Drift = w.drift
	return estimate, nil
}

// Advance moves the frame cursor forward by a positive frame count.
func (w *ClockDriftWarden) Advance(frames int64) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if frames <= 0 {
		return w.frame, ErrInvalidFrames
	}
	w.frame += frames
	return w.frame, nil
}

// Frame returns the current monotonic frame cursor.
func (w *ClockDriftWarden) Frame() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frame
}

// Offset returns the locked offset estimate and whether it is established.
func (w *ClockDriftWarden) Offset() (int64, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.synced {
		return 0, false
	}
	return w.offset, true
}

// Reestimate re-evaluates the offset from the sample window and applies at most
// one forward frame jump. The offset change, cursor jump and counters commit in
// a single step; any failure leaves the previous state untouched.
func (w *ClockDriftWarden) Reestimate() (ReestimateResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.validConfig() {
		return ReestimateResult{}, ErrInvalidConfig
	}
	// The budget counts already executed re-estimates, so it is checked
	// before spending another attempt.
	if w.reestimates >= w.cfg.MaxReestimates {
		w.degraded = true
		return ReestimateResult{}, ErrReestimateBudget
	}
	if len(w.samples) < w.cfg.MinSamples {
		w.degraded = true
		return ReestimateResult{}, ErrInsufficientSamples
	}

	candidate := medianOffset(w.samples)
	jump := int64(0)
	if candidate > w.offset {
		jump = candidate - w.offset
	}
	if jump > w.cfg.MaxJumpFrames {
		// Reject the whole correction: offset, cursor and counters stay
		// unchanged and the rejection is recorded.
		w.rejected++
		w.degraded = true
		return ReestimateResult{}, ErrJumpBudget
	}

	// Commit the correction atomically. A smaller offset only updates the
	// estimate; the cursor never rewinds.
	previousOffset := w.offset
	w.offset = candidate
	w.frame += jump
	w.reestimates++
	if candidate != previousOffset {
		w.corrections++
	}
	w.drift = false
	w.degraded = false

	return ReestimateResult{
		Offset:      w.offset,
		Jump:        jump,
		Corrections: w.corrections,
		Samples:     len(w.samples),
	}, nil
}

// State reports the frame cursor, offset, flags and counters.
func (w *ClockDriftWarden) State() ClockState {
	w.mu.Lock()
	defer w.mu.Unlock()
	return ClockState{
		Frame:       w.frame,
		Offset:      w.offset,
		Synced:      w.synced,
		Drift:       w.drift,
		Degraded:    w.degraded,
		Samples:     len(w.samples),
		Corrections: w.corrections,
		Reestimates: w.reestimates,
		Rejected:    w.rejected,
	}
}

// PeerToLocal converts one peer timestamp into a local frame number using the
// locked offset. Integer division is the only rounding applied.
func (w *ClockDriftWarden) PeerToLocal(peerMillis int64) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if peerMillis < 0 {
		return 0, ErrInvalidRequest
	}
	if !w.synced {
		return 0, ErrNotSynced
	}
	return peerMillis/w.cfg.MillisPerFrame + w.offset, nil
}

// Snapshot exports the frame cursor, offset, flags, sample window and counters.
func (w *ClockDriftWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	payload := clockSnapshot{
		Version:     snapshotVersion,
		Config:      w.cfg,
		Frame:       w.frame,
		Offset:      w.offset,
		Synced:      w.synced,
		Drift:       w.drift,
		Degraded:    w.degraded,
		Samples:     append([]int64(nil), w.samples...),
		Corrections: w.corrections,
		Reestimates: w.reestimates,
		Rejected:    w.rejected,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole warden state from a snapshot. A malformed or
// unrecognizable payload leaves the current state untouched.
func (w *ClockDriftWarden) Restore(data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload clockSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	candidate := &ClockDriftWarden{cfg: payload.Config}
	if !candidate.validConfig() {
		return ErrBadSnapshot
	}
	if payload.Samples == nil || len(payload.Samples) > payload.Config.WindowSize {
		return ErrBadSnapshot
	}
	if len(payload.Samples) < payload.Config.MinSamples && payload.Synced {
		return ErrBadSnapshot
	}
	if payload.Frame < 0 || payload.Corrections < 0 ||
		payload.Reestimates < 0 || payload.Rejected < 0 ||
		payload.Reestimates > payload.Config.MaxReestimates {
		return ErrBadSnapshot
	}

	w.cfg = payload.Config
	w.frame = payload.Frame
	w.offset = payload.Offset
	w.synced = payload.Synced
	w.drift = payload.Drift
	w.degraded = payload.Degraded
	w.samples = append([]int64(nil), payload.Samples...)
	w.corrections = payload.Corrections
	w.reestimates = payload.Reestimates
	w.rejected = payload.Rejected
	return nil
}
