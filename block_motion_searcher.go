package task

import (
	"bytes"
	"encoding/gob"
	"errors"
	"sync"
)

// Errors reported while driving the block motion search.
var (
	ErrInvalidFrame  = errors.New("invalid frame")
	ErrNoReference   = errors.New("reference frame is not set")
	ErrFrameMismatch = errors.New("frame dimensions differ from the reference")
	ErrInvalidConfig = errors.New("invalid search configuration")
	ErrBadSnapshot   = errors.New("malformed motion search snapshot")
)

// maxPixelValue bounds the luma samples of a valid frame.
const maxPixelValue = 255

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

	reference Frame
	hasRef    bool

	field      FrameField
	hasField   bool
	generation int

	frames      int
	macroblocks int
	searched    int
	reused      int
	evaluations int

	remaining int
}

// NewBlockMotionSearcher builds a searcher without a reference frame.
func NewBlockMotionSearcher(cfg SearchConfig) *BlockMotionSearcher {
	return &BlockMotionSearcher{cfg: cfg, remaining: cfg.MaxCandidatesPerFrame}
}

// Config returns the search configuration the searcher was built with.
func (s *BlockMotionSearcher) Config() SearchConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// SetReference installs the reference frame and clears the committed field.
func (s *BlockMotionSearcher) SetReference(frame Frame) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.validateConfig(); err != nil {
		return err
	}
	if err := validateFrame(frame, s.cfg.BlockSize); err != nil {
		return err
	}
	s.reference = copyFrame(frame)
	s.hasRef = true
	s.field = FrameField{}
	s.hasField = false
	s.generation = 0
	s.frames = 0
	s.macroblocks = 0
	s.searched = 0
	s.reused = 0
	s.evaluations = 0
	s.remaining = s.cfg.MaxCandidatesPerFrame
	return nil
}

// Reference returns the current reference frame.
func (s *BlockMotionSearcher) Reference() (Frame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasRef {
		return Frame{}, false
	}
	return copyFrame(s.reference), true
}

// Estimate searches the current frame against the reference frame and commits
// the whole vector field at once.
func (s *BlockMotionSearcher) Estimate(current Frame) (FrameField, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasRef {
		return FrameField{}, ErrNoReference
	}
	if err := s.validateConfig(); err != nil {
		return FrameField{}, err
	}
	if err := validateFrame(current, s.cfg.BlockSize); err != nil {
		return FrameField{}, err
	}
	if current.Width != s.reference.Width || current.Height != s.reference.Height {
		return FrameField{}, ErrFrameMismatch
	}

	bs := s.cfg.BlockSize
	cols := current.Width / bs
	rows := current.Height / bs
	remaining := s.cfg.MaxCandidatesPerFrame
	vectors := make([]MotionVector, cols*rows)
	searched := 0
	reused := 0
	for row := 0; row < rows; row++ {
		for col := 0; col < cols; col++ {
			ox := col * bs
			oy := row * bs
			pred := s.predictor(current, ox, oy, col, row)
			idx := row*cols + col
			if remaining <= 0 {
				vectors[idx] = MotionVector{X: pred.X, Y: pred.Y, Searched: false}
				reused++
				continue
			}
			vectors[idx] = s.searchBlock(current, ox, oy, pred, &remaining)
			searched++
		}
	}
	evals := s.cfg.MaxCandidatesPerFrame - remaining

	generation := s.generation + 1
	field := FrameField{
		Generation:  generation,
		Width:       current.Width,
		Height:      current.Height,
		BlockSize:   bs,
		Cols:        cols,
		Rows:        rows,
		Vectors:     vectors,
		Evaluations: evals,
	}
	s.field = field
	s.hasField = true
	s.generation = generation
	s.reference = copyFrame(current)
	s.remaining = remaining
	s.frames++
	s.macroblocks += cols * rows
	s.searched += searched
	s.reused += reused
	s.evaluations += evals
	return copyField(field), nil
}

// Field returns the committed vector field.
func (s *BlockMotionSearcher) Field() FrameField {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasField {
		return FrameField{}
	}
	return copyField(s.field)
}

// VectorAt returns the committed vector of one macroblock.
func (s *BlockMotionSearcher) VectorAt(col, row int) (MotionVector, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasField || col < 0 || row < 0 || col >= s.field.Cols || row >= s.field.Rows {
		return MotionVector{}, false
	}
	return s.field.Vectors[row*s.field.Cols+col], true
}

// Generation returns the generation of the committed field.
func (s *BlockMotionSearcher) Generation() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation
}

// Stats reports the committed field and the search counters.
func (s *BlockMotionSearcher) Stats() SearchStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SearchStats{
		Frames:      s.frames,
		Generation:  s.generation,
		Macroblocks: s.macroblocks,
		Searched:    s.searched,
		Reused:      s.reused,
		Evaluations: s.evaluations,
	}
}

// Reset drops the reference frame, the committed field and the counters.
func (s *BlockMotionSearcher) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reference = Frame{}
	s.hasRef = false
	s.field = FrameField{}
	s.hasField = false
	s.generation = 0
	s.frames = 0
	s.macroblocks = 0
	s.searched = 0
	s.reused = 0
	s.evaluations = 0
	s.remaining = s.cfg.MaxCandidatesPerFrame
	return nil
}

// SetEarlyExit replaces the early exit threshold.
func (s *BlockMotionSearcher) SetEarlyExit(threshold int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if threshold < 0 {
		return ErrInvalidConfig
	}
	s.cfg.EarlyExitSAD = threshold
	return nil
}

// RemainingBudget returns the candidate evaluations left for the next frame.
func (s *BlockMotionSearcher) RemainingBudget() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.remaining
}

// snapshotData is the serialized searcher state.
type snapshotData struct {
	HasReference bool
	Reference    Frame
	HasField     bool
	Field        FrameField
	Generation   int
	Frames       int
	Macroblocks  int
	Searched     int
	Reused       int
	Evaluations  int
	Remaining    int
}

// Snapshot exports the reference frame, the committed field and the counters.
func (s *BlockMotionSearcher) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := snapshotData{
		HasReference: s.hasRef,
		Reference:    copyFrame(s.reference),
		HasField:     s.hasField,
		Field:        copyField(s.field),
		Generation:   s.generation,
		Frames:       s.frames,
		Macroblocks:  s.macroblocks,
		Searched:     s.searched,
		Reused:       s.reused,
		Evaluations:  s.evaluations,
		Remaining:    s.remaining,
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Restore replaces the searcher state from a snapshot.
func (s *BlockMotionSearcher) Restore(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotData
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&snap); err != nil {
		return ErrBadSnapshot
	}
	if err := s.validateConfig(); err != nil {
		return err
	}
	if snap.HasReference {
		if err := validateFrame(snap.Reference, s.cfg.BlockSize); err != nil {
			return ErrBadSnapshot
		}
	}
	if snap.HasField {
		f := snap.Field
		if f.Cols < 0 || f.Rows < 0 || len(f.Vectors) != f.Cols*f.Rows {
			return ErrBadSnapshot
		}
	}
	s.reference = copyFrame(snap.Reference)
	s.hasRef = snap.HasReference
	s.field = copyField(snap.Field)
	s.hasField = snap.HasField
	s.generation = snap.Generation
	s.frames = snap.Frames
	s.macroblocks = snap.Macroblocks
	s.searched = snap.Searched
	s.reused = snap.Reused
	s.evaluations = snap.Evaluations
	s.remaining = snap.Remaining
	return nil
}

// validateConfig reports whether the search configuration is usable.
func (s *BlockMotionSearcher) validateConfig() error {
	if s.cfg.BlockSize <= 0 || s.cfg.SearchRadius < 0 ||
		s.cfg.EarlyExitSAD < 0 || s.cfg.MaxCandidatesPerFrame <= 0 {
		return ErrInvalidConfig
	}
	return nil
}

// validateFrame checks the frame geometry and pixel range.
func validateFrame(f Frame, blockSize int) error {
	if f.Width <= 0 || f.Height <= 0 {
		return ErrInvalidFrame
	}
	if blockSize <= 0 || f.Width%blockSize != 0 || f.Height%blockSize != 0 {
		return ErrInvalidFrame
	}
	if len(f.Pixels) != f.Width*f.Height {
		return ErrInvalidFrame
	}
	for _, p := range f.Pixels {
		if p < 0 || p > maxPixelValue {
			return ErrInvalidFrame
		}
	}
	return nil
}

// predictor picks the search start: the better of the zero vector and the
// committed vector at the same macroblock position. Ties keep the zero vector.
func (s *BlockMotionSearcher) predictor(current Frame, ox, oy, col, row int) MotionVector {
	zero := MotionVector{}
	prev := zero
	if s.hasField && col < s.field.Cols && row < s.field.Rows {
		prev = s.field.Vectors[row*s.field.Cols+col]
	}
	if prev.X == 0 && prev.Y == 0 {
		return zero
	}
	bs := s.cfg.BlockSize
	zeroCost := blockSAD(current, s.reference, ox, oy, 0, 0, bs)
	prevCost := blockSAD(current, s.reference, ox, oy, prev.X, prev.Y, bs)
	if prevCost < zeroCost {
		return MotionVector{X: prev.X, Y: prev.Y}
	}
	return zero
}

// searchBlock runs the diamond search from the predictor and returns the best
// evaluated vector. It stops when the radius shrinks to zero, when the round
// best drops below the early exit threshold, or when the budget runs out.
func (s *BlockMotionSearcher) searchBlock(current Frame, ox, oy int, pred MotionVector, remaining *int) MotionVector {
	bs := s.cfg.BlockSize
	bestX, bestY, bestCost := pred.X, pred.Y, 0
	haveBest := false
	consider := func(vx, vy, cost int) {
		if !haveBest || cost < bestCost ||
			(cost == bestCost && dist2(vx-pred.X, vy-pred.Y) < dist2(bestX-pred.X, bestY-pred.Y)) {
			bestX, bestY, bestCost = vx, vy, cost
			haveBest = true
		}
	}
	centerX, centerY := pred.X, pred.Y
	radius := s.cfg.SearchRadius
	for {
		if radius == 0 {
			if *remaining > 0 {
				cost := blockSAD(current, s.reference, ox, oy, centerX, centerY, bs)
				*remaining--
				consider(centerX, centerY, cost)
			}
			break
		}
		offsets := [5][2]int{{0, 0}, {0, -radius}, {0, radius}, {-radius, 0}, {radius, 0}}
		roundX, roundY, roundCost := centerX, centerY, 0
		roundHave := false
		completed := true
		for _, o := range offsets {
			if *remaining <= 0 {
				completed = false
				break
			}
			vx := centerX + o[0]
			vy := centerY + o[1]
			cost := blockSAD(current, s.reference, ox, oy, vx, vy, bs)
			*remaining--
			consider(vx, vy, cost)
			if !roundHave || cost < roundCost ||
				(cost == roundCost && dist2(vx-pred.X, vy-pred.Y) < dist2(roundX-pred.X, roundY-pred.Y)) {
				roundX, roundY, roundCost = vx, vy, cost
				roundHave = true
			}
		}
		if !completed {
			break
		}
		centerX, centerY = roundX, roundY
		if s.cfg.EarlyExitSAD > 0 && roundCost < s.cfg.EarlyExitSAD {
			break
		}
		radius /= 2
	}
	return MotionVector{X: bestX, Y: bestY, Searched: true}
}

// blockSAD sums the absolute differences between the current macroblock and
// the reference block at the vector offset, replicating border pixels when
// the vector points outside the reference frame.
func blockSAD(current, reference Frame, ox, oy, vx, vy, bs int) int {
	sum := 0
	for j := 0; j < bs; j++ {
		cy := oy + j
		ry := clampInt(cy+vy, 0, reference.Height-1)
		for i := 0; i < bs; i++ {
			cx := ox + i
			rx := clampInt(cx+vx, 0, reference.Width-1)
			d := current.Pixels[cy*current.Width+cx] - reference.Pixels[ry*reference.Width+rx]
			if d < 0 {
				d = -d
			}
			sum += d
		}
	}
	return sum
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func dist2(dx, dy int) int {
	return dx*dx + dy*dy
}

func copyFrame(f Frame) Frame {
	out := f
	if f.Pixels != nil {
		out.Pixels = make([]int, len(f.Pixels))
		copy(out.Pixels, f.Pixels)
	}
	return out
}

func copyField(f FrameField) FrameField {
	out := f
	if f.Vectors != nil {
		out.Vectors = make([]MotionVector, len(f.Vectors))
		copy(out.Vectors, f.Vectors)
	}
	return out
}
