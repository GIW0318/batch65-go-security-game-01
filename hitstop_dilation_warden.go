package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering entities, applying hits and stepping the
// dilation clock.
var (
	ErrInvalidConfig  = errors.New("invalid hitstop config")
	ErrInvalidRequest = errors.New("invalid hitstop request")
	ErrEntityExists   = errors.New("hitstop entity already exists")
	ErrEntityNotFound = errors.New("hitstop entity not found")
	ErrInvalidHitBand = errors.New("invalid hit band")
	ErrDuplicateHit   = errors.New("duplicate hit identifier")
	ErrInvalidFrames  = errors.New("invalid frame count")
	ErrBadSnapshot    = errors.New("malformed hitstop snapshot")
)

// Event kinds emitted by Step.
const (
	TickKindFreeze    = "freeze"
	TickKindUnfreeze  = "unfreeze"
	TickKindRecover   = "recover"
	TickKindRecovered = "recovered"
)

// Bounds keep caller supplied policy values finite and prevent accidental
// overflow or unbounded frame work. Values outside these ranges fail closed.
const (
	maxFreezeFramesBound = 1 << 30
	scaleEpsilon         = 1e-12
	snapshotMagic        = "hitstop-dilation-warden"
	snapshotVersion      = 1
)

// HitstopConfig carries the freeze table, freeze ceiling and recovery curve.
type HitstopConfig struct {
	FreezeByBand    []int
	MaxFreezeFrames int
	MinScale        float64
	RecoveryStep    float64
}

// HitVerdict reports what one hit request did to an entity.
type HitVerdict struct {
	EntityID     string
	HitID        string
	Band         int
	FreezeFrames int
	Replaced     bool
	Ignored      bool
}

// EntityState is the outward view of one entity's dilation state.
type EntityState struct {
	EntityID        string
	FreezeRemaining int
	Scale           float64
	Hits            int
	Frozen          bool
	Recovering      bool
}

// TickEvent reports one transition produced while stepping frames.
type TickEvent struct {
	Frame           int64
	EntityID        string
	Kind            string
	FreezeRemaining int
	Scale           float64
}

// HitstopStats reports entity and hit occupancy.
type HitstopStats struct {
	Entities int
	Hits     int
	Freezes  int
	Ignored  int
	Frame    int64
}

type entityDilation struct {
	id              string
	freezeRemaining int
	scale           float64
	hits            int
	freezes         int
	ignored         int
	recovering      bool
	effectiveBand   int
	processed       map[string]struct{}
}

// HitstopDilationWarden owns per-entity freeze counters and time scale
// recovery while the global frame number keeps advancing.
type HitstopDilationWarden struct {
	cfg      HitstopConfig
	frame    int64
	entities map[string]*entityDilation
	order    []string
	mu       sync.Mutex
}

// NewHitstopDilationWarden builds an empty warden with the given freeze policy.
func NewHitstopDilationWarden(cfg HitstopConfig) *HitstopDilationWarden {
	return &HitstopDilationWarden{
		cfg:      cloneConfig(cfg),
		entities: make(map[string]*entityDilation),
	}
}

// Config returns the freeze table, ceiling and recovery curve the warden was
// built with.
func (h *HitstopDilationWarden) Config() HitstopConfig {
	h.mu.Lock()
	defer h.mu.Unlock()
	return cloneConfig(h.cfg)
}

// RegisterEntity registers one entity in the normal phase.
func (h *HitstopDilationWarden) RegisterEntity(entityID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if strings.TrimSpace(entityID) == "" {
		return ErrInvalidRequest
	}
	if err := validateConfig(h.cfg); err != nil {
		return err
	}
	if _, ok := h.entities[entityID]; ok {
		return ErrEntityExists
	}

	h.entities[entityID] = &entityDilation{
		id:        entityID,
		scale:     1,
		processed: make(map[string]struct{}),
	}
	h.order = append(h.order, entityID)
	return nil
}

// ApplyHit files one hit for an entity. The same hit identifier is only
// applied once; same-frame hits keep the highest band.
func (h *HitstopDilationWarden) ApplyHit(entityID, hitID string, band int) (HitVerdict, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if strings.TrimSpace(hitID) == "" {
		return HitVerdict{}, ErrInvalidRequest
	}
	if band < 1 || band > len(h.cfg.FreezeByBand) {
		return HitVerdict{}, ErrInvalidHitBand
	}
	ent, ok := h.entities[entityID]
	if !ok {
		return HitVerdict{}, ErrEntityNotFound
	}
	if _, duplicate := ent.processed[hitID]; duplicate {
		return HitVerdict{}, ErrDuplicateHit
	}

	ent.processed[hitID] = struct{}{}
	verdict := HitVerdict{
		EntityID: entityID,
		HitID:    hitID,
		Band:     band,
	}

	// While a freeze is active only a strictly higher band may replace it.
	// Equal or lower bands neither extend nor shorten the active freeze.
	if ent.freezeRemaining > 0 {
		if band <= ent.effectiveBand {
			ent.ignored++
			verdict.Ignored = true
			return verdict, nil
		}
		verdict.Replaced = true
	} else if ent.recovering {
		// A hit during recovery starts a new freeze and replaces the old
		// recovery sequence, but the previously consumed freeze is over.
		verdict.Replaced = true
	}

	freezeFrames := h.cfg.FreezeByBand[band-1]
	if freezeFrames > h.cfg.MaxFreezeFrames {
		freezeFrames = h.cfg.MaxFreezeFrames
	}

	// These writes form one atomic transition with respect to every public
	// method: a hit never exposes a new freeze counter with the old scale.
	ent.freezeRemaining = freezeFrames
	ent.scale = h.cfg.MinScale
	ent.recovering = false
	ent.effectiveBand = band
	ent.hits++
	ent.freezes++

	verdict.FreezeFrames = freezeFrames
	return verdict, nil
}

// Step advances the global frame clock and consumes freeze frames and recovery
// increments in deterministic frame order.
func (h *HitstopDilationWarden) Step(frames int) ([]TickEvent, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if frames <= 0 {
		return nil, ErrInvalidFrames
	}
	if h.frame > math.MaxInt64-int64(frames) {
		return nil, ErrInvalidFrames
	}

	remaining := int64(frames)
	var events []TickEvent
	for remaining > 0 {
		// When every entity is idle the clock can jump without producing
		// events; this keeps large idle steps both cheap and deterministic.
		if !h.anyActive() {
			h.frame += remaining
			break
		}

		h.frame++
		remaining--
		for _, id := range h.order {
			ent := h.entities[id]
			if ent == nil {
				continue
			}

			if ent.freezeRemaining > 0 {
				ent.freezeRemaining--
				if ent.freezeRemaining == 0 {
					// Clearing the freeze and entering recovery is one atomic
					// state change; recovery does not increment until the
					// following frame.
					ent.recovering = true
					events = append(events, TickEvent{
						Frame:           h.frame,
						EntityID:        ent.id,
						Kind:            TickKindUnfreeze,
						FreezeRemaining: 0,
						Scale:           ent.scale,
					})
				} else {
					events = append(events, TickEvent{
						Frame:           h.frame,
						EntityID:        ent.id,
						Kind:            TickKindFreeze,
						FreezeRemaining: ent.freezeRemaining,
						Scale:           ent.scale,
					})
				}
				continue
			}

			if ent.recovering {
				ent.scale += h.cfg.RecoveryStep
				if ent.scale >= 1-scaleEpsilon {
					ent.scale = 1
					ent.recovering = false
					events = append(events, TickEvent{
						Frame:           h.frame,
						EntityID:        ent.id,
						Kind:            TickKindRecovered,
						FreezeRemaining: 0,
						Scale:           1,
					})
				} else {
					events = append(events, TickEvent{
						Frame:           h.frame,
						EntityID:        ent.id,
						Kind:            TickKindRecover,
						FreezeRemaining: 0,
						Scale:           ent.scale,
					})
				}
			}
		}
	}

	return events, nil
}

// Frame returns the global frame number.
func (h *HitstopDilationWarden) Frame() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.frame
}

// State reports one entity's freeze remaining, scale and hit count.
func (h *HitstopDilationWarden) State(entityID string) (EntityState, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	ent, ok := h.entities[entityID]
	if !ok {
		return EntityState{}, false
	}
	return EntityState{
		EntityID:        ent.id,
		FreezeRemaining: ent.freezeRemaining,
		Scale:           ent.scale,
		Hits:            ent.hits,
		Frozen:          ent.freezeRemaining > 0,
		Recovering:      ent.recovering,
	}, true
}

// Scale returns the current time scale of one entity, zero when unknown.
func (h *HitstopDilationWarden) Scale(entityID string) float64 {
	h.mu.Lock()
	defer h.mu.Unlock()

	ent, ok := h.entities[entityID]
	if !ok {
		return 0
	}
	return ent.scale
}

// Frozen reports whether one entity currently has freeze frames left.
func (h *HitstopDilationWarden) Frozen(entityID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	ent, ok := h.entities[entityID]
	if !ok {
		return false
	}
	return ent.freezeRemaining > 0
}

// Stats reports entities, hits, freezes, ignored hits and the frame number.
func (h *HitstopDilationWarden) Stats() HitstopStats {
	h.mu.Lock()
	defer h.mu.Unlock()

	stats := HitstopStats{
		Entities: len(h.entities),
		Frame:    h.frame,
	}
	for _, id := range h.order {
		ent := h.entities[id]
		if ent == nil {
			continue
		}
		stats.Hits += ent.hits
		stats.Freezes += ent.freezes
		stats.Ignored += ent.ignored
	}
	return stats
}

type snapshotEntity struct {
	ID              string   `json:"id"`
	FreezeRemaining int      `json:"freeze_remaining"`
	Scale           float64  `json:"scale"`
	Hits            int      `json:"hits"`
	Freezes         int      `json:"freezes"`
	Ignored         int      `json:"ignored"`
	Recovering      bool     `json:"recovering"`
	EffectiveBand   int      `json:"effective_band"`
	Processed       []string `json:"processed"`
}

type snapshotEnvelope struct {
	Magic    string           `json:"magic"`
	Version  int              `json:"version"`
	Frame    int64            `json:"frame"`
	Config   HitstopConfig    `json:"config"`
	Entities []snapshotEntity `json:"entities"`
}

// Snapshot exports the global frame, configuration and every entity state.
func (h *HitstopDilationWarden) Snapshot() ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	snap := snapshotEnvelope{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Frame:    h.frame,
		Config:   cloneConfig(h.cfg),
		Entities: make([]snapshotEntity, 0, len(h.entities)),
	}
	for _, id := range h.order {
		ent := h.entities[id]
		if ent == nil {
			continue
		}
		processed := make([]string, 0, len(ent.processed))
		for hitID := range ent.processed {
			processed = append(processed, hitID)
		}
		sort.Strings(processed)
		snap.Entities = append(snap.Entities, snapshotEntity{
			ID:              ent.id,
			FreezeRemaining: ent.freezeRemaining,
			Scale:           ent.scale,
			Hits:            ent.hits,
			Freezes:         ent.freezes,
			Ignored:         ent.ignored,
			Recovering:      ent.recovering,
			EffectiveBand:   ent.effectiveBand,
			Processed:       processed,
		})
	}

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole warden state from a snapshot.
func (h *HitstopDilationWarden) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotEnvelope
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateConfig(snap.Config); err != nil {
		return ErrBadSnapshot
	}
	if snap.Frame < 0 {
		return ErrBadSnapshot
	}

	entities := make(map[string]*entityDilation, len(snap.Entities))
	order := make([]string, 0, len(snap.Entities))
	for _, se := range snap.Entities {
		if strings.TrimSpace(se.ID) == "" {
			return ErrBadSnapshot
		}
		if _, exists := entities[se.ID]; exists {
			return ErrBadSnapshot
		}
		if se.FreezeRemaining < 0 || se.FreezeRemaining > snap.Config.MaxFreezeFrames {
			return ErrBadSnapshot
		}
		if math.IsNaN(se.Scale) || math.IsInf(se.Scale, 0) ||
			se.Scale < snap.Config.MinScale-scaleEpsilon || se.Scale > 1+scaleEpsilon {
			return ErrBadSnapshot
		}
		if se.Hits < 0 || se.Freezes < 0 || se.Ignored < 0 {
			return ErrBadSnapshot
		}
		if se.FreezeRemaining > 0 && se.Recovering {
			return ErrBadSnapshot
		}
		if se.EffectiveBand < 0 || se.EffectiveBand > len(snap.Config.FreezeByBand) {
			return ErrBadSnapshot
		}
		if se.Hits > 0 && se.EffectiveBand == 0 {
			return ErrBadSnapshot
		}

		processed := make(map[string]struct{}, len(se.Processed))
		for _, hitID := range se.Processed {
			if strings.TrimSpace(hitID) == "" {
				return ErrBadSnapshot
			}
			if _, duplicate := processed[hitID]; duplicate {
				return ErrBadSnapshot
			}
			processed[hitID] = struct{}{}
		}
		if len(processed) != se.Hits+se.Ignored {
			return ErrBadSnapshot
		}

		entities[se.ID] = &entityDilation{
			id:              se.ID,
			freezeRemaining: se.FreezeRemaining,
			scale:           se.Scale,
			hits:            se.Hits,
			freezes:         se.Freezes,
			ignored:         se.Ignored,
			recovering:      se.Recovering,
			effectiveBand:   se.EffectiveBand,
			processed:       processed,
		}
		order = append(order, se.ID)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	h.cfg = cloneConfig(snap.Config)
	h.frame = snap.Frame
	h.entities = entities
	h.order = order
	return nil
}

func (h *HitstopDilationWarden) anyActive() bool {
	for _, id := range h.order {
		ent := h.entities[id]
		if ent == nil {
			continue
		}
		if ent.freezeRemaining > 0 || ent.recovering {
			return true
		}
	}
	return false
}

func cloneConfig(cfg HitstopConfig) HitstopConfig {
	clone := cfg
	if cfg.FreezeByBand != nil {
		clone.FreezeByBand = append([]int(nil), cfg.FreezeByBand...)
	}
	return clone
}

func validateConfig(cfg HitstopConfig) error {
	if len(cfg.FreezeByBand) == 0 {
		return ErrInvalidConfig
	}
	if cfg.MaxFreezeFrames <= 0 || cfg.MaxFreezeFrames > maxFreezeFramesBound {
		return ErrInvalidConfig
	}
	if !finitePositive(cfg.MinScale) || cfg.MinScale > 1 {
		return ErrInvalidConfig
	}
	if !finitePositive(cfg.RecoveryStep) || cfg.RecoveryStep > 1 {
		return ErrInvalidConfig
	}
	for _, frames := range cfg.FreezeByBand {
		if frames <= 0 {
			return ErrInvalidConfig
		}
	}
	return nil
}

func finitePositive(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}
