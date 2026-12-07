package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-safety-net-11"
)

func newFence() *impl.Ipv6HeaderChainFence {
	return impl.NewIpv6HeaderChainFence(impl.ChainConfig{MaxHeaders: 4, MaxHeaderLen: 64, MaxOptions: 8})
}

func TestEmptyChainIsAccepted(t *testing.T) {
	f := newFence()
	verdict := f.Inspect(nil, true)
	if !verdict.Accepted || !verdict.Delivered || verdict.AtomicFragment {
		t.Fatalf("verdict = %+v, want a plain accepted delivery", verdict)
	}
	if stats := f.Stats(); stats.Inspected != 1 || stats.Accepted != 1 || stats.Dropped != 0 {
		t.Fatalf("stats = %+v, want one accepted chain", stats)
	}
	if path := f.CursorPath(); len(path) != 0 {
		t.Fatalf("cursor path = %v, want empty", path)
	}
}

func TestHopByHopMustLeadTheChain(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderDestination, Length: 8},
		{Kind: impl.HeaderHopByHop, Length: 8},
	}, true)
	if verdict.Accepted || verdict.Delivered {
		t.Fatalf("verdict = %+v, want the chain dropped", verdict)
	}
	if verdict.DropReason != impl.ReasonOrder {
		t.Fatalf("drop reason = %q, want %q", verdict.DropReason, impl.ReasonOrder)
	}
	if stats := f.Stats(); stats.Inspected != 1 || stats.Dropped != 1 || stats.Accepted != 0 {
		t.Fatalf("stats = %+v, want one dropped chain", stats)
	}
}

func TestRoutingHeaderMustPrecedeDestination(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderDestination, Length: 8},
		{Kind: impl.HeaderRouting, Length: 8, Segments: 2},
	}, true)
	if verdict.Accepted || verdict.Delivered {
		t.Fatalf("verdict = %+v, want the chain dropped", verdict)
	}
	if verdict.DropReason != impl.ReasonOrder {
		t.Fatalf("drop reason = %q, want %q", verdict.DropReason, impl.ReasonOrder)
	}
	if path := f.CursorPath(); len(path) != 1 || path[0] != impl.HeaderDestination {
		t.Fatalf("cursor path = %v, want the cursor to stop after the destination header", path)
	}
}

func TestHopByHopAfterFragmentIsDropped(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderFragment, Length: 8, FragmentOffset: 0},
		{Kind: impl.HeaderHopByHop, Length: 8},
	}, true)
	if verdict.Accepted || verdict.Delivered {
		t.Fatalf("verdict = %+v, want the chain dropped", verdict)
	}
	if verdict.DropReason != impl.ReasonOrder {
		t.Fatalf("drop reason = %q, want %q", verdict.DropReason, impl.ReasonOrder)
	}
}

func TestHeaderCountBudgetIsEnforced(t *testing.T) {
	f := impl.NewIpv6HeaderChainFence(impl.ChainConfig{MaxHeaders: 2, MaxHeaderLen: 64, MaxOptions: 8})
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderHopByHop, Length: 8},
		{Kind: impl.HeaderRouting, Length: 8, Segments: 1},
		{Kind: impl.HeaderFragment, Length: 8},
	}, true)
	if verdict.Accepted || verdict.Delivered {
		t.Fatalf("verdict = %+v, want the chain dropped", verdict)
	}
	if verdict.DropReason != impl.ReasonHeaderLimit {
		t.Fatalf("drop reason = %q, want %q", verdict.DropReason, impl.ReasonHeaderLimit)
	}
}

func TestHeaderLengthBudgetIsEnforced(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderHopByHop, Length: 128},
	}, true)
	if verdict.Accepted {
		t.Fatalf("verdict = %+v, want the oversized header dropped", verdict)
	}
	if verdict.DropReason != impl.ReasonHeaderLen {
		t.Fatalf("drop reason = %q, want %q", verdict.DropReason, impl.ReasonHeaderLen)
	}
}

func TestOptionCountBudgetIsEnforced(t *testing.T) {
	f := impl.NewIpv6HeaderChainFence(impl.ChainConfig{MaxHeaders: 4, MaxHeaderLen: 64, MaxOptions: 2})
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderHopByHop, Length: 32, Options: []impl.ChainOption{
			{Kind: 5, Action: impl.ActionSkip},
			{Kind: 6, Action: impl.ActionSkip},
			{Kind: 7, Action: impl.ActionSkip},
		}},
	}, true)
	if verdict.Accepted {
		t.Fatalf("verdict = %+v, want the option-heavy chain dropped", verdict)
	}
	if verdict.DropReason != impl.ReasonOptionLimit {
		t.Fatalf("drop reason = %q, want %q", verdict.DropReason, impl.ReasonOptionLimit)
	}
}

func TestSkipActionKeepsOptionData(t *testing.T) {
	f := newFence()
	f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderHopByHop, Length: 16, Options: []impl.ChainOption{
			{Kind: 0x1e, Action: impl.ActionSkip, Data: []byte{0x01, 0x02}},
		}},
	}, true)
	if verdict := f.LastVerdict(); !verdict.Accepted || !verdict.Delivered || verdict.Receipt {
		t.Fatalf("verdict = %+v, want a receipt-free acceptance", verdict)
	}
	options := f.OptionVerdicts()
	if len(options) != 1 {
		t.Fatalf("option verdicts = %+v, want exactly one", options)
	}
	if !options[0].Skip || options[0].Drop || options[0].Kind != 0x1e {
		t.Fatalf("option verdict = %+v, want a skipped option of kind 0x1e", options[0])
	}
	if len(options[0].Data) != 2 || options[0].Data[0] != 0x01 || options[0].Data[1] != 0x02 {
		t.Fatalf("option data = %v, want the original bytes", options[0].Data)
	}
}

func TestDiscardActionDropsSilently(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderHopByHop, Length: 16, Options: []impl.ChainOption{
			{Kind: 0x22, Action: impl.ActionDiscard},
		}},
	}, true)
	if verdict.Accepted || verdict.Delivered || verdict.Receipt {
		t.Fatalf("verdict = %+v, want a silent drop", verdict)
	}
	if f.Receipts() != 0 {
		t.Fatalf("receipts = %d, want 0", f.Receipts())
	}
	options := f.OptionVerdicts()
	if len(options) != 1 || !options[0].Drop || options[0].Receipt {
		t.Fatalf("option verdicts = %+v, want one silent drop", options)
	}
}

func TestDiscardWithReceiptCounts(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderHopByHop, Length: 16, Options: []impl.ChainOption{
			{Kind: 0x42, Action: impl.ActionDiscardWithReceipt},
		}},
	}, true)
	if verdict.Accepted || verdict.Delivered || !verdict.Receipt {
		t.Fatalf("verdict = %+v, want a drop with a receipt", verdict)
	}
	if f.Receipts() != 1 {
		t.Fatalf("receipts = %d, want 1", f.Receipts())
	}
	if stats := f.Stats(); stats.Receipts != 1 || stats.Dropped != 1 {
		t.Fatalf("stats = %+v, want one receipted drop", stats)
	}
}

func TestUnknownOptionFollowsActionBits(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderDestination, Length: 16, Options: []impl.ChainOption{
			{Kind: 0x99, Action: impl.ActionSkip, Data: []byte{0x7f}},
		}},
	}, true)
	if !verdict.Accepted || !verdict.Delivered {
		t.Fatalf("verdict = %+v, want an acceptance for a skipped unknown option", verdict)
	}
	options := f.OptionVerdicts()
	if len(options) != 1 || options[0].Kind != 0x99 || !options[0].Skip {
		t.Fatalf("option verdicts = %+v, want the unknown option skipped", options)
	}
	if len(options[0].Data) != 1 || options[0].Data[0] != 0x7f {
		t.Fatalf("option data = %v, want the original byte", options[0].Data)
	}
}

func TestAtomicFragmentIsMarked(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderFragment, Length: 8, FragmentOffset: 0, MoreFragments: false},
	}, true)
	if !verdict.Accepted || !verdict.AtomicFragment || !verdict.Delivered {
		t.Fatalf("verdict = %+v, want an accepted atomic fragment", verdict)
	}
	if stats := f.Stats(); stats.Atomic != 1 || stats.Accepted != 1 {
		t.Fatalf("stats = %+v, want one atomic acceptance", stats)
	}
}

func TestNonAtomicFragmentIsDeferred(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderFragment, Length: 8, FragmentOffset: 512, MoreFragments: true},
	}, true)
	if !verdict.Accepted {
		t.Fatalf("verdict = %+v, want the fragment chain accepted", verdict)
	}
	if verdict.AtomicFragment || verdict.Delivered {
		t.Fatalf("verdict = %+v, want a deferred non-atomic fragment", verdict)
	}
	if stats := f.Stats(); stats.Atomic != 0 || stats.Accepted != 1 {
		t.Fatalf("stats = %+v, want no atomic acceptance", stats)
	}
}

func TestCursorPathAndStatsAccumulate(t *testing.T) {
	f := newFence()
	verdict := f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderHopByHop, Length: 8},
		{Kind: impl.HeaderRouting, Length: 8, Segments: 3},
		{Kind: impl.HeaderDestination, Length: 8},
	}, true)
	if !verdict.Accepted {
		t.Fatalf("verdict = %+v, want the ordered chain accepted", verdict)
	}
	path := f.CursorPath()
	if len(path) != 3 || path[0] != impl.HeaderHopByHop || path[1] != impl.HeaderRouting || path[2] != impl.HeaderDestination {
		t.Fatalf("cursor path = %v, want [0 43 60]", path)
	}
	if last := f.LastVerdict(); !last.Accepted {
		t.Fatalf("last verdict = %+v, want the accepted decision", last)
	}
	if stats := f.Stats(); stats.Inspected != 1 || stats.Accepted != 1 || stats.Dropped != 0 || stats.Receipts != 0 {
		t.Fatalf("stats = %+v, want one clean acceptance", stats)
	}
}

func TestSnapshotRestorePreservesCounters(t *testing.T) {
	f := newFence()
	f.Inspect([]impl.ExtensionHeader{
		{Kind: impl.HeaderHopByHop, Length: 16, Options: []impl.ChainOption{
			{Kind: 0x2a, Action: impl.ActionDiscardWithReceipt},
		}},
	}, true)
	before := f.Stats()
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newFence()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Stats(); got != before {
		t.Fatalf("restored stats = %+v, want %+v", got, before)
	}
	if got := restored.LastVerdict(); got.DropReason != f.LastVerdict().DropReason || got.Receipt != f.LastVerdict().Receipt {
		t.Fatalf("restored verdict = %+v, want %+v", got, f.LastVerdict())
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if got := restored.Stats(); got != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", got, before)
	}
}
