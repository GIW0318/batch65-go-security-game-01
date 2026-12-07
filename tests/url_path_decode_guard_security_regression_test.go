package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-safety-vuln-07"
)

func secRegressionGuard() *impl.UrlPathDecodeGuard {
	return impl.NewUrlPathDecodeGuard(impl.DecodeConfig{
		Root:          "/srv/www",
		MaxSegments:   8,
		MaxSegmentLen: 16,
		MaxPasses:     2,
	})
}

// Encoded separators (and NUL) produced by decoding a segment must be
// classified as ErrEncodedSeparator and rejected as a whole path.
func TestSecurityEncodedSeparatorClassification(t *testing.T) {
	g := secRegressionGuard()
	for _, raw := range []string{
		"/srv/www/a%2Fb",
		"/srv/www/a%2fb",
		"/srv/www/%2Fetc/passwd",
		"/srv/www/a%00b",
	} {
		if _, err := g.Decode(raw); !errors.Is(err, impl.ErrEncodedSeparator) {
			t.Fatalf("Decode(%q) error = %v, want ErrEncodedSeparator", raw, err)
		}
	}
	// The second pass must re-run the separator check after a double decode.
	if _, err := g.DecodeTwice("/srv/www/a%252Fb"); !errors.Is(err, impl.ErrEncodedSeparator) {
		t.Fatalf("DecodeTwice(%q) error = %v, want ErrEncodedSeparator", "/srv/www/a%252Fb", err)
	}
}

// SetRoot validates absoluteness/non-emptiness and keeps the old root on
// failure; a successful replacement drives the root membership check.
func TestSecuritySetRootValidationKeepsRoot(t *testing.T) {
	g := secRegressionGuard()
	if err := g.SetRoot(""); !errors.Is(err, impl.ErrBadRoot) {
		t.Fatalf("SetRoot(\"\") error = %v, want ErrBadRoot", err)
	}
	if err := g.SetRoot("relative/root"); !errors.Is(err, impl.ErrBadRoot) {
		t.Fatalf("SetRoot(relative) error = %v, want ErrBadRoot", err)
	}
	if g.Root() != "/srv/www" {
		t.Fatalf("root changed after invalid SetRoot: %q", g.Root())
	}
	if err := g.SetRoot("/etc/creds"); err != nil {
		t.Fatalf("SetRoot(/etc/creds) failed: %v", err)
	}
	if g.Root() != "/etc/creds" {
		t.Fatalf("Root = %q, want /etc/creds", g.Root())
	}
	if _, err := g.Decode("/etc/creds/keys.txt"); err != nil {
		t.Fatalf("path under the new root rejected: %v", err)
	}
	if _, err := g.Decode("/srv/www/keys.txt"); !errors.Is(err, impl.ErrPathEscape) {
		t.Fatalf("path under the old root after SetRoot error = %v, want ErrPathEscape", err)
	}
}

// A second decode pass turns double-encoded dot segments into real dot
// segments; folding then pops the root prefix and root ownership fails.
func TestSecuritySecondPassRechecksFoldAndRoot(t *testing.T) {
	g := secRegressionGuard()
	if _, err := g.DecodeTwice("/srv/www/%252e%252e"); !errors.Is(err, impl.ErrPathEscape) {
		t.Fatalf("DecodeTwice double-encoded dotdot error = %v, want ErrPathEscape", err)
	}
	r, err := g.Decode("/srv/www/%252e%252e")
	if err != nil {
		t.Fatalf("single pass should accept the literal once-decoded segment: %v", err)
	}
	if r.Segments[2] != "%2e%2e" || r.Folded != 0 {
		t.Fatalf("single pass result = %+v, want literal %%2e%%2e with zero folds", r)
	}
}

// Stats count successes, all rejects, root escapes (subset of rejects) and
// explicit second passes; reset only clears counters.
func TestSecurityStatsSecondPassAndReset(t *testing.T) {
	g := secRegressionGuard()
	if _, err := g.DecodeTwice("/srv/www/a%2520b"); err != nil {
		t.Fatalf("DecodeTwice failed: %v", err)
	}
	if _, err := g.Decode("/srv/www/%zz"); !errors.Is(err, impl.ErrBadEscape) {
		t.Fatalf("bad escape error = %v", err)
	}
	if _, err := g.Decode("/srv/www/../etc/passwd"); !errors.Is(err, impl.ErrPathEscape) {
		t.Fatalf("root escape error = %v", err)
	}
	want := impl.DecodeStats{Decodes: 1, Rejects: 2, Escapes: 1, SecondPasses: 1}
	if got := g.Stats(); got != want {
		t.Fatalf("stats = %+v, want %+v", got, want)
	}
	if err := g.ResetStats(); err != nil {
		t.Fatalf("ResetStats failed: %v", err)
	}
	if g.Stats() != (impl.DecodeStats{}) {
		t.Fatalf("stats after reset = %+v, want zero", g.Stats())
	}
	if g.Root() != "/srv/www" || g.Config().MaxPasses != 2 {
		t.Fatalf("ResetStats changed root/config: root=%q cfg=%+v", g.Root(), g.Config())
	}
}

// Fold is a pure stack fold and must not modify the caller's slice.
func TestSecurityFoldDoesNotMutateInput(t *testing.T) {
	g := secRegressionGuard()
	input := []string{"a", ".", "b", "..", "c"}
	got, err := g.Fold(input)
	if err != nil {
		t.Fatalf("Fold failed: %v", err)
	}
	want := []string{"a", "c"}
	if len(got) != len(want) {
		t.Fatalf("Fold = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Fold = %q, want %q", got, want)
		}
	}
	wantInput := []string{"a", ".", "b", "..", "c"}
	for i := range wantInput {
		if input[i] != wantInput[i] {
			t.Fatalf("Fold mutated input to %q", input)
		}
	}
}
