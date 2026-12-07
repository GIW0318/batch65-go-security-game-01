package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sync"
)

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

const ssaoSnapshotMagic = "gsb/batch65-go-game-render-07/ssao-snapshot"
const ssaoSnapshotVersion = 1

// ssaoSnapshotPayload is the self-describing, deterministic state envelope.
// The magic and version let Restore reject payloads that were not produced by
// this evaluator without touching the live state.
type ssaoSnapshotPayload struct {
	Magic   string         `json:"magic"`
	Version int            `json:"version"`
	Config  SsaoConfig     `json:"config"`
	FrameID int            `json:"frame_id"`
	Kernel  []KernelSample `json:"kernel"`
	Stats   SsaoStats      `json:"stats"`
	Result  *SsaoResult    `json:"result"`
}

// SsaoKernelEvaluator owns the hemisphere kernel, the last result and stats.
type SsaoKernelEvaluator struct {
	cfg        SsaoConfig
	mu         sync.Mutex
	kernel     []KernelSample
	stats      SsaoStats
	lastResult *SsaoResult
}

// NewSsaoKernelEvaluator builds an evaluator with the given limits.
func NewSsaoKernelEvaluator(cfg SsaoConfig) *SsaoKernelEvaluator {
	return &SsaoKernelEvaluator{cfg: cfg}
}

// Config returns the limits the evaluator was built with.
func (e *SsaoKernelEvaluator) Config() SsaoConfig {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// RotationQuarter returns the quarter-turn phase of one pixel in one frame.
// The phase is (x + y + frameID) modulo four: the same pixel in the same
// frame is always constant and the result does not depend on traversal order.
func (e *SsaoKernelEvaluator) RotationQuarter(x, y, frameID int) int {
	return modQuarter(x + y + frameID)
}

// modQuarter reduces v to the non-negative range [0, 3].
func modQuarter(v int) int {
	r := v % 4
	if r < 0 {
		r += 4
	}
	return r
}

// rotateQuarterOffset rotates a screen-space offset by phase quarter-turns
// around the surface normal. Phase one applies the canonical 90-degree
// rotation matrix (dx, dy) -> (-dy, dx) in screen coordinates (x right,
// y down); every extra phase adds another quarter turn.
func rotateQuarterOffset(dx, dy, phase int) (int, int) {
	switch modQuarter(phase) {
	case 0:
		return dx, dy
	case 1:
		return -dy, dx
	case 2:
		return -dx, -dy
	default:
		return dy, -dx
	}
}

func validateSsaoFrame(frame SsaoFrame) error {
	if frame.Width <= 0 || frame.Height <= 0 {
		return ErrInvalidFrame
	}
	if len(frame.Depth) != frame.Width*frame.Height {
		return ErrInvalidFrame
	}
	for _, depth := range frame.Depth {
		if math.IsNaN(depth) || math.IsInf(depth, 0) || depth < 0 {
			return ErrInvalidFrame
		}
	}
	return nil
}

func validateKernel(samples []KernelSample) error {
	if len(samples) == 0 {
		return ErrInvalidKernel
	}
	allDegenerate := true
	for _, sample := range samples {
		if math.IsNaN(sample.DepthBias) || math.IsInf(sample.DepthBias, 0) || sample.DepthBias > 0 {
			return ErrInvalidKernel
		}
		if sample.OffsetX != 0 || sample.OffsetY != 0 || sample.DepthBias != 0 {
			allDegenerate = false
		}
	}
	if allDegenerate {
		return ErrInvalidKernel
	}
	return nil
}

func cloneKernel(samples []KernelSample) []KernelSample {
	return append([]KernelSample(nil), samples...)
}

func cloneFloats(values []float64) []float64 {
	return append([]float64(nil), values...)
}

func cloneBools(values []bool) []bool {
	return append([]bool(nil), values...)
}

func cloneResult(result SsaoResult) SsaoResult {
	copied := result
	copied.Occlusion = cloneFloats(result.Occlusion)
	copied.Evaluated = cloneBools(result.Evaluated)
	return copied
}

// SetKernel replaces the hemisphere kernel after validating every sample.
func (e *SsaoKernelEvaluator) SetKernel(samples []KernelSample) error {
	if err := validateKernel(samples); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.kernel = cloneKernel(samples)
	return nil
}

// Kernel returns a copy of the current hemisphere kernel.
func (e *SsaoKernelEvaluator) Kernel() []KernelSample {
	e.mu.Lock()
	defer e.mu.Unlock()
	return cloneKernel(e.kernel)
}

// Evaluate computes the occlusion rate of every pixel in the frame.
func (e *SsaoKernelEvaluator) Evaluate(frame SsaoFrame) (SsaoResult, error) {
	if err := validateSsaoFrame(frame); err != nil {
		return SsaoResult{}, err
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if len(e.kernel) == 0 {
		return SsaoResult{}, ErrNoKernel
	}

	width, height := frame.Width, frame.Height
	pixelCount := width * height

	result := SsaoResult{
		FrameID:   frame.FrameID,
		Width:     width,
		Height:    height,
		Occlusion: make([]float64, pixelCount),
		Evaluated: make([]bool, pixelCount),
	}

	// Per-pixel sample budget: only the first samplesPerPixel kernel samples
	// participate; a non-positive cap means no sampling at all.
	samplesPerPixel := len(e.kernel)
	switch {
	case e.cfg.MaxSamplesPerPixel <= 0:
		samplesPerPixel = 0
	case e.cfg.MaxSamplesPerPixel < samplesPerPixel:
		samplesPerPixel = e.cfg.MaxSamplesPerPixel
	}

	// Per-frame pixel budget: the first evaluatedLimit pixels in row-major
	// order are evaluated; every later pixel stays zero and unevaluated.
	evaluatedLimit := pixelCount
	if e.cfg.MaxPixelsPerFrame <= 0 || e.cfg.MaxPixelsPerFrame < evaluatedLimit {
		evaluatedLimit = e.cfg.MaxPixelsPerFrame
	}
	if evaluatedLimit < 0 {
		evaluatedLimit = 0
	}

	evaluatedPixels := 0
	samplesTaken := 0
	skippedPixels := 0

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			index := y*width + x
			if index >= evaluatedLimit {
				skippedPixels++
				continue
			}

			result.Evaluated[index] = true
			evaluatedPixels++

			if samplesPerPixel == 0 {
				continue
			}

			phase := modQuarter(x + y + frame.FrameID)
			centerDepth := frame.Depth[index]
			occludedSamples := 0

			for sampleIndex := 0; sampleIndex < samplesPerPixel; sampleIndex++ {
				sample := e.kernel[sampleIndex]
				offsetX, offsetY := rotateQuarterOffset(sample.OffsetX, sample.OffsetY, phase)
				sampleX := x + offsetX
				sampleY := y + offsetY

				// Every used sample counts toward the pixel's denominator,
				// including samples whose rotated offset leaves the frame.
				samplesTaken++

				if sampleX < 0 || sampleY < 0 || sampleX >= width || sampleY >= height {
					continue
				}

				sampleDepth := centerDepth + sample.DepthBias
				sceneDepth := frame.Depth[sampleY*width+sampleX]
				depthDelta := sampleDepth - sceneDepth
				if depthDelta > 0 && depthDelta <= e.cfg.Radius {
					occludedSamples++
				}
			}

			result.Occlusion[index] =
				float64(occludedSamples) / float64(samplesPerPixel) * e.cfg.Intensity
		}
	}

	e.stats.Frames++
	e.stats.PixelsEvaluated += evaluatedPixels
	e.stats.SamplesTaken += samplesTaken
	e.stats.BudgetSkipped += skippedPixels

	stored := cloneResult(result)
	e.lastResult = &stored

	return result, nil
}

// Blur applies the bilateral blur to an evaluated result. Neighbour weights
// fade with the absolute depth difference over DepthRange; the centre pixel
// never participates in the neighbour normalisation. Unevaluated pixels are
// copied through unchanged and never act as neighbours.
func (e *SsaoKernelEvaluator) Blur(frame SsaoFrame, result SsaoResult) (SsaoResult, error) {
	if err := validateSsaoFrame(frame); err != nil {
		return SsaoResult{}, err
	}

	width, height := frame.Width, frame.Height
	pixelCount := width * height
	if result.Width != width || result.Height != height || len(result.Occlusion) != pixelCount {
		return SsaoResult{}, ErrInvalidFrame
	}

	evaluated := result.Evaluated
	if len(evaluated) == 0 {
		// A result built by hand without an evaluation mask is treated as
		// fully evaluated.
		evaluated = make([]bool, pixelCount)
		for i := range evaluated {
			evaluated[i] = true
		}
	} else if len(evaluated) != pixelCount {
		return SsaoResult{}, ErrInvalidFrame
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	blurred := SsaoResult{
		FrameID:   result.FrameID,
		Width:     width,
		Height:    height,
		Occlusion: cloneFloats(result.Occlusion),
		Evaluated: cloneBools(evaluated),
	}

	radius := e.cfg.BlurRadius
	if radius < 0 {
		radius = 0
	}
	depthRange := e.cfg.DepthRange

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			centerIndex := y*width + x
			if !evaluated[centerIndex] {
				continue
			}

			weightSum := 0.0
			weightedOcclusion := 0.0

			for neighborY := y - radius; neighborY <= y+radius; neighborY++ {
				if neighborY < 0 || neighborY >= height {
					continue
				}
				for neighborX := x - radius; neighborX <= x+radius; neighborX++ {
					if neighborX < 0 || neighborX >= width {
						continue
					}
					if neighborX == x && neighborY == y {
						continue
					}
					neighborIndex := neighborY*width + neighborX
					if !evaluated[neighborIndex] {
						continue
					}

					depthDifference := math.Abs(frame.Depth[neighborIndex] - frame.Depth[centerIndex])
					weight := 0.0
					switch {
					case depthRange > 0:
						weight = 1 - depthDifference/depthRange
						if weight < 0 {
							weight = 0
						}
					case depthDifference == 0:
						weight = 1
					}

					weightSum += weight
					weightedOcclusion += weight * result.Occlusion[neighborIndex]
				}
			}

			if weightSum == 0 {
				// No usable neighbour weight: keep the raw occlusion instead
				// of dividing by zero.
				continue
			}
			blurred.Occlusion[centerIndex] = weightedOcclusion / weightSum
		}
	}

	return blurred, nil
}

// OcclusionAt returns the occlusion rate of one pixel of a result. The boolean
// reports whether the coordinate addresses a valid pixel of the result.
func (e *SsaoKernelEvaluator) OcclusionAt(result SsaoResult, x, y int) (float64, bool) {
	if x < 0 || y < 0 || result.Width <= 0 || result.Height <= 0 ||
		x >= result.Width || y >= result.Height {
		return 0, false
	}
	index := y*result.Width + x
	if index < 0 || index >= len(result.Occlusion) {
		return 0, false
	}
	return result.Occlusion[index], true
}

// LastResult returns the most recent result produced by Evaluate.
func (e *SsaoKernelEvaluator) LastResult() (SsaoResult, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lastResult == nil {
		return SsaoResult{}, false
	}
	return cloneResult(*e.lastResult), true
}

// Stats reports frames, evaluated pixels, samples and skipped pixels.
func (e *SsaoKernelEvaluator) Stats() SsaoStats {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stats
}

// Snapshot exports config, kernel, frame id, last result and stats as one
// self-describing JSON envelope.
func (e *SsaoKernelEvaluator) Snapshot() ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	payload := ssaoSnapshotPayload{
		Magic:   ssaoSnapshotMagic,
		Version: ssaoSnapshotVersion,
		Config:  e.cfg,
		Kernel:  cloneKernel(e.kernel),
		Stats:   e.stats,
	}
	if e.lastResult != nil {
		result := cloneResult(*e.lastResult)
		payload.Result = &result
		payload.FrameID = result.FrameID
	}

	return json.Marshal(payload)
}

// Restore replaces the whole evaluator state from a snapshot. An empty or
// unrecognisable payload returns ErrBadSnapshot and leaves the current state
// unchanged; decoding and validation complete before any live field is touched.
func (e *SsaoKernelEvaluator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload ssaoSnapshotPayload
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&payload); err != nil {
		return ErrBadSnapshot
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if payload.Magic != ssaoSnapshotMagic || payload.Version != ssaoSnapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateKernel(payload.Kernel); err != nil {
		return ErrBadSnapshot
	}
	if payload.Result != nil {
		result := payload.Result
		if result.Width <= 0 || result.Height <= 0 ||
			len(result.Occlusion) != result.Width*result.Height ||
			len(result.Evaluated) != result.Width*result.Height {
			return ErrBadSnapshot
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.cfg = payload.Config
	e.kernel = cloneKernel(payload.Kernel)
	e.stats = payload.Stats
	if payload.Result != nil {
		restored := cloneResult(*payload.Result)
		e.lastResult = &restored
	} else {
		e.lastResult = nil
	}

	return nil
}

// Reset drops the kernel, last result and stats but keeps the config.
func (e *SsaoKernelEvaluator) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.kernel = nil
	e.stats = SsaoStats{}
	e.lastResult = nil
}
