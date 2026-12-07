package task

import (
	"bytes"
	"errors"
	"testing"

	impl "gsb/batch65-go-game-av-07"
)

func newClaheMapper(cfg impl.ClaheConfig) *impl.ClaheTileMapper {
	return impl.NewClaheTileMapper(cfg)
}

func gradientPlane(w, h int) []byte {
	pix := make([]byte, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			pix[y*w+x] = byte((x*7 + y*13) % 256)
		}
	}
	return pix
}

func lumaPlane(id, w, h int, pix []byte) impl.LumaPlane {
	return impl.LumaPlane{FrameID: id, Width: w, Height: h, Pixels: pix}
}

func horizontalBlendPlane() []byte {
	pix := make([]byte, 32)
	for y := 0; y < 4; y++ {
		for x := 0; x < 8; x++ {
			if x < 4 {
				idx := y*4 + x
				switch {
				case idx < 4:
					pix[y*8+x] = 0
				case idx < 12:
					pix[y*8+x] = 100
				default:
					pix[y*8+x] = 200
				}
				continue
			}
			idx := y*4 + (x - 4)
			if idx < 12 {
				pix[y*8+x] = 0
			} else {
				pix[y*8+x] = 100
			}
		}
	}
	return pix
}

func verticalBlendPlane() []byte {
	pix := make([]byte, 32)
	for y := 0; y < 8; y++ {
		for x := 0; x < 4; x++ {
			if y < 4 {
				idx := y*4 + x
				switch {
				case idx < 4:
					pix[y*4+x] = 0
				case idx < 12:
					pix[y*4+x] = 100
				default:
					pix[y*4+x] = 200
				}
				continue
			}
			idx := (y-4)*4 + x
			if idx < 12 {
				pix[y*4+x] = 0
			} else {
				pix[y*4+x] = 100
			}
		}
	}
	return pix
}

func TestConfigValidation(t *testing.T) {
	cases := []impl.ClaheConfig{
		{},
		{TilesX: 2, TilesY: 2, ClipLimit: -1, TileBudget: 4},
		{TilesX: 2, TilesY: 2, ClipLimit: 1, TileBudget: 0},
	}
	frame := lumaPlane(1, 8, 8, gradientPlane(8, 8))
	for _, cfg := range cases {
		m := newClaheMapper(cfg)
		if err := m.SubmitFrame(frame); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("SubmitFrame with %+v error = %v, want ErrInvalidConfig", cfg, err)
		}
	}
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 1, TileBudget: 4})
	if err := m.SubmitFrame(lumaPlane(1, 4, 1, make([]byte, 4))); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("short frame error = %v, want ErrInvalidFrame", err)
	}
	if err := m.SubmitFrame(lumaPlane(2, 4, 4, make([]byte, 15))); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("mismatched plane error = %v, want ErrInvalidFrame", err)
	}
}

func TestTileRectPartition(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 0, TileBudget: 4})
	if err := m.SubmitFrame(lumaPlane(1, 8, 8, gradientPlane(8, 8))); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	cases := []struct {
		tx, ty int
		want   impl.TileRect
	}{
		{0, 0, impl.TileRect{X: 0, Y: 0, W: 4, H: 4}},
		{1, 0, impl.TileRect{X: 4, Y: 0, W: 4, H: 4}},
		{0, 1, impl.TileRect{X: 0, Y: 4, W: 4, H: 4}},
		{1, 1, impl.TileRect{X: 4, Y: 4, W: 4, H: 4}},
	}
	for _, c := range cases {
		got, ok := m.TileRect(c.tx, c.ty)
		if !ok || got != c.want {
			t.Fatalf("TileRect(%d,%d) = %+v/%v, want %+v", c.tx, c.ty, got, ok, c.want)
		}
	}
	if _, ok := m.TileRect(2, 0); ok {
		t.Fatal("TileRect accepted an out of range column")
	}
	if _, ok := m.TileRect(0, 2); ok {
		t.Fatal("TileRect accepted an out of range row")
	}
}

func TestClipLimitZeroKeepsPixels(t *testing.T) {
	pix := gradientPlane(8, 8)
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 0, TileBudget: 4})
	if err := m.SubmitFrame(lumaPlane(1, 8, 8, pix)); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	out := m.Output()
	if !out.Sealed || out.Width != 8 || out.Height != 8 {
		t.Fatalf("output = %+v, want a sealed 8x8 frame", out)
	}
	if !bytes.Equal(out.Pixels, pix) {
		t.Fatal("a zero clip limit changed the pixels")
	}
}

func TestClipAndRemainderRedistribution(t *testing.T) {
	pix := make([]byte, 256)
	for i := 0; i < 100; i++ {
		pix[i] = 200
	}
	for i := 0; i < 156; i++ {
		pix[100+i] = byte(i)
	}
	m := newClaheMapper(impl.ClaheConfig{TilesX: 1, TilesY: 1, ClipLimit: 10, TileBudget: 1})
	if err := m.SubmitFrame(lumaPlane(1, 16, 16, pix)); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	table, ok := m.TileTable(0, 0)
	if !ok {
		t.Fatal("TileTable(0,0) was not available after the frame was sealed")
	}
	cases := []struct {
		value byte
		want  byte
	}{
		{0, 1},
		{89, 179},
		{155, 245},
		{200, 255},
	}
	for _, c := range cases {
		if table[c.value] != c.want {
			t.Fatalf("table[%d] = %d, want %d", c.value, table[c.value], c.want)
		}
	}
}

func TestHorizontalBlendUsesBothTables(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 1, ClipLimit: 32, TileBudget: 2})
	pix := horizontalBlendPlane()
	if err := m.SubmitFrame(lumaPlane(1, 8, 4, pix)); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	left, ok := m.TileTable(0, 0)
	if !ok {
		t.Fatal("left tile table missing")
	}
	right, ok := m.TileTable(1, 0)
	if !ok {
		t.Fatal("right tile table missing")
	}
	if left[100] == right[100] {
		t.Fatalf("both tile tables map 100 to %d, the blend would be invisible", left[100])
	}
	want := byte((int(left[100])*(8-6) + int(right[100])*6) / 8)
	got, ok := m.Sample(3, 2)
	if !ok {
		t.Fatal("Sample(3,2) was rejected after the frame was sealed")
	}
	if got != want {
		t.Fatalf("Sample(3,2) = %d, want %d", got, want)
	}
}

func TestVerticalBlendUsesBothTables(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 1, TilesY: 2, ClipLimit: 32, TileBudget: 2})
	pix := verticalBlendPlane()
	if err := m.SubmitFrame(lumaPlane(1, 4, 8, pix)); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	top, ok := m.TileTable(0, 0)
	if !ok {
		t.Fatal("top tile table missing")
	}
	bottom, ok := m.TileTable(0, 1)
	if !ok {
		t.Fatal("bottom tile table missing")
	}
	if top[100] == bottom[100] {
		t.Fatalf("both tile tables map 100 to %d, the blend would be invisible", top[100])
	}
	want := byte((int(top[100])*(8-4) + int(bottom[100])*4) / 8)
	got, ok := m.Sample(1, 2)
	if !ok {
		t.Fatal("Sample(1,2) was rejected after the frame was sealed")
	}
	if got != want {
		t.Fatalf("Sample(1,2) = %d, want %d", got, want)
	}
}

func TestTileBudgetSplitsProcessing(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 0, TileBudget: 3})
	if err := m.SubmitFrame(lumaPlane(1, 8, 8, gradientPlane(8, 8))); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	if !m.Pending() || m.TilesDone() != 3 {
		t.Fatalf("after submit pending = %v tiles = %d, want pending with 3 tiles", m.Pending(), m.TilesDone())
	}
	if out := m.Output(); out.Width != 0 || out.Sealed {
		t.Fatalf("premature output = %+v, want no sealed frame yet", out)
	}
	if err := m.ContinueFrame(); err != nil {
		t.Fatalf("ContinueFrame failed: %v", err)
	}
	if m.Pending() || m.TilesDone() != 4 {
		t.Fatalf("after continue pending = %v tiles = %d, want sealed with 4 tiles", m.Pending(), m.TilesDone())
	}
	if out := m.Output(); !out.Sealed || out.Width != 8 || out.Tiles != 4 {
		t.Fatalf("output = %+v, want a sealed 8x8 frame built from 4 tiles", out)
	}
}

func TestPendingFrameKeepsPreviousOutput(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 0, TileBudget: 1})
	first := gradientPlane(8, 8)
	if err := m.SubmitFrame(lumaPlane(1, 8, 8, first)); err != nil {
		t.Fatalf("first SubmitFrame failed: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := m.ContinueFrame(); err != nil {
			t.Fatalf("ContinueFrame %d failed: %v", i, err)
		}
	}
	sealed := m.Output()
	second := make([]byte, 64)
	for i := range second {
		second[i] = byte(255 - i%256)
	}
	if err := m.SubmitFrame(lumaPlane(2, 8, 8, second)); err != nil {
		t.Fatalf("second SubmitFrame failed: %v", err)
	}
	if !m.Pending() {
		t.Fatal("second frame is not pending after one tile")
	}
	if got := m.Output(); !bytes.Equal(got.Pixels, sealed.Pixels) {
		t.Fatal("a partially processed frame replaced the previous sealed output")
	}
}

func TestFrameOrderEnforced(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 0, TileBudget: 4})
	pix := gradientPlane(8, 8)
	if err := m.SubmitFrame(lumaPlane(5, 8, 8, pix)); err != nil {
		t.Fatalf("SubmitFrame(5) failed: %v", err)
	}
	if err := m.SubmitFrame(lumaPlane(5, 8, 8, pix)); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("repeated frame id error = %v, want ErrFrameOrder", err)
	}
	if err := m.SubmitFrame(lumaPlane(4, 8, 8, pix)); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("older frame id error = %v, want ErrFrameOrder", err)
	}
	if err := m.SubmitFrame(lumaPlane(7, 8, 8, pix)); err != nil {
		t.Fatalf("SubmitFrame(7) failed: %v", err)
	}
}

func TestPendingRejectsNewFrame(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 0, TileBudget: 1})
	pix := gradientPlane(8, 8)
	if err := m.SubmitFrame(lumaPlane(5, 8, 8, pix)); err != nil {
		t.Fatalf("SubmitFrame(5) failed: %v", err)
	}
	if err := m.SubmitFrame(lumaPlane(6, 8, 8, pix)); !errors.Is(err, impl.ErrFramePending) {
		t.Fatalf("submit while pending error = %v, want ErrFramePending", err)
	}
}

func TestOutputDimensionsAfterSeal(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 3, TileBudget: 4})
	if err := m.SubmitFrame(lumaPlane(1, 8, 4, gradientPlane(8, 4))); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	out := m.Output()
	if out.FrameID != 1 || out.Width != 8 || out.Height != 4 {
		t.Fatalf("output = %+v, want frame 1 at 8x4", out)
	}
	if len(out.Pixels) != 32 {
		t.Fatalf("pixel count = %d, want 32", len(out.Pixels))
	}
	if out.Tiles != 4 || !out.Sealed {
		t.Fatalf("output = %+v, want 4 tiles and sealed", out)
	}
}

func TestSnapshotResumeMatchesUninterrupted(t *testing.T) {
	cfg := impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 5, TileBudget: 2}
	m := newClaheMapper(cfg)
	pix := gradientPlane(8, 8)
	if err := m.SubmitFrame(lumaPlane(3, 8, 8, pix)); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newClaheMapper(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != cfg {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), cfg)
	}
	if err := restored.ContinueFrame(); err != nil {
		t.Fatalf("restored ContinueFrame failed: %v", err)
	}
	fresh := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 5, TileBudget: 4})
	if err := fresh.SubmitFrame(lumaPlane(3, 8, 8, pix)); err != nil {
		t.Fatalf("fresh SubmitFrame failed: %v", err)
	}
	got := restored.Output()
	want := fresh.Output()
	if !bytes.Equal(got.Pixels, want.Pixels) {
		t.Fatal("restored output differs from the uninterrupted run")
	}
	if restored.Pending() {
		t.Fatal("restored mapper still reports a pending frame")
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 0, TileBudget: 4})
	if err := m.SubmitFrame(lumaPlane(1, 8, 8, gradientPlane(8, 8))); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	before := m.Stats()
	if err := m.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := m.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
}

func TestStatsCounters(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 0, TileBudget: 4})
	for id := 1; id <= 2; id++ {
		if err := m.SubmitFrame(lumaPlane(id, 8, 8, gradientPlane(8, 8))); err != nil {
			t.Fatalf("SubmitFrame(%d) failed: %v", id, err)
		}
	}
	stats := m.Stats()
	if stats.Frames != 2 || stats.Sealed != 2 || stats.Tiles != 8 || stats.Remaining != 0 {
		t.Fatalf("stats = %+v, want 2 frames, 2 sealed, 8 tiles, 0 remaining", stats)
	}
}

func TestSampleBounds(t *testing.T) {
	m := newClaheMapper(impl.ClaheConfig{TilesX: 2, TilesY: 2, ClipLimit: 0, TileBudget: 4})
	if _, ok := m.Sample(0, 0); ok {
		t.Fatal("Sample succeeded before any frame was sealed")
	}
	if err := m.SubmitFrame(lumaPlane(1, 8, 8, gradientPlane(8, 8))); err != nil {
		t.Fatalf("SubmitFrame failed: %v", err)
	}
	if _, ok := m.Sample(0, 0); !ok {
		t.Fatal("Sample(0,0) was rejected on a sealed frame")
	}
	for _, point := range [][2]int{{-1, 0}, {8, 0}, {0, 8}} {
		if _, ok := m.Sample(point[0], point[1]); ok {
			t.Fatalf("Sample(%d,%d) succeeded outside the frame", point[0], point[1])
		}
	}
}
