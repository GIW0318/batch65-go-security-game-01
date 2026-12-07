package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while decoding and folding one request path.
var (
	ErrBadPath          = errors.New("bad path")
	ErrBadRoot          = errors.New("bad root")
	ErrBadEscape        = errors.New("bad percent escape")
	ErrEncodedSeparator = errors.New("encoded separator in segment")
	ErrPathEscape       = errors.New("path leaves the registered root")
	ErrSegmentLimit     = errors.New("segment limit exceeded")
	ErrPassLimit        = errors.New("decode pass limit exceeded")
)

// DecodeConfig carries the registered root and the bounds applied to one
// decoded path.
type DecodeConfig struct {
	Root          string
	MaxSegments   int
	MaxSegmentLen int
	MaxPasses     int
}

// DecodeResult is the decoded and folded form of one request path.
type DecodeResult struct {
	Raw      string
	Segments []string
	Joined   string
	Passes   int
	Folded   int
}

// DecodeStats reports decode counters.
type DecodeStats struct {
	Decodes      int
	Rejects      int
	Escapes      int
	SecondPasses int
}

// UrlPathDecodeGuard decodes request paths segment by segment, folds dot
// segments after decoding and keeps the result below the registered root.
type UrlPathDecodeGuard struct {
	cfg   DecodeConfig
	stats DecodeStats
	mu    sync.Mutex
}

// NewUrlPathDecodeGuard builds a guard for one registered root.
func NewUrlPathDecodeGuard(cfg DecodeConfig) *UrlPathDecodeGuard {
	return &UrlPathDecodeGuard{cfg: cfg}
}

// Config returns the root and bounds the guard was built with.
func (g *UrlPathDecodeGuard) Config() DecodeConfig {
	return g.cfg
}

// SetRoot replaces the registered root after validating it.
func (g *UrlPathDecodeGuard) SetRoot(root string) error {
	return errNotImplemented
}

// Root returns the registered root.
func (g *UrlPathDecodeGuard) Root() string {
	return ""
}

// Decode decodes and folds one path with a single decode pass.
func (g *UrlPathDecodeGuard) Decode(raw string) (DecodeResult, error) {
	return DecodeResult{}, errNotImplemented
}

// DecodeTwice decodes and folds one path with two decode passes.
func (g *UrlPathDecodeGuard) DecodeTwice(raw string) (DecodeResult, error) {
	return DecodeResult{}, errNotImplemented
}

// DecodeWithPasses decodes and folds one path with the requested number of
// passes.
func (g *UrlPathDecodeGuard) DecodeWithPasses(raw string, passes int) (DecodeResult, error) {
	return DecodeResult{}, errNotImplemented
}

// Fold removes exactly one-dot and two-dot segments from an already decoded
// segment sequence.
func (g *UrlPathDecodeGuard) Fold(segments []string) ([]string, error) {
	return nil, errNotImplemented
}

// IsUnderRoot reports whether one joined path stays below the registered
// root.
func (g *UrlPathDecodeGuard) IsUnderRoot(path string) bool {
	return false
}

// IsDotSegment reports whether one segment is exactly a one-dot or two-dot
// segment.
func (g *UrlPathDecodeGuard) IsDotSegment(segment string) bool {
	return false
}

// Stats returns the decode counters.
func (g *UrlPathDecodeGuard) Stats() DecodeStats {
	return DecodeStats{}
}

// ResetStats clears the decode counters.
func (g *UrlPathDecodeGuard) ResetStats() error {
	return errNotImplemented
}
