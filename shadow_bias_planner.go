package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
)

// Errors reported while registering shadow casters and receivers.
var (
	ErrInvalidConfig    = errors.New("invalid shadow bias configuration")
	ErrInvalidLight     = errors.New("invalid shadow light")
	ErrLightExists      = errors.New("shadow light already registered")
	ErrLightNotFound    = errors.New("shadow light not found")
	ErrInvalidReceiver  = errors.New("invalid shadow receiver")
	ErrReceiverExists   = errors.New("shadow receiver already registered")
	ErrReceiverNotFound = errors.New("shadow receiver not found")
	ErrBadSnapshot      = errors.New("malformed shadow bias snapshot")
)

const (
	snapshotFormat  = "gsb/batch65-go-game-render-05/shadow-bias-planner"
	snapshotVersion = 1
)

// Vec3 is a position or direction in world space.
type Vec3 struct {
	X, Y, Z float64
}

// ShadowBiasConfig carries the slope bound shared by every light.
type ShadowBiasConfig struct {
	MaxSlopeFactor float64
}

// ShadowLight describes one shadow casting light and its offset budget.
type ShadowLight struct {
	ID             string
	Resolution     int
	Coverage       float64
	Direction      Vec3
	MaxTotalOffset float64
	MaxDepthOffset float64
	NormalTexels   float64
	DepthTexels    float64
}

// ShadowReceiver is one surface that receives a shadow.
type ShadowReceiver struct {
	ID       string
	LightID  string
	Position Vec3
	Normal   Vec3
}

// BiasEntry is the planned offset for one receiver.
type BiasEntry struct {
	ReceiverID   string
	LightID      string
	Generation   int
	TexelScale   float64
	SlopeFactor  float64
	NormalOffset float64
	DepthOffset  float64
	TotalOffset  float64
}

// ShadowBiasStats reports the planner counters.
type ShadowBiasStats struct {
	Lights        int
	Receivers     int
	Planned       int
	Invalidations int
	Restores      int
}

type storedLight struct {
	light      ShadowLight
	generation int
}

type snapshotLight struct {
	Light      ShadowLight `json:"light"`
	Generation int         `json:"generation"`
}

type snapshotCounters struct {
	Planned       int `json:"planned"`
	Invalidations int `json:"invalidations"`
	Restores      int `json:"restores"`
}

type snapshotPayload struct {
	Format    string           `json:"format"`
	Version   int              `json:"version"`
	Config    ShadowBiasConfig `json:"config"`
	Lights    []snapshotLight  `json:"lights"`
	Receivers []ShadowReceiver `json:"receivers"`
	Entries   []BiasEntry      `json:"entries"`
	Counters  snapshotCounters `json:"counters"`
}

// ShadowBiasPlanner owns the light table, the receiver table and the planned
// offset entries.
type ShadowBiasPlanner struct {
	cfg ShadowBiasConfig
	mu  sync.Mutex

	lights        map[string]*storedLight
	lightOrder    []string
	receivers     map[string]ShadowReceiver
	receiverOrder []string
	entries       map[string]BiasEntry

	plannedCount      int
	invalidationCount int
	restoreCount      int
}

// NewShadowBiasPlanner builds an empty planner with the given configuration.
func NewShadowBiasPlanner(cfg ShadowBiasConfig) *ShadowBiasPlanner {
	return &ShadowBiasPlanner{
		cfg:       cfg,
		lights:    make(map[string]*storedLight),
		receivers: make(map[string]ShadowReceiver),
		entries:   make(map[string]BiasEntry),
	}
}

// Config returns the configuration the planner was built with.
func (p *ShadowBiasPlanner) Config() ShadowBiasConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// RegisterLight adds one shadow casting light with generation 1.
func (p *ShadowBiasPlanner) RegisterLight(l ShadowLight) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !validPositiveFinite(p.cfg.MaxSlopeFactor) {
		return ErrInvalidConfig
	}

	clean, err := validateLight(l)
	if err != nil {
		return err
	}
	if _, exists := p.lights[clean.ID]; exists {
		return ErrLightExists
	}

	p.lights[clean.ID] = &storedLight{light: clean, generation: 1}
	p.lightOrder = append(p.lightOrder, clean.ID)
	return nil
}

// UpdateLight replaces the light parameters and returns the next generation.
func (p *ShadowBiasPlanner) UpdateLight(l ShadowLight) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	requestedID := strings.TrimSpace(l.ID)
	current, exists := p.lights[requestedID]
	if !exists {
		return 0, ErrLightNotFound
	}

	clean, err := validateLight(l)
	if err != nil {
		return 0, ErrInvalidLight
	}

	current.light = clean
	current.generation++
	p.invalidationCount++

	for _, receiverID := range p.receiverOrder {
		if receiver := p.receivers[receiverID]; receiver.LightID == clean.ID {
			delete(p.entries, receiverID)
		}
	}

	return current.generation, nil
}

// LightCount returns the number of registered lights.
func (p *ShadowBiasPlanner) LightCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.lightOrder)
}

// RegisterReceiver adds one receiver bound to an existing light.
func (p *ShadowBiasPlanner) RegisterReceiver(r ShadowReceiver) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	receiverID := strings.TrimSpace(r.ID)
	if receiverID == "" {
		return ErrInvalidReceiver
	}

	lightID := strings.TrimSpace(r.LightID)
	if _, exists := p.lights[lightID]; !exists {
		return ErrLightNotFound
	}

	if !validFiniteVector(r.Normal) || !validNonZeroVector(r.Normal) {
		return ErrInvalidReceiver
	}
	if !validFiniteVector(r.Position) {
		return ErrInvalidReceiver
	}

	if _, exists := p.receivers[receiverID]; exists {
		return ErrReceiverExists
	}

	r.ID = receiverID
	r.LightID = lightID
	p.receivers[receiverID] = r
	p.receiverOrder = append(p.receiverOrder, receiverID)
	return nil
}

// ReceiverCount returns the number of registered receivers.
func (p *ShadowBiasPlanner) ReceiverCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.receiverOrder)
}

// TexelScale returns the world size of one shadow map texel.
func (p *ShadowBiasPlanner) TexelScale(lightID string) (float64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	light, exists := p.lights[strings.TrimSpace(lightID)]
	if !exists {
		return 0, ErrLightNotFound
	}
	return texelScale(light.light), nil
}

// SlopeFactor returns the clamped slope factor of one receiver.
func (p *ShadowBiasPlanner) SlopeFactor(lightID, receiverID string) (float64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	light, exists := p.lights[strings.TrimSpace(lightID)]
	if !exists {
		return 0, ErrLightNotFound
	}

	receiver, exists := p.receivers[strings.TrimSpace(receiverID)]
	if !exists || receiver.LightID != light.light.ID {
		return 0, ErrReceiverNotFound
	}

	return slopeFactor(light.light.Direction, receiver.Normal, p.cfg.MaxSlopeFactor), nil
}

// PlanReceiver computes or returns the cached bias entry of one receiver.
func (p *ShadowBiasPlanner) PlanReceiver(receiverID string) (BiasEntry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.planLocked(strings.TrimSpace(receiverID))
}

// PlanAll plans every receiver in registration order.
func (p *ShadowBiasPlanner) PlanAll() ([]BiasEntry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	entries := make([]BiasEntry, 0, len(p.receiverOrder))
	for _, receiverID := range p.receiverOrder {
		entry, err := p.planLocked(receiverID)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// Entry returns the cached bias entry of one receiver.
func (p *ShadowBiasPlanner) Entry(receiverID string) (BiasEntry, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry, exists := p.entries[strings.TrimSpace(receiverID)]
	return entry, exists
}

// Stats reports light, receiver, entry and invalidation counters.
func (p *ShadowBiasPlanner) Stats() ShadowBiasStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return ShadowBiasStats{
		Lights:        len(p.lightOrder),
		Receivers:     len(p.receiverOrder),
		Planned:       p.plannedCount,
		Invalidations: p.invalidationCount,
		Restores:      p.restoreCount,
	}
}

// Snapshot exports lights, receivers, entries and the counters.
func (p *ShadowBiasPlanner) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	payload := snapshotPayload{
		Format:    snapshotFormat,
		Version:   snapshotVersion,
		Config:    p.cfg,
		Lights:    make([]snapshotLight, 0, len(p.lightOrder)),
		Receivers: make([]ShadowReceiver, 0, len(p.receiverOrder)),
		Entries:   make([]BiasEntry, 0, len(p.entries)),
		Counters: snapshotCounters{
			Planned:       p.plannedCount,
			Invalidations: p.invalidationCount,
			Restores:      p.restoreCount,
		},
	}

	for _, lightID := range p.lightOrder {
		stored := p.lights[lightID]
		payload.Lights = append(payload.Lights, snapshotLight{
			Light:      stored.light,
			Generation: stored.generation,
		})
	}
	for _, receiverID := range p.receiverOrder {
		payload.Receivers = append(payload.Receivers, p.receivers[receiverID])
	}
	for _, receiverID := range p.receiverOrder {
		if entry, exists := p.entries[receiverID]; exists {
			payload.Entries = append(payload.Entries, entry)
		}
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode shadow bias snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole planner state from a snapshot.
func (p *ShadowBiasPlanner) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	state, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.cfg = state.cfg
	p.lights = state.lights
	p.lightOrder = state.lightOrder
	p.receivers = state.receivers
	p.receiverOrder = state.receiverOrder
	p.entries = state.entries
	p.plannedCount = state.plannedCount
	p.invalidationCount = state.invalidationCount
	p.restoreCount = state.restoreCount + 1
	return nil
}

// Reset clears lights, receivers, entries and the counters.
func (p *ShadowBiasPlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.lights = make(map[string]*storedLight)
	p.lightOrder = nil
	p.receivers = make(map[string]ShadowReceiver)
	p.receiverOrder = nil
	p.entries = make(map[string]BiasEntry)
	p.plannedCount = 0
	p.invalidationCount = 0
	p.restoreCount = 0
	return nil
}

func (p *ShadowBiasPlanner) planLocked(receiverID string) (BiasEntry, error) {
	receiver, exists := p.receivers[receiverID]
	if !exists {
		return BiasEntry{}, ErrReceiverNotFound
	}

	light := p.lights[receiver.LightID]
	if light == nil {
		return BiasEntry{}, ErrLightNotFound
	}

	if entry, exists := p.entries[receiverID]; exists && entry.Generation == light.generation {
		return entry, nil
	}

	scale := texelScale(light.light)
	slope := slopeFactor(light.light.Direction, receiver.Normal, p.cfg.MaxSlopeFactor)
	normalOffset := scale * slope * light.light.NormalTexels
	depthTarget := scale * light.light.DepthTexels

	remainingTotal := light.light.MaxTotalOffset - normalOffset
	if remainingTotal < 0 {
		remainingTotal = 0
	}
	depthOffset := minFloat64(depthTarget, minFloat64(remainingTotal, light.light.MaxDepthOffset))

	entry := BiasEntry{
		ReceiverID:   receiver.ID,
		LightID:      light.light.ID,
		Generation:   light.generation,
		TexelScale:   scale,
		SlopeFactor:  slope,
		NormalOffset: normalOffset,
		DepthOffset:  depthOffset,
		TotalOffset:  normalOffset + depthOffset,
	}
	p.entries[receiverID] = entry
	p.plannedCount++
	return entry, nil
}

type restoredState struct {
	cfg               ShadowBiasConfig
	lights            map[string]*storedLight
	lightOrder        []string
	receivers         map[string]ShadowReceiver
	receiverOrder     []string
	entries           map[string]BiasEntry
	plannedCount      int
	invalidationCount int
	restoreCount      int
}

func decodeSnapshot(data []byte) (*restoredState, error) {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}

	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return nil, ErrBadSnapshot
	}
	if !validPositiveFinite(payload.Config.MaxSlopeFactor) {
		return nil, ErrBadSnapshot
	}
	if payload.Counters.Planned < 0 || payload.Counters.Invalidations < 0 || payload.Counters.Restores < 0 {
		return nil, ErrBadSnapshot
	}

	state := &restoredState{
		cfg:               payload.Config,
		lights:            make(map[string]*storedLight, len(payload.Lights)),
		lightOrder:        make([]string, 0, len(payload.Lights)),
		receivers:         make(map[string]ShadowReceiver, len(payload.Receivers)),
		receiverOrder:     make([]string, 0, len(payload.Receivers)),
		entries:           make(map[string]BiasEntry, len(payload.Entries)),
		plannedCount:      payload.Counters.Planned,
		invalidationCount: payload.Counters.Invalidations,
		restoreCount:      payload.Counters.Restores,
	}

	for _, item := range payload.Lights {
		light, err := validateLight(item.Light)
		if err != nil || item.Generation < 1 {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.lights[light.ID]; exists {
			return nil, ErrBadSnapshot
		}
		state.lights[light.ID] = &storedLight{light: light, generation: item.Generation}
		state.lightOrder = append(state.lightOrder, light.ID)
	}

	for _, receiver := range payload.Receivers {
		receiverID := strings.TrimSpace(receiver.ID)
		lightID := strings.TrimSpace(receiver.LightID)
		if receiverID == "" {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.lights[lightID]; !exists {
			return nil, ErrBadSnapshot
		}
		if !validFiniteVector(receiver.Normal) || !validNonZeroVector(receiver.Normal) {
			return nil, ErrBadSnapshot
		}
		if !validFiniteVector(receiver.Position) {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.receivers[receiverID]; exists {
			return nil, ErrBadSnapshot
		}
		receiver.ID = receiverID
		receiver.LightID = lightID
		state.receivers[receiverID] = receiver
		state.receiverOrder = append(state.receiverOrder, receiverID)
	}

	for _, entry := range payload.Entries {
		receiverID := strings.TrimSpace(entry.ReceiverID)
		receiver, exists := state.receivers[receiverID]
		if !exists {
			return nil, ErrBadSnapshot
		}
		lightID := strings.TrimSpace(entry.LightID)
		light := state.lights[receiver.LightID]
		if lightID != receiver.LightID || light == nil || entry.Generation != light.generation {
			return nil, ErrBadSnapshot
		}
		if !validFiniteFloat(entry.TexelScale) || entry.TexelScale <= 0 ||
			!validFiniteFloat(entry.SlopeFactor) || entry.SlopeFactor <= 0 ||
			!validFiniteFloat(entry.NormalOffset) || entry.NormalOffset < 0 ||
			!validFiniteFloat(entry.DepthOffset) || entry.DepthOffset < 0 ||
			!validFiniteFloat(entry.TotalOffset) || entry.TotalOffset < 0 {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.entries[receiverID]; exists {
			return nil, ErrBadSnapshot
		}
		entry.ReceiverID = receiverID
		entry.LightID = receiver.LightID
		state.entries[receiverID] = entry
	}

	return state, nil
}

func validateLight(l ShadowLight) (ShadowLight, error) {
	l.ID = strings.TrimSpace(l.ID)
	if l.ID == "" {
		return l, ErrInvalidLight
	}
	if l.Resolution <= 0 || !validPositiveFinite(l.Coverage) {
		return l, ErrInvalidLight
	}
	if !validFiniteVector(l.Direction) || !validNonZeroVector(l.Direction) {
		return l, ErrInvalidLight
	}
	if !validPositiveFinite(l.MaxTotalOffset) {
		return l, ErrInvalidLight
	}
	if !validNonNegativeFinite(l.MaxDepthOffset) ||
		!validNonNegativeFinite(l.NormalTexels) ||
		!validNonNegativeFinite(l.DepthTexels) {
		return l, ErrInvalidLight
	}
	return l, nil
}

func texelScale(light ShadowLight) float64 {
	return light.Coverage / float64(light.Resolution)
}

func slopeFactor(direction, normal Vec3, maxSlope float64) float64 {
	dot := normal.X*direction.X + normal.Y*direction.Y + normal.Z*direction.Z
	absDot := math.Abs(dot)
	if absDot == 0 {
		return maxSlope
	}
	factor := 1 / absDot
	if factor > maxSlope {
		return maxSlope
	}
	return factor
}

func validPositiveFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value > 0
}

func validNonNegativeFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}

func validFiniteFloat(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func validFiniteVector(value Vec3) bool {
	return validFiniteFloat(value.X) && validFiniteFloat(value.Y) && validFiniteFloat(value.Z)
}

func validNonZeroVector(value Vec3) bool {
	return value.X != 0 || value.Y != 0 || value.Z != 0
}

func minFloat64(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
