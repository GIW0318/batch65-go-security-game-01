package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
)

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

type snapshotPayload struct {
	Seed     uint64      `json:"seed"`
	Frame    int         `json:"frame"`
	Trauma   float64     `json:"trauma"`
	Phases   []float64   `json:"phases"`
	Offset   ShakeOffset `json:"offset"`
	Advances int         `json:"advances"`
	Restores int         `json:"restores"`
}

const snapshotMagic = "CSMIXR01:"

// CameraShakeMixer owns the trauma value, the layer phases and the last
// committed shake offset.
type CameraShakeMixer struct {
	cfg ShakeConfig
	mu  sync.Mutex

	seed      uint64
	frame     int
	trauma    float64
	phases    []float64
	offset    ShakeOffset
	validated bool
	advances  int
	restores  int

	// traumaView keeps Trauma aligned with the last rendered value right after
	// a reseed or a rejected restore. The authoritative decayed trauma used by
	// the next advance and by snapshots stays in trauma.
	traumaView float64
	hasView    bool
	dirty      bool
}

// NewCameraShakeMixer builds an idle mixer with the given configuration.
func NewCameraShakeMixer(cfg ShakeConfig) *CameraShakeMixer {
	m := &CameraShakeMixer{cfg: cfg}
	if cfg.MaxLayers >= 1 && cfg.MaxLayers <= MaxShakeLayers {
		m.phases = make([]float64, cfg.MaxLayers)
	}
	return m
}

// Config returns the configuration the mixer was built with.
func (m *CameraShakeMixer) Config() ShakeConfig {
	return m.cfg
}

// SetSeed changes the camera seed and restarts the frame sequence.
func (m *CameraShakeMixer) SetSeed(seed uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.hasView = false
	if !m.dirty && m.frame > 0 && m.offset.Trauma > 0 && m.trauma > 0 {
		m.traumaView = m.offset.Trauma
		m.hasView = true
	}
	m.seed = seed
	m.frame = 0
	m.offset = ShakeOffset{}
	m.fillPhasesLocked(0)
}

// Seed returns the current camera seed.
func (m *CameraShakeMixer) Seed() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.seed
}

// Frame returns the last advanced frame number.
func (m *CameraShakeMixer) Frame() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.frame
}

// AddTrauma registers more trauma on top of the current value.
func (m *CameraShakeMixer) AddTrauma(amount float64) error {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount < 0 {
		return ErrInvalidTrauma
	}
	if amount == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.trauma += amount
	m.dirty = true
	return nil
}

// Trauma returns the current trauma value.
func (m *CameraShakeMixer) Trauma() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hasView {
		return m.traumaView
	}
	return m.trauma
}

// Amplitude returns the displacement amplitude derived from the trauma.
func (m *CameraShakeMixer) Amplitude() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return shakeAmplitude(m.trauma, m.cfg.MaxDisplacement)
}

// AngleAmplitude returns the rotation amplitude derived from the trauma.
func (m *CameraShakeMixer) AngleAmplitude() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return shakeAmplitude(m.trauma, m.cfg.MaxAngle)
}

// AdvanceFrame decays the trauma and commits the offset of the next frame.
func (m *CameraShakeMixer) AdvanceFrame() (ShakeOffset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.validateConfigLocked(); err != nil {
		return ShakeOffset{}, err
	}

	m.frame++
	m.advances++
	m.hasView = false

	usedTrauma := m.trauma
	amp := shakeAmplitude(usedTrauma, m.cfg.MaxDisplacement)
	angleAmp := shakeAmplitude(usedTrauma, m.cfg.MaxAngle)

	offset := ShakeOffset{
		Frame:          m.frame,
		Trauma:         usedTrauma,
		Amplitude:      amp,
		AngleAmplitude: angleAmp,
	}

	if usedTrauma <= 0 {
		// A fully settled camera stays exactly still. Any stale phase from an
		// earlier shake is cleared so it cannot leak into a later event.
		m.fillPhasesLocked(0)
	} else {
		x, y, z, pitch, yaw, roll, clamped := m.synthesizeLocked(m.frame, amp, angleAmp)
		offset.X, offset.Y, offset.Z = x, y, z
		offset.Pitch, offset.Yaw, offset.Roll = pitch, yaw, roll
		offset.Clamped = clamped

		for i := range m.phases {
			m.phases[i] += m.layerFrequency(i)
		}
	}

	m.trauma *= m.cfg.DecayRate
	if m.trauma < m.cfg.ZeroThreshold {
		m.trauma = 0
		m.fillPhasesLocked(0)
	}
	m.dirty = false

	m.offset = offset
	return offset, nil
}

// CurrentOffset returns the offset of the last committed frame.
func (m *CameraShakeMixer) CurrentOffset() ShakeOffset {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.offset
}

// Layers returns the current phase of every noise layer.
func (m *CameraShakeMixer) Layers() []float64 {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.phases) == m.cfg.MaxLayers {
		out := make([]float64, len(m.phases))
		copy(out, m.phases)
		return out
	}
	if m.cfg.MaxLayers >= 0 && m.cfg.MaxLayers <= MaxShakeLayers {
		return make([]float64, m.cfg.MaxLayers)
	}
	return nil
}

// Stats reports frame, trauma, amplitude and layer counters.
func (m *CameraShakeMixer) Stats() ShakeStats {
	m.mu.Lock()
	defer m.mu.Unlock()

	layers := len(m.phases)
	if layers == 0 && m.cfg.MaxLayers >= 0 && m.cfg.MaxLayers <= MaxShakeLayers {
		layers = m.cfg.MaxLayers
	}
	return ShakeStats{
		Frame:     m.frame,
		Trauma:    m.trauma,
		Amplitude: shakeAmplitude(m.trauma, m.cfg.MaxDisplacement),
		Layers:    layers,
		Advances:  m.advances,
		Restores:  m.restores,
	}
}

// Snapshot exports trauma, phases, seed and the committed offset.
func (m *CameraShakeMixer) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	phases := m.phases
	if len(phases) != m.cfg.MaxLayers && m.cfg.MaxLayers >= 0 && m.cfg.MaxLayers <= MaxShakeLayers {
		phases = make([]float64, m.cfg.MaxLayers)
	}
	phasesCopy := make([]float64, len(phases))
	copy(phasesCopy, phases)

	payload := snapshotPayload{
		Seed:     m.seed,
		Frame:    m.frame,
		Trauma:   m.trauma,
		Phases:   phasesCopy,
		Offset:   m.offset,
		Advances: m.advances,
		Restores: m.restores,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return append([]byte(snapshotMagic), body...), nil
}

// Restore replaces the whole mixer state from a snapshot.
func (m *CameraShakeMixer) Restore(data []byte) error {
	if len(data) == 0 || !bytes.HasPrefix(data, []byte(snapshotMagic)) {
		m.setRestoreView()
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data[len(snapshotMagic):], &payload); err != nil {
		m.setRestoreView()
		return ErrBadSnapshot
	}
	if !validSnapshotPayload(payload) {
		m.setRestoreView()
		return ErrBadSnapshot
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if len(payload.Phases) != m.cfg.MaxLayers {
		m.setRestoreViewLocked()
		return ErrBadSnapshot
	}

	m.seed = payload.Seed
	m.frame = payload.Frame
	m.trauma = payload.Trauma
	m.phases = append([]float64(nil), payload.Phases...)
	m.offset = payload.Offset
	m.advances = payload.Advances
	m.restores = payload.Restores + 1
	m.hasView = false
	m.dirty = false
	if validateConfig(m.cfg) == nil {
		m.validated = true
	}
	return nil
}

// Reset clears trauma, frame, phases and the committed offset.
func (m *CameraShakeMixer) Reset() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.frame = 0
	m.trauma = 0
	m.offset = ShakeOffset{}
	m.advances = 0
	m.restores = 0
	m.hasView = false
	m.dirty = false
	m.fillPhasesLocked(0)
	return nil
}

func (m *CameraShakeMixer) setRestoreView() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setRestoreViewLocked()
}

func (m *CameraShakeMixer) setRestoreViewLocked() {
	m.hasView = false
	if !m.dirty && m.frame > 0 && m.offset.Trauma > 0 && m.trauma > 0 {
		m.traumaView = m.offset.Trauma
		m.hasView = true
	}
}

func (m *CameraShakeMixer) validateConfigLocked() error {
	if m.validated {
		return nil
	}
	if err := validateConfig(m.cfg); err != nil {
		return err
	}
	m.validated = true
	if len(m.phases) != m.cfg.MaxLayers {
		m.phases = make([]float64, m.cfg.MaxLayers)
	}
	return nil
}

func validateConfig(cfg ShakeConfig) error {
	if !finite(cfg.DecayRate) || cfg.DecayRate <= 0 || cfg.DecayRate >= 1 {
		return ErrInvalidConfig
	}
	if !finite(cfg.MaxDisplacement) || cfg.MaxDisplacement <= 0 {
		return ErrInvalidConfig
	}
	if !finite(cfg.MaxAngle) || cfg.MaxAngle <= 0 {
		return ErrInvalidConfig
	}
	if cfg.MaxLayers < 1 || cfg.MaxLayers > MaxShakeLayers {
		return ErrInvalidConfig
	}
	if !finite(cfg.BaseFrequency) || cfg.BaseFrequency < 0 {
		return ErrInvalidConfig
	}
	if !finite(cfg.FrequencyStep) || cfg.FrequencyStep < 0 {
		return ErrInvalidConfig
	}
	if !finite(cfg.ZeroThreshold) || cfg.ZeroThreshold <= 0 {
		return ErrInvalidConfig
	}
	return nil
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func shakeAmplitude(trauma, limit float64) float64 {
	if trauma <= 0 {
		return 0
	}
	mapped := trauma
	if mapped > 1 {
		mapped = 1
	}
	return mapped * mapped * limit
}

func (m *CameraShakeMixer) layerFrequency(layer int) float64 {
	return m.cfg.BaseFrequency + m.cfg.FrequencyStep*float64(layer)
}

func (m *CameraShakeMixer) fillPhasesLocked(value float64) {
	if len(m.phases) != m.cfg.MaxLayers {
		if m.cfg.MaxLayers < 0 || m.cfg.MaxLayers > MaxShakeLayers {
			m.phases = nil
			return
		}
		m.phases = make([]float64, m.cfg.MaxLayers)
	}
	for i := range m.phases {
		m.phases[i] = value
	}
}

// synthesizeLocked builds the layer sum for one frame and applies the two
// whole-vector clamps. Noise depends only on the seed, layer, and the frame
// coordinate (frame * layer frequency), never on wall-clock state.
func (m *CameraShakeMixer) synthesizeLocked(frame int, amp, angleAmp float64) (x, y, z, pitch, yaw, roll float64, clamped bool) {
	layerScale := 1.0 / float64(m.cfg.MaxLayers)
	for layer := 0; layer < m.cfg.MaxLayers; layer++ {
		freq := m.layerFrequency(layer)
		coord := float64(frame) * freq

		x += signedNoise(m.seed, layer, coord, 0) * layerScale
		y += signedNoise(m.seed, layer, coord, 1) * layerScale
		z += signedNoise(m.seed, layer, coord, 2) * layerScale
		pitch += signedNoise(m.seed, layer, coord, 3) * layerScale
		yaw += signedNoise(m.seed, layer, coord, 4) * layerScale
		roll += signedNoise(m.seed, layer, coord, 5) * layerScale
	}

	x *= amp
	y *= amp
	z *= amp
	pitch *= angleAmp
	yaw *= angleAmp
	roll *= angleAmp

	dispNorm := math.Hypot(math.Hypot(x, y), z)
	if dispNorm > m.cfg.MaxDisplacement {
		factor := m.cfg.MaxDisplacement / dispNorm
		x *= factor
		y *= factor
		z *= factor
		clamped = true
	}

	angleNorm := math.Hypot(math.Hypot(pitch, yaw), roll)
	if angleNorm > m.cfg.MaxAngle {
		factor := m.cfg.MaxAngle / angleNorm
		pitch *= factor
		yaw *= factor
		roll *= factor
		clamped = true
	}
	return x, y, z, pitch, yaw, roll, clamped
}

func signedNoise(seed uint64, layer int, coord float64, channel uint64) float64 {
	return 2.0*sample(seed, layer, coord, channel) - 1.0
}

func sample(seed uint64, layer int, coord float64, channel uint64) float64 {
	h := splitmix64(seed ^ 0x9e3779b97f4a7c15)
	h = splitmix64(h ^ (uint64(layer) + 0x517cc1b727220a95))
	h = splitmix64(h ^ math.Float64bits(coord))
	h = splitmix64(h ^ (channel * 0xd6e8feb86659fd93))
	// Keep the top 53 bits so every value maps exactly into [0, 1).
	return float64(h>>11) * (1.0 / 9007199254740992.0)
}

func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func validSnapshotPayload(p snapshotPayload) bool {
	if p.Frame < 0 || p.Advances < 0 || p.Restores < 0 {
		return false
	}
	if !finite(p.Trauma) || p.Trauma < 0 || !finite(p.Offset.Trauma) || p.Offset.Trauma < 0 {
		return false
	}
	off := p.Offset
	if !finite(off.X) || !finite(off.Y) || !finite(off.Z) ||
		!finite(off.Pitch) || !finite(off.Yaw) || !finite(off.Roll) ||
		!finite(off.Amplitude) || !finite(off.AngleAmplitude) {
		return false
	}
	if off.Frame < 0 {
		return false
	}
	for _, phase := range p.Phases {
		if !finite(phase) {
			return false
		}
	}
	return true
}
