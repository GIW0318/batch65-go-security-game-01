package task

import (
	"encoding/binary"
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch65-go-safety-vuln-01"
)

const (
	elfPHOff  = 0x100
	elfSHOff  = 0x200
	elfStrOff = 0x300
)

const elfStrTab = "\x00.text\x00.data\x00.shstrtab\x00"

func elfImage(size int) []byte { return make([]byte, size) }

func elfHeader(img []byte, class, data byte, phoff uint64, phentsize, phnum int, shoff uint64, shentsize, shnum, shstrndx int) {
	copy(img[0:4], []byte{0x7f, 'E', 'L', 'F'})
	img[4] = class
	img[5] = data
	img[6] = 1
	binary.LittleEndian.PutUint16(img[16:], 2)
	binary.LittleEndian.PutUint16(img[18:], 62)
	binary.LittleEndian.PutUint32(img[20:], 1)
	binary.LittleEndian.PutUint64(img[32:], phoff)
	binary.LittleEndian.PutUint64(img[40:], shoff)
	binary.LittleEndian.PutUint16(img[52:], 64)
	binary.LittleEndian.PutUint16(img[54:], uint16(phentsize))
	binary.LittleEndian.PutUint16(img[56:], uint16(phnum))
	binary.LittleEndian.PutUint16(img[58:], uint16(shentsize))
	binary.LittleEndian.PutUint16(img[60:], uint16(shnum))
	binary.LittleEndian.PutUint16(img[62:], uint16(shstrndx))
}

func elfPH(img []byte, index int, typ uint32, off, vaddr, filesz, memsz, align uint64) {
	b := img[elfPHOff+index*56:]
	binary.LittleEndian.PutUint32(b[0:], typ)
	binary.LittleEndian.PutUint32(b[4:], 4)
	binary.LittleEndian.PutUint64(b[8:], off)
	binary.LittleEndian.PutUint64(b[16:], vaddr)
	binary.LittleEndian.PutUint64(b[32:], filesz)
	binary.LittleEndian.PutUint64(b[40:], memsz)
	binary.LittleEndian.PutUint64(b[48:], align)
}

func elfSH(img []byte, index int, name, typ uint32, off, size uint64) {
	b := img[elfSHOff+index*64:]
	binary.LittleEndian.PutUint32(b[0:], name)
	binary.LittleEndian.PutUint32(b[4:], typ)
	binary.LittleEndian.PutUint64(b[24:], off)
	binary.LittleEndian.PutUint64(b[32:], size)
}

func elfSHName(img []byte, index int, name uint32) {
	binary.LittleEndian.PutUint32(img[elfSHOff+index*64:], name)
}

func buildValidImage() []byte {
	img := elfImage(0x2000)
	elfHeader(img, 2, 1, elfPHOff, 56, 1, elfSHOff, 64, 4, 3)
	elfPH(img, 0, impl.SegTypeLoad, 0x1000, 0x400000, 0x100, 0x200, 0x1000)
	elfSH(img, 0, 0, 0, 0, 0)
	elfSH(img, 1, 1, 1, 0x1000, 0x100)
	elfSH(img, 2, 7, 1, 0x1200, 0x100)
	elfSH(img, 3, 13, 3, elfStrOff, uint64(len(elfStrTab)))
	copy(img[elfStrOff:], elfStrTab)
	return img
}

func buildSingleSegment(typ uint32, off, vaddr, filesz, memsz, align uint64) []byte {
	img := elfImage(0x3000)
	elfHeader(img, 2, 1, elfPHOff, 56, 1, 0, 0, 0, 0)
	elfPH(img, 0, typ, off, vaddr, filesz, memsz, align)
	return img
}

func buildOverlapImage() []byte {
	img := elfImage(0x3000)
	elfHeader(img, 2, 1, elfPHOff, 56, 2, 0, 0, 0, 0)
	elfPH(img, 0, impl.SegTypeLoad, 0x1000, 0x400000, 0x1200, 0x1200, 0x1000)
	elfPH(img, 1, impl.SegTypeLoad, 0x2000, 0x500000, 0x200, 0x200, 0x1000)
	return img
}

func buildNameImage(size int, strOff, strSize uint64, shstrndx int, content string) []byte {
	img := elfImage(size)
	elfHeader(img, 2, 1, 0, 0, 0, elfSHOff, 64, 2, shstrndx)
	elfSH(img, 0, 0, 0, 0, 0)
	elfSH(img, 1, 0, 3, strOff, strSize)
	if content != "" && strOff+uint64(len(content)) <= uint64(len(img)) {
		copy(img[strOff:], content)
	}
	return img
}

func newElfGuard(maxPH, maxSections, maxStr int) *impl.ElfSegmentOverlapGuard {
	return impl.NewElfSegmentOverlapGuard(impl.ElfConfig{
		MaxProgramHeaders: maxPH,
		MaxSections:       maxSections,
		MaxStrTabLen:      maxStr,
		PageSize:          0x1000,
	})
}

func TestParseAcceptsMinimalImage(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	report, err := g.Parse(buildValidImage())
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if report.FileSize != 0x2000 {
		t.Fatalf("file size = %d, want 0x2000", report.FileSize)
	}
	if len(report.Segments) != 1 || len(report.Loadable) != 1 {
		t.Fatalf("segments = %d loadable = %d, want one of each", len(report.Segments), len(report.Loadable))
	}
	seg := report.Segments[0]
	if seg.Index != 0 || seg.Type != impl.SegTypeLoad || seg.Offset != 0x1000 || seg.Vaddr != 0x400000 ||
		seg.FileSize != 0x100 || seg.MemSize != 0x200 || seg.Align != 0x1000 {
		t.Fatalf("segment = %+v, want the declared loadable segment", seg)
	}
	if !reflect.DeepEqual(report.Loadable[0], seg) {
		t.Fatalf("loadable copy = %+v, want %+v", report.Loadable[0], seg)
	}
	if len(report.Names) != 4 {
		t.Fatalf("names = %+v, want four section names", report.Names)
	}
	want := []string{"", ".text", ".data", ".shstrtab"}
	for i, name := range report.Names {
		if name.Index != i || name.Name != want[i] {
			t.Fatalf("name %d = %+v, want %q", i, name, want[i])
		}
	}
	if report.Names[3].NameOffset != 13 {
		t.Fatalf("shstrtab name offset = %d, want 13", report.Names[3].NameOffset)
	}
	stats := g.Stats()
	if stats != (impl.ElfStats{Parses: 1, Accepted: 1, Rejected: 0, Segments: 1, Sections: 4}) {
		t.Fatalf("stats = %+v, want one accepted parse", stats)
	}
	if _, ok := g.LastReject(); ok {
		t.Fatal("LastReject reported a refusal after a successful parse")
	}
}

func TestHeaderRejectsShortAndUnsupportedImages(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	if _, err := g.Parse(make([]byte, 10)); !errors.Is(err, impl.ErrShortImage) {
		t.Fatalf("short image error = %v, want ErrShortImage", err)
	}
	badMagic := buildValidImage()
	badMagic[0] = 0
	if _, err := g.Parse(badMagic); !errors.Is(err, impl.ErrBadMagic) {
		t.Fatalf("bad magic error = %v, want ErrBadMagic", err)
	}
	badClass := buildValidImage()
	badClass[4] = 1
	if _, err := g.Parse(badClass); !errors.Is(err, impl.ErrUnsupported) {
		t.Fatalf("bad class error = %v, want ErrUnsupported", err)
	}
	badData := buildValidImage()
	badData[5] = 2
	if _, err := g.Parse(badData); !errors.Is(err, impl.ErrUnsupported) {
		t.Fatalf("bad byte order error = %v, want ErrUnsupported", err)
	}
	stats := g.Stats()
	if stats.Parses != 4 || stats.Accepted != 0 || stats.Rejected != 4 {
		t.Fatalf("stats = %+v, want four rejected parses", stats)
	}
}

func TestHeaderTableBoundsAndBudgets(t *testing.T) {
	rangeGuard := newElfGuard(16, 16, 0x100)
	short := elfImage(0x100)
	elfHeader(short, 2, 1, 0xd0, 56, 1, 0, 0, 0, 0)
	if _, err := rangeGuard.Parse(short); !errors.Is(err, impl.ErrTableOutOfRange) {
		t.Fatalf("program table past end error = %v, want ErrTableOutOfRange", err)
	}
	twoHeaders := elfImage(0x100)
	elfHeader(twoHeaders, 2, 1, 0x100, 56, 2, 0, 0, 0, 0)
	if _, err := rangeGuard.Parse(twoHeaders); !errors.Is(err, impl.ErrTableOutOfRange) {
		t.Fatalf("second header table error = %v, want ErrTableOutOfRange", err)
	}
	huge := elfImage(0x1000)
	elfHeader(huge, 2, 1, 0xffffffffffffffff, 56, 1, 0, 0, 0, 0)
	if _, err := rangeGuard.Parse(huge); !errors.Is(err, impl.ErrTableOutOfRange) {
		t.Fatalf("huge offset error = %v, want ErrTableOutOfRange", err)
	}
	sectionTable := elfImage(0x300)
	elfHeader(sectionTable, 2, 1, 0, 0, 0, elfSHOff, 64, 4, 3)
	if _, err := rangeGuard.Parse(sectionTable); !errors.Is(err, impl.ErrTableOutOfRange) {
		t.Fatalf("section table past end error = %v, want ErrTableOutOfRange", err)
	}
	budgetGuard := newElfGuard(1, 2, 0x100)
	tooManyHeaders := elfImage(0x1000)
	elfHeader(tooManyHeaders, 2, 1, elfPHOff, 56, 2, 0, 0, 0, 0)
	if _, err := budgetGuard.Parse(tooManyHeaders); !errors.Is(err, impl.ErrHeaderBudget) {
		t.Fatalf("program header budget error = %v, want ErrHeaderBudget", err)
	}
	tooManySections := elfImage(0x1000)
	elfHeader(tooManySections, 2, 1, 0, 0, 0, elfSHOff, 64, 4, 3)
	if _, err := budgetGuard.Parse(tooManySections); !errors.Is(err, impl.ErrSectionBudget) {
		t.Fatalf("section budget error = %v, want ErrSectionBudget", err)
	}
}

func TestHeaderRejectsEntrySizeAndNameIndex(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	badPH := elfImage(0x1000)
	elfHeader(badPH, 2, 1, elfPHOff, 32, 1, 0, 0, 0, 0)
	if _, err := g.Parse(badPH); !errors.Is(err, impl.ErrBadHeader) {
		t.Fatalf("program entry size error = %v, want ErrBadHeader", err)
	}
	badSH := elfImage(0x1000)
	elfHeader(badSH, 2, 1, 0, 0, 0, elfSHOff, 32, 1, 0)
	if _, err := g.Parse(badSH); !errors.Is(err, impl.ErrBadHeader) {
		t.Fatalf("section entry size error = %v, want ErrBadHeader", err)
	}
	badIndex := elfImage(0x1000)
	elfHeader(badIndex, 2, 1, 0, 0, 0, elfSHOff, 64, 2, 2)
	if _, err := g.Parse(badIndex); !errors.Is(err, impl.ErrBadHeader) {
		t.Fatalf("section name index error = %v, want ErrBadHeader", err)
	}
}

func TestSegmentFileRangeRejected(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	if _, err := g.Parse(buildSingleSegment(impl.SegTypeLoad, 0x1000, 0x400000, 0x2000, 0x2000, 0x1000)); !errors.Is(err, impl.ErrSegmentOutOfRange) {
		t.Fatalf("filesz past end error = %v, want ErrSegmentOutOfRange", err)
	}
	if _, err := g.Parse(buildSingleSegment(impl.SegTypeNote, 0x2fff, 0x400000, 2, 2, 1)); !errors.Is(err, impl.ErrSegmentOutOfRange) {
		t.Fatalf("offset past end error = %v, want ErrSegmentOutOfRange", err)
	}
	if _, err := g.Parse(buildSingleSegment(impl.SegTypeNote, 0xffffffffffffffff, 0x400000, 2, 2, 1)); !errors.Is(err, impl.ErrSegmentOutOfRange) {
		t.Fatalf("wrapping file range error = %v, want ErrSegmentOutOfRange", err)
	}
}

func TestSegmentVirtualAddressWrapRejected(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	img := buildSingleSegment(impl.SegTypeLoad, 0x1000, 0xfffffffffffff000, 0x100, 0x2000, 0x1000)
	if _, err := g.Parse(img); !errors.Is(err, impl.ErrVaddrWrap) {
		t.Fatalf("virtual range wrap error = %v, want ErrVaddrWrap", err)
	}
}

func TestSegmentFileOverlapRejected(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	report, err := g.Parse(buildOverlapImage())
	if !errors.Is(err, impl.ErrSegmentOverlap) {
		t.Fatalf("overlap error = %v, want ErrSegmentOverlap", err)
	}
	if len(report.Segments) != 0 || report.FileSize != 0 {
		t.Fatalf("refused parse returned a report: %+v", report)
	}
	reject, ok := g.LastReject()
	if !ok || reject.Reason != "segment-overlap" || reject.Index != 1 {
		t.Fatalf("last reject = %+v/%v, want segment-overlap at index 1", reject, ok)
	}
}

func TestLoadableVirtualOverlapRejected(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	img := elfImage(0x3000)
	elfHeader(img, 2, 1, elfPHOff, 56, 2, 0, 0, 0, 0)
	elfPH(img, 0, impl.SegTypeLoad, 0x1000, 0x400000, 0x100, 0x2000, 0x1000)
	elfPH(img, 1, impl.SegTypeLoad, 0x2000, 0x401000, 0x100, 0x100, 0x1000)
	if _, err := g.Parse(img); !errors.Is(err, impl.ErrVaddrOverlap) {
		t.Fatalf("virtual overlap error = %v, want ErrVaddrOverlap", err)
	}
}

func TestLoadableAlignmentAndSize(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	if _, err := g.Parse(buildSingleSegment(impl.SegTypeLoad, 0x1000, 0x400123, 0x100, 0x200, 0x1000)); !errors.Is(err, impl.ErrSegmentAlign) {
		t.Fatalf("unaligned vaddr error = %v, want ErrSegmentAlign", err)
	}
	if _, err := g.Parse(buildSingleSegment(impl.SegTypeLoad, 0x1123, 0x400000, 0x100, 0x200, 0x1000)); !errors.Is(err, impl.ErrSegmentAlign) {
		t.Fatalf("unaligned offset error = %v, want ErrSegmentAlign", err)
	}
	if _, err := g.Parse(buildSingleSegment(impl.SegTypeLoad, 0x1000, 0x400000, 0x100, 0x200, 3)); !errors.Is(err, impl.ErrSegmentAlign) {
		t.Fatalf("non power of two align error = %v, want ErrSegmentAlign", err)
	}
	if _, err := g.Parse(buildSingleSegment(impl.SegTypeLoad, 0x1000, 0x400000, 0x300, 0x200, 0x1000)); !errors.Is(err, impl.ErrSegmentSize) {
		t.Fatalf("file size above memory size error = %v, want ErrSegmentSize", err)
	}
}

func TestNonLoadableSegmentSkipsPageRules(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	report, err := g.Parse(buildSingleSegment(impl.SegTypeNote, 0x123, 0x400123, 0x40, 0x10, 1))
	if err != nil {
		t.Fatalf("Parse of a note segment failed: %v", err)
	}
	if len(report.Segments) != 1 || report.Segments[0].Type != impl.SegTypeNote {
		t.Fatalf("segments = %+v, want one note segment", report.Segments)
	}
	if len(report.Loadable) != 0 {
		t.Fatalf("loadable = %+v, want none", report.Loadable)
	}
}

func TestSectionNameTableBounds(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	if _, err := g.Parse(buildNameImage(0x1000, 0x2000, 22, 1, "")); !errors.Is(err, impl.ErrSectionName) {
		t.Fatalf("name table offset error = %v, want ErrSectionName", err)
	}
	if _, err := g.Parse(buildNameImage(0x1000, elfStrOff, 0x2000, 1, elfStrTab)); !errors.Is(err, impl.ErrSectionName) {
		t.Fatalf("name table size error = %v, want ErrSectionName", err)
	}
	budget := impl.NewElfSegmentOverlapGuard(impl.ElfConfig{MaxProgramHeaders: 8, MaxSections: 8, MaxStrTabLen: 8, PageSize: 0x1000})
	if _, err := budget.Parse(buildNameImage(0x1000, elfStrOff, uint64(len(elfStrTab)), 1, elfStrTab)); !errors.Is(err, impl.ErrStrTabBudget) {
		t.Fatalf("name table budget error = %v, want ErrStrTabBudget", err)
	}
	if _, err := g.Parse(buildNameImage(0x1000, elfStrOff, 5, 2, "\x00abc\x00")); !errors.Is(err, impl.ErrBadHeader) {
		t.Fatalf("name table section index error = %v, want ErrBadHeader", err)
	}
}

func TestSectionNameIndexAndTermination(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	unterminated := buildNameImage(0x1000, elfStrOff, 3, 1, "abc")
	if _, err := g.Parse(unterminated); !errors.Is(err, impl.ErrSectionName) {
		t.Fatalf("unterminated name error = %v, want ErrSectionName", err)
	}
	outOfRange := buildNameImage(0x1000, elfStrOff, 5, 1, "\x00abc\x00")
	elfSHName(outOfRange, 1, 6)
	if _, err := g.Parse(outOfRange); !errors.Is(err, impl.ErrSectionName) {
		t.Fatalf("name index past table error = %v, want ErrSectionName", err)
	}
}

func TestSectionNamesDecoded(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	names, err := g.SectionNames(buildValidImage())
	if err != nil {
		t.Fatalf("SectionNames failed: %v", err)
	}
	if len(names) != 4 {
		t.Fatalf("names = %+v, want four entries", names)
	}
	want := []string{"", ".text", ".data", ".shstrtab"}
	for i, name := range names {
		if name.Name != want[i] {
			t.Fatalf("name %d = %q, want %q", i, name.Name, want[i])
		}
	}
	if names[1].NameOffset != 1 || names[2].NameOffset != 7 {
		t.Fatalf("name offsets = %d/%d, want 1/7", names[1].NameOffset, names[2].NameOffset)
	}
}

func TestParseIsAtomicOnReject(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	report, err := g.Parse(buildOverlapImage())
	if err == nil {
		t.Fatal("overlapping image was accepted")
	}
	if report.Header != (impl.FileHeader{}) || len(report.Segments) != 0 || len(report.Loadable) != 0 ||
		len(report.Names) != 0 || report.FileSize != 0 {
		t.Fatalf("refused parse exposed partial data: %+v", report)
	}
	if stats := g.Stats(); stats.Parses != 1 || stats.Accepted != 0 || stats.Rejected != 1 || stats.Segments != 0 {
		t.Fatalf("stats after refusal = %+v, want one rejection and no segments", stats)
	}
	if _, err := g.Parse(buildValidImage()); err != nil {
		t.Fatalf("valid parse after refusal failed: %v", err)
	}
	if _, ok := g.LastReject(); ok {
		t.Fatal("LastReject survived a successful parse")
	}
	if stats := g.Stats(); stats.Accepted != 1 || stats.Rejected != 1 || stats.Segments != 1 || stats.Sections != 4 {
		t.Fatalf("stats after recovery = %+v, want one accepted parse", stats)
	}
}

func TestParseDeterministicAndSnapshot(t *testing.T) {
	g := newElfGuard(8, 8, 0x100)
	image := buildValidImage()
	first, err := g.Parse(image)
	if err != nil {
		t.Fatalf("first parse failed: %v", err)
	}
	second, err := g.Parse(image)
	if err != nil {
		t.Fatalf("second parse failed: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeated parses differ: %+v vs %+v", first, second)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewElfSegmentOverlapGuard(impl.ElfConfig{MaxProgramHeaders: 1, PageSize: 0x2000})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if _, ok := restored.LastReject(); ok {
		t.Fatal("restored validator reports a refusal")
	}
	if _, err := g.Parse(buildOverlapImage()); !errors.Is(err, impl.ErrSegmentOverlap) {
		t.Fatalf("overlap parse error = %v, want ErrSegmentOverlap", err)
	}
	rejected, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot after refusal failed: %v", err)
	}
	second2 := impl.NewElfSegmentOverlapGuard(impl.ElfConfig{})
	if err := second2.Restore(rejected); err != nil {
		t.Fatalf("Restore after refusal failed: %v", err)
	}
	got, ok := second2.LastReject()
	if !ok || got.Reason != "segment-overlap" {
		t.Fatalf("restored refusal = %+v/%v, want segment-overlap", got, ok)
	}
	before := second2.Stats()
	if err := second2.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if second2.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", second2.Stats(), before)
	}
}
