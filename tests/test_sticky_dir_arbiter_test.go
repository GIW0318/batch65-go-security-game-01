package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-06"
)

func newArbiter(maxSteps int) *impl.StickyDirArbiter {
	return impl.NewStickyDirArbiter(impl.ArbiterConfig{MaxAdjudicationSteps: maxSteps})
}

func mustDir(t *testing.T, a *impl.StickyDirArbiter, dirID, owner string, sticky bool) {
	t.Helper()
	if err := a.CreateDir(dirID, owner, sticky); err != nil {
		t.Fatalf("CreateDir(%q, %q, %v) failed: %v", dirID, owner, sticky, err)
	}
}

func mustEntry(t *testing.T, a *impl.StickyDirArbiter, dirID, name, owner string) {
	t.Helper()
	if err := a.PutEntry(dirID, name, owner); err != nil {
		t.Fatalf("PutEntry(%q, %q, %q) failed: %v", dirID, name, owner, err)
	}
}

func mustWritable(t *testing.T, a *impl.StickyDirArbiter, dirID, subjectID string, writable bool) {
	t.Helper()
	if err := a.SetWritable(dirID, subjectID, writable); err != nil {
		t.Fatalf("SetWritable(%q, %q, %v) failed: %v", dirID, subjectID, writable, err)
	}
}

func TestCreateDirValidatesAndRejectsDuplicates(t *testing.T) {
	a := newArbiter(0)
	if err := a.CreateDir(" ", "alice", false); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank directory error = %v, want ErrInvalidRequest", err)
	}
	if err := a.CreateDir("dir-a", " ", false); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank owner error = %v, want ErrInvalidRequest", err)
	}
	mustDir(t, a, "dir-a", "alice", false)
	if err := a.CreateDir("dir-a", "bob", true); !errors.Is(err, impl.ErrDirExists) {
		t.Fatalf("duplicate directory error = %v, want ErrDirExists", err)
	}
	if err := a.SetSticky("ghost", true); !errors.Is(err, impl.ErrDirNotFound) {
		t.Fatalf("unknown sticky error = %v, want ErrDirNotFound", err)
	}
	if err := a.SetWritable("ghost", "bob", true); !errors.Is(err, impl.ErrDirNotFound) {
		t.Fatalf("unknown writable directory error = %v, want ErrDirNotFound", err)
	}
	if err := a.SetWritable("dir-a", " ", true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	info, ok := a.Dir("dir-a")
	if !ok || info.Owner != "alice" || info.Sticky || info.Entries != 0 {
		t.Fatalf("directory = %+v/%v, want alice, no sticky marker and no entries", info, ok)
	}
}

func TestPutEntryValidatesAndRejectsDuplicates(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "dir-a", "alice", false)
	if err := a.PutEntry("dir-a", " ", "bob"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank entry name error = %v, want ErrInvalidRequest", err)
	}
	if err := a.PutEntry("dir-a", "file", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank entry owner error = %v, want ErrInvalidRequest", err)
	}
	mustEntry(t, a, "dir-a", "file", "bob")
	if err := a.PutEntry("dir-a", "file", "carol"); !errors.Is(err, impl.ErrEntryExists) {
		t.Fatalf("duplicate entry error = %v, want ErrEntryExists", err)
	}
	if err := a.PutSymlink("dir-a", "link", "bob", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank link target error = %v, want ErrInvalidRequest", err)
	}
	if err := a.PutSymlink("dir-a", "link", "bob", "/srv/target"); err != nil {
		t.Fatalf("PutSymlink failed: %v", err)
	}
	link, ok := a.Entry("dir-a", "link")
	if !ok || !link.Symlink || link.Target != "/srv/target" || link.Owner != "bob" {
		t.Fatalf("link = %+v/%v, want a symlink to /srv/target owned by bob", link, ok)
	}
	if _, ok := a.Entry("dir-a", "ghost"); ok {
		t.Fatal("Entry reported an unknown entry")
	}
}

func TestNonStickyDeleteRequiresWritePermission(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "dir-a", "alice", false)
	mustEntry(t, a, "dir-a", "file", "bob")
	if _, err := a.Delete(impl.Subject{ID: "carol"}, "dir-a", "file"); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("delete without write error = %v, want ErrDenied", err)
	}
	if _, ok := a.Entry("dir-a", "file"); !ok {
		t.Fatal("denied delete removed the entry")
	}
	if stats := a.Stats(); stats.Denials != 1 || stats.Deletes != 0 {
		t.Fatalf("stats after denial = %+v, want one denial", stats)
	}
	mustWritable(t, a, "dir-a", "carol", true)
	verdict, err := a.Delete(impl.Subject{ID: "carol"}, "dir-a", "file")
	if err != nil {
		t.Fatalf("permitted delete failed: %v", err)
	}
	if !verdict.Allowed || verdict.Steps != 1 {
		t.Fatalf("verdict = %+v, want one allowed step", verdict)
	}
	if _, ok := a.Entry("dir-a", "file"); ok {
		t.Fatal("permitted delete kept the entry")
	}
	if stats := a.Stats(); stats.Deletes != 1 || stats.Entries != 0 {
		t.Fatalf("stats after delete = %+v, want one delete and no entries", stats)
	}
}

func TestStickyDeleteAllowsDirOwner(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "dir-a", "alice", true)
	mustEntry(t, a, "dir-a", "file", "bob")
	verdict, err := a.Delete(impl.Subject{ID: "alice"}, "dir-a", "file")
	if err != nil {
		t.Fatalf("directory owner delete failed: %v", err)
	}
	if !verdict.Allowed || verdict.Steps != 1 {
		t.Fatalf("verdict = %+v, want one allowed step", verdict)
	}
	if _, ok := a.Entry("dir-a", "file"); ok {
		t.Fatal("directory owner delete kept the entry")
	}
}

func TestStickyDeleteAllowsEntryOwner(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "dir-a", "alice", true)
	mustEntry(t, a, "dir-a", "file", "bob")
	if _, err := a.Delete(impl.Subject{ID: "bob"}, "dir-a", "file"); err != nil {
		t.Fatalf("entry owner delete failed: %v", err)
	}
	if _, ok := a.Entry("dir-a", "file"); ok {
		t.Fatal("entry owner delete kept the entry")
	}
}

func TestStickyDeleteDeniesStranger(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "dir-a", "alice", true)
	mustEntry(t, a, "dir-a", "file", "bob")
	if _, err := a.Delete(impl.Subject{ID: "carol"}, "dir-a", "file"); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("stranger delete error = %v, want ErrDenied", err)
	}
	entry, ok := a.Entry("dir-a", "file")
	if !ok || entry.Owner != "bob" {
		t.Fatalf("entry after denial = %+v/%v, want bob's entry", entry, ok)
	}
	if info, ok := a.Dir("dir-a"); !ok || info.Owner != "alice" || !info.Sticky {
		t.Fatalf("directory after denial = %+v/%v, want alice's sticky directory", info, ok)
	}
	if stats := a.Stats(); stats.Denials != 1 {
		t.Fatalf("Denials = %d, want 1", stats.Denials)
	}
}

func TestPrivilegedRenamePreservesOwner(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "src", "alice", true)
	mustDir(t, a, "dst", "dave", true)
	if err := a.PutSymlink("src", "link", "bob", "/etc/conf"); err != nil {
		t.Fatalf("PutSymlink failed: %v", err)
	}
	verdict, err := a.Rename(impl.Subject{ID: "root", Privileged: true}, "src", "link", "dst", "moved")
	if err != nil {
		t.Fatalf("privileged rename failed: %v", err)
	}
	if !verdict.Allowed || verdict.Steps != 2 {
		t.Fatalf("verdict = %+v, want two allowed steps", verdict)
	}
	if _, ok := a.Entry("src", "link"); ok {
		t.Fatal("privileged rename kept the source entry")
	}
	moved, ok := a.Entry("dst", "moved")
	if !ok || moved.Owner != "bob" || !moved.Symlink || moved.Target != "/etc/conf" {
		t.Fatalf("moved entry = %+v/%v, want bob's symlink to /etc/conf", moved, ok)
	}
}

func TestRenameRejectsWhenSourceDenied(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "src", "alice", true)
	mustDir(t, a, "dst", "carol", false)
	mustEntry(t, a, "src", "file", "bob")
	mustWritable(t, a, "dst", "mallory", true)
	if _, err := a.Rename(impl.Subject{ID: "mallory"}, "src", "file", "dst", "new"); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("source denial error = %v, want ErrDenied", err)
	}
	if _, ok := a.Entry("src", "file"); !ok {
		t.Fatal("source denial removed the source entry")
	}
	if _, ok := a.Entry("dst", "new"); ok {
		t.Fatal("source denial created the target entry")
	}
}

func TestRenameRejectsWhenTargetNotWritable(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "src", "alice", false)
	mustDir(t, a, "dst", "carol", false)
	mustEntry(t, a, "src", "file", "bob")
	mustWritable(t, a, "src", "bob", true)
	mustWritable(t, a, "dst", "bob", false)
	if _, err := a.Rename(impl.Subject{ID: "bob"}, "src", "file", "dst", "new"); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("target denial error = %v, want ErrDenied", err)
	}
	if _, ok := a.Entry("src", "file"); !ok {
		t.Fatal("target denial removed the source entry")
	}
}

func TestRenameOverwriteAdjudicatesExistingEntry(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "src", "alice", false)
	mustDir(t, a, "dst", "dave", true)
	mustEntry(t, a, "src", "file", "bob")
	mustEntry(t, a, "dst", "old", "erin")
	mustWritable(t, a, "src", "bob", true)
	mustWritable(t, a, "src", "dave", true)
	mustWritable(t, a, "dst", "bob", true)
	mustWritable(t, a, "dst", "dave", true)
	if _, err := a.Rename(impl.Subject{ID: "bob"}, "src", "file", "dst", "new"); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("overwrite denial error = %v, want ErrDenied", err)
	}
	if _, ok := a.Entry("src", "file"); !ok {
		t.Fatal("overwrite denial removed the source entry")
	}
	if entry, ok := a.Entry("dst", "old"); !ok || entry.Owner != "erin" {
		t.Fatalf("overwrite denial changed the target = %+v/%v", entry, ok)
	}
	verdict, err := a.Rename(impl.Subject{ID: "dave"}, "src", "file", "dst", "new")
	if err != nil {
		t.Fatalf("owner overwrite failed: %v", err)
	}
	if !verdict.Allowed || verdict.Steps != 3 {
		t.Fatalf("verdict = %+v, want three allowed steps", verdict)
	}
	if _, ok := a.Entry("dst", "old"); ok {
		t.Fatal("overwrite kept the replaced entry")
	}
	moved, ok := a.Entry("dst", "new")
	if !ok || moved.Owner != "bob" {
		t.Fatalf("overwritten target = %+v/%v, want bob's entry", moved, ok)
	}
}

func TestRenameSuccessMovesEntry(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "src", "alice", false)
	mustDir(t, a, "dst", "carol", false)
	mustEntry(t, a, "src", "file", "bob")
	mustWritable(t, a, "src", "bob", true)
	mustWritable(t, a, "dst", "bob", true)
	verdict, err := a.Rename(impl.Subject{ID: "bob"}, "src", "file", "dst", "renamed")
	if err != nil {
		t.Fatalf("rename failed: %v", err)
	}
	if !verdict.Allowed || verdict.Steps != 2 {
		t.Fatalf("verdict = %+v, want two allowed steps", verdict)
	}
	if _, ok := a.Entry("src", "file"); ok {
		t.Fatal("rename kept the source entry")
	}
	moved, ok := a.Entry("dst", "renamed")
	if !ok || moved.Owner != "bob" || moved.Symlink {
		t.Fatalf("moved entry = %+v/%v, want bob's regular entry", moved, ok)
	}
	stats := a.Stats()
	if stats.Renames != 1 || stats.Entries != 1 {
		t.Fatalf("stats = %+v, want one rename and one entry", stats)
	}
	srcInfo, _ := a.Dir("src")
	dstInfo, _ := a.Dir("dst")
	if srcInfo.Entries != 0 || dstInfo.Entries != 1 {
		t.Fatalf("entry counts = %d/%d, want 0/1", srcInfo.Entries, dstInfo.Entries)
	}
}

func TestStepBudgetRejectsOverwriteRename(t *testing.T) {
	a := newArbiter(2)
	mustDir(t, a, "src", "alice", false)
	mustDir(t, a, "dst", "carol", false)
	mustEntry(t, a, "src", "file", "bob")
	mustEntry(t, a, "dst", "old", "erin")
	mustWritable(t, a, "src", "bob", true)
	mustWritable(t, a, "dst", "bob", true)
	if _, err := a.Rename(impl.Subject{ID: "bob"}, "src", "file", "dst", "new"); !errors.Is(err, impl.ErrStepBudget) {
		t.Fatalf("overwrite step budget error = %v, want ErrStepBudget", err)
	}
	if _, ok := a.Entry("src", "file"); !ok {
		t.Fatal("step budget rejection removed the source entry")
	}
	if _, ok := a.Entry("dst", "old"); !ok {
		t.Fatal("step budget rejection removed the target entry")
	}
	verdict, err := a.Rename(impl.Subject{ID: "bob"}, "src", "file", "dst", "fresh")
	if err != nil {
		t.Fatalf("rename without overwrite failed: %v", err)
	}
	if !verdict.Allowed || verdict.Steps != 2 {
		t.Fatalf("verdict = %+v, want two allowed steps", verdict)
	}
	if _, ok := a.Entry("dst", "fresh"); !ok {
		t.Fatal("rename without overwrite did not move the entry")
	}
	if _, ok := a.Entry("dst", "old"); !ok {
		t.Fatal("rename without overwrite removed the unrelated entry")
	}
}

func TestConcurrentRenamesKeepEntriesConsistent(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "src", "alice", false)
	mustDir(t, a, "dst", "carol", false)
	const workers = 16
	for i := 0; i < workers; i++ {
		mustEntry(t, a, "src", fmt.Sprintf("f-%d", i), "bob")
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := a.Rename(impl.Subject{ID: "root", Privileged: true}, "src", fmt.Sprintf("f-%d", n), "dst", fmt.Sprintf("m-%d", n))
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent rename error = %v, want nil", err)
	}
	srcInfo, _ := a.Dir("src")
	dstInfo, _ := a.Dir("dst")
	if srcInfo.Entries != 0 || dstInfo.Entries != workers {
		t.Fatalf("entry counts = %d/%d, want 0/%d", srcInfo.Entries, dstInfo.Entries, workers)
	}
	if stats := a.Stats(); stats.Renames != workers || stats.Entries != workers {
		t.Fatalf("stats = %+v, want %d renames", stats, workers)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "src", "alice", true)
	mustDir(t, a, "dst", "carol", false)
	mustEntry(t, a, "src", "file", "bob")
	mustEntry(t, a, "dst", "kept", "erin")
	mustWritable(t, a, "dst", "bob", true)
	if _, err := a.Delete(impl.Subject{ID: "bob"}, "dst", "kept"); err != nil {
		t.Fatalf("Delete before snapshot failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	srcInfo, ok := restored.Dir("src")
	if !ok || srcInfo.Owner != "alice" || !srcInfo.Sticky || srcInfo.Entries != 1 {
		t.Fatalf("restored source = %+v/%v, want alice's sticky directory with one entry", srcInfo, ok)
	}
	dstInfo, ok := restored.Dir("dst")
	if !ok || dstInfo.Owner != "carol" || dstInfo.Sticky {
		t.Fatalf("restored target = %+v/%v, want carol's non-sticky directory", dstInfo, ok)
	}
	entry, ok := restored.Entry("src", "file")
	if !ok || entry.Owner != "bob" {
		t.Fatalf("restored entry = %+v/%v, want bob's file", entry, ok)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	mustEntry(t, restored, "dst", "after", "bob")
	if _, err := restored.Delete(impl.Subject{ID: "bob"}, "dst", "after"); err != nil {
		t.Fatalf("delete after restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.Deletes != 2 {
		t.Fatalf("Deletes after restore = %d, want 2", stats.Deletes)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newArbiter(0)
	mustDir(t, a, "dir-a", "alice", true)
	mustEntry(t, a, "dir-a", "file", "bob")
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if info, ok := a.Dir("dir-a"); !ok || !info.Sticky || info.Entries != 1 {
		t.Fatalf("directory after bad restore = %+v/%v, want the sticky directory with one entry", info, ok)
	}
	mustWritable(t, a, "dir-a", "bob", true)
	if _, err := a.Delete(impl.Subject{ID: "bob"}, "dir-a", "file"); err != nil {
		t.Fatalf("delete after bad restore failed: %v", err)
	}
}
