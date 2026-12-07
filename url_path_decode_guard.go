package task

import (
	"errors"
	"strings"
	"sync"
)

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
	mu    sync.RWMutex
}

// NewUrlPathDecodeGuard builds a guard for one registered root.
func NewUrlPathDecodeGuard(cfg DecodeConfig) *UrlPathDecodeGuard {
	return &UrlPathDecodeGuard{cfg: cfg}
}

// Config returns the root and bounds the guard was built with.
func (g *UrlPathDecodeGuard) Config() DecodeConfig {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.cfg
}

// SetRoot replaces the registered root after validating it. An invalid root
// leaves the previously registered root unchanged.
func (g *UrlPathDecodeGuard) SetRoot(root string) error {
	if !isAbsolutePath(root) {
		return ErrBadRoot
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg.Root = root
	return nil
}

// Root returns the registered root.
func (g *UrlPathDecodeGuard) Root() string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.cfg.Root
}

// Decode decodes and folds one path with a single decode pass.
func (g *UrlPathDecodeGuard) Decode(raw string) (DecodeResult, error) {
	return g.decode(raw, 1)
}

// DecodeTwice decodes and folds one path with two decode passes.
func (g *UrlPathDecodeGuard) DecodeTwice(raw string) (DecodeResult, error) {
	return g.decode(raw, 2)
}

// DecodeWithPasses decodes and folds one path with the requested number of
// passes.
func (g *UrlPathDecodeGuard) DecodeWithPasses(raw string, passes int) (DecodeResult, error) {
	return g.decode(raw, passes)
}

// decode runs the bounded, atomic decode -> fold -> root-check pipeline.
func (g *UrlPathDecodeGuard) decode(raw string, passes int) (result DecodeResult, err error) {
	cfg := g.Config()
	secondPassRan := false
	defer func() {
		g.recordOutcome(err, secondPassRan)
	}()

	if passes < 1 || passes > cfg.MaxPasses {
		return DecodeResult{}, ErrPassLimit
	}
	if !isAbsolutePath(raw) {
		return DecodeResult{}, ErrBadPath
	}

	// Split on the literal slash first and keep every non-empty piece. No
	// normalization or dot folding happens before decoding, and decoded
	// slashes are never re-split into new segment boundaries.
	parts := strings.Split(raw, "/")
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			segments = append(segments, part)
		}
	}
	if len(segments) > cfg.MaxSegments {
		return DecodeResult{}, ErrSegmentLimit
	}

	// Each pass decodes the current segment strings into fresh slices; the
	// original raw input is never modified. A separator produced by a later
	// pass is caught by the forbidden-byte check below.
	current := segments
	for pass := 1; pass <= passes; pass++ {
		if pass == 2 {
			secondPassRan = true
		}
		decoded := make([]string, len(current))
		for index, segment := range current {
			value, decodeErr := decodePercentSegment(segment)
			if decodeErr != nil {
				return DecodeResult{}, decodeErr
			}
			if containsForbiddenByte(value) {
				return DecodeResult{}, ErrEncodedSeparator
			}
			if len(value) > cfg.MaxSegmentLen {
				return DecodeResult{}, ErrSegmentLimit
			}
			decoded[index] = value
		}
		current = decoded
	}

	// Dot segments are folded only after all passes finish, so percent-encoded
	// dots cannot bypass folding.
	folded, foldedCount, foldErr := foldDotSegments(current)
	if foldErr != nil {
		return DecodeResult{}, foldErr
	}

	joined := "/" + strings.Join(folded, "/")
	if !segmentsUnderRoot(folded, cfg.Root) {
		return DecodeResult{}, ErrPathEscape
	}

	return DecodeResult{
		Raw:      raw,
		Segments: folded,
		Joined:   joined,
		Passes:   passes,
		Folded:   foldedCount,
	}, nil
}

func (g *UrlPathDecodeGuard) recordOutcome(err error, secondPassRan bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		g.stats.Decodes++
	} else {
		g.stats.Rejects++
		if errors.Is(err, ErrPathEscape) {
			g.stats.Escapes++
		}
	}
	if secondPassRan {
		g.stats.SecondPasses++
	}
}

// Fold removes exactly one-dot and two-dot segments from an already decoded
// segment sequence. It never mutates the input slice.
func (g *UrlPathDecodeGuard) Fold(segments []string) ([]string, error) {
	folded, _, err := foldDotSegments(segments)
	return folded, err
}

// IsUnderRoot reports whether one joined path stays at or below the
// registered root. Comparison is segment-wise, never a string prefix match,
// and it does not modify any guard state.
func (g *UrlPathDecodeGuard) IsUnderRoot(path string) bool {
	g.mu.RLock()
	root := g.cfg.Root
	g.mu.RUnlock()
	return pathUnderRoot(path, root)
}

// IsDotSegment reports whether one segment is exactly a one-dot or two-dot
// segment.
func (g *UrlPathDecodeGuard) IsDotSegment(segment string) bool {
	return segment == "." || segment == ".."
}

// Stats returns the decode counters.
func (g *UrlPathDecodeGuard) Stats() DecodeStats {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.stats
}

// ResetStats clears the decode counters without touching the root or config.
func (g *UrlPathDecodeGuard) ResetStats() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stats = DecodeStats{}
	return nil
}

func isAbsolutePath(path string) bool {
	return strings.HasPrefix(path, "/")
}

func containsForbiddenByte(segment string) bool {
	return strings.ContainsRune(segment, '/') || strings.ContainsRune(segment, 0)
}

// decodePercentSegment performs strict percent-decoding of one segment. A
// '%' must be followed by two hexadecimal digits in either case. '+' stays
// an ordinary character. Each triplet yields one raw byte, so UTF-8 percent
// sequences decode back to their original bytes.
func decodePercentSegment(segment string) (string, error) {
	if strings.IndexByte(segment, '%') < 0 {
		return segment, nil
	}
	var builder strings.Builder
	builder.Grow(len(segment))
	for index := 0; index < len(segment); {
		if segment[index] != '%' {
			builder.WriteByte(segment[index])
			index++
			continue
		}
		if index+2 >= len(segment) {
			return "", ErrBadEscape
		}
		high, highOK := hexNibble(segment[index+1])
		low, lowOK := hexNibble(segment[index+2])
		if !highOK || !lowOK {
			return "", ErrBadEscape
		}
		builder.WriteByte(high<<4 | low)
		index += 3
	}
	return builder.String(), nil
}

func hexNibble(char byte) (byte, bool) {
	switch {
	case char >= '0' && char <= '9':
		return char - '0', true
	case char >= 'a' && char <= 'f':
		return char - 'a' + 10, true
	case char >= 'A' && char <= 'F':
		return char - 'A' + 10, true
	default:
		return 0, false
	}
}

// foldDotSegments applies the stack-based dot-segment fold. A single dot is
// dropped; a double dot pops the previous segment. A double dot on an empty
// stack returns ErrPathEscape.
func foldDotSegments(segments []string) ([]string, int, error) {
	folded := make([]string, 0, len(segments))
	dotCount := 0
	for _, segment := range segments {
		switch segment {
		case ".":
			dotCount++
		case "..":
			dotCount++
			if len(folded) == 0 {
				return nil, dotCount, ErrPathEscape
			}
			folded = folded[:len(folded)-1]
		default:
			folded = append(folded, segment)
		}
	}
	return folded, dotCount, nil
}

func nonEmptySegments(path string) []string {
	parts := strings.Split(path, "/")
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			segments = append(segments, part)
		}
	}
	return segments
}

// pathUnderRoot checks segment-wise prefix containment: the path must equal
// the root or add whole segments below it.
func pathUnderRoot(path, root string) bool {
	if !isAbsolutePath(path) || !isAbsolutePath(root) {
		return false
	}
	return segmentsUnderRoot(nonEmptySegments(path), root)
}

func segmentsUnderRoot(segments []string, root string) bool {
	if !isAbsolutePath(root) {
		return false
	}
	rootSegments := nonEmptySegments(root)
	if len(segments) < len(rootSegments) {
		return false
	}
	for index, rootSegment := range rootSegments {
		if segments[index] != rootSegment {
			return false
		}
	}
	return true
}
