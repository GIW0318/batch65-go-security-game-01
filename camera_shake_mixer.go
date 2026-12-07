package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// MaxShakeLayers is the hard bound on noise layers per camera.
const MaxShakeLayers = 8

// Errors reported while driving the camera shake mixer.
var (
	ErrInvalidConfig = errors.New("invalid shake configuration")
	ErrInvalidTrauma = errors.New("invalid trauma amount")
	ErrBadSnapshot   = errors.New("malformed shake snapshot")
)

// ShakeConfig carries the decay, the hard limits and the layer layout.
type ShakeConfig struct {
	DecayRate       float64
	MaxDisplacement float64
	MaxAngle        float64
	MaxLayers       int
	BaseFrequency   float64
	FrequencyStep   float64
	ZeroThreshold   float64
}

// ShakeOffset is the camera perturbation committed for one frame.
type ShakeOffset struct {
	X, Y, Z          float64
	Pitch, Yaw, Roll float64
	Frame            int
	Trauma           float64
	Amplitude        float64
	AngleAmplitude   float64
	Clamped          bool
}

// ShakeStats reports the current mixer counters.
type ShakeStats struct {
	Frame     int
	Trauma    float64
	Amplitude float64
	Layers    int
	Advances  int
	Restores  int
}

// CameraShakeMixer owns the trauma value, the layer phases and the last
// committed shake offset.
type CameraShakeMixer struct {
	cfg ShakeConfig
	mu  sync.Mutex
}

// NewCameraShakeMixer builds an idle mixer with the given configuration.
func NewCameraShakeMixer(cfg ShakeConfig) *CameraShakeMixer {
	return &CameraShakeMixer{cfg: cfg}
}

// Config returns the configuration the mixer was built with.
func (m *CameraShakeMixer) Config() ShakeConfig {
	return m.cfg
}

// SetSeed changes the camera seed and restarts the frame sequence.
func (m *CameraShakeMixer) SetSeed(seed uint64) {
}

// Seed returns the current camera seed.
func (m *CameraShakeMixer) Seed() uint64 {
	return 0
}

// Frame returns the last advanced frame number.
func (m *CameraShakeMixer) Frame() int {
	return 0
}

// AddTrauma registers more trauma on top of the current value.
func (m *CameraShakeMixer) AddTrauma(amount float64) error {
	return errNotImplemented
}

// Trauma returns the current trauma value.
func (m *CameraShakeMixer) Trauma() float64 {
	return 0
}

// Amplitude returns the displacement amplitude derived from the trauma.
func (m *CameraShakeMixer) Amplitude() float64 {
	return 0
}

// AngleAmplitude returns the rotation amplitude derived from the trauma.
func (m *CameraShakeMixer) AngleAmplitude() float64 {
	return 0
}

// AdvanceFrame decays the trauma and commits the offset of the next frame.
func (m *CameraShakeMixer) AdvanceFrame() (ShakeOffset, error) {
	return ShakeOffset{}, errNotImplemented
}

// CurrentOffset returns the offset of the last committed frame.
func (m *CameraShakeMixer) CurrentOffset() ShakeOffset {
	return ShakeOffset{}
}

// Layers returns the current phase of every noise layer.
func (m *CameraShakeMixer) Layers() []float64 {
	return nil
}

// Stats reports frame, trauma, amplitude and layer counters.
func (m *CameraShakeMixer) Stats() ShakeStats {
	return ShakeStats{}
}

// Snapshot exports trauma, phases, seed and the committed offset.
func (m *CameraShakeMixer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole mixer state from a snapshot.
func (m *CameraShakeMixer) Restore(data []byte) error {
	return errNotImplemented
}

// Reset clears trauma, frame, phases and the committed offset.
func (m *CameraShakeMixer) Reset() error {
	return errNotImplemented
}
