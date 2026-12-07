package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-08"
)

func newSwapRegistry(cfg impl.SwapConfig) *impl.SwapAreaAdmission {
	return impl.NewSwapAreaAdmission(cfg)
}

func mustEnableSwap(t *testing.T, r *impl.SwapAreaAdmission, areaID, backingID string, priority, pages int, encrypted bool) impl.SwapArea {
	t.Helper()
	area, err := r.Enable(areaID, backingID, priority, pages, encrypted)
	if err != nil {
		t.Fatalf("Enable(%q, %q) failed: %v", areaID, backingID, err)
	}
	return area
}

func mustBeginSwapDisable(t *testing.T, r *impl.SwapAreaAdmission, areaID string, generation int) impl.DisablePlan {
	t.Helper()
	plan, err := r.BeginDisable(areaID, generation)
	if err != nil {
		t.Fatalf("BeginDisable(%q, %d) failed: %v", areaID, generation, err)
	}
	return plan
}

func TestEnableValidatesIdentifiersAndNumbers(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	if _, err := r.Enable("", "backing", 1, 10, true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank area error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Enable("area", "", 1, 10, true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank backing error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Enable("area", "backing", 0, 10, true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero priority error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Enable("area", "backing", 1, 0, true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero pages error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Enable("area", "backing", -1, 10, true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative priority error = %v, want ErrInvalidRequest", err)
	}
}

func TestEnableRejectsDuplicateAreaAndBacking(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	mustEnableSwap(t, r, "area-a", "backing-1", 1, 10, true)
	if _, err := r.Enable("area-a", "backing-2", 2, 10, true); !errors.Is(err, impl.ErrAreaExists) {
		t.Fatalf("duplicate area error = %v, want ErrAreaExists", err)
	}
	if _, err := r.Enable("area-b", "backing-1", 2, 10, true); !errors.Is(err, impl.ErrBackingExists) {
		t.Fatalf("duplicate backing error = %v, want ErrBackingExists", err)
	}
	if _, ok := r.State("area-b"); ok {
		t.Fatal("rejected duplicate left a registered area")
	}
	area, ok := r.LookupBacking("backing-1")
	if !ok || area.AreaID != "area-a" {
		t.Fatalf("LookupBacking = %+v/%v, want area-a", area, ok)
	}
}

func TestUnencryptedPolicyGate(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	if _, err := r.Enable("area-u", "backing-u", 1, 10, false); !errors.Is(err, impl.ErrUnencryptedDenied) {
		t.Fatalf("unencrypted enable error = %v, want ErrUnencryptedDenied", err)
	}
	if _, ok := r.LookupBacking("backing-u"); ok {
		t.Fatal("denied unencrypted area was still registered")
	}
	if err := r.SetPolicy(true); err != nil {
		t.Fatalf("SetPolicy(true) failed: %v", err)
	}
	mustEnableSwap(t, r, "area-u", "backing-u", 1, 10, false)
	if err := r.SetPolicy(false); err != nil {
		t.Fatalf("SetPolicy(false) failed: %v", err)
	}
	if area, ok := r.State("area-u"); !ok || area.State != impl.SwapStateEnabled {
		t.Fatalf("existing unencrypted area = %+v/%v, want it still enabled", area, ok)
	}
	if _, err := r.Enable("area-v", "backing-v", 2, 10, false); !errors.Is(err, impl.ErrUnencryptedDenied) {
		t.Fatalf("new unencrypted enable error = %v, want ErrUnencryptedDenied", err)
	}
}

func TestPriorityExclusiveAcrossEnabledAreas(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	mustEnableSwap(t, r, "area-a", "backing-a", 5, 10, true)
	if _, err := r.Enable("area-b", "backing-b", 5, 4, true); !errors.Is(err, impl.ErrPriorityConflict) {
		t.Fatalf("priority conflict error = %v, want ErrPriorityConflict", err)
	}
	if _, ok := r.State("area-b"); ok {
		t.Fatal("priority conflict still registered the area")
	}
	areaA, _ := r.State("area-a")
	if areaA.Priority != 5 {
		t.Fatalf("existing priority = %d, want 5", areaA.Priority)
	}
	if stats := r.Stats(); stats.Enabled != 1 {
		t.Fatalf("enabled areas = %d, want 1", stats.Enabled)
	}
	mustBeginSwapDisable(t, r, "area-a", 1)
	if pending, err := r.MigratePages("area-a", 1, "", 10); err != nil || pending != 0 {
		t.Fatalf("MigratePages = %d/%v, want all pages moved to memory", pending, err)
	}
	if err := r.FinishDisable("area-a", 1); err != nil {
		t.Fatalf("FinishDisable failed: %v", err)
	}
	if err := r.Reclaim("area-a"); err != nil {
		t.Fatalf("Reclaim failed: %v", err)
	}
	mustEnableSwap(t, r, "area-b", "backing-b", 5, 4, true)
}

func TestPageBudgetsCapped(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 2, MaxAreaPages: 100, MaxTotalPages: 150})
	mustEnableSwap(t, r, "area-a", "backing-a", 1, 100, true)
	if _, err := r.Enable("area-b", "backing-b", 2, 60, true); !errors.Is(err, impl.ErrBudgetExceeded) {
		t.Fatalf("total page budget error = %v, want ErrBudgetExceeded", err)
	}
	mustEnableSwap(t, r, "area-b", "backing-b", 2, 50, true)
	if _, err := r.Enable("area-c", "backing-c", 3, 1, true); !errors.Is(err, impl.ErrBudgetExceeded) {
		t.Fatalf("area count budget error = %v, want ErrBudgetExceeded", err)
	}
	if _, err := r.Enable("area-d", "backing-d", 4, 101, true); !errors.Is(err, impl.ErrBudgetExceeded) {
		t.Fatalf("single area page budget error = %v, want ErrBudgetExceeded", err)
	}
	if stats := r.Stats(); stats.Areas != 2 || stats.EnabledPages != 150 {
		t.Fatalf("stats = %+v, want two areas and 150 enabled pages", stats)
	}
}

func TestEnableGenerationAdvancesAfterReclaim(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	first := mustEnableSwap(t, r, "area-a", "backing-a", 1, 10, true)
	if first.Generation != 1 {
		t.Fatalf("first generation = %d, want 1", first.Generation)
	}
	mustBeginSwapDisable(t, r, "area-a", 1)
	if pending, err := r.MigratePages("area-a", 1, "", 10); err != nil || pending != 0 {
		t.Fatalf("MigratePages = %d/%v, want 0 pending", pending, err)
	}
	if err := r.FinishDisable("area-a", 1); err != nil {
		t.Fatalf("FinishDisable failed: %v", err)
	}
	if err := r.Reclaim("area-a"); err != nil {
		t.Fatalf("Reclaim failed: %v", err)
	}
	second := mustEnableSwap(t, r, "area-a", "backing-a", 7, 12, true)
	if second.Generation != 2 {
		t.Fatalf("generation after reclaim = %d, want 2", second.Generation)
	}
}

func TestDisableRequiresCompletedMigration(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	mustEnableSwap(t, r, "area-a", "backing-a", 1, 10, true)
	plan := mustBeginSwapDisable(t, r, "area-a", 1)
	if plan.PendingPages != 10 || plan.Generation != 1 {
		t.Fatalf("plan = %+v, want 10 pending pages at generation 1", plan)
	}
	if area, _ := r.State("area-a"); area.State != impl.SwapStateMigrating {
		t.Fatalf("state = %q, want %q", area.State, impl.SwapStateMigrating)
	}
	if err := r.FinishDisable("area-a", 1); !errors.Is(err, impl.ErrMigrationIncomplete) {
		t.Fatalf("early disable error = %v, want ErrMigrationIncomplete", err)
	}
	if area, _ := r.State("area-a"); area.State != impl.SwapStateMigrating || area.PendingPages != 10 {
		t.Fatalf("area after early disable = %+v, want migrating with 10 pending pages", area)
	}
	if pending, err := r.MigratePages("area-a", 1, "", 10); err != nil || pending != 0 {
		t.Fatalf("MigratePages = %d/%v, want 0 pending", pending, err)
	}
	if err := r.FinishDisable("area-a", 1); err != nil {
		t.Fatalf("FinishDisable failed: %v", err)
	}
	area, _ := r.State("area-a")
	if area.State != impl.SwapStateDisabled || area.Pages != 0 {
		t.Fatalf("area after disable = %+v, want disabled with zero pages", area)
	}
}

func TestMigrateMovesPagesToTarget(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	mustEnableSwap(t, r, "area-a", "backing-a", 1, 10, true)
	mustEnableSwap(t, r, "area-b", "backing-b", 2, 5, true)
	mustBeginSwapDisable(t, r, "area-a", 1)
	pending, err := r.MigratePages("area-a", 1, "area-b", 4)
	if err != nil || pending != 6 {
		t.Fatalf("MigratePages = %d/%v, want 6 pending pages", pending, err)
	}
	target, _ := r.State("area-b")
	if target.Pages != 9 {
		t.Fatalf("target pages = %d, want 9", target.Pages)
	}
	source, _ := r.State("area-a")
	if source.PendingPages != 6 {
		t.Fatalf("source pending pages = %d, want 6", source.PendingPages)
	}
	pending, err = r.MigratePages("area-a", 1, "area-b", 6)
	if err != nil || pending != 0 {
		t.Fatalf("second MigratePages = %d/%v, want 0 pending pages", pending, err)
	}
	target, _ = r.State("area-b")
	if target.Pages != 15 {
		t.Fatalf("target pages after second migration = %d, want 15", target.Pages)
	}
}

func TestMigrateRejectsBadTargetAndOverflow(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 12, MaxTotalPages: 100})
	mustEnableSwap(t, r, "area-a", "backing-a", 1, 10, true)
	mustEnableSwap(t, r, "area-b", "backing-b", 2, 5, true)
	mustBeginSwapDisable(t, r, "area-a", 1)
	if _, err := r.MigratePages("area-a", 1, "area-missing", 2); !errors.Is(err, impl.ErrAreaNotFound) {
		t.Fatalf("unknown target error = %v, want ErrAreaNotFound", err)
	}
	if _, err := r.MigratePages("area-a", 1, "", 11); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("over-pending migration error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.MigratePages("area-a", 1, "area-a", 2); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("self migration error = %v, want ErrInvalidState", err)
	}
	if _, err := r.MigratePages("area-a", 1, "area-b", 8); !errors.Is(err, impl.ErrBudgetExceeded) {
		t.Fatalf("target budget error = %v, want ErrBudgetExceeded", err)
	}
	source, _ := r.State("area-a")
	if source.PendingPages != 10 {
		t.Fatalf("source pending pages = %d, want 10 after rejected migrations", source.PendingPages)
	}
}

func TestMigrateToMemory(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	mustEnableSwap(t, r, "area-a", "backing-a", 1, 10, true)
	mustBeginSwapDisable(t, r, "area-a", 1)
	if pending, err := r.MigratePages("area-a", 1, "", 10); err != nil || pending != 0 {
		t.Fatalf("memory migration = %d/%v, want 0 pending pages", pending, err)
	}
	if err := r.FinishDisable("area-a", 1); err != nil {
		t.Fatalf("FinishDisable failed: %v", err)
	}
	if stats := r.Stats(); stats.Disabled != 1 || stats.Migrating != 0 || stats.Enabled != 0 {
		t.Fatalf("stats = %+v, want one disabled area", stats)
	}
}

func TestStaleGenerationRejected(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	mustEnableSwap(t, r, "area-a", "backing-a", 1, 10, true)
	mustBeginSwapDisable(t, r, "area-a", 1)
	if _, err := r.MigratePages("area-a", 2, "", 1); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale migration error = %v, want ErrStaleGeneration", err)
	}
	if err := r.FinishDisable("area-a", 2); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale disable error = %v, want ErrStaleGeneration", err)
	}
	area, _ := r.State("area-a")
	if area.State != impl.SwapStateMigrating || area.PendingPages != 10 {
		t.Fatalf("area after stale requests = %+v, want migrating with 10 pending pages", area)
	}
	if pending, err := r.MigratePages("area-a", 1, "", 10); err != nil || pending != 0 {
		t.Fatalf("current generation migration = %d/%v, want 0 pending pages", pending, err)
	}
	if err := r.FinishDisable("area-a", 1); err != nil {
		t.Fatalf("current generation disable failed: %v", err)
	}
}

func TestReclaimOnlyAfterDisabled(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	mustEnableSwap(t, r, "area-a", "backing-a", 3, 10, true)
	if err := r.Reclaim("area-a"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("reclaim enabled area error = %v, want ErrInvalidState", err)
	}
	mustBeginSwapDisable(t, r, "area-a", 1)
	if err := r.Reclaim("area-a"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("reclaim migrating area error = %v, want ErrInvalidState", err)
	}
	if pending, err := r.MigratePages("area-a", 1, "", 10); err != nil || pending != 0 {
		t.Fatalf("MigratePages = %d/%v, want 0 pending pages", pending, err)
	}
	if err := r.FinishDisable("area-a", 1); err != nil {
		t.Fatalf("FinishDisable failed: %v", err)
	}
	if err := r.Reclaim("area-a"); err != nil {
		t.Fatalf("Reclaim after disable failed: %v", err)
	}
	if _, ok := r.State("area-a"); ok {
		t.Fatal("reclaimed area is still registered")
	}
	if _, ok := r.LookupBacking("backing-a"); ok {
		t.Fatal("reclaimed backing is still registered")
	}
	if _, ok := r.LookupPriority(3); ok {
		t.Fatal("reclaimed priority is still occupied")
	}
	if stats := r.Stats(); stats.Areas != 0 {
		t.Fatalf("areas after reclaim = %d, want 0", stats.Areas)
	}
	again := mustEnableSwap(t, r, "area-a", "backing-a", 9, 3, true)
	if again.Generation != 2 {
		t.Fatalf("generation after reclaim = %d, want 2", again.Generation)
	}
}

func TestSnapshotRestorePreservesStateAndGeneration(t *testing.T) {
	cfg := impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400}
	r := newSwapRegistry(cfg)
	mustEnableSwap(t, r, "area-a", "backing-a", 1, 10, true)
	mustEnableSwap(t, r, "area-b", "backing-b", 2, 5, true)
	mustBeginSwapDisable(t, r, "area-a", 1)
	if pending, err := r.MigratePages("area-a", 1, "area-b", 3); err != nil || pending != 7 {
		t.Fatalf("MigratePages = %d/%v, want 7 pending pages", pending, err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSwapRegistry(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	source, ok := restored.State("area-a")
	if !ok || source.State != impl.SwapStateMigrating || source.PendingPages != 7 || source.Generation != 1 {
		t.Fatalf("restored source = %+v/%v, want migrating generation 1 with 7 pending pages", source, ok)
	}
	target, ok := restored.State("area-b")
	if !ok || target.Pages != 8 {
		t.Fatalf("restored target = %+v/%v, want 8 pages", target, ok)
	}
	if pending, err := restored.MigratePages("area-a", 1, "area-b", 2); err != nil || pending != 5 {
		t.Fatalf("migration after restore = %d/%v, want 5 pending pages", pending, err)
	}
	if err := restored.FinishDisable("area-a", 2); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale disable after restore error = %v, want ErrStaleGeneration", err)
	}
	if pending, err := restored.MigratePages("area-a", 1, "", 5); err != nil || pending != 0 {
		t.Fatalf("final migration = %d/%v, want 0 pending pages", pending, err)
	}
	if err := restored.FinishDisable("area-a", 1); err != nil {
		t.Fatalf("FinishDisable after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 4, MaxAreaPages: 100, MaxTotalPages: 400})
	mustEnableSwap(t, r, "area-a", "backing-a", 1, 10, true)
	before, _ := r.State("area-a")
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := r.State("area-a")
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatalf("area changed after rejected restore: %+v -> %+v", before, after)
	}
}

func TestConcurrentEnableSameBackingOnlyOneSucceeds(t *testing.T) {
	r := newSwapRegistry(impl.SwapConfig{MaxAreas: 8, MaxAreaPages: 100, MaxTotalPages: 400})
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, err := r.Enable(
				"area-"+string(rune('a'+index)),
				"shared-backing",
				index+1,
				1,
				true,
			)
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrBackingExists) {
			t.Fatalf("concurrent enable error = %v, want ErrBackingExists", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful enables = %d, want exactly 1", successes)
	}
	if stats := r.Stats(); stats.Areas != 1 {
		t.Fatalf("registered areas = %d, want 1", stats.Areas)
	}
}
