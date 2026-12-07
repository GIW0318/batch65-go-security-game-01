package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-10"
)

func newInodeFence(cfg impl.InodeConfig) *impl.InodeRecycleFence {
	return impl.NewInodeRecycleFence(cfg)
}

func mustAllocateInode(t *testing.T, f *impl.InodeRecycleFence, content string) impl.InodeHandle {
	t.Helper()
	handle, err := f.Allocate(content)
	if err != nil {
		t.Fatalf("Allocate(%q) failed: %v", content, err)
	}
	return handle
}

func mustLookupInode(t *testing.T, f *impl.InodeRecycleFence, number int) impl.Inode {
	t.Helper()
	inode, ok := f.Lookup(number)
	if !ok {
		t.Fatalf("Lookup(%d) missed the inode", number)
	}
	return inode
}

func mustOpenInode(t *testing.T, f *impl.InodeRecycleFence, handle impl.InodeHandle) impl.Inode {
	t.Helper()
	inode, err := f.Open(handle)
	if err != nil {
		t.Fatalf("Open(%+v) failed: %v", handle, err)
	}
	return inode
}

func TestAllocateValidatesAndAssignsNumbers(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 3, MaxGeneration: 100})
	if _, err := f.Allocate(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank content error = %v, want ErrInvalidRequest", err)
	}
	first := mustAllocateInode(t, f, "alpha")
	if first.Number != 1 || first.Generation != 1 {
		t.Fatalf("first handle = %+v, want number 1 generation 1", first)
	}
	second := mustAllocateInode(t, f, "beta")
	if second.Number != 2 {
		t.Fatalf("second handle = %+v, want number 2", second)
	}
	inode := mustLookupInode(t, f, 1)
	if inode.Content != "alpha" || inode.Links != 1 || inode.OpenRefs != 0 || inode.State != impl.InodeActive {
		t.Fatalf("first inode = %+v, want active content alpha with one link", inode)
	}
	stats := f.Stats()
	if stats.Inodes != 2 || stats.Active != 2 || stats.FreeNumbers != 0 {
		t.Fatalf("stats = %+v, want two active inodes and no free number", stats)
	}
}

func TestAllocateReusesFreeNumberWithNextGeneration(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 4, MaxGeneration: 100})
	first := mustAllocateInode(t, f, "alpha")
	mustAllocateInode(t, f, "beta")
	links, err := f.Unlink(first)
	if err != nil || links != 0 {
		t.Fatalf("Unlink = %d/%v, want zero links", links, err)
	}
	recycled, err := f.Reclaim(first.Number)
	if err != nil || !recycled {
		t.Fatalf("Reclaim = %v/%v, want the number recycled", recycled, err)
	}
	free := f.FreeNumbers()
	if len(free) != 1 || free[0] != 1 {
		t.Fatalf("free numbers = %v, want [1]", free)
	}
	again := mustAllocateInode(t, f, "gamma")
	if again.Number != 1 || again.Generation != 2 {
		t.Fatalf("reused handle = %+v, want number 1 generation 2", again)
	}
	inode := mustLookupInode(t, f, 1)
	if inode.Content != "gamma" || inode.Generation != 2 || inode.State != impl.InodeActive {
		t.Fatalf("reused inode = %+v, want generation 2 content gamma", inode)
	}
}

func TestOpenCloseTracksRefCounts(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 4, MaxGeneration: 100})
	handle := mustAllocateInode(t, f, "alpha")
	first := mustOpenInode(t, f, handle)
	if first.OpenRefs != 1 {
		t.Fatalf("first open refs = %d, want 1", first.OpenRefs)
	}
	second := mustOpenInode(t, f, handle)
	if second.OpenRefs != 2 {
		t.Fatalf("second open refs = %d, want 2", second.OpenRefs)
	}
	if err := f.Close(handle); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if inode := mustLookupInode(t, f, handle.Number); inode.OpenRefs != 1 {
		t.Fatalf("open refs after close = %d, want 1", inode.OpenRefs)
	}
	if err := f.Close(handle); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	if err := f.Close(handle); !errors.Is(err, impl.ErrInvalidHandle) {
		t.Fatalf("extra Close error = %v, want ErrInvalidHandle", err)
	}
}

func TestOpenRefLimitCapped(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 2, MaxInodes: 4, MaxGeneration: 100})
	handle := mustAllocateInode(t, f, "alpha")
	mustOpenInode(t, f, handle)
	mustOpenInode(t, f, handle)
	if _, err := f.Open(handle); !errors.Is(err, impl.ErrOpenRefLimit) {
		t.Fatalf("third Open error = %v, want ErrOpenRefLimit", err)
	}
	if inode := mustLookupInode(t, f, handle.Number); inode.OpenRefs != 2 {
		t.Fatalf("open refs = %d, want 2", inode.OpenRefs)
	}
	if err := f.Close(handle); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if err := f.Close(handle); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}

func TestUnlinkToZeroOrphansButPinsNumber(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 4, MaxGeneration: 100})
	first := mustAllocateInode(t, f, "alpha")
	mustOpenInode(t, f, first)
	links, err := f.Unlink(first)
	if err != nil || links != 0 {
		t.Fatalf("Unlink = %d/%v, want zero links", links, err)
	}
	inode := mustLookupInode(t, f, first.Number)
	if inode.State != impl.InodeOrphaned || inode.Links != 0 {
		t.Fatalf("orphaned inode = %+v, want state orphaned with zero links", inode)
	}
	second := mustAllocateInode(t, f, "second")
	if second.Number == first.Number {
		t.Fatalf("allocation reused the pinned number %d", first.Number)
	}
	content, err := f.Read(first)
	if err != nil || content != "alpha" {
		t.Fatalf("Read on orphaned inode = %q/%v, want alpha", content, err)
	}
	if err := f.Write(first, "updated"); err != nil {
		t.Fatalf("Write on orphaned inode failed: %v", err)
	}
	content, err = f.Read(first)
	if err != nil || content != "updated" {
		t.Fatalf("Read after write = %q/%v, want updated", content, err)
	}
}

func TestReclaimRequiresOrphanAndNoRefs(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 4, MaxGeneration: 100})
	handle := mustAllocateInode(t, f, "alpha")
	if _, err := f.Reclaim(handle.Number); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("reclaim active inode error = %v, want ErrInvalidState", err)
	}
	mustOpenInode(t, f, handle)
	if links, err := f.Unlink(handle); err != nil || links != 0 {
		t.Fatalf("Unlink = %d/%v, want zero links", links, err)
	}
	if _, err := f.Reclaim(handle.Number); !errors.Is(err, impl.ErrInodeInUse) {
		t.Fatalf("reclaim with open refs error = %v, want ErrInodeInUse", err)
	}
	if err := f.Close(handle); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	recycled, err := f.Reclaim(handle.Number)
	if err != nil || !recycled {
		t.Fatalf("Reclaim = %v/%v, want the inode recycled", recycled, err)
	}
	if inode := mustLookupInode(t, f, handle.Number); inode.State != impl.InodeRecycled {
		t.Fatalf("state after reclaim = %q, want %q", inode.State, impl.InodeRecycled)
	}
	free := f.FreeNumbers()
	if len(free) != 1 || free[0] != handle.Number {
		t.Fatalf("free numbers = %v, want [%d]", free, handle.Number)
	}
}

func TestReadWriteOnRecycledNodeRejected(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 4, MaxGeneration: 100})
	handle := mustAllocateInode(t, f, "alpha")
	if links, err := f.Unlink(handle); err != nil || links != 0 {
		t.Fatalf("Unlink = %d/%v, want zero links", links, err)
	}
	if recycled, err := f.Reclaim(handle.Number); err != nil || !recycled {
		t.Fatalf("Reclaim = %v/%v, want the inode recycled", recycled, err)
	}
	if _, err := f.Read(handle); !errors.Is(err, impl.ErrInodeRecycled) {
		t.Fatalf("Read on recycled inode error = %v, want ErrInodeRecycled", err)
	}
	if err := f.Write(handle, "x"); !errors.Is(err, impl.ErrInodeRecycled) {
		t.Fatalf("Write on recycled inode error = %v, want ErrInodeRecycled", err)
	}
	if _, err := f.Open(handle); !errors.Is(err, impl.ErrInodeRecycled) {
		t.Fatalf("Open on recycled inode error = %v, want ErrInodeRecycled", err)
	}
}

func TestStaleGenerationRejected(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 4, MaxGeneration: 100})
	first := mustAllocateInode(t, f, "one")
	if links, err := f.Unlink(first); err != nil || links != 0 {
		t.Fatalf("Unlink = %d/%v, want zero links", links, err)
	}
	if recycled, err := f.Reclaim(first.Number); err != nil || !recycled {
		t.Fatalf("Reclaim = %v/%v, want the inode recycled", recycled, err)
	}
	second := mustAllocateInode(t, f, "two")
	if second.Number != first.Number || second.Generation != 2 {
		t.Fatalf("second handle = %+v, want the same number at generation 2", second)
	}
	if _, err := f.Read(first); !errors.Is(err, impl.ErrStaleHandle) {
		t.Fatalf("stale Read error = %v, want ErrStaleHandle", err)
	}
	if err := f.Write(first, "x"); !errors.Is(err, impl.ErrStaleHandle) {
		t.Fatalf("stale Write error = %v, want ErrStaleHandle", err)
	}
	if _, err := f.Open(first); !errors.Is(err, impl.ErrStaleHandle) {
		t.Fatalf("stale Open error = %v, want ErrStaleHandle", err)
	}
	content, err := f.Read(second)
	if err != nil || content != "two" {
		t.Fatalf("Read on current generation = %q/%v, want two", content, err)
	}
}

func TestLinkIncrementsOnActiveNode(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 4, MaxGeneration: 100})
	handle := mustAllocateInode(t, f, "alpha")
	links, err := f.Link(handle)
	if err != nil || links != 2 {
		t.Fatalf("first Link = %d/%v, want 2", links, err)
	}
	links, err = f.Link(handle)
	if err != nil || links != 3 {
		t.Fatalf("second Link = %d/%v, want 3", links, err)
	}
	links, err = f.Unlink(handle)
	if err != nil || links != 2 {
		t.Fatalf("first Unlink = %d/%v, want 2", links, err)
	}
	links, err = f.Unlink(handle)
	if err != nil || links != 1 {
		t.Fatalf("second Unlink = %d/%v, want 1", links, err)
	}
	inode := mustLookupInode(t, f, handle.Number)
	if inode.State != impl.InodeActive || inode.Links != 1 {
		t.Fatalf("inode = %+v, want active with one link", inode)
	}
}

func TestFreeSetBudgetRetainsNumbers(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 1, MaxOpenRefs: 4, MaxInodes: 8, MaxGeneration: 100})
	handles := []impl.InodeHandle{
		mustAllocateInode(t, f, "a"),
		mustAllocateInode(t, f, "b"),
		mustAllocateInode(t, f, "c"),
	}
	for _, handle := range handles {
		if links, err := f.Unlink(handle); err != nil || links != 0 {
			t.Fatalf("Unlink(%+v) = %d/%v, want zero links", handle, links, err)
		}
		if recycled, err := f.Reclaim(handle.Number); err != nil || !recycled {
			t.Fatalf("Reclaim(%d) = %v/%v, want recycled", handle.Number, recycled, err)
		}
	}
	free := f.FreeNumbers()
	if len(free) != 1 || free[0] != 1 {
		t.Fatalf("free numbers = %v, want [1]", free)
	}
	stats := f.Stats()
	if stats.Retained != 2 || stats.FreeNumbers != 1 || stats.Recycled != 3 {
		t.Fatalf("stats = %+v, want 2 retained, 1 free and 3 recycled", stats)
	}
}

func TestSnapshotRestorePreservesGenerations(t *testing.T) {
	cfg := impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 8, MaxGeneration: 100}
	f := newInodeFence(cfg)
	first := mustAllocateInode(t, f, "one")
	if links, err := f.Unlink(first); err != nil || links != 0 {
		t.Fatalf("Unlink = %d/%v, want zero links", links, err)
	}
	if recycled, err := f.Reclaim(first.Number); err != nil || !recycled {
		t.Fatalf("Reclaim = %v/%v, want recycled", recycled, err)
	}
	second := mustAllocateInode(t, f, "two")
	if second.Generation != 2 {
		t.Fatalf("second generation = %d, want 2", second.Generation)
	}
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newInodeFence(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, err := restored.Read(first); !errors.Is(err, impl.ErrStaleHandle) {
		t.Fatalf("stale read after restore error = %v, want ErrStaleHandle", err)
	}
	content, err := restored.Read(second)
	if err != nil || content != "two" {
		t.Fatalf("current read after restore = %q/%v, want two", content, err)
	}
	if links, err := restored.Unlink(second); err != nil || links != 0 {
		t.Fatalf("restored Unlink = %d/%v, want zero links", links, err)
	}
	if recycled, err := restored.Reclaim(second.Number); err != nil || !recycled {
		t.Fatalf("restored Reclaim = %v/%v, want recycled", recycled, err)
	}
	third := mustAllocateInode(t, restored, "three")
	if third.Number != second.Number || third.Generation != 3 {
		t.Fatalf("third handle = %+v, want number %d generation 3", third, second.Number)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 4, MaxGeneration: 100})
	handle := mustAllocateInode(t, f, "alpha")
	before := mustLookupInode(t, f, handle.Number)
	if err := f.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := f.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	after := mustLookupInode(t, f, handle.Number)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("inode changed after rejected restore: %+v -> %+v", before, after)
	}
}

func TestStatsAggregatesStates(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 8, MaxGeneration: 100})
	first := mustAllocateInode(t, f, "a")
	second := mustAllocateInode(t, f, "b")
	third := mustAllocateInode(t, f, "c")
	if links, err := f.Unlink(second); err != nil || links != 0 {
		t.Fatalf("Unlink(second) = %d/%v, want zero links", links, err)
	}
	if links, err := f.Unlink(third); err != nil || links != 0 {
		t.Fatalf("Unlink(third) = %d/%v, want zero links", links, err)
	}
	if recycled, err := f.Reclaim(third.Number); err != nil || !recycled {
		t.Fatalf("Reclaim(third) = %v/%v, want recycled", recycled, err)
	}
	mustOpenInode(t, f, first)
	stats := f.Stats()
	if stats.Inodes != 3 || stats.Active != 1 || stats.Orphaned != 1 || stats.Recycled != 1 {
		t.Fatalf("stats = %+v, want one active, one orphaned and one recycled", stats)
	}
	if stats.FreeNumbers != 1 || stats.OpenRefs != 1 || stats.Retained != 0 {
		t.Fatalf("stats = %+v, want one free number, one open ref and no retained number", stats)
	}
}

func TestUnknownAndInvalidHandles(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 4, MaxInodes: 4, MaxGeneration: 100})
	handle := mustAllocateInode(t, f, "alpha")
	if _, err := f.Read(impl.InodeHandle{}); !errors.Is(err, impl.ErrInvalidHandle) {
		t.Fatalf("zero handle error = %v, want ErrInvalidHandle", err)
	}
	if _, err := f.Read(impl.InodeHandle{Number: 99, Generation: 1}); !errors.Is(err, impl.ErrInodeNotFound) {
		t.Fatalf("unknown inode error = %v, want ErrInodeNotFound", err)
	}
	if _, err := f.Reclaim(99); !errors.Is(err, impl.ErrInodeNotFound) {
		t.Fatalf("unknown reclaim error = %v, want ErrInodeNotFound", err)
	}
	if err := f.Write(handle, " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank content error = %v, want ErrInvalidRequest", err)
	}
}

func TestConcurrentOpenClose(t *testing.T) {
	f := newInodeFence(impl.InodeConfig{MaxFreeNumbers: 4, MaxOpenRefs: 32, MaxInodes: 4, MaxGeneration: 100})
	handle := mustAllocateInode(t, f, "alpha")
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.Open(handle); err != nil {
				results <- err
				return
			}
			results <- f.Close(handle)
		}()
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatalf("concurrent open/close error = %v, want nil", err)
		}
	}
	if inode := mustLookupInode(t, f, handle.Number); inode.OpenRefs != 0 {
		t.Fatalf("open refs = %d, want 0", inode.OpenRefs)
	}
}
