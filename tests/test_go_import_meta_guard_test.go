package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-vuln-10"
)

func metaConfig() impl.MetaGuardConfig {
	return impl.MetaGuardConfig{MaxPaths: 8, MaxRedirects: 2, MaxGenerations: 4}
}

func repoMeta() impl.ImportMeta {
	return impl.ImportMeta{
		ModulePath: "example.com/org/repo",
		Protocol:   "https",
		Roots:      []string{"example.com/org"},
	}
}

func TestRegisterAcceptsMatchingDeclaration(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	request := "example.com/org/repo/sub"
	decision, err := g.Register(request, repoMeta())
	if err != nil {
		t.Fatalf("Register error = %v, want nil", err)
	}
	if decision.Path != request || decision.RepoRoot != "example.com/org" || decision.Protocol != "https" {
		t.Fatalf("decision = %+v, want path %q at example.com/org over https", decision, request)
	}
	if decision.Generation != 1 || decision.Redirects != 0 || decision.Digest == "" {
		t.Fatalf("decision = %+v, want generation 1, no redirect and a digest", decision)
	}
	if cached, ok := g.Lookup(request); !ok || cached != decision {
		t.Fatalf("Lookup = %+v/%v, want the stored decision %+v", cached, ok, decision)
	}
	resolved, err := g.Resolve(request)
	if err != nil || resolved != decision {
		t.Fatalf("Resolve = %+v/%v, want the stored decision", resolved, err)
	}
	stats := g.Stats()
	if stats.Paths != 1 || stats.Generations != 1 || stats.Rejected != 0 || stats.Redirects != 0 {
		t.Fatalf("stats = %+v, want one path and one generation", stats)
	}
}

func TestRegisterRejectsSegmentPrefixMismatch(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	if _, err := g.Register("example.com/org/repox", repoMeta()); !errors.Is(err, impl.ErrPrefixMismatch) {
		t.Fatalf("string-only prefix error = %v, want ErrPrefixMismatch", err)
	}
	if _, err := g.Register("example.com/org", repoMeta()); !errors.Is(err, impl.ErrPrefixMismatch) {
		t.Fatalf("shorter path error = %v, want ErrPrefixMismatch", err)
	}
	if _, ok := g.Lookup("example.com/org/repox"); ok {
		t.Fatal("rejected path was cached")
	}
}

func TestRegisterAcceptsExactModulePath(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	decision, err := g.Register("example.com/org/repo", repoMeta())
	if err != nil {
		t.Fatalf("Register error = %v, want nil", err)
	}
	if decision.RepoRoot != "example.com/org" || decision.Generation != 1 {
		t.Fatalf("decision = %+v, want example.com/org at generation 1", decision)
	}
}

func TestUnsafeProtocolRejectsAndDropsCache(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	request := "example.com/org/repo/sub"
	meta := repoMeta()
	if _, err := g.Register(request, meta); err != nil {
		t.Fatalf("first Register error = %v, want nil", err)
	}
	meta.Protocol = "http"
	if _, err := g.Register(request, meta); !errors.Is(err, impl.ErrUnsafeProtocol) {
		t.Fatalf("plaintext protocol error = %v, want ErrUnsafeProtocol", err)
	}
	if _, ok := g.Lookup(request); ok {
		t.Fatal("cache survived an unsafe protocol registration")
	}
	if _, err := g.Resolve(request); !errors.Is(err, impl.ErrUnknownPath) {
		t.Fatalf("Resolve after rejection error = %v, want ErrUnknownPath", err)
	}
	if stats := g.Stats(); stats.Rejected != 1 || stats.Paths != 0 {
		t.Fatalf("stats after rejection = %+v, want one rejection and no cached path", stats)
	}
}

func TestHostMismatchRejected(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	meta := repoMeta()
	meta.Roots = []string{"other.example.com/org"}
	if _, err := g.Register("example.com/org/repo/sub", meta); !errors.Is(err, impl.ErrHostMismatch) {
		t.Fatalf("foreign root error = %v, want ErrHostMismatch", err)
	}
}

func TestRedirectWithValidTagAccepted(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	meta := repoMeta()
	meta.Roots = []string{"other.example.com/org"}
	meta.Redirect = "cdn.example.net/org"
	meta.RedirectTag = g.RedirectTag(meta.ModulePath, meta.Redirect)
	decision, err := g.Register("example.com/org/repo/sub", meta)
	if err != nil {
		t.Fatalf("Register error = %v, want nil", err)
	}
	if decision.RepoRoot != "other.example.com/org" || decision.Redirects != 1 {
		t.Fatalf("decision = %+v, want other.example.com/org with one redirect", decision)
	}
	if stats := g.Stats(); stats.Redirects != 1 || stats.Paths != 1 {
		t.Fatalf("stats = %+v, want one redirected path", stats)
	}
}

func TestRedirectWithBadTagRejected(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	meta := repoMeta()
	meta.Roots = []string{"other.example.com/org"}
	meta.Redirect = "cdn.example.net/org"
	meta.RedirectTag = "forged-tag"
	if _, err := g.Register("example.com/org/repo/sub", meta); !errors.Is(err, impl.ErrHostMismatch) {
		t.Fatalf("forged redirect error = %v, want ErrHostMismatch", err)
	}
	if _, ok := g.Lookup("example.com/org/repo/sub"); ok {
		t.Fatal("rejected redirect was cached")
	}
}

func TestRootMustBeAncestor(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	meta := repoMeta()
	meta.Roots = []string{"example.com/organization"}
	if _, err := g.Register("example.com/org/repo/sub", meta); !errors.Is(err, impl.ErrRootNotAncestor) {
		t.Fatalf("unrelated root error = %v, want ErrRootNotAncestor", err)
	}
}

func TestMalformedPathRejected(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	for _, request := range []string{"", "/example.com/a", "example.com//a", "https://example.com/a", "example.com/a/"} {
		if _, err := g.Register(request, repoMeta()); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("Register(%q) error = %v, want ErrInvalidRequest", request, err)
		}
	}
}

func TestGenerationOnlyBumpsOnDigestChange(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	request := "example.com/org/repo/sub"
	first, err := g.Register(request, repoMeta())
	if err != nil {
		t.Fatalf("first Register error = %v, want nil", err)
	}
	again, err := g.Register(request, repoMeta())
	if err != nil {
		t.Fatalf("second Register error = %v, want nil", err)
	}
	if again.Generation != first.Generation || again.Digest != first.Digest {
		t.Fatalf("repeat registration = %+v, want generation %d and digest %q", again, first.Generation, first.Digest)
	}
	changed := repoMeta()
	changed.Protocol = "ssh"
	third, err := g.Register(request, changed)
	if err != nil {
		t.Fatalf("changed Register error = %v, want nil", err)
	}
	if third.Generation != 2 || third.Digest == first.Digest {
		t.Fatalf("changed registration = %+v, want generation 2 with a new digest", third)
	}
	if stats := g.Stats(); stats.Generations != 2 || stats.Paths != 1 {
		t.Fatalf("stats = %+v, want two generations for one path", stats)
	}
}

func TestGenerationBudget(t *testing.T) {
	cfg := metaConfig()
	cfg.MaxGenerations = 1
	g := impl.NewGoImportMetaGuard(cfg)
	request := "example.com/org/repo/sub"
	if _, err := g.Register(request, repoMeta()); err != nil {
		t.Fatalf("first Register error = %v, want nil", err)
	}
	changed := repoMeta()
	changed.Protocol = "ssh"
	if _, err := g.Register(request, changed); !errors.Is(err, impl.ErrGenerationBudget) {
		t.Fatalf("generation over budget error = %v, want ErrGenerationBudget", err)
	}
	if _, err := g.Resolve(request); !errors.Is(err, impl.ErrUnknownPath) {
		t.Fatalf("Resolve after generation rejection error = %v, want ErrUnknownPath", err)
	}
}

func TestPathBudget(t *testing.T) {
	cfg := metaConfig()
	cfg.MaxPaths = 1
	g := impl.NewGoImportMetaGuard(cfg)
	first := "example.com/org/repo/sub"
	if _, err := g.Register(first, repoMeta()); err != nil {
		t.Fatalf("first Register error = %v, want nil", err)
	}
	second := impl.ImportMeta{ModulePath: "example.com/org/repo2", Protocol: "https", Roots: []string{"example.com/org"}}
	if _, err := g.Register("example.com/org/repo2/sub", second); !errors.Is(err, impl.ErrMetaBudget) {
		t.Fatalf("path over budget error = %v, want ErrMetaBudget", err)
	}
	if _, ok := g.Lookup(first); !ok {
		t.Fatal("existing path was dropped by a rejected new path")
	}
}

func TestRedirectBudget(t *testing.T) {
	cfg := metaConfig()
	cfg.MaxRedirects = 0
	g := impl.NewGoImportMetaGuard(cfg)
	meta := repoMeta()
	meta.Roots = []string{"other.example.com/org"}
	meta.Redirect = "cdn.example.net/org"
	meta.RedirectTag = g.RedirectTag(meta.ModulePath, meta.Redirect)
	if _, err := g.Register("example.com/org/repo/sub", meta); !errors.Is(err, impl.ErrRedirectBudget) {
		t.Fatalf("redirect over budget error = %v, want ErrRedirectBudget", err)
	}
}

func TestSnapshotRestore(t *testing.T) {
	cfg := metaConfig()
	g := impl.NewGoImportMetaGuard(cfg)
	plain := "example.com/org/repo/sub"
	plainDecision, err := g.Register(plain, repoMeta())
	if err != nil {
		t.Fatalf("plain Register error = %v, want nil", err)
	}
	redirected := impl.ImportMeta{ModulePath: "example.org/module", Protocol: "ssh", Roots: []string{"other.example.com/module"}}
	redirected.Redirect = "cdn.example.net/module"
	redirected.RedirectTag = g.RedirectTag(redirected.ModulePath, redirected.Redirect)
	redirectedPath := "example.org/module/x"
	redirectedDecision, err := g.Register(redirectedPath, redirected)
	if err != nil {
		t.Fatalf("redirected Register error = %v, want nil", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	restored := impl.NewGoImportMetaGuard(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}
	if got, err := restored.Resolve(plain); err != nil || got != plainDecision {
		t.Fatalf("restored plain decision = %+v/%v, want %+v", got, err, plainDecision)
	}
	if got, err := restored.Resolve(redirectedPath); err != nil || got != redirectedDecision {
		t.Fatalf("restored redirect decision = %+v/%v, want %+v", got, err, redirectedDecision)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(nil) error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Lookup(plain); !ok {
		t.Fatal("failed restore dropped the existing decision")
	}
}

func TestConcurrentRegisterIsIdempotent(t *testing.T) {
	g := impl.NewGoImportMetaGuard(metaConfig())
	request := "example.com/org/repo/sub"
	const workers = 16
	var wg sync.WaitGroup
	decisions := make(chan impl.MetaDecision, workers)
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decision, err := g.Register(request, repoMeta())
			if err != nil {
				failures <- err
				return
			}
			decisions <- decision
		}()
	}
	wg.Wait()
	close(failures)
	close(decisions)
	for err := range failures {
		t.Fatalf("concurrent Register error = %v, want nil", err)
	}
	count := 0
	var first impl.MetaDecision
	for decision := range decisions {
		count++
		if count == 1 {
			first = decision
			continue
		}
		if decision != first {
			t.Fatalf("concurrent decisions diverged: %+v vs %+v", decision, first)
		}
	}
	if count != workers {
		t.Fatalf("successful registrations = %d, want %d", count, workers)
	}
	if stats := g.Stats(); stats.Paths != 1 || stats.Generations != 1 {
		t.Fatalf("stats = %+v, want one path and one generation", stats)
	}
}
