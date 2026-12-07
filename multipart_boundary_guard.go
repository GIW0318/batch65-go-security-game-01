package task

import (
	"bytes"
	"errors"
	"mime"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while validating boundaries and parsing segmented messages.
var (
	ErrInvalidMessage = errors.New("invalid segmented message")
	ErrBadBoundary    = errors.New("bad boundary")
	ErrDepthLimit     = errors.New("nesting depth limit exceeded")
	ErrPartLimit      = errors.New("part count limit exceeded")
	ErrHeaderLimit    = errors.New("part header limit exceeded")
)

const maxBoundaryBytes = 70

const (
	anomalyDuplicateType = "duplicate content-type declaration"
	anomalyLength        = "content-length mismatch"
	anomalyVerticalTab   = "vertical tab in header"
	anomalyFormFeed      = "form feed in header"
)

var crlf = []byte("\r\n")

// BoundaryConfig carries the boundary string and the hard bounds applied to
// one parsed message.
type BoundaryConfig struct {
	Boundary          string
	MaxDepth          int
	MaxParts          int
	MaxHeadersPerPart int
}

// Part is one decoded segmented part. A part that itself carries a segmented
// content type exposes its own parts through Children.
type Part struct {
	Index          int
	Depth          int
	Headers        map[string][]string
	Body           []byte
	DeclaredLen    int
	ActualLen      int
	LengthMismatch bool
	DuplicateType  bool
	Anomalies      []string
	Children       []Part
}

// ParseReport summarises one parsed message.
type ParseReport struct {
	Parts        int
	MaxDepth     int
	Anomalies    int
	BoundaryHits int
	EpilogueLen  int
}

// MultipartBoundaryGuard validates boundaries and turns one segmented message
// into parts while enforcing nesting, part and header bounds.
type MultipartBoundaryGuard struct {
	cfg BoundaryConfig
	mu  sync.Mutex

	report         ParseReport
	epilogue       []byte
	anomalousParts int
}

// NewMultipartBoundaryGuard builds a guard with the supplied boundary and
// bounds.
func NewMultipartBoundaryGuard(cfg BoundaryConfig) *MultipartBoundaryGuard {
	return &MultipartBoundaryGuard{cfg: cfg}
}

// Config returns the bounds the guard was built with.
func (g *MultipartBoundaryGuard) Config() BoundaryConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetBoundary replaces the boundary after validating it.
func (g *MultipartBoundaryGuard) SetBoundary(boundary string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if err := validateBoundary(boundary); err != nil {
		return err
	}
	g.cfg.Boundary = boundary
	return nil
}

// Parse splits one message into parts and returns the report for that message.
func (g *MultipartBoundaryGuard) Parse(data []byte) ([]Part, ParseReport, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	// A failed parse must not expose any state from an earlier message.
	g.report = ParseReport{}
	g.epilogue = nil
	g.anomalousParts = 0

	if err := validateBoundary(g.cfg.Boundary); err != nil {
		return nil, ParseReport{}, err
	}
	if len(data) == 0 {
		return nil, ParseReport{}, ErrInvalidMessage
	}

	state := parseState{
		maxDepth:          g.cfg.MaxDepth,
		maxParts:          g.cfg.MaxParts,
		maxHeadersPerPart: g.cfg.MaxHeadersPerPart,
		nextIndex:         1,
	}
	parts, epilogue, err := parseMessage(data, g.cfg.Boundary, 1, &state)
	if err != nil {
		return nil, ParseReport{}, err
	}

	report := ParseReport{
		Parts:        state.partCount,
		MaxDepth:     state.maxDepthSeen,
		Anomalies:    state.anomalyMarks,
		BoundaryHits: state.boundaryHits,
		EpilogueLen:  len(epilogue),
	}
	g.report = report
	g.epilogue = cloneBytes(epilogue)
	g.anomalousParts = state.anomalousParts
	return parts, report, nil
}

// HeaderValue returns the first value of one header, matching the name
// without regard to letter case.
func (g *MultipartBoundaryGuard) HeaderValue(part Part, name string) string {
	values := g.HeaderValues(part, name)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// HeaderValues returns every value recorded for one header in order.
func (g *MultipartBoundaryGuard) HeaderValues(part Part, name string) []string {
	normalized := normalizeHeaderName(name)
	if values, ok := part.Headers[normalized]; ok {
		return cloneStrings(values)
	}
	// Also tolerate a Part built by a caller with non-normalized header keys.
	for key, values := range part.Headers {
		if strings.EqualFold(key, name) {
			return cloneStrings(values)
		}
	}
	return nil
}

// PartBody returns a copy of the part body.
func (g *MultipartBoundaryGuard) PartBody(part Part) []byte {
	return cloneBytes(part.Body)
}

// PartAnomalies returns the anomalies recorded for one part.
func (g *MultipartBoundaryGuard) PartAnomalies(part Part) []string {
	return cloneStrings(part.Anomalies)
}

// Epilogue returns the bytes that followed the closing delimiter of the last
// parsed message.
func (g *MultipartBoundaryGuard) Epilogue() []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	return cloneBytes(g.epilogue)
}

// Stats returns the report of the last parsed message.
func (g *MultipartBoundaryGuard) Stats() ParseReport {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.report
}

// AnomalyCount returns the number of marked parts in the last parsed message.
func (g *MultipartBoundaryGuard) AnomalyCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.anomalousParts
}

// Reset clears the report and epilogue of the last parsed message while
// keeping the configured boundary.
func (g *MultipartBoundaryGuard) Reset() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.report = ParseReport{}
	g.epilogue = nil
	g.anomalousParts = 0
	return nil
}

func validateBoundary(boundary string) error {
	if boundary == "" || len(boundary) > maxBoundaryBytes {
		return ErrBadBoundary
	}
	if strings.ContainsAny(boundary, "\r\n") {
		return ErrBadBoundary
	}
	return nil
}

type parseState struct {
	maxDepth          int
	maxParts          int
	maxHeadersPerPart int

	nextIndex      int
	partCount      int
	maxDepthSeen   int
	anomalyMarks   int
	anomalousParts int
	boundaryHits   int
}

type delimiterKind uint8

const (
	delimiterOpen delimiterKind = iota + 1
	delimiterClose
)

type delimiter struct {
	kind delimiterKind
	pos  int
	next int
}

func parseMessage(data []byte, boundary string, depth int, state *parseState) ([]Part, []byte, error) {
	if len(data) == 0 {
		return nil, nil, ErrInvalidMessage
	}

	first, ok := findDelimiter(data, 0, boundary)
	if !ok {
		// Everything is preamble when there is no opening delimiter.
		return nil, nil, nil
	}
	state.boundaryHits++

	if first.kind == delimiterClose {
		epilogue := data[first.next:]
		if err := validateEpilogue(epilogue, boundary); err != nil {
			return nil, nil, err
		}
		return nil, epilogue, nil
	}

	parts := make([]Part, 0, 4)
	current := first
	for {
		partStart := current.next
		next, found := findDelimiter(data, partStart, boundary)
		if !found {
			part, err := parsePart(data[partStart:], false, boundary, depth, state)
			if err != nil {
				return nil, nil, err
			}
			parts = append(parts, part)
			return parts, nil, nil
		}

		state.boundaryHits++
		part, err := parsePart(data[partStart:next.pos], true, boundary, depth, state)
		if err != nil {
			return nil, nil, err
		}
		parts = append(parts, part)

		if next.kind == delimiterClose {
			epilogue := data[next.next:]
			if err := validateEpilogue(epilogue, boundary); err != nil {
				return nil, nil, err
			}
			return parts, epilogue, nil
		}
		current = next
	}
}

func parsePart(raw []byte, delimiterFound bool, boundary string, depth int, state *parseState) (Part, error) {
	if state.maxDepth > 0 && depth > state.maxDepth {
		return Part{}, ErrDepthLimit
	}
	if state.maxParts > 0 && state.partCount+1 > state.maxParts {
		return Part{}, ErrPartLimit
	}

	headers, bodyStart, duplicateType, hasVT, hasFF, err := parseHeaders(raw, state.maxHeadersPerPart)
	if err != nil {
		return Part{}, err
	}

	body := raw[bodyStart:]
	if delimiterFound && len(body) >= len(crlf) && bytes.HasSuffix(body, crlf) {
		body = body[:len(body)-len(crlf)]
	}

	part := Part{
		Index:         state.nextIndex,
		Depth:         depth,
		Headers:       headers,
		Body:          cloneBytes(body),
		DeclaredLen:   -1,
		ActualLen:     len(body),
		DuplicateType: duplicateType,
	}
	state.nextIndex++
	state.partCount++
	if depth > state.maxDepthSeen {
		state.maxDepthSeen = depth
	}

	if duplicateType {
		part.Anomalies = append(part.Anomalies, anomalyDuplicateType)
	}
	if hasVT {
		part.Anomalies = append(part.Anomalies, anomalyVerticalTab)
	}
	if hasFF {
		part.Anomalies = append(part.Anomalies, anomalyFormFeed)
	}

	if declared, ok := declaredLength(headers); ok {
		part.DeclaredLen = declared
		if declared != part.ActualLen {
			part.LengthMismatch = true
			part.Anomalies = append(part.Anomalies, anomalyLength)
		}
	}

	if childBoundary, ok, err := nestedBoundary(headers); err != nil {
		return Part{}, err
	} else if ok {
		if state.maxDepth > 0 && depth+1 > state.maxDepth {
			return Part{}, ErrDepthLimit
		}
		children, _, err := parseMessage(part.Body, childBoundary, depth+1, state)
		if err != nil {
			return Part{}, err
		}
		part.Children = children
	}

	if len(part.Anomalies) > 0 {
		state.anomalousParts++
		state.anomalyMarks += len(part.Anomalies)
	}
	return part, nil
}

func parseHeaders(raw []byte, maxHeaders int) (map[string][]string, int, bool, bool, bool, error) {
	headers := make(map[string][]string)
	bodyStart := -1
	headerCount := 0
	duplicateType := false
	hasVT := false
	hasFF := false

	lastKey := ""
	lastValue := 0
	haveLast := false

	for pos := 0; pos < len(raw); {
		relativeEnd := bytes.Index(raw[pos:], crlf)
		var line []byte
		next := len(raw)
		if relativeEnd >= 0 {
			line = raw[pos : pos+relativeEnd]
			next = pos + relativeEnd + len(crlf)
		} else {
			line = raw[pos:]
		}

		if len(line) == 0 {
			bodyStart = next
			break
		}
		if bytes.IndexByte(line, '\v') >= 0 {
			hasVT = true
		}
		if bytes.IndexByte(line, '\f') >= 0 {
			hasFF = true
		}

		if line[0] == ' ' || line[0] == '\t' {
			if haveLast {
				continuation := trimHeaderWhitespace(string(line))
				previous := headers[lastKey][lastValue]
				switch {
				case previous == "":
					headers[lastKey][lastValue] = continuation
				case continuation != "":
					headers[lastKey][lastValue] = previous + " " + continuation
				}
			}
			pos = next
			continue
		}

		headerCount++
		if maxHeaders > 0 && headerCount > maxHeaders {
			return nil, 0, false, false, false, ErrHeaderLimit
		}

		nameBytes := line
		valueBytes := []byte(nil)
		if colon := bytes.IndexByte(line, ':'); colon >= 0 {
			nameBytes = line[:colon]
			valueBytes = line[colon+1:]
		}
		name := normalizeHeaderName(strings.TrimRight(string(nameBytes), " \t"))
		value := trimHeaderWhitespace(string(valueBytes))

		if name == "content-type" {
			if _, exists := headers[name]; exists {
				duplicateType = true
			}
		}
		headers[name] = append(headers[name], value)
		lastKey = name
		lastValue = len(headers[name]) - 1
		haveLast = true

		pos = next
		if relativeEnd < 0 {
			break
		}
	}

	if bodyStart < 0 {
		bodyStart = len(raw)
	}
	return headers, bodyStart, duplicateType, hasVT, hasFF, nil
}

func normalizeHeaderName(name string) string {
	return strings.ToLower(name)
}

func trimHeaderWhitespace(value string) string {
	return strings.Trim(value, " \t")
}

func declaredLength(headers map[string][]string) (int, bool) {
	values := headers["content-length"]
	if len(values) == 0 {
		return 0, false
	}
	value := strings.TrimSpace(values[0])
	length, err := strconv.Atoi(value)
	if err != nil || length < 0 {
		return 0, false
	}
	return length, true
}

func nestedBoundary(headers map[string][]string) (string, bool, error) {
	values := headers["content-type"]
	if len(values) == 0 {
		return "", false, nil
	}
	mediaType, params, err := mime.ParseMediaType(values[0])
	if err != nil {
		return "", false, nil
	}
	if !strings.HasPrefix(strings.ToLower(mediaType), "multipart/") {
		return "", false, nil
	}
	boundary, ok := params["boundary"]
	if !ok {
		return "", false, nil
	}
	if err := validateBoundary(boundary); err != nil {
		return "", false, err
	}
	return boundary, true, nil
}

func findDelimiter(data []byte, start int, boundary string) (delimiter, bool) {
	for pos := start; pos <= len(data); {
		if found, ok := delimiterAt(data, pos, boundary); ok {
			return found, true
		}
		if pos == len(data) {
			break
		}
		relativeEnd := bytes.Index(data[pos:], crlf)
		if relativeEnd < 0 {
			break
		}
		pos += relativeEnd + len(crlf)
	}
	return delimiter{}, false
}

func delimiterAt(data []byte, pos int, boundary string) (delimiter, bool) {
	prefix := []byte("--" + boundary)
	if pos < 0 || pos > len(data) || !bytes.HasPrefix(data[pos:], prefix) {
		return delimiter{}, false
	}

	kind := delimiterOpen
	afterBoundary := pos + len(prefix)
	if afterBoundary+1 < len(data) && data[afterBoundary] == '-' && data[afterBoundary+1] == '-' {
		kind = delimiterClose
		afterBoundary += 2
	}

	for afterBoundary < len(data) && (data[afterBoundary] == ' ' || data[afterBoundary] == '\t') {
		afterBoundary++
	}

	switch {
	case afterBoundary == len(data):
		return delimiter{kind: kind, pos: pos, next: afterBoundary}, true
	case afterBoundary+1 < len(data) && data[afterBoundary] == '\r' && data[afterBoundary+1] == '\n':
		return delimiter{kind: kind, pos: pos, next: afterBoundary + len(crlf)}, true
	default:
		return delimiter{}, false
	}
}

func validateEpilogue(epilogue []byte, boundary string) error {
	if _, ok := findDelimiter(epilogue, 0, boundary); ok {
		return ErrInvalidMessage
	}
	return nil
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	return append([]byte{}, value...)
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string{}, values...)
}
