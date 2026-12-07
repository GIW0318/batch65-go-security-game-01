package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while driving the block motion search.
var (
	ErrInvalidFrame  = errors.New("invalid frame")
	ErrNoReference   = errors.New("reference frame is not set")
	ErrFrameMismatch = errors.New("frame dimensions differ from the reference")
	ErrInvalidConfig = errors.New("invalid search configuration")
	ErrBadSnapshot   = errors.New("malformed motion search snapshot")
)

// Frame is one deterministic luma plane used for block matching.
type Frame struct {
	Width  int
	Height int
	Pixels []int
}

// SearchConfig carries the macroblock geometry and the per-frame budget.
type SearchConfig struct {
	BlockSize             int
	SearchRadius          int
	EarlyExitSAD          int
	MaxCandidatesPerFrame int
}

// MotionVector is the committed vector of one macroblock. The vector points
// from the current macroblock into the reference frame.
type MotionVector struct {
	X        int
	Y        int
	Searched bool
}

// FrameField is the committed vector field of one frame.
type FrameField struct {
	Generation  int
	Width       int
	Height      int
	BlockSize   int
	Cols        int
	Rows        int
	Vectors     []MotionVector
	Evaluations int
}

// SearchStats reports the committed field and the search counters.
type SearchStats struct {
	Frames      int
	Generation  int
	Macroblocks int
	Searched    int
	Reused      int
	Evaluations int
}

// BlockMotionSearcher owns the reference frame, the committed vector field
// and the deterministic block matching search.
type BlockMotionSearcher struct {
	cfg SearchConfig
	mu  sync.Mutex
}

// NewBlockMotionSearcher builds a searcher without a reference frame.
func NewBlockMotionSearcher(cfg SearchConfig) *BlockMotionSearcher {
	return &BlockMotionSearcher{cfg: cfg}
}

// Config returns the search configuration the searcher was built with.
func (s *BlockMotionSearcher) Config() SearchConfig {
	return s.cfg
}

// SetReference installs the reference frame and clears the committed field.
func (s *BlockMotionSearcher) SetReference(frame Frame) error {
	return errNotImplemented
}

// Reference returns the current reference frame.
func (s *BlockMotionSearcher) Reference() (Frame, bool) {
	return Frame{}, false
}

// Estimate searches the current frame against the reference frame and commits
// the whole vector field at once.
func (s *BlockMotionSearcher) Estimate(current Frame) (FrameField, error) {
	return FrameField{}, errNotImplemented
}

// Field returns the committed vector field.
func (s *BlockMotionSearcher) Field() FrameField {
	return FrameField{}
}

// VectorAt returns the committed vector of one macroblock.
func (s *BlockMotionSearcher) VectorAt(col, row int) (MotionVector, bool) {
	return MotionVector{}, false
}

// Generation returns the generation of the committed field.
func (s *BlockMotionSearcher) Generation() int {
	return 0
}

// Stats reports the committed field and the search counters.
func (s *BlockMotionSearcher) Stats() SearchStats {
	return SearchStats{}
}

// Reset drops the reference frame, the committed field and the counters.
func (s *BlockMotionSearcher) Reset() error {
	return errNotImplemented
}

// SetEarlyExit replaces the early exit threshold.
func (s *BlockMotionSearcher) SetEarlyExit(threshold int) error {
	return errNotImplemented
}

// RemainingBudget returns the candidate evaluations left for the next frame.
func (s *BlockMotionSearcher) RemainingBudget() int {
	return 0
}

// Snapshot exports the reference frame, the committed field and the counters.
func (s *BlockMotionSearcher) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the searcher state from a snapshot.
func (s *BlockMotionSearcher) Restore(data []byte) error {
	return errNotImplemented
}
