package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/gob"
	"errors"
	"math"
	"sort"
	"sync"
)

// Errors reported while beginning frames, submitting layers, peeling rounds
// and exchanging snapshots.
var (
	ErrInvalidFrame   = errors.New("invalid peel frame")
	ErrFrameBudget    = errors.New("peel frame budget exhausted")
	ErrNoFrame        = errors.New("peel frame not begun")
	ErrNoLayers       = errors.New("no layers to peel")
	ErrInvalidLayer   = errors.New("invalid peel layer")
	ErrDuplicateLayer = errors.New("duplicate peel layer")
	ErrLayerBudget    = errors.New("peel layer budget exhausted")
	ErrRoundBudget    = errors.New("peel round budget exhausted")
	ErrBadSnapshot    = errors.New("malformed peel snapshot")
)

// PeelConfig carries the round, layer and pixel budgets of one frame.
type PeelConfig struct {
	MaxRounds int
	MaxLayers int
	MaxPixels int
}

// Layer is one transparent layer fragment with its peel key.
type Layer struct {
	ID       int
	X        int
	Y        int
	Depth    float64
	Sequence int
	Color    float64
	Alpha    float64
}

// PixelPeel is the composited result of one pixel.
type PixelPeel struct {
	X      int
	Y      int
	Color  float64
	Alpha  float64
	Layers int
}

// PeelResult is one fully composited frame.
type PeelResult struct {
	FrameID      int
	Width        int
	Height       int
	Pixels       []PixelPeel
	Rounds       int
	Converged    bool
	LayersPeeled int
}

// PeelStats reports frames, rounds, peeled layers, dropped layers and early
// convergences.
type PeelStats struct {
	Frames        int
	RoundsRun     int
	LayersPeeled  int
	LayersDropped int
	EarlyStops    int
}

// DepthPeelScheduler owns the current frame, pending layers and committed
// result.
type DepthPeelScheduler struct {
	cfg PeelConfig
	mu  sync.Mutex

	hasFrame bool
	frameID  int
	width    int
	height   int
	pending  []Layer
	seenIDs  map[int]struct{}

	current    PeelResult
	hasCurrent bool
	stats      PeelStats
}

// NewDepthPeelScheduler builds an empty scheduler with the given limits.
func NewDepthPeelScheduler(cfg PeelConfig) *DepthPeelScheduler {
	return &DepthPeelScheduler{cfg: cfg}
}

// Config returns the limits the scheduler was built with.
func (s *DepthPeelScheduler) Config() PeelConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// BeginFrame opens one frame and resets the pending layer set.
func (s *DepthPeelScheduler) BeginFrame(frameID, width, height int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if frameID < 0 || width <= 0 || height <= 0 {
		return ErrInvalidFrame
	}
	if s.cfg.MaxPixels <= 0 || width > s.cfg.MaxPixels/height {
		return ErrFrameBudget
	}

	s.hasFrame = true
	s.frameID = frameID
	s.width = width
	s.height = height
	s.pending = nil
	s.seenIDs = make(map[int]struct{})
	return nil
}

// Submit registers the layers of the current frame.
func (s *DepthPeelScheduler) Submit(layers []Layer) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.hasFrame {
		return ErrNoFrame
	}

	batchIDs := make(map[int]struct{}, len(layers))
	for _, layer := range layers {
		if !s.validLayer(layer) {
			return ErrInvalidLayer
		}
		if _, exists := batchIDs[layer.ID]; exists {
			return ErrDuplicateLayer
		}
		if _, exists := s.seenIDs[layer.ID]; exists {
			return ErrDuplicateLayer
		}
		batchIDs[layer.ID] = struct{}{}
	}

	if len(layers) > 0 {
		if s.cfg.MaxLayers <= 0 || len(s.pending) > s.cfg.MaxLayers-len(layers) {
			return ErrLayerBudget
		}
	}

	s.pending = append(s.pending, layers...)
	for id := range batchIDs {
		s.seenIDs[id] = struct{}{}
	}
	return nil
}

// Peel runs the peel rounds and commits the composited frame atomically.
func (s *DepthPeelScheduler) Peel() (PeelResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.hasFrame {
		return PeelResult{}, ErrNoFrame
	}
	if s.cfg.MaxRounds <= 0 {
		return PeelResult{}, ErrRoundBudget
	}
	if len(s.pending) == 0 {
		return PeelResult{}, ErrNoLayers
	}

	totalLayers := len(s.pending)
	states := make([]pixelLayers, s.width*s.height)
	for i := range states {
		states[i].x = i % s.width
		states[i].y = i / s.width
	}
	for _, layer := range s.pending {
		index := layer.Y*s.width + layer.X
		states[index].layers = append(states[index].layers, layer)
	}

	for i := range states {
		layers := states[i].layers
		sort.Slice(layers, func(a, b int) bool {
			if layers[a].Depth < layers[b].Depth {
				return true
			}
			if layers[a].Depth > layers[b].Depth {
				return false
			}
			if layers[a].Sequence < layers[b].Sequence {
				return true
			}
			if layers[a].Sequence > layers[b].Sequence {
				return false
			}
			return layers[a].ID < layers[b].ID
		})
	}

	rounds := 0
	converged := false
	for round := 0; round < s.cfg.MaxRounds; round++ {
		writes := 0
		for i := range states {
			state := &states[i]
			for state.next < len(state.layers) && state.baseSet &&
				!keyGreater(state.layers[state.next], state.base) {
				state.next++
			}
			if state.next >= len(state.layers) {
				continue
			}

			layer := state.layers[state.next]
			state.history = append(state.history, layer)
			state.base = layer
			state.baseSet = true
			state.next++
			writes++
		}
		if writes == 0 {
			converged = true
			break
		}
		rounds++
	}

	pixels := make([]PixelPeel, len(states))
	peeled := 0
	for i := range states {
		state := &states[i]
		pixels[i].X = state.x
		pixels[i].Y = state.y
		pixels[i].Layers = len(state.history)

		transmittance := 1.0
		for _, layer := range state.history {
			pixels[i].Color += layer.Color * layer.Alpha * transmittance
			transmittance *= 1 - layer.Alpha
		}
		pixels[i].Alpha = 1 - transmittance
		peeled += len(state.history)
	}

	result := PeelResult{
		FrameID:      s.frameID,
		Width:        s.width,
		Height:       s.height,
		Pixels:       pixels,
		Rounds:       rounds,
		Converged:    converged,
		LayersPeeled: peeled,
	}

	s.current = result
	s.hasCurrent = true
	s.pending = nil
	s.stats.Frames++
	s.stats.RoundsRun += result.Rounds
	s.stats.LayersPeeled += result.LayersPeeled
	s.stats.LayersDropped += totalLayers - peeled
	if converged {
		s.stats.EarlyStops++
	}
	return clonePeelResult(result), nil
}

// Current returns the most recently committed frame.
func (s *DepthPeelScheduler) Current() (PeelResult, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasCurrent {
		return PeelResult{}, false
	}
	return clonePeelResult(s.current), true
}

// PendingLayers returns how many layers are waiting to be peeled.
func (s *DepthPeelScheduler) PendingLayers() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pending)
}

// FrameID returns the identifier of the current frame.
func (s *DepthPeelScheduler) FrameID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frameID
}

// Stats reports frames, rounds, peeled layers, dropped layers and stops.
func (s *DepthPeelScheduler) Stats() PeelStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Snapshot exports config, frame, pending layers, current result and stats.
func (s *DepthPeelScheduler) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := peelSnapshot{
		Version:    snapshotVersion,
		Config:     s.cfg,
		HasFrame:   s.hasFrame,
		FrameID:    s.frameID,
		Width:      s.width,
		Height:     s.height,
		Pending:    append([]Layer(nil), s.pending...),
		SeenIDs:    make([]int, 0, len(s.seenIDs)),
		Current:    clonePeelResult(s.current),
		HasCurrent: s.hasCurrent,
		Stats:      s.stats,
	}
	for id := range s.seenIDs {
		state.SeenIDs = append(state.SeenIDs, id)
	}
	sort.Ints(state.SeenIDs)

	var encoded bytes.Buffer
	if err := gob.NewEncoder(&encoded).Encode(state); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded.Bytes())
	payload := make([]byte, 0, len(snapshotMagic)+len(digest)+encoded.Len())
	payload = append(payload, snapshotMagic...)
	payload = append(payload, digest[:]...)
	payload = append(payload, encoded.Bytes()...)
	return payload, nil
}

// Restore replaces the whole scheduler state from a snapshot.
func (s *DepthPeelScheduler) Restore(data []byte) error {
	headerSize := len(snapshotMagic) + sha256.Size
	if len(data) < headerSize || !bytes.HasPrefix(data, []byte(snapshotMagic)) {
		return ErrBadSnapshot
	}
	digest := data[len(snapshotMagic):headerSize]
	encoded := data[headerSize:]
	actual := sha256.Sum256(encoded)
	if !bytes.Equal(digest, actual[:]) {
		return ErrBadSnapshot
	}

	var state peelSnapshot
	reader := bytes.NewReader(encoded)
	if err := gob.NewDecoder(reader).Decode(&state); err != nil {
		return ErrBadSnapshot
	}
	if reader.Len() != 0 {
		return ErrBadSnapshot
	}
	if !validSnapshot(state) {
		return ErrBadSnapshot
	}

	seenIDs := make(map[int]struct{}, len(state.SeenIDs))
	for _, id := range state.SeenIDs {
		if id <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := seenIDs[id]; exists {
			return ErrBadSnapshot
		}
		seenIDs[id] = struct{}{}
	}
	pendingIDs := make(map[int]struct{}, len(state.Pending))
	for _, layer := range state.Pending {
		if _, exists := pendingIDs[layer.ID]; exists {
			return ErrBadSnapshot
		}
		if _, exists := seenIDs[layer.ID]; !exists {
			return ErrBadSnapshot
		}
		pendingIDs[layer.ID] = struct{}{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = state.Config
	s.hasFrame = state.HasFrame
	s.frameID = state.FrameID
	s.width = state.Width
	s.height = state.Height
	s.pending = state.Pending
	s.seenIDs = seenIDs
	s.current = state.Current
	s.hasCurrent = state.HasCurrent
	s.stats = state.Stats
	return nil
}

// Reset drops the frame, layers, result and stats but keeps the config.
func (s *DepthPeelScheduler) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hasFrame = false
	s.frameID = 0
	s.width = 0
	s.height = 0
	s.pending = nil
	s.seenIDs = nil
	s.current = PeelResult{}
	s.hasCurrent = false
	s.stats = PeelStats{}
}

const snapshotMagic = "GSB-PEEL-SNAPSHOT-V1\n"

const snapshotVersion = 1

type peelSnapshot struct {
	Version    int
	Config     PeelConfig
	HasFrame   bool
	FrameID    int
	Width      int
	Height     int
	Pending    []Layer
	SeenIDs    []int
	Current    PeelResult
	HasCurrent bool
	Stats      PeelStats
}

type pixelLayers struct {
	x, y    int
	layers  []Layer
	history []Layer
	next    int
	base    Layer
	baseSet bool
}

func (s *DepthPeelScheduler) validLayer(layer Layer) bool {
	return validLayerAt(layer, s.width, s.height)
}

func keyGreater(layer, base Layer) bool {
	return layer.Depth > base.Depth ||
		(layer.Depth == base.Depth && layer.Sequence > base.Sequence)
}

func clonePeelResult(result PeelResult) PeelResult {
	clone := result
	clone.Pixels = append([]PixelPeel(nil), result.Pixels...)
	return clone
}

func validSnapshot(state peelSnapshot) bool {
	if state.Version != snapshotVersion {
		return false
	}
	if state.HasFrame {
		if state.FrameID < 0 || state.Width <= 0 || state.Height <= 0 {
			return false
		}
		if state.Config.MaxPixels <= 0 || state.Width > state.Config.MaxPixels/state.Height {
			return false
		}
		if len(state.Pending) > 0 && len(state.Pending) > state.Config.MaxLayers {
			return false
		}
		for _, layer := range state.Pending {
			if !validLayerAt(layer, state.Width, state.Height) {
				return false
			}
		}
	} else if state.FrameID != 0 || state.Width != 0 || state.Height != 0 || len(state.Pending) != 0 {
		return false
	}

	if state.HasCurrent {
		if state.Current.FrameID < 0 || state.Current.Width <= 0 || state.Current.Height <= 0 ||
			len(state.Current.Pixels) != pixelCount(state.Current.Width, state.Current.Height) {
			return false
		}
		for i, pixel := range state.Current.Pixels {
			if pixel.X != i%state.Current.Width || pixel.Y != i/state.Current.Width {
				return false
			}
		}
	}
	if state.Stats.Frames < 0 || state.Stats.RoundsRun < 0 || state.Stats.LayersPeeled < 0 ||
		state.Stats.LayersDropped < 0 || state.Stats.EarlyStops < 0 {
		return false
	}
	return true
}

func validLayerAt(layer Layer, width, height int) bool {
	return layer.ID > 0 &&
		layer.X >= 0 && layer.X < width &&
		layer.Y >= 0 && layer.Y < height &&
		layer.Depth >= 0 && !math.IsNaN(layer.Depth) && !math.IsInf(layer.Depth, 0) &&
		layer.Alpha >= 0 && layer.Alpha <= 1 && !math.IsNaN(layer.Alpha) &&
		layer.Sequence >= 0
}

func pixelCount(width, height int) int {
	if width <= 0 || height <= 0 || width > int(^uint(0)>>1)/height {
		return -1
	}
	return width * height
}
