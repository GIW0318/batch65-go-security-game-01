package task

import (
	"errors"
	"sync"
)

// errNotImplemented marks every operation whose behaviour still has to be
// supplied.
var errNotImplemented = errors.New("not implemented")

// ErrBadSnapshot reports a snapshot payload that cannot be recognised.
var ErrBadSnapshot = errors.New("malformed header chain snapshot")

// Extension header kinds tracked by the fence.
const (
	HeaderHopByHop    uint8 = 0
	HeaderRouting     uint8 = 43
	HeaderFragment    uint8 = 44
	HeaderDestination uint8 = 60
)

// Option action bits, taken from the two high bits of an option type.
const (
	ActionSkip               uint8 = 0
	ActionDiscard            uint8 = 1
	ActionDiscardWithReceipt uint8 = 2
	ActionReceiptIfUnicast   uint8 = 3
)

// Drop reasons recorded on a verdict.
const (
	ReasonOrder       = "order"
	ReasonDuplicate   = "duplicate"
	ReasonHeaderLimit = "header-budget"
	ReasonHeaderLen   = "header-length"
	ReasonOptionLimit = "option-budget"
)

// ChainConfig bounds the work one chain may cost. A non-positive bound means
// unlimited.
type ChainConfig struct {
	MaxHeaders   int
	MaxHeaderLen int
	MaxOptions   int
}

// ChainOption is one option carried inside an extension header. Action holds
// the two high bits of the option type.
type ChainOption struct {
	Kind   uint8
	Action uint8
	Data   []byte
}

// ExtensionHeader is one extension header presented to the fence. Segments is
// the remaining segment count of a routing header; FragmentOffset and
// MoreFragments describe a fragment header.
type ExtensionHeader struct {
	Kind           uint8
	Length         int
	Segments       int
	FragmentOffset int
	MoreFragments  bool
	Options        []ChainOption
}

// ChainVerdict is the single decision produced for a whole chain.
type ChainVerdict struct {
	Accepted       bool
	AtomicFragment bool
	Delivered      bool
	Receipt        bool
	DropReason     string
}

// OptionVerdict is the disposition of one option.
type OptionVerdict struct {
	HeaderIndex int
	Kind        uint8
	Action      uint8
	Skip        bool
	Drop        bool
	Receipt     bool
	Data        []byte
}

// ChainStats counts chain decisions since construction or the last reset.
type ChainStats struct {
	Inspected int
	Accepted  int
	Atomic    int
	Dropped   int
	Receipts  int
}

// Ipv6HeaderChainFence validates one extension header chain at a time and
// keeps aggregate counters for the chains it has seen.
type Ipv6HeaderChainFence struct {
	cfg ChainConfig

	mu      sync.Mutex
	stats   ChainStats
	path    []uint8
	options []OptionVerdict
	last    ChainVerdict
}

// NewIpv6HeaderChainFence builds a fence with the given bounds.
func NewIpv6HeaderChainFence(cfg ChainConfig) *Ipv6HeaderChainFence {
	return &Ipv6HeaderChainFence{cfg: cfg}
}

// Config returns the bounds the fence was built with.
func (f *Ipv6HeaderChainFence) Config() ChainConfig {
	return f.cfg
}

// Inspect walks the chain in order and returns the single verdict for it.
func (f *Ipv6HeaderChainFence) Inspect(headers []ExtensionHeader, unicastSource bool) ChainVerdict {
	return ChainVerdict{}
}

// OptionVerdicts returns the option dispositions of the most recent
// inspection.
func (f *Ipv6HeaderChainFence) OptionVerdicts() []OptionVerdict {
	return nil
}

// CursorPath returns the header kinds the cursor consumed during the most
// recent inspection.
func (f *Ipv6HeaderChainFence) CursorPath() []uint8 {
	return nil
}

// LastVerdict returns the decision of the most recent inspection.
func (f *Ipv6HeaderChainFence) LastVerdict() ChainVerdict {
	return ChainVerdict{}
}

// Receipts reports how many discard receipts have been issued.
func (f *Ipv6HeaderChainFence) Receipts() int {
	return 0
}

// Stats reports the aggregate counters.
func (f *Ipv6HeaderChainFence) Stats() ChainStats {
	return ChainStats{}
}

// Reset clears the counters and the per-chain state.
func (f *Ipv6HeaderChainFence) Reset() {
}

// Snapshot exports the counters and the most recent decision.
func (f *Ipv6HeaderChainFence) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the state with a snapshot.
func (f *Ipv6HeaderChainFence) Restore(data []byte) error {
	return errNotImplemented
}
