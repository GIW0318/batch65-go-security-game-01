package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Fallback reasons reported when a line keeps whole-line display.
const (
	ReasonCharLimit   = "char-limit"
	ReasonMinDwell    = "min-dwell"
	ReasonZeroWeights = "zero-weights"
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

// KaraokeTimingAllocator owns the line table, the remainder distribution and
// the sealed boundary tables.
type KaraokeTimingAllocator struct {
	cfg TimingConfig
	mu  sync.Mutex
}

// NewKaraokeTimingAllocator builds an empty allocator.
func NewKaraokeTimingAllocator(cfg TimingConfig) *KaraokeTimingAllocator {
	return &KaraokeTimingAllocator{cfg: cfg}
}

// Config returns the bounds the allocator was built with.
func (a *KaraokeTimingAllocator) Config() TimingConfig {
	return a.cfg
}

// RegisterLine allocates one line and returns its sealed timing.
func (a *KaraokeTimingAllocator) RegisterLine(spec LineSpec) (LineTiming, error) {
	return LineTiming{}, errNotImplemented
}

// ReplaceLines atomically replaces the whole line table.
func (a *KaraokeTimingAllocator) ReplaceLines(lines []LineSpec) (int, error) {
	return 0, errNotImplemented
}

// LookupLine returns the sealed timing of one line.
func (a *KaraokeTimingAllocator) LookupLine(lineID string) (LineTiming, bool) {
	return LineTiming{}, false
}

// BoundaryAt returns the start tick of one character.
func (a *KaraokeTimingAllocator) BoundaryAt(lineID string, index int) (int64, error) {
	return 0, errNotImplemented
}

// CharAt returns the character active at one tick.
func (a *KaraokeTimingAllocator) CharAt(lineID string, ticks int64) (int, bool) {
	return 0, false
}

// Generation returns the current line table generation.
func (a *KaraokeTimingAllocator) Generation() int {
	return 0
}

// Stats reports the line table counters.
func (a *KaraokeTimingAllocator) Stats() TimingStats {
	return TimingStats{}
}

// Snapshot exports the line table, the boundaries and the counters.
func (a *KaraokeTimingAllocator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the allocator state from a snapshot.
func (a *KaraokeTimingAllocator) Restore(data []byte) error {
	return errNotImplemented
}
