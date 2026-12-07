package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
)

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

const (
	snapshotFormat  = "gsb/batch65-go-game-render-03/subsurface-transmission"
	snapshotVersion = 1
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

type pendingSample struct {
	request SampleRequest
	result  TransmissionSample
}

// SubsurfaceTransmissionEvaluator owns the material table, the thickness map
// and the pending sample cursor.
type SubsurfaceTransmissionEvaluator struct {
	cfg TransmissionConfig
	mu  sync.Mutex

	materials map[string]SubsurfaceMaterial

	thicknessWidth  int
	thicknessHeight int
	thicknessValues []float64
	hasThicknessMap bool
	generation      int

	pending []pendingSample
	cursor  int

	processed int
	skipped   int
	frames    int
	restores  int
}

type snapshotThickness struct {
	Width  int       `json:"width"`
	Height int       `json:"height"`
	Values []float64 `json:"values"`
}

type snapshotPending struct {
	Request SampleRequest      `json:"request"`
	Result  TransmissionSample `json:"result"`
}

type snapshotDocument struct {
	Format     string               `json:"format"`
	Version    int                  `json:"version"`
	Materials  []SubsurfaceMaterial `json:"materials"`
	Thickness  *snapshotThickness   `json:"thickness,omitempty"`
	Generation int                  `json:"generation"`
	Pending    []snapshotPending    `json:"pending"`
	Cursor     int                  `json:"cursor"`
	Processed  int                  `json:"processed"`
	Skipped    int                  `json:"skipped"`
	Frames     int                  `json:"frames"`
	Restores   int                  `json:"restores"`
}

// NewSubsurfaceTransmissionEvaluator builds an empty evaluator.
func NewSubsurfaceTransmissionEvaluator(cfg TransmissionConfig) *SubsurfaceTransmissionEvaluator {
	return &SubsurfaceTransmissionEvaluator{
		cfg:       cfg,
		materials: make(map[string]SubsurfaceMaterial),
	}
}

// Config returns the configuration the evaluator was built with.
func (e *SubsurfaceTransmissionEvaluator) Config() TransmissionConfig {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// SetThicknessMap installs a new thickness map and advances its generation.
func (e *SubsurfaceTransmissionEvaluator) SetThicknessMap(width, height int, values []float64) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.validateConfig(); err != nil {
		return err
	}
	if err := validateThicknessMap(width, height, values); err != nil {
		return err
	}

	e.thicknessWidth = width
	e.thicknessHeight = height
	e.thicknessValues = append([]float64(nil), values...)
	e.hasThicknessMap = true
	e.generation++
	return nil
}

// ThicknessGeneration returns the generation of the current thickness map.
func (e *SubsurfaceTransmissionEvaluator) ThicknessGeneration() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.generation
}

// RegisterMaterial adds one translucent material.
func (e *SubsurfaceTransmissionEvaluator) RegisterMaterial(m SubsurfaceMaterial) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.validateConfig(); err != nil {
		return err
	}

	m.ID = strings.TrimSpace(m.ID)
	if err := validateMaterial(m); err != nil {
		return err
	}
	if _, exists := e.materials[m.ID]; exists {
		return ErrMaterialExists
	}
	e.materials[m.ID] = m
	return nil
}

// MaterialCount returns the number of registered materials.
func (e *SubsurfaceTransmissionEvaluator) MaterialCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.materials)
}

// SubmitSamples replaces the pending sample sequence.
func (e *SubsurfaceTransmissionEvaluator) SubmitSamples(reqs []SampleRequest) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.validateConfig(); err != nil {
		return err
	}

	normalized := make([]pendingSample, len(reqs))
	for i, req := range reqs {
		req.MaterialID = strings.TrimSpace(req.MaterialID)
		if _, ok := e.materials[req.MaterialID]; !ok {
			return ErrMaterialNotFound
		}
		if _, ok := normalizeDirection(req.Normal); !ok {
			return ErrInvalidRequest
		}
		if _, ok := normalizeDirection(req.Light); !ok {
			return ErrInvalidRequest
		}
		normalized[i] = pendingSample{
			request: req,
			result: TransmissionSample{
				MaterialID: req.MaterialID,
				PixelX:     req.PixelX,
				PixelY:     req.PixelY,
			},
		}
	}

	e.pending = normalized
	e.cursor = 0
	return nil
}

// PendingCount returns the number of samples not yet evaluated.
func (e *SubsurfaceTransmissionEvaluator) PendingCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.pending) - e.cursor
}

// ProcessFrame evaluates up to the per-frame sample bound.
func (e *SubsurfaceTransmissionEvaluator) ProcessFrame() (FrameResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.validateConfig(); err != nil {
		return FrameResult{}, err
	}

	e.frames++
	frame := e.frames

	if e.cursor < len(e.pending) && !e.hasThicknessMap {
		return FrameResult{
			Frame:     frame,
			Samples:   e.copySamples(),
			Processed: 0,
			Remaining: len(e.pending) - e.cursor,
		}, ErrNoThicknessMap
	}

	processed := 0
	for processed < e.cfg.MaxSamplesPerFrame && e.cursor < len(e.pending) {
		sample, err := e.evaluate(e.pending[e.cursor].request)
		if err != nil {
			return FrameResult{
				Frame:     frame,
				Samples:   e.copySamples(),
				Processed: processed,
				Remaining: len(e.pending) - e.cursor,
			}, err
		}
		sample.Updated = true
		sample.Frame = frame
		e.pending[e.cursor].result = sample
		e.cursor++
		e.processed++
		processed++
	}

	remaining := len(e.pending) - e.cursor
	e.skipped += remaining

	return FrameResult{
		Frame:     frame,
		Samples:   e.copySamples(),
		Processed: processed,
		Remaining: remaining,
	}, nil
}

// Evaluate computes one sample immediately.
func (e *SubsurfaceTransmissionEvaluator) Evaluate(req SampleRequest) (TransmissionSample, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.validateConfig(); err != nil {
		return TransmissionSample{}, err
	}

	req.MaterialID = strings.TrimSpace(req.MaterialID)
	if _, ok := e.materials[req.MaterialID]; !ok {
		return TransmissionSample{}, ErrMaterialNotFound
	}
	if !e.hasThicknessMap {
		return TransmissionSample{}, ErrNoThicknessMap
	}
	if _, ok := normalizeDirection(req.Normal); !ok {
		return TransmissionSample{}, ErrInvalidRequest
	}
	if _, ok := normalizeDirection(req.Light); !ok {
		return TransmissionSample{}, ErrInvalidRequest
	}

	sample, err := e.evaluate(req)
	if err != nil {
		return TransmissionSample{}, err
	}
	sample.Updated = true
	sample.Frame = e.frames
	e.processed++
	return sample, nil
}

// Stats reports material, pending and frame counters.
func (e *SubsurfaceTransmissionEvaluator) Stats() TransmissionStats {
	e.mu.Lock()
	defer e.mu.Unlock()

	return TransmissionStats{
		Materials:           len(e.materials),
		Pending:             len(e.pending) - e.cursor,
		Processed:           e.processed,
		Skipped:             e.skipped,
		Frames:              e.frames,
		ThicknessGeneration: e.generation,
		Restores:            e.restores,
	}
}

// Snapshot exports materials, thickness map, pending samples and cursor.
func (e *SubsurfaceTransmissionEvaluator) Snapshot() ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.validateConfig(); err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(e.materials))
	for id := range e.materials {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	doc := snapshotDocument{
		Format:     snapshotFormat,
		Version:    snapshotVersion,
		Materials:  make([]SubsurfaceMaterial, 0, len(ids)),
		Generation: e.generation,
		Pending:    make([]snapshotPending, len(e.pending)),
		Cursor:     e.cursor,
		Processed:  e.processed,
		Skipped:    e.skipped,
		Frames:     e.frames,
		Restores:   e.restores,
	}
	for _, id := range ids {
		doc.Materials = append(doc.Materials, e.materials[id])
	}
	if e.hasThicknessMap {
		doc.Thickness = &snapshotThickness{
			Width:  e.thicknessWidth,
			Height: e.thicknessHeight,
			Values: append([]float64(nil), e.thicknessValues...),
		}
	}
	for i, pending := range e.pending {
		doc.Pending[i] = snapshotPending{
			Request: pending.request,
			Result:  pending.result,
		}
	}

	data, err := json.Marshal(doc)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole evaluator state from a snapshot.
func (e *SubsurfaceTransmissionEvaluator) Restore(data []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.validateConfig(); err != nil {
		return err
	}

	doc, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	materials := make(map[string]SubsurfaceMaterial)
	for _, material := range doc.Materials {
		material.ID = strings.TrimSpace(material.ID)
		if err := validateMaterial(material); err != nil {
			return ErrBadSnapshot
		}
		if _, exists := materials[material.ID]; exists {
			return ErrBadSnapshot
		}
		materials[material.ID] = material
	}

	var thickness snapshotThickness
	hasThicknessMap := doc.Thickness != nil
	if hasThicknessMap {
		thickness = *doc.Thickness
		if err := validateThicknessMap(thickness.Width, thickness.Height, thickness.Values); err != nil {
			return ErrBadSnapshot
		}
		thickness.Values = append([]float64(nil), thickness.Values...)
	}
	if doc.Generation < 0 || doc.Processed < 0 || doc.Skipped < 0 || doc.Frames < 0 || doc.Restores < 0 {
		return ErrBadSnapshot
	}
	if doc.Cursor < 0 || doc.Cursor > len(doc.Pending) {
		return ErrBadSnapshot
	}

	pending := make([]pendingSample, len(doc.Pending))
	for i, saved := range doc.Pending {
		saved.Request.MaterialID = strings.TrimSpace(saved.Request.MaterialID)
		if _, ok := materials[saved.Request.MaterialID]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := normalizeDirection(saved.Request.Normal); !ok {
			return ErrBadSnapshot
		}
		if _, ok := normalizeDirection(saved.Request.Light); !ok {
			return ErrBadSnapshot
		}
		if !validSample(saved.Result) {
			return ErrBadSnapshot
		}
		pending[i] = pendingSample{
			request: saved.Request,
			result:  saved.Result,
		}
	}

	e.materials = materials
	e.thicknessWidth = thickness.Width
	e.thicknessHeight = thickness.Height
	e.thicknessValues = thickness.Values
	e.hasThicknessMap = hasThicknessMap
	e.generation = doc.Generation
	e.pending = pending
	e.cursor = doc.Cursor
	e.processed = doc.Processed
	e.skipped = doc.Skipped
	e.frames = doc.Frames
	e.restores = doc.Restores + 1
	return nil
}

// Reset clears materials, thickness map, pending samples and counters.
func (e *SubsurfaceTransmissionEvaluator) Reset() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.validateConfig(); err != nil {
		return err
	}

	e.materials = make(map[string]SubsurfaceMaterial)
	e.thicknessWidth = 0
	e.thicknessHeight = 0
	e.thicknessValues = nil
	e.hasThicknessMap = false
	e.generation = 0
	e.pending = nil
	e.cursor = 0
	e.processed = 0
	e.skipped = 0
	e.frames = 0
	e.restores = 0
	return nil
}

func (e *SubsurfaceTransmissionEvaluator) validateConfig() error {
	cfg := e.cfg
	if !isFinitePositive(cfg.IncidentEnergy) ||
		!isFinitePositive(cfg.MaxScatterRadius) ||
		cfg.MaxSamplesPerFrame <= 0 {
		return ErrInvalidConfig
	}
	return nil
}

func (e *SubsurfaceTransmissionEvaluator) evaluate(req SampleRequest) (TransmissionSample, error) {
	material, ok := e.materials[req.MaterialID]
	if !ok {
		return TransmissionSample{}, ErrMaterialNotFound
	}
	if !e.hasThicknessMap {
		return TransmissionSample{}, ErrNoThicknessMap
	}

	normal, ok := normalizeDirection(req.Normal)
	if !ok {
		return TransmissionSample{}, ErrInvalidRequest
	}
	light, ok := normalizeDirection(req.Light)
	if !ok {
		return TransmissionSample{}, ErrInvalidRequest
	}

	dot := normal.X*light.X + normal.Y*light.Y + normal.Z*light.Z
	if dot > 1 {
		dot = 1
	} else if dot < -1 {
		dot = -1
	}

	backlit := dot < 0
	phase := 0.0
	if backlit {
		phase = -dot
	}

	x := clampPixel(req.PixelX, e.thicknessWidth)
	y := clampPixel(req.PixelY, e.thicknessHeight)
	ownThickness := e.thicknessValues[y*e.thicknessWidth+x]

	offsetX := 0
	offsetY := 0
	if light.X > 0 {
		offsetX = 1
	} else if light.X < 0 {
		offsetX = -1
	}
	if light.Y > 0 {
		offsetY = 1
	} else if light.Y < 0 {
		offsetY = -1
	}

	neighborX := clampPixelWithOffset(req.PixelX, offsetX, e.thicknessWidth)
	neighborY := clampPixelWithOffset(req.PixelY, offsetY, e.thicknessHeight)
	neighborThickness := e.thicknessValues[neighborY*e.thicknessWidth+neighborX]

	thickness := math.Min(ownThickness, neighborThickness)
	pathLength := thickness * material.ThicknessScale
	effectiveRadius := math.Min(material.ScatterRadius, e.cfg.MaxScatterRadius)

	var transmission RGB
	if backlit && pathLength > 0 && effectiveRadius > 0 && phase > 0 {
		attenuation := math.Exp(-pathLength / effectiveRadius)
		energy := e.cfg.IncidentEnergy * attenuation * phase
		transmission.R = clampEnergy(energy*material.ScatterColor.R, e.cfg.IncidentEnergy)
		transmission.G = clampEnergy(energy*material.ScatterColor.G, e.cfg.IncidentEnergy)
		transmission.B = clampEnergy(energy*material.ScatterColor.B, e.cfg.IncidentEnergy)
	}

	diffuse := RGB{
		R: clampEnergy(e.cfg.IncidentEnergy-transmission.R, e.cfg.IncidentEnergy),
		G: clampEnergy(e.cfg.IncidentEnergy-transmission.G, e.cfg.IncidentEnergy),
		B: clampEnergy(e.cfg.IncidentEnergy-transmission.B, e.cfg.IncidentEnergy),
	}

	return TransmissionSample{
		MaterialID:   material.ID,
		PixelX:       req.PixelX,
		PixelY:       req.PixelY,
		Thickness:    thickness,
		PathLength:   pathLength,
		Transmission: transmission,
		Diffuse:      diffuse,
		Backlit:      backlit,
		Phase:        phase,
		Updated:      false,
		Frame:        0,
	}, nil
}

func (e *SubsurfaceTransmissionEvaluator) copySamples() []TransmissionSample {
	samples := make([]TransmissionSample, len(e.pending))
	for i := range e.pending {
		samples[i] = e.pending[i].result
	}
	return samples
}

func validateThicknessMap(width, height int, values []float64) error {
	if width <= 0 || height <= 0 {
		return ErrInvalidThicknessMap
	}
	count := len(values)
	if count == 0 || height > count || width != count/height || count%height != 0 {
		return ErrInvalidThicknessMap
	}
	for _, value := range values {
		if !isFinite(value) || value < 0 {
			return ErrInvalidThicknessMap
		}
	}
	return nil
}

func validateMaterial(material SubsurfaceMaterial) error {
	if strings.TrimSpace(material.ID) == "" {
		return ErrInvalidMaterial
	}
	if !validColorComponent(material.ScatterColor.R) ||
		!validColorComponent(material.ScatterColor.G) ||
		!validColorComponent(material.ScatterColor.B) {
		return ErrInvalidMaterial
	}
	if !isFinite(material.ScatterRadius) || material.ScatterRadius < 0 {
		return ErrInvalidMaterial
	}
	if !isFinite(material.ThicknessScale) || material.ThicknessScale < 0 {
		return ErrInvalidMaterial
	}
	return nil
}

func validColorComponent(value float64) bool {
	return isFinite(value) && value >= 0 && value <= 1
}

func validSample(sample TransmissionSample) bool {
	if !isFinite(sample.Thickness) || sample.Thickness < 0 ||
		!isFinite(sample.PathLength) || sample.PathLength < 0 ||
		!isFinite(sample.Phase) || sample.Phase < 0 ||
		!isFinite(sample.Transmission.R) || !isFinite(sample.Transmission.G) || !isFinite(sample.Transmission.B) ||
		!isFinite(sample.Diffuse.R) || !isFinite(sample.Diffuse.G) || !isFinite(sample.Diffuse.B) {
		return false
	}
	return sample.Transmission.R >= 0 && sample.Transmission.G >= 0 && sample.Transmission.B >= 0 &&
		sample.Diffuse.R >= 0 && sample.Diffuse.G >= 0 && sample.Diffuse.B >= 0
}

func normalizeDirection(v Vec3) (Vec3, bool) {
	if !isFinite(v.X) || !isFinite(v.Y) || !isFinite(v.Z) {
		return Vec3{}, false
	}
	length := math.Hypot(math.Hypot(v.X, v.Y), v.Z)
	if length == 0 || !isFinite(length) {
		return Vec3{}, false
	}
	return Vec3{X: v.X / length, Y: v.Y / length, Z: v.Z / length}, true
}

func isFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func isFinitePositive(value float64) bool {
	return isFinite(value) && value > 0
}

func clampPixel(value, size int) int {
	if value < 0 {
		return 0
	}
	if value >= size {
		return size - 1
	}
	return value
}

func clampPixelWithOffset(value, offset, size int) int {
	if offset > 0 {
		if value >= size-1 {
			return size - 1
		}
		value++
	} else if offset < 0 {
		if value <= 0 {
			return 0
		}
		value--
	}
	return clampPixel(value, size)
}

func clampEnergy(value, incident float64) float64 {
	if value < 0 {
		return 0
	}
	if value > incident {
		return incident
	}
	return value
}

func decodeSnapshot(data []byte) (snapshotDocument, error) {
	var doc snapshotDocument
	if len(data) == 0 {
		return doc, ErrBadSnapshot
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return snapshotDocument{}, err
	}
	if doc.Format != snapshotFormat || doc.Version != snapshotVersion {
		return snapshotDocument{}, ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return snapshotDocument{}, ErrBadSnapshot
	}
	return doc, nil
}
