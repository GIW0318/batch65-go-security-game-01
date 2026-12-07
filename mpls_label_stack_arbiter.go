package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

	// PropagateTTL writes a hop count into the low eight bits of the top
	// stack entry. The other entries are left untouched.
	PropagateTTL bool
	TTL          uint32

	// InterfaceDefaults names the label implicitly pushed after a pop that
	// empties the stack. DefaultLabels is accepted as an equivalent spelling.
	InterfaceDefaults map[string]uint32
	DefaultLabels     map[string]uint32

	// RequiresLabel names interfaces that must leave with a non-empty stack.
	// RequireLabels is accepted as an equivalent spelling.
	RequiresLabel map[string]bool
	RequireLabels map[string]bool
}

// ForwardAction is the operation a forwarding entry applies to the top label.
type ForwardAction struct {
	Kind         string
	Labels       []uint32
	OutInterface string

	// DefaultLabel is used only when a pop empties the stack and the output
	// interface requires a label. RequireLabel marks that requirement for the
	// action's output interface. TTL is the hop count used by TTL propagation.
	DefaultLabel uint32
	RequireLabel bool
	TTL          uint32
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
	cfg.InterfaceDefaults = cloneLabelMap(cfg.InterfaceDefaults)
	cfg.DefaultLabels = cloneLabelMap(cfg.DefaultLabels)
	cfg.RequiresLabel = cloneBoolMap(cfg.RequiresLabel)
	cfg.RequireLabels = cloneBoolMap(cfg.RequireLabels)
	return &MplsLabelStackArbiter{
		cfg:        cfg,
		trusted:    make(map[string]bool),
		registered: make(map[uint32]bool),
		nextGen:    1,
	}
}

// Config returns the bounds the arbiter was built with.
func (a *MplsLabelStackArbiter) Config() StackConfig {
	cfg := a.cfg
	cfg.InterfaceDefaults = cloneLabelMap(cfg.InterfaceDefaults)
	cfg.DefaultLabels = cloneLabelMap(cfg.DefaultLabels)
	cfg.RequiresLabel = cloneBoolMap(cfg.RequiresLabel)
	cfg.RequireLabels = cloneBoolMap(cfg.RequireLabels)
	return cfg
}

// TrustInterface adds one interface to the trusted label forwarding set.
func (a *MplsLabelStackArbiter) TrustInterface(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrInvalidArgument
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.trusted[name] {
		return ErrInterfaceTrusted
	}
	a.trusted[name] = true
	return nil
}

// UntrustInterface removes one interface from the trusted set.
func (a *MplsLabelStackArbiter) UntrustInterface(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrInvalidArgument
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.trusted[name] {
		return ErrInterfaceUnknown
	}
	delete(a.trusted, name)
	return nil
}

// Trusted reports whether an interface is in the trusted set.
func (a *MplsLabelStackArbiter) Trusted(name string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.trusted[name]
}

// RegisterLabel records one label for the next generation.
func (a *MplsLabelStackArbiter) RegisterLabel(label uint32) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.registered[label] = true
	return nil
}

// LabelRegistered reports whether a label is registered.
func (a *MplsLabelStackArbiter) LabelRegistered(label uint32) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.registered[label]
}

// PublishGeneration validates the entries, freezes them into a new generation
// and returns the new generation number.
func (a *MplsLabelStackArbiter) PublishGeneration(entries []ForwardEntry) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.cfg.MaxEntries > 0 && len(entries) > a.cfg.MaxEntries {
		return 0, ErrEntryBudget
	}

	frozenEntries := make(map[uint32]ForwardAction, len(entries))
	for _, entry := range entries {
		if _, exists := frozenEntries[entry.Label]; exists {
			return 0, ErrDuplicateLabel
		}
		action, err := freezeAction(entry.Action, a.registered)
		if err != nil {
			return 0, err
		}
		frozenEntries[entry.Label] = action
	}

	labels := make(map[uint32]bool, len(a.registered))
	for label := range a.registered {
		labels[label] = true
	}

	number := a.nextGen
	if number <= 0 {
		if a.current != nil {
			number = a.current.number + 1
		} else {
			number = 1
		}
	}
	a.current = &labelGeneration{
		number:  number,
		entries: frozenEntries,
		labels:  labels,
	}
	a.nextGen = number + 1
	a.stats.Generations++
	return number, nil
}

// Generation returns the number of the generation used for lookups.
func (a *MplsLabelStackArbiter) Generation() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.current == nil {
		return 0
	}
	return a.current.number
}

// Forward decides one packet against the current generation snapshot.
func (a *MplsLabelStackArbiter) Forward(ingress string, stack []uint32, local bool) StackVerdict {
	a.mu.Lock()
	defer a.mu.Unlock()

	work := cloneStack(stack)
	verdict := StackVerdict{Stack: cloneStack(work)}

	if len(work) > 0 && !a.trusted[ingress] {
		verdict.Reason = ReasonUntrusted
		return a.finishVerdict(verdict)
	}

	if len(work) == 0 {
		verdict.Accepted = true
		verdict.Delivered = true
		return a.finishVerdict(verdict)
	}

	reserved := countReserved(work)
	if !local && reserved > 0 {
		verdict.Reason = ReasonReserved
		return a.finishVerdict(verdict)
	}
	if local && reserved > 0 {
		a.stats.ReservedInjections++
		if a.cfg.ReservedBudget > 0 && a.stats.ReservedInjections > a.cfg.ReservedBudget {
			verdict.Reason = ReasonReservedBudget
			return a.finishVerdict(verdict)
		}
	}

	generation := a.current
	if generation == nil {
		verdict.Reason = ReasonNoGeneration
		return a.finishVerdict(verdict)
	}
	verdict.Generation = generation.number

	if a.cfg.MaxDepth > 0 && len(work) > a.cfg.MaxDepth {
		verdict.Reason = ReasonDepth
		return a.finishVerdict(verdict)
	}

	a.stats.Lookups++
	action, found := generation.entries[work[0]]
	if !found {
		verdict.Reason = ReasonNoEntry
		return a.finishVerdict(verdict)
	}

	switch action.Kind {
	case ActionPush:
		if len(action.Labels) == 0 {
			verdict.Reason = ReasonAction
			return a.finishVerdict(verdict)
		}
		if a.cfg.MaxDepth <= 0 || len(work)+len(action.Labels) > a.cfg.MaxDepth {
			verdict.Reason = ReasonDepth
			return a.finishVerdict(verdict)
		}
		next := make([]uint32, 0, len(action.Labels)+len(work))
		next = append(next, action.Labels...)
		next = append(next, work...)
		work = next
		a.stats.Pushed++

	case ActionSwap:
		if len(action.Labels) != 1 {
			verdict.Reason = ReasonAction
			return a.finishVerdict(verdict)
		}
		work[0] = action.Labels[0]
		a.stats.Swapped++

	case ActionPop:
		if len(action.Labels) > 1 {
			verdict.Reason = ReasonAction
			return a.finishVerdict(verdict)
		}
		work = cloneStack(work[1:])
		a.stats.Popped++
		if len(work) == 0 && a.outputRequiresLabel(action) {
			if a.cfg.MaxDepth <= 0 {
				verdict.Stack = cloneStack(work)
				verdict.Reason = ReasonDepth
				return a.finishVerdict(verdict)
			}
			defaultLabel, ok := a.outputDefaultLabel(action)
			if !ok || !generation.labels[defaultLabel] {
				verdict.Stack = cloneStack(work)
				verdict.Reason = ReasonAction
				return a.finishVerdict(verdict)
			}
			work = []uint32{defaultLabel}
			a.stats.Pushed++
		}

	default:
		verdict.Reason = ReasonAction
		return a.finishVerdict(verdict)
	}

	if a.cfg.PropagateTTL && len(work) > 0 {
		hop := action.TTL
		if hop == 0 {
			hop = a.cfg.TTL
		}
		work[0] = (work[0] &^ 0xff) | (hop & 0xff)
	}

	verdict.Accepted = true
	verdict.Delivered = true
	verdict.OutInterface = action.OutInterface
	verdict.Stack = cloneStack(work)
	return a.finishVerdict(verdict)
}

// Stats reports the aggregate counters.
func (a *MplsLabelStackArbiter) Stats() StackStats {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.stats
}

// LastVerdict returns the most recent forwarding decision.
func (a *MplsLabelStackArbiter) LastVerdict() StackVerdict {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return cloneVerdict(a.last)
}

// Snapshot exports the trusted set, registered labels, current generation and
// counters.
func (a *MplsLabelStackArbiter) Snapshot() ([]byte, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	doc := snapshotDocument{
		Format:  snapshotFormat,
		Version: snapshotVersion,
		Stats:   a.stats,
		Last:    cloneVerdict(a.last),
	}

	for name := range a.trusted {
		doc.Trusted = append(doc.Trusted, name)
	}
	sort.Strings(doc.Trusted)

	for label := range a.registered {
		doc.Registered = append(doc.Registered, label)
	}
	sort.Slice(doc.Registered, func(i, j int) bool {
		return doc.Registered[i] < doc.Registered[j]
	})

	if a.current != nil {
		doc.Generation = a.current.number
		for label := range a.current.labels {
			doc.GenerationLabels = append(doc.GenerationLabels, label)
		}
		sort.Slice(doc.GenerationLabels, func(i, j int) bool {
			return doc.GenerationLabels[i] < doc.GenerationLabels[j]
		})
		for label, action := range a.current.entries {
			doc.Entries = append(doc.Entries, ForwardEntry{
				Label:  label,
				Action: cloneAction(action),
			})
		}
		sort.Slice(doc.Entries, func(i, j int) bool {
			return doc.Entries[i].Label < doc.Entries[j].Label
		})
	}

	return json.Marshal(doc)
}

// Restore replaces the whole state with a snapshot.
func (a *MplsLabelStackArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var doc snapshotDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrBadSnapshot
	}
	if doc.Format != snapshotFormat || doc.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if doc.Generation < 0 || !validStats(doc.Stats) {
		return ErrBadSnapshot
	}

	trusted := make(map[string]bool, len(doc.Trusted))
	for _, name := range doc.Trusted {
		if strings.TrimSpace(name) == "" || trusted[name] {
			return ErrBadSnapshot
		}
		trusted[name] = true
	}

	registered := make(map[uint32]bool, len(doc.Registered))
	for _, label := range doc.Registered {
		if registered[label] {
			return ErrBadSnapshot
		}
		registered[label] = true
	}

	if a.cfg.MaxEntries > 0 && len(doc.Entries) > a.cfg.MaxEntries {
		return ErrBadSnapshot
	}
	if doc.Generation == 0 && (len(doc.GenerationLabels) != 0 || len(doc.Entries) != 0) {
		return ErrBadSnapshot
	}

	generationLabels := make(map[uint32]bool, len(doc.GenerationLabels))
	for _, label := range doc.GenerationLabels {
		if generationLabels[label] || !registered[label] {
			return ErrBadSnapshot
		}
		generationLabels[label] = true
	}

	entries := make(map[uint32]ForwardAction, len(doc.Entries))
	for _, entry := range doc.Entries {
		if doc.Generation <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := entries[entry.Label]; exists {
			return ErrBadSnapshot
		}
		action, err := freezeAction(entry.Action, generationLabels)
		if err != nil {
			return ErrBadSnapshot
		}
		entries[entry.Label] = action
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.current != nil && doc.Generation <= a.current.number {
		return ErrBadSnapshot
	}
	if doc.Generation == maxInt {
		return ErrBadSnapshot
	}

	var current *labelGeneration
	if doc.Generation > 0 {
		current = &labelGeneration{
			number:  doc.Generation,
			entries: entries,
			labels:  generationLabels,
		}
	}

	a.trusted = trusted
	a.registered = registered
	a.current = current
	if doc.Generation > 0 && doc.Generation >= a.nextGen {
		a.nextGen = doc.Generation + 1
	}
	a.stats = doc.Stats
	a.last = cloneVerdict(doc.Last)
	return nil
}

const (
	snapshotFormat  = "mpls-label-stack-arbiter"
	snapshotVersion = 1
	maxInt          = int(^uint(0) >> 1)
)

type snapshotDocument struct {
	Format           string         `json:"format"`
	Version          int            `json:"version"`
	Trusted          []string       `json:"trusted"`
	Registered       []uint32       `json:"registered"`
	Generation       int            `json:"generation"`
	GenerationLabels []uint32       `json:"generation_labels"`
	Entries          []ForwardEntry `json:"entries"`
	Stats            StackStats     `json:"stats"`
	Last             StackVerdict   `json:"last"`
}

func freezeAction(action ForwardAction, registered map[uint32]bool) (ForwardAction, error) {
	frozen := cloneAction(action)
	if action.DefaultLabel != 0 && !registered[action.DefaultLabel] {
		return ForwardAction{}, ErrLabelUnregistered
	}
	switch action.Kind {
	case ActionPush:
		if len(action.Labels) == 0 {
			return ForwardAction{}, ErrInvalidArgument
		}
		for _, label := range action.Labels {
			if !registered[label] {
				return ForwardAction{}, ErrLabelUnregistered
			}
		}
	case ActionSwap:
		if len(action.Labels) != 1 {
			return ForwardAction{}, ErrInvalidArgument
		}
		if !registered[action.Labels[0]] {
			return ForwardAction{}, ErrLabelUnregistered
		}
	case ActionPop:
		if len(action.Labels) > 1 {
			return ForwardAction{}, ErrInvalidArgument
		}
		if len(action.Labels) == 1 && !registered[action.Labels[0]] {
			return ForwardAction{}, ErrLabelUnregistered
		}
	default:
		return ForwardAction{}, ErrInvalidArgument
	}
	return frozen, nil
}

func (a *MplsLabelStackArbiter) outputRequiresLabel(action ForwardAction) bool {
	if action.RequireLabel {
		return true
	}
	if a.cfg.RequiresLabel[action.OutInterface] || a.cfg.RequireLabels[action.OutInterface] {
		return true
	}
	if _, ok := a.interfaceDefault(action.OutInterface); ok {
		return true
	}
	return false
}

func (a *MplsLabelStackArbiter) outputDefaultLabel(action ForwardAction) (uint32, bool) {
	if action.DefaultLabel > 0 {
		return action.DefaultLabel, true
	}
	if action.Kind == ActionPop && len(action.Labels) == 1 {
		return action.Labels[0], true
	}
	return a.interfaceDefault(action.OutInterface)
}

func (a *MplsLabelStackArbiter) interfaceDefault(name string) (uint32, bool) {
	if label, ok := a.cfg.InterfaceDefaults[name]; ok {
		return label, true
	}
	label, ok := a.cfg.DefaultLabels[name]
	return label, ok
}

func (a *MplsLabelStackArbiter) finishVerdict(verdict StackVerdict) StackVerdict {
	if verdict.Accepted {
		a.stats.Forwarded++
	} else {
		a.stats.Dropped++
	}
	a.last = cloneVerdict(verdict)
	return cloneVerdict(verdict)
}

func countReserved(stack []uint32) int {
	count := 0
	for _, label := range stack {
		if label >= ReservedLabelMin && label <= ReservedLabelMax {
			count++
		}
	}
	return count
}

func validStats(stats StackStats) bool {
	return stats.Forwarded >= 0 &&
		stats.Dropped >= 0 &&
		stats.Pushed >= 0 &&
		stats.Popped >= 0 &&
		stats.Swapped >= 0 &&
		stats.Lookups >= 0 &&
		stats.ReservedInjections >= 0 &&
		stats.Generations >= 0
}

func cloneStack(stack []uint32) []uint32 {
	if stack == nil {
		return nil
	}
	return append([]uint32{}, stack...)
}

func cloneAction(action ForwardAction) ForwardAction {
	action.Labels = cloneStack(action.Labels)
	return action
}

func cloneVerdict(verdict StackVerdict) StackVerdict {
	verdict.Stack = cloneStack(verdict.Stack)
	return verdict
}

func cloneLabelMap(in map[string]uint32) map[string]uint32 {
	if in == nil {
		return nil
	}
	out := make(map[string]uint32, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneBoolMap(in map[string]bool) map[string]bool {
	if in == nil {
		return nil
	}
	out := make(map[string]bool, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
