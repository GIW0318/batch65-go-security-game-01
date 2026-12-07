package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-02"
)

func newUmaskArbiter(t *testing.T) *impl.UmaskCreationArbiter {
	t.Helper()
	a := impl.NewUmaskCreationArbiter(impl.MaskConfig{PrivilegedMask: 0o077, MaxProcesses: 8})
	if err := a.CreateRoot("root", 0o022); err != nil {
		t.Fatalf("CreateRoot failed: %v", err)
	}
	if err := a.CreateDir("dir-a"); err != nil {
		t.Fatalf("CreateDir failed: %v", err)
	}
	return a
}

func mustCreate(t *testing.T, a *impl.UmaskCreationArbiter, req impl.CreateRequest) impl.CreatedFile {
	t.Helper()
	file, err := a.Create(req)
	if err != nil {
		t.Fatalf("Create(%+v) failed: %v", req, err)
	}
	return file
}

func TestCreateAppliesMaskThenDefaultACL(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetDefaultACL("dir-a", 0o640); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	file := mustCreate(t, a, impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "notes.txt", Mode: 0o666})
	if file.FinalMode != 0o640 {
		t.Fatalf("FinalMode = %04o, want 0640", file.FinalMode)
	}
	if file.RequestedMode != 0o666 {
		t.Fatalf("RequestedMode = %04o, want 0666", file.RequestedMode)
	}
	if file.Ordinal != 1 {
		t.Fatalf("Ordinal = %d, want 1", file.Ordinal)
	}
	second := mustCreate(t, a, impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "second.txt", Mode: 0o600})
	if second.FinalMode != 0o600 || second.Ordinal != 2 {
		t.Fatalf("second file = %+v, want mode 0600 and ordinal 2", second)
	}
}

func TestCreateMaskOnlyClearsRequestedBits(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetMask("root", 0); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	if err := a.SetDefaultACL("dir-a", 0o777); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	file := mustCreate(t, a, impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "private.txt", Mode: 0o600})
	if file.FinalMode != 0o600 {
		t.Fatalf("FinalMode = %04o, want 0600", file.FinalMode)
	}
	if file.FinalMode&^file.RequestedMode != 0 {
		t.Fatalf("FinalMode %04o contains bits outside RequestedMode %04o", file.FinalMode, file.RequestedMode)
	}
}

func TestCreateRejectsUnknownProcessAndDirectory(t *testing.T) {
	a := newUmaskArbiter(t)
	if _, err := a.Create(impl.CreateRequest{ProcessID: "ghost", DirID: "dir-a", Name: "x", Mode: 0o600}); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process error = %v, want ErrProcessNotFound", err)
	}
	if _, err := a.Create(impl.CreateRequest{ProcessID: "root", DirID: "dir-missing", Name: "x", Mode: 0o600}); !errors.Is(err, impl.ErrDirNotFound) {
		t.Fatalf("unknown directory error = %v, want ErrDirNotFound", err)
	}
	if _, err := a.Create(impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: " ", Mode: 0o600}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank name error = %v, want ErrInvalidRequest", err)
	}
	if stats := a.Stats(); stats.Created != 0 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want no successful or rejected creations", stats)
	}
}

func TestCreateRejectsInvalidModes(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetMask("root", 0o1000); !errors.Is(err, impl.ErrInvalidMode) {
		t.Fatalf("out of range mask error = %v, want ErrInvalidMode", err)
	}
	if err := a.SetDefaultACL("dir-a", 0o1777); !errors.Is(err, impl.ErrInvalidMode) {
		t.Fatalf("out of range default error = %v, want ErrInvalidMode", err)
	}
	if _, err := a.Create(impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "x", Mode: 0o1000}); !errors.Is(err, impl.ErrInvalidMode) {
		t.Fatalf("out of range creation mode error = %v, want ErrInvalidMode", err)
	}
}

func TestPrivilegedCreateUsesFixedMask(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetMask("root", 0); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	if err := a.SetDefaultACL("dir-a", 0o777); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	file := mustCreate(t, a, impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "bin", Mode: 0o777, Privileged: true})
	if file.FinalMode != 0o700 {
		t.Fatalf("privileged FinalMode = %04o, want 0700", file.FinalMode)
	}
	if !file.Privileged {
		t.Fatal("privileged creation lost its marker")
	}
}

func TestPrivilegedCreateStillIntersectsDefaultACL(t *testing.T) {
	a := impl.NewUmaskCreationArbiter(impl.MaskConfig{PrivilegedMask: 0o022, MaxProcesses: 8})
	if err := a.CreateRoot("root", 0); err != nil {
		t.Fatalf("CreateRoot failed: %v", err)
	}
	if err := a.CreateDir("dir-a"); err != nil {
		t.Fatalf("CreateDir failed: %v", err)
	}
	if err := a.SetMask("root", 0); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	if err := a.SetDefaultACL("dir-a", 0o740); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	file := mustCreate(t, a, impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "bin", Mode: 0o777, Privileged: true})
	if file.FinalMode != 0o740 {
		t.Fatalf("privileged FinalMode = %04o, want 0740", file.FinalMode)
	}
}

func TestDeriveInheritsMaskSnapshot(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetMask("root", 0o027); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	if err := a.Derive("root", "child"); err != nil {
		t.Fatalf("Derive failed: %v", err)
	}
	if mask, ok := a.MaskOf("child"); !ok || mask != 0o027 {
		t.Fatalf("child mask = %04o/%v, want 0027", mask, ok)
	}
	if err := a.SetMask("child", 0o077); err != nil {
		t.Fatalf("SetMask child failed: %v", err)
	}
	if mask, ok := a.MaskOf("root"); !ok || mask != 0o027 {
		t.Fatalf("root mask after child change = %04o/%v, want 0027", mask, ok)
	}
	if err := a.SetDefaultACL("dir-a", 0o777); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	file := mustCreate(t, a, impl.CreateRequest{ProcessID: "child", DirID: "dir-a", Name: "x", Mode: 0o777})
	if file.FinalMode != 0o700 {
		t.Fatalf("child creation FinalMode = %04o, want 0700", file.FinalMode)
	}
}

func TestDeriveRejectsDuplicateUnknownAndBudget(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.Derive("ghost", "child"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown parent error = %v, want ErrProcessNotFound", err)
	}
	if err := a.Derive("root", "child"); err != nil {
		t.Fatalf("Derive failed: %v", err)
	}
	if err := a.Derive("root", "child"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate child error = %v, want ErrProcessExists", err)
	}
	limited := impl.NewUmaskCreationArbiter(impl.MaskConfig{PrivilegedMask: 0o077, MaxProcesses: 3})
	if err := limited.CreateRoot("root", 0o022); err != nil {
		t.Fatalf("CreateRoot on limited arbiter failed: %v", err)
	}
	if err := limited.Derive("root", "one"); err != nil {
		t.Fatalf("first limited Derive failed: %v", err)
	}
	if err := limited.Derive("root", "two"); err != nil {
		t.Fatalf("second limited Derive failed: %v", err)
	}
	if err := limited.Derive("root", "three"); !errors.Is(err, impl.ErrProcessBudget) {
		t.Fatalf("budget error = %v, want ErrProcessBudget", err)
	}
	if stats := limited.Stats(); stats.Processes != 3 {
		t.Fatalf("Processes = %d, want 3", stats.Processes)
	}
}

func TestResetPrivilegedRestoresFixedMask(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.Derive("root", "child"); err != nil {
		t.Fatalf("Derive failed: %v", err)
	}
	if err := a.SetMask("child", 0); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	mask, err := a.ResetPrivileged("child")
	if err != nil || mask != 0o077 {
		t.Fatalf("ResetPrivileged = %04o/%v, want 0077", mask, err)
	}
	if current, ok := a.MaskOf("child"); !ok || current != 0o077 {
		t.Fatalf("child mask after reset = %04o/%v, want 0077", current, ok)
	}
	if parent, ok := a.MaskOf("root"); !ok || parent != 0o022 {
		t.Fatalf("root mask after reset = %04o/%v, want 0022", parent, ok)
	}
	if _, err := a.ResetPrivileged("ghost"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process reset error = %v, want ErrProcessNotFound", err)
	}
}

func TestRestrictedDirectoryRejectsWriteBits(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetMask("root", 0); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	if err := a.SetDefaultACL("dir-a", 0o777); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	if err := a.MarkRestricted("dir-a"); err != nil {
		t.Fatalf("MarkRestricted failed: %v", err)
	}
	if _, err := a.Create(impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "open", Mode: 0o666}); !errors.Is(err, impl.ErrRestrictedWrite) {
		t.Fatalf("restricted create error = %v, want ErrRestrictedWrite", err)
	}
	if stats := a.Stats(); stats.Created != 0 || stats.Rejected != 1 {
		t.Fatalf("stats after restricted rejection = %+v, want zero created and one rejected", stats)
	}
	file := mustCreate(t, a, impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "safe", Mode: 0o644})
	if file.FinalMode != 0o644 {
		t.Fatalf("safe FinalMode = %04o, want 0644", file.FinalMode)
	}
}

func TestRestrictedDirectoryRejectsOtherWrite(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetMask("root", 0); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	if err := a.SetDefaultACL("dir-a", 0o777); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	if err := a.MarkRestricted("dir-a"); err != nil {
		t.Fatalf("MarkRestricted failed: %v", err)
	}
	if _, err := a.Create(impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "shared", Mode: 0o606}); !errors.Is(err, impl.ErrRestrictedWrite) {
		t.Fatalf("other writable create error = %v, want ErrRestrictedWrite", err)
	}
}

func TestCreateRejectsEmptyFinalMode(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetMask("root", 0o777); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	if err := a.SetDefaultACL("dir-a", 0o777); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	if _, err := a.Create(impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "none", Mode: 0o700}); !errors.Is(err, impl.ErrEmptyMode) {
		t.Fatalf("empty mode error = %v, want ErrEmptyMode", err)
	}
	if stats := a.Stats(); stats.Created != 0 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want no created files and one rejection", stats)
	}
}

func TestConcurrentCreateUsesSingleSnapshot(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetMask("root", 0o022); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	if err := a.SetDefaultACL("dir-a", 0o755); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	modes := make(chan uint32, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			file, err := a.Create(impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "file", Mode: 0o777})
			errs <- err
			modes <- file.FinalMode
		}(i)
	}
	wg.Wait()
	close(errs)
	close(modes)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Create error = %v, want nil", err)
		}
	}
	for mode := range modes {
		if mode != 0o755 {
			t.Fatalf("concurrent FinalMode = %04o, want 0755", mode)
		}
	}
	if stats := a.Stats(); stats.Created != workers {
		t.Fatalf("Created = %d, want %d", stats.Created, workers)
	}
}

func TestSnapshotRestorePreservesMasksAndACL(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.SetMask("root", 0o027); err != nil {
		t.Fatalf("SetMask failed: %v", err)
	}
	if err := a.Derive("root", "child"); err != nil {
		t.Fatalf("Derive failed: %v", err)
	}
	if err := a.SetDefaultACL("dir-a", 0o640); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	if err := a.MarkRestricted("dir-a"); err != nil {
		t.Fatalf("MarkRestricted failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewUmaskCreationArbiter(impl.MaskConfig{PrivilegedMask: 0o077, MaxProcesses: 8})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if mask, ok := restored.MaskOf("child"); !ok || mask != 0o027 {
		t.Fatalf("restored child mask = %04o/%v, want 0027", mask, ok)
	}
	if acl, ok := restored.DefaultACL("dir-a"); !ok || acl != 0o640 {
		t.Fatalf("restored default = %04o/%v, want 0640", acl, ok)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	file, err := restored.Create(impl.CreateRequest{ProcessID: "child", DirID: "dir-a", Name: "x", Mode: 0o666})
	if err != nil {
		t.Fatalf("Create after restore failed: %v", err)
	}
	if file.FinalMode != 0o640 || file.Ordinal != 1 {
		t.Fatalf("restored creation = %+v, want mode 0640 and ordinal 1", file)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newUmaskArbiter(t)
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if mask, ok := a.MaskOf("root"); !ok || mask != 0o022 {
		t.Fatalf("root mask after bad restore = %04o/%v, want 0022", mask, ok)
	}
	if err := a.SetDefaultACL("dir-a", 0o777); err != nil {
		t.Fatalf("SetDefaultACL failed: %v", err)
	}
	file := mustCreate(t, a, impl.CreateRequest{ProcessID: "root", DirID: "dir-a", Name: "x", Mode: 0o666})
	if file.FinalMode != 0o644 {
		t.Fatalf("FinalMode after bad restore = %04o, want 0644", file.FinalMode)
	}
}
