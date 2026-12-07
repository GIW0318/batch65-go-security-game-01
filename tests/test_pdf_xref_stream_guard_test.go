package task

import (
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-vuln-02"
)

func newXrefGuard(cfg impl.XrefConfig) *impl.PdfXrefStreamGuard {
	return impl.NewPdfXrefStreamGuard(cfg)
}

func putXrefField(img []byte, pos, width int, value uint64) int {
	for i := width - 1; i >= 0; i-- {
		img[pos+i] = byte(value)
		value >>= 8
	}
	return pos + width
}

func buildXrefSection(t *testing.T, img []byte, off int, gen uint32, start, count int, widths [3]int, streams [][2]uint32, entries [][3]uint64, prev uint64) {
	t.Helper()
	recWidth := widths[0] + widths[1] + widths[2]
	size := impl.XrefHeaderSize + 8*len(streams) + count*recWidth
	if off < 0 || off+size > len(img) {
		t.Fatalf("section at %d with size %d does not fit an image of %d bytes", off, size, len(img))
	}
	head := img[off : off+impl.XrefHeaderSize]
	copy(head[0:4], impl.XrefMagic)
	binary.LittleEndian.PutUint32(head[4:], gen)
	binary.LittleEndian.PutUint32(head[8:], uint32(start))
	binary.LittleEndian.PutUint32(head[12:], uint32(count))
	head[16] = byte(widths[0])
	head[17] = byte(widths[1])
	head[18] = byte(widths[2])
	head[19] = 0
	binary.LittleEndian.PutUint32(head[20:], uint32(len(streams)))
	binary.LittleEndian.PutUint32(head[24:], uint32(count*recWidth))
	binary.LittleEndian.PutUint64(head[28:], prev)
	pos := off + impl.XrefHeaderSize
	for _, stream := range streams {
		binary.LittleEndian.PutUint32(img[pos:], stream[0])
		binary.LittleEndian.PutUint32(img[pos+4:], stream[1])
		pos += 8
	}
	for _, entry := range entries {
		pos = putXrefField(img, pos, widths[0], entry[0])
		pos = putXrefField(img, pos, widths[1], entry[1])
		pos = putXrefField(img, pos, widths[2], entry[2])
	}
}

func finishXref(t *testing.T, img []byte, start int) []byte {
	t.Helper()
	tail := []byte(fmt.Sprintf("startxref\n%d\n%%%%EOF\n", start))
	if len(tail) > len(img) {
		t.Fatalf("tail of %d bytes does not fit the image", len(tail))
	}
	copy(img[len(img)-len(tail):], tail)
	return img
}

func TestReadStartMarker(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4})
	if _, err := g.ReadStartMarker([]byte("nothing here")); !errors.Is(err, impl.ErrNoStartMarker) {
		t.Fatalf("missing marker error = %v, want ErrNoStartMarker", err)
	}
	if _, err := g.ReadStartMarker([]byte("startxref\nabc\n%%EOF\n")); !errors.Is(err, impl.ErrBadStartMarker) {
		t.Fatalf("non numeric marker error = %v, want ErrBadStartMarker", err)
	}
	if _, err := g.ReadStartMarker([]byte("startxref\n12\n")); !errors.Is(err, impl.ErrBadStartMarker) {
		t.Fatalf("marker without end error = %v, want ErrBadStartMarker", err)
	}
	offset, err := g.ReadStartMarker([]byte("startxref\n258\n%%EOF\n"))
	if err != nil || offset != 258 {
		t.Fatalf("marker = %d/%v, want offset 258", offset, err)
	}
	far := append([]byte("startxref\n0\n%%EOF\n"), make([]byte, 2000)...)
	if _, err := g.ReadStartMarker(far); !errors.Is(err, impl.ErrNoStartMarker) {
		t.Fatalf("marker outside the tail window error = %v, want ErrNoStartMarker", err)
	}
}

func TestParseSingleSection(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	img := make([]byte, 0x1000)
	buildXrefSection(t, img, 0x100, 1, 1, 3, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}, {impl.EntryFree, 0, 0}, {impl.EntryInFile, 0x600, 0}}, 0)
	finishXref(t, img, 0x100)
	report, err := g.Parse(img)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if report.Generation != 1 || report.Visible != 2 || report.Freed != 1 || len(report.Sections) != 1 {
		t.Fatalf("report = %+v, want generation 1 with two visible and one freed object", report)
	}
	first, ok := g.Resolve(1)
	if !ok || first.Number != 1 || first.Section != 0 || first.Type != impl.EntryInFile || first.Offset != 0x500 {
		t.Fatalf("Resolve(1) = %+v/%v, want an in-file object at 0x500", first, ok)
	}
	third, ok := g.Resolve(3)
	if !ok || third.Offset != 0x600 {
		t.Fatalf("Resolve(3) = %+v/%v, want an in-file object at 0x600", third, ok)
	}
	if _, ok := g.Resolve(2); ok {
		t.Fatal("Resolve reported a freed object")
	}
	objects := g.Objects()
	if len(objects) != 2 || objects[0].Number != 1 || objects[1].Number != 3 {
		t.Fatalf("objects = %+v, want 1 and 3 in order", objects)
	}
	if stats := g.Stats(); stats.Parses != 1 || stats.Accepted != 1 || stats.Rejected != 0 || stats.Sections != 1 || stats.Objects != 2 {
		t.Fatalf("stats = %+v, want one accepted parse", stats)
	}
	if gen := g.Generation(); gen != 1 {
		t.Fatalf("generation = %d, want 1", gen)
	}
}

func TestStartMarkerOutsideFileAndTruncatedHeader(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4})
	past := make([]byte, 0x1000)
	finishXref(t, past, 0x1000)
	if _, err := g.Parse(past); !errors.Is(err, impl.ErrSectionOutOfRange) {
		t.Fatalf("start at end error = %v, want ErrSectionOutOfRange", err)
	}
	truncated := make([]byte, 0x1000)
	finishXref(t, truncated, 0xff0)
	if _, err := g.Parse(truncated); !errors.Is(err, impl.ErrSectionOutOfRange) {
		t.Fatalf("truncated header error = %v, want ErrSectionOutOfRange", err)
	}
}

func TestBadSectionMagic(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4})
	img := make([]byte, 0x1000)
	finishXref(t, img, 0x100)
	if _, err := g.Parse(img); !errors.Is(err, impl.ErrBadSection) {
		t.Fatalf("bad section magic error = %v, want ErrBadSection", err)
	}
	if stats := g.Stats(); stats.Rejected != 1 || stats.Accepted != 0 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
}

func TestWidthsValidated(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	zeroWidth := make([]byte, 0x1000)
	buildXrefSection(t, zeroWidth, 0x100, 1, 1, 1, [3]int{0, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}}, 0)
	finishXref(t, zeroWidth, 0x100)
	if _, err := g.Parse(zeroWidth); !errors.Is(err, impl.ErrBadWidths) {
		t.Fatalf("zero width error = %v, want ErrBadWidths", err)
	}
	wideWidth := make([]byte, 0x1000)
	buildXrefSection(t, wideWidth, 0x100, 1, 1, 1, [3]int{9, 1, 1}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}}, 0)
	finishXref(t, wideWidth, 0x100)
	if _, err := g.Parse(wideWidth); !errors.Is(err, impl.ErrBadWidths) {
		t.Fatalf("oversized width error = %v, want ErrBadWidths", err)
	}
}

func TestSectionAndStreamBudgets(t *testing.T) {
	streamBudget := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 4, MaxObjects: 8})
	img := make([]byte, 0x1000)
	buildXrefSection(t, img, 0x100, 1, 1, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}}, 0)
	finishXref(t, img, 0x100)
	if _, err := streamBudget.Parse(img); !errors.Is(err, impl.ErrStreamBudget) {
		t.Fatalf("stream length budget error = %v, want ErrStreamBudget", err)
	}

	sectionBudget := newXrefGuard(impl.XrefConfig{MaxSections: 1, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	chain := make([]byte, 0x1000)
	buildXrefSection(t, chain, 0x100, 1, 1, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}}, 0)
	buildXrefSection(t, chain, 0x200, 2, 1, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x600, 0}}, 0x100)
	finishXref(t, chain, 0x200)
	if _, err := sectionBudget.Parse(chain); !errors.Is(err, impl.ErrSectionBudget) {
		t.Fatalf("section budget error = %v, want ErrSectionBudget", err)
	}

	streamCountBudget := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 1, MaxStreamLen: 0x100, MaxObjects: 8})
	manyStreams := make([]byte, 0x1000)
	buildXrefSection(t, manyStreams, 0x100, 1, 10, 2, [3]int{1, 4, 2},
		[][2]uint32{{7, 2}, {8, 2}},
		[][3]uint64{{impl.EntryInFile, 0x500, 0}, {impl.EntryCompressed, 7, 1}}, 0)
	finishXref(t, manyStreams, 0x100)
	if _, err := streamCountBudget.Parse(manyStreams); !errors.Is(err, impl.ErrStreamBudget) {
		t.Fatalf("object stream budget error = %v, want ErrStreamBudget", err)
	}

	objectBudget := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 2})
	threeObjects := make([]byte, 0x1000)
	buildXrefSection(t, threeObjects, 0x100, 1, 1, 3, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}, {impl.EntryInFile, 0x600, 0}, {impl.EntryInFile, 0x700, 0}}, 0)
	finishXref(t, threeObjects, 0x100)
	if _, err := objectBudget.Parse(threeObjects); !errors.Is(err, impl.ErrObjectBudget) {
		t.Fatalf("object budget error = %v, want ErrObjectBudget", err)
	}
}

func TestChainDirectionAndSelfReference(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4})
	forward := make([]byte, 0x1000)
	buildXrefSection(t, forward, 0x100, 1, 1, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}}, 0x200)
	finishXref(t, forward, 0x100)
	if _, err := g.Parse(forward); !errors.Is(err, impl.ErrChainBackward) {
		t.Fatalf("forward link error = %v, want ErrChainBackward", err)
	}
	self := make([]byte, 0x1000)
	buildXrefSection(t, self, 0x100, 1, 1, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}}, 0x100)
	finishXref(t, self, 0x100)
	if _, err := g.Parse(self); !errors.Is(err, impl.ErrChainSelf) {
		t.Fatalf("self link error = %v, want ErrChainSelf", err)
	}
}

func TestBadEntryType(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	img := make([]byte, 0x1000)
	buildXrefSection(t, img, 0x100, 1, 1, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{3, 0x500, 0}}, 0)
	finishXref(t, img, 0x100)
	if _, err := g.Parse(img); !errors.Is(err, impl.ErrBadEntryType) {
		t.Fatalf("bad entry type error = %v, want ErrBadEntryType", err)
	}
}

func TestInFileObjectOutOfRange(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	img := make([]byte, 0x1000)
	buildXrefSection(t, img, 0x100, 1, 1, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x2000, 0}}, 0)
	finishXref(t, img, 0x100)
	if _, err := g.Parse(img); !errors.Is(err, impl.ErrObjectOutOfRange) {
		t.Fatalf("object offset past end error = %v, want ErrObjectOutOfRange", err)
	}
}

func TestObjectStreamDirectoryAndIndex(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	valid := make([]byte, 0x1000)
	buildXrefSection(t, valid, 0x100, 1, 7, 2, [3]int{1, 4, 2},
		[][2]uint32{{7, 3}},
		[][3]uint64{{impl.EntryInFile, 0x500, 0}, {impl.EntryCompressed, 7, 1}}, 0)
	finishXref(t, valid, 0x100)
	report, err := g.Parse(valid)
	if err != nil {
		t.Fatalf("Parse of a compressed object failed: %v", err)
	}
	if report.Visible != 2 {
		t.Fatalf("visible = %d, want 2", report.Visible)
	}
	compressed, ok := g.Resolve(8)
	if !ok || compressed.Type != impl.EntryCompressed || compressed.StreamNumber != 7 || compressed.StreamIndex != 1 {
		t.Fatalf("Resolve(8) = %+v/%v, want a compressed object in stream 7 at index 1", compressed, ok)
	}

	outOfRange := make([]byte, 0x1000)
	buildXrefSection(t, outOfRange, 0x100, 1, 7, 2, [3]int{1, 4, 2},
		[][2]uint32{{7, 3}},
		[][3]uint64{{impl.EntryInFile, 0x500, 0}, {impl.EntryCompressed, 7, 3}}, 0)
	finishXref(t, outOfRange, 0x100)
	if _, err := g.Parse(outOfRange); !errors.Is(err, impl.ErrStreamIndex) {
		t.Fatalf("stream index error = %v, want ErrStreamIndex", err)
	}

	unknown := make([]byte, 0x1000)
	buildXrefSection(t, unknown, 0x100, 1, 7, 2, [3]int{1, 4, 2},
		[][2]uint32{{7, 3}},
		[][3]uint64{{impl.EntryInFile, 0x500, 0}, {impl.EntryCompressed, 9, 1}}, 0)
	finishXref(t, unknown, 0x100)
	if _, err := g.Parse(unknown); !errors.Is(err, impl.ErrStreamUnknown) {
		t.Fatalf("unknown object stream error = %v, want ErrStreamUnknown", err)
	}
}

func TestDeclaredStreamWithoutInFileEntry(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	img := make([]byte, 0x1000)
	buildXrefSection(t, img, 0x100, 1, 10, 2, [3]int{1, 4, 2},
		[][2]uint32{{9, 3}},
		[][3]uint64{{impl.EntryCompressed, 9, 1}, {impl.EntryInFile, 0x500, 0}}, 0)
	finishXref(t, img, 0x100)
	if _, err := g.Parse(img); !errors.Is(err, impl.ErrStreamUnknown) {
		t.Fatalf("declared stream without in-file entry error = %v, want ErrStreamUnknown", err)
	}
}

func TestIncrementalMergeNewestWins(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	img := make([]byte, 0x1000)
	buildXrefSection(t, img, 0x100, 1, 10, 3, [3]int{1, 4, 2}, nil,
		[][3]uint64{
			{impl.EntryInFile, 0x600, 0},
			{impl.EntryInFile, 0x700, 0},
			{impl.EntryInFile, 0x701, 0},
		}, 0)
	buildXrefSection(t, img, 0x200, 2, 10, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}}, 0x100)
	finishXref(t, img, 0x200)
	report, err := g.Parse(img)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(report.Sections) != 2 || report.Sections[0].Offset != 0x200 || report.Sections[1].Offset != 0x100 {
		t.Fatalf("sections = %+v, want the newer section first", report.Sections)
	}
	if report.Visible != 3 || report.Freed != 0 {
		t.Fatalf("report = %+v, want three visible objects", report)
	}
	newest, ok := g.Resolve(10)
	if !ok || newest.Section != 0 || newest.Offset != 0x500 {
		t.Fatalf("Resolve(10) = %+v/%v, want the newer offset 0x500", newest, ok)
	}
	older, ok := g.Resolve(11)
	if !ok || older.Section != 1 || older.Offset != 0x700 {
		t.Fatalf("Resolve(11) = %+v/%v, want the older offset 0x700", older, ok)
	}
	last, ok := g.Resolve(12)
	if !ok || last.Section != 1 || last.Offset != 0x701 {
		t.Fatalf("Resolve(12) = %+v/%v, want the older offset 0x701", last, ok)
	}
}

func TestObjectsAndResolveDeterministic(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	img := make([]byte, 0x1000)
	buildXrefSection(t, img, 0x100, 1, 1, 2, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}, {impl.EntryInFile, 0x600, 0}}, 0)
	finishXref(t, img, 0x100)
	first, err := g.Parse(img)
	if err != nil {
		t.Fatalf("first parse failed: %v", err)
	}
	second, err := g.Parse(img)
	if err != nil {
		t.Fatalf("second parse failed: %v", err)
	}
	if second.Generation != first.Generation+1 {
		t.Fatalf("generations = %d then %d, want consecutive values", first.Generation, second.Generation)
	}
	if !reflect.DeepEqual(first.Sections, second.Sections) || first.Visible != second.Visible || first.Freed != second.Freed {
		t.Fatalf("repeated parses differ: %+v vs %+v", first, second)
	}
	objects := g.Objects()
	if len(objects) != 2 || objects[0].Number != 1 || objects[1].Number != 2 {
		t.Fatalf("objects = %+v, want 1 then 2", objects)
	}
	objects[0].Number = 99
	if again := g.Objects(); again[0].Number != 1 {
		t.Fatalf("Objects leaked internal storage: %+v", again)
	}
	if _, ok := g.Resolve(99); ok {
		t.Fatal("Resolve reported an object that was never stored")
	}
	if sections := g.Sections(); len(sections) != 1 || sections[0].Gen != 1 {
		t.Fatalf("sections = %+v, want one generation 1 section", sections)
	}
}

func TestConcurrentParseAndResolveSeesWholeIndex(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	imageA := make([]byte, 0x1000)
	buildXrefSection(t, imageA, 0x100, 1, 10, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}}, 0)
	finishXref(t, imageA, 0x100)
	imageB := make([]byte, 0x1000)
	buildXrefSection(t, imageB, 0x100, 1, 20, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x600, 0}}, 0)
	finishXref(t, imageB, 0x100)
	if _, err := g.Parse(imageA); err != nil {
		t.Fatalf("initial parse failed: %v", err)
	}

	const workers = 8
	const rounds = 50
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < rounds; j++ {
				objects := g.Objects()
				if len(objects) != 1 {
					errs <- fmt.Errorf("snapshot with %d objects", len(objects))
					return
				}
				obj := objects[0]
				if obj.Section != 0 || obj.Type != impl.EntryInFile {
					errs <- fmt.Errorf("unexpected object %+v", obj)
					return
				}
				switch {
				case obj.Number == 10 && obj.Offset == 0x500:
				case obj.Number == 20 && obj.Offset == 0x600:
				default:
					errs <- fmt.Errorf("mixed index snapshot %+v", obj)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := g.Parse(imageB); err != nil {
			errs <- err
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent index error: %v", err)
	}
	objects := g.Objects()
	if len(objects) != 1 || objects[0].Number != 20 || objects[0].Offset != 0x600 {
		t.Fatalf("objects after replace = %+v, want only object 20", objects)
	}
	if gen := g.Generation(); gen != 2 {
		t.Fatalf("generation = %d, want 2", gen)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newXrefGuard(impl.XrefConfig{MaxSections: 4, MaxObjectStreams: 4, MaxStreamLen: 0x100, MaxObjects: 8})
	img := make([]byte, 0x1000)
	buildXrefSection(t, img, 0x100, 1, 10, 3, [3]int{1, 4, 2}, nil,
		[][3]uint64{
			{impl.EntryInFile, 0x600, 0},
			{impl.EntryInFile, 0x700, 0},
			{impl.EntryInFile, 0x701, 0},
		}, 0)
	buildXrefSection(t, img, 0x200, 2, 10, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x500, 0}}, 0x100)
	finishXref(t, img, 0x200)
	if _, err := g.Parse(img); err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newXrefGuard(impl.XrefConfig{MaxSections: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if restored.Generation() != g.Generation() {
		t.Fatalf("restored generation = %d, want %d", restored.Generation(), g.Generation())
	}
	if !slices.Equal(restored.Objects(), g.Objects()) {
		t.Fatalf("restored objects = %+v, want %+v", restored.Objects(), g.Objects())
	}
	if !reflect.DeepEqual(restored.Sections(), g.Sections()) {
		t.Fatalf("restored sections = %+v, want %+v", restored.Sections(), g.Sections())
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if obj, ok := restored.Resolve(11); !ok || obj.Offset != 0x700 || obj.Section != 1 {
		t.Fatalf("restored Resolve(11) = %+v/%v, want offset 0x700 in section 1", obj, ok)
	}
	before := restored.Stats()
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if restored.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", restored.Stats(), before)
	}
	next := make([]byte, 0x1000)
	buildXrefSection(t, next, 0x100, 1, 30, 1, [3]int{1, 4, 2}, nil,
		[][3]uint64{{impl.EntryInFile, 0x800, 0}}, 0)
	finishXref(t, next, 0x100)
	if _, err := restored.Parse(next); err != nil {
		t.Fatalf("parse after restore failed: %v", err)
	}
	if gen := restored.Generation(); gen != g.Generation()+1 {
		t.Fatalf("generation after parse = %d, want %d", gen, g.Generation()+1)
	}
	if objects := restored.Objects(); len(objects) != 1 || objects[0].Number != 30 {
		t.Fatalf("objects after parse = %+v, want only object 30", objects)
	}
}
