package task

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"sync"
)

// Errors reported while decoding and validating the program header layout.
var (
	ErrShortImage        = errors.New("image shorter than the file header")
	ErrBadMagic          = errors.New("bad executable magic")
	ErrUnsupported       = errors.New("unsupported class or byte order")
	ErrBadHeader         = errors.New("malformed file header")
	ErrHeaderBudget      = errors.New("program header budget exhausted")
	ErrSectionBudget     = errors.New("section budget exhausted")
	ErrStrTabBudget      = errors.New("section name table budget exhausted")
	ErrTableOutOfRange   = errors.New("header table outside the image")
	ErrSegmentOutOfRange = errors.New("segment file range outside the image")
	ErrVaddrWrap         = errors.New("virtual address range wraps around")
	ErrSegmentAlign      = errors.New("loadable segment alignment violated")
	ErrSegmentSize       = errors.New("loadable segment file size exceeds memory size")
	ErrSegmentOverlap    = errors.New("segment file ranges overlap")
	ErrVaddrOverlap      = errors.New("loadable virtual ranges overlap")
	ErrSectionName       = errors.New("section name outside the string table")
	ErrBadSnapshot       = errors.New("malformed layout snapshot")
)

// Program header types used by the validator.
const (
	SegTypeLoad uint32 = 1
	SegTypeNote uint32 = 4
)

const (
	elfHeaderSize = 64
	phdrSize      = 56
	shdrSize      = 64

	elfMagicByte0 = 0x7f
	elfMagicByte1 = byte('E')
	elfMagicByte2 = byte('L')
	elfMagicByte3 = byte('F')

	elfClass64    = 2
	elfDataLittle = 1

	snapshotMagic   = "gsb/batch65-go-safety-vuln-01/elf-segment-overlap-guard"
	snapshotVersion = 1
)

// Stable rejection reason codes recorded by LastReject and preserved by
// snapshots. The overlap code is part of the observable contract.
const (
	reasonShortImage        = "short-image"
	reasonBadMagic          = "bad-magic"
	reasonUnsupported       = "unsupported"
	reasonBadHeader         = "bad-header"
	reasonHeaderBudget      = "header-budget"
	reasonSectionBudget     = "section-budget"
	reasonStrTabBudget      = "strtab-budget"
	reasonTableOutOfRange   = "table-out-of-range"
	reasonSegmentOutOfRange = "segment-out-of-range"
	reasonVaddrWrap         = "vaddr-wrap"
	reasonSegmentAlign      = "segment-align"
	reasonSegmentSize       = "segment-size"
	reasonSegmentOverlap    = "segment-overlap"
	reasonVaddrOverlap      = "vaddr-overlap"
	reasonSectionName       = "section-name"
)

// ElfConfig bounds header counts, the section name table and the page size
// used for loadable segments. Non-positive counts mean no bound; a zero page
// size disables page alignment checks.
type ElfConfig struct {
	MaxProgramHeaders int
	MaxSections       int
	MaxStrTabLen      int
	PageSize          uint64
}

// FileHeader is the fixed executable header used by the validator.
type FileHeader struct {
	Class      int
	Data       int
	PHOff      uint64
	PHEntSize  int
	PHNum      int
	SHOff      uint64
	SHEntSize  int
	SHNum      int
	SHStrIndex int
}

// Segment is one decoded program header.
type Segment struct {
	Index    int
	Type     uint32
	Flags    uint32
	Offset   uint64
	Vaddr    uint64
	FileSize uint64
	MemSize  uint64
	Align    uint64
}

// SectionName is one decoded section name.
type SectionName struct {
	Index      int
	Name       string
	NameOffset uint32
}

// SegmentReport is the complete accepted view of one image.
type SegmentReport struct {
	Header   FileHeader
	Segments []Segment
	Loadable []Segment
	Names    []SectionName
	FileSize int
}

// RejectInfo records the most recent refusal reason and the object index it
// refers to. Index is -1 for image-level faults without a concrete object.
type RejectInfo struct {
	Reason string
	Index  int
}

// ElfStats reports parse counters.
type ElfStats struct {
	Parses   int
	Accepted int
	Rejected int
	Segments int
	Sections int
}

// ElfSegmentOverlapGuard validates program header tables, segment ranges and
// section name tables without exposing partial results.
type ElfSegmentOverlapGuard struct {
	cfg        ElfConfig
	mu         sync.Mutex
	stats      ElfStats
	lastReject RejectInfo
	hasReject  bool
}

// reject carries a sentinel error together with the stable reason code and
// the zero-based index of the offending object.
type reject struct {
	code  string
	index int
	err   error
}

func (r *reject) Error() string { return r.err.Error() }

func (r *reject) Unwrap() error { return r.err }

func newReject(code string, index int, sentinel error) *reject {
	return &reject{code: code, index: index, err: sentinel}
}

// NewElfSegmentOverlapGuard builds a validator with the given bounds.
func NewElfSegmentOverlapGuard(cfg ElfConfig) *ElfSegmentOverlapGuard {
	return &ElfSegmentOverlapGuard{cfg: cfg}
}

// Config returns the bounds the validator was built with.
func (g *ElfSegmentOverlapGuard) Config() ElfConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// Stats reports parse, accept and reject counters plus the cumulative number
// of accepted segments and section names.
func (g *ElfSegmentOverlapGuard) Stats() ElfStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// LastReject returns the refusal recorded by the most recent parse. A
// successful parse clears it.
func (g *ElfSegmentOverlapGuard) LastReject() (RejectInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.lastReject, g.hasReject
}

// addChecked returns base+size unless the addition wraps uint64.
func addChecked(base, size uint64) (uint64, bool) {
	if size > math.MaxUint64-base {
		return 0, false
	}
	return base + size, true
}

// tableEnd computes base + count*entrySize with multiplication and addition
// overflow detection. An empty table (zero count) contributes no bytes.
func tableEnd(base uint64, count, entrySize int) (uint64, bool) {
	if count <= 0 || entrySize <= 0 {
		return base, true
	}
	totalCount := uint64(count)
	entry := uint64(entrySize)
	if totalCount > math.MaxUint64/entry {
		return 0, false
	}
	size := totalCount * entry
	return addChecked(base, size)
}

// spanInFile reports whether the half-open span [off, off+size) is fully
// inside an image of fileLen bytes. Overflow and an exclusive end that
// reaches or passes EOF are treated as out of range (fail closed).
func spanInFile(off, size uint64, fileLen int) bool {
	end, ok := addChecked(off, size)
	if !ok {
		return false
	}
	return end < uint64(fileLen)
}

// decodeFileHeader verifies the fixed 64-byte header and decodes the fields
// the guard needs.
func decodeFileHeader(image []byte) (FileHeader, *reject) {
	if len(image) < elfHeaderSize {
		return FileHeader{}, newReject(reasonShortImage, -1, ErrShortImage)
	}
	if image[0] != elfMagicByte0 || image[1] != elfMagicByte1 ||
		image[2] != elfMagicByte2 || image[3] != elfMagicByte3 {
		return FileHeader{}, newReject(reasonBadMagic, -1, ErrBadMagic)
	}
	if image[4] != elfClass64 || image[5] != elfDataLittle {
		return FileHeader{}, newReject(reasonUnsupported, -1, ErrUnsupported)
	}
	return FileHeader{
		Class:      int(image[4]),
		Data:       int(image[5]),
		PHOff:      binary.LittleEndian.Uint64(image[32:40]),
		SHOff:      binary.LittleEndian.Uint64(image[40:48]),
		PHEntSize:  int(binary.LittleEndian.Uint16(image[54:56])),
		PHNum:      int(binary.LittleEndian.Uint16(image[56:58])),
		SHEntSize:  int(binary.LittleEndian.Uint16(image[58:60])),
		SHNum:      int(binary.LittleEndian.Uint16(image[60:62])),
		SHStrIndex: int(binary.LittleEndian.Uint16(image[62:64])),
	}, nil
}

// validateHeaderLayout checks entry sizes, the e_shstrndx range, the count
// budgets and the full placement of the program and section header tables.
func validateHeaderLayout(header FileHeader, cfg ElfConfig, fileLen int) *reject {
	if header.PHNum > 0 && header.PHEntSize != phdrSize {
		return newReject(reasonBadHeader, -1, ErrBadHeader)
	}
	if header.SHNum > 0 && header.SHEntSize != shdrSize {
		return newReject(reasonBadHeader, -1, ErrBadHeader)
	}
	if header.SHNum > 0 && header.SHStrIndex >= header.SHNum {
		return newReject(reasonBadHeader, header.SHStrIndex, ErrBadHeader)
	}
	if cfg.MaxProgramHeaders > 0 && header.PHNum > cfg.MaxProgramHeaders {
		return newReject(reasonHeaderBudget, -1, ErrHeaderBudget)
	}
	if cfg.MaxSections > 0 && header.SHNum > cfg.MaxSections {
		return newReject(reasonSectionBudget, -1, ErrSectionBudget)
	}
	if header.PHNum > 0 {
		end, ok := tableEnd(header.PHOff, header.PHNum, header.PHEntSize)
		if !ok || end >= uint64(fileLen) {
			return newReject(reasonTableOutOfRange, -1, ErrTableOutOfRange)
		}
	}
	if header.SHNum > 0 {
		end, ok := tableEnd(header.SHOff, header.SHNum, header.SHEntSize)
		if !ok || end >= uint64(fileLen) {
			return newReject(reasonTableOutOfRange, -1, ErrTableOutOfRange)
		}
	}
	return nil
}

// Header decodes and validates the fixed file header together with the
// header-table budgets and bounds.
func (g *ElfSegmentOverlapGuard) Header(image []byte) (FileHeader, error) {
	g.mu.Lock()
	cfg := g.cfg
	g.mu.Unlock()
	header, rejectInfo := decodeFileHeader(image)
	if rejectInfo != nil {
		return FileHeader{}, rejectInfo.err
	}
	if rejectInfo := validateHeaderLayout(header, cfg, len(image)); rejectInfo != nil {
		return FileHeader{}, rejectInfo.err
	}
	return header, nil
}

// decodeSegments reads every program header entry in table order. The caller
// has already verified the complete table range.
func decodeSegments(image []byte, header FileHeader) []Segment {
	segments := make([]Segment, 0, header.PHNum)
	for index := 0; index < header.PHNum; index++ {
		start := int(header.PHOff) + index*phdrSize
		entry := image[start : start+phdrSize]
		segments = append(segments, Segment{
			Index:    index,
			Type:     binary.LittleEndian.Uint32(entry[0:4]),
			Flags:    binary.LittleEndian.Uint32(entry[4:8]),
			Offset:   binary.LittleEndian.Uint64(entry[8:16]),
			Vaddr:    binary.LittleEndian.Uint64(entry[16:24]),
			FileSize: binary.LittleEndian.Uint64(entry[32:40]),
			MemSize:  binary.LittleEndian.Uint64(entry[40:48]),
			Align:    binary.LittleEndian.Uint64(entry[48:56]),
		})
	}
	return segments
}

// validateSegmentRules checks the per-segment wrap, size and alignment
// invariants. It cannot check file-length containment because it receives
// only the decoded segment. Non-loadable segments skip the size, page and
// p_align rules; wrap checks still apply to every segment.
func validateSegmentRules(seg Segment, pageSize uint64) *reject {
	if _, ok := addChecked(seg.Offset, seg.FileSize); !ok {
		return newReject(reasonSegmentOutOfRange, seg.Index, ErrSegmentOutOfRange)
	}
	if _, ok := addChecked(seg.Vaddr, seg.MemSize); !ok {
		return newReject(reasonVaddrWrap, seg.Index, ErrVaddrWrap)
	}
	if seg.Type != SegTypeLoad {
		return nil
	}
	if seg.FileSize > seg.MemSize {
		return newReject(reasonSegmentSize, seg.Index, ErrSegmentSize)
	}
	if pageSize != 0 && (seg.Vaddr%pageSize != 0 || seg.Offset%pageSize != 0) {
		return newReject(reasonSegmentAlign, seg.Index, ErrSegmentAlign)
	}
	if seg.Align > 1 {
		if seg.Align&(seg.Align-1) != 0 {
			return newReject(reasonSegmentAlign, seg.Index, ErrSegmentAlign)
		}
		if seg.Vaddr%seg.Align != seg.Offset%seg.Align {
			return newReject(reasonSegmentAlign, seg.Index, ErrSegmentAlign)
		}
	}
	return nil
}

// ValidateSegment checks one decoded segment for range wrap, sizes and
// loadable alignment.
func (g *ElfSegmentOverlapGuard) ValidateSegment(seg Segment) error {
	g.mu.Lock()
	pageSize := g.cfg.PageSize
	g.mu.Unlock()
	if rejectInfo := validateSegmentRules(seg, pageSize); rejectInfo != nil {
		return rejectInfo.err
	}
	return nil
}

// rangesOverlap reports whether two non-empty half-open intervals intersect.
func rangesOverlap(startA, endA, startB, endB uint64) bool {
	return startA < endB && startB < endA
}

// checkFileOverlaps enforces pairwise disjoint file ranges. Zero-length
// segments do not participate. The reported index is the later segment in
// program-header order.
func checkFileOverlaps(segments []Segment) *reject {
	for i := 0; i < len(segments); i++ {
		current := segments[i]
		if current.FileSize == 0 {
			continue
		}
		currentEnd, _ := addChecked(current.Offset, current.FileSize)
		for j := 0; j < i; j++ {
			previous := segments[j]
			if previous.FileSize == 0 {
				continue
			}
			previousEnd, _ := addChecked(previous.Offset, previous.FileSize)
			if rangesOverlap(current.Offset, currentEnd, previous.Offset, previousEnd) {
				return newReject(reasonSegmentOverlap, current.Index, ErrSegmentOverlap)
			}
		}
	}
	return nil
}

// checkVaddrOverlaps enforces pairwise disjoint virtual ranges for
// non-empty loadable segments. The virtual extent uses MemSize (which
// includes the zero-filled BSS tail); FileSize never contributes to it.
func checkVaddrOverlaps(segments []Segment) *reject {
	for i := 0; i < len(segments); i++ {
		current := segments[i]
		if current.Type != SegTypeLoad || current.MemSize == 0 {
			continue
		}
		currentEnd, _ := addChecked(current.Vaddr, current.MemSize)
		for j := 0; j < i; j++ {
			previous := segments[j]
			if previous.Type != SegTypeLoad || previous.MemSize == 0 {
				continue
			}
			previousEnd, _ := addChecked(previous.Vaddr, previous.MemSize)
			if rangesOverlap(current.Vaddr, currentEnd, previous.Vaddr, previousEnd) {
				return newReject(reasonVaddrOverlap, current.Index, ErrVaddrOverlap)
			}
		}
	}
	return nil
}

// ValidateSegments checks a decoded segment list for per-segment faults and
// pairwise file and virtual range overlap.
func (g *ElfSegmentOverlapGuard) ValidateSegments(segments []Segment) error {
	g.mu.Lock()
	pageSize := g.cfg.PageSize
	g.mu.Unlock()
	for i := range segments {
		if rejectInfo := validateSegmentRules(segments[i], pageSize); rejectInfo != nil {
			return rejectInfo.err
		}
	}
	if rejectInfo := checkFileOverlaps(segments); rejectInfo != nil {
		return rejectInfo.err
	}
	if rejectInfo := checkVaddrOverlaps(segments); rejectInfo != nil {
		return rejectInfo.err
	}
	return nil
}

// decodeSectionNames resolves the string table section named by e_shstrndx,
// verifies its placement and length budget, and decodes every section name
// with an explicit NUL-termination check inside the table.
func decodeSectionNames(image []byte, header FileHeader, cfg ElfConfig) ([]SectionName, *reject) {
	names := make([]SectionName, 0, header.SHNum)
	if header.SHNum == 0 {
		return names, nil
	}
	strHeaderStart := int(header.SHOff) + header.SHStrIndex*shdrSize
	strHeader := image[strHeaderStart : strHeaderStart+shdrSize]
	strOff := binary.LittleEndian.Uint64(strHeader[24:32])
	strLen := binary.LittleEndian.Uint64(strHeader[32:40])

	// Table placement is adjudicated before the length budget so a table
	// running past EOF maps to ErrSectionName.
	if !spanInFile(strOff, strLen, len(image)) {
		return nil, newReject(reasonSectionName, header.SHStrIndex, ErrSectionName)
	}
	if cfg.MaxStrTabLen > 0 && strLen > uint64(cfg.MaxStrTabLen) {
		return nil, newReject(reasonStrTabBudget, header.SHStrIndex, ErrStrTabBudget)
	}
	table := image[int(strOff) : int(strOff)+int(strLen)]
	for index := 0; index < header.SHNum; index++ {
		sectionStart := int(header.SHOff) + index*shdrSize
		nameOffset := binary.LittleEndian.Uint32(image[sectionStart : sectionStart+4])
		if uint64(nameOffset) >= strLen {
			return nil, newReject(reasonSectionName, index, ErrSectionName)
		}
		relative := int(nameOffset)
		nulRelative := bytes.IndexByte(table[relative:], 0)
		if nulRelative < 0 {
			return nil, newReject(reasonSectionName, index, ErrSectionName)
		}
		names = append(names, SectionName{
			Index:      index,
			Name:       string(table[relative : relative+nulRelative]),
			NameOffset: nameOffset,
		})
	}
	return names, nil
}

// SectionNames decodes the section name table and all section names.
func (g *ElfSegmentOverlapGuard) SectionNames(image []byte) ([]SectionName, error) {
	g.mu.Lock()
	cfg := g.cfg
	g.mu.Unlock()
	header, rejectInfo := decodeFileHeader(image)
	if rejectInfo != nil {
		return nil, rejectInfo.err
	}
	if rejectInfo := validateHeaderLayout(header, cfg, len(image)); rejectInfo != nil {
		return nil, rejectInfo.err
	}
	names, rejectInfo := decodeSectionNames(image, header, cfg)
	if rejectInfo != nil {
		return nil, rejectInfo.err
	}
	return names, nil
}

// parseImage runs the whole fail-closed pipeline and returns the complete
// report only after every check passes; any failure yields a zero report.
func parseImage(image []byte, cfg ElfConfig) (SegmentReport, *reject) {
	header, rejectInfo := decodeFileHeader(image)
	if rejectInfo != nil {
		return SegmentReport{}, rejectInfo
	}
	if rejectInfo := validateHeaderLayout(header, cfg, len(image)); rejectInfo != nil {
		return SegmentReport{}, rejectInfo
	}
	segments := decodeSegments(image, header)
	for index := range segments {
		segment := segments[index]
		if !spanInFile(segment.Offset, segment.FileSize, len(image)) {
			return SegmentReport{}, newReject(reasonSegmentOutOfRange, segment.Index, ErrSegmentOutOfRange)
		}
		if rejectInfo := validateSegmentRules(segment, cfg.PageSize); rejectInfo != nil {
			return SegmentReport{}, rejectInfo
		}
	}
	if rejectInfo := checkFileOverlaps(segments); rejectInfo != nil {
		return SegmentReport{}, rejectInfo
	}
	if rejectInfo := checkVaddrOverlaps(segments); rejectInfo != nil {
		return SegmentReport{}, rejectInfo
	}
	names, rejectInfo := decodeSectionNames(image, header, cfg)
	if rejectInfo != nil {
		return SegmentReport{}, rejectInfo
	}
	loadable := make([]Segment, 0, len(segments))
	for _, segment := range segments {
		if segment.Type == SegTypeLoad {
			loadable = append(loadable, segment)
		}
	}
	return SegmentReport{
		Header:   header,
		Segments: segments,
		Loadable: loadable,
		Names:    names,
		FileSize: len(image),
	}, nil
}

// Parse validates the whole image and returns the complete segment report,
// or refuses the image without returning any segment.
func (g *ElfSegmentOverlapGuard) Parse(image []byte) (SegmentReport, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	cfg := g.cfg
	g.stats.Parses++
	report, rejectInfo := parseImage(image, cfg)
	if rejectInfo != nil {
		g.stats.Rejected++
		g.lastReject = RejectInfo{Reason: rejectInfo.code, Index: rejectInfo.index}
		g.hasReject = true
		return SegmentReport{}, rejectInfo.err
	}
	g.stats.Accepted++
	g.stats.Segments += len(report.Segments)
	g.stats.Sections += len(report.Names)
	g.lastReject = RejectInfo{}
	g.hasReject = false
	return report, nil
}

// snapshotEnvelope is the versioned, self-describing state blob.
type snapshotEnvelope struct {
	Magic     string     `json:"magic"`
	Version   int        `json:"version"`
	Config    ElfConfig  `json:"config"`
	Stats     ElfStats   `json:"stats"`
	HasReject bool       `json:"has_reject"`
	Reject    RejectInfo `json:"reject"`
}

// Snapshot exports the bounds, counters and last refusal.
func (g *ElfSegmentOverlapGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	envelope := snapshotEnvelope{
		Magic:     snapshotMagic,
		Version:   snapshotVersion,
		Config:    g.cfg,
		Stats:     g.stats,
		HasReject: g.hasReject,
		Reject:    g.lastReject,
	}
	return json.Marshal(envelope)
}

// Restore replaces the whole validator state from a snapshot. An empty,
// unrecognizable or version-mismatched payload is rejected with
// ErrBadSnapshot and the current state is left untouched.
func (g *ElfSegmentOverlapGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = envelope.Config
	g.stats = envelope.Stats
	g.hasReject = envelope.HasReject
	g.lastReject = envelope.Reject
	return nil
}
