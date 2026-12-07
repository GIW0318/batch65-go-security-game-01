package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-03"
)

func newLazyWarden(t *testing.T, records, refs int) *impl.LazyUnmountWarden {
	t.Helper()
	return impl.NewLazyUnmountWarden(impl.LazyConfig{MaxDetachRecords: records, MaxRefsPerObject: refs})
}

func mustMount(t *testing.T, w *impl.LazyUnmountWarden, path, deviceID string) impl.MountInfo {
	t.Helper()
	if err := w.SetParentWritable(path, true); err != nil {
		t.Fatalf("SetParentWritable(%q) failed: %v", path, err)
	}
	mount, err := w.Mount(path, deviceID)
	if err != nil {
		t.Fatalf("Mount(%q, %q) failed: %v", path, deviceID, err)
	}
	return mount
}

func mustOpen(t *testing.T, w *impl.LazyUnmountWarden, path, handleID string) impl.ObjectInfo {
	t.Helper()
	info, err := w.Open(path, handleID)
	if err != nil {
		t.Fatalf("Open(%q, %q) failed: %v", path, handleID, err)
	}
	return info
}

func mustUnmount(t *testing.T, w *impl.LazyUnmountWarden, path string) impl.UnmountRecord {
	t.Helper()
	record, err := w.LazyUnmount(path)
	if err != nil {
		t.Fatalf("LazyUnmount(%q) failed: %v", path, err)
	}
	return record
}

func TestMountAssignsDistinctObjectAndGeneration(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	first := mustMount(t, w, "/mnt/a", "dev-1")
	second := mustMount(t, w, "/mnt/b", "dev-1")
	if first.ObjectID == "" || second.ObjectID == "" {
		t.Fatalf("object ids = %q/%q, want non-empty", first.ObjectID, second.ObjectID)
	}
	if first.ObjectID == second.ObjectID {
		t.Fatalf("two mounts shared object id %q", first.ObjectID)
	}
	if first.Generation != 1 || second.Generation != 1 {
		t.Fatalf("generations = %d/%d, want 1/1", first.Generation, second.Generation)
	}
	if got, ok := w.MountAt("/mnt/a"); !ok || got.ObjectID != first.ObjectID {
		t.Fatalf("MountAt(/mnt/a) = %+v/%v, want %q", got, ok, first.ObjectID)
	}
	mustUnmount(t, w, "/mnt/a")
	if _, ok := w.MountAt("/mnt/a"); ok {
		t.Fatal("detached path is still visible")
	}
	if got, ok := w.MountAt("/mnt/b"); !ok || got.ObjectID != second.ObjectID {
		t.Fatalf("MountAt(/mnt/b) = %+v/%v, want %q", got, ok, second.ObjectID)
	}
	if stats := w.Stats(); stats.Mounts != 1 {
		t.Fatalf("Mounts = %d, want 1", stats.Mounts)
	}
}

func TestMountRejectsEmptyAndDuplicate(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	if _, err := w.Mount("", "dev-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank path error = %v, want ErrInvalidRequest", err)
	}
	if _, err := w.Mount("/mnt/a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank device error = %v, want ErrInvalidRequest", err)
	}
	mustMount(t, w, "/mnt/a", "dev-1")
	if _, err := w.Mount("/mnt/a", "dev-2"); !errors.Is(err, impl.ErrMountExists) {
		t.Fatalf("duplicate mount error = %v, want ErrMountExists", err)
	}
}

func TestLazyUnmountDetachesViewImmediately(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	mount := mustMount(t, w, "/mnt/a", "dev-1")
	opened := mustOpen(t, w, "/mnt/a", "h1")
	if opened.Refs != 1 || opened.ObjectID != mount.ObjectID {
		t.Fatalf("opened object = %+v, want one reference on %q", opened, mount.ObjectID)
	}
	record := mustUnmount(t, w, "/mnt/a")
	if !record.Detached || record.RecordID != 1 {
		t.Fatalf("record = %+v, want detached record 1", record)
	}
	if record.ObjectID != mount.ObjectID || record.Generation != 1 {
		t.Fatalf("record object = %+v, want %q generation 1", record, mount.ObjectID)
	}
	if _, ok := w.MountAt("/mnt/a"); ok {
		t.Fatal("mount is still visible after lazy unmount")
	}
	if size, err := w.Write("h1", 128); err != nil || size != 128 {
		t.Fatalf("Write after detach = %d/%v, want 128", size, err)
	}
	if size, err := w.Write("h1", 32); err != nil || size != 160 {
		t.Fatalf("second Write after detach = %d/%v, want 160", size, err)
	}
	info, ok := w.ObjectInfo(mount.ObjectID)
	if !ok || !info.Detached || info.Refs != 1 || info.Size != 160 {
		t.Fatalf("detached object = %+v/%v, want detached with one reference and size 160", info, ok)
	}
}

func TestLazyUnmountRequiresParentWritePermission(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	mustMount(t, w, "/mnt/a", "dev-1")
	if err := w.SetParentWritable("/mnt/a", false); err != nil {
		t.Fatalf("SetParentWritable failed: %v", err)
	}
	if _, err := w.LazyUnmount("/mnt/a"); !errors.Is(err, impl.ErrParentDenied) {
		t.Fatalf("denied unmount error = %v, want ErrParentDenied", err)
	}
	if _, ok := w.MountAt("/mnt/a"); !ok {
		t.Fatal("denied unmount removed the visible mount")
	}
	if stats := w.Stats(); stats.Records != 0 {
		t.Fatalf("Records = %d, want 0", stats.Records)
	}
}

func TestLazyUnmountRejectsLockedMount(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	mustMount(t, w, "/mnt/a", "dev-1")
	if err := w.Lock("/mnt/a"); err != nil {
		t.Fatalf("Lock failed: %v", err)
	}
	if info, ok := w.MountAt("/mnt/a"); !ok || !info.Locked {
		t.Fatalf("locked mount = %+v/%v, want Locked true", info, ok)
	}
	if _, err := w.LazyUnmount("/mnt/a"); !errors.Is(err, impl.ErrMountLocked) {
		t.Fatalf("locked unmount error = %v, want ErrMountLocked", err)
	}
	if err := w.Unlock("/mnt/a"); err != nil {
		t.Fatalf("Unlock failed: %v", err)
	}
	mustUnmount(t, w, "/mnt/a")
	if err := w.Lock("/mnt/a"); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("lock after detach error = %v, want ErrMountNotFound", err)
	}
}

func TestRepeatedLazyUnmountReturnsFirstRecord(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	mustMount(t, w, "/mnt/a", "dev-1")
	first := mustUnmount(t, w, "/mnt/a")
	second := mustUnmount(t, w, "/mnt/a")
	if second.RecordID != first.RecordID || second.ObjectID != first.ObjectID || second.Generation != first.Generation {
		t.Fatalf("second record = %+v, want the first %+v", second, first)
	}
	if records := w.Records(); len(records) != 1 || records[0].RecordID != first.RecordID {
		t.Fatalf("records = %+v, want exactly the first record", records)
	}
	if stats := w.Stats(); stats.Records != 1 {
		t.Fatalf("Records = %d, want 1", stats.Records)
	}
	if _, err := w.LazyUnmount("/mnt/never"); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("unmount of never mounted path error = %v, want ErrMountNotFound", err)
	}
}

func TestOpenAndWorkdirKeepObjectAlive(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	mount := mustMount(t, w, "/mnt/a", "dev-1")
	mustOpen(t, w, "/mnt/a", "h1")
	if err := w.EnterDir("/mnt/a", "proc-1"); err != nil {
		t.Fatalf("EnterDir failed: %v", err)
	}
	if info, ok := w.ObjectInfo(mount.ObjectID); !ok || info.Refs != 2 {
		t.Fatalf("object before detach = %+v/%v, want two references", info, ok)
	}
	mustUnmount(t, w, "/mnt/a")
	if err := w.Close("h1"); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	info, ok := w.ObjectInfo(mount.ObjectID)
	if !ok || info.Refs != 1 || info.PendingRelease || info.Reclaimed {
		t.Fatalf("object after close = %+v/%v, want one live reference", info, ok)
	}
	if err := w.LeaveDir("proc-1"); err != nil {
		t.Fatalf("LeaveDir failed: %v", err)
	}
	info, ok = w.ObjectInfo(mount.ObjectID)
	if !ok || info.Refs != 0 || !info.PendingRelease {
		t.Fatalf("object at zero refs = %+v/%v, want pending release", info, ok)
	}
	if reclaimed := w.Sweep(); reclaimed != 1 {
		t.Fatalf("Sweep = %d, want 1", reclaimed)
	}
	info, ok = w.ObjectInfo(mount.ObjectID)
	if !ok || !info.Reclaimed || info.PendingRelease || info.Refs != 0 {
		t.Fatalf("object after sweep = %+v/%v, want reclaimed", info, ok)
	}
	stats := w.Stats()
	if stats.Detached != 0 || stats.Pending != 0 || stats.Reclaimed != 1 || stats.Records != 1 {
		t.Fatalf("stats after sweep = %+v, want one reclaimed record", stats)
	}
}

func TestOpenRequiresVisibleMountAndUniqueHandle(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	if _, err := w.Open("/mnt/ghost", "h1"); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("open missing mount error = %v, want ErrMountNotFound", err)
	}
	mustMount(t, w, "/mnt/a", "dev-1")
	if _, err := w.Open("/mnt/a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank handle error = %v, want ErrInvalidRequest", err)
	}
	mustOpen(t, w, "/mnt/a", "h1")
	if _, err := w.Open("/mnt/a", "h1"); !errors.Is(err, impl.ErrHandleExists) {
		t.Fatalf("duplicate handle error = %v, want ErrHandleExists", err)
	}
}

func TestRefBudgetCapsHandlesPerObject(t *testing.T) {
	w := newLazyWarden(t, 8, 2)
	mount := mustMount(t, w, "/mnt/a", "dev-1")
	mustOpen(t, w, "/mnt/a", "h1")
	mustOpen(t, w, "/mnt/a", "h2")
	if _, err := w.Open("/mnt/a", "h3"); !errors.Is(err, impl.ErrRefBudget) {
		t.Fatalf("over budget error = %v, want ErrRefBudget", err)
	}
	if info, ok := w.ObjectInfo(mount.ObjectID); !ok || info.Refs != 2 {
		t.Fatalf("object refs = %+v/%v, want 2", info, ok)
	}
	if stats := w.Stats(); stats.Handles != 2 {
		t.Fatalf("Handles = %d, want 2", stats.Handles)
	}
}

func TestRecordBudgetCapsDetachRecords(t *testing.T) {
	w := newLazyWarden(t, 1, 8)
	mustMount(t, w, "/mnt/a", "dev-1")
	mustMount(t, w, "/mnt/b", "dev-2")
	mustUnmount(t, w, "/mnt/a")
	if _, err := w.LazyUnmount("/mnt/b"); !errors.Is(err, impl.ErrRecordBudget) {
		t.Fatalf("record budget error = %v, want ErrRecordBudget", err)
	}
	if _, ok := w.MountAt("/mnt/b"); !ok {
		t.Fatal("record budget rejection detached the mount")
	}
	if stats := w.Stats(); stats.Records != 1 || stats.Mounts != 1 {
		t.Fatalf("stats = %+v, want one record and one visible mount", stats)
	}
}

func TestCloseAndLeaveUnknownFail(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	mustMount(t, w, "/mnt/a", "dev-1")
	if err := w.Close("ghost"); !errors.Is(err, impl.ErrHandleNotFound) {
		t.Fatalf("unknown close error = %v, want ErrHandleNotFound", err)
	}
	if err := w.LeaveDir("ghost"); !errors.Is(err, impl.ErrWorkdirNotFound) {
		t.Fatalf("unknown leave error = %v, want ErrWorkdirNotFound", err)
	}
	if err := w.EnterDir("/mnt/ghost", "proc-1"); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("unknown workdir path error = %v, want ErrMountNotFound", err)
	}
	if err := w.EnterDir("/mnt/a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank process error = %v, want ErrInvalidRequest", err)
	}
}

func TestWorkdirRejectsDuplicateAndKeepsRef(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	mount := mustMount(t, w, "/mnt/a", "dev-1")
	if err := w.EnterDir("/mnt/a", "proc-1"); err != nil {
		t.Fatalf("EnterDir failed: %v", err)
	}
	if err := w.EnterDir("/mnt/a", "proc-1"); !errors.Is(err, impl.ErrWorkdirExists) {
		t.Fatalf("duplicate workdir error = %v, want ErrWorkdirExists", err)
	}
	if info, ok := w.ObjectInfo(mount.ObjectID); !ok || info.Refs != 1 {
		t.Fatalf("object refs = %+v/%v, want 1", info, ok)
	}
	if err := w.LeaveDir("proc-1"); err != nil {
		t.Fatalf("LeaveDir failed: %v", err)
	}
	if info, ok := w.ObjectInfo(mount.ObjectID); !ok || info.Refs != 0 || info.PendingRelease {
		t.Fatalf("object after leave = %+v/%v, want zero refs and no pending release", info, ok)
	}
}

func TestConcurrentOpenCloseKeepsRefCount(t *testing.T) {
	w := newLazyWarden(t, 8, 64)
	mount := mustMount(t, w, "/mnt/a", "dev-1")
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			handle := "h" + string(rune('a'+n))
			if _, err := w.Open("/mnt/a", handle); err != nil {
				errs <- err
				return
			}
			if err := w.Close(handle); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent open or close error = %v, want nil", err)
	}
	if info, ok := w.ObjectInfo(mount.ObjectID); !ok || info.Refs != 0 {
		t.Fatalf("object refs = %+v/%v, want 0", info, ok)
	}
	if stats := w.Stats(); stats.Handles != 0 {
		t.Fatalf("Handles = %d, want 0", stats.Handles)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	mustMount(t, w, "/mnt/a", "dev-1")
	other := mustMount(t, w, "/mnt/b", "dev-2")
	first := mustOpen(t, w, "/mnt/a", "h1")
	if err := w.EnterDir("/mnt/a", "proc-1"); err != nil {
		t.Fatalf("EnterDir failed: %v", err)
	}
	record := mustUnmount(t, w, "/mnt/a")
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLazyWarden(t, 8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got, ok := restored.MountAt("/mnt/b"); !ok || got.ObjectID != other.ObjectID {
		t.Fatalf("restored visible mount = %+v/%v, want %q", got, ok, other.ObjectID)
	}
	records := restored.Records()
	if len(records) != 1 || records[0].RecordID != record.RecordID || records[0].ObjectID != record.ObjectID {
		t.Fatalf("restored records = %+v, want %+v", records, record)
	}
	info, ok := restored.ObjectInfo(first.ObjectID)
	if !ok || !info.Detached || info.Refs != 2 {
		t.Fatalf("restored object = %+v/%v, want detached with two references", info, ok)
	}
	if size, err := restored.Write("h1", 64); err != nil || size != 64 {
		t.Fatalf("Write after restore = %d/%v, want 64", size, err)
	}
	if restored.Stats() != w.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), w.Stats())
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	w := newLazyWarden(t, 8, 8)
	mount := mustMount(t, w, "/mnt/a", "dev-1")
	if err := w.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got, ok := w.MountAt("/mnt/a"); !ok || got.ObjectID != mount.ObjectID {
		t.Fatalf("mount after bad restore = %+v/%v, want %q", got, ok, mount.ObjectID)
	}
	if stats := w.Stats(); stats.Records != 0 {
		t.Fatalf("Records after bad restore = %d, want 0", stats.Records)
	}
	mustUnmount(t, w, "/mnt/a")
}
