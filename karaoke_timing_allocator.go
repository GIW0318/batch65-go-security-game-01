package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"sort"
	"sync"
)

// Fallback reasons reported when a line keeps whole-line display.
const (
	ReasonCharLimit   = "char-limit"
	ReasonMinDwell    = "min-dwell"
	ReasonZeroWeights = "zero-weights"
)

const (
	snapshotMagic   = "gsb/karaoke-timing/v1"
	snapshotVersion = 1
)

// Errors reported while allocating per-character karaoke timing.
var (
	ErrInvalidLine     = errors.New("invalid subtitle line")
	ErrLineExists      = errors.New("subtitle line already registered with different timing")
	ErrLineNotFound    = errors.New("subtitle line not found")
	ErrLineTableFull   = errors.New("subtitle line table exceeds its budget")
	ErrFallbackTiming  = errors.New("line uses whole-line display")
	ErrIndexOutOfRange = errors.New("character index out of range")
	ErrBadSnapshot     = errors.New("malformed karaoke snapshot")
)

// LineSpec is one subtitle line with its per-character weights.
type LineSpec struct {
	LineID     string
	StartTicks int64
	EndTicks   int64
	Weights    []int
}

// CharSlot is the allocated boundary interval of one character.
type CharSlot struct {
	Index      int
	StartTicks int64
	EndTicks   int64
	Weight     int
	MinDwell   bool
}

// LineTiming is the immutable allocation of one subtitle line.
type LineTiming struct {
	LineID     string
	StartTicks int64
	EndTicks   int64
	Chars      []CharSlot
	PerChar    bool
	Fallback   bool
	Reason     string
	Generation int
}

// TimingConfig carries the dwell, character and table bounds.
type TimingConfig struct {
	MinDwellTicks   int64
	MaxCharsPerLine int
	MaxLines        int
}

// TimingStats reports the line table counters.
type TimingStats struct {
	Lines         int
	PerCharLines  int
	FallbackLines int
	Chars         int
	Generation    int
}

type storedLine struct {
	spec   LineSpec
	timing LineTiming
}

type snapshotLine struct {
	Spec   LineSpec
	Timing LineTiming
}

type snapshotFile struct {
	Magic      string
	Version    int
	Config     TimingConfig
	Generation int
	Lines      []snapshotLine
}

// KaraokeTimingAllocator owns the line table, the remainder distribution and
// the sealed boundary tables.
type KaraokeTimingAllocator struct {
	cfg        TimingConfig
	mu         sync.Mutex
	lines      map[string]*storedLine
	generation int
}

// NewKaraokeTimingAllocator builds an empty allocator.
func NewKaraokeTimingAllocator(cfg TimingConfig) *KaraokeTimingAllocator {
	return &KaraokeTimingAllocator{
		cfg:   cfg,
		lines: make(map[string]*storedLine),
	}
}

// Config returns the bounds the allocator was built with.
func (a *KaraokeTimingAllocator) Config() TimingConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// RegisterLine allocates one line and returns its sealed timing.
func (a *KaraokeTimingAllocator) RegisterLine(spec LineSpec) (LineTiming, error) {
	if !validLineSpec(spec) {
		return LineTiming{}, ErrInvalidLine
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if existing, ok := a.lines[spec.LineID]; ok {
		if sameLineSpec(existing.spec, spec) {
			return cloneTiming(existing.timing), nil
		}
		return LineTiming{}, ErrLineExists
	}
	if lineLimitReached(a.cfg.MaxLines, len(a.lines), 1) {
		return LineTiming{}, ErrLineTableFull
	}

	generation := a.generation + 1
	timing := allocateLineTiming(spec, generation, a.cfg)
	a.lines[spec.LineID] = &storedLine{
		spec:   cloneSpec(spec),
		timing: cloneTiming(timing),
	}
	a.generation = generation
	return cloneTiming(timing), nil
}

// ReplaceLines atomically replaces the whole line table.
func (a *KaraokeTimingAllocator) ReplaceLines(lines []LineSpec) (int, error) {
	for _, spec := range lines {
		if !validLineSpec(spec) {
			return 0, ErrInvalidLine
		}
	}

	seen := make(map[string]LineSpec, len(lines))
	for _, spec := range lines {
		if _, ok := seen[spec.LineID]; ok {
			return 0, ErrLineExists
		}
		seen[spec.LineID] = spec
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if lineLimitReached(a.cfg.MaxLines, 0, len(lines)) {
		return 0, ErrLineTableFull
	}

	generation := a.generation + 1
	replacement := make(map[string]*storedLine, len(lines))
	for _, spec := range lines {
		timing := allocateLineTiming(spec, generation, a.cfg)
		replacement[spec.LineID] = &storedLine{
			spec:   cloneSpec(spec),
			timing: cloneTiming(timing),
		}
	}

	a.lines = replacement
	a.generation = generation
	return generation, nil
}

// LookupLine returns the sealed timing of one line.
func (a *KaraokeTimingAllocator) LookupLine(lineID string) (LineTiming, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	line, ok := a.lines[lineID]
	if !ok {
		return LineTiming{}, false
	}
	return cloneTiming(line.timing), true
}

// BoundaryAt returns the start tick of one character.
func (a *KaraokeTimingAllocator) BoundaryAt(lineID string, index int) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	line, ok := a.lines[lineID]
	if !ok {
		return 0, ErrLineNotFound
	}
	if !line.timing.PerChar {
		return 0, ErrFallbackTiming
	}
	if index < 0 || index >= len(line.timing.Chars) {
		return 0, ErrIndexOutOfRange
	}
	return line.timing.Chars[index].StartTicks, nil
}

// CharAt returns the character active at one tick.
func (a *KaraokeTimingAllocator) CharAt(lineID string, ticks int64) (int, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	line, ok := a.lines[lineID]
	if !ok || !line.timing.PerChar {
		return 0, false
	}
	if ticks < line.timing.StartTicks || ticks >= line.timing.EndTicks {
		return 0, false
	}
	for _, slot := range line.timing.Chars {
		if ticks >= slot.StartTicks && ticks < slot.EndTicks {
			return slot.Index, true
		}
	}
	return 0, false
}

// Generation returns the current line table generation.
func (a *KaraokeTimingAllocator) Generation() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.generation
}

// Stats reports the line table counters.
func (a *KaraokeTimingAllocator) Stats() TimingStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := TimingStats{
		Lines:      len(a.lines),
		Generation: a.generation,
	}
	for _, line := range a.lines {
		stats.Chars += len(line.spec.Weights)
		if line.timing.PerChar {
			stats.PerCharLines++
		} else {
			stats.FallbackLines++
		}
	}
	return stats
}

// Snapshot exports the line table, the boundaries and the counters.
func (a *KaraokeTimingAllocator) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	snapshot := snapshotFile{
		Magic:      snapshotMagic,
		Version:    snapshotVersion,
		Config:     a.cfg,
		Generation: a.generation,
		Lines:      make([]snapshotLine, 0, len(a.lines)),
	}
	for _, line := range a.lines {
		snapshot.Lines = append(snapshot.Lines, snapshotLine{
			Spec:   cloneSpec(line.spec),
			Timing: cloneTiming(line.timing),
		})
	}
	sort.Slice(snapshot.Lines, func(left, right int) bool {
		return snapshot.Lines[left].Spec.LineID < snapshot.Lines[right].Spec.LineID
	})

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the allocator state from a snapshot.
func (a *KaraokeTimingAllocator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	var snapshot snapshotFile
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Generation < 0 || snapshot.Lines == nil {
		return ErrBadSnapshot
	}
	if lineLimitReached(snapshot.Config.MaxLines, 0, len(snapshot.Lines)) {
		return ErrBadSnapshot
	}

	replacement := make(map[string]*storedLine, len(snapshot.Lines))
	for _, line := range snapshot.Lines {
		if err := validateSnapshotLine(line, snapshot.Config, snapshot.Generation); err != nil {
			return ErrBadSnapshot
		}
		if _, ok := replacement[line.Spec.LineID]; ok {
			return ErrBadSnapshot
		}
		replacement[line.Spec.LineID] = &storedLine{
			spec:   cloneSpec(line.Spec),
			timing: cloneTiming(line.Timing),
		}
	}

	a.cfg = snapshot.Config
	a.lines = replacement
	a.generation = snapshot.Generation
	return nil
}

func validLineSpec(spec LineSpec) bool {
	if spec.LineID == "" || spec.EndTicks <= spec.StartTicks || len(spec.Weights) == 0 {
		return false
	}
	if spec.EndTicks-spec.StartTicks <= 0 {
		return false
	}
	for _, weight := range spec.Weights {
		if weight < 0 {
			return false
		}
	}
	return true
}

func sameLineSpec(left, right LineSpec) bool {
	if left.LineID != right.LineID || left.StartTicks != right.StartTicks || left.EndTicks != right.EndTicks {
		return false
	}
	if len(left.Weights) != len(right.Weights) {
		return false
	}
	for index := range left.Weights {
		if left.Weights[index] != right.Weights[index] {
			return false
		}
	}
	return true
}

func lineLimitReached(maxLines, current, additional int) bool {
	if maxLines <= 0 {
		return additional > 0
	}
	return current+additional > maxLines
}

func cloneSpec(spec LineSpec) LineSpec {
	cloned := spec
	if spec.Weights != nil {
		cloned.Weights = append([]int{}, spec.Weights...)
	}
	return cloned
}

func cloneTiming(timing LineTiming) LineTiming {
	cloned := timing
	if timing.Chars != nil {
		cloned.Chars = append([]CharSlot{}, timing.Chars...)
	}
	return cloned
}

func allocateLineTiming(spec LineSpec, generation int, cfg TimingConfig) LineTiming {
	if len(spec.Weights) > cfg.MaxCharsPerLine {
		return fallbackTiming(spec, generation, ReasonCharLimit)
	}

	totalWeight := new(big.Int)
	for _, weight := range spec.Weights {
		totalWeight.Add(totalWeight, big.NewInt(int64(weight)))
	}
	if totalWeight.Sign() == 0 {
		return fallbackTiming(spec, generation, ReasonZeroWeights)
	}

	totalTicks := spec.EndTicks - spec.StartTicks
	durations, raised, ok := allocateDurations(spec.Weights, totalTicks, cfg.MinDwellTicks, totalWeight)
	if !ok {
		return fallbackTiming(spec, generation, ReasonMinDwell)
	}

	chars := make([]CharSlot, len(spec.Weights))
	cursor := spec.StartTicks
	for index, duration := range durations {
		chars[index] = CharSlot{
			Index:      index,
			StartTicks: cursor,
			EndTicks:   cursor + duration,
			Weight:     spec.Weights[index],
			MinDwell:   raised[index],
		}
		cursor += duration
	}
	return LineTiming{
		LineID:     spec.LineID,
		StartTicks: spec.StartTicks,
		EndTicks:   spec.EndTicks,
		Chars:      chars,
		PerChar:    true,
		Fallback:   false,
		Reason:     "",
		Generation: generation,
	}
}

func fallbackTiming(spec LineSpec, generation int, reason string) LineTiming {
	return LineTiming{
		LineID:     spec.LineID,
		StartTicks: spec.StartTicks,
		EndTicks:   spec.EndTicks,
		Chars:      []CharSlot{},
		PerChar:    false,
		Fallback:   true,
		Reason:     reason,
		Generation: generation,
	}
}

func allocateDurations(weights []int, totalTicks, minDwell int64, totalWeight *big.Int) ([]int64, []bool, bool) {
	durations := make([]int64, len(weights))
	raised := make([]bool, len(weights))
	var used int64
	for index, weight := range weights {
		if weight == 0 {
			continue
		}
		numerator := new(big.Int).Mul(big.NewInt(totalTicks), big.NewInt(int64(weight)))
		quotient := new(big.Int).Quo(numerator, totalWeight)
		durations[index] = quotient.Int64()
		used += durations[index]
	}

	remaining := totalTicks - used
	for index, weight := range weights {
		if remaining == 0 {
			break
		}
		if weight > 0 {
			durations[index]++
			remaining--
		}
	}

	for index := range durations {
		if durations[index] >= minDwell {
			continue
		}
		deficit := minDwell - durations[index]
		if !deductWeighted(weights, durations, index+1, deficit) {
			return nil, nil, false
		}
		durations[index] = minDwell
		raised[index] = true
	}
	return durations, raised, true
}

func deductWeighted(weights []int, durations []int64, start int, deficit int64) bool {
	var suffixWeight big.Int
	for index := start; index < len(weights); index++ {
		if weights[index] > 0 {
			suffixWeight.Add(&suffixWeight, big.NewInt(int64(weights[index])))
		}
	}
	if suffixWeight.Sign() == 0 || deficit <= 0 {
		return false
	}

	reductions := make([]int64, len(weights))
	var assigned int64
	for index := start; index < len(weights); index++ {
		if weights[index] == 0 {
			continue
		}
		numerator := new(big.Int).Mul(big.NewInt(deficit), big.NewInt(int64(weights[index])))
		quotient := new(big.Int).Quo(numerator, &suffixWeight)
		reductions[index] = quotient.Int64()
		assigned += reductions[index]
	}
	remaining := deficit - assigned
	for index := start; index < len(weights) && remaining > 0; index++ {
		if weights[index] > 0 {
			reductions[index]++
			remaining--
		}
	}
	if remaining != 0 {
		return false
	}

	for index := start; index < len(weights); index++ {
		if reductions[index] > durations[index] {
			return false
		}
	}
	for index := start; index < len(weights); index++ {
		durations[index] -= reductions[index]
	}
	return true
}

func validateSnapshotLine(line snapshotLine, cfg TimingConfig, generation int) error {
	if !validLineSpec(line.Spec) {
		return ErrBadSnapshot
	}
	if line.Timing.LineID != line.Spec.LineID ||
		line.Timing.StartTicks != line.Spec.StartTicks ||
		line.Timing.EndTicks != line.Spec.EndTicks ||
		line.Timing.Generation < 0 ||
		line.Timing.Generation > generation {
		return ErrBadSnapshot
	}

	if line.Timing.Fallback {
		if line.Timing.PerChar || len(line.Timing.Chars) != 0 {
			return ErrBadSnapshot
		}
		switch line.Timing.Reason {
		case ReasonCharLimit:
			if len(line.Spec.Weights) <= cfg.MaxCharsPerLine {
				return ErrBadSnapshot
			}
		case ReasonZeroWeights:
			for _, weight := range line.Spec.Weights {
				if weight != 0 {
					return ErrBadSnapshot
				}
			}
		case ReasonMinDwell:
		default:
			return ErrBadSnapshot
		}
		return nil
	}

	if !line.Timing.PerChar || line.Timing.Fallback || line.Timing.Reason != "" {
		return ErrBadSnapshot
	}
	if len(line.Spec.Weights) > cfg.MaxCharsPerLine || len(line.Timing.Chars) != len(line.Spec.Weights) {
		return ErrBadSnapshot
	}

	var totalWeight big.Int
	for _, weight := range line.Spec.Weights {
		totalWeight.Add(&totalWeight, big.NewInt(int64(weight)))
	}
	if totalWeight.Sign() == 0 {
		return ErrBadSnapshot
	}

	cursor := line.Spec.StartTicks
	for index, slot := range line.Timing.Chars {
		if slot.Index != index || slot.Weight != line.Spec.Weights[index] {
			return ErrBadSnapshot
		}
		if slot.StartTicks != cursor || slot.EndTicks < cursor || slot.EndTicks > line.Spec.EndTicks {
			return ErrBadSnapshot
		}
		duration := slot.EndTicks - slot.StartTicks
		if duration < 0 || duration < cfg.MinDwellTicks {
			return ErrBadSnapshot
		}
		cursor = slot.EndTicks
	}
	if cursor != line.Spec.EndTicks {
		return ErrBadSnapshot
	}
	return nil
}
