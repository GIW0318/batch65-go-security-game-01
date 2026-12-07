package task

import (
	"bytes"
	"encoding/gob"
	"errors"
	"fmt"
	"sync"
)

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

const (
	claheBinCount    = 256
	claheSnapshotV1  = "CLAHETILE-SNAPSHOT-V1\n"
	claheSnapshotVer = 1
)

// inFlightFrame is the frame currently being counted tile by tile. Its
// tables slice holds the mapping tables of the tiles already processed;
// table index i is valid exactly when i < done.
type inFlightFrame struct {
	frameID int
	width   int
	height  int
	pixels  []byte
	done    int
	rects   []TileRect
	tables  [][claheBinCount]byte
}

// sealedFrame is the most recently completed frame together with the source
// plane needed to index its tile tables during bilinear sampling.
type sealedFrame struct {
	frameID int
	width   int
	height  int
	tiles   int
	source  []byte
	pixels  []byte
	rects   []TileRect
	tables  [][claheBinCount]byte
}

// snapshotPayload is the versioned, self-contained on-the-wire state.
type snapshotPayload struct {
	Version int
	Config  ClaheConfig

	HaveLastID      bool
	LastFrameID     int
	FramesSubmitted int
	FramesSealed    int
	TilesCounted    int

	HasCurrent bool
	CurFrameID int
	CurWidth   int
	CurHeight  int
	CurPixels  []byte
	CurDone    int
	CurTables  [][claheBinCount]byte

	HasSealed     bool
	SealedFrameID int
	SealedWidth   int
	SealedHeight  int
	SealedTiles   int
	SealedSource  []byte
	SealedPixels  []byte
	SealedTables  [][claheBinCount]byte
}

// ClaheTileMapper owns the tile histograms, the redistributed counts, the per
// tile mapping tables and the tile cursor of the frame in flight.
type ClaheTileMapper struct {
	cfg ClaheConfig
	mu  sync.Mutex

	lastFrameID int
	haveLastID  bool

	framesSubmitted int
	framesSealed    int
	tilesCounted    int

	current *inFlightFrame
	sealed  *sealedFrame
}

// NewClaheTileMapper builds a mapper for the given tile grid and budget. The
// configuration is validated when the first frame is submitted.
func NewClaheTileMapper(cfg ClaheConfig) *ClaheTileMapper {
	return &ClaheTileMapper{cfg: cfg}
}

// Config returns the limits the mapper was built with.
func (m *ClaheTileMapper) Config() ClaheConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

func validateConfig(cfg ClaheConfig) error {
	if cfg.TilesX <= 0 || cfg.TilesY <= 0 || cfg.TileBudget <= 0 || cfg.ClipLimit < 0 {
		return ErrInvalidConfig
	}
	return nil
}

func validateFrame(frame LumaPlane, cfg ClaheConfig) error {
	if frame.Width < cfg.TilesX || frame.Height < cfg.TilesY {
		return ErrInvalidFrame
	}
	if len(frame.Pixels) != frame.Width*frame.Height {
		return ErrInvalidFrame
	}
	return nil
}

// tileRectFor computes the tile extent with truncating (floor) integer
// division, never rounding.
func tileRectFor(width, height, tilesX, tilesY, tx, ty int) TileRect {
	x0 := tx * width / tilesX
	x1 := (tx + 1) * width / tilesX
	y0 := ty * height / tilesY
	y1 := (ty + 1) * height / tilesY
	return TileRect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func identityTable() [claheBinCount]byte {
	var table [claheBinCount]byte
	for value := 0; value < claheBinCount; value++ {
		table[value] = byte(value)
	}
	return table
}

// buildTileTable clips every histogram bucket above clipLimit, redistributes
// the clipped remainder evenly across all 256 buckets (the non-divisible
// tail is handed out one unit at a time starting at bucket zero) and then
// derives the CDF mapping. A zero clip limit or a uniform tile yields the
// identity table. No second clipping pass is performed after redistribution.
func buildTileTable(pixels []byte, width int, rect TileRect, clipLimit int) [claheBinCount]byte {
	if clipLimit == 0 {
		return identityTable()
	}

	var histogram [claheBinCount]int
	firstValue := -1
	uniform := true
	for y := rect.Y; y < rect.Y+rect.H; y++ {
		rowOffset := y * width
		for x := rect.X; x < rect.X+rect.W; x++ {
			value := int(pixels[rowOffset+x])
			histogram[value]++
			if firstValue == -1 {
				firstValue = value
			} else if value != firstValue {
				uniform = false
			}
		}
	}
	if uniform {
		return identityTable()
	}

	remainder := 0
	for bucket := 0; bucket < claheBinCount; bucket++ {
		if histogram[bucket] > clipLimit {
			remainder += histogram[bucket] - clipLimit
			histogram[bucket] = clipLimit
		}
	}

	baseShare := remainder / claheBinCount
	extraShare := remainder % claheBinCount
	for bucket := 0; bucket < claheBinCount; bucket++ {
		histogram[bucket] += baseShare
	}
	for bucket := 0; bucket < extraShare; bucket++ {
		histogram[bucket]++
	}

	pixelCount := rect.W * rect.H
	var table [claheBinCount]byte
	cumulative := 0
	for value := 0; value < claheBinCount; value++ {
		cumulative += histogram[value]
		table[value] = byte(cumulative * 255 / pixelCount)
	}
	return table
}

// sampleTilePixel performs the fixed-order four-table bilinear lookup. The
// horizontal/vertical fractions are the remainders of x*tilesX/width and
// y*tilesY/height; out-of-range neighbour tile indices are clamped to the
// nearest legal tile while the fractional weights are kept and are not
// renormalised. The four product weights sum to width*height.
func sampleTilePixel(tables [][claheBinCount]byte, tilesX, tilesY, width, height int, source []byte, x, y int) byte {
	input := int(source[y*width+x])

	horizontalPosition := x * tilesX
	tileX := horizontalPosition / width
	weightX := horizontalPosition % width

	verticalPosition := y * tilesY
	tileY := verticalPosition / height
	weightY := verticalPosition % height

	leftX := clampInt(tileX, 0, tilesX-1)
	rightX := clampInt(tileX+1, 0, tilesX-1)
	topY := clampInt(tileY, 0, tilesY-1)
	bottomY := clampInt(tileY+1, 0, tilesY-1)

	topLeft := tables[topY*tilesX+leftX][input]
	topRight := tables[topY*tilesX+rightX][input]
	bottomLeft := tables[bottomY*tilesX+leftX][input]
	bottomRight := tables[bottomY*tilesX+rightX][input]

	weightTopLeft := (width - weightX) * (height - weightY)
	weightTopRight := weightX * (height - weightY)
	weightBottomLeft := (width - weightX) * weightY
	weightBottomRight := weightX * weightY

	numerator := int(topLeft)*weightTopLeft +
		int(topRight)*weightTopRight +
		int(bottomLeft)*weightBottomLeft +
		int(bottomRight)*weightBottomRight

	return byte(numerator / (width * height))
}

func cloneTables(tables [][claheBinCount]byte) [][claheBinCount]byte {
	if tables == nil {
		return nil
	}
	cloned := make([][claheBinCount]byte, len(tables))
	copy(cloned, tables)
	return cloned
}

// processLocked counts up to budget tiles of the frame in flight in
// row-major order and seals the frame once every tile has been counted.
// The caller must hold m.mu.
func (m *ClaheTileMapper) processLocked(budget int) {
	frame := m.current
	tileCount := m.cfg.TilesX * m.cfg.TilesY
	quota := budget
	if remaining := tileCount - frame.done; quota > remaining {
		quota = remaining
	}
	for offset := 0; offset < quota; offset++ {
		index := frame.done
		frame.tables[index] = buildTileTable(frame.pixels, frame.width, frame.rects[index], m.cfg.ClipLimit)
		frame.done++
		m.tilesCounted++
	}
	if frame.done == tileCount {
		m.sealLocked()
	}
}

// sealLocked builds the output plane from the completed tables and publishes
// it as the most recently sealed frame. The caller must hold m.mu.
func (m *ClaheTileMapper) sealLocked() {
	frame := m.current
	tileCount := m.cfg.TilesX * m.cfg.TilesY

	output := make([]byte, frame.width*frame.height)
	for y := 0; y < frame.height; y++ {
		for x := 0; x < frame.width; x++ {
			output[y*frame.width+x] = sampleTilePixel(
				frame.tables, m.cfg.TilesX, m.cfg.TilesY,
				frame.width, frame.height, frame.pixels, x, y,
			)
		}
	}

	m.sealed = &sealedFrame{
		frameID: frame.frameID,
		width:   frame.width,
		height:  frame.height,
		tiles:   tileCount,
		source:  append([]byte(nil), frame.pixels...),
		pixels:  output,
		rects:   append([]TileRect(nil), frame.rects...),
		tables:  cloneTables(frame.tables),
	}
	m.framesSealed++
}

// SubmitFrame registers a new luma frame and processes at most TileBudget
// tiles in row-major order.
func (m *ClaheTileMapper) SubmitFrame(frame LumaPlane) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := validateConfig(m.cfg); err != nil {
		return err
	}
	if err := validateFrame(frame, m.cfg); err != nil {
		return err
	}

	tileCount := m.cfg.TilesX * m.cfg.TilesY
	if m.current != nil && m.current.done < tileCount {
		return ErrFramePending
	}
	if m.haveLastID && frame.FrameID <= m.lastFrameID {
		return ErrFrameOrder
	}

	rects := make([]TileRect, tileCount)
	for ty := 0; ty < m.cfg.TilesY; ty++ {
		for tx := 0; tx < m.cfg.TilesX; tx++ {
			rects[ty*m.cfg.TilesX+tx] = tileRectFor(
				frame.Width, frame.Height, m.cfg.TilesX, m.cfg.TilesY, tx, ty,
			)
		}
	}

	m.current = &inFlightFrame{
		frameID: frame.FrameID,
		width:   frame.Width,
		height:  frame.Height,
		pixels:  append([]byte(nil), frame.Pixels...),
		rects:   rects,
		tables:  make([][claheBinCount]byte, tileCount),
	}
	m.lastFrameID = frame.FrameID
	m.haveLastID = true
	m.framesSubmitted++

	m.processLocked(m.cfg.TileBudget)
	return nil
}

// ContinueFrame processes at most TileBudget more tiles of the frame in
// flight and seals it once every tile has been counted.
func (m *ClaheTileMapper) ContinueFrame() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.current == nil {
		return ErrNoFrame
	}
	tileCount := m.cfg.TilesX * m.cfg.TilesY
	if m.current.done >= tileCount {
		return nil
	}
	m.processLocked(m.cfg.TileBudget)
	return nil
}

// Output returns the equalized plane of the most recently sealed frame. It
// is unchanged while a frame is still being processed.
func (m *ClaheTileMapper) Output() ClaheResult {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.sealed == nil {
		return ClaheResult{}
	}
	return ClaheResult{
		FrameID: m.sealed.frameID,
		Width:   m.sealed.width,
		Height:  m.sealed.height,
		Pixels:  append([]byte(nil), m.sealed.pixels...),
		Tiles:   m.sealed.tiles,
		Sealed:  true,
	}
}

// TileRect returns the pixel extent of one tile of the frame in flight (the
// most recently submitted frame, which is the sealed frame once processing
// completes). Out-of-range column or row indices report false.
func (m *ClaheTileMapper) TileRect(tx, ty int) (TileRect, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if tx < 0 || ty < 0 || tx >= m.cfg.TilesX || ty >= m.cfg.TilesY {
		return TileRect{}, false
	}
	index := ty*m.cfg.TilesX + tx
	if m.current != nil && index < len(m.current.rects) {
		return m.current.rects[index], true
	}
	if m.sealed != nil && index < len(m.sealed.rects) {
		return m.sealed.rects[index], true
	}
	return TileRect{}, false
}

// TileTable returns the 256 entry mapping table of one tile. Tiles already
// counted for the frame in flight use the new table; tiles not yet counted
// keep the previous sealed frame's table.
func (m *ClaheTileMapper) TileTable(tx, ty int) ([256]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if tx < 0 || ty < 0 || tx >= m.cfg.TilesX || ty >= m.cfg.TilesY {
		return [256]byte{}, false
	}
	index := ty*m.cfg.TilesX + tx
	if m.current != nil && index < m.current.done {
		return m.current.tables[index], true
	}
	if m.sealed != nil && index < len(m.sealed.tables) {
		return m.sealed.tables[index], true
	}
	return [256]byte{}, false
}

// Sample returns the equalized value of one pixel of the last sealed frame,
// interpolated between the four surrounding tile tables.
func (m *ClaheTileMapper) Sample(x, y int) (byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.sealed == nil {
		return 0, false
	}
	sealed := m.sealed
	if x < 0 || y < 0 || x >= sealed.width || y >= sealed.height {
		return 0, false
	}
	value := sampleTilePixel(
		sealed.tables, m.cfg.TilesX, m.cfg.TilesY,
		sealed.width, sealed.height, sealed.source, x, y,
	)
	return value, true
}

// Pending reports whether the frame in flight still has tiles to count.
func (m *ClaheTileMapper) Pending() bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.current == nil {
		return false
	}
	return m.current.done < m.cfg.TilesX*m.cfg.TilesY
}

// TilesDone returns how many tiles of the current frame have been counted.
func (m *ClaheTileMapper) TilesDone() int {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.current == nil {
		return 0
	}
	return m.current.done
}

// Stats reports submitted frames, sealed frames, counted tiles and tiles
// still remaining in the frame in flight.
func (m *ClaheTileMapper) Stats() ClaheStats {
	m.mu.Lock()
	defer m.mu.Unlock()

	stats := ClaheStats{
		Frames: m.framesSubmitted,
		Sealed: m.framesSealed,
		Tiles:  m.tilesCounted,
	}
	if m.current != nil {
		tileCount := m.cfg.TilesX * m.cfg.TilesY
		if m.current.done < tileCount {
			stats.Remaining = tileCount - m.current.done
		}
	}
	return stats
}

// Snapshot exports the configuration, the frame in flight, the tile cursor,
// the mapping tables and the last sealed output.
func (m *ClaheTileMapper) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	payload := snapshotPayload{
		Version:         claheSnapshotVer,
		Config:          m.cfg,
		HaveLastID:      m.haveLastID,
		LastFrameID:     m.lastFrameID,
		FramesSubmitted: m.framesSubmitted,
		FramesSealed:    m.framesSealed,
		TilesCounted:    m.tilesCounted,
	}

	if m.current != nil {
		payload.HasCurrent = true
		payload.CurFrameID = m.current.frameID
		payload.CurWidth = m.current.width
		payload.CurHeight = m.current.height
		payload.CurPixels = append([]byte(nil), m.current.pixels...)
		payload.CurDone = m.current.done
		payload.CurTables = cloneTables(m.current.tables)
	}
	if m.sealed != nil {
		payload.HasSealed = true
		payload.SealedFrameID = m.sealed.frameID
		payload.SealedWidth = m.sealed.width
		payload.SealedHeight = m.sealed.height
		payload.SealedTiles = m.sealed.tiles
		payload.SealedSource = append([]byte(nil), m.sealed.source...)
		payload.SealedPixels = append([]byte(nil), m.sealed.pixels...)
		payload.SealedTables = cloneTables(m.sealed.tables)
	}

	var buffer bytes.Buffer
	buffer.WriteString(claheSnapshotV1)
	encoder := gob.NewEncoder(&buffer)
	if err := encoder.Encode(&payload); err != nil {
		return nil, fmt.Errorf("encode clahe snapshot: %w", err)
	}
	return buffer.Bytes(), nil
}

func validateSnapshotPayload(payload *snapshotPayload) error {
	if payload.Version != claheSnapshotVer {
		return errors.New("unsupported snapshot version")
	}
	if err := validateConfig(payload.Config); err != nil {
		return err
	}
	tileCount := payload.Config.TilesX * payload.Config.TilesY
	if tileCount <= 0 || tileCount > (1<<20) {
		return errors.New("snapshot tile grid out of range")
	}
	if payload.HasCurrent {
		if payload.CurWidth < payload.Config.TilesX || payload.CurHeight < payload.Config.TilesY {
			return errors.New("snapshot current frame geometry invalid")
		}
		if len(payload.CurPixels) != payload.CurWidth*payload.CurHeight {
			return errors.New("snapshot current pixels length mismatch")
		}
		if payload.CurDone < 0 || payload.CurDone > tileCount {
			return errors.New("snapshot tile cursor out of range")
		}
		if len(payload.CurTables) != tileCount {
			return errors.New("snapshot current tables length mismatch")
		}
	}
	if payload.HasSealed {
		if payload.SealedWidth < payload.Config.TilesX || payload.SealedHeight < payload.Config.TilesY {
			return errors.New("snapshot sealed frame geometry invalid")
		}
		planeLength := payload.SealedWidth * payload.SealedHeight
		if len(payload.SealedSource) != planeLength || len(payload.SealedPixels) != planeLength {
			return errors.New("snapshot sealed plane length mismatch")
		}
		if payload.SealedTiles != tileCount || len(payload.SealedTables) != tileCount {
			return errors.New("snapshot sealed tables length mismatch")
		}
	}
	return nil
}

func rectsForSnapshot(width, height int, cfg ClaheConfig) []TileRect {
	tileCount := cfg.TilesX * cfg.TilesY
	rects := make([]TileRect, tileCount)
	for ty := 0; ty < cfg.TilesY; ty++ {
		for tx := 0; tx < cfg.TilesX; tx++ {
			rects[ty*cfg.TilesX+tx] = tileRectFor(width, height, cfg.TilesX, cfg.TilesY, tx, ty)
		}
	}
	return rects
}

// Restore replaces the whole mapper state from a snapshot. Empty or
// unrecognised payloads return ErrBadSnapshot and leave the current state
// untouched.
func (m *ClaheTileMapper) Restore(data []byte) error {
	if len(data) == 0 || !bytes.HasPrefix(data, []byte(claheSnapshotV1)) {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	decoder := gob.NewDecoder(bytes.NewReader(data[len(claheSnapshotV1):]))
	if err := decoder.Decode(&payload); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshotPayload(&payload); err != nil {
		return ErrBadSnapshot
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.cfg = payload.Config
	m.haveLastID = payload.HaveLastID
	m.lastFrameID = payload.LastFrameID
	m.framesSubmitted = payload.FramesSubmitted
	m.framesSealed = payload.FramesSealed
	m.tilesCounted = payload.TilesCounted

	if payload.HasCurrent {
		tables := make([][claheBinCount]byte, payload.Config.TilesX*payload.Config.TilesY)
		copy(tables, payload.CurTables)
		m.current = &inFlightFrame{
			frameID: payload.CurFrameID,
			width:   payload.CurWidth,
			height:  payload.CurHeight,
			pixels:  append([]byte(nil), payload.CurPixels...),
			done:    payload.CurDone,
			rects:   rectsForSnapshot(payload.CurWidth, payload.CurHeight, payload.Config),
			tables:  tables,
		}
	} else {
		m.current = nil
	}

	if payload.HasSealed {
		tables := make([][claheBinCount]byte, payload.Config.TilesX*payload.Config.TilesY)
		copy(tables, payload.SealedTables)
		m.sealed = &sealedFrame{
			frameID: payload.SealedFrameID,
			width:   payload.SealedWidth,
			height:  payload.SealedHeight,
			tiles:   payload.SealedTiles,
			source:  append([]byte(nil), payload.SealedSource...),
			pixels:  append([]byte(nil), payload.SealedPixels...),
			rects:   rectsForSnapshot(payload.SealedWidth, payload.SealedHeight, payload.Config),
			tables:  tables,
		}
	} else {
		m.sealed = nil
	}
	return nil
}
