package task

import (
	"errors"
	"sync"
)

// errNotImplemented is reported by every entry point whose histogram clipping,
// table generation or bilinear sampling behaviour is still missing.
var errNotImplemented = errors.New("not implemented")

// Errors reported while mapping one luma plane through tile histograms.
var (
	ErrInvalidConfig = errors.New("invalid clahe config")
	ErrInvalidFrame  = errors.New("invalid luma frame")
	ErrFrameOrder    = errors.New("frame id out of order")
	ErrFramePending  = errors.New("previous frame still pending")
	ErrNoFrame       = errors.New("no frame submitted")
	ErrBadSnapshot   = errors.New("malformed clahe snapshot")
)

// ClaheConfig describes the tile grid, the clipping limit and the per-call
// tile budget. A zero ClipLimit disables equalization.
type ClaheConfig struct {
	TilesX     int
	TilesY     int
	ClipLimit  int
	TileBudget int
}

// LumaPlane carries one brightness plane with its frame number.
type LumaPlane struct {
	FrameID int
	Width   int
	Height  int
	Pixels  []byte
}

// TileRect is the pixel extent of one tile inside the frame.
type TileRect struct {
	X int
	Y int
	W int
	H int
}

// ClaheResult is the equalized plane of the most recently sealed frame.
type ClaheResult struct {
	FrameID int
	Width   int
	Height  int
	Pixels  []byte
	Tiles   int
	Sealed  bool
}

// ClaheStats reports frame and tile progress.
type ClaheStats struct {
	Frames    int
	Sealed    int
	Tiles     int
	Remaining int
}

// ClaheTileMapper owns the tile histograms, the redistributed counts, the per
// tile mapping tables and the tile cursor of the frame in flight.
type ClaheTileMapper struct {
	cfg ClaheConfig
	mu  sync.Mutex
}

// NewClaheTileMapper builds a mapper for the given tile grid and budget. The
// configuration is validated when the first frame is submitted.
func NewClaheTileMapper(cfg ClaheConfig) *ClaheTileMapper {
	return &ClaheTileMapper{cfg: cfg}
}

// Config returns the limits the mapper was built with.
func (m *ClaheTileMapper) Config() ClaheConfig {
	return m.cfg
}

// SubmitFrame registers a new luma frame and processes at most TileBudget
// tiles in row-major order.
func (m *ClaheTileMapper) SubmitFrame(frame LumaPlane) error {
	return errNotImplemented
}

// ContinueFrame processes at most TileBudget more tiles of the frame in
// flight and seals it once every tile has been counted.
func (m *ClaheTileMapper) ContinueFrame() error {
	return errNotImplemented
}

// Output returns the equalized plane of the most recently sealed frame. It is
// unchanged while a frame is still being processed.
func (m *ClaheTileMapper) Output() ClaheResult {
	return ClaheResult{}
}

// TileRect returns the pixel extent of one tile of the last sealed frame.
func (m *ClaheTileMapper) TileRect(tx, ty int) (TileRect, bool) {
	return TileRect{}, false
}

// TileTable returns the 256 entry mapping table of one tile of the last sealed
// frame.
func (m *ClaheTileMapper) TileTable(tx, ty int) ([256]byte, bool) {
	return [256]byte{}, false
}

// Sample returns the equalized value of one pixel of the last sealed frame,
// interpolated between the four surrounding tile tables.
func (m *ClaheTileMapper) Sample(x, y int) (byte, bool) {
	return 0, false
}

// Pending reports whether the frame in flight still has tiles to count.
func (m *ClaheTileMapper) Pending() bool {
	return false
}

// TilesDone returns how many tiles of the current frame have been counted.
func (m *ClaheTileMapper) TilesDone() int {
	return 0
}

// Stats reports submitted frames, sealed frames, counted tiles and tiles still
// remaining in the frame in flight.
func (m *ClaheTileMapper) Stats() ClaheStats {
	return ClaheStats{}
}

// Snapshot exports the configuration, the frame in flight, the tile cursor,
// the mapping tables and the last sealed output.
func (m *ClaheTileMapper) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole mapper state from a snapshot.
func (m *ClaheTileMapper) Restore(data []byte) error {
	return errNotImplemented
}
