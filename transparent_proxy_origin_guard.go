package task

import (
	"encoding/json"
	"errors"
	"net"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering intercepted connections and resolving
// their original destinations.
var (
	ErrInvalidArgument = errors.New("invalid origin argument")
	ErrMappingBudget   = errors.New("origin mapping budget exceeded")
	ErrBypassBudget    = errors.New("bypass set budget exceeded")
	ErrNoMapping       = errors.New("origin mapping not found")
	ErrMappingClosed   = errors.New("origin mapping already closed")
	ErrLoopback        = errors.New("loopback destination rejected")
	ErrBadSnapshot     = errors.New("malformed origin snapshot")
)

// OriginConfig bounds the number of live mappings and the combined size of
// both bypass sets. A non-positive bound means unlimited.
type OriginConfig struct {
	MaxMappings int
	MaxBypass   int
}

// FourTuple identifies one intercepted connection.
type FourTuple struct {
	SourceAddr string
	SourcePort int
	DestAddr   string
	DestPort   int
	Protocol   string
}

// OriginRecord is one intercepted connection and the destination recovered at
// interception time.
type OriginRecord struct {
	Tuple      FourTuple
	OriginAddr string
	OriginPort int
	Proxied    bool
	Closed     bool
}

// LookupState describes what a lookup found for one four-tuple.
type LookupState string

// Lookup outcomes.
const (
	LookupActive LookupState = "active"
	LookupClosed LookupState = "closed"
	LookupAbsent LookupState = "absent"
)

// OriginVerdict is the decision for one proxied connection.
type OriginVerdict struct {
	Allowed      bool
	Bypass       bool
	UpstreamAddr string
	UpstreamPort int
	Reason       string
}

// OriginStats reports mapping, bypass and decision counters.
type OriginStats struct {
	Mappings       int
	ClosedMappings int
	BypassAddrs    int
	BypassPorts    int
	Bypassed       int
	Forwarded      int
	Rejected       int
}

const (
	snapshotMagic   = "gsb/batch65-go-safety-net-13/transparent_proxy_origin_guard"
	snapshotVersion = 1
	defaultRound    = uint64(1)

	snapshotStateActive = "active"
	snapshotStateClosed = "closed"
)

// tupleKey is the comparable identity of one intercepted connection.
type tupleKey struct {
	sourceAddr string
	sourcePort int
	destAddr   string
	destPort   int
	protocol   string
}

func tupleKeyOf(t FourTuple) tupleKey {
	return tupleKey{
		sourceAddr: t.SourceAddr,
		sourcePort: t.SourcePort,
		destAddr:   t.DestAddr,
		destPort:   t.DestPort,
		protocol:   t.Protocol,
	}
}

func validPort(port int) bool {
	return port >= 1 && port <= 65535
}

// validateTuple enforces the fixed shape every four-tuple must have.
func validateTuple(t FourTuple) error {
	if t.SourceAddr == "" || t.DestAddr == "" || t.Protocol == "" {
		return ErrInvalidArgument
	}
	if !validPort(t.SourcePort) || !validPort(t.DestPort) {
		return ErrInvalidArgument
	}
	return nil
}

// sameAddress reports whether two numeric address literals identify the same
// address. Exact string equality is tried first so literal comparisons stay
// stable for non-IP values.
func sameAddress(a, b string) bool {
	if a == b {
		return true
	}
	pa := net.ParseIP(a)
	pb := net.ParseIP(b)
	return pa != nil && pb != nil && pa.Equal(pb)
}

// guardEntry binds one record to the interception round in which it was born.
type guardEntry struct {
	record OriginRecord
	round  uint64
}

// TransparentProxyOriginGuard maps intercepted four-tuples to their original
// destinations and decides whether a connection may reach an upstream.
type TransparentProxyOriginGuard struct {
	cfg OriginConfig

	mu          sync.Mutex
	listenAddr  string
	listenPort  int
	round       uint64
	mappings    map[tupleKey]guardEntry
	closed      map[tupleKey]guardEntry
	bypassAddrs map[string]struct{}
	bypassPorts map[int]struct{}
	stats       OriginStats
}

// NewTransparentProxyOriginGuard builds a guard for one listening address.
func NewTransparentProxyOriginGuard(cfg OriginConfig, listenAddr string, listenPort int) *TransparentProxyOriginGuard {
	return &TransparentProxyOriginGuard{
		cfg:         cfg,
		listenAddr:  listenAddr,
		listenPort:  listenPort,
		round:       defaultRound,
		mappings:    make(map[tupleKey]guardEntry),
		closed:      make(map[tupleKey]guardEntry),
		bypassAddrs: make(map[string]struct{}),
		bypassPorts: make(map[int]struct{}),
	}
}

// Config returns the bounds the guard was built with.
func (g *TransparentProxyOriginGuard) Config() OriginConfig {
	return g.cfg
}

// ListenAddress returns the proxy listening address and port.
func (g *TransparentProxyOriginGuard) ListenAddress() (string, int) {
	return g.listenAddr, g.listenPort
}

// AddBypassAddress adds one destination address to the bypass set.
func (g *TransparentProxyOriginGuard) AddBypassAddress(addr string) error {
	if addr == "" {
		return ErrInvalidArgument
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.bypassAddrs[addr]; exists {
		return nil
	}
	if g.cfg.MaxBypass > 0 && len(g.bypassAddrs)+len(g.bypassPorts) >= g.cfg.MaxBypass {
		return ErrBypassBudget
	}
	g.bypassAddrs[addr] = struct{}{}
	return nil
}

// AddBypassPort adds one destination port to the bypass set.
func (g *TransparentProxyOriginGuard) AddBypassPort(port int) error {
	if !validPort(port) {
		return ErrInvalidArgument
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.bypassPorts[port]; exists {
		return nil
	}
	if g.cfg.MaxBypass > 0 && len(g.bypassAddrs)+len(g.bypassPorts) >= g.cfg.MaxBypass {
		return ErrBypassBudget
	}
	g.bypassPorts[port] = struct{}{}
	return nil
}

// BypassSize returns the number of bypass addresses and bypass ports.
func (g *TransparentProxyOriginGuard) BypassSize() (int, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.bypassAddrs), len(g.bypassPorts)
}

// bypassMatches reports whether a destination pair is covered by the current
// bypass sets. The caller must hold g.mu.
func (g *TransparentProxyOriginGuard) bypassMatches(addr string, port int) bool {
	if _, ok := g.bypassPorts[port]; ok {
		return true
	}
	_, ok := g.bypassAddrs[addr]
	return ok
}

// Register records the original destination of one intercepted four-tuple.
// A live tuple keeps its first binding; a tuple whose previous connection was
// closed is registered again as a fresh connection with a new origin.
func (g *TransparentProxyOriginGuard) Register(t FourTuple, originAddr string, originPort int) (OriginRecord, error) {
	if err := validateTuple(t); err != nil {
		return OriginRecord{}, err
	}
	// Only numeric address literals are accepted; name resolution is out of
	// scope for this module and a domain name is a parameter error.
	if originAddr == "" || !validPort(originPort) || net.ParseIP(originAddr) == nil {
		return OriginRecord{}, ErrInvalidArgument
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	// A destination equal to the proxy's own listen address closes the
	// proxy-to-itself loop; reject before creating any state.
	if sameAddress(originAddr, g.listenAddr) {
		return OriginRecord{}, ErrLoopback
	}

	key := tupleKeyOf(t)

	// Repeat registration of a live tuple is idempotent: the first origin is
	// bound for the connection lifetime and a conflicting claim never
	// overwrites it. The check-and-insert below is one critical section, so
	// concurrent registrations of the same tuple produce exactly one mapping.
	if existing, ok := g.mappings[key]; ok {
		return existing.record, nil
	}

	// Bypass membership is evaluated exactly once, here at interception. The
	// result is stored as a non-proxied session and consumes no mapping slot.
	if g.bypassMatches(originAddr, originPort) {
		record := OriginRecord{
			Tuple:      t,
			OriginAddr: originAddr,
			OriginPort: originPort,
			Proxied:    false,
			Closed:     false,
		}
		g.mappings[key] = guardEntry{record: record, round: g.round}
		delete(g.closed, key)
		return record, nil
	}

	liveMappings := 0
	for _, entry := range g.mappings {
		if entry.record.Proxied {
			liveMappings++
		}
	}
	if g.cfg.MaxMappings > 0 && liveMappings >= g.cfg.MaxMappings {
		return OriginRecord{}, ErrMappingBudget
	}

	record := OriginRecord{
		Tuple:      t,
		OriginAddr: originAddr,
		OriginPort: originPort,
		Proxied:    true,
		Closed:     false,
	}
	g.mappings[key] = guardEntry{record: record, round: g.round}
	// Re-registration after Close starts a new connection: the retired closed
	// record is dropped and the fresh first-origin binding replaces it.
	delete(g.closed, key)
	return record, nil
}

// Resolve returns the upstream a proxied connection must use. The destination
// claimed by the caller is only a cross-check, never a source of truth.
func (g *TransparentProxyOriginGuard) Resolve(t FourTuple, claimedAddr string, claimedPort int) (OriginVerdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if err := validateTuple(t); err != nil {
		g.stats.Rejected++
		return OriginVerdict{}, err
	}

	key := tupleKeyOf(t)

	if entry, ok := g.mappings[key]; ok {
		record := entry.record
		if !record.Proxied {
			g.stats.Bypassed++
			return OriginVerdict{
				Allowed:      true,
				Bypass:       true,
				UpstreamAddr: record.OriginAddr,
				UpstreamPort: record.OriginPort,
				Reason:       "bypass session bound at interception",
			}, nil
		}

		// The caller's claim must equal the origin captured at interception.
		// Any rewrite is a loopback-style mismatch: refuse the connection and
		// keep the registered origin as the only possible upstream.
		if claimedAddr != record.OriginAddr || claimedPort != record.OriginPort {
			g.stats.Rejected++
			return OriginVerdict{}, ErrLoopback
		}

		g.stats.Forwarded++
		return OriginVerdict{
			Allowed:      true,
			Bypass:       false,
			UpstreamAddr: record.OriginAddr,
			UpstreamPort: record.OriginPort,
			Reason:       "origin bound at interception",
		}, nil
	}

	if _, ok := g.closed[key]; ok {
		g.stats.Rejected++
		return OriginVerdict{}, ErrMappingClosed
	}

	// Without a registration, a tuple destination covered by the current bypass
	// sets is forwarded untouched; otherwise the caller claim is ignored and
	// the resolution fails closed.
	if g.bypassMatches(t.DestAddr, t.DestPort) {
		g.stats.Bypassed++
		return OriginVerdict{
			Allowed:      true,
			Bypass:       true,
			UpstreamAddr: t.DestAddr,
			UpstreamPort: t.DestPort,
			Reason:       "destination matches a configured bypass set",
		}, nil
	}

	g.stats.Rejected++
	return OriginVerdict{}, ErrNoMapping
}

// Close retires the mapping of one connection and releases its budget slot.
// Repeated Close of the same tuple succeeds; closing a tuple that was never
// registered returns ErrNoMapping.
func (g *TransparentProxyOriginGuard) Close(t FourTuple) error {
	if err := validateTuple(t); err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	key := tupleKeyOf(t)

	if entry, ok := g.mappings[key]; ok {
		closedRecord := OriginRecord{
			Tuple:      entry.record.Tuple,
			OriginAddr: entry.record.OriginAddr,
			OriginPort: entry.record.OriginPort,
			Proxied:    false,
			Closed:     true,
		}
		g.closed[key] = guardEntry{record: closedRecord, round: entry.round}
		delete(g.mappings, key)
		return nil
	}

	if _, ok := g.closed[key]; ok {
		return nil
	}
	return ErrNoMapping
}

// Lookup reports what the guard still knows about one four-tuple.
func (g *TransparentProxyOriginGuard) Lookup(t FourTuple) (OriginRecord, LookupState) {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := tupleKeyOf(t)
	if entry, ok := g.mappings[key]; ok {
		return entry.record, LookupActive
	}
	if entry, ok := g.closed[key]; ok {
		return entry.record, LookupClosed
	}
	return OriginRecord{}, LookupAbsent
}

// Stats reports mapping, bypass and decision counters.
func (g *TransparentProxyOriginGuard) Stats() OriginStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := g.stats
	for _, entry := range g.mappings {
		if entry.record.Proxied {
			stats.Mappings++
		}
	}
	stats.ClosedMappings = len(g.closed)
	stats.BypassAddrs = len(g.bypassAddrs)
	stats.BypassPorts = len(g.bypassPorts)
	return stats
}

// snapshotFile is the versioned, self-describing snapshot payload.
type snapshotFile struct {
	Magic       string          `json:"magic"`
	Version     int             `json:"version"`
	Round       uint64          `json:"round"`
	Active      []snapshotEntry `json:"active"`
	Closed      []snapshotEntry `json:"closed"`
	BypassAddrs []string        `json:"bypass_addresses"`
	BypassPorts []int           `json:"bypass_ports"`
	Forwarded   int             `json:"forwarded"`
	Rejected    int             `json:"rejected"`
	Bypassed    int             `json:"bypassed"`
}

type snapshotEntry struct {
	Tuple      FourTuple `json:"tuple"`
	OriginAddr string    `json:"origin_addr"`
	OriginPort int       `json:"origin_port"`
	Proxied    bool      `json:"proxied"`
	State      string    `json:"state"`
	Round      uint64    `json:"round"`
}

func compareTuple(a, b FourTuple) int {
	if c := strings.Compare(a.SourceAddr, b.SourceAddr); c != 0 {
		return c
	}
	if a.SourcePort != b.SourcePort {
		if a.SourcePort < b.SourcePort {
			return -1
		}
		return 1
	}
	if c := strings.Compare(a.DestAddr, b.DestAddr); c != 0 {
		return c
	}
	if a.DestPort != b.DestPort {
		if a.DestPort < b.DestPort {
			return -1
		}
		return 1
	}
	return strings.Compare(a.Protocol, b.Protocol)
}

func sortSnapshotEntries(entries []snapshotEntry) {
	sort.Slice(entries, func(i, j int) bool {
		return compareTuple(entries[i].Tuple, entries[j].Tuple) < 0
	})
}

// Snapshot exports active mappings, closed mappings, both bypass sets and the
// decision counters.
func (g *TransparentProxyOriginGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snap := snapshotFile{
		Magic:       snapshotMagic,
		Version:     snapshotVersion,
		Round:       g.round,
		Active:      make([]snapshotEntry, 0, len(g.mappings)),
		Closed:      make([]snapshotEntry, 0, len(g.closed)),
		BypassAddrs: make([]string, 0, len(g.bypassAddrs)),
		BypassPorts: make([]int, 0, len(g.bypassPorts)),
		Forwarded:   g.stats.Forwarded,
		Rejected:    g.stats.Rejected,
		Bypassed:    g.stats.Bypassed,
	}

	for addr := range g.bypassAddrs {
		snap.BypassAddrs = append(snap.BypassAddrs, addr)
	}
	for port := range g.bypassPorts {
		snap.BypassPorts = append(snap.BypassPorts, port)
	}
	sort.Strings(snap.BypassAddrs)
	sort.Ints(snap.BypassPorts)

	for _, entry := range g.mappings {
		snap.Active = append(snap.Active, snapshotEntry{
			Tuple:      entry.record.Tuple,
			OriginAddr: entry.record.OriginAddr,
			OriginPort: entry.record.OriginPort,
			Proxied:    entry.record.Proxied,
			State:      snapshotStateActive,
			Round:      entry.round,
		})
	}
	for _, entry := range g.closed {
		snap.Closed = append(snap.Closed, snapshotEntry{
			Tuple:      entry.record.Tuple,
			OriginAddr: entry.record.OriginAddr,
			OriginPort: entry.record.OriginPort,
			Proxied:    false,
			State:      snapshotStateClosed,
			Round:      entry.round,
		})
	}
	sortSnapshotEntries(snap.Active)
	sortSnapshotEntries(snap.Closed)

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole state with a snapshot. Closed records stay closed
// and never resurrect; an active marker is revived only when it belongs to the
// current interception round, while every other active record is demoted to
// closed. Empty or unrecognizable payloads fail with ErrBadSnapshot.
func (g *TransparentProxyOriginGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	active := make(map[tupleKey]guardEntry, len(snap.Active))
	closed := make(map[tupleKey]guardEntry, len(snap.Closed)+len(snap.Active))
	bypassAddrs := make(map[string]struct{}, len(snap.BypassAddrs))
	bypassPorts := make(map[int]struct{}, len(snap.BypassPorts))

	for _, addr := range snap.BypassAddrs {
		if addr != "" {
			bypassAddrs[addr] = struct{}{}
		}
	}
	for _, port := range snap.BypassPorts {
		if validPort(port) {
			bypassPorts[port] = struct{}{}
		}
	}

	closedRecord := func(entry snapshotEntry) OriginRecord {
		return OriginRecord{
			Tuple:      entry.Tuple,
			OriginAddr: entry.OriginAddr,
			OriginPort: entry.OriginPort,
			Proxied:    false,
			Closed:     true,
		}
	}

	// Explicitly closed records remain closed regardless of round.
	for _, entry := range snap.Closed {
		key := tupleKeyOf(entry.Tuple)
		closed[key] = guardEntry{record: closedRecord(entry), round: entry.Round}
	}

	// Active markers survive only for the current interception round.
	for _, entry := range snap.Active {
		key := tupleKeyOf(entry.Tuple)
		if entry.State == snapshotStateActive && entry.Round == g.round {
			active[key] = guardEntry{
				record: OriginRecord{
					Tuple:      entry.Tuple,
					OriginAddr: entry.OriginAddr,
					OriginPort: entry.OriginPort,
					Proxied:    entry.Proxied,
					Closed:     false,
				},
				round: entry.Round,
			}
		} else {
			closed[key] = guardEntry{record: closedRecord(entry), round: entry.Round}
		}
	}

	g.mappings = active
	g.closed = closed
	g.bypassAddrs = bypassAddrs
	g.bypassPorts = bypassPorts
	g.stats = OriginStats{
		Forwarded: snap.Forwarded,
		Rejected:  snap.Rejected,
		Bypassed:  snap.Bypassed,
	}
	return nil
}
