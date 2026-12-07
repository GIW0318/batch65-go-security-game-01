package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch65-go-safety-vuln-04"
)

func newMultipartGuard(boundary string) *impl.MultipartBoundaryGuard {
	return impl.NewMultipartBoundaryGuard(impl.BoundaryConfig{
		Boundary:          boundary,
		MaxDepth:          3,
		MaxParts:          32,
		MaxHeadersPerPart: 8,
	})
}

func parseMultipartOK(t *testing.T, g *impl.MultipartBoundaryGuard, data []byte) ([]impl.Part, impl.ParseReport) {
	t.Helper()
	parts, report, err := g.Parse(data)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	return parts, report
}

func nestedMultipartMessage() []byte {
	return []byte("--B\r\n" +
		"Content-Type: multipart/mixed; boundary=INNER\r\n" +
		"\r\n" +
		"--INNER\r\n" +
		"X: 1\r\n" +
		"\r\n" +
		"inner-one\r\n" +
		"--INNER\r\n" +
		"X: 2\r\n" +
		"\r\n" +
		"inner-two\r\n" +
		"--INNER--\r\n" +
		"--B--\r\n")
}

func TestParseSplitsPartsAndReportsCounts(t *testing.T) {
	g := newMultipartGuard("B")
	parts, report := parseMultipartOK(t, g, []byte("preamble\r\n"+
		"--B\r\n"+
		"Content-Type: text/plain\r\n"+
		"Content-Length: 5\r\n"+
		"\r\n"+
		"hello\r\n"+
		"--B\r\n"+
		"Content-Type: text/html\r\n"+
		"\r\n"+
		"<b>x</b>\r\n"+
		"--B--\r\n"+
		"tail"))
	if len(parts) != 2 {
		t.Fatalf("parts = %d, want 2", len(parts))
	}
	if parts[0].Index != 1 || parts[1].Index != 2 {
		t.Fatalf("indices = %d/%d, want 1/2", parts[0].Index, parts[1].Index)
	}
	if string(parts[0].Body) != "hello" || string(parts[1].Body) != "<b>x</b>" {
		t.Fatalf("bodies = %q/%q, want hello and <b>x</b>", parts[0].Body, parts[1].Body)
	}
	if report.Parts != 2 || report.MaxDepth != 1 || report.BoundaryHits != 3 || report.Anomalies != 0 {
		t.Fatalf("report = %+v, want 2 parts, depth 1, 3 boundary hits and no anomalies", report)
	}
}

func TestHeaderLookupIsCaseInsensitive(t *testing.T) {
	g := newMultipartGuard("B")
	parts, _ := parseMultipartOK(t, g, []byte("--B\r\n"+
		"Content-Type: text/plain\r\n"+
		"\r\n"+
		"body\r\n"+
		"--B--\r\n"))
	if got := g.HeaderValue(parts[0], "CONTENT-TYPE"); got != "text/plain" {
		t.Fatalf("HeaderValue = %q, want text/plain", got)
	}
	values := g.HeaderValues(parts[0], "content-type")
	if len(values) != 1 || values[0] != "text/plain" {
		t.Fatalf("HeaderValues = %q, want one text/plain value", values)
	}
	if got := g.HeaderValue(parts[0], "x-absent"); got != "" {
		t.Fatalf("missing header = %q, want empty", got)
	}
	if body := g.PartBody(parts[0]); string(body) != "body" {
		t.Fatalf("PartBody = %q, want body", body)
	}
}

func TestDeclaredLengthMismatchUsesActual(t *testing.T) {
	g := newMultipartGuard("B")
	parts, _ := parseMultipartOK(t, g, []byte("--B\r\n"+
		"Content-Type: text/plain\r\n"+
		"Content-Length: 2\r\n"+
		"\r\n"+
		"hello\r\n"+
		"--B--\r\n"))
	part := parts[0]
	if part.DeclaredLen != 2 || part.ActualLen != 5 {
		t.Fatalf("declared/actual = %d/%d, want 2/5", part.DeclaredLen, part.ActualLen)
	}
	if !part.LengthMismatch {
		t.Fatal("LengthMismatch = false, want true")
	}
	if string(part.Body) != "hello" {
		t.Fatalf("body = %q, want the measured body", part.Body)
	}
	if len(g.PartAnomalies(part)) == 0 {
		t.Fatal("PartAnomalies is empty, want a length-mismatch mark")
	}
}

func TestDuplicateContentTypeKeepsFirst(t *testing.T) {
	g := newMultipartGuard("B")
	parts, _ := parseMultipartOK(t, g, []byte("--B\r\n"+
		"Content-Type: text/plain\r\n"+
		"Content-Type: text/html\r\n"+
		"\r\n"+
		"body\r\n"+
		"--B--\r\n"))
	part := parts[0]
	if got := g.HeaderValue(part, "content-type"); got != "text/plain" {
		t.Fatalf("first content type = %q, want text/plain", got)
	}
	values := g.HeaderValues(part, "content-type")
	if len(values) != 2 || values[0] != "text/plain" || values[1] != "text/html" {
		t.Fatalf("content type values = %q, want both declarations in order", values)
	}
	if !part.DuplicateType {
		t.Fatal("DuplicateType = false, want true")
	}
	if len(g.PartAnomalies(part)) == 0 {
		t.Fatal("PartAnomalies is empty, want a duplicate declaration mark")
	}
}

func TestFoldedHeadersUnfoldWithSingleSpace(t *testing.T) {
	g := newMultipartGuard("B")
	parts, _ := parseMultipartOK(t, g, []byte("--B\r\n"+
		"X-Note: first\r\n"+
		" second\r\n"+
		"\tthird\r\n"+
		"\r\n"+
		"body\r\n"+
		"--B--\r\n"))
	if got := g.HeaderValue(parts[0], "x-note"); got != "first second third" {
		t.Fatalf("unfolded header = %q, want %q", got, "first second third")
	}
}

func TestPrefixOnlyDelimiterStaysInBody(t *testing.T) {
	g := newMultipartGuard("B")
	parts, report := parseMultipartOK(t, g, []byte("--B\r\n"+
		"Content-Type: text/plain\r\n"+
		"\r\n"+
		"line1\r\n"+
		"--BOGUS\r\n"+
		"line2\r\n"+
		"--B--\r\n"))
	if len(parts) != 1 {
		t.Fatalf("parts = %d, want 1", len(parts))
	}
	if string(parts[0].Body) != "line1\r\n--BOGUS\r\nline2" {
		t.Fatalf("body = %q, want the lookalike line kept in the body", parts[0].Body)
	}
	if report.BoundaryHits != 2 {
		t.Fatalf("boundary hits = %d, want 2", report.BoundaryHits)
	}
}

func TestMessageMayStartWithDelimiter(t *testing.T) {
	g := newMultipartGuard("B")
	parts, _ := parseMultipartOK(t, g, []byte("--B\r\n"+
		"H: v\r\n"+
		"\r\n"+
		"body\r\n"+
		"--B--"))
	if len(parts) != 1 {
		t.Fatalf("parts = %d, want 1", len(parts))
	}
	if parts[0].Index != 1 || string(parts[0].Body) != "body" {
		t.Fatalf("part = %+v, want index 1 with body %q", parts[0], "body")
	}
}

func TestEpilogueCapturedAfterCloseDelimiter(t *testing.T) {
	g := newMultipartGuard("B")
	parts, _ := parseMultipartOK(t, g, []byte("--B\r\n"+
		"H: v\r\n"+
		"\r\n"+
		"body\r\n"+
		"--B--\r\n"+
		"tail"))
	if len(parts) != 1 {
		t.Fatalf("parts = %d, want 1", len(parts))
	}
	if got := string(g.Epilogue()); got != "tail" {
		t.Fatalf("epilogue = %q, want tail", got)
	}
	if size := g.Stats().EpilogueLen; size != 4 {
		t.Fatalf("epilogue length = %d, want 4", size)
	}
}

func TestNestedPartsParsedWithDepth(t *testing.T) {
	g := newMultipartGuard("B")
	parts, report := parseMultipartOK(t, g, nestedMultipartMessage())
	if len(parts) != 1 {
		t.Fatalf("top level parts = %d, want 1", len(parts))
	}
	children := parts[0].Children
	if len(children) != 2 {
		t.Fatalf("children = %d, want 2", len(children))
	}
	if children[0].Index != 2 || children[1].Index != 3 {
		t.Fatalf("child indices = %d/%d, want 2/3", children[0].Index, children[1].Index)
	}
	if children[0].Depth != 2 || children[1].Depth != 2 {
		t.Fatalf("child depths = %d/%d, want 2/2", children[0].Depth, children[1].Depth)
	}
	if string(children[0].Body) != "inner-one" || string(children[1].Body) != "inner-two" {
		t.Fatalf("child bodies = %q/%q, want inner-one and inner-two", children[0].Body, children[1].Body)
	}
	if report.Parts != 3 || report.MaxDepth != 2 {
		t.Fatalf("report = %+v, want 3 parts and max depth 2", report)
	}
}

func TestDepthLimitRejectsWholeMessage(t *testing.T) {
	g := impl.NewMultipartBoundaryGuard(impl.BoundaryConfig{
		Boundary:          "B",
		MaxDepth:          1,
		MaxParts:          32,
		MaxHeadersPerPart: 8,
	})
	parts, report, err := g.Parse(nestedMultipartMessage())
	if !errors.Is(err, impl.ErrDepthLimit) {
		t.Fatalf("nested parse error = %v, want ErrDepthLimit", err)
	}
	if parts != nil {
		t.Fatalf("parts = %v, want nil", parts)
	}
	if report != (impl.ParseReport{}) {
		t.Fatalf("report = %+v, want the zero report", report)
	}
}

func TestHeaderLimitRejectsWholeMessage(t *testing.T) {
	g := impl.NewMultipartBoundaryGuard(impl.BoundaryConfig{
		Boundary:          "B",
		MaxDepth:          3,
		MaxParts:          32,
		MaxHeadersPerPart: 2,
	})
	parts, _, err := g.Parse([]byte("--B\r\n" +
		"A: 1\r\n" +
		"B: 2\r\n" +
		"C: 3\r\n" +
		"\r\n" +
		"body\r\n" +
		"--B--\r\n"))
	if !errors.Is(err, impl.ErrHeaderLimit) {
		t.Fatalf("parse error = %v, want ErrHeaderLimit", err)
	}
	if parts != nil {
		t.Fatalf("parts = %v, want nil", parts)
	}
}

func TestPartLimitRejectsWholeMessage(t *testing.T) {
	g := impl.NewMultipartBoundaryGuard(impl.BoundaryConfig{
		Boundary:          "B",
		MaxDepth:          3,
		MaxParts:          2,
		MaxHeadersPerPart: 8,
	})
	parts, _, err := g.Parse([]byte("--B\r\n" +
		"X: 1\r\n" +
		"\r\n" +
		"one\r\n" +
		"--B\r\n" +
		"X: 2\r\n" +
		"\r\n" +
		"two\r\n" +
		"--B\r\n" +
		"X: 3\r\n" +
		"\r\n" +
		"three\r\n" +
		"--B--\r\n"))
	if !errors.Is(err, impl.ErrPartLimit) {
		t.Fatalf("parse error = %v, want ErrPartLimit", err)
	}
	if parts != nil {
		t.Fatalf("parts = %v, want nil", parts)
	}
}

func TestSetBoundaryValidation(t *testing.T) {
	g := newMultipartGuard("B")
	if g.Config().Boundary != "B" {
		t.Fatalf("boundary = %q, want B", g.Config().Boundary)
	}
	if err := g.SetBoundary(""); !errors.Is(err, impl.ErrBadBoundary) {
		t.Fatalf("empty boundary error = %v, want ErrBadBoundary", err)
	}
	if err := g.SetBoundary("bad\r\nline"); !errors.Is(err, impl.ErrBadBoundary) {
		t.Fatalf("boundary with line break error = %v, want ErrBadBoundary", err)
	}
	if err := g.SetBoundary(strings.Repeat("a", 71)); !errors.Is(err, impl.ErrBadBoundary) {
		t.Fatalf("over long boundary error = %v, want ErrBadBoundary", err)
	}
	if g.Config().Boundary != "B" {
		t.Fatalf("boundary changed after rejected input: %q", g.Config().Boundary)
	}
	if err := g.SetBoundary("NEXT"); err != nil {
		t.Fatalf("valid boundary rejected: %v", err)
	}
	if g.Config().Boundary != "NEXT" {
		t.Fatalf("boundary = %q, want NEXT", g.Config().Boundary)
	}
}

func TestEmptyMessageRejected(t *testing.T) {
	g := newMultipartGuard("B")
	parts, report, err := g.Parse(nil)
	if !errors.Is(err, impl.ErrInvalidMessage) {
		t.Fatalf("nil message error = %v, want ErrInvalidMessage", err)
	}
	if parts != nil {
		t.Fatalf("parts = %v, want nil", parts)
	}
	if report != (impl.ParseReport{}) {
		t.Fatalf("report = %+v, want the zero report", report)
	}
	if _, _, err := g.Parse([]byte{}); !errors.Is(err, impl.ErrInvalidMessage) {
		t.Fatalf("empty message error = %v, want ErrInvalidMessage", err)
	}
}

func TestRepeatedParseIsDeterministicAndResetClearsReport(t *testing.T) {
	g := newMultipartGuard("B")
	data := nestedMultipartMessage()
	firstParts, firstReport := parseMultipartOK(t, g, data)
	secondParts, secondReport := parseMultipartOK(t, g, data)
	if firstReport != secondReport {
		t.Fatalf("reports differ: %+v vs %+v", firstReport, secondReport)
	}
	if len(firstParts) != len(secondParts) {
		t.Fatalf("part counts differ: %d vs %d", len(firstParts), len(secondParts))
	}
	for i := range firstParts {
		if firstParts[i].Index != secondParts[i].Index || string(firstParts[i].Body) != string(secondParts[i].Body) {
			t.Fatalf("part %d differs between runs", i)
		}
		if len(firstParts[i].Children) != len(secondParts[i].Children) {
			t.Fatalf("part %d child count differs between runs", i)
		}
	}
	if err := g.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if g.Stats() != (impl.ParseReport{}) {
		t.Fatalf("stats after Reset = %+v, want the zero report", g.Stats())
	}
	if len(g.Epilogue()) != 0 {
		t.Fatalf("epilogue after Reset = %q, want empty", g.Epilogue())
	}
	if g.Config().Boundary != "B" {
		t.Fatalf("Reset cleared the boundary: %q", g.Config().Boundary)
	}
}
