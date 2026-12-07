package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-vuln-09"
)

func lockConfig() impl.LockfileConfig {
	return impl.LockfileConfig{MaxClosureDepth: 8, MaxLockEntries: 16, MaxDigestLength: 128}
}

func addLockedModule(t *testing.T, g *impl.LockfileIntegrityGuard, path, version string) impl.LockRef {
	t.Helper()
	content := "content:" + path + "@" + version
	if err := g.AddArtifact(path, version, content); err != nil {
		t.Fatalf("AddArtifact(%q, %q) error = %v, want nil", path, version, err)
	}
	digest := g.DigestFor(path, version, content)
	if digest == "" {
		t.Fatalf("DigestFor(%q, %q) returned an empty digest", path, version)
	}
	entry := impl.LockEntry{Path: path, Version: version, Digest: digest, Source: "mirror-a"}
	if err := g.AddLockEntry(entry); err != nil {
		t.Fatalf("AddLockEntry(%q, %q) error = %v, want nil", path, version, err)
	}
	return impl.LockRef{Path: path, Version: version}
}

func buildClosureGuard(t *testing.T) *impl.LockfileIntegrityGuard {
	t.Helper()
	g := impl.NewLockfileIntegrityGuard(lockConfig())
	root := impl.LockRef{Path: "example.com/core", Version: "v1.2.0"}
	left := impl.LockRef{Path: "example.com/left", Version: "v0.4.1"}
	right := impl.LockRef{Path: "example.com/right", Version: "v2.0.0"}
	if err := g.SetRoots([]impl.LockRef{root}); err != nil {
		t.Fatalf("SetRoots error = %v, want nil", err)
	}
	if err := g.AddRequirement(root, left); err != nil {
		t.Fatalf("AddRequirement(root, left) error = %v, want nil", err)
	}
	if err := g.AddRequirement(root, right); err != nil {
		t.Fatalf("AddRequirement(root, right) error = %v, want nil", err)
	}
	for _, ref := range []impl.LockRef{root, left, right} {
		addLockedModule(t, g, ref.Path, ref.Version)
	}
	return g
}

func TestAddLockEntryValidatesAndCaps(t *testing.T) {
	g := impl.NewLockfileIntegrityGuard(impl.LockfileConfig{MaxLockEntries: 2, MaxDigestLength: 8})
	if err := g.AddLockEntry(impl.LockEntry{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty entry error = %v, want ErrInvalidRequest", err)
	}
	long := impl.LockEntry{Path: "example.com/a", Version: "v1.0.0", Digest: "0123456789abcdef"}
	if err := g.AddLockEntry(long); !errors.Is(err, impl.ErrDigestLength) {
		t.Fatalf("long digest error = %v, want ErrDigestLength", err)
	}
	for _, version := range []string{"v1.0.0", "v2.0.0"} {
		entry := impl.LockEntry{Path: "example.com/a", Version: version, Digest: "01234567"}
		if err := g.AddLockEntry(entry); err != nil {
			t.Fatalf("AddLockEntry(%q) error = %v, want nil", version, err)
		}
	}
	extra := impl.LockEntry{Path: "example.com/b", Version: "v1.0.0", Digest: "01234567"}
	if err := g.AddLockEntry(extra); !errors.Is(err, impl.ErrEntryBudget) {
		t.Fatalf("entry over budget error = %v, want ErrEntryBudget", err)
	}
	if got := len(g.LockEntries()); got != 2 {
		t.Fatalf("LockEntries length = %d, want 2", got)
	}
}

func TestDuplicateLockEntryRejected(t *testing.T) {
	g := impl.NewLockfileIntegrityGuard(lockConfig())
	entry := impl.LockEntry{Path: "example.com/core", Version: "v1.0.0", Digest: "aaaa", Source: "mirror-a"}
	if err := g.AddLockEntry(entry); err != nil {
		t.Fatalf("first AddLockEntry error = %v, want nil", err)
	}
	if err := g.AddLockEntry(entry); !errors.Is(err, impl.ErrDuplicateEntry) {
		t.Fatalf("duplicate entry error = %v, want ErrDuplicateEntry", err)
	}
	second := impl.LockEntry{Path: "example.com/core", Version: "v2.0.0", Digest: "bbbb"}
	if err := g.AddLockEntry(second); err != nil {
		t.Fatalf("second version AddLockEntry error = %v, want nil", err)
	}
	got := g.LockEntries()
	if len(got) != 2 || got[0].Version != "v1.0.0" || got[1].Version != "v2.0.0" {
		t.Fatalf("LockEntries = %+v, want versions v1.0.0 then v2.0.0", got)
	}
}

func TestRemoveLockEntry(t *testing.T) {
	g := impl.NewLockfileIntegrityGuard(lockConfig())
	addLockedModule(t, g, "example.com/core", "v1.2.0")
	addLockedModule(t, g, "example.com/left", "v0.4.1")
	if err := g.RemoveLockEntry("example.com/left", "v0.4.1"); err != nil {
		t.Fatalf("RemoveLockEntry error = %v, want nil", err)
	}
	if err := g.RemoveLockEntry("example.com/left", "v0.4.1"); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("second RemoveLockEntry error = %v, want ErrEntryNotFound", err)
	}
	if err := g.RemoveLockEntry("example.com/absent", "v1.0.0"); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown RemoveLockEntry error = %v, want ErrEntryNotFound", err)
	}
	got := g.LockEntries()
	if len(got) != 1 || got[0].Path != "example.com/core" {
		t.Fatalf("LockEntries = %+v, want only example.com/core", got)
	}
}

func TestVerifyAcceptsCompleteClosure(t *testing.T) {
	g := buildClosureGuard(t)
	report, err := g.Verify()
	if err != nil {
		t.Fatalf("Verify error = %v, want nil", err)
	}
	if report.Roots != 1 || report.LockEntries != 3 || report.ClosureEntries != 3 || report.MaxDepth != 1 || report.Extras != 0 {
		t.Fatalf("report = %+v, want one root, three entries, depth one and no extras", report)
	}
	if !g.Stats().Verified {
		t.Fatal("Stats().Verified = false after a successful verification")
	}
}

func TestInstallableEntriesRequireVerification(t *testing.T) {
	g := buildClosureGuard(t)
	if _, err := g.InstallableEntries(); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("InstallableEntries before Verify error = %v, want ErrNotVerified", err)
	}
	if _, err := g.Verify(); err != nil {
		t.Fatalf("Verify error = %v, want nil", err)
	}
	got, err := g.InstallableEntries()
	if err != nil {
		t.Fatalf("InstallableEntries error = %v, want nil", err)
	}
	paths := make([]string, len(got))
	for i, entry := range got {
		paths[i] = entry.Path
		if entry.Digest == "" {
			t.Fatalf("entry %+v has an empty digest", entry)
		}
	}
	want := []string{"example.com/core", "example.com/left", "example.com/right"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("installable paths = %v, want %v", paths, want)
	}
}

func TestMutationInvalidatesVerification(t *testing.T) {
	g := buildClosureGuard(t)
	if _, err := g.Verify(); err != nil {
		t.Fatalf("Verify error = %v, want nil", err)
	}
	if err := g.RemoveLockEntry("example.com/left", "v0.4.1"); err != nil {
		t.Fatalf("RemoveLockEntry error = %v, want nil", err)
	}
	if _, err := g.InstallableEntries(); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("InstallableEntries after mutation error = %v, want ErrNotVerified", err)
	}
	if _, err := g.Verify(); !errors.Is(err, impl.ErrMissingEntry) {
		t.Fatalf("Verify after removal error = %v, want ErrMissingEntry", err)
	}
}

func TestMissingClosureEntryFails(t *testing.T) {
	g := impl.NewLockfileIntegrityGuard(lockConfig())
	root := impl.LockRef{Path: "example.com/core", Version: "v1.2.0"}
	child := impl.LockRef{Path: "example.com/child", Version: "v0.9.0"}
	if err := g.SetRoots([]impl.LockRef{root}); err != nil {
		t.Fatalf("SetRoots error = %v, want nil", err)
	}
	if err := g.AddRequirement(root, child); err != nil {
		t.Fatalf("AddRequirement error = %v, want nil", err)
	}
	addLockedModule(t, g, root.Path, root.Version)
	if _, err := g.Verify(); !errors.Is(err, impl.ErrMissingEntry) {
		t.Fatalf("Verify error = %v, want ErrMissingEntry", err)
	}
	if _, err := g.InstallableEntries(); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("InstallableEntries error = %v, want ErrNotVerified", err)
	}
}

func TestExtraLockEntryRejected(t *testing.T) {
	g := impl.NewLockfileIntegrityGuard(lockConfig())
	root := impl.LockRef{Path: "example.com/core", Version: "v1.2.0"}
	if err := g.SetRoots([]impl.LockRef{root}); err != nil {
		t.Fatalf("SetRoots error = %v, want nil", err)
	}
	addLockedModule(t, g, root.Path, root.Version)
	addLockedModule(t, g, "example.com/legacy", "v0.1.0")
	report, err := g.Verify()
	if !errors.Is(err, impl.ErrExtraEntry) {
		t.Fatalf("Verify error = %v, want ErrExtraEntry", err)
	}
	if report.Extras != 1 {
		t.Fatalf("report.Extras = %d, want 1", report.Extras)
	}
	if _, err := g.InstallableEntries(); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("InstallableEntries error = %v, want ErrNotVerified", err)
	}
}

func TestArtifactAndDigestChecks(t *testing.T) {
	g := impl.NewLockfileIntegrityGuard(lockConfig())
	root := impl.LockRef{Path: "example.com/core", Version: "v1.2.0"}
	if err := g.SetRoots([]impl.LockRef{root}); err != nil {
		t.Fatalf("SetRoots error = %v, want nil", err)
	}
	entry := impl.LockEntry{Path: root.Path, Version: root.Version, Digest: "cafebabe"}
	if err := g.AddLockEntry(entry); err != nil {
		t.Fatalf("AddLockEntry error = %v, want nil", err)
	}
	if _, err := g.Verify(); !errors.Is(err, impl.ErrNoArtifact) {
		t.Fatalf("Verify without artifact error = %v, want ErrNoArtifact", err)
	}
	if err := g.AddArtifact(root.Path, root.Version, "module body"); err != nil {
		t.Fatalf("AddArtifact error = %v, want nil", err)
	}
	if _, err := g.Verify(); !errors.Is(err, impl.ErrDigestMismatch) {
		t.Fatalf("Verify with stale digest error = %v, want ErrDigestMismatch", err)
	}
}

func TestDigestBindsPathAndVersion(t *testing.T) {
	g := impl.NewLockfileIntegrityGuard(lockConfig())
	first := g.DigestFor("example.com/core", "v1.2.0", "same-body")
	second := g.DigestFor("example.com/core", "v2.0.0", "same-body")
	third := g.DigestFor("example.com/left", "v1.2.0", "same-body")
	if first == "" {
		t.Fatal("DigestFor returned an empty digest")
	}
	if first == second || first == third || second == third {
		t.Fatalf("digests are not bound to path and version: %q %q %q", first, second, third)
	}
	bound := impl.NewLockfileIntegrityGuard(lockConfig())
	root := impl.LockRef{Path: "example.com/core", Version: "v2.0.0"}
	if err := bound.SetRoots([]impl.LockRef{root}); err != nil {
		t.Fatalf("SetRoots error = %v, want nil", err)
	}
	if err := bound.AddArtifact(root.Path, root.Version, "same-body"); err != nil {
		t.Fatalf("AddArtifact error = %v, want nil", err)
	}
	entry := impl.LockEntry{Path: root.Path, Version: root.Version, Digest: first}
	if err := bound.AddLockEntry(entry); err != nil {
		t.Fatalf("AddLockEntry error = %v, want nil", err)
	}
	if _, err := bound.Verify(); !errors.Is(err, impl.ErrDigestMismatch) {
		t.Fatalf("Verify with digest of another version error = %v, want ErrDigestMismatch", err)
	}
}

func TestDepthBudget(t *testing.T) {
	g := impl.NewLockfileIntegrityGuard(impl.LockfileConfig{MaxClosureDepth: 1, MaxLockEntries: 8, MaxDigestLength: 128})
	root := impl.LockRef{Path: "example.com/core", Version: "v1.0.0"}
	mid := impl.LockRef{Path: "example.com/mid", Version: "v1.0.0"}
	leaf := impl.LockRef{Path: "example.com/leaf", Version: "v1.0.0"}
	if err := g.SetRoots([]impl.LockRef{root}); err != nil {
		t.Fatalf("SetRoots error = %v, want nil", err)
	}
	if err := g.AddRequirement(root, mid); err != nil {
		t.Fatalf("AddRequirement(root, mid) error = %v, want nil", err)
	}
	if err := g.AddRequirement(mid, leaf); err != nil {
		t.Fatalf("AddRequirement(mid, leaf) error = %v, want nil", err)
	}
	for _, ref := range []impl.LockRef{root, mid, leaf} {
		addLockedModule(t, g, ref.Path, ref.Version)
	}
	if _, err := g.Verify(); !errors.Is(err, impl.ErrDepthBudget) {
		t.Fatalf("Verify over depth budget error = %v, want ErrDepthBudget", err)
	}
}

func TestDeterministicOrdering(t *testing.T) {
	entries := []impl.LockEntry{
		{Path: "example.com/core", Version: "v1.0.0", Digest: "d-core"},
		{Path: "example.com/left", Version: "v1.0.0", Digest: "d-left"},
		{Path: "example.com/right", Version: "v1.0.0", Digest: "d-right"},
	}
	build := func(order []int) *impl.LockfileIntegrityGuard {
		g := impl.NewLockfileIntegrityGuard(lockConfig())
		root := impl.LockRef{Path: "example.com/core", Version: "v1.0.0"}
		left := impl.LockRef{Path: "example.com/left", Version: "v1.0.0"}
		right := impl.LockRef{Path: "example.com/right", Version: "v1.0.0"}
		if err := g.SetRoots([]impl.LockRef{root}); err != nil {
			t.Fatalf("SetRoots error = %v, want nil", err)
		}
		if err := g.AddRequirement(root, left); err != nil {
			t.Fatalf("AddRequirement(left) error = %v, want nil", err)
		}
		if err := g.AddRequirement(root, right); err != nil {
			t.Fatalf("AddRequirement(right) error = %v, want nil", err)
		}
		for _, index := range order {
			entry := entries[index]
			if err := g.AddArtifact(entry.Path, entry.Version, "body"); err != nil {
				t.Fatalf("AddArtifact error = %v, want nil", err)
			}
			entry.Digest = g.DigestFor(entry.Path, entry.Version, "body")
			if err := g.AddLockEntry(entry); err != nil {
				t.Fatalf("AddLockEntry error = %v, want nil", err)
			}
		}
		if _, err := g.Verify(); err != nil {
			t.Fatalf("Verify error = %v, want nil", err)
		}
		return g
	}
	first := build([]int{0, 1, 2})
	second := build([]int{2, 0, 1})
	if !reflect.DeepEqual(first.LockEntries(), second.LockEntries()) {
		t.Fatalf("LockEntries differ by insertion order")
	}
	firstInstallable, err := first.InstallableEntries()
	if err != nil {
		t.Fatalf("first InstallableEntries error = %v, want nil", err)
	}
	secondInstallable, err := second.InstallableEntries()
	if err != nil {
		t.Fatalf("second InstallableEntries error = %v, want nil", err)
	}
	if !reflect.DeepEqual(firstInstallable, secondInstallable) {
		t.Fatalf("InstallableEntries differ by insertion order: %+v vs %+v", firstInstallable, secondInstallable)
	}
}

func TestSnapshotRestoreRequiresReverification(t *testing.T) {
	g := buildClosureGuard(t)
	if _, err := g.Verify(); err != nil {
		t.Fatalf("Verify error = %v, want nil", err)
	}
	want, err := g.InstallableEntries()
	if err != nil {
		t.Fatalf("InstallableEntries error = %v, want nil", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	restored := impl.NewLockfileIntegrityGuard(lockConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}
	if _, err := restored.InstallableEntries(); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("InstallableEntries after restore error = %v, want ErrNotVerified", err)
	}
	if _, err := restored.Verify(); err != nil {
		t.Fatalf("Verify after restore error = %v, want nil", err)
	}
	got, err := restored.InstallableEntries()
	if err != nil {
		t.Fatalf("InstallableEntries after restore verify error = %v, want nil", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("restored entries = %+v, want %+v", got, want)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := buildClosureGuard(t)
	if _, err := g.Verify(); err != nil {
		t.Fatalf("Verify error = %v, want nil", err)
	}
	before := g.Stats()
	if err := g.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(garbage) error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(nil) error = %v, want ErrBadSnapshot", err)
	}
	if g.Stats() != before {
		t.Fatalf("stats after failed restore = %+v, want %+v", g.Stats(), before)
	}
	if _, err := g.InstallableEntries(); err != nil {
		t.Fatalf("InstallableEntries after failed restore error = %v, want nil", err)
	}
}

func TestConcurrentVerifyConsistency(t *testing.T) {
	g := buildClosureGuard(t)
	if _, err := g.Verify(); err != nil {
		t.Fatalf("Verify error = %v, want nil", err)
	}
	const workers = 20
	var wg sync.WaitGroup
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if index%2 == 0 {
				if _, err := g.Verify(); err != nil {
					failures <- fmt.Errorf("concurrent Verify error = %v", err)
				}
				return
			}
			entries, err := g.InstallableEntries()
			if errors.Is(err, impl.ErrNotVerified) {
				return
			}
			if err != nil {
				failures <- fmt.Errorf("concurrent InstallableEntries error = %v", err)
				return
			}
			if len(entries) != 3 {
				failures <- fmt.Errorf("concurrent InstallableEntries returned %d entries, want 3", len(entries))
			}
		}(i)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
}
