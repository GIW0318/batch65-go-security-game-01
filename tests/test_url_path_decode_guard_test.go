package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch65-go-safety-vuln-07"
)

func newDecodeGuard() *impl.UrlPathDecodeGuard {
	return impl.NewUrlPathDecodeGuard(impl.DecodeConfig{
		Root:          "/srv/www",
		MaxSegments:   8,
		MaxSegmentLen: 16,
		MaxPasses:     2,
	})
}

func decodeOK(t *testing.T, g *impl.UrlPathDecodeGuard, raw string) impl.DecodeResult {
	t.Helper()
	result, err := g.Decode(raw)
	if err != nil {
		t.Fatalf("Decode(%q) failed: %v", raw, err)
	}
	return result
}

func equalSegments(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestDecodeBasicPath(t *testing.T) {
	g := newDecodeGuard()
	if g.Config().Root != "/srv/www" || g.Config().MaxPasses != 2 {
		t.Fatalf("config = %+v, want root /srv/www and two passes", g.Config())
	}
	result := decodeOK(t, g, "/srv/www/a/b.png")
	want := []string{"srv", "www", "a", "b.png"}
	if !equalSegments(result.Segments, want) {
		t.Fatalf("segments = %q, want %q", result.Segments, want)
	}
	if result.Joined != "/srv/www/a/b.png" {
		t.Fatalf("joined = %q, want /srv/www/a/b.png", result.Joined)
	}
	if result.Passes != 1 || result.Folded != 0 {
		t.Fatalf("passes/folded = %d/%d, want 1/0", result.Passes, result.Folded)
	}
}

func TestPercentDecodeUTF8(t *testing.T) {
	g := newDecodeGuard()
	result := decodeOK(t, g, "/srv/www/%E4%B8%AD.txt")
	if len(result.Segments) != 3 {
		t.Fatalf("segments = %q, want three segments", result.Segments)
	}
	if result.Segments[2] != "中.txt" {
		t.Fatalf("decoded segment = %q, want 中.txt", result.Segments[2])
	}
	if result.Joined != "/srv/www/中.txt" {
		t.Fatalf("joined = %q, want /srv/www/中.txt", result.Joined)
	}
}

func TestPlusIsLiteral(t *testing.T) {
	g := newDecodeGuard()
	result := decodeOK(t, g, "/srv/www/a+b")
	if result.Segments[2] != "a+b" {
		t.Fatalf("decoded segment = %q, want the plus sign kept literally", result.Segments[2])
	}
}

func TestInvalidEscapeRejected(t *testing.T) {
	g := newDecodeGuard()
	for _, raw := range []string{"/srv/www/a%2", "/srv/www/a%zz", "/srv/www/a%"} {
		if _, err := g.Decode(raw); !errors.Is(err, impl.ErrBadEscape) {
			t.Fatalf("Decode(%q) error = %v, want ErrBadEscape", raw, err)
		}
	}
	if _, err := g.Decode("srv/www/a"); !errors.Is(err, impl.ErrBadPath) {
		t.Fatalf("relative path error = %v, want ErrBadPath", err)
	}
}

func TestDotSegmentFolded(t *testing.T) {
	g := newDecodeGuard()
	result := decodeOK(t, g, "/srv/www/./a")
	if result.Joined != "/srv/www/a" {
		t.Fatalf("joined = %q, want /srv/www/a", result.Joined)
	}
	if result.Folded != 1 {
		t.Fatalf("folded = %d, want 1", result.Folded)
	}
	if len(result.Segments) != 3 {
		t.Fatalf("segments = %q, want three segments", result.Segments)
	}
}

func TestDotDotSegmentFolded(t *testing.T) {
	g := newDecodeGuard()
	result := decodeOK(t, g, "/srv/www/a/../b")
	want := []string{"srv", "www", "b"}
	if !equalSegments(result.Segments, want) {
		t.Fatalf("segments = %q, want %q", result.Segments, want)
	}
	if result.Joined != "/srv/www/b" || result.Folded != 1 {
		t.Fatalf("joined/folded = %q/%d, want /srv/www/b and 1", result.Joined, result.Folded)
	}
}

func TestEscapeAboveRootRejected(t *testing.T) {
	g := newDecodeGuard()
	if _, err := g.Decode("/../srv/www"); !errors.Is(err, impl.ErrPathEscape) {
		t.Fatalf("leading dot-dot error = %v, want ErrPathEscape", err)
	}
}

func TestPathOutsideRootRejected(t *testing.T) {
	g := newDecodeGuard()
	if _, err := g.Decode("/srv/www/../etc/passwd"); !errors.Is(err, impl.ErrPathEscape) {
		t.Fatalf("escaping path error = %v, want ErrPathEscape", err)
	}
}

func TestDecodeTwiceUsesSecondPass(t *testing.T) {
	g := newDecodeGuard()
	once := decodeOK(t, g, "/srv/www/a%2520b")
	if once.Segments[2] != "a%20b" || once.Passes != 1 {
		t.Fatalf("single pass = %q at pass %d, want a%%20b at pass 1", once.Segments[2], once.Passes)
	}
	twice, err := g.DecodeTwice("/srv/www/a%2520b")
	if err != nil {
		t.Fatalf("DecodeTwice failed: %v", err)
	}
	if twice.Segments[2] != "a b" || twice.Passes != 2 {
		t.Fatalf("second pass = %q at pass %d, want a b at pass 2", twice.Segments[2], twice.Passes)
	}
}

func TestSinglePassKeepsDoubleEncodedDots(t *testing.T) {
	g := newDecodeGuard()
	result := decodeOK(t, g, "/srv/www/%252e%252e")
	if result.Segments[2] != "%2e%2e" {
		t.Fatalf("segment = %q, want the once decoded literal", result.Segments[2])
	}
	if result.Folded != 0 {
		t.Fatalf("folded = %d, want 0", result.Folded)
	}
	if result.Joined != "/srv/www/%2e%2e" {
		t.Fatalf("joined = %q, want /srv/www/%%2e%%2e", result.Joined)
	}
}

func TestSegmentCountLimit(t *testing.T) {
	g := newDecodeGuard()
	if _, err := g.Decode("/srv/www/a/b/c/d/e/f/g"); !errors.Is(err, impl.ErrSegmentLimit) {
		t.Fatalf("over long path error = %v, want ErrSegmentLimit", err)
	}
}

func TestSegmentLengthLimit(t *testing.T) {
	g := newDecodeGuard()
	raw := "/srv/www/" + strings.Repeat("x", 17)
	if _, err := g.Decode(raw); !errors.Is(err, impl.ErrSegmentLimit) {
		t.Fatalf("over long segment error = %v, want ErrSegmentLimit", err)
	}
}

func TestPassLimit(t *testing.T) {
	g := newDecodeGuard()
	if _, err := g.DecodeWithPasses("/srv/www/a", 3); !errors.Is(err, impl.ErrPassLimit) {
		t.Fatalf("third pass error = %v, want ErrPassLimit", err)
	}
	if _, err := g.DecodeWithPasses("/srv/www/a", 0); !errors.Is(err, impl.ErrPassLimit) {
		t.Fatalf("zero pass error = %v, want ErrPassLimit", err)
	}
	result, err := g.DecodeTwice("/srv/www/a")
	if err != nil {
		t.Fatalf("DecodeTwice failed: %v", err)
	}
	if result.Passes != 2 {
		t.Fatalf("passes = %d, want 2", result.Passes)
	}
}

func TestFoldHelperAndIsUnderRoot(t *testing.T) {
	g := newDecodeGuard()
	folded, err := g.Fold([]string{"a", "b", "..", "c"})
	if err != nil {
		t.Fatalf("Fold failed: %v", err)
	}
	if !equalSegments(folded, []string{"a", "c"}) {
		t.Fatalf("folded = %q, want [a c]", folded)
	}
	if _, err := g.Fold([]string{".."}); !errors.Is(err, impl.ErrPathEscape) {
		t.Fatalf("leading dot-dot fold error = %v, want ErrPathEscape", err)
	}
	dotted, err := g.Fold([]string{".", "x", "."})
	if err != nil || !equalSegments(dotted, []string{"x"}) {
		t.Fatalf("dot fold = %q/%v, want [x]/nil", dotted, err)
	}
	if !g.IsDotSegment(".") || !g.IsDotSegment("..") || g.IsDotSegment("%2e") {
		t.Fatal("IsDotSegment does not classify exactly one-dot and two-dot segments")
	}
	if !g.IsUnderRoot("/srv/www/x") || !g.IsUnderRoot("/srv/www") {
		t.Fatal("IsUnderRoot rejected a path below or at the root")
	}
	if g.IsUnderRoot("/srv/wwwx") || g.IsUnderRoot("/srv") {
		t.Fatal("IsUnderRoot accepted a path outside the root")
	}
}

func TestDeterministicAndStats(t *testing.T) {
	g := newDecodeGuard()
	first := decodeOK(t, g, "/srv/www/a/./b")
	second := decodeOK(t, g, "/srv/www/a/./b")
	if first.Joined != second.Joined || !equalSegments(first.Segments, second.Segments) {
		t.Fatalf("decodes differ: %+v vs %+v", first, second)
	}
	if first.Passes != second.Passes || first.Folded != second.Folded {
		t.Fatalf("pass or fold counts differ: %+v vs %+v", first, second)
	}
	if _, err := g.Decode("/srv/www/%zz"); !errors.Is(err, impl.ErrBadEscape) {
		t.Fatalf("bad escape error = %v, want ErrBadEscape", err)
	}
	if _, err := g.Decode("/srv/www/../../../etc"); !errors.Is(err, impl.ErrPathEscape) {
		t.Fatalf("escape error = %v, want ErrPathEscape", err)
	}
	stats := g.Stats()
	if stats.Decodes != 2 || stats.Rejects != 2 || stats.Escapes != 1 {
		t.Fatalf("stats = %+v, want 2 decodes, 2 rejects and 1 escape", stats)
	}
	if err := g.ResetStats(); err != nil {
		t.Fatalf("ResetStats failed: %v", err)
	}
	if g.Stats() != (impl.DecodeStats{}) {
		t.Fatalf("stats after reset = %+v, want zero", g.Stats())
	}
}
