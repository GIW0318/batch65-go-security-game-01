package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while loading depth frames, sampling fragments and
// exchanging snapshots.
var (
	ErrInvalidFrame    = errors.New("invalid depth frame")
	ErrNoFrame         = errors.New("depth frame not loaded")
	ErrInvalidFragment = errors.New("invalid particle fragment")
	ErrInvalidConfig   = errors.New("invalid fade config")
	ErrBadSnapshot     = errors.New("malformed particle snapshot")
)

// FadeConfig carries the fade distance, the per-frame sample budget and the
// background depth marker.
type FadeConfig struct {
	FadeDistance       float64
	MaxSamplesPerFrame int
	BackgroundDepth    float64
}

// DepthFrame is one CPU-side scene depth buffer.
type DepthFrame struct {
	FrameID int
	Width   int
	Height  int
	Depth   []float64
}

// ParticleFragment is one particle fragment submitted for fading.
type ParticleFragment struct {
	ID      int
	X       int
	Y       int
	Depth   float64
	Opacity float64
}

// FadeResult reports the faded opacity, the fade factor and the sampling state
// of one fragment.
type FadeResult struct {
	FragmentID int
	Opacity    float64
	FadeFactor float64
	Discarded  bool
	Sampled    bool
}

// FadeStats reports frames, fragments, sampled, skipped and discarded counts.
type FadeStats struct {
	Frames    int
	Fragments int
	Sampled   int
	Skipped   int
	Discarded int
}

// SoftParticleDepthFader owns the loaded depth frame, the sampled results and
// the per-frame sample accounting.
type SoftParticleDepthFader struct {
	cfg FadeConfig
	mu  sync.Mutex
}

// NewSoftParticleDepthFader builds an empty fader with the given limits.
func NewSoftParticleDepthFader(cfg FadeConfig) *SoftParticleDepthFader {
	return &SoftParticleDepthFader{cfg: cfg}
}

// Config returns the limits the fader was built with.
func (f *SoftParticleDepthFader) Config() FadeConfig {
	return f.cfg
}

// BeginFrame loads one depth buffer and resets the per-frame sample accounting.
func (f *SoftParticleDepthFader) BeginFrame(frame DepthFrame) error {
	return errNotImplemented
}

// Fade samples the scene depth under one fragment and returns its fade result.
func (f *SoftParticleDepthFader) Fade(frag ParticleFragment) (FadeResult, error) {
	return FadeResult{}, errNotImplemented
}

// FadeBatch fades a whole batch of fragments in fragment identifier order.
func (f *SoftParticleDepthFader) FadeBatch(frags []ParticleFragment) ([]FadeResult, error) {
	return nil, errNotImplemented
}

// Result returns the cached result of one fragment.
func (f *SoftParticleDepthFader) Result(fragmentID int) (FadeResult, bool) {
	return FadeResult{}, false
}

// SceneDepthAt returns the scene depth at one screen position of the frame.
func (f *SoftParticleDepthFader) SceneDepthAt(x, y int) (float64, bool) {
	return 0, false
}

// SamplesUsed returns how many sample slots the current frame has consumed.
func (f *SoftParticleDepthFader) SamplesUsed() int {
	return 0
}

// FrameID returns the identifier of the loaded depth frame.
func (f *SoftParticleDepthFader) FrameID() int {
	return 0
}

// Stats reports frames, fragments, sampled, skipped and discarded counts.
func (f *SoftParticleDepthFader) Stats() FadeStats {
	return FadeStats{}
}

// Snapshot exports config, frame, sampled results, used slots and stats.
func (f *SoftParticleDepthFader) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole fader state from a snapshot.
func (f *SoftParticleDepthFader) Restore(data []byte) error {
	return errNotImplemented
}

// Reset drops the frame, results and stats but keeps the config.
func (f *SoftParticleDepthFader) Reset() {}
