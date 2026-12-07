package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-av-05"
)

func newAllocator(minDwell int64, maxChars, maxLines int) *impl.KaraokeTimingAllocator {
	return impl.NewKaraokeTimingAllocator(impl.TimingConfig{MinDwellTicks: minDwell, MaxCharsPerLine: maxChars, MaxLines: maxLines})
}

func mustLine(t *testing.T, a *impl.KaraokeTimingAllocator, spec impl.LineSpec) impl.LineTiming {
	t.Helper()
	timing, err := a.RegisterLine(spec)
	if err != nil {
		t.Fatalf("RegisterLine(%q) failed: %v", spec.LineID, err)
	}
	return timing
}

func slotDurations(timing impl.LineTiming) []int64 {
	out := make([]int64, 0, len(timing.Chars))
	for _, slot := range timing.Chars {
		out = append(out, slot.EndTicks-slot.StartTicks)
	}
	return out
}

func timingEqual(a, b impl.LineTiming) bool {
	if a.LineID != b.LineID || a.StartTicks != b.StartTicks || a.EndTicks != b.EndTicks {
		return false
	}
	if a.PerChar != b.PerChar || a.Fallback != b.Fallback || a.Reason != b.Reason || a.Generation != b.Generation {
		return false
	}
	if len(a.Chars) != len(b.Chars) {
		return false
	}
	for i := range a.Chars {
		if a.Chars[i] != b.Chars[i] {
			return false
		}
	}
	return true
}

func TestConfigAndInvalidLine(t *testing.T) {
	a := newAllocator(1, 8, 8)
	if got := a.Config(); got != (impl.TimingConfig{MinDwellTicks: 1, MaxCharsPerLine: 8, MaxLines: 8}) {
		t.Fatalf("Config = %+v, want 1/8/8", got)
	}
	bad := []impl.LineSpec{
		{LineID: "", StartTicks: 0, EndTicks: 10, Weights: []int{1}},
		{LineID: "same", StartTicks: 10, EndTicks: 10, Weights: []int{1}},
		{LineID: "backwards", StartTicks: 10, EndTicks: 5, Weights: []int{1}},
		{LineID: "empty", StartTicks: 0, EndTicks: 10},
		{LineID: "negative", StartTicks: 0, EndTicks: 10, Weights: []int{1, -1}},
	}
	for i, spec := range bad {
		if _, err := a.RegisterLine(spec); !errors.Is(err, impl.ErrInvalidLine) {
			t.Fatalf("bad line %d error = %v, want ErrInvalidLine", i, err)
		}
	}
	if a.Generation() != 0 || a.Stats().Lines != 0 {
		t.Fatalf("invalid lines changed the table: generation %d lines %d", a.Generation(), a.Stats().Lines)
	}
}

func TestEqualWeightsIndexRemainder(t *testing.T) {
	a := newAllocator(1, 8, 8)
	timing := mustLine(t, a, impl.LineSpec{LineID: "equal", StartTicks: 100, EndTicks: 110, Weights: []int{1, 1, 1}})
	if !timing.PerChar || timing.Fallback || len(timing.Chars) != 3 {
		t.Fatalf("timing = %+v, want three per-character slots", timing)
	}
	got := slotDurations(timing)
	if got[0] != 4 || got[1] != 3 || got[2] != 3 {
		t.Fatalf("durations = %v, want [4 3 3]", got)
	}
	if timing.Chars[0].StartTicks != 100 || timing.Chars[0].EndTicks != 104 {
		t.Fatalf("first slot = %+v, want 100..104", timing.Chars[0])
	}
	if timing.Chars[1].EndTicks != 107 || timing.Chars[2].EndTicks != 110 {
		t.Fatalf("boundaries = %d/%d, want 107/110", timing.Chars[1].EndTicks, timing.Chars[2].EndTicks)
	}
}

func TestExactWeightedDivision(t *testing.T) {
	a := newAllocator(1, 8, 8)
	timing := mustLine(t, a, impl.LineSpec{LineID: "weighted", StartTicks: 0, EndTicks: 8, Weights: []int{2, 1, 1}})
	got := slotDurations(timing)
	if got[0] != 4 || got[1] != 2 || got[2] != 2 {
		t.Fatalf("durations = %v, want [4 2 2]", got)
	}
	boundaries := []int64{timing.Chars[0].StartTicks, timing.Chars[1].StartTicks, timing.Chars[2].StartTicks, timing.Chars[2].EndTicks}
	want := []int64{0, 4, 6, 8}
	for i := range want {
		if boundaries[i] != want[i] {
			t.Fatalf("boundaries = %v, want %v", boundaries, want)
		}
	}
}

func TestSingleCharTakesWholeLine(t *testing.T) {
	a := newAllocator(3, 8, 8)
	timing := mustLine(t, a, impl.LineSpec{LineID: "single", StartTicks: 0, EndTicks: 10, Weights: []int{3}})
	if len(timing.Chars) != 1 {
		t.Fatalf("slots = %d, want 1", len(timing.Chars))
	}
	if got := slotDurations(timing); got[0] != 10 {
		t.Fatalf("duration = %d, want 10", got[0])
	}
	if timing.Chars[0].MinDwell {
		t.Fatalf("single char was raised to the minimum dwell: %+v", timing.Chars[0])
	}
	if timing.Chars[0].StartTicks != 0 || timing.Chars[0].EndTicks != 10 {
		t.Fatalf("slot = %+v, want the whole line", timing.Chars[0])
	}
}

func TestMinDwellRaisesTinyChar(t *testing.T) {
	a := newAllocator(3, 8, 8)
	timing := mustLine(t, a, impl.LineSpec{LineID: "dwell", StartTicks: 0, EndTicks: 100, Weights: []int{1, 1000, 1000}})
	got := slotDurations(timing)
	if got[0] != 3 {
		t.Fatalf("tiny char duration = %d, want the 3 tick dwell", got[0])
	}
	if !timing.Chars[0].MinDwell {
		t.Fatalf("tiny char was not marked as raised: %+v", timing.Chars[0])
	}
	var sum int64
	for _, d := range got {
		sum += d
	}
	if sum != 100 {
		t.Fatalf("duration sum = %d, want the whole 100 tick line", sum)
	}
	if timing.Chars[2].EndTicks != 100 {
		t.Fatalf("last boundary = %d, want 100", timing.Chars[2].EndTicks)
	}
}

func TestCharLimitFallsBack(t *testing.T) {
	a := newAllocator(1, 2, 8)
	timing := mustLine(t, a, impl.LineSpec{LineID: "long", StartTicks: 0, EndTicks: 10, Weights: []int{1, 1, 1}})
	if timing.PerChar || !timing.Fallback {
		t.Fatalf("timing = %+v, want whole-line fallback", timing)
	}
	if len(timing.Chars) != 0 {
		t.Fatalf("fallback kept %d character slots", len(timing.Chars))
	}
	if timing.Reason != impl.ReasonCharLimit {
		t.Fatalf("fallback reason = %q, want %q", timing.Reason, impl.ReasonCharLimit)
	}
}

func TestZeroWeightsFallBack(t *testing.T) {
	a := newAllocator(3, 8, 8)
	timing := mustLine(t, a, impl.LineSpec{LineID: "silent", StartTicks: 0, EndTicks: 10, Weights: []int{0, 0}})
	if timing.PerChar || !timing.Fallback || timing.Reason != impl.ReasonZeroWeights {
		t.Fatalf("timing = %+v, want the zero-weight fallback", timing)
	}
}

func TestBoundariesContiguous(t *testing.T) {
	a := newAllocator(1, 8, 8)
	first := mustLine(t, a, impl.LineSpec{LineID: "a", StartTicks: 100, EndTicks: 200, Weights: []int{1, 2, 1}})
	second := mustLine(t, a, impl.LineSpec{LineID: "b", StartTicks: 200, EndTicks: 205, Weights: []int{3}})
	for _, timing := range []impl.LineTiming{first, second} {
		if timing.Chars[0].StartTicks != timing.StartTicks {
			t.Fatalf("%s first slot %d, want line start %d", timing.LineID, timing.Chars[0].StartTicks, timing.StartTicks)
		}
		if timing.Chars[len(timing.Chars)-1].EndTicks != timing.EndTicks {
			t.Fatalf("%s last slot %d, want line end %d", timing.LineID, timing.Chars[len(timing.Chars)-1].EndTicks, timing.EndTicks)
		}
		for i := 1; i < len(timing.Chars); i++ {
			if timing.Chars[i-1].EndTicks != timing.Chars[i].StartTicks {
				t.Fatalf("%s slot %d starts at %d, previous ends at %d", timing.LineID, i, timing.Chars[i].StartTicks, timing.Chars[i-1].EndTicks)
			}
		}
	}
}

func TestFallbackLookups(t *testing.T) {
	a := newAllocator(1, 2, 8)
	timing := mustLine(t, a, impl.LineSpec{LineID: "fallback", StartTicks: 40, EndTicks: 50, Weights: []int{1, 1, 1}})
	stored, ok := a.LookupLine("fallback")
	if !ok || !timingEqual(stored, timing) {
		t.Fatalf("LookupLine = %+v/%v, want the registered fallback", stored, ok)
	}
	if _, err := a.BoundaryAt("fallback", 0); !errors.Is(err, impl.ErrFallbackTiming) {
		t.Fatalf("BoundaryAt on fallback error = %v, want ErrFallbackTiming", err)
	}
	if _, ok := a.CharAt("fallback", 45); ok {
		t.Fatal("CharAt reported a character on a fallback line")
	}
	if _, err := a.BoundaryAt("ghost", 0); !errors.Is(err, impl.ErrLineNotFound) {
		t.Fatalf("BoundaryAt on unknown line error = %v, want ErrLineNotFound", err)
	}
}

func TestRegisterSameLineIdempotent(t *testing.T) {
	a := newAllocator(1, 8, 8)
	spec := impl.LineSpec{LineID: "same", StartTicks: 0, EndTicks: 10, Weights: []int{1, 1, 1}}
	first := mustLine(t, a, spec)
	stats := a.Stats()
	second := mustLine(t, a, spec)
	if !timingEqual(first, second) {
		t.Fatalf("idempotent registration changed timing: %+v vs %+v", first, second)
	}
	if a.Stats() != stats || a.Generation() != 1 {
		t.Fatalf("idempotent registration changed stats: %+v", a.Stats())
	}
	conflict := spec
	conflict.Weights = []int{1, 2}
	if _, err := a.RegisterLine(conflict); !errors.Is(err, impl.ErrLineExists) {
		t.Fatalf("conflicting registration error = %v, want ErrLineExists", err)
	}
	if a.Generation() != 1 || a.Stats() != stats {
		t.Fatalf("conflicting registration changed state: %+v", a.Stats())
	}
}

func TestReplaceLinesAtomic(t *testing.T) {
	a := newAllocator(1, 8, 8)
	mustLine(t, a, impl.LineSpec{LineID: "a", StartTicks: 0, EndTicks: 10, Weights: []int{1, 1}})
	bad := []impl.LineSpec{
		{LineID: "b", StartTicks: 10, EndTicks: 20, Weights: []int{1, 1}},
		{LineID: "c", StartTicks: 30, EndTicks: 20, Weights: []int{1}},
	}
	if _, err := a.ReplaceLines(bad); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("replace with an invalid line error = %v, want ErrInvalidLine", err)
	}
	if a.Generation() != 1 {
		t.Fatalf("generation after failed replace = %d, want 1", a.Generation())
	}
	if _, ok := a.LookupLine("a"); !ok {
		t.Fatal("failed replace dropped the existing line")
	}
	if _, ok := a.LookupLine("b"); ok {
		t.Fatal("failed replace installed half of the new table")
	}
	good := []impl.LineSpec{
		{LineID: "b", StartTicks: 10, EndTicks: 20, Weights: []int{1, 1}},
		{LineID: "c", StartTicks: 30, EndTicks: 40, Weights: []int{2}},
	}
	gen, err := a.ReplaceLines(good)
	if err != nil {
		t.Fatalf("ReplaceLines failed: %v", err)
	}
	if gen != 2 || a.Generation() != 2 {
		t.Fatalf("generation after replace = %d/%d, want 2", gen, a.Generation())
	}
	if _, ok := a.LookupLine("a"); ok {
		t.Fatal("replacement kept the old line")
	}
	if _, ok := a.LookupLine("b"); !ok {
		t.Fatal("replacement missed line b")
	}
	if _, ok := a.LookupLine("c"); !ok {
		t.Fatal("replacement missed line c")
	}
}

func TestLineTableBudget(t *testing.T) {
	a := newAllocator(1, 8, 2)
	mustLine(t, a, impl.LineSpec{LineID: "l1", StartTicks: 0, EndTicks: 10, Weights: []int{1}})
	mustLine(t, a, impl.LineSpec{LineID: "l2", StartTicks: 10, EndTicks: 20, Weights: []int{1}})
	if _, err := a.RegisterLine(impl.LineSpec{LineID: "l3", StartTicks: 20, EndTicks: 30, Weights: []int{1}}); !errors.Is(err, impl.ErrLineTableFull) {
		t.Fatalf("over-budget line error = %v, want ErrLineTableFull", err)
	}
	if _, ok := a.LookupLine("l3"); ok {
		t.Fatal("over-budget line was registered")
	}
	if stats := a.Stats(); stats.Lines != 2 || stats.Generation != 2 {
		t.Fatalf("stats = %+v, want two lines at generation 2", stats)
	}
}

func TestSnapshotRestoreKeepsTiming(t *testing.T) {
	a := newAllocator(1, 3, 8)
	perChar := mustLine(t, a, impl.LineSpec{LineID: "per", StartTicks: 100, EndTicks: 110, Weights: []int{1, 1, 1}})
	fallback := mustLine(t, a, impl.LineSpec{LineID: "whole", StartTicks: 110, EndTicks: 120, Weights: []int{1, 1, 1, 1}})
	if !fallback.Fallback {
		t.Fatalf("second line = %+v, want the character-limit fallback", fallback)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAllocator(1, 3, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Generation() != 2 {
		t.Fatalf("restored generation = %d, want 2", restored.Generation())
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	got, ok := restored.LookupLine("per")
	if !ok || !timingEqual(got, perChar) {
		t.Fatalf("restored per-char timing = %+v/%v", got, ok)
	}
	boundary, err := restored.BoundaryAt("per", 1)
	if err != nil || boundary != 104 {
		t.Fatalf("restored BoundaryAt(per, 1) = %d/%v, want 104", boundary, err)
	}
	if whole, ok := restored.LookupLine("whole"); !ok || !whole.Fallback || whole.Reason != impl.ReasonCharLimit {
		t.Fatalf("restored fallback = %+v/%v", whole, ok)
	}
	replayed := mustLine(t, restored, impl.LineSpec{LineID: "per", StartTicks: 100, EndTicks: 110, Weights: []int{1, 1, 1}})
	if !timingEqual(replayed, perChar) {
		t.Fatalf("replayed line = %+v, want the sealed boundaries %+v", replayed, perChar)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("replay changed stats: %+v", restored.Stats())
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	a := newAllocator(1, 8, 8)
	mustLine(t, a, impl.LineSpec{LineID: "line", StartTicks: 0, EndTicks: 10, Weights: []int{1, 1}})
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if a.Generation() != 1 {
		t.Fatalf("generation after malformed restore = %d, want 1", a.Generation())
	}
	if _, ok := a.LookupLine("line"); !ok {
		t.Fatal("malformed restore dropped the line table")
	}
	if stats := a.Stats(); stats.Lines != 1 || stats.PerCharLines != 1 {
		t.Fatalf("stats after malformed restore = %+v", stats)
	}
}

func TestCharAtTicks(t *testing.T) {
	a := newAllocator(1, 8, 8)
	mustLine(t, a, impl.LineSpec{LineID: "line", StartTicks: 0, EndTicks: 10, Weights: []int{1, 1, 1}})
	cases := []struct {
		ticks int64
		want  int
		ok    bool
	}{
		{0, 0, true},
		{3, 0, true},
		{4, 1, true},
		{6, 1, true},
		{7, 2, true},
		{9, 2, true},
		{10, 0, false},
		{-1, 0, false},
	}
	for _, tc := range cases {
		got, ok := a.CharAt("line", tc.ticks)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("CharAt(%d) = %d/%v, want %d/%v", tc.ticks, got, ok, tc.want, tc.ok)
		}
	}
}
