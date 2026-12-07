package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-12"
)

func newSetnsGuard(maxDepth, maxRefs, maxHandles int) *impl.SetnsAdmissionGuard {
	return impl.NewSetnsAdmissionGuard(impl.SetnsConfig{
		MaxOwnerDepth:       maxDepth,
		MaxRefsPerNamespace: maxRefs,
		MaxHandles:          maxHandles,
	})
}

func mustNamespace(t *testing.T, g *impl.SetnsAdmissionGuard, nsID, kind, owner string) impl.NamespaceInfo {
	t.Helper()
	info, err := g.CreateNamespace(nsID, kind, owner)
	if err != nil {
		t.Fatalf("CreateNamespace(%q, %q, %q) failed: %v", nsID, kind, owner, err)
	}
	return info
}

func mustHandle(t *testing.T, g *impl.SetnsAdmissionGuard, nsID string) impl.NamespaceHandle {
	t.Helper()
	h, err := g.OpenHandle(nsID)
	if err != nil {
		t.Fatalf("OpenHandle(%q) failed: %v", nsID, err)
	}
	return h
}

func mustJoin(t *testing.T, g *impl.SetnsAdmissionGuard, handleID, claim string) impl.AdmissionResult {
	t.Helper()
	res, err := g.Join(handleID, claim)
	if err != nil {
		t.Fatalf("Join(%q, %q) failed: %v", handleID, claim, err)
	}
	return res
}

func rootView() impl.ViewState {
	return impl.ViewState{Namespace: "root", Kind: impl.KindUser, Generation: 1, Valid: true}
}

func TestCreateNamespaceValidatesAndRejectsDuplicates(t *testing.T) {
	g := newSetnsGuard(4, 4, 8)
	if _, err := g.CreateNamespace(" ", impl.KindNet, "root"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank id error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.CreateNamespace("n1", "socket", "root"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.CreateNamespace("n1", impl.KindNet, ""); !errors.Is(err, impl.ErrOwnerRequired) {
		t.Fatalf("empty owner error = %v, want ErrOwnerRequired", err)
	}
	if _, err := g.CreateNamespace("n1", impl.KindNet, "ghost"); !errors.Is(err, impl.ErrOwnerUnknown) {
		t.Fatalf("unknown owner error = %v, want ErrOwnerUnknown", err)
	}
	u1 := mustNamespace(t, g, "u1", impl.KindUser, "root")
	if u1.Generation != 1 || u1.State != impl.StateActive || u1.Kind != impl.KindUser || u1.Owner != "root" {
		t.Fatalf("u1 = %+v, want an active user namespace under root", u1)
	}
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	if _, err := g.CreateNamespace("n1", impl.KindNet, "u1"); !errors.Is(err, impl.ErrNamespaceExists) {
		t.Fatalf("duplicate namespace error = %v, want ErrNamespaceExists", err)
	}
	if _, ok := g.Namespace("ghost"); ok {
		t.Fatal("Namespace reported a namespace that was never created")
	}
}

func TestCreateNamespaceEnforcesOwnerDepth(t *testing.T) {
	g := newSetnsGuard(2, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	if _, err := g.CreateNamespace("u2", impl.KindUser, "u1"); !errors.Is(err, impl.ErrDepthBudget) {
		t.Fatalf("depth three error = %v, want ErrDepthBudget", err)
	}
	if _, ok := g.Namespace("u2"); ok {
		t.Fatal("rejected namespace was still registered")
	}
	if _, err := g.CreateNamespace("n2", impl.KindNet, "u1"); err != nil {
		t.Fatalf("depth two namespace failed: %v", err)
	}
}

func TestOpenHandleBudgetAndGeneration(t *testing.T) {
	g := newSetnsGuard(4, 4, 2)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	first := mustHandle(t, g, "n1")
	if first.ID != "handle-1" || first.Generation != 1 || first.State != impl.StateValid {
		t.Fatalf("first handle = %+v, want handle-1 at generation 1 in valid state", first)
	}
	if first.Namespace != "n1" || first.Kind != impl.KindNet {
		t.Fatalf("first handle target = %+v, want n1 of kind net", first)
	}
	second := mustHandle(t, g, "n1")
	if second.ID != "handle-2" {
		t.Fatalf("second handle id = %q, want handle-2", second.ID)
	}
	if _, err := g.OpenHandle("n1"); !errors.Is(err, impl.ErrHandleBudget) {
		t.Fatalf("third handle error = %v, want ErrHandleBudget", err)
	}
	if _, err := g.OpenHandle("ghost"); !errors.Is(err, impl.ErrNamespaceUnknown) {
		t.Fatalf("unknown namespace handle error = %v, want ErrNamespaceUnknown", err)
	}
	if _, ok := g.Handle("handle-9"); ok {
		t.Fatal("Handle reported a handle that was never issued")
	}
}

func TestJoinRequiresCallerAndGrant(t *testing.T) {
	g := newSetnsGuard(4, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	h := mustHandle(t, g, "n1")
	if _, err := g.Join(h.ID, impl.KindNet); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("join without caller error = %v, want ErrInvalidRequest", err)
	}
	g.SetCaller("runner-1")
	if _, err := g.Join(h.ID, impl.KindNet); !errors.Is(err, impl.ErrNoGrant) {
		t.Fatalf("join without grant error = %v, want ErrNoGrant", err)
	}
	if view := g.View(); view != rootView() {
		t.Fatalf("view after refused joins = %+v, want %+v", view, rootView())
	}
	if stats := g.Stats(); stats.Joins != 0 || stats.Refusals != 2 || stats.Switches != 0 {
		t.Fatalf("stats after refused joins = %+v, want zero joins and two refusals", stats)
	}
	handle, ok := g.Handle(h.ID)
	if !ok || handle.State != impl.StateValid {
		t.Fatalf("handle after refused joins = %+v/%v, want a valid handle", handle, ok)
	}
}

func TestJoinRejectsKindMismatch(t *testing.T) {
	g := newSetnsGuard(4, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	h := mustHandle(t, g, "n1")
	g.SetCaller("runner-1")
	if err := g.AddManager("u1", "runner-1"); err != nil {
		t.Fatalf("AddManager failed: %v", err)
	}
	if _, err := g.Join(h.ID, impl.KindMount); !errors.Is(err, impl.ErrKindMismatch) {
		t.Fatalf("kind mismatch error = %v, want ErrKindMismatch", err)
	}
	if view := g.View(); view != rootView() {
		t.Fatalf("view after kind mismatch = %+v, want %+v", view, rootView())
	}
	if info, _ := g.Namespace("n1"); info.Refs != 0 {
		t.Fatalf("namespace refs after kind mismatch = %d, want 0", info.Refs)
	}
	if stats := g.Stats(); stats.Refusals != 1 || stats.Joins != 0 {
		t.Fatalf("stats after kind mismatch = %+v, want one refusal", stats)
	}
}

func TestJoinSwitchesViewAndCounts(t *testing.T) {
	g := newSetnsGuard(4, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	n1 := mustHandle(t, g, "n1")
	root := mustHandle(t, g, "root")
	g.SetCaller("runner-1")
	if err := g.AddManager("u1", "runner-1"); err != nil {
		t.Fatalf("AddManager(u1) failed: %v", err)
	}
	if err := g.AddManager("root", "runner-1"); err != nil {
		t.Fatalf("AddManager(root) failed: %v", err)
	}
	res := mustJoin(t, g, n1.ID, impl.KindNet)
	want := impl.ViewState{Namespace: "n1", Kind: impl.KindNet, Generation: 1, Valid: true}
	if !res.Accepted || !res.First || res.View != want {
		t.Fatalf("join result = %+v, want an accepted first switch to %+v", res, want)
	}
	if view := g.View(); view != want {
		t.Fatalf("view = %+v, want %+v", view, want)
	}
	if handle, _ := g.Handle(n1.ID); handle.State != impl.StateJoined {
		t.Fatalf("joined handle state = %q, want joined", handle.State)
	}
	if info, _ := g.Namespace("n1"); info.Refs != 1 {
		t.Fatalf("namespace refs = %d, want 1", info.Refs)
	}
	back := mustJoin(t, g, root.ID, impl.KindUser)
	if back.View != rootView() {
		t.Fatalf("view after rejoining root = %+v, want %+v", back.View, rootView())
	}
	stats := g.Stats()
	if stats.Joins != 2 || stats.Switches != 2 || stats.Refusals != 0 {
		t.Fatalf("stats after two joins = %+v, want two joins and two switches", stats)
	}
}

func TestJoinIdempotentReturnsFirstResult(t *testing.T) {
	g := newSetnsGuard(4, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	h := mustHandle(t, g, "n1")
	g.SetCaller("runner-1")
	if err := g.AddManager("u1", "runner-1"); err != nil {
		t.Fatalf("AddManager failed: %v", err)
	}
	first := mustJoin(t, g, h.ID, impl.KindNet)
	if !first.First {
		t.Fatal("first join did not report First")
	}
	if err := g.SetThreads(3); err != nil {
		t.Fatalf("SetThreads failed: %v", err)
	}
	again := mustJoin(t, g, h.ID, impl.KindNet)
	if again.First || !again.Accepted || again.View != first.View {
		t.Fatalf("repeat join = %+v, want the first view %+v without a new switch", again, first.View)
	}
	stats := g.Stats()
	if stats.Joins != 1 || stats.Switches != 1 || stats.Refusals != 0 {
		t.Fatalf("stats after repeat join = %+v, want a single join and switch", stats)
	}
	if info, _ := g.Namespace("n1"); info.Refs != 1 {
		t.Fatalf("namespace refs after repeat join = %d, want 1", info.Refs)
	}
}

func TestJoinAllowsDescendantAuthority(t *testing.T) {
	g := newSetnsGuard(5, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "u2", impl.KindUser, "u1")
	mustNamespace(t, g, "n9", impl.KindNet, "u2")
	netHandle := mustHandle(t, g, "n9")
	userHandle := mustHandle(t, g, "u2")
	g.SetCaller("runner-1")
	if err := g.AddManager("u1", "runner-1"); err != nil {
		t.Fatalf("AddManager failed: %v", err)
	}
	res := mustJoin(t, g, netHandle.ID, impl.KindNet)
	if res.View.Namespace != "n9" || res.View.Kind != impl.KindNet {
		t.Fatalf("descendant join view = %+v, want n9 of kind net", res.View)
	}
	res = mustJoin(t, g, userHandle.ID, impl.KindUser)
	if res.View.Namespace != "u2" || res.View.Kind != impl.KindUser {
		t.Fatalf("descendant user join view = %+v, want u2 of kind user", res.View)
	}
}

func TestJoinRefusedForMultiThreadedProcess(t *testing.T) {
	g := newSetnsGuard(4, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	first := mustHandle(t, g, "n1")
	second := mustHandle(t, g, "n1")
	g.SetCaller("runner-1")
	if err := g.AddManager("u1", "runner-1"); err != nil {
		t.Fatalf("AddManager failed: %v", err)
	}
	if err := g.SetThreads(2); err != nil {
		t.Fatalf("SetThreads(2) failed: %v", err)
	}
	if _, err := g.Join(first.ID, impl.KindNet); !errors.Is(err, impl.ErrMultiThreaded) {
		t.Fatalf("multi threaded join error = %v, want ErrMultiThreaded", err)
	}
	if _, err := g.Join(second.ID, impl.KindNet); !errors.Is(err, impl.ErrMultiThreaded) {
		t.Fatalf("second multi threaded join error = %v, want ErrMultiThreaded", err)
	}
	if view := g.View(); view != rootView() {
		t.Fatalf("view after multi threaded refusals = %+v, want %+v", view, rootView())
	}
	if stats := g.Stats(); stats.Refusals != 2 || stats.Switches != 0 {
		t.Fatalf("stats after multi threaded refusals = %+v, want two refusals", stats)
	}
	if err := g.SetThreads(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero thread count error = %v, want ErrInvalidRequest", err)
	}
	if err := g.SetThreads(1); err != nil {
		t.Fatalf("SetThreads(1) failed: %v", err)
	}
	if res := mustJoin(t, g, first.ID, impl.KindNet); !res.Accepted || !res.First {
		t.Fatalf("join after becoming single threaded = %+v, want an accepted first join", res)
	}
}

func TestRefBudgetAndRelease(t *testing.T) {
	g := newSetnsGuard(4, 1, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	first := mustHandle(t, g, "n1")
	second := mustHandle(t, g, "n1")
	g.SetCaller("runner-1")
	if err := g.AddManager("u1", "runner-1"); err != nil {
		t.Fatalf("AddManager failed: %v", err)
	}
	mustJoin(t, g, first.ID, impl.KindNet)
	if _, err := g.Join(second.ID, impl.KindNet); !errors.Is(err, impl.ErrRefBudget) {
		t.Fatalf("second join error = %v, want ErrRefBudget", err)
	}
	if stats := g.Stats(); stats.Switches != 1 || stats.Joins != 1 {
		t.Fatalf("stats at ref budget = %+v, want one switch", stats)
	}
	if err := g.Release(first.ID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if info, _ := g.Namespace("n1"); info.Refs != 0 {
		t.Fatalf("refs after release = %d, want 0", info.Refs)
	}
	if res := mustJoin(t, g, second.ID, impl.KindNet); !res.First {
		t.Fatalf("join after release = %+v, want a first join", res)
	}
	if stats := g.Stats(); stats.Switches != 2 {
		t.Fatalf("switches after second join = %d, want 2", stats.Switches)
	}
}

func TestDestroyRequiresIdleAndInvalidatesHandles(t *testing.T) {
	g := newSetnsGuard(5, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	joined := mustHandle(t, g, "n1")
	pending := mustHandle(t, g, "n1")
	g.SetCaller("runner-1")
	if err := g.AddManager("u1", "runner-1"); err != nil {
		t.Fatalf("AddManager failed: %v", err)
	}
	mustJoin(t, g, joined.ID, impl.KindNet)
	if err := g.DestroyNamespace("n1"); !errors.Is(err, impl.ErrNamespaceBusy) {
		t.Fatalf("destroy busy namespace error = %v, want ErrNamespaceBusy", err)
	}
	if err := g.DestroyNamespace("root"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("destroy root error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Release(joined.ID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if err := g.DestroyNamespace("n1"); err != nil {
		t.Fatalf("DestroyNamespace failed: %v", err)
	}
	info, ok := g.Namespace("n1")
	if !ok || info.State != impl.StateDying || info.Generation != 2 {
		t.Fatalf("destroyed namespace = %+v/%v, want dying generation 2", info, ok)
	}
	if handle, _ := g.Handle(pending.ID); handle.State != impl.StateStale {
		t.Fatalf("handle after destroy = %q, want stale", handle.State)
	}
	if _, err := g.Join(pending.ID, impl.KindNet); !errors.Is(err, impl.ErrHandleStale) {
		t.Fatalf("join stale handle error = %v, want ErrHandleStale", err)
	}
	if _, err := g.OpenHandle("n1"); !errors.Is(err, impl.ErrNamespaceDestroyed) {
		t.Fatalf("open on destroyed namespace error = %v, want ErrNamespaceDestroyed", err)
	}
	mustNamespace(t, g, "u2", impl.KindUser, "u1")
	if err := g.DestroyNamespace("u1"); !errors.Is(err, impl.ErrNamespaceBusy) {
		t.Fatalf("destroy namespace with active child error = %v, want ErrNamespaceBusy", err)
	}
	if err := g.DestroyNamespace("u2"); err != nil {
		t.Fatalf("destroy child failed: %v", err)
	}
	if err := g.DestroyNamespace("u1"); err != nil {
		t.Fatalf("destroy parent after child retired failed: %v", err)
	}
}

func TestCollectRemovesAndFrees(t *testing.T) {
	g := newSetnsGuard(4, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	if err := g.Collect("n1"); !errors.Is(err, impl.ErrNamespaceNotDestroyed) {
		t.Fatalf("collect active namespace error = %v, want ErrNamespaceNotDestroyed", err)
	}
	if err := g.DestroyNamespace("n1"); err != nil {
		t.Fatalf("DestroyNamespace failed: %v", err)
	}
	before := g.Stats()
	if err := g.Collect("n1"); err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if _, ok := g.Namespace("n1"); ok {
		t.Fatal("collected namespace is still visible")
	}
	if _, err := g.OpenHandle("n1"); !errors.Is(err, impl.ErrNamespaceUnknown) {
		t.Fatalf("open collected namespace error = %v, want ErrNamespaceUnknown", err)
	}
	if err := g.Collect("n1"); !errors.Is(err, impl.ErrNamespaceUnknown) {
		t.Fatalf("second collect error = %v, want ErrNamespaceUnknown", err)
	}
	after := g.Stats()
	if after.Namespaces != before.Namespaces-1 {
		t.Fatalf("namespaces after collect = %d, want %d", after.Namespaces, before.Namespaces-1)
	}
}

func TestReleaseValidHandleWithoutJoin(t *testing.T) {
	g := newSetnsGuard(4, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	h := mustHandle(t, g, "n1")
	if err := g.Release(h.ID); err != nil {
		t.Fatalf("Release of valid handle failed: %v", err)
	}
	if handle, _ := g.Handle(h.ID); handle.State != impl.StateStale {
		t.Fatalf("released handle state = %q, want stale", handle.State)
	}
	if info, _ := g.Namespace("n1"); info.Refs != 0 {
		t.Fatalf("refs after releasing an unjoined handle = %d, want 0", info.Refs)
	}
	if view := g.View(); view != rootView() {
		t.Fatalf("view after release = %+v, want %+v", view, rootView())
	}
	if err := g.Release(h.ID); !errors.Is(err, impl.ErrHandleStale) {
		t.Fatalf("second release error = %v, want ErrHandleStale", err)
	}
	if err := g.Release("handle-ghost"); !errors.Is(err, impl.ErrHandleUnknown) {
		t.Fatalf("unknown handle release error = %v, want ErrHandleUnknown", err)
	}
	if _, err := g.Join(h.ID, impl.KindNet); !errors.Is(err, impl.ErrHandleStale) {
		t.Fatalf("join released handle error = %v, want ErrHandleStale", err)
	}
}

func TestConcurrentJoinSwitchesOnce(t *testing.T) {
	g := newSetnsGuard(4, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	h := mustHandle(t, g, "n1")
	g.SetCaller("runner-1")
	if err := g.AddManager("u1", "runner-1"); err != nil {
		t.Fatalf("AddManager failed: %v", err)
	}

	const workers = 32
	var wg sync.WaitGroup
	results := make(chan impl.AdmissionResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := g.Join(h.ID, impl.KindNet)
			results <- res
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent join error = %v, want nil", err)
		}
	}
	want := impl.ViewState{Namespace: "n1", Kind: impl.KindNet, Generation: 1, Valid: true}
	firsts := 0
	seen := 0
	for res := range results {
		seen++
		if res.First {
			firsts++
		}
		if !res.Accepted || res.View != want {
			t.Fatalf("concurrent result = %+v, want accepted view %+v", res, want)
		}
	}
	if seen != workers {
		t.Fatalf("results = %d, want %d", seen, workers)
	}
	if firsts != 1 {
		t.Fatalf("first results = %d, want exactly 1", firsts)
	}
	stats := g.Stats()
	if stats.Joins != 1 || stats.Switches != 1 || stats.Refusals != 0 {
		t.Fatalf("stats after concurrent join = %+v, want one join and one switch", stats)
	}
	if info, _ := g.Namespace("n1"); info.Refs != 1 {
		t.Fatalf("refs after concurrent join = %d, want 1", info.Refs)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newSetnsGuard(5, 4, 8)
	mustNamespace(t, g, "u1", impl.KindUser, "root")
	mustNamespace(t, g, "n1", impl.KindNet, "u1")
	mustNamespace(t, g, "n2", impl.KindIPC, "u1")
	h := mustHandle(t, g, "n1")
	g.SetCaller("runner-1")
	if err := g.AddManager("u1", "runner-1"); err != nil {
		t.Fatalf("AddManager failed: %v", err)
	}
	if err := g.SetThreads(1); err != nil {
		t.Fatalf("SetThreads failed: %v", err)
	}
	mustJoin(t, g, h.ID, impl.KindNet)
	if err := g.DestroyNamespace("n2"); err != nil {
		t.Fatalf("DestroyNamespace failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSetnsAdmissionGuard(impl.SetnsConfig{MaxOwnerDepth: 1, MaxHandles: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if view := restored.View(); view != g.View() {
		t.Fatalf("restored view = %+v, want %+v", view, g.View())
	}
	if info, ok := restored.Namespace("n2"); !ok || info.State != impl.StateDying || info.Generation != 2 {
		t.Fatalf("restored retired namespace = %+v/%v, want dying generation 2", info, ok)
	}
	if handle, ok := restored.Handle(h.ID); !ok || handle.State != impl.StateJoined {
		t.Fatalf("restored handle = %+v/%v, want a joined handle", handle, ok)
	}
	again := mustJoin(t, restored, h.ID, impl.KindNet)
	if again.First || again.View != g.View() {
		t.Fatalf("join after restore = %+v, want the first view without a new switch", again)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if view := restored.View(); view != g.View() {
		t.Fatalf("view after bad restore = %+v, want %+v", view, g.View())
	}
	if again := mustJoin(t, restored, h.ID, impl.KindNet); again.First {
		t.Fatal("bad restore reset the joined handle")
	}
}
