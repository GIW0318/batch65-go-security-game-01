package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while injecting froxels and while accumulating rays.
var (
	ErrInvalidConfig   = errors.New("invalid froxel configuration")
	ErrFrameOpen       = errors.New("a froxel frame is already open")
	ErrFrameNotOpen    = errors.New("no froxel frame is open")
	ErrInvalidFroxel   = errors.New("froxel coordinate out of range")
	ErrInvalidValue    = errors.New("invalid froxel value")
	ErrInjectionBudget = errors.New("froxel injection budget exhausted")
	ErrInvalidRay      = errors.New("ray column out of range")
	ErrBadSnapshot     = errors.New("malformed froxel snapshot")
)

// Vec3 is a direction in scene space.
type Vec3 struct {
	X, Y, Z float64
}

// RGB is one linear colour or radiance triple.
type RGB struct {
	R, G, B float64
}

// FroxelConfig carries the grid resolution, the medium constants and the
// per-frame budgets.
type FroxelConfig struct {
	Width, Height, Depth  int
	Extinction            float64
	PhaseG                float64
	MaxInjectionsPerFrame int
	MaxStepsPerRay        int
	Ambient               RGB
}

// FroxelCell is one cell of the double buffered grid.
type FroxelCell struct {
	Density    float64
	Irradiance RGB
	LightDir   Vec3
	HasDensity bool
	HasLight   bool
}

// RayResult is one accumulated view ray.
type RayResult struct {
	X, Y          int
	Radiance      RGB
	Transmittance float64
	Steps         int
	Frame         int
}

// FroxelStats reports the integrator counters.
type FroxelStats struct {
	Frame      int
	Injections int
	Rays       int
	Commits    int
	Restores   int
}

// FroxelScatteringIntegrator owns the front and back froxel grids.
type FroxelScatteringIntegrator struct {
	cfg FroxelConfig
	mu  sync.Mutex
}

// NewFroxelScatteringIntegrator builds an empty integrator.
func NewFroxelScatteringIntegrator(cfg FroxelConfig) *FroxelScatteringIntegrator {
	return &FroxelScatteringIntegrator{cfg: cfg}
}

// Config returns the configuration the integrator was built with.
func (f *FroxelScatteringIntegrator) Config() FroxelConfig {
	return f.cfg
}

// Frame returns the last committed frame number.
func (f *FroxelScatteringIntegrator) Frame() int {
	return 0
}

// BeginFrame opens the next frame and clears the back buffer.
func (f *FroxelScatteringIntegrator) BeginFrame() error {
	return errNotImplemented
}

// InjectDensity writes one density value into the back buffer.
func (f *FroxelScatteringIntegrator) InjectDensity(x, y, z int, density float64) error {
	return errNotImplemented
}

// InjectLight writes one light direction and irradiance into the back buffer.
func (f *FroxelScatteringIntegrator) InjectLight(x, y, z int, dir Vec3, irradiance RGB) error {
	return errNotImplemented
}

// CommitFrame swaps the back buffer into the front buffer.
func (f *FroxelScatteringIntegrator) CommitFrame() error {
	return errNotImplemented
}

// ExtinctionAt returns the committed extinction of one froxel.
func (f *FroxelScatteringIntegrator) ExtinctionAt(x, y, z int) (float64, error) {
	return 0, errNotImplemented
}

// ScatteringAt returns the committed scattering coefficient of one froxel.
func (f *FroxelScatteringIntegrator) ScatteringAt(x, y, z int) (RGB, error) {
	return RGB{}, errNotImplemented
}

// Phase returns the forward phase weight for one light direction dot product.
func (f *FroxelScatteringIntegrator) Phase(dot float64) float64 {
	return 0
}

// Ray accumulates one view column from front to back.
func (f *FroxelScatteringIntegrator) Ray(x, y int) (RayResult, error) {
	return RayResult{}, errNotImplemented
}

// RayAll accumulates every view column in row major order.
func (f *FroxelScatteringIntegrator) RayAll() ([]RayResult, error) {
	return nil, errNotImplemented
}

// Stats reports frame, injection and ray counters.
func (f *FroxelScatteringIntegrator) Stats() FroxelStats {
	return FroxelStats{}
}

// Snapshot exports both buffers, the frame number and the counters.
func (f *FroxelScatteringIntegrator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole integrator state from a snapshot.
func (f *FroxelScatteringIntegrator) Restore(data []byte) error {
	return errNotImplemented
}

// Reset clears both buffers, the frame number and the counters.
func (f *FroxelScatteringIntegrator) Reset() error {
	return errNotImplemented
}
