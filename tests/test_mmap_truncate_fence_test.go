package task

import (
	"bytes"
	"errors"
	"testing"

	impl "gsb/batch65-go-safety-vuln-08"
)

func newFence() *impl.MmapTruncateFence {
	return impl.NewMmapTruncateFence(impl.MappingConfig{
		MaxMappingsPerFile: 2,
		MaxMappingLength:   16,
		MaxFileLength:      64,
		MaxGeneration:      6,
	})
}

func mustFenceFile(t *testing.T, f *impl.MmapTruncateFence, name string, length int) {
	t.Helper()
	if err := f.CreateFile(name, length); err != nil {
		t.Fatalf("CreateFile(%q, %d) failed: %v", name, length, err)
	}
}

func mustMapping(t *testing.T, f *impl.MmapTruncateFence, id, file string, offset, length int, writable bool) impl.Mapping {
	t.Helper()
	mapping, err := f.MapFile(id, file, offset, length, writable)
	if err != nil {
		t.Fatalf("MapFile(%q) failed: %v", id, err)
	}
	return mapping
}

func mustRead(t *testing.T, f *impl.MmapTruncateFence, id string, offset, length int) []byte {
	t.Helper()
	data, err := f.Read(id, offset, length)
	if err != nil {
		t.Fatalf("Read(%q, %d, %d) failed: %v", id, offset, length, err)
	}
	return data
}

func TestCreateFileValidation(t *testing.T) {
	f := newFence()
	if f.Config().MaxMappingLength != 16 || f.Config().MaxFileLength != 64 {
		t.Fatalf("config = %+v, want mapping 16 and file 64", f.Config())
	}
	mustFenceFile(t, f, "data.bin", 8)
	if length, err := f.FileLength("data.bin"); err != nil || length != 8 {
		t.Fatalf("FileLength = %d/%v, want 8/nil", length, err)
	}
	if generation, err := f.FileGeneration("data.bin"); err != nil || generation != 1 {
		t.Fatalf("FileGeneration = %d/%v, want 1/nil", generation, err)
	}
	if err := f.CreateFile("data.bin", 4); !errors.Is(err, impl.ErrFileExists) {
		t.Fatalf("duplicate file error = %v, want ErrFileExists", err)
	}
	if err := f.CreateFile("bad.bin", -1); !errors.Is(err, impl.ErrBadLength) {
		t.Fatalf("negative length error = %v, want ErrBadLength", err)
	}
	if _, err := f.FileLength("ghost.bin"); !errors.Is(err, impl.ErrFileNotFound) {
		t.Fatalf("unknown file length error = %v, want ErrFileNotFound", err)
	}
	if _, err := f.FileGeneration("ghost.bin"); !errors.Is(err, impl.ErrFileNotFound) {
		t.Fatalf("unknown file generation error = %v, want ErrFileNotFound", err)
	}
}

func TestMapBeyondEOFRejected(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 8)
	if _, err := f.MapFile("m1", "data.bin", 4, 8, true); !errors.Is(err, impl.ErrMapBeyondEOF) {
		t.Fatalf("beyond EOF mapping error = %v, want ErrMapBeyondEOF", err)
	}
	if _, err := f.MapFile("m1", "data.bin", -1, 2, true); !errors.Is(err, impl.ErrBadLength) {
		t.Fatalf("negative offset error = %v, want ErrBadLength", err)
	}
	if _, err := f.MapFile("m1", "data.bin", 0, 0, true); !errors.Is(err, impl.ErrBadLength) {
		t.Fatalf("zero length error = %v, want ErrBadLength", err)
	}
	mustMapping(t, f, "m1", "data.bin", 0, 8, true)
	if _, err := f.MapFile("m1", "data.bin", 0, 4, false); !errors.Is(err, impl.ErrMappingExists) {
		t.Fatalf("duplicate mapping error = %v, want ErrMappingExists", err)
	}
}

func TestMappingLimitPerFile(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 8)
	mustMapping(t, f, "m1", "data.bin", 0, 4, true)
	mustMapping(t, f, "m2", "data.bin", 4, 4, true)
	if _, err := f.MapFile("m3", "data.bin", 0, 2, true); !errors.Is(err, impl.ErrMappingLimit) {
		t.Fatalf("third mapping error = %v, want ErrMappingLimit", err)
	}
	if err := f.Close("m1"); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if _, err := f.MapFile("m3", "data.bin", 0, 2, true); err != nil {
		t.Fatalf("mapping after closing one slot failed: %v", err)
	}
}

func TestMappingLengthCap(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 32)
	if _, err := f.MapFile("m1", "data.bin", 0, 17, true); !errors.Is(err, impl.ErrMappingLimit) {
		t.Fatalf("over long mapping error = %v, want ErrMappingLimit", err)
	}
	mapping := mustMapping(t, f, "m1", "data.bin", 0, 16, true)
	if mapping.Length != 16 {
		t.Fatalf("mapping length = %d, want 16", mapping.Length)
	}
}

func TestWriteWithinMappingReadsBack(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 8)
	mustMapping(t, f, "m1", "data.bin", 0, 8, true)
	if err := f.Write("m1", 0, []byte("abcd")); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	if got := mustRead(t, f, "m1", 0, 4); !bytes.Equal(got, []byte("abcd")) {
		t.Fatalf("read = %q, want abcd", got)
	}
	copied := mustRead(t, f, "m1", 0, 4)
	copied[0] = 'z'
	if got := mustRead(t, f, "m1", 0, 4); !bytes.Equal(got, []byte("abcd")) {
		t.Fatalf("read after mutating a returned copy = %q, want abcd", got)
	}
	if err := f.Write("m1", 4, []byte("efgh")); err != nil {
		t.Fatalf("second Write failed: %v", err)
	}
	if got := mustRead(t, f, "m1", 0, 8); !bytes.Equal(got, []byte("abcdefgh")) {
		t.Fatalf("read = %q, want abcdefgh", got)
	}
}

func TestWriteBeyondEndExtendsFile(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 4)
	mustMapping(t, f, "m1", "data.bin", 0, 4, true)
	if err := f.Write("m1", 2, []byte("abcdef")); err != nil {
		t.Fatalf("extending Write failed: %v", err)
	}
	if length, err := f.FileLength("data.bin"); err != nil || length != 8 {
		t.Fatalf("file length = %d/%v, want 8/nil", length, err)
	}
	if generation, err := f.FileGeneration("data.bin"); err != nil || generation != 2 {
		t.Fatalf("file generation = %d/%v, want 2/nil", generation, err)
	}
	mapping, ok := f.Mapping("m1")
	if !ok || mapping.Length != 8 || mapping.Generation != 2 {
		t.Fatalf("mapping = %+v/%v, want length 8 at generation 2", mapping, ok)
	}
	want := []byte{0, 0, 'a', 'b', 'c', 'd', 'e', 'f'}
	if got := mustRead(t, f, "m1", 0, 8); !bytes.Equal(got, want) {
		t.Fatalf("read = %q, want the extended file content", got)
	}
}

func TestWriteExtensionBeyondMaxLengthRejected(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 20)
	mustMapping(t, f, "m1", "data.bin", 0, 10, true)
	if err := f.Write("m1", 8, make([]byte, 10)); !errors.Is(err, impl.ErrWriteLimit) {
		t.Fatalf("over long extension error = %v, want ErrWriteLimit", err)
	}
	if length, err := f.FileLength("data.bin"); err != nil || length != 20 {
		t.Fatalf("file length = %d/%v, want 20/nil", length, err)
	}
	mapping, ok := f.Mapping("m1")
	if !ok || mapping.Length != 10 {
		t.Fatalf("mapping = %+v/%v, want length 10", mapping, ok)
	}
	if stats := f.Stats(); stats.Writes != 0 {
		t.Fatalf("writes = %d, want no successful write", stats.Writes)
	}
	if got := mustRead(t, f, "m1", 0, 4); !bytes.Equal(got, make([]byte, 4)) {
		t.Fatalf("read = %q, want zeroed content", got)
	}
}

func TestTruncateBelowWritableMappingRejected(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 16)
	mustMapping(t, f, "w1", "data.bin", 0, 12, true)
	if err := f.Truncate("data.bin", 8); !errors.Is(err, impl.ErrTruncateBelowMapping) {
		t.Fatalf("truncate error = %v, want ErrTruncateBelowMapping", err)
	}
	if length, err := f.FileLength("data.bin"); err != nil || length != 16 {
		t.Fatalf("file length = %d/%v, want 16/nil", length, err)
	}
	if generation, err := f.FileGeneration("data.bin"); err != nil || generation != 1 {
		t.Fatalf("file generation = %d/%v, want 1/nil", generation, err)
	}
}

func TestTruncateBelowReadOnlyMappingAllowed(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 16)
	mustMapping(t, f, "r1", "data.bin", 0, 12, false)
	if err := f.Truncate("data.bin", 8); err != nil {
		t.Fatalf("read-only truncate failed: %v", err)
	}
	if length, err := f.FileLength("data.bin"); err != nil || length != 8 {
		t.Fatalf("file length = %d/%v, want 8/nil", length, err)
	}
	if generation, err := f.FileGeneration("data.bin"); err != nil || generation != 2 {
		t.Fatalf("file generation = %d/%v, want 2/nil", generation, err)
	}
	if stats := f.Stats(); stats.Truncates != 1 {
		t.Fatalf("truncates = %d, want 1", stats.Truncates)
	}
}

func TestTruncateKeepsWritableMappingReadable(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 16)
	mustMapping(t, f, "w1", "data.bin", 0, 4, true)
	if err := f.Truncate("data.bin", 8); err != nil {
		t.Fatalf("Truncate failed: %v", err)
	}
	if got := mustRead(t, f, "w1", 0, 4); !bytes.Equal(got, make([]byte, 4)) {
		t.Fatalf("read = %q, want zeroed content", got)
	}
	mapping, ok := f.Mapping("w1")
	if !ok || mapping.Generation != 2 {
		t.Fatalf("mapping = %+v/%v, want generation 2", mapping, ok)
	}
}

func TestReadBeyondMappingRejected(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 8)
	mustMapping(t, f, "m1", "data.bin", 0, 4, true)
	if _, err := f.Read("m1", 2, 4); !errors.Is(err, impl.ErrReadBeyondMapping) {
		t.Fatalf("beyond mapping read error = %v, want ErrReadBeyondMapping", err)
	}
	if _, err := f.Read("m1", -1, 1); !errors.Is(err, impl.ErrReadBeyondMapping) {
		t.Fatalf("negative offset read error = %v, want ErrReadBeyondMapping", err)
	}
	if _, err := f.Read("ghost", 0, 1); !errors.Is(err, impl.ErrMappingNotFound) {
		t.Fatalf("unknown mapping read error = %v, want ErrMappingNotFound", err)
	}
	if got := mustRead(t, f, "m1", 0, 4); !bytes.Equal(got, make([]byte, 4)) {
		t.Fatalf("valid read = %q, want zeroed content", got)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 8)
	mustMapping(t, f, "m1", "data.bin", 0, 8, true)
	if err := f.Close("m1"); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if err := f.Close("m1"); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	stats := f.Stats()
	if stats.Closed != 1 || stats.Active != 0 || stats.Mappings != 1 {
		t.Fatalf("stats = %+v, want one closed mapping and no active mapping", stats)
	}
	mapping, ok := f.Mapping("m1")
	if !ok || !mapping.Closed {
		t.Fatalf("mapping = %+v/%v, want a closed record", mapping, ok)
	}
	if _, ok := f.Mapping("ghost"); ok {
		t.Fatal("Mapping reported an unknown mapping")
	}
	if err := f.Close("ghost"); !errors.Is(err, impl.ErrMappingNotFound) {
		t.Fatalf("unknown close error = %v, want ErrMappingNotFound", err)
	}
}

func TestReadAfterCloseRejected(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 8)
	mustMapping(t, f, "m1", "data.bin", 0, 8, true)
	if err := f.Close("m1"); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if _, err := f.Read("m1", 0, 1); !errors.Is(err, impl.ErrMappingClosed) {
		t.Fatalf("read after close error = %v, want ErrMappingClosed", err)
	}
	if err := f.Write("m1", 0, []byte("x")); !errors.Is(err, impl.ErrMappingClosed) {
		t.Fatalf("write after close error = %v, want ErrMappingClosed", err)
	}
}

func TestGenerationLimit(t *testing.T) {
	f := impl.NewMmapTruncateFence(impl.MappingConfig{
		MaxMappingsPerFile: 2,
		MaxMappingLength:   16,
		MaxFileLength:      64,
		MaxGeneration:      2,
	})
	mustFenceFile(t, f, "data.bin", 4)
	if err := f.Truncate("data.bin", 8); err != nil {
		t.Fatalf("first truncate failed: %v", err)
	}
	if generation, err := f.FileGeneration("data.bin"); err != nil || generation != 2 {
		t.Fatalf("generation = %d/%v, want 2/nil", generation, err)
	}
	if err := f.Truncate("data.bin", 12); !errors.Is(err, impl.ErrGenerationLimit) {
		t.Fatalf("second truncate error = %v, want ErrGenerationLimit", err)
	}
	if length, err := f.FileLength("data.bin"); err != nil || length != 8 {
		t.Fatalf("file length = %d/%v, want 8/nil", length, err)
	}
}

func TestReadOnlyMappingStaleAfterFileExtension(t *testing.T) {
	f := newFence()
	mustFenceFile(t, f, "data.bin", 8)
	mustMapping(t, f, "r1", "data.bin", 0, 8, false)
	mustMapping(t, f, "w1", "data.bin", 0, 8, true)
	if err := f.Write("w1", 0, []byte("0123456789")); err != nil {
		t.Fatalf("extending Write failed: %v", err)
	}
	if _, err := f.Read("r1", 0, 1); !errors.Is(err, impl.ErrMappingStale) {
		t.Fatalf("stale read error = %v, want ErrMappingStale", err)
	}
	if _, err := f.Read("w1", 0, 1); err != nil {
		t.Fatalf("writable mapping read failed after extension: %v", err)
	}
	if stats := f.Stats(); stats.Stale == 0 {
		t.Fatalf("stats = %+v, want a stale access counter", stats)
	}
}
