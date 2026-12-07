package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch65-go-safety-vuln-06"
)

func newPathSearchGuard() *impl.PathSearchGuard {
	return impl.NewPathSearchGuard(impl.PathSearchConfig{
		MaxSearchEntries: 6,
		MaxCacheEntries:  4,
		MaxPathLen:       64,
		PrivilegedOwner:  "root",
	})
}

func mustSearchPath(t *testing.T, g *impl.PathSearchGuard, entries []string) {
	t.Helper()
	if err := g.SetSearchPath(entries); err != nil {
		t.Fatalf("SetSearchPath(%q) failed: %v", entries, err)
	}
}

func mustDirectory(t *testing.T, g *impl.PathSearchGuard, path, identity string, groupWritable, restricted bool) {
	t.Helper()
	if err := g.RegisterDirectory(path, identity, "root", groupWritable, restricted); err != nil {
		t.Fatalf("RegisterDirectory(%q) failed: %v", path, err)
	}
}

func mustFile(t *testing.T, g *impl.PathSearchGuard, dirPath, name, owner string, executable bool) {
	t.Helper()
	if err := g.RegisterFile(dirPath, name, owner, executable); err != nil {
		t.Fatalf("RegisterFile(%q, %q) failed: %v", dirPath, name, err)
	}
}

func resolveSearchOK(t *testing.T, g *impl.PathSearchGuard, command string) impl.ResolveResult {
	t.Helper()
	result, err := g.Resolve(command)
	if err != nil {
		t.Fatalf("Resolve(%q) failed: %v", command, err)
	}
	return result
}

func TestConfigAndSearchPathValidation(t *testing.T) {
	g := newPathSearchGuard()
	if g.Config().MaxCacheEntries != 4 || g.Config().PrivilegedOwner != "root" {
		t.Fatalf("config = %+v, want four cache entries and root as privileged owner", g.Config())
	}
	tooMany := []string{"/a", "/b", "/c", "/d", "/e", "/f", "/g"}
	if err := g.SetSearchPath(tooMany); !errors.Is(err, impl.ErrSearchLimit) {
		t.Fatalf("too many entries error = %v, want ErrSearchLimit", err)
	}
	tooLong := []string{"/" + strings.Repeat("a", 64)}
	if err := g.SetSearchPath(tooLong); !errors.Is(err, impl.ErrPathLimit) {
		t.Fatalf("over long entry error = %v, want ErrPathLimit", err)
	}
	mustSearchPath(t, g, []string{"/usr/bin", "/opt/bin"})
	if path := g.SearchPath(); len(path) != 2 || path[0] != "/usr/bin" || path[1] != "/opt/bin" {
		t.Fatalf("search path = %q, want [/usr/bin /opt/bin]", path)
	}
}

func TestResolveFindsFirstMatch(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustDirectory(t, g, "/opt/bin", "id-opt", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustFile(t, g, "/opt/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin", "/opt/bin"})
	result := resolveSearchOK(t, g, "tool")
	if result.Path != "/usr/bin/tool" || result.DirIndex != 0 {
		t.Fatalf("resolution = %+v, want /usr/bin/tool at index 0", result)
	}
	if result.CacheHit {
		t.Fatal("first resolution reported a cache hit")
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("skipped = %+v, want none", result.Skipped)
	}
	if result.Generation < 1 {
		t.Fatalf("generation = %d, want at least 1", result.Generation)
	}
}

func TestGroupWritableDirectorySkipped(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", true, false)
	mustDirectory(t, g, "/opt/bin", "id-opt", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustFile(t, g, "/opt/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin", "/opt/bin"})
	result := resolveSearchOK(t, g, "tool")
	if result.Path != "/opt/bin/tool" || result.DirIndex != 1 {
		t.Fatalf("resolution = %+v, want /opt/bin/tool at index 1", result)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].DirPath != "/usr/bin" {
		t.Fatalf("skipped = %+v, want /usr/bin only", result.Skipped)
	}
}

func TestRelativeDirectorySkipped(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "rel/bin", "id-rel", false, false)
	mustDirectory(t, g, "/opt/bin", "id-opt", false, false)
	mustFile(t, g, "rel/bin", "tool", "root", true)
	mustFile(t, g, "/opt/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"rel/bin", "/opt/bin"})
	result := resolveSearchOK(t, g, "tool")
	if result.Path != "/opt/bin/tool" {
		t.Fatalf("resolution = %q, want /opt/bin/tool", result.Path)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].DirPath != "rel/bin" {
		t.Fatalf("skipped = %+v, want rel/bin only", result.Skipped)
	}
}

func TestUnregisteredDirectorySkipped(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/opt/bin", "id-opt", false, false)
	mustFile(t, g, "/opt/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/ghost", "/opt/bin"})
	result := resolveSearchOK(t, g, "tool")
	if result.Path != "/opt/bin/tool" || result.DirIndex != 1 {
		t.Fatalf("resolution = %+v, want /opt/bin/tool at index 1", result)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].DirPath != "/ghost" {
		t.Fatalf("skipped = %+v, want /ghost only", result.Skipped)
	}
}

func TestRestrictedDirectoryRequiresPrivilegedOwner(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/srv/bin", "id-srv", false, true)
	mustDirectory(t, g, "/opt/bin", "id-opt", false, false)
	mustFile(t, g, "/srv/bin", "tool", "svc", true)
	mustFile(t, g, "/opt/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/srv/bin", "/opt/bin"})
	result := resolveSearchOK(t, g, "tool")
	if result.Path != "/opt/bin/tool" {
		t.Fatalf("resolution = %q, want /opt/bin/tool after skipping the restricted directory", result.Path)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].DirPath != "/srv/bin" {
		t.Fatalf("skipped = %+v, want /srv/bin only", result.Skipped)
	}
	mustDirectory(t, g, "/trusted/bin", "id-trusted", false, true)
	mustFile(t, g, "/trusted/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/trusted/bin"})
	trusted := resolveSearchOK(t, g, "tool")
	if trusted.Path != "/trusted/bin/tool" || trusted.DirIndex != 0 {
		t.Fatalf("trusted resolution = %+v, want /trusted/bin/tool", trusted)
	}
}

func TestDirectCommandWithSeparator(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/opt/bin", "id-opt", false, false)
	mustFile(t, g, "/opt/bin", "tool", "root", true)
	mustFile(t, g, "/opt/bin", "plain", "root", false)
	mustSearchPath(t, g, []string{"/usr/bin"})
	direct := resolveSearchOK(t, g, "/opt/bin/tool")
	if direct.Path != "/opt/bin/tool" || direct.DirIndex != -1 {
		t.Fatalf("direct resolution = %+v, want /opt/bin/tool outside the search path", direct)
	}
	if _, err := g.Resolve("/opt/bin/missing"); !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("missing direct path error = %v, want ErrNotFound", err)
	}
	if _, err := g.Resolve("/opt/bin/plain"); !errors.Is(err, impl.ErrNotExecutable) {
		t.Fatalf("direct non-executable error = %v, want ErrNotExecutable", err)
	}
}

func TestNonExecutableCandidateSkipped(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustDirectory(t, g, "/opt/bin", "id-opt", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", false)
	mustFile(t, g, "/opt/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin", "/opt/bin"})
	result := resolveSearchOK(t, g, "tool")
	if result.Path != "/opt/bin/tool" {
		t.Fatalf("resolution = %q, want /opt/bin/tool", result.Path)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].DirPath != "/usr/bin" {
		t.Fatalf("skipped = %+v, want /usr/bin only", result.Skipped)
	}
}

func TestCacheHitOnRepeat(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin"})
	first := resolveSearchOK(t, g, "tool")
	second := resolveSearchOK(t, g, "tool")
	if !second.CacheHit {
		t.Fatalf("second resolution = %+v, want a cache hit", second)
	}
	if second.Path != first.Path || second.Generation != first.Generation {
		t.Fatalf("second resolution = %+v, want the same path and generation as %+v", second, first)
	}
	if g.CacheSize() != 1 {
		t.Fatalf("cache size = %d, want 1", g.CacheSize())
	}
}

func TestIdentityChangeInvalidatesCache(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin"})
	resolveSearchOK(t, g, "tool")
	before := g.Generation()
	if err := g.SetDirectoryIdentity("/usr/bin", "id-usr-2"); err != nil {
		t.Fatalf("SetDirectoryIdentity failed: %v", err)
	}
	after := g.Generation()
	if after <= before {
		t.Fatalf("generation = %d after identity change, want greater than %d", after, before)
	}
	result := resolveSearchOK(t, g, "tool")
	if result.CacheHit {
		t.Fatalf("resolution after identity change = %+v, want a fresh search", result)
	}
}

func TestSearchPathChangeInvalidatesCache(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustDirectory(t, g, "/opt/bin", "id-opt", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustFile(t, g, "/opt/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin", "/opt/bin"})
	resolveSearchOK(t, g, "tool")
	before := g.Generation()
	mustSearchPath(t, g, []string{"/opt/bin", "/usr/bin"})
	result := resolveSearchOK(t, g, "tool")
	if result.CacheHit {
		t.Fatalf("resolution after path change = %+v, want a fresh search", result)
	}
	if result.Path != "/opt/bin/tool" {
		t.Fatalf("resolution = %q, want the new first match /opt/bin/tool", result.Path)
	}
	if g.Generation() <= before {
		t.Fatalf("generation = %d, want greater than %d", g.Generation(), before)
	}
}

func TestInvalidateCacheClearsAndBumpsGeneration(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin"})
	resolveSearchOK(t, g, "tool")
	before := g.Generation()
	if err := g.InvalidateCache(); err != nil {
		t.Fatalf("InvalidateCache failed: %v", err)
	}
	if g.CacheSize() != 0 {
		t.Fatalf("cache size = %d, want 0", g.CacheSize())
	}
	if g.Generation() <= before {
		t.Fatalf("generation = %d, want greater than %d", g.Generation(), before)
	}
	if _, ok := g.Lookup("tool"); ok {
		t.Fatal("Lookup still reports a cached resolution")
	}
	if result := resolveSearchOK(t, g, "tool"); result.CacheHit {
		t.Fatalf("resolution = %+v, want a fresh search", result)
	}
}

func TestCacheEntryLimit(t *testing.T) {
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
		t.Fatalf("cache size = %d, want the configured bound of 1", g.CacheSize())
	}
	again := resolveSearchOK(t, g, "helper")
	if again.CacheHit {
		t.Fatalf("resolution = %+v, want no cache entry beyond the bound", again)
	}
}

func TestStatsCountsResolvesHitsAndSkips(t *testing.T) {
	g := newPathSearchGuard()
	mustDirectory(t, g, "/usr/bin", "id-usr", false, false)
	mustFile(t, g, "/usr/bin", "tool", "root", true)
	mustFile(t, g, "/usr/bin", "helper", "root", true)
	mustSearchPath(t, g, []string{"/usr/bin"})
	resolveSearchOK(t, g, "tool")
	resolveSearchOK(t, g, "tool")
	mustDirectory(t, g, "/w", "id-w", true, false)
	mustFile(t, g, "/w", "helper", "root", true)
	mustSearchPath(t, g, []string{"/w", "/usr/bin"})
	resolveSearchOK(t, g, "helper")
	stats := g.Stats()
	if stats.Resolves != 3 || stats.Hits != 1 || stats.Misses != 2 || stats.Skips != 1 {
		t.Fatalf("stats = %+v, want 3 resolves, 1 hit, 2 misses and 1 skip", stats)
	}
}

func TestBadCommandRejected(t *testing.T) {
	g := newPathSearchGuard()
	for _, command := range []string{"", "a\x00b"} {
		if _, err := g.Resolve(command); !errors.Is(err, impl.ErrBadCommand) {
			t.Fatalf("Resolve(%q) error = %v, want ErrBadCommand", command, err)
		}
	}
	if stats := g.Stats(); stats.Resolves != 0 {
		t.Fatalf("stats = %+v, want no successful resolutions", stats)
	}
}
