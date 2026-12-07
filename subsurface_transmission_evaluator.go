package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering materials and while evaluating samples.
var (
	ErrInvalidConfig       = errors.New("invalid transmission configuration")
	ErrInvalidThicknessMap = errors.New("invalid thickness map")
	ErrInvalidMaterial     = errors.New("invalid material")
	ErrMaterialExists      = errors.New("material already registered")
	ErrMaterialNotFound    = errors.New("material not found")
	ErrNoThicknessMap      = errors.New("thickness map not set")
	ErrInvalidRequest      = errors.New("invalid sample request")
	ErrBadSnapshot         = errors.New("malformed transmission snapshot")
)

// Vec3 is a direction or position in scene space.
type Vec3 struct {
	X, Y, Z float64
}

// RGB is one linear colour or energy triple.
type RGB struct {
	R, G, B float64
}

// TransmissionConfig carries the energy budget, the radius cap and the
// per-frame sample bound.
type TransmissionConfig struct {
	IncidentEnergy     float64
	MaxScatterRadius   float64
	MaxSamplesPerFrame int
}

// SubsurfaceMaterial describes one translucent material.
type SubsurfaceMaterial struct {
	ID             string
	ScatterColor   RGB
	ScatterRadius  float64
	ThicknessScale float64
}

// SampleRequest asks for one transmission evaluation.
type SampleRequest struct {
	MaterialID string
	PixelX     int
	PixelY     int
	Normal     Vec3
	Light      Vec3
}

// TransmissionSample is the evaluated transmission and diffuse pair.
type TransmissionSample struct {
	MaterialID   string
	PixelX       int
	PixelY       int
	Thickness    float64
	PathLength   float64
	Transmission RGB
	Diffuse      RGB
	Backlit      bool
	Phase        float64
	Updated      bool
	Frame        int
}

// FrameResult is the outcome of one evaluation frame.
type FrameResult struct {
	Frame     int
	Samples   []TransmissionSample
	Processed int
	Remaining int
}

// TransmissionStats reports the evaluator counters.
type TransmissionStats struct {
	Materials           int
	Pending             int
	Processed           int
	Skipped             int
	Frames              int
	ThicknessGeneration int
	Restores            int
}

// SubsurfaceTransmissionEvaluator owns the material table, the thickness map
// and the pending sample cursor.
type SubsurfaceTransmissionEvaluator struct {
	cfg TransmissionConfig
	mu  sync.Mutex
}

// NewSubsurfaceTransmissionEvaluator builds an empty evaluator.
func NewSubsurfaceTransmissionEvaluator(cfg TransmissionConfig) *SubsurfaceTransmissionEvaluator {
	return &SubsurfaceTransmissionEvaluator{cfg: cfg}
}

// Config returns the configuration the evaluator was built with.
func (e *SubsurfaceTransmissionEvaluator) Config() TransmissionConfig {
	return e.cfg
}

// SetThicknessMap installs a new thickness map and advances its generation.
func (e *SubsurfaceTransmissionEvaluator) SetThicknessMap(width, height int, values []float64) error {
	return errNotImplemented
}

// ThicknessGeneration returns the generation of the current thickness map.
func (e *SubsurfaceTransmissionEvaluator) ThicknessGeneration() int {
	return 0
}

// RegisterMaterial adds one translucent material.
func (e *SubsurfaceTransmissionEvaluator) RegisterMaterial(m SubsurfaceMaterial) error {
	return errNotImplemented
}

// MaterialCount returns the number of registered materials.
func (e *SubsurfaceTransmissionEvaluator) MaterialCount() int {
	return 0
}

// SubmitSamples replaces the pending sample sequence.
func (e *SubsurfaceTransmissionEvaluator) SubmitSamples(reqs []SampleRequest) error {
	return errNotImplemented
}

// PendingCount returns the number of samples not yet evaluated.
func (e *SubsurfaceTransmissionEvaluator) PendingCount() int {
	return 0
}

// ProcessFrame evaluates up to the per-frame sample bound.
func (e *SubsurfaceTransmissionEvaluator) ProcessFrame() (FrameResult, error) {
	return FrameResult{}, errNotImplemented
}

// Evaluate computes one sample immediately.
func (e *SubsurfaceTransmissionEvaluator) Evaluate(req SampleRequest) (TransmissionSample, error) {
	return TransmissionSample{}, errNotImplemented
}

// Stats reports material, pending and frame counters.
func (e *SubsurfaceTransmissionEvaluator) Stats() TransmissionStats {
	return TransmissionStats{}
}

// Snapshot exports materials, thickness map, pending samples and cursor.
func (e *SubsurfaceTransmissionEvaluator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole evaluator state from a snapshot.
func (e *SubsurfaceTransmissionEvaluator) Restore(data []byte) error {
	return errNotImplemented
}

// Reset clears materials, thickness map, pending samples and counters.
func (e *SubsurfaceTransmissionEvaluator) Reset() error {
	return errNotImplemented
}
