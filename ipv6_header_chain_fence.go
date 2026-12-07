package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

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

const (
	snapshotMagic   = "gsb/batch65-go-safety-net-11/ipv6-header-chain-fence"
	snapshotVersion = 1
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

type chainSnapshot struct {
	Magic   string          `json:"magic"`
	Version int             `json:"version"`
	Stats   ChainStats      `json:"stats"`
	Last    ChainVerdict    `json:"last"`
	Path    []uint8         `json:"path"`
	Options []OptionVerdict `json:"options"`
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
	f.mu.Lock()
	defer f.mu.Unlock()

	f.stats.Inspected++

	var path []uint8
	var options []OptionVerdict
	var totalOptions int
	var seenHop, seenDestination, seenFragment, hasFragment bool
	var destinationCount int
	var atomicFragment bool

	drop := func(reason string, receipt bool) ChainVerdict {
		verdict := ChainVerdict{
			Accepted:       false,
			AtomicFragment: false,
			Delivered:      false,
			Receipt:        receipt,
			DropReason:     reason,
		}
		f.stats.Dropped++
		if receipt {
			f.stats.Receipts++
		}
		f.path = path
		f.options = options
		f.last = verdict
		return verdict
	}

	for i := range headers {
		header := &headers[i]

		if f.cfg.MaxHeaders > 0 && i+1 > f.cfg.MaxHeaders {
			return drop(ReasonHeaderLimit, false)
		}
		if f.cfg.MaxHeaderLen > 0 && header.Length > f.cfg.MaxHeaderLen {
			return drop(ReasonHeaderLen, false)
		}
		if f.cfg.MaxOptions > 0 && totalOptions+len(header.Options) > f.cfg.MaxOptions {
			return drop(ReasonOptionLimit, false)
		}

		switch header.Kind {
		case HeaderHopByHop:
			if i != 0 || seenHop {
				return drop(ReasonOrder, false)
			}
			seenHop = true
		case HeaderRouting:
			if seenDestination {
				return drop(ReasonOrder, false)
			}
		case HeaderFragment:
			if seenFragment {
				return drop(ReasonDuplicate, false)
			}
			seenFragment = true
			hasFragment = true
			atomicFragment = header.FragmentOffset == 0 && !header.MoreFragments
		case HeaderDestination:
			if destinationCount >= 2 {
				return drop(ReasonOrder, false)
			}
			destinationCount++
			seenDestination = true
		}

		path = append(path, header.Kind)
		totalOptions += len(header.Options)

		for _, option := range header.Options {
			action := option.Action & 0x03
			optionVerdict := OptionVerdict{
				HeaderIndex: i,
				Kind:        option.Kind,
				Action:      action,
				Data:        cloneBytes(option.Data),
			}

			switch action {
			case ActionSkip:
				optionVerdict.Skip = true
				options = append(options, optionVerdict)
			case ActionDiscard:
				optionVerdict.Drop = true
				options = append(options, optionVerdict)
				return drop("", false)
			case ActionDiscardWithReceipt:
				optionVerdict.Drop = true
				optionVerdict.Receipt = true
				options = append(options, optionVerdict)
				return drop("", true)
			case ActionReceiptIfUnicast:
				optionVerdict.Drop = true
				if unicastSource {
					optionVerdict.Receipt = true
					options = append(options, optionVerdict)
					return drop("", true)
				}
				options = append(options, optionVerdict)
				return drop("", false)
			}
		}
	}

	verdict := ChainVerdict{
		Accepted:       true,
		AtomicFragment: atomicFragment,
		Delivered:      true,
	}
	if hasFragment && !atomicFragment {
		verdict.Delivered = false
	}

	f.stats.Accepted++
	if atomicFragment {
		f.stats.Atomic++
	}
	f.path = path
	f.options = options
	f.last = verdict
	return verdict
}

// OptionVerdicts returns the option dispositions of the most recent
// inspection.
func (f *Ipv6HeaderChainFence) OptionVerdicts() []OptionVerdict {
	f.mu.Lock()
	defer f.mu.Unlock()
	return cloneOptionVerdicts(f.options)
}

// CursorPath returns the header kinds the cursor consumed during the most
// recent inspection.
func (f *Ipv6HeaderChainFence) CursorPath() []uint8 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return cloneUint8(f.path)
}

// LastVerdict returns the decision of the most recent inspection.
func (f *Ipv6HeaderChainFence) LastVerdict() ChainVerdict {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

// Receipts reports how many discard receipts have been issued.
func (f *Ipv6HeaderChainFence) Receipts() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stats.Receipts
}

// Stats reports the aggregate counters.
func (f *Ipv6HeaderChainFence) Stats() ChainStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stats
}

// Reset clears the counters and the per-chain state.
func (f *Ipv6HeaderChainFence) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stats = ChainStats{}
	f.path = nil
	f.options = nil
	f.last = ChainVerdict{}
}

// Snapshot exports the counters and the most recent decision.
func (f *Ipv6HeaderChainFence) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	state := chainSnapshot{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Stats:   f.stats,
		Last:    f.last,
		Path:    cloneUint8(f.path),
		Options: cloneOptionVerdicts(f.options),
	}
	return json.Marshal(state)
}

// Restore replaces the state with a snapshot.
func (f *Ipv6HeaderChainFence) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var state chainSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&state); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if state.Magic != snapshotMagic || state.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.stats = state.Stats
	f.last = state.Last
	f.path = cloneUint8(state.Path)
	f.options = cloneOptionVerdicts(state.Options)
	return nil
}

func cloneBytes(in []byte) []byte {
	if in == nil {
		return nil
	}
	out := make([]byte, len(in))
	copy(out, in)
	return out
}

func cloneUint8(in []uint8) []uint8 {
	if in == nil {
		return nil
	}
	out := make([]uint8, len(in))
	copy(out, in)
	return out
}

func cloneOptionVerdicts(in []OptionVerdict) []OptionVerdict {
	if in == nil {
		return nil
	}
	out := make([]OptionVerdict, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Data = cloneBytes(in[i].Data)
	}
	return out
}
