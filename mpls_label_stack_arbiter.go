package task

import (
	"errors"
	"sync"
)

// errNotImplemented marks every operation whose behaviour still has to be
// supplied.
var errNotImplemented = errors.New("not implemented")

// Errors reported while maintaining trusted interfaces, label registrations
// and forwarding generations.
var (
	ErrInvalidArgument   = errors.New("invalid label stack argument")
	ErrInterfaceUnknown  = errors.New("interface unknown")
	ErrInterfaceTrusted  = errors.New("interface already trusted")
	ErrEntryBudget       = errors.New("forwarding entry budget exceeded")
	ErrDuplicateLabel    = errors.New("duplicate forwarding entry")
	ErrLabelUnregistered = errors.New("label not registered for the generation")
	ErrReservedLabel     = errors.New("reserved label injected from an interface")
	ErrReservedBudget    = errors.New("reserved label budget exceeded")
	ErrBadSnapshot       = errors.New("malformed label stack snapshot")
)

// ReservedLabelMin and ReservedLabelMax delimit the reserved label space that
// interfaces may not inject.
const (
	ReservedLabelMin uint32 = 0
	ReservedLabelMax uint32 = 15
)

// Forwarding action kinds.
const (
	ActionPush = "push"
	ActionSwap = "swap"
	ActionPop  = "pop"
)

// Reasons recorded on a forwarding verdict.
const (
	ReasonUntrusted      = "untrusted"
	ReasonReserved       = "reserved"
	ReasonReservedBudget = "reserved-budget"
	ReasonNoGeneration   = "no-generation"
	ReasonNoEntry        = "no-entry"
	ReasonDepth          = "depth"
	ReasonAction         = "invalid-action"
)

// StackConfig bounds the stack depth, the entries of one generation and the
// reserved label injections. A non-positive bound means unlimited, except for
// MaxDepth where a non-positive value means no labels may be pushed.
type StackConfig struct {
	MaxDepth       int
	MaxEntries     int
	ReservedBudget int
}

// ForwardAction is the operation a forwarding entry applies to the top label.
type ForwardAction struct {
	Kind         string
	Labels       []uint32
	OutInterface string
}

// ForwardEntry binds one top label to one forwarding action.
type ForwardEntry struct {
	Label  uint32
	Action ForwardAction
}

// StackVerdict is the decision produced for one packet.
type StackVerdict struct {
	Accepted     bool
	Delivered    bool
	OutInterface string
	Stack        []uint32
	Generation   int
	Reason       string
}

// StackStats counts packets and label operations since construction.
type StackStats struct {
	Forwarded          int
	Dropped            int
	Pushed             int
	Popped             int
	Swapped            int
	Lookups            int
	ReservedInjections int
	Generations        int
}

// labelGeneration is one immutable forwarding snapshot.
type labelGeneration struct {
	number  int
	entries map[uint32]ForwardAction
	labels  map[uint32]bool
}

// MplsLabelStackArbiter owns the trusted interface set, the registered label
// set and the immutable forwarding generation used for lookups.
type MplsLabelStackArbiter struct {
	cfg StackConfig

	mu         sync.RWMutex
	trusted    map[string]bool
	registered map[uint32]bool
	current    *labelGeneration
	nextGen    int
	stats      StackStats
	last       StackVerdict
}

// NewMplsLabelStackArbiter builds an arbiter with the given bounds.
func NewMplsLabelStackArbiter(cfg StackConfig) *MplsLabelStackArbiter {
	return &MplsLabelStackArbiter{
		cfg:        cfg,
		trusted:    make(map[string]bool),
		registered: make(map[uint32]bool),
	}
}

// Config returns the bounds the arbiter was built with.
func (a *MplsLabelStackArbiter) Config() StackConfig {
	return a.cfg
}

// TrustInterface adds one interface to the trusted label forwarding set.
func (a *MplsLabelStackArbiter) TrustInterface(name string) error {
	return errNotImplemented
}

// UntrustInterface removes one interface from the trusted set.
func (a *MplsLabelStackArbiter) UntrustInterface(name string) error {
	return errNotImplemented
}

// Trusted reports whether an interface is in the trusted set.
func (a *MplsLabelStackArbiter) Trusted(name string) bool {
	return false
}

// RegisterLabel records one label for the next generation.
func (a *MplsLabelStackArbiter) RegisterLabel(label uint32) error {
	return errNotImplemented
}

// LabelRegistered reports whether a label is registered.
func (a *MplsLabelStackArbiter) LabelRegistered(label uint32) bool {
	return false
}

// PublishGeneration validates the entries, freezes them into a new generation
// and returns the new generation number.
func (a *MplsLabelStackArbiter) PublishGeneration(entries []ForwardEntry) (int, error) {
	return 0, errNotImplemented
}

// Generation returns the number of the generation used for lookups.
func (a *MplsLabelStackArbiter) Generation() int {
	return 0
}

// Forward decides one packet against the current generation snapshot.
func (a *MplsLabelStackArbiter) Forward(ingress string, stack []uint32, local bool) StackVerdict {
	return StackVerdict{}
}

// Stats reports the aggregate counters.
func (a *MplsLabelStackArbiter) Stats() StackStats {
	return StackStats{}
}

// LastVerdict returns the most recent forwarding decision.
func (a *MplsLabelStackArbiter) LastVerdict() StackVerdict {
	return StackVerdict{}
}

// Snapshot exports the trusted set, registered labels, current generation and
// counters.
func (a *MplsLabelStackArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole state with a snapshot.
func (a *MplsLabelStackArbiter) Restore(data []byte) error {
	return errNotImplemented
}
