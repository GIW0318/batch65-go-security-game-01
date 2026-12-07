package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while beginning frames, submitting layers, peeling rounds
// and exchanging snapshots.
var (
	ErrInvalidFrame   = errors.New("invalid peel frame")
	ErrFrameBudget    = errors.New("peel frame budget exhausted")
	ErrNoFrame        = errors.New("peel frame not begun")
	ErrNoLayers       = errors.New("no layers to peel")
	ErrInvalidLayer   = errors.New("invalid peel layer")
	ErrDuplicateLayer = errors.New("duplicate peel layer")
	ErrLayerBudget    = errors.New("peel layer budget exhausted")
	ErrRoundBudget    = errors.New("peel round budget exhausted")
	ErrBadSnapshot    = errors.New("malformed peel snapshot")
)

// PeelConfig carries the round, layer and pixel budgets of one frame.
type PeelConfig struct {
	MaxRounds int
	MaxLayers int
	MaxPixels int
}

// Layer is one transparent layer fragment with its peel key.
type Layer struct {
	ID       int
	X        int
	Y        int
	Depth    float64
	Sequence int
	Color    float64
	Alpha    float64
}

// PixelPeel is the composited result of one pixel.
type PixelPeel struct {
	X      int
	Y      int
	Color  float64
	Alpha  float64
	Layers int
}

// PeelResult is one fully composited frame.
type PeelResult struct {
	FrameID      int
	Width        int
	Height       int
	Pixels       []PixelPeel
	Rounds       int
	Converged    bool
	LayersPeeled int
}

// PeelStats reports frames, rounds, peeled layers, dropped layers and early
// convergences.
type PeelStats struct {
	Frames        int
	RoundsRun     int
	LayersPeeled  int
	LayersDropped int
	EarlyStops    int
}

// DepthPeelScheduler owns the current frame, pending layers and committed
// result.
type DepthPeelScheduler struct {
	cfg PeelConfig
	mu  sync.Mutex
}

// NewDepthPeelScheduler builds an empty scheduler with the given limits.
func NewDepthPeelScheduler(cfg PeelConfig) *DepthPeelScheduler {
	return &DepthPeelScheduler{cfg: cfg}
}

// Config returns the limits the scheduler was built with.
func (s *DepthPeelScheduler) Config() PeelConfig {
	return s.cfg
}

// BeginFrame opens one frame and resets the pending layer set.
func (s *DepthPeelScheduler) BeginFrame(frameID, width, height int) error {
	return errNotImplemented
}

// Submit registers the layers of the current frame.
func (s *DepthPeelScheduler) Submit(layers []Layer) error {
	return errNotImplemented
}

// Peel runs the peel rounds and commits the composited frame atomically.
func (s *DepthPeelScheduler) Peel() (PeelResult, error) {
	return PeelResult{}, errNotImplemented
}

// Current returns the most recently committed frame.
func (s *DepthPeelScheduler) Current() (PeelResult, bool) {
	return PeelResult{}, false
}

// PendingLayers returns how many layers are waiting to be peeled.
func (s *DepthPeelScheduler) PendingLayers() int {
	return 0
}

// FrameID returns the identifier of the current frame.
func (s *DepthPeelScheduler) FrameID() int {
	return 0
}

// Stats reports frames, rounds, peeled layers, dropped layers and stops.
func (s *DepthPeelScheduler) Stats() PeelStats {
	return PeelStats{}
}

// Snapshot exports config, frame, pending layers, current result and stats.
func (s *DepthPeelScheduler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole scheduler state from a snapshot.
func (s *DepthPeelScheduler) Restore(data []byte) error {
	return errNotImplemented
}

// Reset drops the frame, layers, result and stats but keeps the config.
func (s *DepthPeelScheduler) Reset() {}
