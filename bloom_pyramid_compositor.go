package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while validating frames, publishing composited frames and
// exchanging snapshots.
var (
	ErrInvalidFrame = errors.New("invalid bloom frame")
	ErrFrameBudget  = errors.New("bloom frame budget exhausted")
	ErrBadSnapshot  = errors.New("malformed bloom snapshot")
)

// BloomConfig carries the threshold, soft-knee width, clipping ceiling, level
// budget, pixel budget and per-level weights used by the compositor.
type BloomConfig struct {
	Threshold         float64
	KneeWidth         float64
	ClipCeiling       float64
	MaxLevels         int
	MaxPixelsPerFrame int
	LevelWeights      []float64
}

// BloomFrame is one CPU-side luminance frame.
type BloomFrame struct {
	Width  int
	Height int
	Luma   []float64
}

// BloomLevel is one pyramid level together with its compositing weight.
type BloomLevel struct {
	Index  int
	Width  int
	Height int
	Weight float64
	Pixels []float64
}

// BloomStats reports how much work the compositor performed.
type BloomStats struct {
	Frames        int
	LevelsBuilt   int
	LevelsSkipped int
	PixelsRead    int
}

// BloomPyramidCompositor owns the published bloom frame and the last pyramid.
type BloomPyramidCompositor struct {
	cfg BloomConfig
	mu  sync.Mutex
}

// NewBloomPyramidCompositor builds an empty compositor with the given limits.
func NewBloomPyramidCompositor(cfg BloomConfig) *BloomPyramidCompositor {
	copied := cfg
	copied.LevelWeights = append([]float64(nil), cfg.LevelWeights...)
	return &BloomPyramidCompositor{cfg: copied}
}

// Config returns the limits the compositor was built with.
func (c *BloomPyramidCompositor) Config() BloomConfig {
	copied := c.cfg
	copied.LevelWeights = append([]float64(nil), c.cfg.LevelWeights...)
	return copied
}

// KneeWeight returns the soft-knee weight of one luminance value.
func (c *BloomPyramidCompositor) KneeWeight(luma float64) float64 {
	return 0
}

// ThresholdFrame applies clipping, threshold and soft knee to level zero.
func (c *BloomPyramidCompositor) ThresholdFrame(frame BloomFrame) (BloomLevel, error) {
	return BloomLevel{}, errNotImplemented
}

// BuildPyramid thresholds the frame and downsamples every following level.
func (c *BloomPyramidCompositor) BuildPyramid(frame BloomFrame) ([]BloomLevel, error) {
	return nil, errNotImplemented
}

// Compose builds the pyramid, upsamples every level and normalizes the result.
func (c *BloomPyramidCompositor) Compose(frame BloomFrame) (BloomFrame, error) {
	return BloomFrame{}, errNotImplemented
}

// Publish composes one frame and replaces the published frame atomically.
func (c *BloomPyramidCompositor) Publish(frame BloomFrame) error {
	return errNotImplemented
}

// Current returns the published frame and whether one exists.
func (c *BloomPyramidCompositor) Current() (BloomFrame, bool) {
	return BloomFrame{}, false
}

// Levels returns the pyramid of the last published frame.
func (c *BloomPyramidCompositor) Levels() ([]BloomLevel, bool) {
	return nil, false
}

// Stats reports published frames, generated levels, skipped levels and pixels.
func (c *BloomPyramidCompositor) Stats() BloomStats {
	return BloomStats{}
}

// Snapshot exports config, published frame, last pyramid and stats.
func (c *BloomPyramidCompositor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole compositor state from a snapshot.
func (c *BloomPyramidCompositor) Restore(data []byte) error {
	return errNotImplemented
}

// Reset drops the published frame, pyramid and stats but keeps the config.
func (c *BloomPyramidCompositor) Reset() {}
