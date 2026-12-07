package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch65-go-safety-vuln-06"
)

func TestSkipClassificationAndDuplicates(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "rel/bin", "id-rel", false, false)
	mustDirectory(t, g, "/w", "id-w", true, false)
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustFile(t, g, "rel/bin", "tool", "root", true)
	mustFile(t, g, "/w", "tool", "root", true)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"", "rel/bin", "/ghost", "/w", "/w", "/usr/bin"})

	result := resolveSearchOK(t, g, "tool")
	if result.Path != "/usr/bin/tool" || result.DirIndex != 5 {
		t.Fatalf("result = %+v, want /usr/bin/tool at index 5", result)
	}
	got := []string{}
	for _, record := range result.Skipped {
		got = append(got, record.DirPath+":"+record.Reason)
	}
	want := []string{
		":empty",
		"rel/bin:relative",
		"/ghost:unregistered",
		"/w:group-writable",
		"/w:group-writable",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("skips = %v, want %v", got, want)
	}
	if stats := g.Stats(); stats.Resolves != 1 || stats.Misses != 1 || stats.Skips != 5 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestOwnerAndExecutableSkips(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/srv/bin", "id-srv", false, true)
	mustDirectory(t, g, "/noexec", "id-noexec", false, false)
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustFile(t, g, "/srv/bin", "tool", "svc", true)
	mustFile(t, g, "/noexec", "tool", "root", false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/srv/bin", "/noexec", "/usr/bin"})

	result := resolveSearchOK(t, g, "tool")
	if result.Path != "/usr/bin/tool" || result.DirIndex != 2 {
		t.Fatalf("result = %+v, want /usr/bin/tool at index 2", result)
	}
	if len(result.Skipped) != 2 ||
		result.Skipped[0].Reason != impl.SkipReasonOwnerMismatch ||
		result.Skipped[1].Reason != impl.SkipReasonNotExecutable {
		t.Fatalf("skips = %+v", result.Skipped)
	}
}

func TestDirectResolutionBypassesCacheAndRootJoining(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/", "id-root", false, false)
	mustFile(t, g, "/", "tool", "root", true)
	mustFile(t, g, "/", "plain", "root", false)

	result := resolveSearchOK(t, g, "/tool")
	if result.Path != "/tool" || result.DirIndex != -1 || result.CacheHit {
		t.Fatalf("result = %+v", result)
	}
	if g.CacheSize() != 0 {
		t.Fatalf("cache size = %d, want 0", g.CacheSize())
	}
	if _, ok := g.Lookup("/tool"); ok {
		t.Fatal("Lookup found a direct path")
	}
	if _, err := g.Resolve("/plain"); !errors.Is(err, impl.ErrNotExecutable) {
		t.Fatalf("plain error = %v", err)
	}
}

func TestMutationInvalidationAndExecutableToggle(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustDirectory(t, g, "/opt/bin", "id-opt", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustFile(t, g, "/opt/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin", "/opt/bin"})

	first := resolveSearchOK(t, g, "tool")
	before := g.Generation()
	if err := g.SetExecutable("/usr/bin", "tool", false); err != nil {
		t.Fatal(err)
	}
	if g.CacheSize() != 0 || g.Generation() <= before {
		t.Fatalf("cache=%d generation=%d before=%d", g.CacheSize(), g.Generation(), before)
	}
	afterClear := resolveSearchOK(t, g, "tool")
	if afterClear.CacheHit || afterClear.Path != "/opt/bin/tool" {
		t.Fatalf("result = %+v", afterClear)
	}

	if err := g.SetExecutable("/usr/bin", "tool", true); err != nil {
		t.Fatal(err)
	}
	afterRestore := resolveSearchOK(t, g, "tool")
	if afterRestore.CacheHit || afterRestore.Path != "/usr/bin/tool" {
		t.Fatalf("result = %+v", afterRestore)
	}
	if first.Generation >= afterRestore.Generation {
		t.Fatalf("generation did not advance: first=%+v restored=%+v", first, afterRestore)
	}
}

func TestLimitFailureKeepsStateAndRejectStats(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin"})
	resolveSearchOK(t, g, "tool")

	beforePath := g.SearchPath()
	beforeGeneration := g.Generation()
	if err := g.SetSearchPath([]string{"/a", "/b", "/c", "/d", "/e", "/f", "/g"}); !errors.Is(err, impl.ErrSearchLimit) {
		t.Fatalf("limit error = %v", err)
	}
	if err := g.SetSearchPath([]string{"/" + strings.Repeat("x", 64)}); !errors.Is(err, impl.ErrPathLimit) {
		t.Fatalf("path error = %v", err)
	}
	afterPath := g.SearchPath()
	if strings.Join(afterPath, ",") != strings.Join(beforePath, ",") || g.Generation() != beforeGeneration {
		t.Fatalf("state changed: path=%v generation=%d", afterPath, g.Generation())
	}
	if g.CacheSize() != 1 {
		t.Fatalf("cache size = %d, want cached entry preserved", g.CacheSize())
	}

	if _, err := g.Resolve("missing"); !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("missing error = %v", err)
	}
	if _, err := g.Resolve(""); !errors.Is(err, impl.ErrBadCommand) {
		t.Fatalf("bad command error = %v", err)
	}
	if stats := g.Stats(); stats.Resolves != 1 || stats.Misses != 2 || stats.Rejects != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestIdentityChangeCacheControl(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin"})

	first := resolveSearchOK(t, g, "tool")
	second := resolveSearchOK(t, g, "tool")
	if !second.CacheHit || second.Path != first.Path || second.Generation != first.Generation {
		t.Fatalf("before identity change: first=%+v second=%+v", first, second)
	}

	before := g.Generation()
	if err := g.SetDirectoryIdentity("/usr/bin", "id-usr-2"); err != nil {
		t.Fatal(err)
	}
	if g.CacheSize() != 0 || g.Generation() <= before {
		t.Fatalf("cache=%d generation=%d before=%d", g.CacheSize(), g.Generation(), before)
	}

	after := resolveSearchOK(t, g, "tool")
	if after.CacheHit || after.Path != first.Path || after.Generation <= first.Generation {
		t.Fatalf("after identity change: first=%+v after=%+v", first, after)
	}
}

func TestCacheLimitRetainsExistingEntries(t *testing.T) {
	g := impl.NewPathSearchGuard(impl.PathSearchConfig{
		MaxSearchEntries: 6,
		MaxCacheEntries:  1,
		MaxPathLen:       64,
		PrivilegedOwner:  "root",
	})
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustFile(t, g, "/usr/bin", "helper", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin"})

	resolveSearchOK(t, g, "tool")
	resolveSearchOK(t, g, "helper")
	if g.CacheSize() != 1 {
		t.Fatalf("cache size = %d, want 1", g.CacheSize())
	}
	if _, ok := g.Lookup("helper"); ok {
		t.Fatal("helper was cached beyond the limit")
	}
	if cached, ok := g.Lookup("tool"); !ok || cached.Path != "/usr/bin/tool" {
		t.Fatalf("existing cache entry = %+v/%v", cached, ok)
	}
	if again := resolveSearchOK(t, g, "helper"); again.CacheHit {
		t.Fatalf("helper resolution = %+v, want a miss", again)
	}
	if again := resolveSearchOK(t, g, "tool"); !again.CacheHit || again.Path != "/usr/bin/tool" {
		t.Fatalf("tool resolution = %+v, want the retained cache hit", again)
	}
}
