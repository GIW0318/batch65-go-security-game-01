package task

import (
	"encoding/json"
	"errors"
	"math"
	"sync"
)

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

const (
	bloomSnapshotMagic   = "gsb/batch65-go-game-render-06/bloom-snapshot"
	bloomSnapshotVersion = 1
)

// BloomPyramidCompositor owns the published bloom frame and the last pyramid.
type BloomPyramidCompositor struct {
	cfg BloomConfig
	mu  sync.Mutex

	published    BloomFrame
	hasPublished bool

	lastLevels []BloomLevel
	hasLevels  bool

	stats BloomStats
}

// NewBloomPyramidCompositor builds an empty compositor with the given limits.
func NewBloomPyramidCompositor(cfg BloomConfig) *BloomPyramidCompositor {
	return &BloomPyramidCompositor{cfg: cloneBloomConfig(cfg)}
}

// Config returns the limits the compositor was built with.
func (c *BloomPyramidCompositor) Config() BloomConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneBloomConfig(c.cfg)
}

// KneeWeight returns the soft-knee weight of one luminance value.
func (c *BloomPyramidCompositor) KneeWeight(luma float64) float64 {
	c.mu.Lock()
	threshold := c.cfg.Threshold
	kneeWidth := c.cfg.KneeWidth
	c.mu.Unlock()
	return softKneeWeight(luma, threshold, kneeWidth)
}

// ThresholdFrame applies clipping, threshold and soft knee to level zero.
func (c *BloomPyramidCompositor) ThresholdFrame(frame BloomFrame) (BloomLevel, error) {
	c.mu.Lock()
	cfg := cloneBloomConfig(c.cfg)
	c.mu.Unlock()
	if err := validateBloomFrame(frame); err != nil {
		return BloomLevel{}, err
	}
	if err := checkPixelBudget(frame, cfg); err != nil {
		return BloomLevel{}, err
	}
	return buildThresholdLevel(frame, cfg), nil
}

// BuildPyramid thresholds the frame and downsamples every following level.
func (c *BloomPyramidCompositor) BuildPyramid(frame BloomFrame) ([]BloomLevel, error) {
	c.mu.Lock()
	cfg := cloneBloomConfig(c.cfg)
	c.mu.Unlock()
	if err := validateBloomFrame(frame); err != nil {
		return nil, err
	}
	if err := checkPixelBudget(frame, cfg); err != nil {
		return nil, err
	}
	levels, _, _ := buildPyramidLevels(frame, cfg)
	return levels, nil
}

// Compose builds the pyramid, upsamples every level and normalizes the result.
func (c *BloomPyramidCompositor) Compose(frame BloomFrame) (BloomFrame, error) {
	c.mu.Lock()
	cfg := cloneBloomConfig(c.cfg)
	c.mu.Unlock()
	if err := validateBloomFrame(frame); err != nil {
		return BloomFrame{}, err
	}
	if err := checkPixelBudget(frame, cfg); err != nil {
		return BloomFrame{}, err
	}
	levels, _, _ := buildPyramidLevels(frame, cfg)
	return compositeLevels(levels, frame.Width, frame.Height), nil
}

// Publish composes one frame and replaces the published frame atomically.
func (c *BloomPyramidCompositor) Publish(frame BloomFrame) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	cfg := cloneBloomConfig(c.cfg)
	if err := validateBloomFrame(frame); err != nil {
		return err
	}
	if err := checkPixelBudget(frame, cfg); err != nil {
		return err
	}

	levels, skipped, pixelsRead := buildPyramidLevels(frame, cfg)
	composed := compositeLevels(levels, frame.Width, frame.Height)

	// Whole-frame replacement happens only after every stage succeeded.
	c.published = composed
	c.hasPublished = true
	c.lastLevels = levels
	c.hasLevels = true
	c.stats.Frames++
	c.stats.LevelsBuilt += len(levels)
	c.stats.LevelsSkipped += skipped
	c.stats.PixelsRead += pixelsRead
	return nil
}

// Current returns the published frame and whether one exists.
func (c *BloomPyramidCompositor) Current() (BloomFrame, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasPublished {
		return BloomFrame{}, false
	}
	return cloneBloomFrame(c.published), true
}

// Levels returns the pyramid of the last published frame.
func (c *BloomPyramidCompositor) Levels() ([]BloomLevel, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasLevels {
		return nil, false
	}
	return cloneBloomLevels(c.lastLevels), true
}

// Stats reports published frames, generated levels, skipped levels and pixels.
func (c *BloomPyramidCompositor) Stats() BloomStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}

// Snapshot exports config, published frame, last pyramid and stats.
func (c *BloomPyramidCompositor) Snapshot() ([]byte, error) {
	c.mu.Lock()
	snapshot := bloomSnapshot{
		Magic:     bloomSnapshotMagic,
		Version:   bloomSnapshotVersion,
		Config:    cloneBloomConfig(c.cfg),
		HasFrame:  c.hasPublished,
		HasLevels: c.hasLevels,
		Stats:     c.stats,
	}
	if c.hasPublished {
		frameCopy := cloneBloomFrame(c.published)
		snapshot.Frame = &frameCopy
	}
	if c.hasLevels {
		snapshot.Levels = cloneBloomLevels(c.lastLevels)
	}
	c.mu.Unlock()

	return json.Marshal(snapshot)
}

// Restore replaces the whole compositor state from a snapshot.
func (c *BloomPyramidCompositor) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot bloomSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != bloomSnapshotMagic || snapshot.Version != bloomSnapshotVersion {
		return ErrBadSnapshot
	}

	cfg := cloneBloomConfig(snapshot.Config)

	var published BloomFrame
	if snapshot.HasFrame {
		if snapshot.Frame == nil {
			return ErrBadSnapshot
		}
		if err := validateBloomFrame(*snapshot.Frame); err != nil {
			return ErrBadSnapshot
		}
		published = cloneBloomFrame(*snapshot.Frame)
	}

	levels := cloneBloomLevels(snapshot.Levels)
	if snapshot.HasLevels {
		if len(levels) == 0 {
			return ErrBadSnapshot
		}
		for i := range levels {
			level := &levels[i]
			if level.Width <= 0 || level.Height <= 0 || len(level.Pixels) != level.Width*level.Height {
				return ErrBadSnapshot
			}
			for _, value := range level.Pixels {
				if math.IsNaN(value) || math.IsInf(value, 0) {
					return ErrBadSnapshot
				}
			}
		}
	}

	stats := snapshot.Stats
	if stats.Frames < 0 || stats.LevelsBuilt < 0 || stats.LevelsSkipped < 0 || stats.PixelsRead < 0 {
		return ErrBadSnapshot
	}

	// All decoding and validation succeeded: replace the whole state at once.
	c.mu.Lock()
	c.cfg = cfg
	c.published = published
	c.hasPublished = snapshot.HasFrame
	c.lastLevels = levels
	c.hasLevels = snapshot.HasLevels
	c.stats = stats
	c.mu.Unlock()
	return nil
}

// Reset drops the published frame, pyramid and stats but keeps the config.
func (c *BloomPyramidCompositor) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.published = BloomFrame{}
	c.hasPublished = false
	c.lastLevels = nil
	c.hasLevels = false
	c.stats = BloomStats{}
}

type bloomSnapshot struct {
	Magic     string       `json:"magic"`
	Version   int          `json:"version"`
	Config    BloomConfig  `json:"config"`
	HasFrame  bool         `json:"has_frame"`
	Frame     *BloomFrame  `json:"frame,omitempty"`
	HasLevels bool         `json:"has_levels"`
	Levels    []BloomLevel `json:"levels,omitempty"`
	Stats     BloomStats   `json:"stats"`
}

func cloneBloomFloats(in []float64) []float64 {
	if in == nil {
		return nil
	}
	out := make([]float64, len(in))
	copy(out, in)
	return out
}

func cloneBloomConfig(cfg BloomConfig) BloomConfig {
	copied := cfg
	copied.LevelWeights = cloneBloomFloats(cfg.LevelWeights)
	return copied
}

func cloneBloomFrame(frame BloomFrame) BloomFrame {
	return BloomFrame{
		Width:  frame.Width,
		Height: frame.Height,
		Luma:   cloneBloomFloats(frame.Luma),
	}
}

func cloneBloomLevels(levels []BloomLevel) []BloomLevel {
	if levels == nil {
		return nil
	}
	out := make([]BloomLevel, len(levels))
	for i, level := range levels {
		out[i] = level
		out[i].Pixels = cloneBloomFloats(level.Pixels)
	}
	return out
}

// validateBloomFrame enforces positive dimensions, an exact luma length and
// finite, non-negative luminance values.
func validateBloomFrame(frame BloomFrame) error {
	if frame.Width <= 0 || frame.Height <= 0 {
		return ErrInvalidFrame
	}
	const maxInt = int(^uint(0) >> 1)
	if frame.Width > maxInt/frame.Height {
		return ErrInvalidFrame
	}
	pixelCount := frame.Width * frame.Height
	if len(frame.Luma) != pixelCount {
		return ErrInvalidFrame
	}
	for _, luma := range frame.Luma {
		if math.IsNaN(luma) || math.IsInf(luma, 0) || luma < 0 {
			return ErrInvalidFrame
		}
	}
	return nil
}

// checkPixelBudget enforces the hard per-frame pixel cap; a non-positive cap
// means unlimited.
func checkPixelBudget(frame BloomFrame, cfg BloomConfig) error {
	if cfg.MaxPixelsPerFrame > 0 && frame.Width*frame.Height > cfg.MaxPixelsPerFrame {
		return ErrFrameBudget
	}
	return nil
}

// softKneeWeight maps a luminance value to its quadratic soft-knee weight.
func softKneeWeight(luma, threshold, kneeWidth float64) float64 {
	if luma < threshold {
		return 0
	}
	if kneeWidth <= 0 {
		if luma > threshold {
			return 1
		}
		return 0
	}
	rampEnd := threshold + kneeWidth
	if luma >= rampEnd {
		return 1
	}
	ratio := (luma - threshold) / kneeWidth
	if ratio <= 0 {
		return 0
	}
	if ratio >= 1 {
		return 1
	}
	return ratio * ratio
}

// pixelContribution clips the luminance first and then applies threshold and
// the quadratic soft-knee ramp to the clipped value.
func pixelContribution(luma float64, cfg BloomConfig) float64 {
	clipped := luma
	if cfg.ClipCeiling < luma {
		clipped = cfg.ClipCeiling
	}
	if clipped < cfg.Threshold {
		return 0
	}
	weight := softKneeWeight(clipped, cfg.Threshold, cfg.KneeWidth)
	contribution := (clipped - cfg.Threshold) * weight
	if contribution < 0 {
		return 0
	}
	return contribution
}

func levelWeightFor(weights []float64, index int) float64 {
	if index >= 0 && index < len(weights) {
		return weights[index]
	}
	return 0
}

// buildThresholdLevel is pyramid level zero: the clipped, thresholded and
// soft-knee weighted luminance contribution.
func buildThresholdLevel(frame BloomFrame, cfg BloomConfig) BloomLevel {
	pixels := make([]float64, frame.Width*frame.Height)
	for i, luma := range frame.Luma {
		pixels[i] = pixelContribution(luma, cfg)
	}
	return BloomLevel{
		Index:  0,
		Width:  frame.Width,
		Height: frame.Height,
		Weight: levelWeightFor(cfg.LevelWeights, 0),
		Pixels: pixels,
	}
}

// downsampleAverage2x2 halves each dimension (floor) and averages every full
// two-by-two neighborhood of the source. Odd leftover edge texels are dropped.
func downsampleAverage2x2(src []float64, srcWidth, srcHeight int) (int, int, []float64) {
	dstWidth := srcWidth / 2
	dstHeight := srcHeight / 2
	dst := make([]float64, dstWidth*dstHeight)
	for y := 0; y < dstHeight; y++ {
		srcRow := 2 * y * srcWidth
		for x := 0; x < dstWidth; x++ {
			base := srcRow + 2*x
			dst[y*dstWidth+x] = (src[base] + src[base+1] + src[base+srcWidth] + src[base+srcWidth+1]) / 4
		}
	}
	return dstWidth, dstHeight, dst
}

// naturalLevelCount returns how many levels the dimension-halving chain
// produces including level zero before a dimension reaches zero.
func naturalLevelCount(width, height int) int {
	count := 1
	for {
		width /= 2
		height /= 2
		if width == 0 || height == 0 {
			return count
		}
		count++
	}
}

// buildPyramidLevels constructs the capped pyramid and reports how many
// natural levels the level cap dropped and how many level pixels were built.
func buildPyramidLevels(frame BloomFrame, cfg BloomConfig) (levels []BloomLevel, skipped int, pixelsRead int) {
	levelZero := buildThresholdLevel(frame, cfg)
	levels = []BloomLevel{levelZero}
	pixelsRead += len(levelZero.Pixels)

	natural := naturalLevelCount(frame.Width, frame.Height)
	kept := natural
	if cfg.MaxLevels > 0 && cfg.MaxLevels < natural {
		kept = cfg.MaxLevels
		skipped = natural - cfg.MaxLevels
	}

	for len(levels) < kept {
		previous := levels[len(levels)-1]
		width, height, pixels := downsampleAverage2x2(previous.Pixels, previous.Width, previous.Height)
		index := len(levels)
		levels = append(levels, BloomLevel{
			Index:  index,
			Width:  width,
			Height: height,
			Weight: levelWeightFor(cfg.LevelWeights, index),
			Pixels: pixels,
		})
		pixelsRead += len(pixels)
	}
	return levels, skipped, pixelsRead
}

// upsampleNearest enlarges src to dst dimensions using nearest-neighbor gather
// with floor source coordinates.
func upsampleNearest(src []float64, srcWidth, srcHeight, dstWidth, dstHeight int) []float64 {
	dst := make([]float64, dstWidth*dstHeight)
	for y := 0; y < dstHeight; y++ {
		srcY := y * srcHeight / dstHeight
		for x := 0; x < dstWidth; x++ {
			srcX := x * srcWidth / dstWidth
			dst[y*dstWidth+x] = src[srcY*srcWidth+srcX]
		}
	}
	return dst
}

// compositeLevels walks from the coarsest level to level zero, upsamples the
// running accumulator by nearest neighbor and adds each weighted level, then
// divides by the sum of participating level weights. A zero weight sum yields
// an all-zero frame.
func compositeLevels(levels []BloomLevel, frameWidth, frameHeight int) BloomFrame {
	result := BloomFrame{
		Width:  frameWidth,
		Height: frameHeight,
		Luma:   make([]float64, frameWidth*frameHeight),
	}
	if len(levels) == 0 {
		return result
	}

	weightSum := 0.0
	for _, level := range levels {
		weightSum += level.Weight
	}
	if weightSum == 0 {
		return result
	}

	coarsest := levels[len(levels)-1]
	accumulator := make([]float64, coarsest.Width*coarsest.Height)
	for i, value := range coarsest.Pixels {
		accumulator[i] = value * coarsest.Weight
	}

	for index := len(levels) - 2; index >= 0; index-- {
		current := levels[index]
		coarser := levels[index+1]
		accumulator = upsampleNearest(
			accumulator, coarser.Width, coarser.Height, current.Width, current.Height,
		)
		for i, value := range current.Pixels {
			accumulator[i] += value * current.Weight
		}
	}

	for i, value := range accumulator {
		result.Luma[i] = value / weightSum
	}
	return result
}
