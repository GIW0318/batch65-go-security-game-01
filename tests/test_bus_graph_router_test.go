package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-av-01"
)

func newRouter(maxBuses, maxSends int) *impl.BusGraphRouter {
	return impl.NewBusGraphRouter(impl.RouterConfig{MaxBuses: maxBuses, MaxSends: maxSends})
}

func mustSwap(t *testing.T, r *impl.BusGraphRouter, req impl.SwapRequest) impl.SwapResult {
	t.Helper()
	res, err := r.RequestSwap(req)
	if err != nil {
		t.Fatalf("RequestSwap(%q) failed: %v", req.RequestID, err)
	}
	if !res.Accepted {
		t.Fatalf("RequestSwap(%q) was not accepted", req.RequestID)
	}
	return res
}

func mustBlock(t *testing.T, r *impl.BusGraphRouter, block int64) impl.BlockView {
	t.Helper()
	view, err := r.StartBlock(block)
	if err != nil {
		t.Fatalf("StartBlock(%d) failed: %v", block, err)
	}
	return view
}

func mustMix(t *testing.T, r *impl.BusGraphRouter, bus int) float64 {
	t.Helper()
	weight, err := r.MixWeight(bus)
	if err != nil {
		t.Fatalf("MixWeight(%d) failed: %v", bus, err)
	}
	return weight
}

func intsEqual(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestConfigAndInvalidSwap(t *testing.T) {
	r := impl.NewBusGraphRouter(impl.RouterConfig{MaxBuses: 8, MaxSends: 8})
	if got := r.Config(); got != (impl.RouterConfig{MaxBuses: 8, MaxSends: 8}) {
		t.Fatalf("Config = %+v, want 8/8", got)
	}
	if _, err := r.RequestSwap(impl.SwapRequest{RequestID: "zero-bus", Buses: []int{0, 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero bus id error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.RequestSwap(impl.SwapRequest{RequestID: "unknown-target", Buses: []int{1, 2}, Sends: []impl.SendSpec{{From: 1, To: 9, Gain: 1}}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown send target error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.RequestSwap(impl.SwapRequest{RequestID: "negative-gain", Buses: []int{1, 2}, Sends: []impl.SendSpec{{From: 1, To: 2, Gain: -0.25}}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative gain error = %v, want ErrInvalidRequest", err)
	}
	if r.CurrentVersion() != 0 || len(r.CurrentOrder()) != 0 {
		t.Fatalf("graph changed after rejected requests: version=%d order=%v", r.CurrentVersion(), r.CurrentOrder())
	}
}

func TestInitialSwapAppliesAtFirstBlock(t *testing.T) {
	r := newRouter(8, 8)
	res := mustSwap(t, r, impl.SwapRequest{
		RequestID: "initial",
		Buses:     []int{3, 1, 2},
		Sends:     []impl.SendSpec{{From: 1, To: 2, Gain: 0.5}, {From: 2, To: 3, Gain: 0.5}},
	})
	if res.Version != 1 {
		t.Fatalf("accepted swap version = %d, want 1", res.Version)
	}
	if !intsEqual(res.Order, []int{1, 2, 3}) {
		t.Fatalf("accepted swap order = %v, want [1 2 3]", res.Order)
	}
	view := mustBlock(t, r, 1)
	if view.Block != 1 || view.Version != 1 {
		t.Fatalf("block view = %+v, want block 1 version 1", view)
	}
	if !intsEqual(view.Order, []int{1, 2, 3}) {
		t.Fatalf("block order = %v, want [1 2 3]", view.Order)
	}
	if r.CurrentVersion() != 1 || !intsEqual(r.CurrentOrder(), []int{1, 2, 3}) {
		t.Fatalf("effective graph = version %d order %v", r.CurrentVersion(), r.CurrentOrder())
	}
	stats := r.Stats()
	if stats.Buses != 3 || stats.Sends != 2 || stats.Version != 1 || stats.Block != 1 || stats.Accepted != 1 || stats.Rejected != 0 || stats.Pending {
		t.Fatalf("stats = %+v, want a clean applied initial graph", stats)
	}
}

func TestCycleRejectedKeepsCurrentGraph(t *testing.T) {
	r := newRouter(8, 8)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "chain",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 1, To: 2, Gain: 0.75}},
	})
	mustBlock(t, r, 1)
	if _, err := r.RequestSwap(impl.SwapRequest{
		RequestID: "loop",
		Buses:     []int{1, 2, 3},
		Sends: []impl.SendSpec{
			{From: 1, To: 2, Gain: 0.4},
			{From: 2, To: 3, Gain: 0.4},
			{From: 3, To: 1, Gain: 0.4},
		},
	}); !errors.Is(err, impl.ErrGraphCycle) {
		t.Fatalf("cyclic swap error = %v, want ErrGraphCycle", err)
	}
	if r.CurrentVersion() != 1 || !intsEqual(r.CurrentOrder(), []int{1, 2}) {
		t.Fatalf("effective graph after cycle = version %d order %v, want 1 and [1 2]", r.CurrentVersion(), r.CurrentOrder())
	}
	view := mustBlock(t, r, 2)
	if view.Version != 1 || !intsEqual(view.Order, []int{1, 2}) {
		t.Fatalf("block after cycle = %+v, want the old version and order", view)
	}
	if got := r.PendingRequestID(); got != "" {
		t.Fatalf("pending request after cycle = %q, want none", got)
	}
}

func TestDuplicateSendRejected(t *testing.T) {
	r := newRouter(8, 8)
	if _, err := r.RequestSwap(impl.SwapRequest{
		RequestID: "duplicate",
		Buses:     []int{1, 2},
		Sends: []impl.SendSpec{
			{From: 1, To: 2, Gain: 0.3},
			{From: 1, To: 2, Gain: 0.6},
		},
	}); !errors.Is(err, impl.ErrDuplicateSend) {
		t.Fatalf("duplicate send error = %v, want ErrDuplicateSend", err)
	}
	if r.CurrentVersion() != 0 || len(r.CurrentOrder()) != 0 || r.Stats().Pending {
		t.Fatalf("state changed after duplicate send: %+v", r.Stats())
	}
}

func TestBusBudgetRejected(t *testing.T) {
	r := newRouter(2, 8)
	if _, err := r.RequestSwap(impl.SwapRequest{RequestID: "many-buses", Buses: []int{1, 2, 3}}); !errors.Is(err, impl.ErrGraphTooLarge) {
		t.Fatalf("bus budget error = %v, want ErrGraphTooLarge", err)
	}
	if r.CurrentVersion() != 0 || r.Stats().Buses != 0 {
		t.Fatalf("over-budget graph leaked into the effective graph: %+v", r.Stats())
	}
	mustSwap(t, r, impl.SwapRequest{RequestID: "two-buses", Buses: []int{1, 2}})
	view := mustBlock(t, r, 1)
	if view.Version != 1 || !intsEqual(view.Order, []int{1, 2}) {
		t.Fatalf("block after budget rejection = %+v", view)
	}
}

func TestSendBudgetRejected(t *testing.T) {
	r := newRouter(8, 1)
	if _, err := r.RequestSwap(impl.SwapRequest{
		RequestID: "many-sends",
		Buses:     []int{1, 2, 3},
		Sends:     []impl.SendSpec{{From: 1, To: 2, Gain: 0.5}, {From: 2, To: 3, Gain: 0.5}},
	}); !errors.Is(err, impl.ErrGraphTooLarge) {
		t.Fatalf("send budget error = %v, want ErrGraphTooLarge", err)
	}
	if r.CurrentVersion() != 0 || r.Stats().Sends != 0 {
		t.Fatalf("over-budget sends leaked into the effective graph: %+v", r.Stats())
	}
}

func TestBlockBoundarySwapKeepsRunningBlock(t *testing.T) {
	r := newRouter(8, 8)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "forward",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 1, To: 2, Gain: 0.5}},
	})
	first := mustBlock(t, r, 5)
	if !intsEqual(first.Order, []int{1, 2}) {
		t.Fatalf("first block order = %v, want [1 2]", first.Order)
	}
	res := mustSwap(t, r, impl.SwapRequest{
		RequestID: "reverse",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 2, To: 1, Gain: 0.25}},
	})
	if res.Version != 2 {
		t.Fatalf("staged swap version = %d, want 2", res.Version)
	}
	if !intsEqual(r.CurrentOrder(), []int{1, 2}) {
		t.Fatalf("mid-block order = %v, want the old [1 2]", r.CurrentOrder())
	}
	if got := mustMix(t, r, 1); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("mid-block MixWeight(1) = %v, want 0.5", got)
	}
	if _, ok := r.SendGain(2, 1); ok {
		t.Fatal("mid-block SendGain(2, 1) exposed the staged graph")
	}
	second := mustBlock(t, r, 6)
	if second.Version != 2 || !intsEqual(second.Order, []int{2, 1}) {
		t.Fatalf("second block = %+v, want version 2 and order [2 1]", second)
	}
	if got := mustMix(t, r, 1); got != 0 {
		t.Fatalf("MixWeight(1) after swap = %v, want 0", got)
	}
	if got := mustMix(t, r, 2); math.Abs(got-0.25) > 1e-9 {
		t.Fatalf("MixWeight(2) after swap = %v, want 0.25", got)
	}
	if _, ok := r.SendGain(1, 2); ok {
		t.Fatal("SendGain(1, 2) survived the swap")
	}
}

func TestSameLayerOrderAscending(t *testing.T) {
	r := newRouter(8, 8)
	mustSwap(t, r, impl.SwapRequest{RequestID: "flat", Buses: []int{5, 1, 3}})
	view := mustBlock(t, r, 1)
	if !intsEqual(view.Order, []int{1, 3, 5}) {
		t.Fatalf("same-layer order = %v, want [1 3 5]", view.Order)
	}
}

func TestOrderIndependentOfSendRegistration(t *testing.T) {
	first := newRouter(8, 8)
	mustSwap(t, first, impl.SwapRequest{
		RequestID: "forward",
		Buses:     []int{4, 2, 1},
		Sends:     []impl.SendSpec{{From: 4, To: 2, Gain: 0.5}, {From: 2, To: 1, Gain: 0.5}},
	})
	second := newRouter(8, 8)
	mustSwap(t, second, impl.SwapRequest{
		RequestID: "reverse",
		Buses:     []int{1, 2, 4},
		Sends:     []impl.SendSpec{{From: 2, To: 1, Gain: 0.5}, {From: 4, To: 2, Gain: 0.5}},
	})
	a := mustBlock(t, first, 1)
	b := mustBlock(t, second, 1)
	if !intsEqual(a.Order, []int{4, 2, 1}) {
		t.Fatalf("first order = %v, want [4 2 1]", a.Order)
	}
	if !intsEqual(a.Order, b.Order) {
		t.Fatalf("orders diverged with send registration order: %v vs %v", a.Order, b.Order)
	}
}

func TestMixWeightAndSendGain(t *testing.T) {
	r := newRouter(8, 8)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "weights",
		Buses:     []int{1, 2, 3},
		Sends: []impl.SendSpec{
			{From: 1, To: 2, Gain: 0.25},
			{From: 1, To: 3, Gain: 0.75},
		},
	})
	mustBlock(t, r, 1)
	if got := mustMix(t, r, 1); math.Abs(got-1.0) > 1e-9 {
		t.Fatalf("MixWeight(1) = %v, want 1", got)
	}
	if got := mustMix(t, r, 2); got != 0 {
		t.Fatalf("MixWeight(2) = %v, want 0", got)
	}
	gain, ok := r.SendGain(1, 2)
	if !ok || math.Abs(gain-0.25) > 1e-9 {
		t.Fatalf("SendGain(1, 2) = %v/%v, want 0.25/true", gain, ok)
	}
	if _, ok := r.SendGain(2, 1); ok {
		t.Fatal("SendGain(2, 1) reported a send that does not exist")
	}
	if _, err := r.MixWeight(9); !errors.Is(err, impl.ErrBusUnknown) {
		t.Fatalf("MixWeight(9) error = %v, want ErrBusUnknown", err)
	}
	detail, ok := r.BusDetail(1)
	if !ok || detail.Sends != 2 || math.Abs(detail.Gain-1.0) > 1e-9 {
		t.Fatalf("BusDetail(1) = %+v/%v, want two sends and gain 1", detail, ok)
	}
}

func TestNewerRequestSupersedesPending(t *testing.T) {
	r := newRouter(8, 8)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "base",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 1, To: 2, Gain: 0.5}},
	})
	mustBlock(t, r, 1)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "first-staged",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 2, To: 1, Gain: 0.5}},
	})
	if got := r.PendingRequestID(); got != "first-staged" {
		t.Fatalf("pending = %q, want first-staged", got)
	}
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "second-staged",
		Buses:     []int{1, 2, 3},
		Sends:     []impl.SendSpec{{From: 3, To: 1, Gain: 0.5}},
	})
	if got := r.PendingRequestID(); got != "second-staged" {
		t.Fatalf("pending = %q, want second-staged", got)
	}
	view := mustBlock(t, r, 2)
	if view.Version != 2 || !intsEqual(view.Order, []int{2, 3, 1}) {
		t.Fatalf("block = %+v, want version 2 and order [2 3 1]", view)
	}
	if got := r.PendingRequestID(); got != "" {
		t.Fatalf("pending after block = %q, want none", got)
	}
	if r.Stats().Buses != 3 {
		t.Fatalf("applied buses = %d, want 3", r.Stats().Buses)
	}
}

func TestRejectedSwapKeepsPending(t *testing.T) {
	r := newRouter(8, 8)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "base",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 1, To: 2, Gain: 0.5}},
	})
	mustBlock(t, r, 1)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "staged",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 2, To: 1, Gain: 0.4}},
	})
	if _, err := r.RequestSwap(impl.SwapRequest{
		RequestID: "cyclic",
		Buses:     []int{1, 2, 3},
		Sends: []impl.SendSpec{
			{From: 1, To: 2, Gain: 0.3},
			{From: 2, To: 3, Gain: 0.3},
			{From: 3, To: 1, Gain: 0.3},
		},
	}); !errors.Is(err, impl.ErrGraphCycle) {
		t.Fatalf("cyclic swap error = %v, want ErrGraphCycle", err)
	}
	if got := r.PendingRequestID(); got != "staged" {
		t.Fatalf("pending after rejected swap = %q, want staged", got)
	}
	view := mustBlock(t, r, 2)
	if view.Version != 2 || !intsEqual(view.Order, []int{2, 1}) {
		t.Fatalf("block after rejected swap = %+v, want the staged graph", view)
	}
}

func TestSnapshotRestoreGraphState(t *testing.T) {
	r := newRouter(8, 8)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "base",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 1, To: 2, Gain: 0.5}},
	})
	mustBlock(t, r, 1)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "staged",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 2, To: 1, Gain: 0.3}},
	})
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRouter(8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.CurrentVersion() != 1 || !intsEqual(restored.CurrentOrder(), []int{1, 2}) {
		t.Fatalf("restored graph = version %d order %v", restored.CurrentVersion(), restored.CurrentOrder())
	}
	if got := restored.PendingRequestID(); got != "staged" {
		t.Fatalf("restored pending = %q, want staged", got)
	}
	if restored.Stats().Block != 1 {
		t.Fatalf("restored block = %d, want 1", restored.Stats().Block)
	}
	view := mustBlock(t, restored, 2)
	if view.Version != 2 || !intsEqual(view.Order, []int{2, 1}) {
		t.Fatalf("restored block view = %+v, want version 2 order [2 1]", view)
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	r := newRouter(8, 8)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "base",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 1, To: 2, Gain: 0.5}},
	})
	mustBlock(t, r, 1)
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if r.CurrentVersion() != 1 || !intsEqual(r.CurrentOrder(), []int{1, 2}) {
		t.Fatalf("state changed after malformed restore: version %d order %v", r.CurrentVersion(), r.CurrentOrder())
	}
	if got := mustMix(t, r, 1); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("MixWeight(1) after malformed restore = %v, want 0.5", got)
	}
}

func TestConcurrentSwapsStayAtomic(t *testing.T) {
	r := newRouter(8, 8)
	mustSwap(t, r, impl.SwapRequest{
		RequestID: "base",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 1, To: 2, Gain: 0.5}},
	})
	mustBlock(t, r, 1)
	req := impl.SwapRequest{
		RequestID: "bulk",
		Buses:     []int{1, 2},
		Sends:     []impl.SendSpec{{From: 2, To: 1, Gain: 0.4}},
	}
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan impl.SwapResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := r.RequestSwap(req)
			results <- res
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent RequestSwap error = %v, want nil", err)
		}
	}
	for res := range results {
		if !res.Accepted || res.Version != 2 || !intsEqual(res.Order, []int{2, 1}) {
			t.Fatalf("concurrent result = %+v, want accepted version 2 order [2 1]", res)
		}
	}
	if !intsEqual(r.CurrentOrder(), []int{1, 2}) {
		t.Fatalf("mid-block order = %v, want the old [1 2]", r.CurrentOrder())
	}
	if got := r.PendingRequestID(); got != "bulk" {
		t.Fatalf("pending = %q, want bulk", got)
	}
	view := mustBlock(t, r, 2)
	if view.Version != 2 || !intsEqual(view.Order, []int{2, 1}) {
		t.Fatalf("block after concurrent swaps = %+v", view)
	}
}
