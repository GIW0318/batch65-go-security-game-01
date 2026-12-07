package task

import (
	"bytes"
	"errors"
	"testing"

	impl "gsb/batch65-go-game-av-06"
)

func newRoiScaler(cfg impl.RoiConfig) *impl.RoiCropScaler {
	return impl.NewRoiCropScaler(cfg)
}

func roiFrame(id, w, h int, luma []byte, cb, cr byte) impl.FramePlanes {
	cw := (w + 1) / 2
	ch := (h + 1) / 2
	cbPlane := make([]byte, cw*ch)
	crPlane := make([]byte, cw*ch)
	for i := range cbPlane {
		cbPlane[i] = cb
		crPlane[i] = cr
	}
	return impl.FramePlanes{FrameID: id, Width: w, Height: h, Luma: luma, Cb: cbPlane, Cr: crPlane}
}

func rowsOf(w int, vals ...byte) []byte {
	out := make([]byte, 0, w*len(vals))
	for _, v := range vals {
		for i := 0; i < w; i++ {
			out = append(out, v)
		}
	}
	return out
}

func setFullROI(t *testing.T, s *impl.RoiCropScaler, w, h int) {
	t.Helper()
	if err := s.SetROI(impl.RoiRect{X: 0, Y: 0, W: w, H: h}); err != nil {
		t.Fatalf("SetROI full frame failed: %v", err)
	}
}

func TestConfigAndROIValidation(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{})
	if _, err := s.SubmitFrame(roiFrame(1, 2, 2, []byte{1, 2, 3, 4}, 0, 0)); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("invalid config error = %v, want ErrInvalidConfig", err)
	}
	s = newRoiScaler(impl.RoiConfig{TargetWidth: 2, TargetHeight: 2, RowBudget: 2})
	if err := s.SetROI(impl.RoiRect{W: 0, H: 2}); !errors.Is(err, impl.ErrInvalidRect) {
		t.Fatalf("zero width error = %v, want ErrInvalidRect", err)
	}
	if err := s.SetROI(impl.RoiRect{W: 2, H: -1}); !errors.Is(err, impl.ErrInvalidRect) {
		t.Fatalf("negative height error = %v, want ErrInvalidRect", err)
	}
	want := impl.RoiRect{X: -2, Y: 0, W: 4, H: 2}
	if err := s.SetROI(want); err != nil {
		t.Fatalf("SetROI(%+v) failed: %v", want, err)
	}
	if got := s.ROI(); got != want {
		t.Fatalf("ROI = %+v, want %+v", got, want)
	}
	if got := s.Config(); got != (impl.RoiConfig{TargetWidth: 2, TargetHeight: 2, RowBudget: 2}) {
		t.Fatalf("Config = %+v, want target 2x2 budget 2", got)
	}
}

func TestAlignSourceRoundsDownToEven(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 6, TargetHeight: 6, RowBudget: 6})
	if err := s.SetROI(impl.RoiRect{X: 1, Y: 1, W: 4, H: 4}); err != nil {
		t.Fatalf("SetROI failed: %v", err)
	}
	got, ok := s.AlignSource(8, 8)
	if !ok {
		t.Fatal("AlignSource reported an empty region for a rect inside the frame")
	}
	want := impl.RoiRect{X: 0, Y: 0, W: 6, H: 6}
	if got != want {
		t.Fatalf("AlignSource = %+v, want %+v", got, want)
	}
}

func TestAlignSourceClampsInsideFrame(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 4, TargetHeight: 4, RowBudget: 4})
	if err := s.SetROI(impl.RoiRect{X: -3, Y: 2, W: 5, H: 5}); err != nil {
		t.Fatalf("SetROI failed: %v", err)
	}
	got, ok := s.AlignSource(8, 8)
	if !ok {
		t.Fatal("AlignSource rejected a rect that overlaps the frame")
	}
	if want := (impl.RoiRect{X: 0, Y: 2, W: 2, H: 6}); got != want {
		t.Fatalf("AlignSource = %+v, want %+v", got, want)
	}
	if err := s.SetROI(impl.RoiRect{X: 2, Y: 2, W: 3, H: 3}); err != nil {
		t.Fatalf("SetROI failed: %v", err)
	}
	got, ok = s.AlignSource(8, 8)
	if !ok {
		t.Fatal("AlignSource rejected a rect whose right edge was odd")
	}
	if want := (impl.RoiRect{X: 2, Y: 2, W: 4, H: 4}); got != want {
		t.Fatalf("odd right edge AlignSource = %+v, want %+v", got, want)
	}
}

func TestHorizontalPhase(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 3, TargetHeight: 2, RowBudget: 4})
	setFullROI(t, s, 4, 2)
	row := []byte{0, 30, 60, 90}
	out, err := s.SubmitFrame(roiFrame(1, 4, 2, append(append([]byte{}, row...), row...), 4, 6))
	if err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	want := []byte{0, 40, 80, 0, 40, 80}
	if !bytes.Equal(out.Luma, want) {
		t.Fatalf("luma = %v, want %v", out.Luma, want)
	}
	if out.Width != 3 || out.Height != 2 || out.Rows != 2 || out.Invalid {
		t.Fatalf("output = %+v, want 3x2 with two rows and valid bytes", out)
	}
	if out.Source != (impl.RoiRect{X: 0, Y: 0, W: 4, H: 2}) {
		t.Fatalf("source = %+v, want the whole 4x2 frame", out.Source)
	}
}

func TestVerticalPhase(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 2, TargetHeight: 3, RowBudget: 4})
	setFullROI(t, s, 4, 4)
	out, err := s.SubmitFrame(roiFrame(1, 4, 4, rowsOf(4, 10, 20, 30, 40), 0, 0))
	if err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	want := []byte{10, 10, 23, 23, 36, 36}
	if !bytes.Equal(out.Luma, want) {
		t.Fatalf("luma = %v, want %v", out.Luma, want)
	}
}

func TestBilinearTwoDimensions(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 3, TargetHeight: 3, RowBudget: 3})
	setFullROI(t, s, 2, 2)
	out, err := s.SubmitFrame(roiFrame(1, 2, 2, []byte{0, 100, 200, 250}, 7, 9))
	if err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	want := []byte{0, 66, 100, 133, 177, 200, 200, 233, 250}
	if !bytes.Equal(out.Luma, want) {
		t.Fatalf("luma = %v, want %v", out.Luma, want)
	}
	if len(out.Cb) != 4 || len(out.Cr) != 4 {
		t.Fatalf("chroma sizes = %d/%d, want 2x2", len(out.Cb), len(out.Cr))
	}
	for i := range out.Cb {
		if out.Cb[i] != 7 || out.Cr[i] != 9 {
			t.Fatalf("chroma[%d] = %d/%d, want 7/9", i, out.Cb[i], out.Cr[i])
		}
	}
}

func TestEdgeSamplesReplicate(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 5, TargetHeight: 4, RowBudget: 4})
	setFullROI(t, s, 2, 4)
	out, err := s.SubmitFrame(roiFrame(1, 2, 4, rowsOf(2, 10, 20, 30, 40), 0, 0))
	if err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	want := []byte{10, 14, 18, 20, 20, 10, 14, 18, 20, 20, 10, 14, 18, 20, 20, 10, 14, 18, 20, 20}
	if !bytes.Equal(out.Luma, want) {
		t.Fatalf("luma = %v, want %v", out.Luma, want)
	}
}

func TestRowBudgetKeepsPreviousRows(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 2, TargetHeight: 4, RowBudget: 1})
	setFullROI(t, s, 2, 4)
	if _, err := s.SubmitFrame(roiFrame(1, 2, 4, rowsOf(2, 1, 2, 3, 4), 0, 0)); err != nil {
		t.Fatalf("first SubmitFrame failed: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := s.ContinueFrame(); err != nil {
			t.Fatalf("ContinueFrame %d failed: %v", i, err)
		}
	}
	if s.Pending() {
		t.Fatal("frame still pending after producing all four rows")
	}
	out, err := s.SubmitFrame(roiFrame(2, 2, 4, rowsOf(2, 5, 6, 7, 8), 0, 0))
	if err != nil {
		t.Fatalf("second SubmitFrame failed: %v", err)
	}
	want := []byte{5, 5, 2, 2, 3, 3, 4, 4}
	if !bytes.Equal(out.Luma, want) {
		t.Fatalf("luma = %v, want %v (rows above budget keep the previous frame)", out.Luma, want)
	}
	if out.Rows != 1 || s.RowsDone() != 1 {
		t.Fatalf("rows = %d/%d, want 1", out.Rows, s.RowsDone())
	}
}

func TestContinueFrameCompletes(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 2, TargetHeight: 4, RowBudget: 2})
	setFullROI(t, s, 2, 4)
	if _, err := s.SubmitFrame(roiFrame(1, 2, 4, rowsOf(2, 1, 2, 3, 4), 0, 0)); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	if !s.Pending() || s.RowsDone() != 2 {
		t.Fatalf("after submit pending = %v rows = %d, want pending with 2 rows", s.Pending(), s.RowsDone())
	}
	out, err := s.ContinueFrame()
	if err != nil {
		t.Fatalf("ContinueFrame failed: %v", err)
	}
	if s.Pending() || s.RowsDone() != 4 {
		t.Fatalf("after continue pending = %v rows = %d, want sealed with 4 rows", s.Pending(), s.RowsDone())
	}
	want := []byte{1, 1, 2, 2, 3, 3, 4, 4}
	if !bytes.Equal(out.Luma, want) {
		t.Fatalf("luma = %v, want %v", out.Luma, want)
	}
	if stats := s.Stats(); stats.Frames != 1 || stats.Sealed != 1 {
		t.Fatalf("stats = %+v, want one frame and one sealed frame", stats)
	}
}

func TestFrameOrderAndPending(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 2, TargetHeight: 4, RowBudget: 1})
	setFullROI(t, s, 2, 4)
	if _, err := s.SubmitFrame(roiFrame(5, 2, 4, rowsOf(2, 1, 2, 3, 4), 0, 0)); err != nil {
		t.Fatalf("SubmitFrame(5) failed: %v", err)
	}
	if _, err := s.SubmitFrame(roiFrame(6, 2, 4, rowsOf(2, 1, 2, 3, 4), 0, 0)); !errors.Is(err, impl.ErrFramePending) {
		t.Fatalf("submit while pending error = %v, want ErrFramePending", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := s.ContinueFrame(); err != nil {
			t.Fatalf("ContinueFrame failed: %v", err)
		}
	}
	if _, err := s.SubmitFrame(roiFrame(5, 2, 4, rowsOf(2, 1, 2, 3, 4), 0, 0)); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("repeated frame id error = %v, want ErrFrameOrder", err)
	}
	if _, err := s.SubmitFrame(roiFrame(4, 2, 4, rowsOf(2, 1, 2, 3, 4), 0, 0)); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("older frame id error = %v, want ErrFrameOrder", err)
	}
	if _, err := s.SubmitFrame(roiFrame(7, 2, 4, rowsOf(2, 1, 2, 3, 4), 0, 0)); err != nil {
		t.Fatalf("SubmitFrame(7) failed: %v", err)
	}
}

func TestChromaPlanesFollowAlignment(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 6, TargetHeight: 6, RowBudget: 6})
	setFullROI(t, s, 4, 4)
	out, err := s.SubmitFrame(roiFrame(1, 4, 4, rowsOf(4, 0, 0, 0, 0), 7, 9))
	if err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	if len(out.Cb) != 9 || len(out.Cr) != 9 {
		t.Fatalf("chroma sizes = %d/%d, want 3x3", len(out.Cb), len(out.Cr))
	}
	for i := range out.Cb {
		if out.Cb[i] != 7 || out.Cr[i] != 9 {
			t.Fatalf("chroma[%d] = %d/%d, want 7/9", i, out.Cb[i], out.Cr[i])
		}
	}
}

func TestStatsCounters(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 2, TargetHeight: 4, RowBudget: 2})
	setFullROI(t, s, 2, 4)
	if _, err := s.SubmitFrame(roiFrame(1, 2, 4, rowsOf(2, 1, 2, 3, 4), 0, 0)); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	if _, err := s.ContinueFrame(); err != nil {
		t.Fatalf("ContinueFrame failed: %v", err)
	}
	if _, err := s.SubmitFrame(roiFrame(2, 2, 4, rowsOf(2, 5, 6, 7, 8), 0, 0)); err != nil {
		t.Fatalf("second SubmitFrame failed: %v", err)
	}
	stats := s.Stats()
	if stats.Frames != 2 || stats.Sealed != 1 || stats.RowsProduced != 6 {
		t.Fatalf("stats = %+v, want 2 frames, 1 sealed, 6 rows", stats)
	}
}

func TestSnapshotResumeMatchesUninterrupted(t *testing.T) {
	cfg := impl.RoiConfig{TargetWidth: 3, TargetHeight: 4, RowBudget: 2}
	s := newRoiScaler(cfg)
	setFullROI(t, s, 4, 6)
	frame := roiFrame(3, 4, 6, rowsOf(4, 10, 20, 30, 40, 50, 60), 3, 8)
	if _, err := s.SubmitFrame(frame); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRoiScaler(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != cfg {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), cfg)
	}
	for i := 0; i < 2; i++ {
		if _, err := restored.ContinueFrame(); err != nil {
			t.Fatalf("restored ContinueFrame failed: %v", err)
		}
	}
	fresh := newRoiScaler(impl.RoiConfig{TargetWidth: 3, TargetHeight: 4, RowBudget: 12})
	setFullROI(t, fresh, 4, 6)
	if _, err := fresh.SubmitFrame(frame); err != nil {
		t.Fatalf("fresh SubmitFrame failed: %v", err)
	}
	got := restored.Output()
	want := fresh.Output()
	if !bytes.Equal(got.Luma, want.Luma) || !bytes.Equal(got.Cb, want.Cb) || !bytes.Equal(got.Cr, want.Cr) {
		t.Fatalf("restored output differs from the uninterrupted run")
	}
	if restored.Pending() {
		t.Fatal("restored scaler still reports a pending frame")
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 2, TargetHeight: 4, RowBudget: 1})
	setFullROI(t, s, 2, 4)
	if _, err := s.SubmitFrame(roiFrame(1, 2, 4, rowsOf(2, 1, 2, 3, 4), 0, 0)); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if s.RowsDone() != 1 || !s.Pending() {
		t.Fatalf("state after bad restore = rows %d pending %v, want 1/true", s.RowsDone(), s.Pending())
	}
}

func TestSealedOutputAndNextFrame(t *testing.T) {
	s := newRoiScaler(impl.RoiConfig{TargetWidth: 2, TargetHeight: 2, RowBudget: 2})
	setFullROI(t, s, 4, 4)
	out, err := s.SubmitFrame(roiFrame(1, 4, 4, rowsOf(4, 1, 2, 3, 4), 0, 0))
	if err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	if want := []byte{1, 1, 3, 3}; !bytes.Equal(out.Luma, want) {
		t.Fatalf("luma = %v, want %v", out.Luma, want)
	}
	if s.Pending() || out.FrameID != 1 || out.Rows != 2 {
		t.Fatalf("sealed output = %+v pending %v, want frame 1 with two rows", out, s.Pending())
	}
	second, err := s.SubmitFrame(roiFrame(2, 4, 4, rowsOf(4, 10, 20, 30, 40), 0, 0))
	if err != nil {
		t.Fatalf("second SubmitFrame failed: %v", err)
	}
	if want := []byte{10, 10, 30, 30}; !bytes.Equal(second.Luma, want) {
		t.Fatalf("second luma = %v, want %v", second.Luma, want)
	}
	if got := s.Output(); got.FrameID != 2 || got.Rows != 2 {
		t.Fatalf("Output = %+v, want frame 2 with two rows", got)
	}
}
