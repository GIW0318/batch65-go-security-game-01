package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"sync"
)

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

const froxelSnapshotMagic = "FROXEL-SCATTER-INTEGRATOR-V1:\n"
const froxelSnapshotFormat = "gsb/batch65-go-game-render-04/froxel-scattering-integrator/v1"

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

type froxelSnapshot struct {
	Format     string       `json:"format"`
	Version    int          `json:"version"`
	Config     FroxelConfig `json:"config"`
	Front      []FroxelCell `json:"front"`
	Back       []FroxelCell `json:"back"`
	Frame      int          `json:"frame"`
	FrameOpen  bool         `json:"frame_open"`
	Injections int          `json:"injections"`
	Rays       int          `json:"rays"`
	Commits    int          `json:"commits"`
	Restores   int          `json:"restores"`
}

// FroxelScatteringIntegrator owns the front and back froxel grids.
type FroxelScatteringIntegrator struct {
	cfg FroxelConfig
	mu  sync.Mutex

	front []FroxelCell
	back  []FroxelCell

	frame      int
	frameOpen  bool
	injections int
	rays       int
	commits    int
	restores   int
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
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.frame
}

// BeginFrame opens the next frame and clears the back buffer.
func (f *FroxelScatteringIntegrator) BeginFrame() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.frameOpen {
		return ErrFrameOpen
	}
	if err := validateFroxelConfig(f.cfg); err != nil {
		return err
	}

	size := froxelGridSize(f.cfg)
	if len(f.front) != size {
		f.front = make([]FroxelCell, size)
	}
	if len(f.back) != size {
		f.back = make([]FroxelCell, size)
	}
	clear(f.back)

	f.frameOpen = true
	f.injections = 0
	return nil
}

// InjectDensity writes one density value into the back buffer.
func (f *FroxelScatteringIntegrator) InjectDensity(x, y, z int, density float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.frameOpen {
		return ErrFrameNotOpen
	}
	index, ok := froxelIndex(f.cfg, x, y, z)
	if !ok {
		return ErrInvalidFroxel
	}
	if !finiteNonNegative(density) {
		return ErrInvalidValue
	}
	if f.injections >= f.cfg.MaxInjectionsPerFrame {
		return ErrInjectionBudget
	}

	cell := &f.back[index]
	cell.Density = density
	cell.HasDensity = true
	f.injections++
	return nil
}

// InjectLight writes one light direction and irradiance into the back buffer.
func (f *FroxelScatteringIntegrator) InjectLight(x, y, z int, dir Vec3, irradiance RGB) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.frameOpen {
		return ErrFrameNotOpen
	}
	index, ok := froxelIndex(f.cfg, x, y, z)
	if !ok {
		return ErrInvalidFroxel
	}
	if !validLightDirection(dir) || !validNonNegativeRGB(irradiance) {
		return ErrInvalidValue
	}
	if f.injections >= f.cfg.MaxInjectionsPerFrame {
		return ErrInjectionBudget
	}

	cell := &f.back[index]
	cell.LightDir = dir
	cell.Irradiance = irradiance
	cell.HasLight = true
	f.injections++
	return nil
}

// CommitFrame swaps the back buffer into the front buffer.
func (f *FroxelScatteringIntegrator) CommitFrame() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.frameOpen {
		return ErrFrameNotOpen
	}

	f.front, f.back = f.back, f.front
	f.frame++
	f.commits++
	f.frameOpen = false
	return nil
}

// ExtinctionAt returns the committed extinction of one froxel.
func (f *FroxelScatteringIntegrator) ExtinctionAt(x, y, z int) (float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	cell, ok := f.committedCell(x, y, z)
	if !ok {
		return 0, ErrInvalidFroxel
	}
	return cell.Density * f.cfg.Extinction, nil
}

// ScatteringAt returns the committed scattering coefficient of one froxel.
func (f *FroxelScatteringIntegrator) ScatteringAt(x, y, z int) (RGB, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	cell, ok := f.committedCell(x, y, z)
	if !ok {
		return RGB{}, ErrInvalidFroxel
	}
	return f.scatteringCoefficient(cell), nil
}

// Phase returns the forward phase weight for one light direction dot product.
//
// The ray axis is +Z. The stored dot is dot(rayAxis, lightDirection), so a
// light toward the camera-side hemisphere has a negative dot and uses the
// corresponding positive cosine magnitude.
func (f *FroxelScatteringIntegrator) Phase(dot float64) float64 {
	cosine := -dot
	if math.IsNaN(cosine) || cosine <= 0 {
		return 0
	}
	if cosine > 1 {
		cosine = 1
	}

	g := f.cfg.PhaseG
	denominator := 1 + g*g - 2*g*cosine
	if math.IsNaN(denominator) || denominator <= 0 {
		return 0
	}

	denominatorPower := denominator * math.Sqrt(denominator)
	return (1 - g*g) / (4 * math.Pi * denominatorPower)
}

// Ray accumulates one view column from front to back.
func (f *FroxelScatteringIntegrator) Ray(x, y int) (RayResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if x < 0 || x >= f.cfg.Width || y < 0 || y >= f.cfg.Height {
		return RayResult{}, ErrInvalidRay
	}
	f.ensureBuffersLocked()

	result := f.accumulateRayLocked(x, y)
	f.rays++
	return result, nil
}

// RayAll accumulates every view column in row major order.
func (f *FroxelScatteringIntegrator) RayAll() ([]RayResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.cfg.Width <= 0 || f.cfg.Height <= 0 || f.cfg.Depth <= 0 || f.cfg.MaxStepsPerRay <= 0 {
		return nil, ErrInvalidConfig
	}
	f.ensureBuffersLocked()

	columns := f.cfg.Width * f.cfg.Height
	results := make([]RayResult, 0, columns)
	for y := 0; y < f.cfg.Height; y++ {
		for x := 0; x < f.cfg.Width; x++ {
			results = append(results, f.accumulateRayLocked(x, y))
			f.rays++
		}
	}
	return results, nil
}

// Stats reports frame, injection and ray counters.
func (f *FroxelScatteringIntegrator) Stats() FroxelStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	return FroxelStats{
		Frame:      f.frame,
		Injections: f.injections,
		Rays:       f.rays,
		Commits:    f.commits,
		Restores:   f.restores,
	}
}

// Snapshot exports both buffers, the frame number and the counters.
func (f *FroxelScatteringIntegrator) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	payload := froxelSnapshot{
		Format:     froxelSnapshotFormat,
		Version:    1,
		Config:     f.cfg,
		Front:      snapshotCells(f.front, froxelGridSize(f.cfg)),
		Back:       snapshotCells(f.back, froxelGridSize(f.cfg)),
		Frame:      f.frame,
		FrameOpen:  f.frameOpen,
		Injections: f.injections,
		Rays:       f.rays,
		Commits:    f.commits,
		Restores:   f.restores,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	data := make([]byte, 0, len(froxelSnapshotMagic)+len(body))
	data = append(data, froxelSnapshotMagic...)
	data = append(data, body...)
	return data, nil
}

// Restore replaces the whole integrator state from a snapshot.
func (f *FroxelScatteringIntegrator) Restore(data []byte) error {
	if len(data) == 0 || !bytes.HasPrefix(data, []byte(froxelSnapshotMagic)) {
		return ErrBadSnapshot
	}

	var payload froxelSnapshot
	if err := json.Unmarshal(data[len(froxelSnapshotMagic):], &payload); err != nil {
		return ErrBadSnapshot
	}
	if !validFroxelSnapshot(&payload, f.cfg) {
		return ErrBadSnapshot
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.front = payload.Front
	f.back = payload.Back
	f.frame = payload.Frame
	f.frameOpen = payload.FrameOpen
	f.injections = payload.Injections
	f.rays = payload.Rays
	f.commits = payload.Commits
	f.restores = payload.Restores + 1
	return nil
}

// Reset clears both buffers, the frame number and the counters.
func (f *FroxelScatteringIntegrator) Reset() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.front = nil
	f.back = nil
	f.frame = 0
	f.frameOpen = false
	f.injections = 0
	f.rays = 0
	f.commits = 0
	f.restores = 0

	if validateFroxelConfig(f.cfg) == nil {
		size := froxelGridSize(f.cfg)
		f.front = make([]FroxelCell, size)
		f.back = make([]FroxelCell, size)
	}
	return nil
}

func (f *FroxelScatteringIntegrator) ensureBuffersLocked() {
	size := froxelGridSize(f.cfg)
	if len(f.front) != size {
		f.front = make([]FroxelCell, size)
	}
	if len(f.back) != size {
		f.back = make([]FroxelCell, size)
	}
}

func (f *FroxelScatteringIntegrator) committedCell(x, y, z int) (FroxelCell, bool) {
	index, ok := froxelIndex(f.cfg, x, y, z)
	if !ok {
		return FroxelCell{}, false
	}
	if index >= len(f.front) {
		return FroxelCell{}, true
	}
	return f.front[index], true
}

func (f *FroxelScatteringIntegrator) scatteringCoefficient(cell FroxelCell) RGB {
	phaseWeight := 0.0
	if cell.HasLight && validLightDirection(cell.LightDir) {
		phaseWeight = f.Phase(normalizedZDot(cell.LightDir))
	}
	weight := phaseWeight * cell.Density
	return RGB{
		R: cell.Irradiance.R * weight,
		G: cell.Irradiance.G * weight,
		B: cell.Irradiance.B * weight,
	}
}

func (f *FroxelScatteringIntegrator) accumulateRayLocked(x, y int) RayResult {
	steps := f.cfg.Depth
	if f.cfg.MaxStepsPerRay < steps {
		steps = f.cfg.MaxStepsPerRay
	}
	if steps < 0 {
		steps = 0
	}

	radiance := RGB{}
	transmittance := 1.0
	columnBase := (x*f.cfg.Height + y) * f.cfg.Depth

	for step := 0; step < steps; step++ {
		cell := f.front[columnBase+step]
		scattering := f.scatteringCoefficient(cell)

		radiance.R += transmittance * scattering.R
		radiance.G += transmittance * scattering.G
		radiance.B += transmittance * scattering.B

		opticalDepth := cell.Density * f.cfg.Extinction
		transmittance *= math.Exp(-opticalDepth)
	}

	ambient := f.cfg.Ambient
	radiance.R += transmittance * ambient.R
	radiance.G += transmittance * ambient.G
	radiance.B += transmittance * ambient.B

	return RayResult{
		X:             x,
		Y:             y,
		Radiance:      radiance,
		Transmittance: transmittance,
		Steps:         steps,
		Frame:         f.frame,
	}
}

func validateFroxelConfig(cfg FroxelConfig) error {
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Depth <= 0 ||
		cfg.MaxInjectionsPerFrame <= 0 || cfg.MaxStepsPerRay <= 0 {
		return ErrInvalidConfig
	}
	if !finiteFloat(cfg.Extinction) || cfg.Extinction <= 0 {
		return ErrInvalidConfig
	}
	if !finiteFloat(cfg.PhaseG) || cfg.PhaseG < -0.99 || cfg.PhaseG > 0.99 {
		return ErrInvalidConfig
	}
	for _, component := range [3]float64{cfg.Ambient.R, cfg.Ambient.G, cfg.Ambient.B} {
		if !finiteFloat(component) || component < 0 || component > 1 {
			return ErrInvalidConfig
		}
	}
	return nil
}

func validFroxelSnapshot(snapshot *froxelSnapshot, cfg FroxelConfig) bool {
	if snapshot.Format != froxelSnapshotFormat || snapshot.Version != 1 {
		return false
	}
	if validateFroxelConfig(snapshot.Config) != nil || snapshot.Config != cfg {
		return false
	}

	size := froxelGridSize(cfg)
	if len(snapshot.Front) != size || len(snapshot.Back) != size {
		return false
	}
	if snapshot.Frame < 0 || snapshot.Injections < 0 || snapshot.Rays < 0 ||
		snapshot.Commits < 0 || snapshot.Restores < 0 {
		return false
	}
	if snapshot.Frame != snapshot.Commits || snapshot.Injections > cfg.MaxInjectionsPerFrame {
		return false
	}

	for index := range snapshot.Front {
		if !validFroxelCell(snapshot.Front[index]) {
			return false
		}
	}
	for index := range snapshot.Back {
		if !validFroxelCell(snapshot.Back[index]) {
			return false
		}
	}
	return true
}

func validFroxelCell(cell FroxelCell) bool {
	return finiteNonNegative(cell.Density) &&
		validNonNegativeRGB(cell.Irradiance) &&
		finiteFloat(cell.LightDir.X) &&
		finiteFloat(cell.LightDir.Y) &&
		finiteFloat(cell.LightDir.Z) &&
		(!cell.HasLight || validLightDirection(cell.LightDir))
}

func froxelGridSize(cfg FroxelConfig) int {
	return cfg.Width * cfg.Height * cfg.Depth
}

func snapshotCells(cells []FroxelCell, size int) []FroxelCell {
	if len(cells) == size {
		return append([]FroxelCell(nil), cells...)
	}
	result := make([]FroxelCell, size)
	copy(result, cells)
	return result
}

func froxelIndex(cfg FroxelConfig, x, y, z int) (int, bool) {
	if x < 0 || x >= cfg.Width || y < 0 || y >= cfg.Height || z < 0 || z >= cfg.Depth {
		return 0, false
	}
	return ((x*cfg.Height+y)*cfg.Depth + z), true
}

func normalizedZDot(dir Vec3) float64 {
	length := math.Hypot(dir.X, math.Hypot(dir.Y, dir.Z))
	if !finiteFloat(length) || length == 0 {
		return 0
	}
	return dir.Z / length
}

func validLightDirection(dir Vec3) bool {
	return finiteFloat(dir.X) && finiteFloat(dir.Y) && finiteFloat(dir.Z) &&
		(dir.X != 0 || dir.Y != 0 || dir.Z != 0)
}

func validNonNegativeRGB(value RGB) bool {
	return finiteNonNegative(value.R) && finiteNonNegative(value.G) && finiteNonNegative(value.B)
}

func finiteNonNegative(value float64) bool {
	return finiteFloat(value) && value >= 0
}

func finiteFloat(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
