package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-01"
)

func mustRuleset(t *testing.T, cfg impl.LandlockConfig) *impl.LandlockRulesetInheritance {
	t.Helper()
	x := impl.NewLandlockRulesetInheritance(cfg)
	if x == nil {
		t.Fatal("NewLandlockRulesetInheritance returned nil")
	}
	if err := x.SetNoNewPrivs(true); err != nil {
		t.Fatalf("SetNoNewPrivs(true) failed: %v", err)
	}
	return x
}

func mustLayer(t *testing.T, x *impl.LandlockRulesetInheritance, id string, handled impl.Access) impl.Layer {
	t.Helper()
	layer, err := x.InstallLayer(id, handled)
	if err != nil {
		t.Fatalf("InstallLayer(%q) failed: %v", id, err)
	}
	return layer
}

func mustRule(t *testing.T, x *impl.LandlockRulesetInheritance, layerID, p string, access impl.Access) {
	t.Helper()
	if err := x.AddPathRule(layerID, p, access); err != nil {
		t.Fatalf("AddPathRule(%q, %q) failed: %v", layerID, p, err)
	}
}

func mustApply(t *testing.T, x *impl.LandlockRulesetInheritance) {
	t.Helper()
	if _, err := x.Apply(); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
}

func TestInstallRequiresNoNewPrivs(t *testing.T) {
	x := impl.NewLandlockRulesetInheritance(impl.LandlockConfig{MaxLayers: 4, MaxRules: 8})
	if x.NoNewPrivs() {
		t.Fatal("NoNewPrivs() = true on a fresh ruleset")
	}
	if _, err := x.InstallLayer("base", impl.AccessReadFile); !errors.Is(err, impl.ErrNoNewPrivs) {
		t.Fatalf("InstallLayer without no_new_privs: got %v, want ErrNoNewPrivs", err)
	}
	if err := x.SetNoNewPrivs(true); err != nil {
		t.Fatalf("SetNoNewPrivs(true) failed: %v", err)
	}
	if !x.NoNewPrivs() {
		t.Fatal("NoNewPrivs() = false after enabling")
	}
	if err := x.SetNoNewPrivs(false); !errors.Is(err, impl.ErrPrivsLocked) {
		t.Fatalf("SetNoNewPrivs(false): got %v, want ErrPrivsLocked", err)
	}
	if !x.NoNewPrivs() {
		t.Fatal("NoNewPrivs() = false after a rejected clear")
	}
	if _, err := x.InstallLayer("base", impl.AccessReadFile); err != nil {
		t.Fatalf("InstallLayer after enabling no_new_privs failed: %v", err)
	}
}

func TestLayerHandledIntersectionNarrows(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 4, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile|impl.AccessWriteFile)
	mustRule(t, x, "base", "/data", impl.AccessReadFile|impl.AccessWriteFile)
	mustApply(t, x)

	mustLayer(t, x, "narrow", impl.AccessReadFile)
	mustRule(t, x, "narrow", "/data", impl.AccessReadFile)
	mustApply(t, x)

	if got, want := x.EffectiveHandled(), impl.AccessReadFile; got != want {
		t.Fatalf("EffectiveHandled() = %v, want %v", got, want)
	}
	if got, want := x.EffectiveAccess("/data/a.txt"), impl.AccessReadFile; got != want {
		t.Fatalf("EffectiveAccess(/data/a.txt) = %v, want %v", got, want)
	}
	if x.Allowed("/data/a.txt", impl.AccessWriteFile) {
		t.Fatal("write access survived a narrower second layer")
	}
	if !x.Allowed("/data/a.txt", impl.AccessReadFile) {
		t.Fatal("read access was lost by a narrower second layer")
	}
}

func TestWideningLayerRejected(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 4, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile)
	mustRule(t, x, "base", "/etc", impl.AccessReadFile)
	mustApply(t, x)

	before := x.EffectiveHandled()
	if _, err := x.InstallLayer("wide", impl.AccessReadFile|impl.AccessWriteFile); !errors.Is(err, impl.ErrWideningDenied) {
		t.Fatalf("InstallLayer widening: got %v, want ErrWideningDenied", err)
	}
	if got := x.EffectiveHandled(); got != before {
		t.Fatalf("effective handled changed after rejected widening: %v -> %v", before, got)
	}
	if got := len(x.Layers()); got != 1 {
		t.Fatalf("layer count = %d after rejected widening, want 1", got)
	}
	if x.Stats().Rejects == 0 {
		t.Fatal("Rejects counter did not record the rejected widening")
	}
}

func TestLongestPathRuleWins(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 2, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile|impl.AccessWriteFile|impl.AccessExecute)
	mustRule(t, x, "base", "/srv", impl.AccessReadFile|impl.AccessWriteFile)
	mustRule(t, x, "base", "/srv/bin", impl.AccessReadFile)
	mustApply(t, x)

	cases := []struct {
		path string
		want impl.Access
	}{
		{"/srv/bin/tool", impl.AccessReadFile},
		{"/srv/bin", impl.AccessReadFile},
		{"/srv/lib/cache", impl.AccessReadFile | impl.AccessWriteFile},
		{"/tmp/x", 0},
	}
	for _, tc := range cases {
		if got := x.EffectiveAccess(tc.path); got != tc.want {
			t.Fatalf("EffectiveAccess(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestParentDirectoryInheritanceAndBoundary(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 2, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile|impl.AccessExecute)
	mustRule(t, x, "base", "/", impl.AccessExecute)
	mustRule(t, x, "base", "/data", impl.AccessReadFile)
	mustApply(t, x)

	if got, want := x.EffectiveAccess("/data/sub/file"), impl.AccessReadFile; got != want {
		t.Fatalf("descendant access = %v, want %v", got, want)
	}
	if got, want := x.EffectiveAccess("/data"), impl.AccessReadFile; got != want {
		t.Fatalf("exact path access = %v, want %v", got, want)
	}
	if got, want := x.EffectiveAccess("/database/file"), impl.AccessExecute; got != want {
		t.Fatalf("boundary-sibling access = %v, want %v", got, want)
	}
	if got, want := x.EffectiveAccess("/datax"), impl.AccessExecute; got != want {
		t.Fatalf("prefix-only sibling access = %v, want %v", got, want)
	}
}

func TestEffectiveLayerDeleteRejected(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 4, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile)
	mustRule(t, x, "base", "/a", impl.AccessReadFile)
	mustApply(t, x)

	if err := x.DeleteLayer("base"); !errors.Is(err, impl.ErrLayerEffective) {
		t.Fatalf("DeleteLayer(effective): got %v, want ErrLayerEffective", err)
	}
	if got := len(x.Layers()); got != 1 {
		t.Fatalf("layer count = %d after rejected delete, want 1", got)
	}
	if got, want := x.EffectiveAccess("/a/b"), impl.AccessReadFile; got != want {
		t.Fatalf("effective access = %v after rejected delete, want %v", got, want)
	}

	mustLayer(t, x, "pending", impl.AccessReadFile)
	if err := x.DeleteLayer("pending"); err != nil {
		t.Fatalf("DeleteLayer(pending) failed: %v", err)
	}
	if _, ok := x.Layer("pending"); ok {
		t.Fatal("deleted pending layer is still present")
	}
	if got := len(x.Layers()); got != 1 {
		t.Fatalf("layer count = %d after deleting pending layer, want 1", got)
	}
}

func TestReplacePendingLayerNarrows(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 4, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile)
	mustRule(t, x, "base", "/etc", impl.AccessReadFile)
	mustApply(t, x)

	mustLayer(t, x, "candidate", impl.AccessReadFile)
	layer, err := x.ReplaceLayer("candidate", impl.AccessReadFile, []impl.PathRule{
		{Path: "/var/log", Access: impl.AccessReadFile},
	})
	if err != nil {
		t.Fatalf("ReplaceLayer(candidate) failed: %v", err)
	}
	if layer.Effective {
		t.Fatal("replaced pending layer became effective")
	}
	if len(layer.Rules) != 1 || layer.Rules[0].Path != "/var/log" {
		t.Fatalf("replaced rules = %+v, want exactly /var/log", layer.Rules)
	}

	if _, err := x.ReplaceLayer("candidate", impl.AccessReadFile|impl.AccessWriteFile, nil); !errors.Is(err, impl.ErrWideningDenied) {
		t.Fatalf("ReplaceLayer widening: got %v, want ErrWideningDenied", err)
	}
	if _, ok := x.Layer("candidate"); !ok {
		t.Fatal("candidate layer disappeared after rejected replacement")
	}
	if got := x.Layers()[1].Rules; len(got) != 1 || got[0].Path != "/var/log" {
		t.Fatalf("rules changed after rejected replacement: %+v", got)
	}
	if _, err := x.ReplaceLayer("base", impl.AccessReadFile, nil); !errors.Is(err, impl.ErrLayerEffective) {
		t.Fatalf("ReplaceLayer(effective): got %v, want ErrLayerEffective", err)
	}
}

func TestLayerLimitFailsClosed(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 2, MaxRules: 8})
	mustLayer(t, x, "one", impl.AccessReadFile)
	mustLayer(t, x, "two", impl.AccessReadFile)

	if _, err := x.InstallLayer("three", impl.AccessReadFile); !errors.Is(err, impl.ErrLayerLimit) {
		t.Fatalf("InstallLayer over MaxLayers: got %v, want ErrLayerLimit", err)
	}
	if got := len(x.Layers()); got != 2 {
		t.Fatalf("layer count = %d after limit rejection, want 2", got)
	}
}

func TestPathRuleLimitFailsClosed(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 3, MaxRules: 2})
	if err := x.AddPathRule("missing", "/a", impl.AccessReadFile); !errors.Is(err, impl.ErrUnknownLayer) {
		t.Fatalf("AddPathRule on missing layer: got %v, want ErrUnknownLayer", err)
	}

	mustLayer(t, x, "base", impl.AccessReadFile)
	mustRule(t, x, "base", "/a", impl.AccessReadFile)
	mustRule(t, x, "base", "/b", impl.AccessReadFile)

	if err := x.AddPathRule("base", "/c", impl.AccessReadFile); !errors.Is(err, impl.ErrRuleLimit) {
		t.Fatalf("AddPathRule over MaxRules: got %v, want ErrRuleLimit", err)
	}
	if got := x.Stats().Rules; got != 2 {
		t.Fatalf("rule count = %d after limit rejection, want 2", got)
	}
	layer, ok := x.Layer("base")
	if !ok {
		t.Fatal("base layer missing")
	}
	if len(layer.Rules) != 2 {
		t.Fatalf("base layer rules = %d, want 2", len(layer.Rules))
	}
}

func TestConcurrentSamePathInstall(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 2, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile|impl.AccessWriteFile)

	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	success, duplicate, other := 0, 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			err := x.AddPathRule("base", "/shared", impl.AccessReadFile)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, impl.ErrDuplicateRule):
				duplicate++
			default:
				other++
			}
		}()
	}
	close(start)
	wg.Wait()

	if success != 1 {
		t.Fatalf("successful concurrent installs = %d, want 1", success)
	}
	if duplicate != workers-1 {
		t.Fatalf("duplicate rejections = %d, want %d", duplicate, workers-1)
	}
	if other != 0 {
		t.Fatalf("unexpected concurrent install errors = %d, want 0", other)
	}
	if got := x.Stats().Rules; got != 1 {
		t.Fatalf("rule count = %d after concurrent install, want 1", got)
	}
}

func TestForkInheritsIndependentStack(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 4, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile|impl.AccessWriteFile)
	mustRule(t, x, "base", "/data", impl.AccessReadFile|impl.AccessWriteFile)
	mustApply(t, x)

	child := x.Fork()
	if child == nil {
		t.Fatal("Fork returned nil")
	}
	if !child.NoNewPrivs() {
		t.Fatal("child lost no_new_privs")
	}
	if got, want := child.EffectiveAccess("/data/file"), impl.AccessReadFile|impl.AccessWriteFile; got != want {
		t.Fatalf("child effective access = %v, want %v", got, want)
	}
	if got := len(child.Layers()); got != 1 {
		t.Fatalf("child layer count = %d, want 1", got)
	}

	mustLayer(t, child, "child-only", impl.AccessReadFile)
	mustRule(t, child, "child-only", "/data", impl.AccessReadFile)
	mustApply(t, child)
	if got, want := child.EffectiveHandled(), impl.AccessReadFile; got != want {
		t.Fatalf("child effective handled = %v, want %v", got, want)
	}
	if got, want := x.EffectiveHandled(), impl.AccessReadFile|impl.AccessWriteFile; got != want {
		t.Fatalf("parent effective handled = %v after child change, want %v", got, want)
	}
	if got := len(x.Layers()); got != 1 {
		t.Fatalf("parent layer count = %d after child change, want 1", got)
	}
	if got := x.Stats().Inherits; got != 1 {
		t.Fatalf("parent Inherits = %d, want 1", got)
	}
}

func TestExecPreservesNoNewPrivsAndLayering(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 4, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile|impl.AccessWriteFile)
	mustRule(t, x, "base", "/work", impl.AccessReadFile|impl.AccessWriteFile)
	mustApply(t, x)
	before := x.EffectiveAccess("/work/file")

	if err := x.Exec(); err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	if !x.NoNewPrivs() {
		t.Fatal("no_new_privs was lost across exec")
	}
	if got := x.EffectiveAccess("/work/file"); got != before {
		t.Fatalf("effective access = %v after exec, want %v", got, before)
	}

	mustLayer(t, x, "after-exec", impl.AccessReadFile)
	mustRule(t, x, "after-exec", "/work", impl.AccessReadFile)
	mustApply(t, x)
	if got, want := x.EffectiveAccess("/work/file"), impl.AccessReadFile; got != want {
		t.Fatalf("effective access after post-exec layer = %v, want %v", got, want)
	}
	if got := x.Stats().Execs; got != 1 {
		t.Fatalf("Execs = %d, want 1", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 4, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile|impl.AccessWriteFile)
	mustRule(t, x, "base", "/data", impl.AccessReadFile|impl.AccessWriteFile)
	mustApply(t, x)
	mustLayer(t, x, "pending", impl.AccessReadFile)
	mustRule(t, x, "pending", "/data/logs", impl.AccessReadFile)

	snap, err := x.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(snap) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}
	wantLayers := x.Layers()
	wantEffective := x.EffectiveAccess("/data/file")
	wantHandled := x.EffectiveHandled()
	wantRules := x.Stats().Rules
	if !x.NoNewPrivs() {
		t.Fatal("no_new_privs missing before snapshot")
	}

	if err := x.DeleteLayer("pending"); err != nil {
		t.Fatalf("DeleteLayer(pending) failed: %v", err)
	}
	mustLayer(t, x, "extra", impl.AccessReadFile)
	mustApply(t, x)
	if got := x.EffectiveHandled(); got == wantHandled {
		t.Fatal("state did not change before restore")
	}

	if err := x.Restore(snap); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(x.Layers(), wantLayers) {
		t.Fatalf("layers after restore = %+v, want %+v", x.Layers(), wantLayers)
	}
	if got := x.EffectiveAccess("/data/file"); got != wantEffective {
		t.Fatalf("effective access after restore = %v, want %v", got, wantEffective)
	}
	if got := x.EffectiveHandled(); got != wantHandled {
		t.Fatalf("effective handled after restore = %v, want %v", got, wantHandled)
	}
	if got := x.Stats().Rules; got != wantRules {
		t.Fatalf("rule count after restore = %d, want %d", got, wantRules)
	}
	if !x.NoNewPrivs() {
		t.Fatal("no_new_privs missing after restore")
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 4, MaxRules: 8})
	mustLayer(t, x, "base", impl.AccessReadFile)
	mustRule(t, x, "base", "/data", impl.AccessReadFile)
	mustApply(t, x)
	before := x.EffectiveAccess("/data/file")

	payloads := [][]byte{
		nil,
		[]byte("{"),
		[]byte(`{"version":99}`),
		[]byte(`{"version":1,"layers":[{"id":"a","handled":0}]}`),
	}
	for i, payload := range payloads {
		if err := x.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(case %d): got %v, want ErrBadSnapshot", i, err)
		}
		if got := x.EffectiveAccess("/data/file"); got != before {
			t.Fatalf("effective access changed by failed restore case %d: %v -> %v", i, before, got)
		}
		if got := len(x.Layers()); got != 1 {
			t.Fatalf("layer count changed by failed restore case %d: %d", i, got)
		}
	}
}

func TestDeterministicEffectiveAccessAndStats(t *testing.T) {
	build := func() (*impl.LandlockRulesetInheritance, []impl.Access, []bool) {
		x := mustRuleset(t, impl.LandlockConfig{MaxLayers: 2, MaxRules: 8})
		mustLayer(t, x, "base", impl.AccessReadFile|impl.AccessWriteFile|impl.AccessExecute)
		mustRule(t, x, "base", "/srv", impl.AccessReadFile|impl.AccessWriteFile)
		mustRule(t, x, "base", "/srv/bin", impl.AccessReadFile)
		mustApply(t, x)
		paths := []string{"/srv/bin/tool", "/srv/lib/cache", "/other/file"}
		accesses := make([]impl.Access, len(paths))
		allowed := make([]bool, len(paths))
		for i, p := range paths {
			accesses[i] = x.EffectiveAccess(p)
			allowed[i] = x.Allowed(p, impl.AccessWriteFile)
		}
		return x, accesses, allowed
	}

	a, aAccess, aAllowed := build()
	b, bAccess, bAllowed := build()
	if !reflect.DeepEqual(aAccess, bAccess) {
		t.Fatalf("effective access differs between identical runs: %v vs %v", aAccess, bAccess)
	}
	if !reflect.DeepEqual(aAllowed, bAllowed) {
		t.Fatalf("denial conclusions differ between identical runs: %v vs %v", aAllowed, bAllowed)
	}
	if a.Stats() != b.Stats() {
		t.Fatalf("stats differ between identical runs: %+v vs %+v", a.Stats(), b.Stats())
	}
	want := impl.LandlockStats{Layers: 1, EffectiveLayers: 1, Rules: 2, Installs: 1, Applies: 1}
	if a.Stats() != want {
		t.Fatalf("stats = %+v, want %+v", a.Stats(), want)
	}
}
