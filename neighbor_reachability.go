package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"sync"
)

// Errors reported while maintaining neighbor reachability.
var (
	ErrInvalidAdvertisement = errors.New("invalid neighbor advertisement")
	ErrInvalidNeighbor      = errors.New("invalid neighbor address")
	ErrNeighborNotFound     = errors.New("neighbor not found")
	ErrNeighborUnreachable  = errors.New("neighbor unreachable")
	ErrInvalidStep          = errors.New("invalid step count")
	ErrBadSnapshot          = errors.New("malformed reachability snapshot")
)

// NeighborState is the reachability state of one neighbor cache entry.
type NeighborState string

// Reachability states reached through advertisements and logical steps.
const (
	NeighborIncomplete  NeighborState = "incomplete"
	NeighborReachable   NeighborState = "reachable"
	NeighborStale       NeighborState = "stale"
	NeighborDelay       NeighborState = "delay"
	NeighborProbe       NeighborState = "probe"
	NeighborUnreachable NeighborState = "unreachable"
)

// ReachabilityConfig carries the probe budget and the number of steps a
// confirmed entry stays reachable. Non-positive values are normalized.
type ReachabilityConfig struct {
	ProbeLimit     int
	ReachableSteps int
}

// NeighborEntry is one neighbor cache entry.
type NeighborEntry struct {
	Address           string
	LinkAddress       string
	State             NeighborState
	LastConfirmedStep int
	ProbesLeft        int
	Router            bool
}

// NeighborAdvertisement is the subset of a neighbor advertisement that
// matters to the reachability table.
type NeighborAdvertisement struct {
	Source      string
	Target      string
	LinkAddress string
	Router      bool
}

// NeighborStats reports the number of entries per state and the counters of
// probes and ignored advertisements.
type NeighborStats struct {
	Entries     int
	Incomplete  int
	Reachable   int
	Stale       int
	Delay       int
	Probe       int
	Unreachable int
	ProbesSent  int
	Ignored     int
}

// NeighborReachabilityTable owns all neighbor cache entries and the logical
// step used to drive their transitions.
type NeighborReachabilityTable struct {
	mu         sync.Mutex
	cfg        ReachabilityConfig
	step       int
	entries    map[string]*NeighborEntry
	probesSent int
	ignored    int
}

// NewNeighborReachabilityTable builds an empty table with normalized limits.
func NewNeighborReachabilityTable(cfg ReachabilityConfig) *NeighborReachabilityTable {
	return &NeighborReachabilityTable{
		cfg:     normalizeConfig(cfg),
		entries: make(map[string]*NeighborEntry),
	}
}

// Config returns the effective limits.
func (t *NeighborReachabilityTable) Config() ReachabilityConfig {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cfg
}

// Advance moves the logical step and applies every step-driven transition.
func (t *NeighborReachabilityTable) Advance(steps int) error {
	if steps < 0 {
		return ErrInvalidStep
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if steps == 0 {
		return nil
	}

	t.step += steps
	for _, address := range t.sortedAddresses() {
		entry := t.entries[address]
		if t.advanceEntry(entry, steps) {
			delete(t.entries, address)
		}
	}
	return nil
}

// Step returns the current logical step.
func (t *NeighborReachabilityTable) Step() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.step
}

// Advertise applies one neighbor advertisement.
func (t *NeighborReachabilityTable) Advertise(adv NeighborAdvertisement) error {
	if adv.Source == "" || adv.Target == "" || adv.LinkAddress == "" {
		return ErrInvalidAdvertisement
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if adv.Source != adv.Target {
		t.ignored++
		return nil
	}

	entry, ok := t.entries[adv.Target]
	if !ok {
		entry = &NeighborEntry{Address: adv.Target}
		t.entries[adv.Target] = entry
		t.confirmEntry(entry, adv)
		return nil
	}

	if entry.State == NeighborReachable {
		if entry.LinkAddress != adv.LinkAddress {
			t.ignored++
			return nil
		}
		entry.LastConfirmedStep = t.step
		if adv.Router {
			entry.Router = true
		}
		return nil
	}

	t.confirmEntry(entry, adv)
	return nil
}

// MarkRouter sets or clears the router flag through a router advertisement.
func (t *NeighborReachabilityTable) MarkRouter(address string, router bool) error {
	if address == "" {
		return ErrInvalidNeighbor
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	entry, ok := t.entries[address]
	if !ok {
		entry = &NeighborEntry{
			Address:    address,
			State:      NeighborIncomplete,
			ProbesLeft: t.cfg.ProbeLimit,
			Router:     router,
		}
		t.entries[address] = entry
		return nil
	}

	entry.Router = router
	return nil
}

// Use reports the entry used for sending to address and advances the
// stale, delay and probe states as required.
func (t *NeighborReachabilityTable) Use(address string) (NeighborEntry, error) {
	if address == "" {
		return NeighborEntry{}, ErrInvalidNeighbor
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	entry, ok := t.entries[address]
	if !ok {
		entry = &NeighborEntry{
			Address:    address,
			State:      NeighborIncomplete,
			ProbesLeft: t.cfg.ProbeLimit,
		}
		t.entries[address] = entry
		t.initialProbe(entry)
		return *entry, nil
	}

	switch entry.State {
	case NeighborIncomplete:
		if entry.ProbesLeft == t.cfg.ProbeLimit {
			t.initialProbe(entry)
		}
	case NeighborStale:
		entry.State = NeighborDelay
	case NeighborUnreachable:
		return *entry, ErrNeighborUnreachable
	}

	return *entry, nil
}

// Lookup returns a copy of one entry without changing it.
func (t *NeighborReachabilityTable) Lookup(address string) (NeighborEntry, bool) {
	if address == "" {
		return NeighborEntry{}, false
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	entry, ok := t.entries[address]
	if !ok {
		return NeighborEntry{}, false
	}
	return *entry, true
}

// Remove deletes one entry.
func (t *NeighborReachabilityTable) Remove(address string) error {
	if address == "" {
		return ErrInvalidNeighbor
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if _, ok := t.entries[address]; !ok {
		return ErrNeighborNotFound
	}
	delete(t.entries, address)
	return nil
}

// Stats returns the state counts and the probe and ignore counters.
func (t *NeighborReachabilityTable) Stats() NeighborStats {
	t.mu.Lock()
	defer t.mu.Unlock()

	stats := NeighborStats{
		Entries:    len(t.entries),
		ProbesSent: t.probesSent,
		Ignored:    t.ignored,
	}
	for _, entry := range t.entries {
		switch entry.State {
		case NeighborIncomplete:
			stats.Incomplete++
		case NeighborReachable:
			stats.Reachable++
		case NeighborStale:
			stats.Stale++
		case NeighborDelay:
			stats.Delay++
		case NeighborProbe:
			stats.Probe++
		case NeighborUnreachable:
			stats.Unreachable++
		}
	}
	return stats
}

// Snapshot exports the logical step, all entries and the counters.
func (t *NeighborReachabilityTable) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	entries := make([]NeighborEntry, 0, len(t.entries))
	for _, address := range t.sortedAddresses() {
		entries = append(entries, *t.entries[address])
	}

	document := snapshotDocument{
		Version:    snapshotVersion,
		Config:     t.cfg,
		Step:       t.step,
		Entries:    entries,
		ProbesSent: t.probesSent,
		Ignored:    t.ignored,
	}
	return json.Marshal(document)
}

// Restore replaces the whole table from a snapshot.
func (t *NeighborReachabilityTable) Restore(data []byte) error {
	document, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	entries := make(map[string]*NeighborEntry, len(document.Entries))
	for _, saved := range document.Entries {
		entry := saved
		entries[entry.Address] = &entry
	}

	t.cfg = document.Config
	t.step = document.Step
	t.entries = entries
	t.probesSent = document.ProbesSent
	t.ignored = document.Ignored
	return nil
}

const snapshotVersion = 1

type snapshotDocument struct {
	Version    int                `json:"version"`
	Config     ReachabilityConfig `json:"config"`
	Step       int                `json:"step"`
	Entries    []NeighborEntry    `json:"entries"`
	ProbesSent int                `json:"probes_sent"`
	Ignored    int                `json:"ignored"`
}

func normalizeConfig(cfg ReachabilityConfig) ReachabilityConfig {
	if cfg.ProbeLimit <= 0 {
		cfg.ProbeLimit = 3
	}
	if cfg.ReachableSteps <= 0 {
		cfg.ReachableSteps = 10
	}
	return cfg
}

func (t *NeighborReachabilityTable) sortedAddresses() []string {
	addresses := make([]string, 0, len(t.entries))
	for address := range t.entries {
		addresses = append(addresses, address)
	}
	sort.Strings(addresses)
	return addresses
}

func (t *NeighborReachabilityTable) confirmEntry(entry *NeighborEntry, adv NeighborAdvertisement) {
	entry.State = NeighborReachable
	entry.LinkAddress = adv.LinkAddress
	entry.LastConfirmedStep = t.step
	entry.ProbesLeft = t.cfg.ProbeLimit
	if adv.Router {
		entry.Router = true
	}
}

func (t *NeighborReachabilityTable) initialProbe(entry *NeighborEntry) {
	if entry.ProbesLeft <= 0 {
		return
	}
	entry.ProbesLeft--
	t.probesSent++
}

func (t *NeighborReachabilityTable) advanceEntry(entry *NeighborEntry, steps int) (expired bool) {
	switch entry.State {
	case NeighborReachable:
		if t.step-entry.LastConfirmedStep >= t.cfg.ReachableSteps {
			entry.State = NeighborStale
		}
	case NeighborDelay:
		entry.State = NeighborProbe
		t.initialProbe(entry)
		if steps > 1 {
			return t.advanceProbe(entry, steps-1)
		}
	case NeighborProbe:
		return t.advanceProbe(entry, steps)
	case NeighborUnreachable:
		return true
	}
	return false
}

func (t *NeighborReachabilityTable) advanceProbe(entry *NeighborEntry, steps int) bool {
	if steps <= entry.ProbesLeft {
		entry.ProbesLeft -= steps
		t.probesSent += steps
		return false
	}

	consumed := entry.ProbesLeft
	t.probesSent += consumed
	entry.ProbesLeft = 0
	entry.State = NeighborUnreachable
	entry.LinkAddress = ""

	return steps-consumed > 1
}

func decodeSnapshot(data []byte) (snapshotDocument, error) {
	var document snapshotDocument
	if len(data) == 0 {
		return document, ErrBadSnapshot
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return snapshotDocument{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return snapshotDocument{}, ErrBadSnapshot
	}
	if document.Version != snapshotVersion {
		return snapshotDocument{}, ErrBadSnapshot
	}
	if document.Step < 0 || document.ProbesSent < 0 || document.Ignored < 0 {
		return snapshotDocument{}, ErrBadSnapshot
	}
	if document.Entries == nil {
		return snapshotDocument{}, ErrBadSnapshot
	}
	if document.Config.ProbeLimit <= 0 || document.Config.ReachableSteps <= 0 {
		return snapshotDocument{}, ErrBadSnapshot
	}

	seen := make(map[string]struct{}, len(document.Entries))
	for _, entry := range document.Entries {
		if err := validateSnapshotEntry(entry, document.Config, document.Step); err != nil {
			return snapshotDocument{}, err
		}
		if _, exists := seen[entry.Address]; exists {
			return snapshotDocument{}, ErrBadSnapshot
		}
		seen[entry.Address] = struct{}{}
	}
	return document, nil
}

func validateSnapshotEntry(entry NeighborEntry, cfg ReachabilityConfig, step int) error {
	if entry.Address == "" || entry.LastConfirmedStep < 0 || entry.LastConfirmedStep > step {
		return ErrBadSnapshot
	}
	if entry.ProbesLeft < 0 || entry.ProbesLeft > cfg.ProbeLimit {
		return ErrBadSnapshot
	}

	switch entry.State {
	case NeighborIncomplete:
		if entry.LinkAddress != "" {
			return ErrBadSnapshot
		}
	case NeighborReachable, NeighborStale, NeighborDelay, NeighborProbe:
		if entry.LinkAddress == "" {
			return ErrBadSnapshot
		}
	case NeighborUnreachable:
		if entry.LinkAddress != "" || entry.ProbesLeft != 0 {
			return ErrBadSnapshot
		}
	default:
		return ErrBadSnapshot
	}
	return nil
}
