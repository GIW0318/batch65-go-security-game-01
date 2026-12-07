package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-07"
)

func newFsGuard(cfg impl.FsErrorConfig) *impl.FsErrorDegradeGuard {
	return impl.NewFsErrorDegradeGuard(cfg)
}

func mustMount(t *testing.T, g *impl.FsErrorDegradeGuard, mountID string) {
	t.Helper()
	if err := g.Mount(mountID); err != nil {
		t.Fatalf("Mount(%q) failed: %v", mountID, err)
	}
}

func mustWriteToken(t *testing.T, g *impl.FsErrorDegradeGuard, mountID string) impl.WriteToken {
	t.Helper()
	token, err := g.OpenWrite(mountID)
	if err != nil {
		t.Fatalf("OpenWrite(%q) failed: %v", mountID, err)
	}
	return token
}

func mustRecordError(t *testing.T, g *impl.FsErrorDegradeGuard, mountID, category string) impl.ErrorCounters {
	t.Helper()
	counters, err := g.RecordError(mountID, category)
	if err != nil {
		t.Fatalf("RecordError(%q, %q) failed: %v", mountID, category, err)
	}
	return counters
}

func TestMountValidatesAndRejectsDuplicates(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 5, ErrorThreshold: 3, MaxErrorsPerWindow: 5, MaxDirtyPages: 4, MaxMounts: 1})
	if err := g.Mount(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank mount error = %v, want ErrInvalidRequest", err)
	}
	mustMount(t, g, "m1")
	if err := g.Mount("m1"); !errors.Is(err, impl.ErrMountExists) {
		t.Fatalf("duplicate mount error = %v, want ErrMountExists", err)
	}
	if err := g.Mount("m2"); !errors.Is(err, impl.ErrMountLimit) {
		t.Fatalf("over-limit mount error = %v, want ErrMountLimit", err)
	}
	if _, err := g.RecordError("m2", "meta"); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("unknown mount error = %v, want ErrMountNotFound", err)
	}
}

func TestErrorsBelowThresholdStayActive(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 3, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	first := mustRecordError(t, g, "m1", "meta")
	if first.Window != 1 || first.Total != 1 || first.ByCategory["meta"] != 1 {
		t.Fatalf("first counters = %+v, want one meta error in the first window", first)
	}
	second := mustRecordError(t, g, "m1", "meta")
	if second.Window != 2 || second.Total != 2 {
		t.Fatalf("second counters = %+v, want two meta errors", second)
	}
	status, ok := g.State("m1")
	if !ok {
		t.Fatal("State missed the registered mount")
	}
	if status.ReadOnly || status.Generation != 1 {
		t.Fatalf("status = %+v, want active generation 1", status)
	}
}

func TestThresholdSwitchesMountReadOnly(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 2, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	token := mustWriteToken(t, g, "m1")
	mustRecordError(t, g, "m1", "meta")
	mustRecordError(t, g, "m1", "meta")
	status, ok := g.State("m1")
	if !ok || !status.ReadOnly || status.Generation != 2 {
		t.Fatalf("status = %+v/%v, want read-only generation 2", status, ok)
	}
	if err := g.Write(token, 8); !errors.Is(err, impl.ErrReadOnly) {
		t.Fatalf("write after switch error = %v, want ErrReadOnly", err)
	}
	if err := g.ChangeMetadata("m1", "chmod"); !errors.Is(err, impl.ErrReadOnly) {
		t.Fatalf("metadata change after switch error = %v, want ErrReadOnly", err)
	}
	if _, err := g.OpenWrite("m1"); !errors.Is(err, impl.ErrReadOnly) {
		t.Fatalf("open write after switch error = %v, want ErrReadOnly", err)
	}
}

func TestReadOnlyStopsAccumulation(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 1, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	mustRecordError(t, g, "m1", "meta")
	before, ok := g.Counters("m1")
	if !ok {
		t.Fatal("Counters missed the registered mount")
	}
	if _, err := g.RecordError("m1", "meta"); !errors.Is(err, impl.ErrReadOnly) {
		t.Fatalf("record error in read-only state = %v, want ErrReadOnly", err)
	}
	after, _ := g.Counters("m1")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("counters changed in read-only state: %+v -> %+v", before, after)
	}
	status, _ := g.State("m1")
	if !status.ReadOnly {
		t.Fatal("mount left read-only without an explicit recovery")
	}
}

func TestWindowRollResetsWindowCount(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 2, ErrorThreshold: 3, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	mustRecordError(t, g, "m1", "meta")
	tick, err := g.AdvanceTick("m1")
	if err != nil || tick != 1 {
		t.Fatalf("first AdvanceTick = %d/%v, want tick 1", tick, err)
	}
	mustRecordError(t, g, "m1", "meta")
	tick, err = g.AdvanceTick("m1")
	if err != nil || tick != 0 {
		t.Fatalf("second AdvanceTick = %d/%v, want a fresh window at tick 0", tick, err)
	}
	counters := mustRecordError(t, g, "m1", "meta")
	if counters.Window != 1 || counters.Total != 3 {
		t.Fatalf("counters after roll = %+v, want window 1 and total 3", counters)
	}
	status, _ := g.State("m1")
	if status.ReadOnly {
		t.Fatal("window roll alone switched the mount to read-only")
	}
}

func TestSwitchTruncatesDirtyPagesAtCommitBoundary(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 1, MaxErrorsPerWindow: 10, MaxDirtyPages: 8, MaxMounts: 2})
	mustMount(t, g, "m1")
	if _, err := g.StageDirty("m1", "page-1"); err != nil {
		t.Fatalf("stage page-1 failed: %v", err)
	}
	if _, err := g.StageDirty("m1", "page-2"); err != nil {
		t.Fatalf("stage page-2 failed: %v", err)
	}
	committed, err := g.Commit("m1")
	if err != nil || committed != 2 {
		t.Fatalf("Commit = %d/%v, want two committed pages", committed, err)
	}
	for _, pageID := range []string{"page-3", "page-4", "page-5"} {
		if _, err := g.StageDirty("m1", pageID); err != nil {
			t.Fatalf("stage %s failed: %v", pageID, err)
		}
	}
	mustRecordError(t, g, "m1", "meta")
	status, _ := g.State("m1")
	if status.CommittedPages != 2 || status.DirtyPages != 0 || status.DiscardedPages != 3 {
		t.Fatalf("status after switch = %+v, want 2 committed, 0 dirty and 3 discarded", status)
	}
}

func TestDirtyPageBudgetCapped(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 3, MaxErrorsPerWindow: 10, MaxDirtyPages: 2, MaxMounts: 2})
	mustMount(t, g, "m1")
	if _, err := g.StageDirty("m1", "page-1"); err != nil {
		t.Fatalf("stage page-1 failed: %v", err)
	}
	if _, err := g.StageDirty("m1", "page-2"); err != nil {
		t.Fatalf("stage page-2 failed: %v", err)
	}
	if _, err := g.StageDirty("m1", "page-3"); !errors.Is(err, impl.ErrDirtyBudget) {
		t.Fatalf("third stage error = %v, want ErrDirtyBudget", err)
	}
	if _, err := g.StageDirty("m1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank page error = %v, want ErrInvalidRequest", err)
	}
	status, _ := g.State("m1")
	if status.DirtyPages != 2 {
		t.Fatalf("dirty pages = %d, want 2", status.DirtyPages)
	}
}

func TestRecoveryRequiresCredential(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 1, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	mustRecordError(t, g, "m1", "meta")
	if err := g.RequestRecovery("m1", impl.RecoveryCredential{}); !errors.Is(err, impl.ErrRecoveryDenied) {
		t.Fatalf("empty credential error = %v, want ErrRecoveryDenied", err)
	}
	if err := g.RequestRecovery("m1", impl.RecoveryCredential{Issuer: "audit", Generation: 1}); !errors.Is(err, impl.ErrRecoveryDenied) {
		t.Fatalf("stale credential error = %v, want ErrRecoveryDenied", err)
	}
	status, _ := g.State("m1")
	if !status.ReadOnly || status.Generation != 2 {
		t.Fatalf("status after denied recoveries = %+v, want read-only generation 2", status)
	}
}

func TestRecoveryRestoresActiveAndClearsCounters(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 2, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	mustRecordError(t, g, "m1", "meta")
	mustRecordError(t, g, "m1", "meta")
	if err := g.RequestRecovery("m1", impl.RecoveryCredential{Issuer: "audit", Generation: 9}); err != nil {
		t.Fatalf("valid recovery failed: %v", err)
	}
	status, _ := g.State("m1")
	if status.ReadOnly || status.Generation != 3 {
		t.Fatalf("status after recovery = %+v, want active generation 3", status)
	}
	counters, _ := g.Counters("m1")
	if counters.Total != 0 || counters.Window != 0 || counters.Dropped != 0 || len(counters.ByCategory) != 0 {
		t.Fatalf("counters after recovery = %+v, want all zero", counters)
	}
	token := mustWriteToken(t, g, "m1")
	if err := g.Write(token, 16); err != nil {
		t.Fatalf("write after recovery failed: %v", err)
	}
}

func TestRecoveryOnActiveMountRejected(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 3, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	if err := g.RequestRecovery("m1", impl.RecoveryCredential{Issuer: "audit", Generation: 9}); !errors.Is(err, impl.ErrNotReadOnly) {
		t.Fatalf("recovery on active mount error = %v, want ErrNotReadOnly", err)
	}
	status, _ := g.State("m1")
	if status.ReadOnly || status.Generation != 1 {
		t.Fatalf("status after rejected recovery = %+v, want active generation 1", status)
	}
}

func TestInvalidInputsRejected(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 3, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	if _, err := g.RecordError(" ", "meta"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank mount error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.RecordError("m1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank category error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.AdvanceTick(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank tick mount error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.StageDirty("m1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank page error = %v, want ErrInvalidRequest", err)
	}
	if _, ok := g.State("missing"); ok {
		t.Fatal("State reported an unknown mount")
	}
	if _, ok := g.Counters("missing"); ok {
		t.Fatal("Counters reported an unknown mount")
	}
}

func TestSnapshotRestorePreservesReadOnlyState(t *testing.T) {
	cfg := impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 1, MaxErrorsPerWindow: 10, MaxDirtyPages: 8, MaxMounts: 2}
	g := newFsGuard(cfg)
	mustMount(t, g, "m1")
	if _, err := g.StageDirty("m1", "page-1"); err != nil {
		t.Fatalf("stage page-1 failed: %v", err)
	}
	if _, err := g.StageDirty("m1", "page-2"); err != nil {
		t.Fatalf("stage page-2 failed: %v", err)
	}
	if _, err := g.Commit("m1"); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if _, err := g.StageDirty("m1", "page-3"); err != nil {
		t.Fatalf("stage page-3 failed: %v", err)
	}
	mustRecordError(t, g, "m1", "meta")
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newFsGuard(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	status, ok := restored.State("m1")
	if !ok || !status.ReadOnly || status.Generation != 2 {
		t.Fatalf("restored status = %+v/%v, want read-only generation 2", status, ok)
	}
	if status.CommittedPages != 2 || status.DiscardedPages != 1 {
		t.Fatalf("restored pages = %+v, want 2 committed and 1 discarded", status)
	}
	if _, err := restored.OpenWrite("m1"); !errors.Is(err, impl.ErrReadOnly) {
		t.Fatalf("open write after restore error = %v, want ErrReadOnly", err)
	}
	if err := restored.RequestRecovery("m1", impl.RecoveryCredential{Issuer: "audit", Generation: 7}); err != nil {
		t.Fatalf("recovery after restore failed: %v", err)
	}
	token := mustWriteToken(t, restored, "m1")
	if err := restored.Write(token, 4); err != nil {
		t.Fatalf("write after restored recovery failed: %v", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 3, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	mustRecordError(t, g, "m1", "meta")
	beforeStatus, _ := g.State("m1")
	beforeCounters, _ := g.Counters("m1")
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	afterStatus, _ := g.State("m1")
	afterCounters, _ := g.Counters("m1")
	if !reflect.DeepEqual(beforeStatus, afterStatus) || !reflect.DeepEqual(beforeCounters, afterCounters) {
		t.Fatalf("state changed after a rejected restore: %+v/%+v -> %+v/%+v", beforeStatus, beforeCounters, afterStatus, afterCounters)
	}
}

func TestConcurrentWritesRespectReadOnlySwitch(t *testing.T) {
	g := newFsGuard(impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 1, MaxErrorsPerWindow: 10, MaxDirtyPages: 4, MaxMounts: 2})
	mustMount(t, g, "m1")
	token := mustWriteToken(t, g, "m1")
	const writers = 16
	var wg sync.WaitGroup
	results := make(chan error, writers+1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err := g.RecordError("m1", "io")
		results <- err
	}()
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- g.Write(token, 4)
		}()
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil && !errors.Is(err, impl.ErrReadOnly) {
			t.Fatalf("concurrent write error = %v, want nil or ErrReadOnly", err)
		}
	}
	status, _ := g.State("m1")
	if !status.ReadOnly {
		t.Fatal("mount stayed active after the threshold-triggering error")
	}
	if err := g.Write(token, 4); !errors.Is(err, impl.ErrReadOnly) {
		t.Fatalf("write after concurrent switch error = %v, want ErrReadOnly", err)
	}
}

func TestStatsAndConfigAggregate(t *testing.T) {
	cfg := impl.FsErrorConfig{WindowTicks: 10, ErrorThreshold: 2, MaxErrorsPerWindow: 10, MaxDirtyPages: 5, MaxMounts: 3}
	g := newFsGuard(cfg)
	mustMount(t, g, "m1")
	mustMount(t, g, "m2")
	mustRecordError(t, g, "m1", "meta")
	mustRecordError(t, g, "m2", "io")
	if _, err := g.StageDirty("m1", "page-1"); err != nil {
		t.Fatalf("stage page-1 failed: %v", err)
	}
	if _, err := g.Commit("m1"); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	mustRecordError(t, g, "m1", "meta")
	stats := g.Stats()
	if stats.Mounts != 2 || stats.ReadOnlyMounts != 1 || stats.TotalErrors != 3 || stats.DroppedErrors != 0 || stats.CommittedPages != 1 {
		t.Fatalf("stats = %+v, want 2 mounts, 1 read-only, 3 errors and 1 committed page", stats)
	}
	if g.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", g.Config(), cfg)
	}
}
