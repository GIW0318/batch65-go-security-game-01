package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-13"
)

func newJosePolicy(max int) *impl.JoseCriticalPolicy {
	return impl.NewJoseCriticalPolicy(impl.JoseConfig{MaxHeaderBytes: max})
}

func mustImplemented(t *testing.T, p *impl.JoseCriticalPolicy, exts ...string) {
	t.Helper()
	if err := p.SetImplemented(exts); err != nil {
		t.Fatalf("SetImplemented(%v) failed: %v", exts, err)
	}
}

func mustHeader(t *testing.T, p *impl.JoseCriticalPolicy, raw string) impl.ProtectedHeader {
	t.Helper()
	h, err := p.ParseHeader([]byte(raw))
	if err != nil {
		t.Fatalf("ParseHeader(%q) failed: %v", raw, err)
	}
	return h
}

func TestParseHeaderRejectsNonObject(t *testing.T) {
	p := newJosePolicy(0)
	for _, raw := range []string{"", "[]", `"value"`, "null", "{", "{} trailing"} {
		if _, err := p.ParseHeader([]byte(raw)); !errors.Is(err, impl.ErrBadHeader) {
			t.Fatalf("ParseHeader(%q) error = %v, want ErrBadHeader", raw, err)
		}
	}
}

func TestParseHeaderRejectsDuplicateParams(t *testing.T) {
	p := newJosePolicy(0)
	if _, err := p.ParseHeader([]byte(`{"alg":"EdDSA","alg":"none"}`)); !errors.Is(err, impl.ErrDuplicateParam) {
		t.Fatalf("duplicate alg error = %v, want ErrDuplicateParam", err)
	}
	if _, err := p.ParseHeader([]byte(`{"crit":["exp"],"crit":["exp"],"exp":1}`)); !errors.Is(err, impl.ErrDuplicateParam) {
		t.Fatalf("duplicate crit error = %v, want ErrDuplicateParam", err)
	}
}

func TestParseHeaderExtractsCriticalList(t *testing.T) {
	p := newJosePolicy(0)
	raw := `{"alg":"EdDSA","crit":["exp","iat"],"exp":"2026-01-01T00:00:00Z","iat":2}`
	h := mustHeader(t, p, raw)
	if len(h.Params) != 4 {
		t.Fatalf("params = %d, want 4", len(h.Params))
	}
	if !reflect.DeepEqual(h.Critical, []string{"exp", "iat"}) {
		t.Fatalf("critical = %v, want [exp iat]", h.Critical)
	}
	if string(h.Raw) != raw {
		t.Fatalf("raw = %q, want %q", string(h.Raw), raw)
	}
	if _, ok := h.Params["crit"]; !ok {
		t.Fatal("parsed params lost the crit entry")
	}
	if stats := p.Stats(); stats.Parsed != 1 {
		t.Fatalf("parsed = %d, want 1", stats.Parsed)
	}
}

func TestParseHeaderRejectsBadCritical(t *testing.T) {
	p := newJosePolicy(0)
	for _, raw := range []string{
		`{"crit":"exp"}`,
		`{"crit":[1,2]}`,
		`{"crit":["exp","exp"]}`,
		`{"crit":[""]}`,
	} {
		if _, err := p.ParseHeader([]byte(raw)); !errors.Is(err, impl.ErrBadCritical) {
			t.Fatalf("ParseHeader(%q) error = %v, want ErrBadCritical", raw, err)
		}
	}
}

func TestHeaderBudget(t *testing.T) {
	p := newJosePolicy(32)
	if p.Config().MaxHeaderBytes != 32 {
		t.Fatalf("config = %+v, want budget 32", p.Config())
	}
	if _, err := p.ParseHeader([]byte(`{"a":"b"}`)); err != nil {
		t.Fatalf("small header rejected: %v", err)
	}
	long := []byte(`{"padding":"0123456789012345678901234567890123456789"}`)
	if _, err := p.ParseHeader(long); !errors.Is(err, impl.ErrHeaderBudget) {
		t.Fatalf("long header error = %v, want ErrHeaderBudget", err)
	}
}

func TestEvaluateAcceptsImplementedCriticalAndIgnoresUnknown(t *testing.T) {
	p := newJosePolicy(0)
	mustImplemented(t, p, "exp")
	h := mustHeader(t, p, `{"crit":["exp"],"exp":"1","foo":"bar","x5u":"https://example/x"}`)
	decision, err := p.Evaluate(h)
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !decision.Accepted {
		t.Fatalf("decision = %+v, want accepted", decision)
	}
	if !reflect.DeepEqual(decision.Critical, []string{"exp"}) {
		t.Fatalf("critical = %v, want [exp]", decision.Critical)
	}
	if !reflect.DeepEqual(decision.Ignored, []string{"foo", "x5u"}) {
		t.Fatalf("ignored = %v, want [foo x5u]", decision.Ignored)
	}
	if stats := p.Stats(); stats.Pending != 1 {
		t.Fatalf("pending = %d, want 1", stats.Pending)
	}
}

func TestConfirmRequiresPriorEvaluateAndAllApplied(t *testing.T) {
	p := newJosePolicy(0)
	mustImplemented(t, p, "exp", "iat")
	h := mustHeader(t, p, `{"crit":["exp","iat"],"exp":"1","iat":2}`)
	if err := p.ConfirmApplied(h, []string{"exp", "iat"}); !errors.Is(err, impl.ErrCriticalUnused) {
		t.Fatalf("confirmation before evaluation error = %v, want ErrCriticalUnused", err)
	}
	if _, err := p.Evaluate(h); err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if err := p.ConfirmApplied(h, []string{"exp"}); !errors.Is(err, impl.ErrCriticalUnused) {
		t.Fatalf("partial application error = %v, want ErrCriticalUnused", err)
	}
	if err := p.ConfirmApplied(h, []string{"exp", "iat"}); !errors.Is(err, impl.ErrCriticalUnused) {
		t.Fatalf("confirmation after failed application error = %v, want ErrCriticalUnused", err)
	}
	if stats := p.Stats(); stats.Unused == 0 || stats.Accepted != 0 {
		t.Fatalf("stats = %+v, want unused rejections and no accepted headers", stats)
	}
}

func TestValidateFullPath(t *testing.T) {
	p := newJosePolicy(0)
	mustImplemented(t, p, "exp")
	decision, err := p.Validate([]byte(`{"crit":["exp"],"exp":"1"}`), []string{"exp"})
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if !decision.Accepted || !reflect.DeepEqual(decision.Critical, []string{"exp"}) {
		t.Fatalf("decision = %+v, want an accepted exp header", decision)
	}
	stats := p.Stats()
	if stats.Parsed != 1 || stats.Accepted != 1 || stats.Rejected != 0 || stats.Unused != 0 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want one parsed and one accepted header", stats)
	}
}

func TestB64FalseMustBeCritical(t *testing.T) {
	p := newJosePolicy(0)
	mustImplemented(t, p, "b64")
	decision, err := p.Validate([]byte(`{"b64":false,"crit":["b64"]}`), []string{"b64"})
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if !decision.Accepted || !reflect.DeepEqual(decision.Critical, []string{"b64"}) {
		t.Fatalf("decision = %+v, want an accepted unencoded payload", decision)
	}
}

func TestB64TrueIsIgnoredWhenNotCritical(t *testing.T) {
	p := newJosePolicy(0)
	decision, err := p.Validate([]byte(`{"b64":true,"foo":"x"}`), nil)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if !decision.Accepted {
		t.Fatalf("decision = %+v, want accepted", decision)
	}
	if !reflect.DeepEqual(decision.Ignored, []string{"b64", "foo"}) {
		t.Fatalf("ignored = %v, want [b64 foo]", decision.Ignored)
	}
}

func TestSetImplementedValidation(t *testing.T) {
	p := newJosePolicy(0)
	if err := p.SetImplemented([]string{"exp", " "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank extension error = %v, want ErrInvalidRequest", err)
	}
	if err := p.SetImplemented([]string{"exp", "exp"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate extension error = %v, want ErrInvalidRequest", err)
	}
	mustImplemented(t, p, "iat", "exp")
	if got := p.Implemented(); !reflect.DeepEqual(got, []string{"exp", "iat"}) {
		t.Fatalf("implemented = %v, want [exp iat]", got)
	}
	if err := p.SetImplemented(nil); err != nil {
		t.Fatalf("clearing implemented set failed: %v", err)
	}
	if got := p.Implemented(); len(got) != 0 {
		t.Fatalf("implemented after clear = %v, want empty", got)
	}
}

func TestSnapshotRestorePreservesPolicy(t *testing.T) {
	p := newJosePolicy(64)
	mustImplemented(t, p, "exp")
	mustHeader(t, p, `{"crit":["exp"],"exp":"1"}`)
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newJosePolicy(64)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != p.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), p.Config())
	}
	if !reflect.DeepEqual(restored.Implemented(), []string{"exp"}) {
		t.Fatalf("restored implemented = %v, want [exp]", restored.Implemented())
	}
	if restored.Stats() != p.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), p.Stats())
	}
	if _, err := restored.Validate([]byte(`{"crit":["exp"],"exp":"2"}`), []string{"exp"}); err != nil {
		t.Fatalf("Validate after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	p := newJosePolicy(0)
	mustImplemented(t, p, "exp")
	if err := p.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := p.Implemented(); !reflect.DeepEqual(got, []string{"exp"}) {
		t.Fatalf("implemented after bad restore = %v, want [exp]", got)
	}
}

func TestStatsAfterValidate(t *testing.T) {
	p := newJosePolicy(0)
	mustImplemented(t, p, "exp")
	if _, err := p.Validate([]byte(`{"crit":["exp"],"exp":"1"}`), []string{"exp"}); err != nil {
		t.Fatalf("valid header rejected: %v", err)
	}
	stats := p.Stats()
	if stats.Parsed != 1 || stats.Accepted != 1 || stats.Rejected != 0 || stats.Unused != 0 {
		t.Fatalf("stats after success = %+v, want one parsed and one accepted", stats)
	}
	if _, err := p.Validate([]byte(`{"alg":"a","alg":"b"}`), nil); !errors.Is(err, impl.ErrDuplicateParam) {
		t.Fatalf("duplicate header error = %v, want ErrDuplicateParam", err)
	}
	if _, err := p.Validate([]byte(`{"crit":["exp"],"exp":"1"}`), nil); !errors.Is(err, impl.ErrCriticalUnused) {
		t.Fatalf("unapplied critical error = %v, want ErrCriticalUnused", err)
	}
	stats = p.Stats()
	if stats.Parsed != 2 || stats.Accepted != 1 || stats.Rejected != 2 || stats.Unused != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want two parses, one accept, two rejects and one unused", stats)
	}
}

func TestConcurrentValidateKeepsMarksSeparate(t *testing.T) {
	p := newJosePolicy(0)
	mustImplemented(t, p, "exp")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			raw := fmt.Sprintf(`{"crit":["exp"],"exp":"1","n":"%d"}`, index)
			_, err := p.Validate([]byte(raw), []string{"exp"})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent validation error = %v, want nil", err)
		}
	}
	stats := p.Stats()
	if stats.Parsed != workers || stats.Accepted != workers || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want %d parsed and accepted headers", stats, workers)
	}
}
