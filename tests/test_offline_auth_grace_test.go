package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-06"
)

func newOfflineGrace(grace, budget int) *impl.OfflineAuthGrace {
	return impl.NewOfflineAuthGrace(impl.OfflineAuthConfig{GraceSteps: grace, DeviceBudget: budget})
}

func mustOnline(t *testing.T, g *impl.OfflineAuthGrace, account, device, material string, generation int) impl.CacheRecord {
	t.Helper()
	record, err := g.OnlineVerify(account, device, material, generation)
	if err != nil {
		t.Fatalf("OnlineVerify(%q, %q, %d) failed: %v", device, material, generation, err)
	}
	return record
}

func mustOffline(t *testing.T, g *impl.OfflineAuthGrace, account, device, material string) impl.OfflineDecision {
	t.Helper()
	decision, err := g.OfflineVerify(account, device, material)
	if err != nil {
		t.Fatalf("OfflineVerify(%q, %q) failed: %v", device, material, err)
	}
	if !decision.Allowed {
		t.Fatalf("OfflineVerify(%q, %q) denied: %+v", device, material, decision)
	}
	return decision
}

func TestOnlineVerifyWritesCacheAndAdvancesGeneration(t *testing.T) {
	g := newOfflineGrace(3, 4)
	record := mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if record.AccountID != "account-1" || record.DeviceID != "device-1" {
		t.Fatalf("cache identity = %+v, want account-1/device-1", record)
	}
	if record.Generation != 1 {
		t.Fatalf("cache generation = %d, want 1", record.Generation)
	}
	if record.GraceSteps != 3 || record.LastOnlineStep != 0 {
		t.Fatalf("cache watermarks = %+v, want grace 3 at step 0", record)
	}
	if record.MaterialDigest == "" || record.MaterialDigest == "material-v1" {
		t.Fatalf("material digest = %q, want a digest that does not echo the material", record.MaterialDigest)
	}
	cached, ok := g.Cached("device-1")
	if !ok || cached.Generation != 1 || cached.AccountID != "account-1" {
		t.Fatalf("Cached = %+v/%v, want the record just written", cached, ok)
	}
	stats := g.Stats()
	if stats.Devices != 1 || stats.Caches != 1 || stats.CurrentGeneration != 1 || stats.OnlineWrites != 1 {
		t.Fatalf("stats = %+v, want one cache and generation 1", stats)
	}
	if g.Config().GraceSteps != 3 || g.Config().DeviceBudget != 4 {
		t.Fatalf("Config = %+v, want grace 3 and budget 4", g.Config())
	}
}

func TestOnlineVerifyValidatesInput(t *testing.T) {
	g := newOfflineGrace(3, 4)
	if _, err := g.OnlineVerify("", "device-1", "material-v1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank account error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.OnlineVerify("account-1", " ", "material-v1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank device error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.OnlineVerify("account-1", "device-1", "", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank material error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.OfflineVerify("", "device-1", "material-v1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("offline blank account error = %v, want ErrInvalidRequest", err)
	}
	if stats := g.Stats(); stats.OnlineWrites != 0 || stats.Caches != 0 || stats.Devices != 0 {
		t.Fatalf("stats after rejected writes = %+v, want an empty registry", stats)
	}
}

func TestOnlineVerifyRejectsStaleGenerationAndKeepsCache(t *testing.T) {
	g := newOfflineGrace(3, 4)
	first := mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if err := g.SetStep(2); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	if _, err := g.OnlineVerify("account-1", "device-1", "material-v2", 0); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale generation error = %v, want ErrStaleGeneration", err)
	}
	cache, ok := g.Cached("device-1")
	if !ok || cache.Generation != first.Generation || cache.LastOnlineStep != first.LastOnlineStep {
		t.Fatalf("cache after stale write = %+v/%v, want the untouched %+v", cache, ok, first)
	}
	if stats := g.Stats(); stats.OnlineWrites != 1 || stats.CurrentGeneration != 1 {
		t.Fatalf("stats after stale write = %+v, want one write", stats)
	}
	second := mustOnline(t, g, "account-1", "device-1", "material-v2", 1)
	if second.Generation != 2 || second.LastOnlineStep != 2 {
		t.Fatalf("second cache = %+v, want generation 2 at step 2", second)
	}
}

func TestOfflineVerifyHonoursGraceWindow(t *testing.T) {
	g := newOfflineGrace(3, 4)
	mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	atZero := mustOffline(t, g, "account-1", "device-1", "material-v1")
	if atZero.Remaining != 3 || atZero.LastOnlineStep != 0 {
		t.Fatalf("decision at step 0 = %+v, want remaining 3", atZero)
	}
	if err := g.SetStep(3); err != nil {
		t.Fatalf("SetStep(3) failed: %v", err)
	}
	atEdge := mustOffline(t, g, "account-1", "device-1", "material-v1")
	if atEdge.Remaining != 0 {
		t.Fatalf("decision at the edge = %+v, want remaining 0", atEdge)
	}
	if err := g.SetStep(4); err != nil {
		t.Fatalf("SetStep(4) failed: %v", err)
	}
	if _, err := g.OfflineVerify("account-1", "device-1", "material-v1"); !errors.Is(err, impl.ErrGraceExhausted) {
		t.Fatalf("decision past the edge error = %v, want ErrGraceExhausted", err)
	}
	stats := g.Stats()
	if stats.OfflineAllowed != 2 || stats.OfflineDenied != 1 {
		t.Fatalf("decision counters = %+v, want two allowed and one denied", stats)
	}
}

func TestOfflineVerifyNeverExtendsCache(t *testing.T) {
	g := newOfflineGrace(2, 4)
	mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if err := g.SetStep(2); err != nil {
		t.Fatalf("SetStep(2) failed: %v", err)
	}
	mustOffline(t, g, "account-1", "device-1", "material-v1")
	if err := g.SetStep(3); err != nil {
		t.Fatalf("SetStep(3) failed: %v", err)
	}
	if _, err := g.OfflineVerify("account-1", "device-1", "material-v1"); !errors.Is(err, impl.ErrGraceExhausted) {
		t.Fatalf("decision after repeated offline use = %v, want ErrGraceExhausted", err)
	}
	cache, ok := g.Cached("device-1")
	if !ok || cache.LastOnlineStep != 0 || cache.Generation != 1 {
		t.Fatalf("cache after offline use = %+v/%v, want the original watermark", cache, ok)
	}
}

func TestOfflineVerifyWithZeroGraceAllowsOnlySameStep(t *testing.T) {
	g := newOfflineGrace(0, 4)
	mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	decision := mustOffline(t, g, "account-1", "device-1", "material-v1")
	if decision.Remaining != 0 {
		t.Fatalf("zero grace decision = %+v, want remaining 0", decision)
	}
	if err := g.SetStep(1); err != nil {
		t.Fatalf("SetStep(1) failed: %v", err)
	}
	if _, err := g.OfflineVerify("account-1", "device-1", "material-v1"); !errors.Is(err, impl.ErrGraceExhausted) {
		t.Fatalf("decision one step after zero grace = %v, want ErrGraceExhausted", err)
	}
}

func TestDeviceBudgetBlocksNewDevices(t *testing.T) {
	g := newOfflineGrace(3, 1)
	mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if _, err := g.OnlineVerify("account-1", "device-2", "material-v1", 1); !errors.Is(err, impl.ErrDeviceBudget) {
		t.Fatalf("second device error = %v, want ErrDeviceBudget", err)
	}
	if _, ok := g.Cached("device-2"); ok {
		t.Fatal("budget rejection still wrote a cache")
	}
	mustOnline(t, g, "account-1", "device-1", "material-v1", 1)
	stats := g.Stats()
	if stats.Devices != 1 || stats.OnlineWrites != 2 || stats.CurrentGeneration != 2 {
		t.Fatalf("stats at budget = %+v, want one device and two writes", stats)
	}
}

func TestDeviceBoundToSingleAccount(t *testing.T) {
	g := newOfflineGrace(3, 4)
	first := mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if _, err := g.OnlineVerify("account-2", "device-1", "material-v2", 1); !errors.Is(err, impl.ErrDeviceBound) {
		t.Fatalf("rebind error = %v, want ErrDeviceBound", err)
	}
	cache, ok := g.Cached("device-1")
	if !ok || cache.AccountID != "account-1" || cache.Generation != first.Generation {
		t.Fatalf("cache after rebind attempt = %+v/%v, want the original binding", cache, ok)
	}
	if stats := g.Stats(); stats.OnlineWrites != 1 {
		t.Fatalf("writes after rebind attempt = %d, want 1", stats.OnlineWrites)
	}
}

func TestCachedReportsMissingDevices(t *testing.T) {
	g := newOfflineGrace(3, 4)
	if _, ok := g.Cached("device-missing"); ok {
		t.Fatal("Cached reported a missing device")
	}
	if _, err := g.OfflineVerify("account-1", "device-1", "material-v1"); !errors.Is(err, impl.ErrCacheMissing) {
		t.Fatalf("offline without cache error = %v, want ErrCacheMissing", err)
	}
	if err := g.RevokeDevice("device-missing"); !errors.Is(err, impl.ErrCacheMissing) {
		t.Fatalf("revoke of a missing device error = %v, want ErrCacheMissing", err)
	}
	stats := g.Stats()
	if stats.Devices != 0 || stats.OfflineDenied != 1 || stats.Revoked != 0 {
		t.Fatalf("stats after missing lookups = %+v, want one denied decision", stats)
	}
}

func TestRevokeDeviceRemovesCache(t *testing.T) {
	g := newOfflineGrace(3, 4)
	mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if err := g.RevokeDevice("device-1"); err != nil {
		t.Fatalf("RevokeDevice failed: %v", err)
	}
	if _, ok := g.Cached("device-1"); ok {
		t.Fatal("revoked device still has a cache")
	}
	if _, err := g.OfflineVerify("account-1", "device-1", "material-v1"); !errors.Is(err, impl.ErrCacheMissing) {
		t.Fatalf("offline after revoke error = %v, want ErrCacheMissing", err)
	}
	if err := g.RevokeDevice("device-1"); !errors.Is(err, impl.ErrCacheMissing) {
		t.Fatalf("second revoke error = %v, want ErrCacheMissing", err)
	}
	stats := g.Stats()
	if stats.Devices != 0 || stats.Caches != 0 || stats.Revoked != 1 || stats.CurrentGeneration != 1 {
		t.Fatalf("stats after revoke = %+v, want one revocation", stats)
	}
}

func TestSetStepAdvancesGraceWindow(t *testing.T) {
	g := newOfflineGrace(5, 4)
	if g.CurrentStep() != 0 {
		t.Fatalf("initial step = %d, want 0", g.CurrentStep())
	}
	if err := g.SetStep(0); err != nil {
		t.Fatalf("SetStep(0) failed: %v", err)
	}
	mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if err := g.SetStep(4); err != nil {
		t.Fatalf("SetStep(4) failed: %v", err)
	}
	if g.CurrentStep() != 4 {
		t.Fatalf("current step = %d, want 4", g.CurrentStep())
	}
	decision := mustOffline(t, g, "account-1", "device-1", "material-v1")
	if decision.Remaining != 1 || decision.LastOnlineStep != 0 {
		t.Fatalf("decision after advancing = %+v, want remaining 1 from step 0", decision)
	}
}

func TestSnapshotRestorePreservesCachesAndGeneration(t *testing.T) {
	g := newOfflineGrace(3, 4)
	mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if err := g.SetStep(2); err != nil {
		t.Fatalf("SetStep(2) failed: %v", err)
	}
	mustOnline(t, g, "account-1", "device-2", "material-v1", 1)
	if err := g.SetStep(3); err != nil {
		t.Fatalf("SetStep(3) failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newOfflineGrace(3, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.CurrentStep() != 3 {
		t.Fatalf("restored step = %d, want 3", restored.CurrentStep())
	}
	cache, ok := restored.Cached("device-1")
	if !ok || cache.LastOnlineStep != 0 || cache.Generation != 1 {
		t.Fatalf("restored cache = %+v/%v, want the original device-1 cache", cache, ok)
	}
	decision := mustOffline(t, restored, "account-1", "device-1", "material-v1")
	if decision.Remaining != 0 {
		t.Fatalf("restored decision = %+v, want remaining 0", decision)
	}
	if _, err := restored.OnlineVerify("account-1", "device-1", "material-v1", 1); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("online with the old generation error = %v, want ErrStaleGeneration", err)
	}
	if _, err := restored.OnlineVerify("account-1", "device-1", "material-v1", 2); err != nil {
		t.Fatalf("online with the restored generation failed: %v", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newOfflineGrace(3, 4)
	first := mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("malformed restore error = %v, want ErrSnapshotInvalid", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("nil restore error = %v, want ErrSnapshotInvalid", err)
	}
	cache, ok := g.Cached("device-1")
	if !ok || cache.Generation != first.Generation || cache.AccountID != "account-1" {
		t.Fatalf("cache after bad restore = %+v/%v, want the original cache", cache, ok)
	}
	again := mustOnline(t, g, "account-1", "device-1", "material-v1", 1)
	if again.Generation != 2 || again.LastOnlineStep != 0 {
		t.Fatalf("online after bad restore = %+v, want generation 2 at step 0", again)
	}
}

func TestConcurrentOfflineVerifyKeepsWatermark(t *testing.T) {
	g := newOfflineGrace(4, 4)
	mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if err := g.SetStep(1); err != nil {
		t.Fatalf("SetStep(1) failed: %v", err)
	}
	const workers = 16
	var wg sync.WaitGroup
	decisions := make(chan impl.OfflineDecision, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decision, err := g.OfflineVerify("account-1", "device-1", "material-v1")
			if err != nil {
				errs <- err
				return
			}
			decisions <- decision
		}()
	}
	wg.Wait()
	close(errs)
	close(decisions)
	for err := range errs {
		t.Fatalf("concurrent offline error = %v, want nil", err)
	}
	count := 0
	for decision := range decisions {
		count++
		if !decision.Allowed || decision.Remaining != 3 || decision.LastOnlineStep != 0 {
			t.Fatalf("concurrent decision = %+v, want remaining 3 from step 0", decision)
		}
	}
	if count != workers {
		t.Fatalf("allowed decisions = %d, want %d", count, workers)
	}
	cache, ok := g.Cached("device-1")
	if !ok || cache.LastOnlineStep != 0 || cache.Generation != 1 {
		t.Fatalf("cache after concurrent decisions = %+v/%v, want the untouched watermark", cache, ok)
	}
}

func TestStatsAndConfigReportOccupancy(t *testing.T) {
	g := newOfflineGrace(2, 3)
	mustOnline(t, g, "account-1", "device-1", "material-v1", 0)
	if err := g.SetStep(1); err != nil {
		t.Fatalf("SetStep(1) failed: %v", err)
	}
	mustOnline(t, g, "account-1", "device-2", "material-v1", 1)
	if err := g.SetStep(3); err != nil {
		t.Fatalf("SetStep(3) failed: %v", err)
	}
	if _, err := g.OfflineVerify("account-1", "device-1", "material-v1"); !errors.Is(err, impl.ErrGraceExhausted) {
		t.Fatalf("expired decision error = %v, want ErrGraceExhausted", err)
	}
	mustOffline(t, g, "account-1", "device-2", "material-v1")
	stats := g.Stats()
	if stats.Devices != 2 || stats.Caches != 2 || stats.CurrentStep != 3 || stats.CurrentGeneration != 2 {
		t.Fatalf("occupancy = %+v, want two caches at step 3 with generation 2", stats)
	}
	if stats.OnlineWrites != 2 || stats.OfflineAllowed != 1 || stats.OfflineDenied != 1 || stats.Revoked != 0 {
		t.Fatalf("counters = %+v, want two writes and one allowed/denied decision", stats)
	}
	if g.Config().GraceSteps != 2 || g.Config().DeviceBudget != 3 {
		t.Fatalf("Config = %+v, want grace 2 and budget 3", g.Config())
	}
}
