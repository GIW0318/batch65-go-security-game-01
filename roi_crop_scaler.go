package task

import (
	"encoding/json"
	"errors"
	"sync"
)

const (
	roiSnapshotMagic   = "gsb/batch65-go-game-av-06/roi-crop-scaler"
	roiSnapshotVersion = 1
)

// Errors reported while planning and producing one cropped frame.
var (
	ErrInvalidConfig = errors.New("invalid roi config")
	ErrInvalidRect   = errors.New("invalid crop rect")
	ErrInvalidFrame  = errors.New("invalid frame planes")
	ErrFrameOrder    = errors.New("frame id out of order")
	ErrFramePending  = errors.New("previous frame still pending")
	ErrNoFrame       = errors.New("no frame submitted")
	ErrBadSnapshot   = errors.New("malformed roi snapshot")
)

// RoiConfig bounds one scaler instance. TargetWidth and TargetHeight are the
// output dimensions; RowBudget is the maximum number of output rows a single
// submit or continue call may produce.
type RoiConfig struct {
	TargetWidth  int
	TargetHeight int
	RowBudget    int
}

// RoiRect is the requested region of interest in luma coordinates. Negative
// offsets are allowed and are clamped against the real frame.
type RoiRect struct {
	X int
	Y int
	W int
	H int
}

// FramePlanes carries one source frame with a 4:2:0 luma/chroma layout.
type FramePlanes struct {
	FrameID int
	Width   int
	Height  int
	Luma    []byte
	Cb      []byte
	Cr      []byte
}

// RoiOutput is the scaled result of one frame, together with the aligned
// source region and the number of rows produced so far.
type RoiOutput struct {
	FrameID int
	Width   int
	Height  int
	Luma    []byte
	Cb      []byte
	Cr      []byte
	Source  RoiRect
	Rows    int
	Invalid bool
}

// RoiStats reports how much of the stream has been produced.
type RoiStats struct {
	Frames        int
	Sealed        int
	RowsProduced  int
	InvalidFrames int
	ROIUpdates    int
}

// RoiCropScaler owns the crop rectangle, the chroma-aligned source region and
// the horizontal/vertical scaling phases of the frame in flight.
type RoiCropScaler struct {
	mu sync.Mutex

	cfg    RoiConfig
	roi    RoiRect
	roiSet bool

	lastFrameID  int
	hasLastFrame bool
	hasFrame     bool
	frame        FramePlanes
	source       RoiRect
	invalid      bool
	rowsDone     int
	pending      bool
	output       RoiOutput
	stats        RoiStats
}

type roiSnapshot struct {
	Magic        string      `json:"magic"`
	Version      int         `json:"version"`
	Config       RoiConfig   `json:"config"`
	ROI          RoiRect     `json:"roi"`
	ROISet       bool        `json:"roi_set"`
	LastFrameID  int         `json:"last_frame_id"`
	HasLastFrame bool        `json:"has_last_frame"`
	HasFrame     bool        `json:"has_frame"`
	Frame        FramePlanes `json:"frame"`
	Source       RoiRect     `json:"source"`
	Invalid      bool        `json:"invalid"`
	RowsDone     int         `json:"rows_done"`
	Pending      bool        `json:"pending"`
	Output       RoiOutput   `json:"output"`
	Stats        RoiStats    `json:"stats"`
}

// NewRoiCropScaler builds a scaler for the given output dimensions and row
// budget. The configuration is validated when the first frame is submitted.
func NewRoiCropScaler(cfg RoiConfig) *RoiCropScaler {
	return &RoiCropScaler{cfg: cfg}
}

// Config returns the limits the scaler was built with.
func (s *RoiCropScaler) Config() RoiConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// SetROI replaces the requested crop rectangle. Width and height must be
// positive; negative offsets are kept and clamped later.
func (s *RoiCropScaler) SetROI(rect RoiRect) error {
	if rect.W <= 0 || rect.H <= 0 {
		return ErrInvalidRect
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.roi = rect
	s.roiSet = true
	s.stats.ROIUpdates++
	return nil
}

// ROI returns the rectangle that was set last, or the zero rectangle when no
// rectangle has been set and the whole frame is used.
func (s *RoiCropScaler) ROI() RoiRect {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.roi
}

// AlignSource clamps the requested rectangle inside a frame of the given size
// and rounds it to complete 4:2:0 chroma blocks. It reports false when the
// clamped region is empty.
func (s *RoiCropScaler) AlignSource(width, height int) (RoiRect, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	requested := s.roi
	if !s.roiSet {
		requested = RoiRect{X: 0, Y: 0, W: width, H: height}
	}
	return alignROIRect(requested, width, height)
}

// SubmitFrame registers a new source frame, aligns the crop rectangle and
// produces at most RowBudget output rows.
func (s *RoiCropScaler) SubmitFrame(frame FramePlanes) (RoiOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !validRoiConfig(s.cfg) {
		return RoiOutput{}, ErrInvalidConfig
	}
	if err := validateFramePlanes(frame); err != nil {
		return RoiOutput{}, err
	}
	if s.pending {
		return RoiOutput{}, ErrFramePending
	}
	if s.hasLastFrame && frame.FrameID <= s.lastFrameID {
		return RoiOutput{}, ErrFrameOrder
	}

	s.frame = cloneFramePlanes(frame)
	s.hasFrame = true
	s.lastFrameID = frame.FrameID
	s.hasLastFrame = true
	s.stats.Frames++

	requested := s.roi
	if !s.roiSet {
		requested = RoiRect{X: 0, Y: 0, W: frame.Width, H: frame.Height}
	}
	source, ok := alignROIRect(requested, frame.Width, frame.Height)

	outputChromaWidth := chromaDimension(s.cfg.TargetWidth)
	outputChromaHeight := chromaDimension(s.cfg.TargetHeight)

	if !ok {
		s.source = RoiRect{}
		s.invalid = true
		s.rowsDone = s.cfg.TargetHeight
		s.pending = false
		s.output = RoiOutput{
			FrameID: frame.FrameID,
			Width:   s.cfg.TargetWidth,
			Height:  s.cfg.TargetHeight,
			Luma:    make([]byte, s.cfg.TargetWidth*s.cfg.TargetHeight),
			Cb:      make([]byte, outputChromaWidth*outputChromaHeight),
			Cr:      make([]byte, outputChromaWidth*outputChromaHeight),
			Source:  RoiRect{},
			Rows:    s.cfg.TargetHeight,
			Invalid: true,
		}
		s.stats.Sealed++
		s.stats.InvalidFrames++
		return cloneRoiOutput(s.output), nil
	}

	lumaBuffer := s.output.Luma
	if len(lumaBuffer) != s.cfg.TargetWidth*s.cfg.TargetHeight {
		lumaBuffer = make([]byte, s.cfg.TargetWidth*s.cfg.TargetHeight)
	}
	cbBuffer := s.output.Cb
	if len(cbBuffer) != outputChromaWidth*outputChromaHeight {
		cbBuffer = make([]byte, outputChromaWidth*outputChromaHeight)
	}
	crBuffer := s.output.Cr
	if len(crBuffer) != outputChromaWidth*outputChromaHeight {
		crBuffer = make([]byte, outputChromaWidth*outputChromaHeight)
	}

	s.source = source
	s.invalid = false
	s.rowsDone = 0
	s.pending = true
	s.output = RoiOutput{
		FrameID: frame.FrameID,
		Width:   s.cfg.TargetWidth,
		Height:  s.cfg.TargetHeight,
		Luma:    lumaBuffer,
		Cb:      cbBuffer,
		Cr:      crBuffer,
		Source:  source,
		Rows:    0,
		Invalid: false,
	}

	s.produceRowsLocked(s.cfg.RowBudget)
	return cloneRoiOutput(s.output), nil
}

// ContinueFrame produces the next RowBudget output rows of the frame that is
// still in flight. A completed frame is idempotently reported again.
func (s *RoiCropScaler) ContinueFrame() (RoiOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.hasFrame {
		return RoiOutput{}, ErrNoFrame
	}
	if !s.pending {
		return cloneRoiOutput(s.output), nil
	}

	s.produceRowsLocked(s.cfg.RowBudget)
	return cloneRoiOutput(s.output), nil
}

// Output returns the current output buffer. Rows that were not produced yet
// keep the content of the previous frame at the same row index.
func (s *RoiCropScaler) Output() RoiOutput {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasFrame {
		return RoiOutput{}
	}
	return cloneRoiOutput(s.output)
}

// Pending reports whether the frame in flight still has rows to produce.
func (s *RoiCropScaler) Pending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending
}

// RowsDone returns how many output rows of the current frame have been
// produced.
func (s *RoiCropScaler) RowsDone() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rowsDone
}

// Stats reports submitted frames, sealed frames, produced rows, invalid frames
// and rectangle updates.
func (s *RoiCropScaler) Stats() RoiStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Snapshot exports the configuration, rectangle, frame in flight, output
// buffer, row cursor and counters.
func (s *RoiCropScaler) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload := roiSnapshot{
		Magic:        roiSnapshotMagic,
		Version:      roiSnapshotVersion,
		Config:       s.cfg,
		ROI:          s.roi,
		ROISet:       s.roiSet,
		LastFrameID:  s.lastFrameID,
		HasLastFrame: s.hasLastFrame,
		HasFrame:     s.hasFrame,
		Frame:        cloneFramePlanes(s.frame),
		Source:       s.source,
		Invalid:      s.invalid,
		RowsDone:     s.rowsDone,
		Pending:      s.pending,
		Output:       cloneRoiOutput(s.output),
		Stats:        s.stats,
	}
	return json.Marshal(payload)
}

// Restore replaces the whole scaler state from a snapshot. Malformed or
// unrecognized payloads leave the current state untouched.
func (s *RoiCropScaler) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload roiSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := validateROISnapshot(&payload); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg = payload.Config
	s.roi = payload.ROI
	s.roiSet = payload.ROISet
	s.lastFrameID = payload.LastFrameID
	s.hasLastFrame = payload.HasLastFrame
	s.hasFrame = payload.HasFrame
	s.frame = payload.Frame
	s.source = payload.Source
	s.invalid = payload.Invalid
	s.rowsDone = payload.RowsDone
	s.pending = payload.Pending
	s.output = payload.Output
	s.stats = payload.Stats
	return nil
}

func (s *RoiCropScaler) produceRowsLocked(budget int) int {
	start := s.rowsDone
	count := budget
	if remaining := s.cfg.TargetHeight - start; count > remaining {
		count = remaining
	}
	if count < 0 {
		count = 0
	}

	chromaPlaneWidth := chromaDimension(s.frame.Width)
	chromaSource := RoiRect{
		X: s.source.X / 2,
		Y: s.source.Y / 2,
		W: s.source.W / 2,
		H: s.source.H / 2,
	}
	outputChromaWidth := chromaDimension(s.cfg.TargetWidth)
	outputChromaHeight := chromaDimension(s.cfg.TargetHeight)

	for offset := 0; offset < count; offset++ {
		row := start + offset
		scaleRowInto(
			s.output.Luma,
			s.cfg.TargetWidth,
			s.cfg.TargetHeight,
			row,
			s.frame.Luma,
			s.frame.Width,
			s.source,
		)
		s.stats.RowsProduced++

		if row%2 == 0 {
			chromaRow := row / 2
			scaleRowInto(
				s.output.Cb,
				outputChromaWidth,
				outputChromaHeight,
				chromaRow,
				s.frame.Cb,
				chromaPlaneWidth,
				chromaSource,
			)
			scaleRowInto(
				s.output.Cr,
				outputChromaWidth,
				outputChromaHeight,
				chromaRow,
				s.frame.Cr,
				chromaPlaneWidth,
				chromaSource,
			)
		}

		s.rowsDone = row + 1
	}

	s.output.Rows = s.rowsDone
	if s.rowsDone >= s.cfg.TargetHeight {
		s.pending = false
		s.stats.Sealed++
	}
	return count
}

func alignROIRect(rect RoiRect, frameWidth, frameHeight int) (RoiRect, bool) {
	if frameWidth <= 0 || frameHeight <= 0 || rect.W <= 0 || rect.H <= 0 {
		return RoiRect{}, false
	}

	left := rect.X
	if left < 0 {
		left = 0
	}
	top := rect.Y
	if top < 0 {
		top = 0
	}
	right := rect.X + rect.W
	if right > frameWidth {
		right = frameWidth
	}
	bottom := rect.Y + rect.H
	if bottom > frameHeight {
		bottom = frameHeight
	}

	if left >= right || top >= bottom {
		return RoiRect{}, false
	}

	alignedLeft := left &^ 1
	alignedTop := top &^ 1
	alignedRight := right
	alignedBottom := bottom

	if alignedRight&1 == 1 {
		if alignedRight < frameWidth {
			alignedRight++
		} else {
			alignedLeft++
		}
	}
	if alignedBottom&1 == 1 {
		if alignedBottom < frameHeight {
			alignedBottom++
		} else {
			alignedTop++
		}
	}

	if alignedLeft < 0 || alignedTop < 0 ||
		alignedLeft >= alignedRight || alignedTop >= alignedBottom ||
		alignedRight > frameWidth || alignedBottom > frameHeight {
		return RoiRect{}, false
	}

	return RoiRect{
		X: alignedLeft,
		Y: alignedTop,
		W: alignedRight - alignedLeft,
		H: alignedBottom - alignedTop,
	}, true
}

func scaleRowInto(dst []byte, dstWidth, dstHeight, outY int, plane []byte, planeWidth int, source RoiRect) {
	dstOffset := outY * dstWidth

	if dstWidth == source.W && dstHeight == source.H {
		sourceOffset := (source.Y+outY)*planeWidth + source.X
		copy(dst[dstOffset:dstOffset+dstWidth], plane[sourceOffset:sourceOffset+dstWidth])
		return
	}

	verticalProduct := outY * source.H
	y0 := verticalProduct / dstHeight
	verticalRemainder := verticalProduct % dstHeight
	y1 := y0 + 1
	if y1 >= source.H {
		y1 = source.H - 1
	}
	topWeight := dstHeight - verticalRemainder
	bottomWeight := verticalRemainder

	topRowOffset := (source.Y + y0) * planeWidth
	bottomRowOffset := (source.Y + y1) * planeWidth

	denominator := int64(dstWidth) * int64(dstHeight)
	for outX := 0; outX < dstWidth; outX++ {
		horizontalProduct := outX * source.W
		x0 := horizontalProduct / dstWidth
		horizontalRemainder := horizontalProduct % dstWidth
		x1 := x0 + 1
		if x1 >= source.W {
			x1 = source.W - 1
		}
		leftWeight := dstWidth - horizontalRemainder
		rightWeight := horizontalRemainder

		topLeft := plane[topRowOffset+source.X+x0]
		topRight := plane[topRowOffset+source.X+x1]
		bottomLeft := plane[bottomRowOffset+source.X+x0]
		bottomRight := plane[bottomRowOffset+source.X+x1]

		numerator := int64(topLeft)*int64(leftWeight)*int64(topWeight) +
			int64(topRight)*int64(rightWeight)*int64(topWeight) +
			int64(bottomLeft)*int64(leftWeight)*int64(bottomWeight) +
			int64(bottomRight)*int64(rightWeight)*int64(bottomWeight)

		dst[dstOffset+outX] = byte(numerator / denominator)
	}
}

func validRoiConfig(cfg RoiConfig) bool {
	return cfg.TargetWidth > 0 && cfg.TargetHeight > 0 && cfg.RowBudget > 0
}

func chromaDimension(lumaDimension int) int {
	return (lumaDimension + 1) / 2
}

func validateFramePlanes(frame FramePlanes) error {
	if frame.Width <= 0 || frame.Height <= 0 {
		return ErrInvalidFrame
	}
	if len(frame.Luma) != frame.Width*frame.Height {
		return ErrInvalidFrame
	}
	chromaWidth := chromaDimension(frame.Width)
	chromaHeight := chromaDimension(frame.Height)
	chromaSize := chromaWidth * chromaHeight
	if len(frame.Cb) != chromaSize || len(frame.Cr) != chromaSize {
		return ErrInvalidFrame
	}
	return nil
}

func validateROISnapshot(payload *roiSnapshot) error {
	if payload.Magic != roiSnapshotMagic || payload.Version != roiSnapshotVersion {
		return ErrBadSnapshot
	}
	if !validRoiConfig(payload.Config) {
		return ErrBadSnapshot
	}
	if payload.ROISet && (payload.ROI.W <= 0 || payload.ROI.H <= 0) {
		return ErrBadSnapshot
	}
	if payload.Stats.Frames < 0 || payload.Stats.Sealed < 0 ||
		payload.Stats.RowsProduced < 0 || payload.Stats.InvalidFrames < 0 ||
		payload.Stats.ROIUpdates < 0 {
		return ErrBadSnapshot
	}

	if !payload.HasFrame {
		if payload.Pending || payload.RowsDone != 0 ||
			payload.Output.Width != 0 || payload.Output.Height != 0 ||
			len(payload.Output.Luma) != 0 || len(payload.Output.Cb) != 0 || len(payload.Output.Cr) != 0 {
			return ErrBadSnapshot
		}
		return nil
	}

	if err := validateFramePlanes(payload.Frame); err != nil {
		return ErrBadSnapshot
	}
	if !payload.HasLastFrame || payload.LastFrameID != payload.Frame.FrameID {
		return ErrBadSnapshot
	}

	targetChromaWidth := chromaDimension(payload.Config.TargetWidth)
	targetChromaHeight := chromaDimension(payload.Config.TargetHeight)
	if payload.Output.Width != payload.Config.TargetWidth ||
		payload.Output.Height != payload.Config.TargetHeight ||
		len(payload.Output.Luma) != payload.Config.TargetWidth*payload.Config.TargetHeight ||
		len(payload.Output.Cb) != targetChromaWidth*targetChromaHeight ||
		len(payload.Output.Cr) != targetChromaWidth*targetChromaHeight {
		return ErrBadSnapshot
	}
	if payload.Output.FrameID != payload.Frame.FrameID || payload.Output.Invalid != payload.Invalid {
		return ErrBadSnapshot
	}
	if payload.RowsDone < 0 || payload.RowsDone > payload.Config.TargetHeight ||
		payload.Output.Rows != payload.RowsDone {
		return ErrBadSnapshot
	}

	if payload.Invalid {
		if payload.Pending || payload.RowsDone != payload.Config.TargetHeight ||
			payload.Output.Source != (RoiRect{}) || payload.Source != (RoiRect{}) {
			return ErrBadSnapshot
		}
		return nil
	}

	if payload.Pending != (payload.RowsDone < payload.Config.TargetHeight) {
		return ErrBadSnapshot
	}
	if !validAlignedSource(payload.Source, payload.Frame.Width, payload.Frame.Height) ||
		payload.Output.Source != payload.Source {
		return ErrBadSnapshot
	}
	return nil
}

func validAlignedSource(source RoiRect, frameWidth, frameHeight int) bool {
	return source.X >= 0 && source.Y >= 0 &&
		source.W > 0 && source.H > 0 &&
		source.W%2 == 0 && source.H%2 == 0 &&
		source.X+source.W <= frameWidth &&
		source.Y+source.H <= frameHeight
}

func cloneBytes(input []byte) []byte {
	if input == nil {
		return nil
	}
	output := make([]byte, len(input))
	copy(output, input)
	return output
}

func cloneFramePlanes(frame FramePlanes) FramePlanes {
	frame.Luma = cloneBytes(frame.Luma)
	frame.Cb = cloneBytes(frame.Cb)
	frame.Cr = cloneBytes(frame.Cr)
	return frame
}

func cloneRoiOutput(output RoiOutput) RoiOutput {
	output.Luma = cloneBytes(output.Luma)
	output.Cb = cloneBytes(output.Cb)
	output.Cr = cloneBytes(output.Cr)
	return output
}
