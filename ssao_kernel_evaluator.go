package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while validating frames, kernels, blur requests and
// snapshots.
var (
	ErrInvalidFrame  = errors.New("invalid ssao frame")
	ErrInvalidKernel = errors.New("invalid ssao kernel")
	ErrNoKernel      = errors.New("ssao kernel not set")
	ErrInvalidConfig = errors.New("invalid ssao config")
	ErrBadSnapshot   = errors.New("malformed ssao snapshot")
)

// SsaoConfig carries the occlusion radius, intensity, sampling budgets, blur
// radius, depth tolerance and background depth.
type SsaoConfig struct {
	Radius             float64
	Intensity          float64
	MaxSamplesPerPixel int
	MaxPixelsPerFrame  int
	BlurRadius         int
	DepthRange         float64
	BackgroundDepth    float64
}

// KernelSample is one hemisphere sample as a screen offset and a depth bias.
type KernelSample struct {
	OffsetX   int
	OffsetY   int
	DepthBias float64
}

// SsaoFrame is one CPU-side depth frame.
type SsaoFrame struct {
	FrameID int
	Width   int
	Height  int
	Depth   []float64
}

// SsaoResult holds the per-pixel occlusion rate and which pixels were evaluated.
type SsaoResult struct {
	FrameID   int
	Width     int
	Height    int
	Occlusion []float64
	Evaluated []bool
}

// SsaoStats reports frames, evaluated pixels, samples and skipped pixels.
type SsaoStats struct {
	Frames          int
	PixelsEvaluated int
	SamplesTaken    int
	BudgetSkipped   int
}

// SsaoKernelEvaluator owns the hemisphere kernel, the last result and stats.
type SsaoKernelEvaluator struct {
	cfg    SsaoConfig
	mu     sync.Mutex
	kernel []KernelSample
}

// NewSsaoKernelEvaluator builds an evaluator with the given limits.
func NewSsaoKernelEvaluator(cfg SsaoConfig) *SsaoKernelEvaluator {
	return &SsaoKernelEvaluator{cfg: cfg}
}

// Config returns the limits the evaluator was built with.
func (e *SsaoKernelEvaluator) Config() SsaoConfig {
	return e.cfg
}

// RotationQuarter returns the quarter-turn phase of one pixel in one frame.
func (e *SsaoKernelEvaluator) RotationQuarter(x, y, frameID int) int {
	return 0
}

// SetKernel replaces the hemisphere kernel after validating every sample.
func (e *SsaoKernelEvaluator) SetKernel(samples []KernelSample) error {
	return errNotImplemented
}

// Kernel returns a copy of the current hemisphere kernel.
func (e *SsaoKernelEvaluator) Kernel() []KernelSample {
	return append([]KernelSample(nil), e.kernel...)
}

// Evaluate computes the occlusion rate of every pixel in the frame.
func (e *SsaoKernelEvaluator) Evaluate(frame SsaoFrame) (SsaoResult, error) {
	return SsaoResult{}, errNotImplemented
}

// Blur applies the bilateral blur to an evaluated result.
func (e *SsaoKernelEvaluator) Blur(frame SsaoFrame, result SsaoResult) (SsaoResult, error) {
	return SsaoResult{}, errNotImplemented
}

// OcclusionAt returns the occlusion rate of one pixel of a result.
func (e *SsaoKernelEvaluator) OcclusionAt(result SsaoResult, x, y int) (float64, bool) {
	return 0, false
}

// LastResult returns the most recent evaluated result.
func (e *SsaoKernelEvaluator) LastResult() (SsaoResult, bool) {
	return SsaoResult{}, false
}

// Stats reports frames, evaluated pixels, samples and skipped pixels.
func (e *SsaoKernelEvaluator) Stats() SsaoStats {
	return SsaoStats{}
}

// Snapshot exports config, kernel, last result and stats.
func (e *SsaoKernelEvaluator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole evaluator state from a snapshot.
func (e *SsaoKernelEvaluator) Restore(data []byte) error {
	return errNotImplemented
}

// Reset drops the kernel, last result and stats but keeps the config.
func (e *SsaoKernelEvaluator) Reset() {}
