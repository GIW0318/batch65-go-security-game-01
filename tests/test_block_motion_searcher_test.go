package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-av-03"
)

func searchConfig() impl.SearchConfig {
	return impl.SearchConfig{BlockSize: 16, SearchRadius: 2, EarlyExitSAD: 1, MaxCandidatesPerFrame: 4096}
}

func makeFrame(w, h int) impl.Frame {
	px := make([]int, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			px[y*w+x] = x*2 + y*3
		}
	}
	return impl.Frame{Width: w, Height: h, Pixels: px}
}

func shiftedRight(src impl.Frame, dx int) impl.Frame {
	px := make([]int, len(src.Pixels))
	for y := 0; y < src.Height; y++ {
		for x := 0; x < src.Width; x++ {
			sx := x + dx
			if sx < 0 {
				sx = 0
			}
			if sx >= src.Width {
				sx = src.Width - 1
			}
			px[y*src.Width+x] = src.Pixels[y*src.Width+sx]
		}
	}
	return impl.Frame{Width: src.Width, Height: src.Height, Pixels: px}
}

func framesEqual(a, b impl.Frame) bool {
	if a.Width != b.Width || a.Height != b.Height || len(a.Pixels) != len(b.Pixels) {
		return false
	}
	for i := range a.Pixels {
		if a.Pixels[i] != b.Pixels[i] {
			return false
		}
	}
	return true
}

func fieldsEqual(a, b impl.FrameField) bool {
	if a.Generation != b.Generation || a.Width != b.Width || a.Height != b.Height {
		return false
	}
	if a.BlockSize != b.BlockSize || a.Cols != b.Cols || a.Rows != b.Rows {
		return false
	}
	if len(a.Vectors) != len(b.Vectors) {
		return false
	}
	for i := range a.Vectors {
		if a.Vectors[i] != b.Vectors[i] {
			return false
		}
	}
	return true
}

func newSearcher(cfg impl.SearchConfig) *impl.BlockMotionSearcher {
	return impl.NewBlockMotionSearcher(cfg)
}

func TestConfigAndFrameValidation(t *testing.T) {
	s := newSearcher(searchConfig())
	if got := s.Config(); got != searchConfig() {
		t.Fatalf("Config = %+v, want %+v", got, searchConfig())
	}
	bad := []impl.Frame{
		{},
		{Width: 16, Height: 16, Pixels: make([]int, 255)},
		func() impl.Frame {
			f := makeFrame(16, 16)
			f.Pixels[0] = 300
			return f
		}(),
		func() impl.Frame {
			f := makeFrame(16, 16)
			f.Pixels[0] = -1
			return f
		}(),
		{Width: 24, Height: 16, Pixels: make([]int, 24*16)},
	}
	for i, frame := range bad {
		if err := s.SetReference(frame); !errors.Is(err, impl.ErrInvalidFrame) {
			t.Fatalf("bad frame %d error = %v, want ErrInvalidFrame", i, err)
		}
	}
}

func TestSetReferenceAndReferenceLookup(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	got, ok := s.Reference()
	if !ok || !framesEqual(got, ref) {
		t.Fatalf("Reference = %v, want the installed frame", ok)
	}
	if s.Generation() != 0 {
		t.Fatalf("generation after SetReference = %d, want 0", s.Generation())
	}
	if field := s.Field(); field.Generation != 0 || len(field.Vectors) != 0 {
		t.Fatalf("field after SetReference = %+v, want empty", field)
	}
}

func TestEstimateRequiresReference(t *testing.T) {
	s := newSearcher(searchConfig())
	if _, err := s.Estimate(makeFrame(64, 32)); !errors.Is(err, impl.ErrNoReference) {
		t.Fatalf("Estimate without reference error = %v, want ErrNoReference", err)
	}
	if s.Generation() != 0 || s.Field().Generation != 0 {
		t.Fatalf("generation changed without a reference: %d/%d", s.Generation(), s.Field().Generation)
	}
	if stats := s.Stats(); stats.Frames != 0 || stats.Macroblocks != 0 {
		t.Fatalf("stats without a reference = %+v", stats)
	}
}

func TestEstimateIdenticalFramesEarlyExitZero(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	field, err := s.Estimate(ref)
	if err != nil {
		t.Fatalf("Estimate failed: %v", err)
	}
	if field.Generation != 1 || field.Cols != 4 || field.Rows != 2 || len(field.Vectors) != 8 {
		t.Fatalf("field geometry = %+v, want generation 1 and 4x2 macroblocks", field)
	}
	for i, v := range field.Vectors {
		if v.X != 0 || v.Y != 0 || !v.Searched {
			t.Fatalf("macroblock %d vector = %+v, want a searched zero vector", i, v)
		}
	}
	if field.Evaluations <= 0 || field.Evaluations > 40 {
		t.Fatalf("evaluations = %d, want early exit within 5 per macroblock", field.Evaluations)
	}
}

func TestEstimateFindsOnePixelShift(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	current := shiftedRight(ref, 1)
	field, err := s.Estimate(current)
	if err != nil {
		t.Fatalf("Estimate failed: %v", err)
	}
	if len(field.Vectors) != 8 {
		t.Fatalf("macroblock count = %d, want 8", len(field.Vectors))
	}
	for _, col := range []int{0, 1, 2} {
		v, ok := s.VectorAt(col, 0)
		if !ok {
			t.Fatalf("VectorAt(%d, 0) missing", col)
		}
		if v.X != 1 || v.Y != 0 || !v.Searched {
			t.Fatalf("macroblock (%d, 0) vector = %+v, want searched (1, 0)", col, v)
		}
	}
}

func TestFrameMismatchLeavesFieldAtomic(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	if _, err := s.Estimate(ref); err != nil {
		t.Fatalf("first Estimate failed: %v", err)
	}
	before := s.Field()
	if _, err := s.Estimate(makeFrame(32, 16)); !errors.Is(err, impl.ErrFrameMismatch) {
		t.Fatalf("mismatched Estimate error = %v, want ErrFrameMismatch", err)
	}
	after := s.Field()
	if !fieldsEqual(after, before) {
		t.Fatalf("field changed after a rejected frame: %+v vs %+v", after, before)
	}
	stored, ok := s.Reference()
	if !ok || !framesEqual(stored, ref) {
		t.Fatal("reference changed after a rejected frame")
	}
}

func TestBudgetMarksTrailingMacroblocksUnsearched(t *testing.T) {
	cfg := searchConfig()
	cfg.MaxCandidatesPerFrame = 12
	s := newSearcher(cfg)
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	field, err := s.Estimate(ref)
	if err != nil {
		t.Fatalf("Estimate failed: %v", err)
	}
	if field.Evaluations > 12 {
		t.Fatalf("evaluations = %d, want at most the 12 candidate budget", field.Evaluations)
	}
	first, _ := s.VectorAt(0, 0)
	if !first.Searched {
		t.Fatal("first macroblock was not searched")
	}
	last, ok := s.VectorAt(3, 1)
	if !ok || last.Searched {
		t.Fatalf("last macroblock = %+v/%v, want an unsearched prediction", last, ok)
	}
	if stats := s.Stats(); stats.Reused < 1 {
		t.Fatalf("stats = %+v, want at least one reused macroblock", stats)
	}
}

func TestDeterministicAcrossIndependentSearchers(t *testing.T) {
	ref := makeFrame(64, 32)
	current := shiftedRight(ref, 1)
	first := newSearcher(searchConfig())
	if err := first.SetReference(ref); err != nil {
		t.Fatalf("first SetReference failed: %v", err)
	}
	a, err := first.Estimate(current)
	if err != nil {
		t.Fatalf("first Estimate failed: %v", err)
	}
	second := newSearcher(searchConfig())
	if err := second.SetReference(ref); err != nil {
		t.Fatalf("second SetReference failed: %v", err)
	}
	b, err := second.Estimate(current)
	if err != nil {
		t.Fatalf("second Estimate failed: %v", err)
	}
	if !fieldsEqual(a, b) {
		t.Fatalf("independent searchers produced different fields")
	}
}

func TestVectorAtBounds(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	if _, err := s.Estimate(ref); err != nil {
		t.Fatalf("Estimate failed: %v", err)
	}
	if _, ok := s.VectorAt(3, 1); !ok {
		t.Fatal("VectorAt(3, 1) missing the last macroblock")
	}
	for _, pos := range [][2]int{{4, 0}, {0, 2}, {-1, 0}, {0, -1}} {
		if _, ok := s.VectorAt(pos[0], pos[1]); ok {
			t.Fatalf("VectorAt(%d, %d) reported a vector outside the field", pos[0], pos[1])
		}
	}
}

func TestFieldCopyStableAfterNextEstimate(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	first, err := s.Estimate(ref)
	if err != nil {
		t.Fatalf("first Estimate failed: %v", err)
	}
	if first.Generation != 1 || first.Vectors[0].X != 0 {
		t.Fatalf("first field = %+v", first)
	}
	second, err := s.Estimate(shiftedRight(ref, 1))
	if err != nil {
		t.Fatalf("second Estimate failed: %v", err)
	}
	if second.Generation != 2 {
		t.Fatalf("second generation = %d, want 2", second.Generation)
	}
	if first.Generation != 1 || first.Vectors[0].X != 0 || !first.Vectors[0].Searched {
		t.Fatalf("returned first field changed after the next estimate: %+v", first.Vectors[0])
	}
	current := s.Field()
	if current.Generation != 2 {
		t.Fatalf("committed field generation = %d, want 2", current.Generation)
	}
	v, _ := s.VectorAt(1, 0)
	if v.X != 1 || v.Y != 0 {
		t.Fatalf("committed vector after the shift = %+v, want (1, 0)", v)
	}
}

func TestStatsReportCounts(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	field, err := s.Estimate(ref)
	if err != nil {
		t.Fatalf("Estimate failed: %v", err)
	}
	stats := s.Stats()
	if stats.Frames != 1 || stats.Generation != 1 || stats.Macroblocks != 8 {
		t.Fatalf("stats = %+v, want one frame and eight macroblocks", stats)
	}
	if stats.Searched+stats.Reused != 8 {
		t.Fatalf("searched+reused = %d, want 8", stats.Searched+stats.Reused)
	}
	if stats.Evaluations != field.Evaluations || stats.Evaluations <= 0 {
		t.Fatalf("stats evaluations = %d, field = %d", stats.Evaluations, field.Evaluations)
	}
}

func TestResetClearsState(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	if _, err := s.Estimate(ref); err != nil {
		t.Fatalf("Estimate failed: %v", err)
	}
	if err := s.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if _, ok := s.Reference(); ok {
		t.Fatal("Reset kept the reference frame")
	}
	if field := s.Field(); field.Generation != 0 || len(field.Vectors) != 0 {
		t.Fatalf("field after Reset = %+v, want empty", field)
	}
	if stats := s.Stats(); stats.Frames != 0 || stats.Generation != 0 || stats.Macroblocks != 0 {
		t.Fatalf("stats after Reset = %+v, want zero", stats)
	}
}

func TestSnapshotRestoreField(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	if _, err := s.Estimate(shiftedRight(ref, 1)); err != nil {
		t.Fatalf("Estimate failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSearcher(searchConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !fieldsEqual(restored.Field(), s.Field()) {
		t.Fatalf("restored field = %+v, want %+v", restored.Field(), s.Field())
	}
	stored, ok := restored.Reference()
	if !ok || !framesEqual(stored, shiftedRight(ref, 1)) {
		t.Fatal("restored reference frame differs from the committed current frame")
	}
	next, err := restored.Estimate(shiftedRight(ref, 2))
	if err != nil {
		t.Fatalf("Estimate after restore failed: %v", err)
	}
	if next.Generation != 2 {
		t.Fatalf("generation after restore = %d, want 2", next.Generation)
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	s := newSearcher(searchConfig())
	ref := makeFrame(64, 32)
	if err := s.SetReference(ref); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}
	if _, err := s.Estimate(ref); err != nil {
		t.Fatalf("Estimate failed: %v", err)
	}
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if s.Generation() != 1 || s.Field().Generation != 1 {
		t.Fatalf("generation after malformed restore = %d/%d, want 1", s.Generation(), s.Field().Generation)
	}
	if _, ok := s.Reference(); !ok {
		t.Fatal("malformed restore dropped the reference frame")
	}
	if stats := s.Stats(); stats.Frames != 1 {
		t.Fatalf("stats after malformed restore = %+v, want one frame", stats)
	}
}

func TestSetEarlyExitValidation(t *testing.T) {
	s := newSearcher(searchConfig())
	if err := s.SetEarlyExit(-1); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative threshold error = %v, want ErrInvalidConfig", err)
	}
	if err := s.SetEarlyExit(5); err != nil {
		t.Fatalf("SetEarlyExit(5) failed: %v", err)
	}
	if got := s.Config().EarlyExitSAD; got != 5 {
		t.Fatalf("EarlyExitSAD = %d, want 5", got)
	}
}
