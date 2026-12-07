package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"sync"
)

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

	loaded      bool
	frameID     int
	width       int
	height      int
	depth       []float64
	results     map[int]FadeResult
	samplesUsed int
	stats       FadeStats
}

// NewSoftParticleDepthFader builds an empty fader with the given limits.
func NewSoftParticleDepthFader(cfg FadeConfig) *SoftParticleDepthFader {
	return &SoftParticleDepthFader{
		cfg:     cfg,
		results: make(map[int]FadeResult),
	}
}

// Config returns the limits the fader was built with.
func (f *SoftParticleDepthFader) Config() FadeConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg
}

// BeginFrame loads one depth buffer and resets the per-frame sample accounting.
func (f *SoftParticleDepthFader) BeginFrame(frame DepthFrame) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := validateDepthFrame(frame); err != nil {
		return err
	}
	if err := validateFadeConfig(f.cfg); err != nil {
		return err
	}

	depth := make([]float64, len(frame.Depth))
	copy(depth, frame.Depth)
	f.loaded = true
	f.frameID = frame.FrameID
	f.width = frame.Width
	f.height = frame.Height
	f.depth = depth
	f.results = make(map[int]FadeResult)
	f.samplesUsed = 0
	f.stats.Frames++
	return nil
}

// Fade samples the scene depth under one fragment and returns its fade result.
func (f *SoftParticleDepthFader) Fade(frag ParticleFragment) (FadeResult, error) {
	if err := validateFragmentFields(frag); err != nil {
		return FadeResult{}, err
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if err := validateFadeConfig(f.cfg); err != nil {
		return FadeResult{}, err
	}
	if !f.loaded {
		return FadeResult{}, ErrNoFrame
	}
	if !f.fragmentPositionValid(frag) {
		return FadeResult{}, ErrInvalidFragment
	}
	return f.fadeLocked(frag), nil
}

// FadeBatch fades a whole batch of fragments in fragment identifier order.
func (f *SoftParticleDepthFader) FadeBatch(frags []ParticleFragment) ([]FadeResult, error) {
	if len(frags) == 0 {
		return []FadeResult{}, nil
	}
	for _, frag := range frags {
		if err := validateFragmentFields(frag); err != nil {
			return nil, err
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if err := validateFadeConfig(f.cfg); err != nil {
		return nil, err
	}
	if !f.loaded {
		return nil, ErrNoFrame
	}
	for _, frag := range frags {
		if !f.fragmentPositionValid(frag) {
			return nil, ErrInvalidFragment
		}
	}

	ordered := make([]ParticleFragment, len(frags))
	copy(ordered, frags)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].ID < ordered[j].ID
	})

	results := make([]FadeResult, len(ordered))
	for i, frag := range ordered {
		results[i] = f.fadeLocked(frag)
	}
	return results, nil
}

// Result returns the cached result of one fragment.
func (f *SoftParticleDepthFader) Result(fragmentID int) (FadeResult, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	result, ok := f.results[fragmentID]
	if !ok || !result.Sampled {
		return FadeResult{}, false
	}
	return result, true
}

// SceneDepthAt returns the scene depth at one screen position of the frame.
func (f *SoftParticleDepthFader) SceneDepthAt(x, y int) (float64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.loaded || x < 0 || y < 0 || x >= f.width || y >= f.height {
		return 0, false
	}
	return f.depth[y*f.width+x], true
}

// SamplesUsed returns how many sample slots the current frame has consumed.
func (f *SoftParticleDepthFader) SamplesUsed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.samplesUsed
}

// FrameID returns the identifier of the loaded depth frame.
func (f *SoftParticleDepthFader) FrameID() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.frameID
}

// Stats reports frames, fragments, sampled, skipped and discarded counts.
func (f *SoftParticleDepthFader) Stats() FadeStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stats
}

// Snapshot exports config, frame, sampled results, used slots and stats.
func (f *SoftParticleDepthFader) Snapshot() ([]byte, error) {
	f.mu.Lock()
	if err := validateFadeConfig(f.cfg); err != nil {
		f.mu.Unlock()
		return nil, err
	}

	results := make([]FadeResult, 0, len(f.results))
	for _, result := range f.results {
		if result.Sampled {
			results = append(results, result)
		}
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].FragmentID < results[j].FragmentID
	})

	snap := faderSnapshot{
		Magic:       faderSnapshotMagic,
		Version:     faderSnapshotVersion,
		Config:      f.cfg,
		HasFrame:    f.loaded,
		FrameID:     f.frameID,
		Width:       f.width,
		Height:      f.height,
		Depth:       append([]float64(nil), f.depth...),
		Results:     results,
		SamplesUsed: f.samplesUsed,
		Stats:       f.stats,
	}
	f.mu.Unlock()

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole fader state from a snapshot.
func (f *SoftParticleDepthFader) Restore(data []byte) error {
	snap, err := decodeFaderSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	depth := append([]float64(nil), snap.Depth...)
	results := make(map[int]FadeResult, len(snap.Results))
	for _, result := range snap.Results {
		results[result.FragmentID] = result
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg = snap.Config
	f.loaded = snap.HasFrame
	f.frameID = snap.FrameID
	f.width = snap.Width
	f.height = snap.Height
	f.depth = depth
	f.results = results
	f.samplesUsed = snap.SamplesUsed
	f.stats = snap.Stats
	return nil
}

// Reset drops the frame, results and stats but keeps the config.
func (f *SoftParticleDepthFader) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loaded = false
	f.frameID = 0
	f.width = 0
	f.height = 0
	f.depth = nil
	f.results = make(map[int]FadeResult)
	f.samplesUsed = 0
	f.stats = FadeStats{}
}

const (
	faderSnapshotMagic   = "soft-particle-depth-fader"
	faderSnapshotVersion = 1
)

type faderSnapshot struct {
	Magic       string       `json:"magic"`
	Version     int          `json:"version"`
	Config      FadeConfig   `json:"config"`
	HasFrame    bool         `json:"has_frame"`
	FrameID     int          `json:"frame_id"`
	Width       int          `json:"width"`
	Height      int          `json:"height"`
	Depth       []float64    `json:"depth"`
	Results     []FadeResult `json:"results"`
	SamplesUsed int          `json:"samples_used"`
	Stats       FadeStats    `json:"stats"`
}

func validateFadeConfig(cfg FadeConfig) error {
	if !finite(cfg.FadeDistance) || cfg.FadeDistance < 0 {
		return ErrInvalidConfig
	}
	if cfg.MaxSamplesPerFrame < 0 {
		return ErrInvalidConfig
	}
	if !finite(cfg.BackgroundDepth) {
		return ErrInvalidConfig
	}
	return nil
}

func validateDepthFrame(frame DepthFrame) error {
	if frame.Width <= 0 || frame.Height <= 0 {
		return ErrInvalidFrame
	}
	if frame.Width > int(^uint(0)>>1)/frame.Height {
		return ErrInvalidFrame
	}
	if len(frame.Depth) != frame.Width*frame.Height {
		return ErrInvalidFrame
	}
	for _, depth := range frame.Depth {
		if !finite(depth) || depth < 0 {
			return ErrInvalidFrame
		}
	}
	return nil
}

func validateFragmentFields(frag ParticleFragment) error {
	if frag.ID <= 0 {
		return ErrInvalidFragment
	}
	if !finite(frag.Depth) || frag.Depth < 0 {
		return ErrInvalidFragment
	}
	if !finite(frag.Opacity) || frag.Opacity < 0 || frag.Opacity > 1 {
		return ErrInvalidFragment
	}
	return nil
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func (f *SoftParticleDepthFader) fragmentPositionValid(frag ParticleFragment) bool {
	return frag.X >= 0 && frag.Y >= 0 && frag.X < f.width && frag.Y < f.height
}

func (f *SoftParticleDepthFader) fadeLocked(frag ParticleFragment) FadeResult {
	if cached, ok := f.results[frag.ID]; ok {
		return cached
	}

	if f.samplesUsed >= f.cfg.MaxSamplesPerFrame {
		result := FadeResult{
			FragmentID: frag.ID,
			Opacity:    frag.Opacity,
			FadeFactor: 1,
			Sampled:    false,
		}
		f.results[frag.ID] = result
		f.stats.Fragments++
		f.stats.Skipped++
		return result
	}

	sceneDepth := f.depth[frag.Y*f.width+frag.X]
	f.samplesUsed++
	f.stats.Fragments++
	f.stats.Sampled++
	result := FadeResult{
		FragmentID: frag.ID,
		Opacity:    frag.Opacity,
		FadeFactor: 1,
		Sampled:    true,
	}

	if sceneDepth == f.cfg.BackgroundDepth {
		f.results[frag.ID] = result
		return result
	}

	depthDelta := sceneDepth - frag.Depth
	if depthDelta < 0 {
		result.Opacity = 0
		result.FadeFactor = 0
		result.Discarded = true
		f.stats.Discarded++
		f.results[frag.ID] = result
		return result
	}
	if depthDelta == 0 {
		result.Opacity = 0
		result.FadeFactor = 0
		f.results[frag.ID] = result
		return result
	}
	if f.cfg.FadeDistance == 0 || depthDelta >= f.cfg.FadeDistance {
		f.results[frag.ID] = result
		return result
	}

	result.FadeFactor = normalizeFloat(depthDelta / f.cfg.FadeDistance)
	result.Opacity = normalizeFloat(frag.Opacity * result.FadeFactor)
	f.results[frag.ID] = result
	return result
}

func normalizeFloat(value float64) float64 {
	normalized, err := strconv.ParseFloat(strconv.FormatFloat(value, 'g', 15, 64), 64)
	if err != nil {
		return value
	}
	return normalized
}

func decodeFaderSnapshot(data []byte) (faderSnapshot, error) {
	var snap faderSnapshot
	if len(data) == 0 {
		return snap, ErrBadSnapshot
	}
	if err := json.Unmarshal(data, &snap); err != nil {
		return snap, ErrBadSnapshot
	}
	if snap.Magic != faderSnapshotMagic || snap.Version != faderSnapshotVersion {
		return snap, ErrBadSnapshot
	}
	if err := validateFadeConfig(snap.Config); err != nil {
		return snap, ErrBadSnapshot
	}
	if snap.SamplesUsed < 0 || snap.SamplesUsed > snap.Config.MaxSamplesPerFrame {
		return snap, ErrBadSnapshot
	}
	if snap.Stats.Frames < 0 || snap.Stats.Fragments < 0 || snap.Stats.Sampled < 0 ||
		snap.Stats.Skipped < 0 || snap.Stats.Discarded < 0 {
		return snap, ErrBadSnapshot
	}

	if snap.HasFrame {
		if err := validateDepthFrame(DepthFrame{
			FrameID: snap.FrameID,
			Width:   snap.Width,
			Height:  snap.Height,
			Depth:   snap.Depth,
		}); err != nil {
			return snap, ErrBadSnapshot
		}
	} else {
		if snap.Width != 0 || snap.Height != 0 || len(snap.Depth) != 0 ||
			snap.SamplesUsed != 0 || len(snap.Results) != 0 {
			return snap, ErrBadSnapshot
		}
	}

	if len(snap.Results) != snap.SamplesUsed {
		return snap, ErrBadSnapshot
	}
	seen := make(map[int]struct{}, len(snap.Results))
	for _, result := range snap.Results {
		if result.FragmentID <= 0 || !result.Sampled || result.Discarded && (result.Opacity != 0 || result.FadeFactor != 0) {
			return snap, ErrBadSnapshot
		}
		if !finite(result.Opacity) || result.Opacity < 0 || result.Opacity > 1 ||
			!finite(result.FadeFactor) || result.FadeFactor < 0 || result.FadeFactor > 1 {
			return snap, ErrBadSnapshot
		}
		if _, ok := seen[result.FragmentID]; ok {
			return snap, ErrBadSnapshot
		}
		seen[result.FragmentID] = struct{}{}
	}
	return snap, nil
}
