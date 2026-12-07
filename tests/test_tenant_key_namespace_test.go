package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-12"
)

func newTenantNamespaces(max int) *impl.TenantKeyNamespace {
	return impl.NewTenantKeyNamespace(impl.NamespaceConfig{MaxHandlesPerTenant: max})
}

func mustTenant(t *testing.T, n *impl.TenantKeyNamespace, tenantID string) impl.TenantView {
	t.Helper()
	view, err := n.RegisterTenant(tenantID)
	if err != nil {
		t.Fatalf("RegisterTenant(%q) failed: %v", tenantID, err)
	}
	return view
}

func mustAssign(t *testing.T, n *impl.TenantKeyNamespace, tenantID, handle, keyID string) impl.HandleRef {
	t.Helper()
	ref, err := n.AssignHandle(tenantID, handle, keyID)
	if err != nil {
		t.Fatalf("AssignHandle(%q, %q) failed: %v", tenantID, handle, err)
	}
	return ref
}

func mustResolve(t *testing.T, n *impl.TenantKeyNamespace, contextTenantID string, ref impl.HandleRef) impl.KeyRef {
	t.Helper()
	resolved, err := n.ResolveHandle(contextTenantID, ref)
	if err != nil {
		t.Fatalf("ResolveHandle(%q, %+v) failed: %v", contextTenantID, ref, err)
	}
	return resolved
}

func TestRegisterTenantValidatesAndRejectsDuplicates(t *testing.T) {
	n := newTenantNamespaces(4)
	if _, err := n.RegisterTenant(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank tenant error = %v, want ErrInvalidRequest", err)
	}
	view := mustTenant(t, n, "tenant-a")
	if view.TenantID != "tenant-a" || view.Generation == 0 || view.Handles != 0 || view.Destroyed {
		t.Fatalf("tenant view = %+v, want a fresh live namespace", view)
	}
	if _, err := n.RegisterTenant("tenant-a"); !errors.Is(err, impl.ErrTenantExists) {
		t.Fatalf("duplicate tenant error = %v, want ErrTenantExists", err)
	}
	inspected, ok := n.InspectTenant("tenant-a")
	if !ok || inspected.Generation != view.Generation || inspected.Handles != 0 {
		t.Fatalf("Inspected tenant = %+v/%v, want generation %d", inspected, ok, view.Generation)
	}
	if stats := n.Stats(); stats.Tenants != 1 || stats.Handles != 0 {
		t.Fatalf("stats = %+v, want one tenant and no handles", stats)
	}
}

func TestAssignHandleAndResolve(t *testing.T) {
	n := newTenantNamespaces(4)
	view := mustTenant(t, n, "tenant-a")
	ref := mustAssign(t, n, "tenant-a", "handle-1", "key-1")
	if ref.TenantID != "tenant-a" || ref.TenantGeneration != view.Generation || ref.Handle != "handle-1" || ref.Revision <= 0 {
		t.Fatalf("handle ref = %+v, want a first handle for tenant-a", ref)
	}
	resolved := mustResolve(t, n, "tenant-a", ref)
	if resolved.KeyID != "key-1" || resolved.Handle != "handle-1" || resolved.Revision != ref.Revision {
		t.Fatalf("resolved key = %+v, want key-1 behind the handle", resolved)
	}
	if resolved.TenantID != "tenant-a" || resolved.TenantGeneration != view.Generation {
		t.Fatalf("resolved tenant = %s/%d, want tenant-a/%d", resolved.TenantID, resolved.TenantGeneration, view.Generation)
	}
	stats := n.Stats()
	if stats.Handles != 1 || stats.Resolutions != 1 || stats.Misses != 0 {
		t.Fatalf("stats = %+v, want one handle and one resolution", stats)
	}
}

func TestAssignHandleValidatesInput(t *testing.T) {
	n := newTenantNamespaces(4)
	if _, err := n.AssignHandle("", "handle-1", "key-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank tenant error = %v, want ErrInvalidRequest", err)
	}
	if _, err := n.AssignHandle("tenant-missing", "handle-1", "key-1"); !errors.Is(err, impl.ErrTenantNotFound) {
		t.Fatalf("unknown tenant error = %v, want ErrTenantNotFound", err)
	}
	mustTenant(t, n, "tenant-a")
	if _, err := n.AssignHandle("tenant-a", " ", "key-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank handle error = %v, want ErrInvalidRequest", err)
	}
	if _, err := n.AssignHandle("tenant-a", "handle-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank key error = %v, want ErrInvalidRequest", err)
	}
	if stats := n.Stats(); stats.Handles != 0 {
		t.Fatalf("handles = %d, want 0 after rejected assignments", stats.Handles)
	}
}

func TestDuplicateHandleIsRejected(t *testing.T) {
	n := newTenantNamespaces(4)
	mustTenant(t, n, "tenant-a")
	first := mustAssign(t, n, "tenant-a", "handle-1", "key-1")
	if _, err := n.AssignHandle("tenant-a", "handle-1", "key-2"); !errors.Is(err, impl.ErrHandleExists) {
		t.Fatalf("duplicate handle error = %v, want ErrHandleExists", err)
	}
	resolved := mustResolve(t, n, "tenant-a", first)
	if resolved.KeyID != "key-1" {
		t.Fatalf("resolved key = %q, want the original key-1", resolved.KeyID)
	}
	if stats := n.Stats(); stats.Handles != 1 || stats.Resolutions != 1 {
		t.Fatalf("stats = %+v, want one handle and one resolution", stats)
	}
}

func TestHandleBudgetPerTenant(t *testing.T) {
	n := newTenantNamespaces(1)
	mustTenant(t, n, "tenant-a")
	first := mustAssign(t, n, "tenant-a", "handle-1", "key-1")
	if _, err := n.AssignHandle("tenant-a", "handle-2", "key-2"); !errors.Is(err, impl.ErrHandleBudget) {
		t.Fatalf("over budget error = %v, want ErrHandleBudget", err)
	}
	if stats := n.Stats(); stats.Handles != 1 {
		t.Fatalf("handles = %d, want 1 at the budget", stats.Handles)
	}
	if resolved := mustResolve(t, n, "tenant-a", first); resolved.KeyID != "key-1" {
		t.Fatalf("resolved key = %q, want key-1", resolved.KeyID)
	}
	if err := n.RemoveHandle("tenant-a", "handle-1"); err != nil {
		t.Fatalf("RemoveHandle failed: %v", err)
	}
	second := mustAssign(t, n, "tenant-a", "handle-2", "key-2")
	if resolved := mustResolve(t, n, "tenant-a", second); resolved.KeyID != "key-2" {
		t.Fatalf("resolved key = %q, want key-2", resolved.KeyID)
	}
}

func TestSameHandleStringIsScopedPerTenant(t *testing.T) {
	n := newTenantNamespaces(4)
	viewA := mustTenant(t, n, "tenant-a")
	viewB := mustTenant(t, n, "tenant-b")
	refA := mustAssign(t, n, "tenant-a", "shared", "key-a")
	refB := mustAssign(t, n, "tenant-b", "shared", "key-b")
	if refA.TenantID != "tenant-a" || refB.TenantID != "tenant-b" {
		t.Fatalf("handle tenants = %q/%q, want tenant-a/tenant-b", refA.TenantID, refB.TenantID)
	}
	if refA.TenantGeneration != viewA.Generation || refB.TenantGeneration != viewB.Generation {
		t.Fatalf("handle generations = %d/%d, want %d/%d", refA.TenantGeneration, refB.TenantGeneration, viewA.Generation, viewB.Generation)
	}
	if got := mustResolve(t, n, "tenant-a", refA); got.KeyID != "key-a" {
		t.Fatalf("tenant-a key = %q, want key-a", got.KeyID)
	}
	if got := mustResolve(t, n, "tenant-b", refB); got.KeyID != "key-b" {
		t.Fatalf("tenant-b key = %q, want key-b", got.KeyID)
	}
	if stats := n.Stats(); stats.Handles != 2 || stats.Resolutions != 2 {
		t.Fatalf("stats = %+v, want two handles and two resolutions", stats)
	}
}

func TestRemoveHandleDropsReference(t *testing.T) {
	n := newTenantNamespaces(4)
	mustTenant(t, n, "tenant-a")
	old := mustAssign(t, n, "tenant-a", "handle-1", "key-a")
	if err := n.RemoveHandle("tenant-a", "handle-1"); err != nil {
		t.Fatalf("RemoveHandle failed: %v", err)
	}
	if _, err := n.ResolveHandle("tenant-a", old); !errors.Is(err, impl.ErrHandleNotFound) {
		t.Fatalf("removed handle error = %v, want ErrHandleNotFound", err)
	}
	if err := n.RemoveHandle("tenant-a", "handle-1"); !errors.Is(err, impl.ErrHandleNotFound) {
		t.Fatalf("second removal error = %v, want ErrHandleNotFound", err)
	}
	fresh := mustAssign(t, n, "tenant-a", "handle-1", "key-b")
	if got := mustResolve(t, n, "tenant-a", fresh); got.KeyID != "key-b" {
		t.Fatalf("reassigned handle key = %q, want key-b", got.KeyID)
	}
	stats := n.Stats()
	if stats.Handles != 1 || stats.Misses != 1 || stats.Resolutions != 1 {
		t.Fatalf("stats = %+v, want one miss and one resolution", stats)
	}
}

func TestResolveRejectsUnknownHandle(t *testing.T) {
	n := newTenantNamespaces(4)
	view := mustTenant(t, n, "tenant-a")
	ghost := impl.HandleRef{TenantID: "tenant-a", TenantGeneration: view.Generation, Handle: "handle-ghost", Revision: 1}
	if _, err := n.ResolveHandle("tenant-a", ghost); !errors.Is(err, impl.ErrHandleNotFound) {
		t.Fatalf("unknown handle error = %v, want ErrHandleNotFound", err)
	}
	if _, err := n.ResolveHandle("tenant-a", impl.HandleRef{}); !errors.Is(err, impl.ErrHandleNotFound) {
		t.Fatalf("zero handle error = %v, want ErrHandleNotFound", err)
	}
	if stats := n.Stats(); stats.Misses != 2 || stats.Resolutions != 0 {
		t.Fatalf("stats = %+v, want two misses", stats)
	}
}

func TestDestroyTenantMakesNamespaceUnresolvable(t *testing.T) {
	n := newTenantNamespaces(4)
	mustTenant(t, n, "tenant-a")
	ref := mustAssign(t, n, "tenant-a", "handle-1", "key-1")
	if err := n.DestroyTenant("tenant-a"); err != nil {
		t.Fatalf("DestroyTenant failed: %v", err)
	}
	if _, err := n.ResolveHandle("tenant-a", ref); !errors.Is(err, impl.ErrTenantNotFound) {
		t.Fatalf("destroyed tenant resolution error = %v, want ErrTenantNotFound", err)
	}
	if _, err := n.AssignHandle("tenant-a", "handle-2", "key-2"); !errors.Is(err, impl.ErrTenantNotFound) {
		t.Fatalf("destroyed tenant assignment error = %v, want ErrTenantNotFound", err)
	}
	view, ok := n.InspectTenant("tenant-a")
	if !ok || !view.Destroyed || view.Handles != 0 {
		t.Fatalf("inspected destroyed tenant = %+v/%v, want a destroyed view", view, ok)
	}
	stats := n.Stats()
	if stats.Tenants != 0 || stats.Destroyed != 1 || stats.Handles != 0 {
		t.Fatalf("stats = %+v, want no live tenants and one tombstone", stats)
	}
}

func TestReregisterDestroyedTenantGetsFreshGeneration(t *testing.T) {
	n := newTenantNamespaces(4)
	first := mustTenant(t, n, "tenant-a")
	if err := n.DestroyTenant("tenant-a"); err != nil {
		t.Fatalf("DestroyTenant failed: %v", err)
	}
	second := mustTenant(t, n, "tenant-a")
	if second.Generation <= first.Generation {
		t.Fatalf("second generation = %d, want greater than %d", second.Generation, first.Generation)
	}
	if second.Handles != 0 || second.Destroyed {
		t.Fatalf("second view = %+v, want a fresh namespace", second)
	}
	ref := mustAssign(t, n, "tenant-a", "handle-1", "key-1")
	if ref.TenantGeneration != second.Generation {
		t.Fatalf("handle generation = %d, want %d", ref.TenantGeneration, second.Generation)
	}
	if got := mustResolve(t, n, "tenant-a", ref); got.KeyID != "key-1" {
		t.Fatalf("resolved key = %q, want key-1", got.KeyID)
	}
	stats := n.Stats()
	if stats.Tenants != 1 || stats.Destroyed != 1 || stats.Handles != 1 {
		t.Fatalf("stats = %+v, want one live tenant, one tombstone and one handle", stats)
	}
}

func TestRotateTenantAdvancesGeneration(t *testing.T) {
	n := newTenantNamespaces(4)
	first := mustTenant(t, n, "tenant-a")
	mustAssign(t, n, "tenant-a", "handle-1", "key-1")
	generation, err := n.RotateTenant("tenant-a")
	if err != nil {
		t.Fatalf("RotateTenant failed: %v", err)
	}
	if generation <= first.Generation {
		t.Fatalf("rotated generation = %d, want greater than %d", generation, first.Generation)
	}
	ref := mustAssign(t, n, "tenant-a", "handle-1", "key-2")
	if ref.TenantGeneration != generation {
		t.Fatalf("handle generation after rotation = %d, want %d", ref.TenantGeneration, generation)
	}
	if got := mustResolve(t, n, "tenant-a", ref); got.KeyID != "key-2" {
		t.Fatalf("resolved key after rotation = %q, want key-2", got.KeyID)
	}
	view, ok := n.InspectTenant("tenant-a")
	if !ok || view.Generation != generation || view.Handles != 1 {
		t.Fatalf("inspected tenant = %+v/%v, want generation %d with one handle", view, ok, generation)
	}
}

func TestResolveRequiresLiveContextTenant(t *testing.T) {
	n := newTenantNamespaces(4)
	mustTenant(t, n, "tenant-a")
	ref := mustAssign(t, n, "tenant-a", "handle-1", "key-1")
	if _, err := n.ResolveHandle("tenant-ghost", ref); !errors.Is(err, impl.ErrTenantNotFound) {
		t.Fatalf("unknown context error = %v, want ErrTenantNotFound", err)
	}
	if _, err := n.ResolveHandle("", ref); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank context error = %v, want ErrInvalidRequest", err)
	}
}

func TestConcurrentAssignKeepsOneHandle(t *testing.T) {
	n := newTenantNamespaces(4)
	mustTenant(t, n, "tenant-a")
	type result struct {
		ref impl.HandleRef
		err error
	}
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan result, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			ref, err := n.AssignHandle("tenant-a", "shared", "key-"+string(rune('a'+index)))
			results <- result{ref: ref, err: err}
		}(i)
	}
	wg.Wait()
	close(results)
	var winner impl.HandleRef
	failures := 0
	for got := range results {
		if got.err == nil {
			if winner.Handle != "" {
				t.Fatalf("more than one concurrent assignment succeeded: %+v and %+v", winner, got.ref)
			}
			winner = got.ref
			continue
		}
		if !errors.Is(got.err, impl.ErrHandleExists) {
			t.Fatalf("concurrent assignment error = %v, want ErrHandleExists", got.err)
		}
		failures++
	}
	if winner.Handle == "" || failures != workers-1 {
		t.Fatalf("winner = %+v with %d failures, want one winner and %d failures", winner, failures, workers-1)
	}
	if stats := n.Stats(); stats.Handles != 1 {
		t.Fatalf("handles = %d, want 1", stats.Handles)
	}
	resolved := mustResolve(t, n, "tenant-a", winner)
	if resolved.KeyID == "" {
		t.Fatal("resolved winner returned an empty key")
	}
}

func TestSnapshotRestorePreservesNamespaces(t *testing.T) {
	n := newTenantNamespaces(4)
	viewA := mustTenant(t, n, "tenant-a")
	viewB := mustTenant(t, n, "tenant-b")
	refA1 := mustAssign(t, n, "tenant-a", "handle-1", "key-a1")
	refA2 := mustAssign(t, n, "tenant-a", "handle-2", "key-a2")
	refB := mustAssign(t, n, "tenant-b", "handle-1", "key-b1")
	data, err := n.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newTenantNamespaces(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != n.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), n.Config())
	}
	if restored.Stats() != n.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), n.Stats())
	}
	if got := mustResolve(t, restored, "tenant-a", refA1); got.KeyID != "key-a1" {
		t.Fatalf("restored key = %q, want key-a1", got.KeyID)
	}
	if got := mustResolve(t, restored, "tenant-a", refA2); got.KeyID != "key-a2" {
		t.Fatalf("restored key = %q, want key-a2", got.KeyID)
	}
	if got := mustResolve(t, restored, "tenant-b", refB); got.KeyID != "key-b1" {
		t.Fatalf("restored key = %q, want key-b1", got.KeyID)
	}
	viewC := mustTenant(t, restored, "tenant-c")
	if viewC.Generation <= viewB.Generation || viewC.Generation <= viewA.Generation {
		t.Fatalf("tenant-c generation = %d, want greater than %d and %d", viewC.Generation, viewA.Generation, viewB.Generation)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	n := newTenantNamespaces(4)
	mustTenant(t, n, "tenant-a")
	ref := mustAssign(t, n, "tenant-a", "handle-1", "key-1")
	if err := n.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := n.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := mustResolve(t, n, "tenant-a", ref); got.KeyID != "key-1" {
		t.Fatalf("resolved key after bad restore = %q, want key-1", got.KeyID)
	}
	if stats := n.Stats(); stats.Tenants != 1 || stats.Handles != 1 {
		t.Fatalf("stats after bad restore = %+v, want one tenant and one handle", stats)
	}
}
