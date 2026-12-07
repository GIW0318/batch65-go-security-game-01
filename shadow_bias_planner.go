package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// ShadowBiasPlanner owns the light table, the receiver table and the planned
// offset entries.
type ShadowBiasPlanner struct {
	cfg ShadowBiasConfig
	mu  sync.Mutex
}

// NewShadowBiasPlanner builds an empty planner with the given configuration.
func NewShadowBiasPlanner(cfg ShadowBiasConfig) *ShadowBiasPlanner {
	return &ShadowBiasPlanner{cfg: cfg}
}

// Config returns the configuration the planner was built with.
func (p *ShadowBiasPlanner) Config() ShadowBiasConfig {
	return p.cfg
}

// RegisterLight adds one shadow casting light with generation 1.
func (p *ShadowBiasPlanner) RegisterLight(l ShadowLight) error {
	return errNotImplemented
}

// UpdateLight replaces the light parameters and returns the next generation.
func (p *ShadowBiasPlanner) UpdateLight(l ShadowLight) (int, error) {
	return 0, errNotImplemented
}

// LightCount returns the number of registered lights.
func (p *ShadowBiasPlanner) LightCount() int {
	return 0
}

// RegisterReceiver adds one receiver bound to an existing light.
func (p *ShadowBiasPlanner) RegisterReceiver(r ShadowReceiver) error {
	return errNotImplemented
}

// ReceiverCount returns the number of registered receivers.
func (p *ShadowBiasPlanner) ReceiverCount() int {
	return 0
}

// TexelScale returns the world size of one shadow map texel.
func (p *ShadowBiasPlanner) TexelScale(lightID string) (float64, error) {
	return 0, errNotImplemented
}

// SlopeFactor returns the clamped slope factor of one receiver.
func (p *ShadowBiasPlanner) SlopeFactor(lightID, receiverID string) (float64, error) {
	return 0, errNotImplemented
}

// PlanReceiver computes or returns the cached bias entry of one receiver.
func (p *ShadowBiasPlanner) PlanReceiver(receiverID string) (BiasEntry, error) {
	return BiasEntry{}, errNotImplemented
}

// PlanAll plans every receiver in registration order.
func (p *ShadowBiasPlanner) PlanAll() ([]BiasEntry, error) {
	return nil, errNotImplemented
}

// Entry returns the cached bias entry of one receiver.
func (p *ShadowBiasPlanner) Entry(receiverID string) (BiasEntry, bool) {
	return BiasEntry{}, false
}

// Stats reports light, receiver, entry and invalidation counters.
func (p *ShadowBiasPlanner) Stats() ShadowBiasStats {
	return ShadowBiasStats{}
}

// Snapshot exports lights, receivers, entries and the counters.
func (p *ShadowBiasPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole planner state from a snapshot.
func (p *ShadowBiasPlanner) Restore(data []byte) error {
	return errNotImplemented
}

// Reset clears lights, receivers, entries and the counters.
func (p *ShadowBiasPlanner) Reset() error {
	return errNotImplemented
}
