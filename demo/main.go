// Command demo reproduces the four lockfile-integrity evidence scenarios
// requested for batch65-go-safety-vuln-09:
//  1. a missing transitive closure entry is rejected at Verify time;
//  2. a registered entry outside the closure is rejected as extra;
//  3. digests are bound to module path and version;
//  4. a snapshot restore forces re-verification and yields the same entries.
package main

import (
	"errors"
	"fmt"
	"os"

	impl "gsb/batch65-go-safety-vuln-09"
)

func config() impl.LockfileConfig {
	return impl.LockfileConfig{MaxClosureDepth: 8, MaxLockEntries: 16, MaxDigestLength: 128}
}

func lockModule(g *impl.LockfileIntegrityGuard, path, version string) {
	content := "content:" + path + "@" + version
	if err := g.AddArtifact(path, version, content); err != nil {
		panic(err)
	}
	digest := g.DigestFor(path, version, content)
	if err := g.AddLockEntry(impl.LockEntry{
		Path:    path,
		Version: version,
		Digest:  digest,
		Source:  "mirror-a",
	}); err != nil {
		panic(err)
	}
}

func fail(format string, args ...any) {
	fmt.Printf("RESULT FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func main() {
	fmt.Println("=== batch65-go-safety-vuln-09 lockfile integrity guard report ===")

	// 1. Missing closure entry: root + declared child, but only the root is
	//    present in the lockfile. The refusal happens before artifact/digest
	//    checks and InstallableEntries stays locked.
	fmt.Println("\n[1] Missing closure entry")
	missing := impl.NewLockfileIntegrityGuard(config())
	root := impl.LockRef{Path: "example.com/core", Version: "v1.2.0"}
	child := impl.LockRef{Path: "example.com/child", Version: "v0.9.0"}
	if err := missing.SetRoots([]impl.LockRef{root}); err != nil {
		panic(err)
	}
	if err := missing.AddRequirement(root, child); err != nil {
		panic(err)
	}
	lockModule(missing, root.Path, root.Version)
	missingReport, missingErr := missing.Verify()
	fmt.Printf("Verify error              : %v\n", missingErr)
	fmt.Printf("errors.Is(ErrMissingEntry): %v\n", errors.Is(missingErr, impl.ErrMissingEntry))
	fmt.Printf("report                    : %+v\n", missingReport)
	if !errors.Is(missingErr, impl.ErrMissingEntry) {
		fail("missing scenario did not return ErrMissingEntry")
	}
	if _, err := missing.InstallableEntries(); !errors.Is(err, impl.ErrNotVerified) {
		fail("InstallableEntries after missing failure = %v, want ErrNotVerified", err)
	}
	fmt.Println("Conclusion                : closure rejected with ErrMissingEntry before install; no installable set exposed")

	// 2. Extra entry: the complete root closure is locked plus one abandoned
	//    legacy module. Extras are counted and rejection precedes digest check.
	fmt.Println("\n[2] Extra lockfile entry")
	extra := impl.NewLockfileIntegrityGuard(config())
	extraRoot := impl.LockRef{Path: "example.com/core", Version: "v1.2.0"}
	if err := extra.SetRoots([]impl.LockRef{extraRoot}); err != nil {
		panic(err)
	}
	lockModule(extra, extraRoot.Path, extraRoot.Version)
	lockModule(extra, "example.com/legacy", "v0.1.0")
	extraReport, extraErr := extra.Verify()
	fmt.Printf("Verify error             : %v\n", extraErr)
	fmt.Printf("errors.Is(ErrExtraEntry) : %v\n", errors.Is(extraErr, impl.ErrExtraEntry))
	fmt.Printf("report.Extras            : %d (LockEntries=%d ClosureEntries=%d)\n",
		extraReport.Extras, extraReport.LockEntries, extraReport.ClosureEntries)
	if !errors.Is(extraErr, impl.ErrExtraEntry) || extraReport.Extras != 1 {
		fail("extra scenario did not return ErrExtraEntry with Extras=1")
	}
	if _, err := extra.InstallableEntries(); !errors.Is(err, impl.ErrNotVerified) {
		fail("InstallableEntries after extra failure = %v, want ErrNotVerified", err)
	}
	fmt.Println("Conclusion               : stale legacy row counted as 1 extra and rejected with ErrExtraEntry")

	// 3. Digest binding: identical content under different path/version must
	//    produce different digests; reusing another version's digest fails the
	//    path/version-bound comparison.
	fmt.Println("\n[3] Digest bound to path and version")
	probe := impl.NewLockfileIntegrityGuard(config())
	dCoreV1 := probe.DigestFor("example.com/core", "v1.2.0", "same-body")
	dCoreV2 := probe.DigestFor("example.com/core", "v2.0.0", "same-body")
	dLeftV1 := probe.DigestFor("example.com/left", "v1.2.0", "same-body")
	fmt.Printf("digest core@v1.2.0 : %s...\n", dCoreV1[:16])
	fmt.Printf("digest core@v2.0.0 : %s...\n", dCoreV2[:16])
	fmt.Printf("digest left@v1.2.0 : %s...\n", dLeftV1[:16])
	if dCoreV1 == "" || dCoreV1 == dCoreV2 || dCoreV1 == dLeftV1 || dCoreV2 == dLeftV1 {
		fail("digests are not bound to path and version")
	}
	bound := impl.NewLockfileIntegrityGuard(config())
	boundRoot := impl.LockRef{Path: "example.com/core", Version: "v2.0.0"}
	if err := bound.SetRoots([]impl.LockRef{boundRoot}); err != nil {
		panic(err)
	}
	if err := bound.AddArtifact(boundRoot.Path, boundRoot.Version, "same-body"); err != nil {
		panic(err)
	}
	if err := bound.AddLockEntry(impl.LockEntry{
		Path:    boundRoot.Path,
		Version: boundRoot.Version,
		Digest:  dCoreV1, // digest recomputed for core@v1.2.0 with the same body
		Source:  "mirror-a",
	}); err != nil {
		panic(err)
	}
	_, digestErr := bound.Verify()
	fmt.Printf("cross-version Verify error  : %v\n", digestErr)
	fmt.Printf("errors.Is(ErrDigestMismatch) : %v\n", errors.Is(digestErr, impl.ErrDigestMismatch))
	if !errors.Is(digestErr, impl.ErrDigestMismatch) {
		fail("cross-version digest did not produce ErrDigestMismatch")
	}
	fmt.Println("Conclusion                  : digest comparison binds path+version; same body with another version -> ErrDigestMismatch")

	// 4. Snapshot -> Restore -> re-verify: the restored guard must not trust the
	//    serialized conclusion; after re-Verify it returns the same three sorted
	//    closure entries.
	fmt.Println("\n[4] Snapshot restore and re-verification")
	closed := impl.NewLockfileIntegrityGuard(config())
	core := impl.LockRef{Path: "example.com/core", Version: "v1.2.0"}
	left := impl.LockRef{Path: "example.com/left", Version: "v0.4.1"}
	right := impl.LockRef{Path: "example.com/right", Version: "v2.0.0"}
	if err := closed.SetRoots([]impl.LockRef{core}); err != nil {
		panic(err)
	}
	if err := closed.AddRequirement(core, left); err != nil {
		panic(err)
	}
	if err := closed.AddRequirement(core, right); err != nil {
		panic(err)
	}
	for _, ref := range []impl.LockRef{core, left, right} {
		lockModule(closed, ref.Path, ref.Version)
	}
	closedReport, err := closed.Verify()
	if err != nil {
		fail("initial Verify: %v", err)
	}
	want, err := closed.InstallableEntries()
	if err != nil {
		panic(err)
	}
	snapshot, err := closed.Snapshot()
	if err != nil {
		panic(err)
	}
	restored := impl.NewLockfileIntegrityGuard(config())
	if err := restored.Restore(snapshot); err != nil {
		panic(err)
	}
	if _, err := restored.InstallableEntries(); !errors.Is(err, impl.ErrNotVerified) {
		fail("restored guard reused the snapshot conclusion: %v", err)
	}
	reverifyReport, err := restored.Verify()
	if err != nil {
		fail("re-verify after restore: %v", err)
	}
	got, err := restored.InstallableEntries()
	if err != nil {
		panic(err)
	}
	gotPaths := make([]string, len(got))
	for i, entry := range got {
		gotPaths[i] = entry.Path
	}
	wantPaths := make([]string, len(want))
	for i, entry := range want {
		wantPaths[i] = entry.Path
	}
	fmt.Printf("original report  : %+v\n", closedReport)
	fmt.Printf("reverify report  : %+v\n", reverifyReport)
	fmt.Printf("installable paths: %v\n", gotPaths)
	fmt.Printf("entry count      : %d\n", len(got))
	if len(got) != 3 || fmt.Sprint(gotPaths) != fmt.Sprint(wantPaths) {
		fail("restored re-verify entries = %v, want %v", gotPaths, wantPaths)
	}
	if restored.Stats() != closed.Stats() {
		fail("restored stats %+v != original %+v", restored.Stats(), closed.Stats())
	}
	fmt.Println("Conclusion       : restored conclusion is invalidated; re-Verify yields 3 sorted entries and identical Stats")

	fmt.Println("\n=== SUMMARY ===")
	fmt.Println("missing_closure_rejection=ErrMissingEntry")
	fmt.Println("extra_entry_rejection=ErrExtraEntry extras=1")
	fmt.Println("digest_path_version_binding=ErrDigestMismatch on cross-version reuse")
	fmt.Println("snapshot_restore_reverify_entries=3")
}
