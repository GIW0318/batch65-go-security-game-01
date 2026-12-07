package task

import (
	"errors"
	"sync"
)

// errNotImplemented is reported by every entry point whose cropping, chroma
// alignment, scaling or snapshot behaviour is still missing.
var errNotImplemented = errors.New("not implemented")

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
	cfg RoiConfig
	mu  sync.Mutex
}

// NewRoiCropScaler builds a scaler for the given output dimensions and row
// budget. The configuration is validated when the first frame is submitted.
func NewRoiCropScaler(cfg RoiConfig) *RoiCropScaler {
	return &RoiCropScaler{cfg: cfg}
}

// Config returns the limits the scaler was built with.
func (s *RoiCropScaler) Config() RoiConfig {
	return s.cfg
}

// SetROI replaces the requested crop rectangle. Width and height must be
// positive; negative offsets are kept and clamped later.
func (s *RoiCropScaler) SetROI(rect RoiRect) error {
	return errNotImplemented
}

// ROI returns the rectangle that was set last, or the zero rectangle when no
// rectangle has been set and the whole frame is used.
func (s *RoiCropScaler) ROI() RoiRect {
	return RoiRect{}
}

// AlignSource clamps the requested rectangle inside a frame of the given size
// and rounds it to complete 4:2:0 chroma blocks. It reports false when the
// clamped region is empty.
func (s *RoiCropScaler) AlignSource(width, height int) (RoiRect, bool) {
	return RoiRect{}, false
}

// SubmitFrame registers a new source frame, aligns the crop rectangle and
// produces at most RowBudget output rows.
func (s *RoiCropScaler) SubmitFrame(frame FramePlanes) (RoiOutput, error) {
	return RoiOutput{}, errNotImplemented
}

// ContinueFrame produces the next RowBudget output rows of the frame that is
// still in flight.
func (s *RoiCropScaler) ContinueFrame() (RoiOutput, error) {
	return RoiOutput{}, errNotImplemented
}

// Output returns the current output buffer. Rows that were not produced yet
// keep the content of the previous frame at the same row index.
func (s *RoiCropScaler) Output() RoiOutput {
	return RoiOutput{}
}

// Pending reports whether the frame in flight still has rows to produce.
func (s *RoiCropScaler) Pending() bool {
	return false
}

// RowsDone returns how many output rows of the current frame have been
// produced.
func (s *RoiCropScaler) RowsDone() int {
	return 0
}

// Stats reports submitted frames, sealed frames, produced rows, invalid frames
// and rectangle updates.
func (s *RoiCropScaler) Stats() RoiStats {
	return RoiStats{}
}

// Snapshot exports the configuration, rectangle, frame in flight, output
// buffer, row cursor and counters.
func (s *RoiCropScaler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole scaler state from a snapshot.
func (s *RoiCropScaler) Restore(data []byte) error {
	return errNotImplemented
}
