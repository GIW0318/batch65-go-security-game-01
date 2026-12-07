package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch65-go-game-render-08"
)

func lightmapApprox(got, want float64) bool {
	return math.Abs(got-want) <= 1e-9
}

func newDilator(width, height, maxRings int) *impl.LightmapGutterDilator {
	return impl.NewLightmapGutterDilator(impl.GutterConfig{
		AtlasWidth:       width,
		AtlasHeight:      height,
		MaxRingsPerChart: maxRings,
	})
}

func mustRegisterChart(t *testing.T, d *impl.LightmapGutterDilator, spec impl.ChartSpec) {
	t.Helper()
	if err := d.RegisterChart(spec); err != nil {
		t.Fatalf("RegisterChart(%d) failed: %v", spec.ChartID, err)
	}
}

func mustTexel(t *testing.T, d *impl.LightmapGutterDilator, x, y int) float64 {
	t.Helper()
	value, err := d.TexelAt(x, y)
	if err != nil {
		t.Fatalf("TexelAt(%d,%d) failed: %v", x, y, err)
	}
	return value
}

func TestRegisterChartValidatesGeometryAndContent(t *testing.T) {
	d := newDilator(10, 10, 2)
	cases := []impl.ChartSpec{
		{ChartID: 1, X: 0, Y: 0, Width: 0, Height: 1, Gutter: 1, Values: []float64{1}},
		{ChartID: 1, X: 8, Y: 0, Width: 3, Height: 1, Gutter: 1, Values: []float64{1, 1, 1}},
		{ChartID: 1, X: 0, Y: 0, Width: 1, Height: 1, Gutter: -1, Values: []float64{1}},
		{ChartID: 1, X: 0, Y: 0, Width: 2, Height: 1, Gutter: 1, Values: []float64{1}},
		{ChartID: 1, X: 0, Y: 0, Width: 2, Height: 1, Gutter: 1, Values: []float64{1, 2}, Mask: []bool{true}},
		{ChartID: 1, X: 0, Y: 0, Width: 2, Height: 1, Gutter: 1, Values: []float64{1, 2}, Mask: []bool{false, false}},
	}
	for i, spec := range cases {
		if err := d.RegisterChart(spec); !errors.Is(err, impl.ErrInvalidChart) {
			t.Fatalf("case %d error = %v, want ErrInvalidChart", i, err)
		}
	}
	valid := impl.ChartSpec{ChartID: 1, X: 1, Y: 1, Width: 2, Height: 2, Gutter: 1, Values: []float64{1, 2, 3, 4}}
	mustRegisterChart(t, d, valid)
	if err := d.RegisterChart(valid); !errors.Is(err, impl.ErrChartExists) {
		t.Fatalf("duplicate chart error = %v, want ErrChartExists", err)
	}
}

func TestRegisterChartRejectsContentOverlap(t *testing.T) {
	d := newDilator(8, 8, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 1, Y: 1, Width: 2, Height: 2, Gutter: 1, Values: []float64{1, 1, 1, 1}})
	overlap := impl.ChartSpec{ChartID: 2, X: 2, Y: 2, Width: 2, Height: 2, Gutter: 1, Values: []float64{1, 1, 1, 1}}
	if err := d.RegisterChart(overlap); !errors.Is(err, impl.ErrChartOverlap) {
		t.Fatalf("overlap error = %v, want ErrChartOverlap", err)
	}
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 3, X: 5, Y: 5, Width: 1, Height: 1, Gutter: 1, Values: []float64{2}})
	if d.ChartCount() != 2 {
		t.Fatalf("ChartCount = %d, want 2", d.ChartCount())
	}
}

func TestChartInfoReportsBoundaryAndGutterTexels(t *testing.T) {
	d := newDilator(9, 9, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 3, Y: 3, Width: 1, Height: 1, Gutter: 2, Values: []float64{7}})
	info, ok := d.ChartInfo(1)
	if !ok {
		t.Fatal("ChartInfo missed the registered chart")
	}
	if info.X != 3 || info.Y != 3 || info.Width != 1 || info.Height != 1 || info.Gutter != 2 {
		t.Fatalf("ChartInfo geometry = %+v, want 1x1 at (3,3) with gutter 2", info)
	}
	if info.ValidTexels != 1 || info.BoundaryTexels != 1 || info.GutterTexels != 24 {
		t.Fatalf("ChartInfo counts = %+v, want one valid, one boundary and 24 gutter texels", info)
	}
}

func TestDilateAllFillsTwoRingsAroundChart(t *testing.T) {
	d := newDilator(7, 7, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 2, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{8}})
	report, err := d.DilateAll()
	if err != nil {
		t.Fatalf("DilateAll failed: %v", err)
	}
	if report.Writes != 24 {
		t.Fatalf("report.Writes = %d, want all 24 reserved gutter texels", report.Writes)
	}
	if rings, _ := d.RingsWritten(1); rings != 2 {
		t.Fatalf("RingsWritten = %d, want 2", rings)
	}
	for _, point := range [][2]int{{1, 2}, {2, 0}, {0, 0}, {2, 2}} {
		if got := mustTexel(t, d, point[0], point[1]); !lightmapApprox(got, 8) {
			t.Fatalf("texel (%d,%d) = %v, want 8", point[0], point[1], got)
		}
	}
	if got := mustTexel(t, d, 6, 6); !lightmapApprox(got, 0) {
		t.Fatalf("texel outside the reserved area = %v, want 0", got)
	}
	if stats := d.Stats(); stats.GutterTexels != 24 {
		t.Fatalf("Stats.GutterTexels = %d, want 24", stats.GutterTexels)
	}
}

func TestDilateStopsAtRingBudget(t *testing.T) {
	d := newDilator(7, 7, 1)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 2, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{8}})
	report, err := d.DilateAll()
	if err != nil {
		t.Fatalf("DilateAll failed: %v", err)
	}
	if report.Writes != 8 {
		t.Fatalf("report.Writes = %d, want only the first ring of 8 texels", report.Writes)
	}
	if got := mustTexel(t, d, 1, 1); !lightmapApprox(got, 8) {
		t.Fatalf("first ring texel = %v, want 8", got)
	}
	if got := mustTexel(t, d, 1, 0); !lightmapApprox(got, 0) {
		t.Fatalf("second ring texel = %v, want 0 under the ring budget", got)
	}
}

func TestDilateChartOverBudgetIsAtomic(t *testing.T) {
	d := newDilator(7, 7, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 2, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{8}})
	rings, err := d.DilateChart(1, 3)
	if !errors.Is(err, impl.ErrRingBudget) {
		t.Fatalf("over budget error = %v, want ErrRingBudget", err)
	}
	if rings != 0 {
		t.Fatalf("rings = %d, want 0", rings)
	}
	if got := mustTexel(t, d, 1, 2); !lightmapApprox(got, 0) {
		t.Fatalf("gutter texel after rejected dilation = %v, want 0", got)
	}
	if rings, _ := d.RingsWritten(1); rings != 0 {
		t.Fatalf("RingsWritten after rejected dilation = %d, want 0", rings)
	}
}

func TestDilateChartRejectsUnknownChart(t *testing.T) {
	d := newDilator(7, 7, 2)
	if _, err := d.DilateChart(99, 1); !errors.Is(err, impl.ErrChartNotFound) {
		t.Fatalf("unknown chart error = %v, want ErrChartNotFound", err)
	}
	if _, ok := d.ChartInfo(99); ok {
		t.Fatal("ChartInfo reported an unknown chart")
	}
	if d.ChartCount() != 0 {
		t.Fatalf("ChartCount = %d, want 0", d.ChartCount())
	}
}

func TestDilateAveragesSeveralFilledNeighbours(t *testing.T) {
	d := newDilator(9, 5, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 2, Y: 2, Width: 3, Height: 1, Gutter: 2, Values: []float64{1, 2, 3}})
	if _, err := d.DilateAll(); err != nil {
		t.Fatalf("DilateAll failed: %v", err)
	}
	if got := mustTexel(t, d, 2, 1); !lightmapApprox(got, 1.5) {
		t.Fatalf("texel (2,1) = %v, want average 1.5 of neighbours 1 and 2", got)
	}
	if got := mustTexel(t, d, 3, 1); !lightmapApprox(got, 2) {
		t.Fatalf("texel (3,1) = %v, want average 2 of neighbours 1, 2 and 3", got)
	}
	if got := mustTexel(t, d, 4, 1); !lightmapApprox(got, 2.5) {
		t.Fatalf("texel (4,1) = %v, want average 2.5 of neighbours 2 and 3", got)
	}
}

func TestSharedGutterGoesToSmallerChartID(t *testing.T) {
	d := newDilator(9, 5, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 2, X: 5, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{20}})
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 1, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{10}})
	if _, err := d.DilateAll(); err != nil {
		t.Fatalf("DilateAll failed: %v", err)
	}
	owner, ok := d.OwnerAt(3, 2)
	if !ok || owner != 1 {
		t.Fatalf("OwnerAt(3,2) = %d/%v, want chart 1", owner, ok)
	}
	if got := mustTexel(t, d, 3, 2); !lightmapApprox(got, 10) {
		t.Fatalf("shared texel = %v, want 10 from the smaller chart identifier", got)
	}
	if stats := d.Stats(); stats.SharedGutterTexels == 0 {
		t.Fatalf("Stats.SharedGutterTexels = 0, want the overlapping gutter texels to be counted")
	}
}

func TestSecondDilateAllWritesNothing(t *testing.T) {
	d := newDilator(9, 5, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 2, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{5}})
	first, err := d.DilateAll()
	if err != nil {
		t.Fatalf("first DilateAll failed: %v", err)
	}
	if first.Writes == 0 {
		t.Fatal("first DilateAll wrote nothing")
	}
	before := mustTexel(t, d, 0, 2)
	second, err := d.DilateAll()
	if err != nil {
		t.Fatalf("second DilateAll failed: %v", err)
	}
	if second.Writes != 0 {
		t.Fatalf("second DilateAll wrote %d texels, want 0", second.Writes)
	}
	if got := mustTexel(t, d, 0, 2); got != before {
		t.Fatalf("second DilateAll changed texel (0,2) from %v to %v", before, got)
	}
}

func TestTexelAtAndSetTexelValidateOwnership(t *testing.T) {
	d := newDilator(9, 5, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 1, Y: 2, Width: 1, Height: 1, Gutter: 1, Values: []float64{4}})
	if got := mustTexel(t, d, 1, 2); !lightmapApprox(got, 4) {
		t.Fatalf("content texel = %v, want 4", got)
	}
	if _, err := d.TexelAt(-1, 0); !errors.Is(err, impl.ErrOutOfAtlas) {
		t.Fatalf("out of atlas error = %v, want ErrOutOfAtlas", err)
	}
	if err := d.SetTexel(1, 2, 9); !errors.Is(err, impl.ErrOccupiedTexel) {
		t.Fatalf("content write error = %v, want ErrOccupiedTexel", err)
	}
	if err := d.SetTexel(0, 1, 9); !errors.Is(err, impl.ErrOccupiedTexel) {
		t.Fatalf("gutter write error = %v, want ErrOccupiedTexel", err)
	}
	if err := d.SetTexel(8, 0, 5); err != nil {
		t.Fatalf("free texel write failed: %v", err)
	}
	if got := mustTexel(t, d, 8, 0); !lightmapApprox(got, 5) {
		t.Fatalf("free texel = %v, want 5", got)
	}
}

func TestOwnerAtTracksContentAndFilledGutter(t *testing.T) {
	d := newDilator(9, 5, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 1, Y: 2, Width: 1, Height: 1, Gutter: 1, Values: []float64{4}})
	if owner, ok := d.OwnerAt(1, 2); !ok || owner != 1 {
		t.Fatalf("OwnerAt(content) = %d/%v, want 1/true", owner, ok)
	}
	if _, ok := d.OwnerAt(0, 2); ok {
		t.Fatal("OwnerAt reported an empty gutter texel before dilation")
	}
	if _, err := d.DilateAll(); err != nil {
		t.Fatalf("DilateAll failed: %v", err)
	}
	if owner, ok := d.OwnerAt(0, 2); !ok || owner != 1 {
		t.Fatalf("OwnerAt(filled gutter) = %d/%v, want 1/true", owner, ok)
	}
	if _, ok := d.OwnerAt(8, 0); ok {
		t.Fatal("OwnerAt reported a texel outside every chart")
	}
}

func TestStatsReportChartsBoundaryAndWrites(t *testing.T) {
	d := newDilator(9, 5, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 1, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{10}})
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 2, X: 5, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{20}})
	report, err := d.DilateAll()
	if err != nil {
		t.Fatalf("DilateAll failed: %v", err)
	}
	stats := d.Stats()
	if stats.Charts != 2 || stats.BoundaryTexels != 2 {
		t.Fatalf("Stats = %+v, want two charts and two boundary texels", stats)
	}
	if stats.SharedGutterTexels == 0 || stats.GutterTexels == 0 || stats.RingWrites != report.Writes {
		t.Fatalf("Stats = %+v, want shared gutter, filled gutter and ring writes matching report %d", stats, report.Writes)
	}
}

func TestSnapshotRestorePreservesAtlas(t *testing.T) {
	d := newDilator(9, 5, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 1, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{10}})
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 2, X: 5, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{20}})
	if _, err := d.DilateAll(); err != nil {
		t.Fatalf("DilateAll failed: %v", err)
	}
	data, err := d.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDilator(9, 5, 2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got, want := mustTexel(t, restored, 0, 2), mustTexel(t, d, 0, 2); got != want {
		t.Fatalf("restored texel (0,2) = %v, want %v", got, want)
	}
	if owner, ok := restored.OwnerAt(3, 2); !ok || owner != 1 {
		t.Fatalf("restored OwnerAt(3,2) = %d/%v, want 1/true", owner, ok)
	}
	if restored.Stats() != d.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), d.Stats())
	}
	rings, _ := restored.RingsWritten(2)
	if rings != 2 {
		t.Fatalf("restored RingsWritten(2) = %d, want 2", rings)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	d := newDilator(9, 5, 2)
	mustRegisterChart(t, d, impl.ChartSpec{ChartID: 1, X: 1, Y: 2, Width: 1, Height: 1, Gutter: 2, Values: []float64{10}})
	if _, err := d.DilateAll(); err != nil {
		t.Fatalf("DilateAll failed: %v", err)
	}
	before := mustTexel(t, d, 0, 2)
	if err := d.Restore([]byte("not-a-lightmap-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := d.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := mustTexel(t, d, 0, 2); got != before {
		t.Fatalf("texel after malformed restore = %v, want %v", got, before)
	}
}
