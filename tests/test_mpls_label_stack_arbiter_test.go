package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-net-12"
)

func newArbiter(maxDepth int) *impl.MplsLabelStackArbiter {
	return impl.NewMplsLabelStackArbiter(impl.StackConfig{MaxDepth: maxDepth, MaxEntries: 8, ReservedBudget: 2})
}

func mustTrust(t *testing.T, a *impl.MplsLabelStackArbiter, name string) {
	t.Helper()
	if err := a.TrustInterface(name); err != nil {
		t.Fatalf("TrustInterface(%q) failed: %v", name, err)
	}
}

func mustRegister(t *testing.T, a *impl.MplsLabelStackArbiter, labels ...uint32) {
	t.Helper()
	for _, label := range labels {
		if err := a.RegisterLabel(label); err != nil {
			t.Fatalf("RegisterLabel(%d) failed: %v", label, err)
		}
	}
}

func mustPublish(t *testing.T, a *impl.MplsLabelStackArbiter, entries []impl.ForwardEntry) int {
	t.Helper()
	generation, err := a.PublishGeneration(entries)
	if err != nil {
		t.Fatalf("PublishGeneration failed: %v", err)
	}
	return generation
}

func TestUntrustedIngressWithLabelsIsDropped(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	mustRegister(t, a, 300, 400)
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionPush, Labels: []uint32{300, 400}, OutInterface: "core0"},
	}})
	verdict := a.Forward("edge1", []uint32{100}, false)
	if verdict.Accepted || verdict.Delivered {
		t.Fatalf("verdict = %+v, want the labelled packet dropped", verdict)
	}
	if verdict.Reason != impl.ReasonUntrusted {
		t.Fatalf("drop reason = %q, want %q", verdict.Reason, impl.ReasonUntrusted)
	}
	if stats := a.Stats(); stats.Lookups != 0 || stats.Dropped != 1 {
		t.Fatalf("stats = %+v, want a drop without a table lookup", stats)
	}
}

func TestTrustedUnlabelledPacketIsForwarded(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	verdict := a.Forward("edge0", nil, false)
	if !verdict.Accepted || !verdict.Delivered {
		t.Fatalf("verdict = %+v, want an unlabelled packet forwarded", verdict)
	}
	if verdict.Reason != "" || verdict.Generation != 0 {
		t.Fatalf("verdict = %+v, want no generation to be consulted", verdict)
	}
	if stats := a.Stats(); stats.Forwarded != 1 || stats.Lookups != 0 {
		t.Fatalf("stats = %+v, want one forward without a lookup", stats)
	}
}

func TestTrustInterfaceRejectsDuplicatesAndUnknowns(t *testing.T) {
	a := newArbiter(4)
	if err := a.TrustInterface(" "); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("blank interface error = %v, want ErrInvalidArgument", err)
	}
	mustTrust(t, a, "edge0")
	if err := a.TrustInterface("edge0"); !errors.Is(err, impl.ErrInterfaceTrusted) {
		t.Fatalf("duplicate trust error = %v, want ErrInterfaceTrusted", err)
	}
	if err := a.UntrustInterface("edge1"); !errors.Is(err, impl.ErrInterfaceUnknown) {
		t.Fatalf("unknown untrust error = %v, want ErrInterfaceUnknown", err)
	}
	if a.Trusted("edge0") != true {
		t.Fatal("Trusted(edge0) = false, want true")
	}
	if err := a.UntrustInterface("edge0"); err != nil {
		t.Fatalf("UntrustInterface failed: %v", err)
	}
	if a.Trusted("edge0") {
		t.Fatal("Trusted(edge0) = true after untrust, want false")
	}
}

func TestPublishGenerationValidatesEntries(t *testing.T) {
	a := newArbiter(4)
	if _, err := a.PublishGeneration([]impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{200}},
	}}); !errors.Is(err, impl.ErrLabelUnregistered) {
		t.Fatalf("unregistered action label error = %v, want ErrLabelUnregistered", err)
	}
	mustRegister(t, a, 200)
	if _, err := a.PublishGeneration([]impl.ForwardEntry{
		{Label: 100, Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{200}}},
		{Label: 100, Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{200}}},
	}); !errors.Is(err, impl.ErrDuplicateLabel) {
		t.Fatalf("duplicate entry error = %v, want ErrDuplicateLabel", err)
	}
	budgeted := impl.NewMplsLabelStackArbiter(impl.StackConfig{MaxDepth: 4, MaxEntries: 2, ReservedBudget: 2})
	mustRegister(t, budgeted, 200, 201, 202)
	if _, err := budgeted.PublishGeneration([]impl.ForwardEntry{
		{Label: 100, Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{200}}},
		{Label: 101, Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{201}}},
		{Label: 102, Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{202}}},
	}); !errors.Is(err, impl.ErrEntryBudget) {
		t.Fatalf("entry budget error = %v, want ErrEntryBudget", err)
	}
	generation := mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{200}},
	}})
	if generation != 1 || a.Generation() != 1 {
		t.Fatalf("first generation = %d/%d, want 1", generation, a.Generation())
	}
	generation = mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{200}},
	}})
	if generation != 2 || a.Generation() != 2 {
		t.Fatalf("second generation = %d/%d, want 2", generation, a.Generation())
	}
}

func TestPushPrependsLabels(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	mustRegister(t, a, 300, 400)
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionPush, Labels: []uint32{300, 400}, OutInterface: "core0"},
	}})
	verdict := a.Forward("edge0", []uint32{100}, false)
	if !verdict.Accepted || !verdict.Delivered {
		t.Fatalf("verdict = %+v, want the pushed packet forwarded", verdict)
	}
	if verdict.OutInterface != "core0" || verdict.Generation != 1 {
		t.Fatalf("verdict = %+v, want core0 at generation 1", verdict)
	}
	if want := []uint32{300, 400, 100}; !reflect.DeepEqual(verdict.Stack, want) {
		t.Fatalf("stack = %v, want %v", verdict.Stack, want)
	}
	if stats := a.Stats(); stats.Pushed != 1 || stats.Lookups != 1 {
		t.Fatalf("stats = %+v, want one push and one lookup", stats)
	}
}

func TestPushDepthLimitKeepsOriginalStack(t *testing.T) {
	a := newArbiter(2)
	mustTrust(t, a, "edge0")
	mustRegister(t, a, 300, 400)
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionPush, Labels: []uint32{300, 400}, OutInterface: "core0"},
	}})
	verdict := a.Forward("edge0", []uint32{100}, false)
	if verdict.Accepted || verdict.Delivered {
		t.Fatalf("verdict = %+v, want the action refused", verdict)
	}
	if verdict.Reason != impl.ReasonDepth {
		t.Fatalf("drop reason = %q, want %q", verdict.Reason, impl.ReasonDepth)
	}
	if want := []uint32{100}; !reflect.DeepEqual(verdict.Stack, want) {
		t.Fatalf("stack = %v, want the original %v", verdict.Stack, want)
	}
	if stats := a.Stats(); stats.Pushed != 0 {
		t.Fatalf("stats = %+v, want no push counted", stats)
	}
}

func TestSwapReplacesTopLabelOnly(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	mustRegister(t, a, 200)
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{200}, OutInterface: "core1"},
	}})
	verdict := a.Forward("edge0", []uint32{100, 999}, false)
	if !verdict.Accepted {
		t.Fatalf("verdict = %+v, want the swapped packet forwarded", verdict)
	}
	if want := []uint32{200, 999}; !reflect.DeepEqual(verdict.Stack, want) {
		t.Fatalf("stack = %v, want %v", verdict.Stack, want)
	}
	if stats := a.Stats(); stats.Swapped != 1 || stats.Pushed != 0 || stats.Popped != 0 {
		t.Fatalf("stats = %+v, want exactly one swap", stats)
	}
}

func TestPopKeepsOuterLabel(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionPop, OutInterface: "core2"},
	}})
	verdict := a.Forward("edge0", []uint32{100, 999}, false)
	if !verdict.Accepted || !verdict.Delivered {
		t.Fatalf("verdict = %+v, want the popped packet forwarded", verdict)
	}
	if want := []uint32{999}; !reflect.DeepEqual(verdict.Stack, want) {
		t.Fatalf("stack = %v, want %v", verdict.Stack, want)
	}
	if stats := a.Stats(); stats.Popped != 1 {
		t.Fatalf("stats = %+v, want one pop", stats)
	}
}

func TestPopToEmptyBecomesUnlabelled(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionPop, OutInterface: ""},
	}})
	verdict := a.Forward("edge0", []uint32{100}, false)
	if !verdict.Accepted || !verdict.Delivered {
		t.Fatalf("verdict = %+v, want the packet forwarded unlabelled", verdict)
	}
	if len(verdict.Stack) != 0 {
		t.Fatalf("stack = %v, want an empty stack", verdict.Stack)
	}
	if stats := a.Stats(); stats.Popped != 1 || stats.Dropped != 0 {
		t.Fatalf("stats = %+v, want one pop and no drop", stats)
	}
}

func TestReservedLabelFromInterfaceIsDropped(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	verdict := a.Forward("edge0", []uint32{5}, false)
	if verdict.Accepted || verdict.Delivered {
		t.Fatalf("verdict = %+v, want the reserved label dropped", verdict)
	}
	if verdict.Reason != impl.ReasonReserved {
		t.Fatalf("drop reason = %q, want %q", verdict.Reason, impl.ReasonReserved)
	}
	if stats := a.Stats(); stats.Lookups != 0 || stats.Dropped != 1 {
		t.Fatalf("stats = %+v, want a drop without a lookup", stats)
	}
}

func TestReservedLabelBudgetForLocalPackets(t *testing.T) {
	a := impl.NewMplsLabelStackArbiter(impl.StackConfig{MaxDepth: 4, MaxEntries: 8, ReservedBudget: 1})
	mustTrust(t, a, "edge0")
	mustRegister(t, a, 5)
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  5,
		Action: impl.ForwardAction{Kind: impl.ActionPop, OutInterface: "core3"},
	}})
	first := a.Forward("edge0", []uint32{5}, true)
	if !first.Accepted || !first.Delivered {
		t.Fatalf("first verdict = %+v, want the local packet forwarded", first)
	}
	if stats := a.Stats(); stats.ReservedInjections != 1 {
		t.Fatalf("stats = %+v, want one reserved injection", stats)
	}
	second := a.Forward("edge0", []uint32{5}, true)
	if second.Accepted {
		t.Fatalf("second verdict = %+v, want the budget exceeded", second)
	}
	if second.Reason != impl.ReasonReservedBudget {
		t.Fatalf("drop reason = %q, want %q", second.Reason, impl.ReasonReservedBudget)
	}
}

func TestPublishRejectsInvalidActions(t *testing.T) {
	a := newArbiter(4)
	mustRegister(t, a, 200, 201)
	if _, err := a.PublishGeneration([]impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionPush},
	}}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty push error = %v, want ErrInvalidArgument", err)
	}
	if _, err := a.PublishGeneration([]impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: "rewrite", Labels: []uint32{200}},
	}}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("unknown action error = %v, want ErrInvalidArgument", err)
	}
	if _, err := a.PublishGeneration([]impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{200, 201}},
	}}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("multi-label swap error = %v, want ErrInvalidArgument", err)
	}
}

func TestForwardUsesSingleGenerationSnapshot(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	mustRegister(t, a, 300, 400)
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{300}, OutInterface: "core0"},
	}})
	const workers = 32
	var wg sync.WaitGroup
	start := make(chan struct{})
	verdicts := make(chan impl.StackVerdict, workers)
	errs := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		_, err := a.PublishGeneration([]impl.ForwardEntry{
			{Label: 100, Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{400}, OutInterface: "core1"}},
			{Label: 101, Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{400}, OutInterface: "core1"}},
		})
		if err != nil {
			errs <- err
		}
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			verdicts <- a.Forward("edge0", []uint32{100}, false)
		}()
	}
	close(start)
	wg.Wait()
	close(verdicts)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent publish error = %v", err)
	}
	count := 0
	for verdict := range verdicts {
		count++
		if !verdict.Accepted || len(verdict.Stack) != 1 {
			t.Fatalf("verdict = %+v, want an accepted single-label stack", verdict)
		}
		switch verdict.Generation {
		case 1:
			if verdict.Stack[0] != 300 {
				t.Fatalf("generation 1 stack = %v, want label 300", verdict.Stack)
			}
		case 2:
			if verdict.Stack[0] != 400 {
				t.Fatalf("generation 2 stack = %v, want label 400", verdict.Stack)
			}
		default:
			t.Fatalf("verdict = %+v, want a generation 1 or 2 decision", verdict)
		}
	}
	if count != workers {
		t.Fatalf("decisions = %d, want %d", count, workers)
	}
}

func TestStatsAndLastVerdict(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	if verdict := a.Forward("edge1", []uint32{100}, false); verdict.Reason != impl.ReasonUntrusted {
		t.Fatalf("untrusted verdict = %+v, want %q", verdict, impl.ReasonUntrusted)
	}
	if verdict := a.Forward("edge0", nil, false); !verdict.Accepted {
		t.Fatalf("unlabelled verdict = %+v, want an acceptance", verdict)
	}
	mustRegister(t, a, 300)
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionPush, Labels: []uint32{300}, OutInterface: "core0"},
	}})
	if verdict := a.Forward("edge0", []uint32{100}, false); !verdict.Accepted {
		t.Fatalf("push verdict = %+v, want an acceptance", verdict)
	}
	if verdict := a.Forward("edge0", []uint32{7}, false); verdict.Reason != impl.ReasonReserved {
		t.Fatalf("reserved verdict = %+v, want %q", verdict, impl.ReasonReserved)
	}
	stats := a.Stats()
	if stats.Forwarded != 2 || stats.Dropped != 2 || stats.Lookups != 1 || stats.Pushed != 1 || stats.Generations != 1 {
		t.Fatalf("stats = %+v, want two forwards, two drops, one lookup and one generation", stats)
	}
	if last := a.LastVerdict(); last.Reason != impl.ReasonReserved {
		t.Fatalf("last verdict = %+v, want the reserved label drop", last)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	a := newArbiter(4)
	mustTrust(t, a, "edge0")
	mustRegister(t, a, 300)
	mustPublish(t, a, []impl.ForwardEntry{{
		Label:  100,
		Action: impl.ForwardAction{Kind: impl.ActionSwap, Labels: []uint32{300}, OutInterface: "core0"},
	}})
	if verdict := a.Forward("edge0", []uint32{100}, false); !verdict.Accepted {
		t.Fatalf("forward before snapshot = %+v, want an acceptance", verdict)
	}
	before := a.Stats()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Generation() != 1 || !restored.Trusted("edge0") || !restored.LabelRegistered(300) {
		t.Fatalf("restored state = gen %d trusted %v registered %v", restored.Generation(), restored.Trusted("edge0"), restored.LabelRegistered(300))
	}
	verdict := restored.Forward("edge0", []uint32{100}, false)
	if !verdict.Accepted || len(verdict.Stack) != 1 || verdict.Stack[0] != 300 {
		t.Fatalf("verdict after restore = %+v, want label 300", verdict)
	}
	if got := restored.Stats(); got.Forwarded != before.Forwarded+1 || got.Generations != before.Generations {
		t.Fatalf("stats after restore = %+v, want %+v plus one forward", got, before)
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
}
