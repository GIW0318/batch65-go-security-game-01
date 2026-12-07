package task

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"strings"
	"sync"
)

// Errors reported while pacing presentation slots.
var (
	ErrInvalidConfig  = errors.New("invalid pacing configuration")
	ErrInvalidRequest = errors.New("invalid presentation request")
	ErrBadSnapshot    = errors.New("malformed pacing snapshot")
)

const (
	snapshotFormat  = "frame-pacing-governor-snapshot"
	snapshotVersion = 1
)

// PacingConfig carries the rational frame interval and the skip bound.
type PacingConfig struct {
	IntervalNum         int64 `json:"interval_num"`
	IntervalDen         int64 `json:"interval_den"`
	MaxConsecutiveSkips int   `json:"max_consecutive_skips"`
}

// Presentation is the immutable record of one presented frame.
type Presentation struct {
	FrameID        string `json:"frame_id"`
	Slot           int64  `json:"slot"`
	BoundaryTicks  int64  `json:"boundary_ticks"`
	CompletedTicks int64  `json:"completed_ticks"`
	Late           bool   `json:"late"`
	SkippedSlots   int64  `json:"skipped_slots"`
	PhaseReset     bool   `json:"phase_reset"`
}

// PacingStats reports the presentation counters.
type PacingStats struct {
	Presented    int   `json:"presented"`
	Late         int   `json:"late"`
	SkippedSlots int64 `json:"skipped_slots"`
	PhaseResets  int   `json:"phase_resets"`
}

type snapshotPayload struct {
	Format             string                  `json:"format"`
	Version            int                     `json:"version"`
	PhaseBase          int64                   `json:"phase_base"`
	CurrentSlot        int64                   `json:"current_slot"`
	SkipStreak         int                     `json:"skip_streak"`
	LastCompletedTicks int64                   `json:"last_completed_ticks"`
	Stats              PacingStats             `json:"stats"`
	SlotPresentations  map[int64]Presentation  `json:"slot_presentations"`
	FramePresentations map[string]Presentation `json:"frame_presentations"`
}

// FramePacingGovernor owns the ideal presentation phase, the current slot and
// the consecutive skip counter.
type FramePacingGovernor struct {
	cfg PacingConfig
	mu  sync.Mutex

	phaseBase          int64
	currentSlot        int64
	skipStreak         int
	lastCompletedTicks int64

	slotPresentations  map[int64]Presentation
	framePresentations map[string]Presentation
	stats              PacingStats
}

// NewFramePacingGovernor builds a governor whose phase starts at tick zero.
func NewFramePacingGovernor(cfg PacingConfig) *FramePacingGovernor {
	return &FramePacingGovernor{
		cfg:                cfg,
		currentSlot:        -1,
		slotPresentations:  make(map[int64]Presentation),
		framePresentations: make(map[string]Presentation),
	}
}

func validConfig(cfg PacingConfig) bool {
	return cfg.IntervalNum > 0 && cfg.IntervalDen > 0 && cfg.MaxConsecutiveSkips >= 0
}

func validateConfig(cfg PacingConfig) error {
	if !validConfig(cfg) {
		return ErrInvalidConfig
	}
	return nil
}

func boundaryNumerator(baseTicks, slot int64, cfg PacingConfig) *big.Int {
	denominator := big.NewInt(cfg.IntervalDen)
	numerator := new(big.Int).Mul(big.NewInt(baseTicks), denominator)
	slotTerm := new(big.Int).Mul(big.NewInt(slot), big.NewInt(cfg.IntervalNum))
	return numerator.Add(numerator, slotTerm)
}

func floorQuotient(dividend *big.Int, divisor int64) *big.Int {
	quotient, remainder := new(big.Int).QuoRem(dividend, big.NewInt(divisor), new(big.Int))
	if remainder.Sign() < 0 {
		quotient.Sub(quotient, big.NewInt(1))
	}
	return quotient
}

func boundaryFloorTick(baseTicks, slot int64, cfg PacingConfig) (int64, bool) {
	numerator := boundaryNumerator(baseTicks, slot, cfg)
	floored := floorQuotient(numerator, cfg.IntervalDen)
	if !floored.IsInt64() {
		return 0, false
	}
	return floored.Int64(), true
}

func compareCompletedToBoundary(completedTicks int64, boundaryNumerator *big.Int, denominator int64) int {
	completedScaled := new(big.Int).Mul(big.NewInt(completedTicks), big.NewInt(denominator))
	return completedScaled.Cmp(boundaryNumerator)
}

// Config returns the pacing configuration the governor was built with.
func (g *FramePacingGovernor) Config() PacingConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// Present maps one render completion onto a presentation slot and commits it.
func (g *FramePacingGovernor) Present(frameID string, completedTicks int64) (Presentation, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if err := validateConfig(g.cfg); err != nil {
		return Presentation{}, err
	}
	if strings.TrimSpace(frameID) == "" {
		return Presentation{}, ErrInvalidRequest
	}
	if _, exists := g.framePresentations[frameID]; exists {
		return Presentation{}, ErrInvalidRequest
	}

	if g.currentSlot == math.MaxInt64 {
		return Presentation{}, ErrInvalidRequest
	}
	nextSlot := g.currentSlot + 1

	completedScaled := new(big.Int).Mul(big.NewInt(completedTicks), big.NewInt(g.cfg.IntervalDen))
	phaseScaled := new(big.Int).Mul(big.NewInt(g.phaseBase), big.NewInt(g.cfg.IntervalDen))
	relativeScaled := completedScaled.Sub(completedScaled, phaseScaled)
	idealSlot := floorQuotient(relativeScaled, g.cfg.IntervalNum)

	candidateSlot := nextSlot
	if idealSlot.IsInt64() {
		if ideal := idealSlot.Int64(); ideal > candidateSlot {
			candidateSlot = ideal
		}
	} else if idealSlot.Sign() > 0 {
		return Presentation{}, ErrInvalidRequest
	}

	boundaryNum := boundaryNumerator(g.phaseBase, candidateSlot, g.cfg)
	boundaryFloor := floorQuotient(boundaryNum, g.cfg.IntervalDen)
	if !boundaryFloor.IsInt64() {
		return Presentation{}, ErrInvalidRequest
	}
	boundaryTicks := boundaryFloor.Int64()
	late := compareCompletedToBoundary(completedTicks, boundaryNum, g.cfg.IntervalDen) > 0
	skippedSlots := candidateSlot - nextSlot

	phaseReset := false
	if skippedSlots > 0 {
		g.skipStreak++
		if g.skipStreak >= g.cfg.MaxConsecutiveSkips {
			phaseReset = true
			g.phaseBase = completedTicks
			g.skipStreak = 0
			g.stats.PhaseResets++
		}
	} else if !late {
		g.skipStreak = 0
	}

	presentation := Presentation{
		FrameID:        frameID,
		Slot:           candidateSlot,
		BoundaryTicks:  boundaryTicks,
		CompletedTicks: completedTicks,
		Late:           late,
		SkippedSlots:   skippedSlots,
		PhaseReset:     phaseReset,
	}

	g.slotPresentations[candidateSlot] = presentation
	g.framePresentations[frameID] = presentation
	g.currentSlot = candidateSlot
	g.lastCompletedTicks = completedTicks
	g.stats.Presented++
	if late {
		g.stats.Late++
	}
	g.stats.SkippedSlots += skippedSlots

	return presentation, nil
}

// CurrentSlot returns the last slot that received a frame, or -1.
func (g *FramePacingGovernor) CurrentSlot() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.currentSlot
}

// SlotBoundary returns the integer floor of one rational slot boundary.
func (g *FramePacingGovernor) SlotBoundary(slot int64) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := validateConfig(g.cfg); err != nil {
		return 0, err
	}
	boundary, ok := boundaryFloorTick(g.phaseBase, slot, g.cfg)
	if !ok {
		return 0, ErrInvalidRequest
	}
	return boundary, nil
}

// PresentationOf returns the committed presentation of one frame.
func (g *FramePacingGovernor) PresentationOf(frameID string) (Presentation, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	presentation, ok := g.framePresentations[frameID]
	return presentation, ok
}

// Presented returns the frame that occupies one slot.
func (g *FramePacingGovernor) Presented(slot int64) (Presentation, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	presentation, ok := g.slotPresentations[slot]
	return presentation, ok
}

// SkipStreak returns the current consecutive skip count.
func (g *FramePacingGovernor) SkipStreak() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.skipStreak
}

// ResetPhase re-anchors the phase to the given tick without moving presented
// slots backwards.
func (g *FramePacingGovernor) ResetPhase(atTicks int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := validateConfig(g.cfg); err != nil {
		return err
	}
	if atTicks < 0 {
		return ErrInvalidConfig
	}
	if g.currentSlot >= 0 && atTicks < g.lastCompletedTicks {
		return ErrInvalidConfig
	}
	g.phaseBase = atTicks
	return nil
}

// Stats reports the presentation counters.
func (g *FramePacingGovernor) Stats() PacingStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot exports the phase, the slot table and the counters.
func (g *FramePacingGovernor) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	payload := snapshotPayload{
		Format:             snapshotFormat,
		Version:            snapshotVersion,
		PhaseBase:          g.phaseBase,
		CurrentSlot:        g.currentSlot,
		SkipStreak:         g.skipStreak,
		LastCompletedTicks: g.lastCompletedTicks,
		Stats:              g.stats,
		SlotPresentations:  make(map[int64]Presentation, len(g.slotPresentations)),
		FramePresentations: make(map[string]Presentation, len(g.framePresentations)),
	}
	for slot, presentation := range g.slotPresentations {
		payload.SlotPresentations[slot] = presentation
	}
	for frameID, presentation := range g.framePresentations {
		payload.FramePresentations[frameID] = presentation
	}
	return json.Marshal(payload)
}

// Restore replaces the governor state from a snapshot.
func (g *FramePacingGovernor) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if payload.CurrentSlot < -1 || payload.SkipStreak < 0 || payload.Stats.Presented < 0 ||
		payload.Stats.Late < 0 || payload.Stats.SkippedSlots < 0 || payload.Stats.PhaseResets < 0 {
		return ErrBadSnapshot
	}

	slotTable := make(map[int64]Presentation, len(payload.SlotPresentations))
	frameTable := make(map[string]Presentation, len(payload.FramePresentations))
	maxSlot := int64(-1)

	for slot, presentation := range payload.SlotPresentations {
		if presentation.Slot != slot || strings.TrimSpace(presentation.FrameID) == "" || presentation.Slot < 0 {
			return ErrBadSnapshot
		}
		if existing, ok := frameTable[presentation.FrameID]; ok && existing.Slot != presentation.Slot {
			return ErrBadSnapshot
		}
		slotTable[slot] = presentation
		frameTable[presentation.FrameID] = presentation
		if slot > maxSlot {
			maxSlot = slot
		}
	}

	for frameID, presentation := range payload.FramePresentations {
		if frameID != presentation.FrameID || strings.TrimSpace(frameID) == "" {
			return ErrBadSnapshot
		}
		occupied, ok := slotTable[presentation.Slot]
		if !ok || occupied.FrameID != frameID {
			return ErrBadSnapshot
		}
		frameTable[frameID] = presentation
	}
	if len(payload.FramePresentations) != len(slotTable) || payload.Stats.Presented != len(frameTable) {
		return ErrBadSnapshot
	}

	var lateCount int
	var skippedTotal int64
	var resetCount int
	for _, presentation := range slotTable {
		if presentation.Late {
			lateCount++
		}
		skippedTotal += presentation.SkippedSlots
		if presentation.PhaseReset {
			resetCount++
		}
	}
	if payload.Stats.Late != lateCount || payload.Stats.SkippedSlots != skippedTotal || payload.Stats.PhaseResets != resetCount {
		return ErrBadSnapshot
	}

	if payload.CurrentSlot != maxSlot {
		return ErrBadSnapshot
	}
	if payload.CurrentSlot >= 0 {
		current, ok := slotTable[payload.CurrentSlot]
		if !ok || current.CompletedTicks != payload.LastCompletedTicks {
			return ErrBadSnapshot
		}
	} else if len(slotTable) != 0 || len(frameTable) != 0 || payload.Stats.Presented != 0 {
		return ErrBadSnapshot
	}

	g.phaseBase = payload.PhaseBase
	g.currentSlot = payload.CurrentSlot
	g.skipStreak = payload.SkipStreak
	g.lastCompletedTicks = payload.LastCompletedTicks
	g.slotPresentations = slotTable
	g.framePresentations = frameTable
	g.stats = payload.Stats
	return nil
}
