package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-11"
)

func newEntropyGate(cfg impl.EntropyConfig) *impl.EntropyReadinessGate {
	return impl.NewEntropyReadinessGate(cfg)
}

func mustContribute(t *testing.T, g *impl.EntropyReadinessGate, sourceID string, credit int) impl.EntropyStatus {
	t.Helper()
	status, err := g.Contribute(sourceID, credit)
	if err != nil {
		t.Fatalf("Contribute(%q, %d) failed: %v", sourceID, credit, err)
	}
	return status
}

func TestContributeValidatesAndCapsCredit(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 10, MaxSourceCredit: 4, MaxSeededBytes: 10, MaxReadLen: 8, InitialBootID: "boot-1"})
	if _, err := g.Contribute("", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Contribute("src", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero credit error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Contribute("src", -2); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative credit error = %v, want ErrInvalidRequest", err)
	}
	status := mustContribute(t, g, "src", 9)
	if status.Collected != 4 || status.Ready || status.State != impl.EntropyCollecting {
		t.Fatalf("status = %+v, want 4 collected credit in the collecting state", status)
	}
	if status.Contributors != 1 {
		t.Fatalf("contributors = %d, want 1", status.Contributors)
	}
	if stats := g.Stats(); stats.CreditTotal != 4 || stats.Sources != 1 {
		t.Fatalf("stats = %+v, want 4 credit from one source", stats)
	}
}

func TestCreditAccumulatesBelowThreshold(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 10, MaxSourceCredit: 6, MaxSeededBytes: 10, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src-a", 3)
	status := mustContribute(t, g, "src-b", 4)
	if status.Collected != 7 || status.Ready {
		t.Fatalf("status = %+v, want 7 collected credit and not ready", status)
	}
	if status.Quota != 0 {
		t.Fatalf("quota below threshold = %d, want 0", status.Quota)
	}
	if stats := g.Stats(); stats.Sources != 2 || stats.CreditTotal != 7 || stats.Seedings != 0 {
		t.Fatalf("stats = %+v, want two sources, 7 credit and no seeding", stats)
	}
}

func TestDuplicateSourceDoesNotIncreaseCredit(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 10, MaxSourceCredit: 6, MaxSeededBytes: 10, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 3)
	status := mustContribute(t, g, "src", 5)
	if status.Collected != 3 {
		t.Fatalf("collected credit = %d, want 3 after a duplicate contribution", status.Collected)
	}
	if status.Contributors != 1 {
		t.Fatalf("contributors = %d, want 1", status.Contributors)
	}
	if stats := g.Stats(); stats.Sources != 1 || stats.CreditTotal != 3 {
		t.Fatalf("stats = %+v, want one source and 3 credit", stats)
	}
}

func TestReadyAtThresholdGrantsQuota(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 6, MaxSourceCredit: 6, MaxSeededBytes: 6, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src-a", 4)
	status := mustContribute(t, g, "src-b", 4)
	if !status.Ready || status.State != impl.EntropyReady {
		t.Fatalf("status = %+v, want the ready state at the threshold", status)
	}
	if status.Quota != 6 {
		t.Fatalf("quota = %d, want 6 seeded bytes", status.Quota)
	}
	if status.Collected != 0 {
		t.Fatalf("collected credit = %d, want it cleared after seeding", status.Collected)
	}
	if stats := g.Stats(); stats.Seedings != 1 || stats.CreditTotal != 8 {
		t.Fatalf("stats = %+v, want one seeding and 8 total credit", stats)
	}
	if !g.Ready() || g.Quota() != 6 {
		t.Fatalf("Ready/Quota = %v/%d, want true/6", g.Ready(), g.Quota())
	}
}

func TestNonBlockingBeforeReady(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 10, MaxSourceCredit: 6, MaxSeededBytes: 10, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 3)
	result, err := g.ReadNonBlocking(2)
	if !errors.Is(err, impl.ErrWouldBlock) {
		t.Fatalf("non-blocking read error = %v, want ErrWouldBlock", err)
	}
	if len(result.Data) != 0 || result.Granted != 0 {
		t.Fatalf("result = %+v, want no bytes", result)
	}
	status := g.Status()
	if status.Collected != 3 || status.Quota != 0 {
		t.Fatalf("status = %+v, want the credit unchanged", status)
	}
	if stats := g.Stats(); stats.BytesRead != 0 {
		t.Fatalf("bytes read = %d, want 0", stats.BytesRead)
	}
}

func TestBlockingBeforeReady(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 10, MaxSourceCredit: 6, MaxSeededBytes: 10, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 3)
	if _, err := g.ReadBlocking(2); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("blocking read error = %v, want ErrNotReady", err)
	}
	status := g.Status()
	if status.Collected != 3 || status.Quota != 0 || status.Ready {
		t.Fatalf("status = %+v, want unchanged credit and no quota", status)
	}
}

func TestReadDeductsQuota(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 4, MaxSourceCredit: 4, MaxSeededBytes: 8, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 4)
	result, err := g.ReadNonBlocking(2)
	if err != nil {
		t.Fatalf("ReadNonBlocking failed: %v", err)
	}
	if len(result.Data) != 2 || result.Granted != 2 || result.QuotaLeft != 2 {
		t.Fatalf("result = %+v, want 2 granted bytes and 2 left", result)
	}
	status := g.Status()
	if status.Quota != 2 || !status.Ready {
		t.Fatalf("status = %+v, want 2 quota bytes in the ready state", status)
	}
	result, err = g.ReadBlocking(1)
	if err != nil || result.Granted != 1 || result.QuotaLeft != 1 {
		t.Fatalf("blocking read = %+v/%v, want one granted byte and one left", result, err)
	}
	if stats := g.Stats(); stats.BytesRead != 3 {
		t.Fatalf("bytes read = %d, want 3", stats.BytesRead)
	}
}

func TestReadCapsAtMaxReadLen(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 4, MaxSourceCredit: 4, MaxSeededBytes: 8, MaxReadLen: 3, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 4)
	if _, err := g.ReadBlocking(4); !errors.Is(err, impl.ErrReadTooLarge) {
		t.Fatalf("oversized read error = %v, want ErrReadTooLarge", err)
	}
	status := g.Status()
	if status.Quota != 4 {
		t.Fatalf("quota after rejected read = %d, want 4", status.Quota)
	}
	if stats := g.Stats(); stats.BytesRead != 0 {
		t.Fatalf("bytes read = %d, want 0", stats.BytesRead)
	}
}

func TestPartialReadToExhaustion(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 5, MaxSourceCredit: 5, MaxSeededBytes: 5, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 5)
	result, err := g.ReadNonBlocking(8)
	if err != nil {
		t.Fatalf("partial read failed: %v", err)
	}
	if result.Granted != 5 || result.QuotaLeft != 0 || len(result.Data) != 5 {
		t.Fatalf("result = %+v, want 5 granted bytes and no quota left", result)
	}
	status := g.Status()
	if status.Quota != 0 || status.State != impl.EntropyQuotaExhausted {
		t.Fatalf("status = %+v, want the quota exhausted state", status)
	}
	if _, err := g.ReadBlocking(1); !errors.Is(err, impl.ErrQuotaExhausted) {
		t.Fatalf("read after exhaustion error = %v, want ErrQuotaExhausted", err)
	}
}

func TestExactReadExhausts(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 4, MaxSourceCredit: 4, MaxSeededBytes: 4, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 4)
	result, err := g.ReadBlocking(4)
	if err != nil || result.Granted != 4 || result.QuotaLeft != 0 {
		t.Fatalf("exact read = %+v/%v, want 4 granted bytes and no quota left", result, err)
	}
	if _, err := g.ReadNonBlocking(1); !errors.Is(err, impl.ErrQuotaExhausted) {
		t.Fatalf("read after exact exhaustion error = %v, want ErrQuotaExhausted", err)
	}
}

func TestRecollectAfterExhaustion(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 4, MaxSourceCredit: 4, MaxSeededBytes: 4, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src-a", 4)
	if result, err := g.ReadBlocking(4); err != nil || result.Granted != 4 {
		t.Fatalf("initial read = %+v/%v, want 4 granted bytes", result, err)
	}
	status := mustContribute(t, g, "src-b", 2)
	if status.Quota != 0 || !status.Ready || status.Collected != 2 {
		t.Fatalf("status after partial recollection = %+v, want 2 collected and no quota", status)
	}
	status = mustContribute(t, g, "src-c", 3)
	if !status.Ready || status.Quota != 4 || status.State != impl.EntropyReady {
		t.Fatalf("status after recollection = %+v, want a fresh quota of 4", status)
	}
	if stats := g.Stats(); stats.Seedings != 2 {
		t.Fatalf("seedings = %d, want 2", stats.Seedings)
	}
	if result, err := g.ReadBlocking(1); err != nil || result.Granted != 1 {
		t.Fatalf("read after recollection = %+v/%v, want one granted byte", result, err)
	}
}

func TestBootChangeResetsReadiness(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 4, MaxSourceCredit: 4, MaxSeededBytes: 4, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 4)
	if result, err := g.ReadBlocking(1); err != nil || result.Granted != 1 {
		t.Fatalf("initial read = %+v/%v, want one granted byte", result, err)
	}
	changed, err := g.ObserveBoot("boot-2")
	if err != nil || !changed {
		t.Fatalf("ObserveBoot = %v/%v, want a change", changed, err)
	}
	status := g.Status()
	if status.Ready || status.Quota != 0 || status.State != impl.EntropyCollecting || status.BootID != "boot-2" {
		t.Fatalf("status after boot change = %+v, want a reset collecting gate", status)
	}
	if _, err := g.ReadBlocking(1); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("read after boot change error = %v, want ErrNotReady", err)
	}
	changed, err = g.ObserveBoot("boot-2")
	if err != nil || changed {
		t.Fatalf("same boot ObserveBoot = %v/%v, want no change", changed, err)
	}
	if g.Ready() {
		t.Fatal("gate became ready without new credit")
	}
}

func TestSnapshotRestoreClearsReadiness(t *testing.T) {
	cfg := impl.EntropyConfig{ReadyThreshold: 4, MaxSourceCredit: 4, MaxSeededBytes: 4, MaxReadLen: 8, InitialBootID: "boot-1"}
	g := newEntropyGate(cfg)
	mustContribute(t, g, "src", 4)
	if result, err := g.ReadBlocking(1); err != nil || result.Granted != 1 {
		t.Fatalf("initial read = %+v/%v, want one granted byte", result, err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newEntropyGate(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	status := restored.Status()
	if status.Ready || status.Quota != 0 || status.State != impl.EntropyCollecting || status.Collected != 0 {
		t.Fatalf("restored status = %+v, want readiness cleared", status)
	}
	if status.BootID != "boot-1" {
		t.Fatalf("restored boot id = %q, want boot-1", status.BootID)
	}
	stats := restored.Stats()
	if stats.Seedings != 1 || stats.BytesRead != 1 {
		t.Fatalf("restored stats = %+v, want one seeding and one byte read", stats)
	}
	if _, err := restored.ReadBlocking(1); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("read after restore error = %v, want ErrNotReady", err)
	}
	mustContribute(t, restored, "src-new", 4)
	if status := restored.Status(); !status.Ready || status.Quota != 4 {
		t.Fatalf("status after reseeding = %+v, want ready with 4 quota", status)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 4, MaxSourceCredit: 4, MaxSeededBytes: 4, MaxReadLen: 8, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 4)
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	status := g.Status()
	if !status.Ready || status.Quota != 4 {
		t.Fatalf("status after rejected restore = %+v, want the ready quota unchanged", status)
	}
}

func TestConcurrentReadsShareQuota(t *testing.T) {
	g := newEntropyGate(impl.EntropyConfig{ReadyThreshold: 5, MaxSourceCredit: 5, MaxSeededBytes: 5, MaxReadLen: 2, InitialBootID: "boot-1"})
	mustContribute(t, g, "src", 5)
	const workers = 16
	var wg sync.WaitGroup
	granted := make(chan int, workers)
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := g.ReadNonBlocking(1)
			if err != nil {
				failures <- err
				return
			}
			granted <- result.Granted
		}()
	}
	wg.Wait()
	close(granted)
	close(failures)
	successes := 0
	for amount := range granted {
		successes++
		if amount != 1 {
			t.Fatalf("granted = %d, want 1", amount)
		}
	}
	for err := range failures {
		if !errors.Is(err, impl.ErrQuotaExhausted) {
			t.Fatalf("concurrent read error = %v, want ErrQuotaExhausted", err)
		}
	}
	if successes != 5 {
		t.Fatalf("successful reads = %d, want 5", successes)
	}
	if g.Quota() != 0 || g.Status().State != impl.EntropyQuotaExhausted {
		t.Fatalf("final quota/state = %d/%q, want 0/%q", g.Quota(), g.Status().State, impl.EntropyQuotaExhausted)
	}
	if stats := g.Stats(); stats.BytesRead != 5 {
		t.Fatalf("bytes read = %d, want 5", stats.BytesRead)
	}
}
