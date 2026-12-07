package task

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"sync"
)

// Errors reported while walking the cross reference chain and resolving
// objects against it.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrNoStartMarker     = errors.New("start marker not found")
	ErrBadStartMarker    = errors.New("malformed start marker")
	ErrSectionOutOfRange = errors.New("cross reference section outside the file")
	ErrBadSection        = errors.New("malformed cross reference section")
	ErrBadWidths         = errors.New("invalid field widths")
	ErrStreamLength      = errors.New("stream length does not match the record layout")
	ErrStreamBudget      = errors.New("stream budget exhausted")
	ErrSectionBudget     = errors.New("cross reference section budget exhausted")
	ErrChainBackward     = errors.New("cross reference chain does not move backwards")
	ErrChainSelf         = errors.New("cross reference section points to itself")
	ErrBadEntryType      = errors.New("invalid cross reference entry type")
	ErrObjectOutOfRange  = errors.New("object offset outside the file")
	ErrStreamIndex       = errors.New("compressed object index outside the object stream")
	ErrStreamUnknown     = errors.New("object stream not present in the file")
	ErrObjectBudget      = errors.New("object budget exhausted")
	ErrBadSnapshot       = errors.New("malformed index snapshot")
)

// Entry types used by cross reference records.
const (
	EntryFree       = 0
	EntryInFile     = 1
	EntryCompressed = 2
)

// XrefMagic starts every cross reference section block.
const XrefMagic = "XRS1"

// XrefHeaderSize is the fixed size of one section block header.
const XrefHeaderSize = 36

const (
	startMarkerKeyword = "startxref"
	eofMarker          = "%%EOF"
	markerTailWindow   = 1024

	snapshotMagic      = "XGS1"
	snapshotVersion    = uint16(1)
	snapshotHeaderSize = 8
)

// XrefConfig bounds the section chain, the declared object streams, one
// decoded stream and the visible objects. A non-positive value means no bound.
type XrefConfig struct {
	MaxSections      int
	MaxObjectStreams int
	MaxStreamLen     int
	MaxObjects       int
}

// XrefSection describes one cross reference section in chain order.
type XrefSection struct {
	Index     int
	Offset    uint64
	Gen       uint32
	Start     uint64
	Count     uint64
	Widths    [3]int
	StreamLen uint64
	Prev      uint64
	Streams   int
}

// ObjectRef is one visible object address after applying the whole chain.
type ObjectRef struct {
	Number       uint64
	Section      int
	Type         int
	Offset       uint64
	StreamNumber uint64
	StreamIndex  uint64
}

// XrefReport is the complete accepted index view.
type XrefReport struct {
	Sections   []XrefSection
	Visible    int
	Freed      int
	Generation int
}

// XrefStats reports chain parse counters.
type XrefStats struct {
	Parses   int
	Accepted int
	Rejected int
	Sections int
	Objects  int
}

// xrefIndex is the immutable, fully validated index committed by a successful
// Parse. Readers always receive a pointer to a complete index or a copy of
// its slices; a Parse never mutates an index that is already published.
type xrefIndex struct {
	sections []XrefSection
	objects  []ObjectRef
	byNumber map[uint64]ObjectRef
	freed    int
}

// parsedRecord is one decoded cross reference record.
type parsedRecord struct {
	number uint64
	typ    uint64
	field1 uint64
	field2 uint64
}

// parsedSection is one validated chain segment together with its object
// stream directory.
type parsedSection struct {
	section XrefSection
	streams map[uint64]uint64
	records []parsedRecord
}

// snapshotPayload is the versioned, self-contained export of the guard state.
type snapshotPayload struct {
	Magic    string        `json:"magic"`
	Version  int           `json:"version"`
	Config   XrefConfig    `json:"config"`
	Parses   int           `json:"parses"`
	Accepted int           `json:"accepted"`
	Rejected int           `json:"rejected"`
	Freed    int           `json:"freed"`
	Sections []XrefSection `json:"sections"`
	Objects  []ObjectRef   `json:"objects"`
}

// PdfXrefStreamGuard reports the latest accepted index after validating a
// whole cross reference chain.
type PdfXrefStreamGuard struct {
	cfg XrefConfig
	mu  sync.Mutex

	idx *xrefIndex

	parses   int
	accepted int
	rejected int
}

// NewPdfXrefStreamGuard builds a guard with no accepted index.
func NewPdfXrefStreamGuard(cfg XrefConfig) *PdfXrefStreamGuard {
	return &PdfXrefStreamGuard{cfg: cfg}
}

// Config returns the bounds the guard was built with.
func (g *PdfXrefStreamGuard) Config() XrefConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

func isMarkerSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}

// ReadStartMarker locates the start marker in the file tail and returns the
// declared offset of the newest section.
func (g *PdfXrefStreamGuard) ReadStartMarker(data []byte) (uint64, error) {
	window := data
	if len(data) > markerTailWindow {
		window = data[len(data)-markerTailWindow:]
	}

	keyword := []byte(startMarkerKeyword)
	pos := bytes.LastIndex(window, keyword)
	if pos < 0 {
		return 0, ErrNoStartMarker
	}

	rest := window[pos+len(keyword):]
	p := 0
	for p < len(rest) && isMarkerSpace(rest[p]) {
		p++
	}

	var offset uint64
	digits := 0
	for p < len(rest) && rest[p] >= '0' && rest[p] <= '9' {
		digit := uint64(rest[p] - '0')
		if offset > (math.MaxUint64-digit)/10 {
			return 0, ErrBadStartMarker
		}
		offset = offset*10 + digit
		p++
		digits++
	}
	if digits == 0 {
		return 0, ErrBadStartMarker
	}

	for p < len(rest) && isMarkerSpace(rest[p]) {
		p++
	}
	if p+len(eofMarker) > len(rest) || string(rest[p:p+len(eofMarker)]) != eofMarker {
		return 0, ErrBadStartMarker
	}
	return offset, nil
}

// readBigField decodes a width-byte big-endian record field.
func readBigField(data []byte, pos uint64, width int) uint64 {
	var value uint64
	for i := 0; i < width; i++ {
		value = (value << 8) | uint64(data[pos+uint64(i)])
	}
	return value
}

// parseXrefSection validates and decodes one section block at offset. Every
// byte range it touches is bounds checked against data first.
func parseXrefSection(data []byte, offset uint64, cfg XrefConfig) (*parsedSection, error) {
	dataLen := uint64(len(data))
	if offset > dataLen || dataLen-offset < XrefHeaderSize {
		return nil, ErrSectionOutOfRange
	}

	header := data[offset : offset+XrefHeaderSize]
	if string(header[0:4]) != XrefMagic {
		return nil, ErrBadSection
	}

	gen := binary.LittleEndian.Uint32(header[4:8])
	start := uint64(binary.LittleEndian.Uint32(header[8:12]))
	count := uint64(binary.LittleEndian.Uint32(header[12:16]))
	widthType := int(header[16])
	widthField1 := int(header[17])
	widthField2 := int(header[18])
	streamCount := uint64(binary.LittleEndian.Uint32(header[20:24]))
	declaredStreamLen := uint64(binary.LittleEndian.Uint32(header[24:28]))
	prev := binary.LittleEndian.Uint64(header[28:36])

	if widthType < 1 || widthType > 8 ||
		widthField1 < 1 || widthField1 > 8 ||
		widthField2 < 1 || widthField2 > 8 {
		return nil, ErrBadWidths
	}

	recordWidth := widthType + widthField1 + widthField2
	recordBytes := count * uint64(recordWidth)
	if declaredStreamLen != recordBytes {
		return nil, ErrStreamLength
	}

	if cfg.MaxStreamLen > 0 && recordBytes > uint64(cfg.MaxStreamLen) {
		return nil, ErrStreamBudget
	}
	if cfg.MaxObjectStreams > 0 && streamCount > uint64(cfg.MaxObjectStreams) {
		return nil, ErrStreamBudget
	}

	bodySize := streamCount*8 + recordBytes
	sectionEnd := offset + uint64(XrefHeaderSize) + bodySize
	if sectionEnd < offset || sectionEnd > dataLen {
		return nil, ErrSectionOutOfRange
	}

	parsed := &parsedSection{
		section: XrefSection{
			Offset:    offset,
			Gen:       gen,
			Start:     start,
			Count:     count,
			Widths:    [3]int{widthType, widthField1, widthField2},
			StreamLen: recordBytes,
			Prev:      prev,
			Streams:   int(streamCount),
		},
		streams: make(map[uint64]uint64, streamCount),
		records: make([]parsedRecord, 0, count),
	}

	directoryPos := offset + uint64(XrefHeaderSize)
	for i := uint64(0); i < streamCount; i++ {
		pos := directoryPos + i*8
		streamNumber := uint64(binary.LittleEndian.Uint32(data[pos : pos+4]))
		objectCount := uint64(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		parsed.streams[streamNumber] = objectCount
	}

	recordsPos := directoryPos + streamCount*8
	for i := uint64(0); i < count; i++ {
		pos := recordsPos + i*uint64(recordWidth)
		entryType := readBigField(data, pos, widthType)
		field1 := readBigField(data, pos+uint64(widthType), widthField1)
		field2 := readBigField(data, pos+uint64(widthType+widthField1), widthField2)

		record := parsedRecord{
			number: start + i,
			typ:    entryType,
			field1: field1,
			field2: field2,
		}

		switch entryType {
		case EntryFree:
			// Explicit deletion marker; no address to validate.
		case EntryInFile:
			if field1 > dataLen {
				return nil, ErrObjectOutOfRange
			}
		case EntryCompressed:
			declaredCount, ok := parsed.streams[field1]
			if !ok {
				return nil, ErrStreamUnknown
			}
			if field2 >= declaredCount {
				return nil, ErrStreamIndex
			}
		default:
			return nil, ErrBadEntryType
		}

		parsed.records = append(parsed.records, record)
	}

	return parsed, nil
}

// mergedEntry is one winning record after applying the newest-wins merge.
type mergedEntry struct {
	ref   ObjectRef
	freed bool
}

// buildIndex walks the whole chain, validates every segment and record and
// produces a complete candidate index. It never mutates the published index.
func (g *PdfXrefStreamGuard) buildIndex(data []byte) (*xrefIndex, XrefReport, error) {
	newestOffset, err := g.ReadStartMarker(data)
	if err != nil {
		return nil, XrefReport{}, err
	}

	cfg := g.cfg
	chain := make([]*parsedSection, 0, 4)
	current := newestOffset
	visited := make(map[uint64]struct{})

	for {
		if cfg.MaxSections > 0 && len(chain) >= cfg.MaxSections {
			return nil, XrefReport{}, ErrSectionBudget
		}
		if _, seen := visited[current]; seen {
			return nil, XrefReport{}, ErrChainSelf
		}
		visited[current] = struct{}{}

		section, err := parseXrefSection(data, current, cfg)
		if err != nil {
			return nil, XrefReport{}, err
		}
		section.section.Index = len(chain)
		chain = append(chain, section)

		prev := section.section.Prev
		if prev == 0 {
			break
		}
		if prev == current {
			return nil, XrefReport{}, ErrChainSelf
		}
		if prev > current {
			return nil, XrefReport{}, ErrChainBackward
		}

		dataLen := uint64(len(data))
		if prev > dataLen || dataLen-prev < XrefHeaderSize {
			return nil, XrefReport{}, ErrSectionOutOfRange
		}
		current = prev
	}

	// Chain order is newest to oldest, so the first record seen for an
	// object number is the authoritative one. A type 0 record installs a
	// tombstone that prevents older sections from resurrecting the object.
	table := make(map[uint64]mergedEntry)
	for sectionIndex, section := range chain {
		for _, record := range section.records {
			if _, exists := table[record.number]; exists {
				continue
			}
			entry := mergedEntry{}
			switch record.typ {
			case EntryFree:
				entry.freed = true
			case EntryInFile:
				entry.ref = ObjectRef{
					Number:  record.number,
					Section: sectionIndex,
					Type:    int(record.typ),
					Offset:  record.field1,
				}
			case EntryCompressed:
				entry.ref = ObjectRef{
					Number:       record.number,
					Section:      sectionIndex,
					Type:         int(record.typ),
					StreamNumber: record.field1,
					StreamIndex:  record.field2,
				}
			}
			table[record.number] = entry
		}
	}

	// Every object stream declared by any chain directory must be backed by a
	// visible type 1 record for the stream object itself in the merged table.
	for _, section := range chain {
		for streamNumber := range section.streams {
			entry, ok := table[streamNumber]
			if !ok || entry.freed || entry.ref.Type != EntryInFile {
				return nil, XrefReport{}, ErrStreamUnknown
			}
		}
	}

	objects := make([]ObjectRef, 0, len(table))
	byNumber := make(map[uint64]ObjectRef, len(table))
	freed := 0
	for _, entry := range table {
		if entry.freed {
			freed++
			continue
		}
		objects = append(objects, entry.ref)
		byNumber[entry.ref.Number] = entry.ref
	}
	sort.Slice(objects, func(i, j int) bool {
		return objects[i].Number < objects[j].Number
	})

	if cfg.MaxObjects > 0 && len(objects) > cfg.MaxObjects {
		return nil, XrefReport{}, ErrObjectBudget
	}

	sections := make([]XrefSection, 0, len(chain))
	for _, section := range chain {
		sections = append(sections, section.section)
	}

	index := &xrefIndex{
		sections: sections,
		objects:  objects,
		byNumber: byNumber,
		freed:    freed,
	}
	report := XrefReport{
		Sections: append([]XrefSection(nil), sections...),
		Visible:  len(objects),
		Freed:    freed,
	}
	return index, report, nil
}

// Parse walks the whole chain and atomically replaces the accepted index.
func (g *PdfXrefStreamGuard) Parse(data []byte) (XrefReport, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	index, report, err := g.buildIndex(data)
	g.parses++
	if err != nil {
		g.rejected++
		return XrefReport{}, err
	}

	g.accepted++
	g.idx = index
	report.Generation = g.accepted
	return report, nil
}

// Resolve returns the visible object with the given number.
func (g *PdfXrefStreamGuard) Resolve(number uint64) (ObjectRef, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.idx == nil {
		return ObjectRef{}, false
	}
	ref, ok := g.idx.byNumber[number]
	return ref, ok
}

// Objects returns the visible objects ordered by object number.
func (g *PdfXrefStreamGuard) Objects() []ObjectRef {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.idx == nil {
		return nil
	}
	return append([]ObjectRef(nil), g.idx.objects...)
}

// Sections returns the accepted chain in newest to oldest order.
func (g *PdfXrefStreamGuard) Sections() []XrefSection {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.idx == nil {
		return nil
	}
	return append([]XrefSection(nil), g.idx.sections...)
}

// Generation returns the number of accepted parses.
func (g *PdfXrefStreamGuard) Generation() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.accepted
}

// Stats reports parse, accept and reject counters.
func (g *PdfXrefStreamGuard) Stats() XrefStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := XrefStats{
		Parses:   g.parses,
		Accepted: g.accepted,
		Rejected: g.rejected,
	}
	if g.idx != nil {
		stats.Sections = len(g.idx.sections)
		stats.Objects = len(g.idx.objects)
	}
	return stats
}

// Snapshot exports the accepted index, bounds and counters.
func (g *PdfXrefStreamGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	payload := snapshotPayload{
		Magic:    snapshotMagic,
		Version:  int(snapshotVersion),
		Config:   g.cfg,
		Parses:   g.parses,
		Accepted: g.accepted,
		Rejected: g.rejected,
	}
	if g.idx != nil {
		payload.Freed = g.idx.freed
		payload.Sections = append([]XrefSection(nil), g.idx.sections...)
		payload.Objects = append([]ObjectRef(nil), g.idx.objects...)
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	snapshot := make([]byte, 0, snapshotHeaderSize+len(body))
	snapshot = append(snapshot, []byte(snapshotMagic)...)
	snapshot = append(snapshot, byte(snapshotVersion), byte(snapshotVersion>>8), 0, 0)
	snapshot = append(snapshot, body...)
	return snapshot, nil
}

// Restore replaces the whole guard state from a snapshot.
func (g *PdfXrefStreamGuard) Restore(data []byte) error {
	if len(data) < snapshotHeaderSize {
		return ErrBadSnapshot
	}
	if string(data[0:4]) != snapshotMagic {
		return ErrBadSnapshot
	}
	version := binary.LittleEndian.Uint16(data[4:6])
	if version != snapshotVersion {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data[snapshotHeaderSize:], &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.Version != int(snapshotVersion) {
		return ErrBadSnapshot
	}

	index := &xrefIndex{
		sections: payload.Sections,
		objects:  payload.Objects,
		byNumber: make(map[uint64]ObjectRef, len(payload.Objects)),
		freed:    payload.Freed,
	}
	for _, ref := range index.objects {
		index.byNumber[ref.Number] = ref
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = payload.Config
	g.parses = payload.Parses
	g.accepted = payload.Accepted
	g.rejected = payload.Rejected
	g.idx = index
	return nil
}
