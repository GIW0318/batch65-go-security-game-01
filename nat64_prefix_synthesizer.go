package task

import (
	"encoding/json"
	"errors"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

// PrefixState is the lifecycle state derived from the preferred and valid
// lifetimes of one NAT64 prefix.
type PrefixState string

// Lifecycle states of a registered NAT64 prefix.
const (
	PrefixActive     PrefixState = "active"
	PrefixDeprecated PrefixState = "deprecated"
	PrefixExpired    PrefixState = "expired"
)

// Errors reported while managing prefixes, synthesizing AAAA records and
// moving snapshots across instances.
var (
	ErrInvalidConfig     = errors.New("invalid synthesizer configuration")
	ErrInvalidPrefix     = errors.New("invalid nat64 prefix")
	ErrPrefixExists      = errors.New("nat64 prefix already registered")
	ErrPrefixNotFound    = errors.New("nat64 prefix not found")
	ErrPrefixBudget      = errors.New("nat64 prefix budget exhausted")
	ErrPrefixImmutable   = errors.New("nat64 prefix bytes are immutable")
	ErrInvalidLifetime   = errors.New("invalid prefix lifetime")
	ErrInvalidRecord     = errors.New("invalid dns record")
	ErrNoSynthesisSource = errors.New("record has no a record to synthesize from")
	ErrNoActivePrefix    = errors.New("no active nat64 prefix")
	ErrSynthesisBudget   = errors.New("per-prefix synthesis budget exhausted")
	ErrCacheBudget       = errors.New("synthesis cache budget exhausted")
	ErrBadSnapshot       = errors.New("malformed synthesizer snapshot")
)

// snapshotVersion is the on-disk snapshot payload version understood by this
// build.
const snapshotVersion = 1

// SynthConfig bounds the prefix set, the address cache and the number of
// synthesized addresses per prefix. Non-positive bounds mean unlimited.
type SynthConfig struct {
	MaxPrefixes           int
	MaxCacheEntries       int
	MaxSynthesesPerPrefix int
}

// PrefixSpec is the registration payload of one NAT64 prefix. The lifetimes
// are durations measured from the last registration or refresh.
type PrefixSpec struct {
	PrefixID      string
	Prefix        netip.Prefix
	PreferredSecs uint64
	ValidSecs     uint64
}

// PrefixRecord is the observable state of one registered prefix.
type PrefixRecord struct {
	PrefixID       string
	Prefix         netip.Prefix
	PreferredSecs  uint64
	ValidSecs      uint64
	RegisteredTick uint64
	LeaseStart     uint64
	Generation     uint64
	Order          int
	State          PrefixState
	Syntheses      int
}

// DnsRecord is one address lookup answer as delivered by the resolver.
type DnsRecord struct {
	Name string
	A    []string
	AAAA []string
}

// SynthResult is the answer returned for one record.
type SynthResult struct {
	Name        string
	AAAA        []string
	PrefixID    string
	Prefix      string
	Generation  uint64
	Synthesized bool
	Native      bool
	Cached      bool
}

// SynthStats reports prefix occupancy, cache occupancy and counters.
type SynthStats struct {
	Prefixes    int
	Active      int
	Deprecated  int
	Expired     int
	CacheSize   int
	Synthesized int
	Native      int
	CacheHits   int
	Evictions   int
	Fallbacks   int
}

// prefixEntry is the mutable internal record of one registered prefix. Its
// network bytes are fixed at registration; only lifetimes and generation
// change on refresh.
type prefixEntry struct {
	id             string
	prefix         netip.Prefix
	preferredSecs  uint64
	validSecs      uint64
	registeredTick uint64
	leaseStart     uint64
	generation     uint64
	order          int
	syntheses      int
}

// stateAt derives the lifecycle state at the given logical clock tick.
func (p *prefixEntry) stateAt(clock uint64) PrefixState {
	if clock >= p.leaseStart+p.validSecs {
		return PrefixExpired
	}
	if clock >= p.leaseStart+p.preferredSecs {
		return PrefixDeprecated
	}
	return PrefixActive
}

// record projects the internal entry into the public PrefixRecord.
func (p *prefixEntry) record(clock uint64) PrefixRecord {
	return PrefixRecord{
		PrefixID:       p.id,
		Prefix:         p.prefix,
		PreferredSecs:  p.preferredSecs,
		ValidSecs:      p.validSecs,
		RegisteredTick: p.registeredTick,
		LeaseStart:     p.leaseStart,
		Generation:     p.generation,
		Order:          p.order,
		State:          p.stateAt(clock),
		Syntheses:      p.syntheses,
	}
}

// cacheEntry is one cached synthesis answer keyed by domain name.
type cacheEntry struct {
	name       string
	prefixID   string
	generation uint64
	result     SynthResult
}

// counters holds the cumulative statistics that survive snapshots.
type counters struct {
	synthesized int
	native      int
	cacheHits   int
	evictions   int
	fallbacks   int
}

// Nat64PrefixSynthesizer owns the NAT64 prefix set, the logical clock and the
// synthesized AAAA cache.
type Nat64PrefixSynthesizer struct {
	cfg       SynthConfig
	mu        sync.Mutex
	clock     uint64
	nextOrder int
	prefixes  map[string]*prefixEntry
	cache     map[string]*cacheEntry
	counts    counters
}

// NewNat64PrefixSynthesizer builds an empty prefix set with the given bounds.
func NewNat64PrefixSynthesizer(cfg SynthConfig) *Nat64PrefixSynthesizer {
	return &Nat64PrefixSynthesizer{
		cfg:      cfg,
		prefixes: make(map[string]*prefixEntry),
		cache:    make(map[string]*cacheEntry),
	}
}

// Config returns the bounds the synthesizer was built with.
func (s *Nat64PrefixSynthesizer) Config() SynthConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// validatePrefixSpec checks the identifier, IPv6 prefix shape and lifetimes.
// It never touches synthesizer state.
func validatePrefixSpec(spec PrefixSpec) error {
	if strings.TrimSpace(spec.PrefixID) == "" {
		return ErrInvalidPrefix
	}
	prefix := spec.Prefix
	if !prefix.IsValid() || !prefix.Addr().Is6() {
		return ErrInvalidPrefix
	}
	bits := prefix.Bits()
	if bits < 32 || bits > 96 || bits%8 != 0 || prefix != prefix.Masked() {
		return ErrInvalidPrefix
	}
	if spec.ValidSecs == 0 || spec.PreferredSecs > spec.ValidSecs {
		return ErrInvalidLifetime
	}
	return nil
}

// validateRecord checks the name and every supplied address. The returned A
// addresses are guaranteed to be IPv4.
func validateRecord(rec DnsRecord) ([]netip.Addr, error) {
	if strings.TrimSpace(rec.Name) == "" {
		return nil, ErrInvalidRecord
	}
	aAddrs := make([]netip.Addr, 0, len(rec.A))
	for _, raw := range rec.A {
		addr, err := netip.ParseAddr(raw)
		if err != nil || !addr.Is4() {
			return nil, ErrInvalidRecord
		}
		aAddrs = append(aAddrs, addr)
	}
	for _, raw := range rec.AAAA {
		if _, err := netip.ParseAddr(raw); err != nil {
			return nil, ErrInvalidRecord
		}
	}
	return aAddrs, nil
}

// synthesizeAddresses builds NAT64 addresses from the fixed prefix network
// bytes and the IPv4 addresses written into the final four bytes, preserving
// input order. Middle host bits stay zero because the stored prefix is
// masked.
func synthesizeAddresses(prefix netip.Prefix, ipv4s []netip.Addr) []string {
	network := prefix.Addr().As16()
	answers := make([]string, len(ipv4s))
	for i, ipv4 := range ipv4s {
		addrBytes := network
		v4 := ipv4.As4()
		copy(addrBytes[12:16], v4[:])
		answers[i] = netip.AddrFrom16(addrBytes).String()
	}
	return answers
}

// selectLocked returns the active prefix with the longest prefix length,
// breaking equal lengths by the smallest registration order. The caller must
// hold s.mu. Generation never participates in the decision.
func (s *Nat64PrefixSynthesizer) selectLocked() (*prefixEntry, error) {
	var best *prefixEntry
	for _, p := range s.prefixes {
		if p.stateAt(s.clock) != PrefixActive {
			continue
		}
		if best == nil {
			best = p
			continue
		}
		bits := p.prefix.Bits()
		bestBits := best.prefix.Bits()
		if bits > bestBits || (bits == bestBits && p.order < best.order) {
			best = p
		}
	}
	if best == nil {
		return nil, ErrNoActivePrefix
	}
	return best, nil
}

// cacheEntryValidLocked reports whether a cache entry may still be served:
// its generation must match the prefix and the prefix must not have reached
// its valid lifetime. Deprecated prefixes still serve old entries.
// The caller must hold s.mu.
func (s *Nat64PrefixSynthesizer) cacheEntryValidLocked(entry *cacheEntry) bool {
	p, ok := s.prefixes[entry.prefixID]
	if !ok || p.generation != entry.generation {
		return false
	}
	return s.clock < p.leaseStart+p.validSecs
}

// dropCacheForPrefixLocked removes every cache entry owned by one prefix and
// returns the number of entries removed. The caller must hold s.mu.
func (s *Nat64PrefixSynthesizer) dropCacheForPrefixLocked(prefixID string) int {
	removed := 0
	for name, entry := range s.cache {
		if entry.prefixID == prefixID {
			delete(s.cache, name)
			removed++
		}
	}
	return removed
}

// AddPrefix registers one NAT64 prefix and starts its lifetime.
func (s *Nat64PrefixSynthesizer) AddPrefix(spec PrefixSpec) error {
	if err := validatePrefixSpec(spec); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.prefixes[spec.PrefixID]; exists {
		return ErrPrefixExists
	}
	if s.cfg.MaxPrefixes > 0 && len(s.prefixes) >= s.cfg.MaxPrefixes {
		return ErrPrefixBudget
	}
	s.prefixes[spec.PrefixID] = &prefixEntry{
		id:             spec.PrefixID,
		prefix:         spec.Prefix,
		preferredSecs:  spec.PreferredSecs,
		validSecs:      spec.ValidSecs,
		registeredTick: s.clock,
		leaseStart:     s.clock,
		generation:     1,
		order:          s.nextOrder,
	}
	s.nextOrder++
	return nil
}

// RefreshPrefix updates the lifetimes of one prefix without touching its
// bytes. It restarts the lifetime origin at the current clock, bumps the
// generation and drops the prefix's cached answers.
func (s *Nat64PrefixSynthesizer) RefreshPrefix(spec PrefixSpec) error {
	if err := validatePrefixSpec(spec); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.prefixes[spec.PrefixID]
	if !ok {
		return ErrPrefixNotFound
	}
	if spec.Prefix != p.prefix {
		return ErrPrefixImmutable
	}
	p.preferredSecs = spec.PreferredSecs
	p.validSecs = spec.ValidSecs
	p.leaseStart = s.clock
	p.generation++
	s.dropCacheForPrefixLocked(p.id)
	return nil
}

// RemovePrefix removes one prefix and drops the addresses synthesized from
// it.
func (s *Nat64PrefixSynthesizer) RemovePrefix(prefixID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.prefixes[prefixID]; !ok {
		return ErrPrefixNotFound
	}
	delete(s.prefixes, prefixID)
	s.dropCacheForPrefixLocked(prefixID)
	return nil
}

// Prefix returns one registered prefix.
func (s *Nat64PrefixSynthesizer) Prefix(prefixID string) (PrefixRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.prefixes[prefixID]
	if !ok {
		return PrefixRecord{}, false
	}
	return p.record(s.clock), true
}

// Prefixes returns every registered prefix ordered by registration order.
func (s *Nat64PrefixSynthesizer) Prefixes() []PrefixRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	records := make([]PrefixRecord, 0, len(s.prefixes))
	for _, p := range s.prefixes {
		records = append(records, p.record(s.clock))
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Order < records[j].Order
	})
	return records
}

// SelectPrefix returns the prefix that longest-prefix matching would use.
func (s *Nat64PrefixSynthesizer) SelectPrefix() (PrefixRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.selectLocked()
	if err != nil {
		return PrefixRecord{}, err
	}
	return p.record(s.clock), nil
}

// Synthesize answers one record with native or synthesized AAAA addresses.
func (s *Nat64PrefixSynthesizer) Synthesize(rec DnsRecord) (SynthResult, error) {
	aAddrs, err := validateRecord(rec)
	if err != nil {
		return SynthResult{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Native AAAA always wins: return it verbatim without selecting a prefix,
	// touching the cache or consuming any synthesis budget.
	if len(rec.AAAA) > 0 {
		s.counts.native++
		return SynthResult{
			Name:   rec.Name,
			AAAA:   append([]string(nil), rec.AAAA...),
			Native: true,
		}, nil
	}

	if len(rec.A) == 0 {
		return SynthResult{}, ErrNoSynthesisSource
	}

	// Cache lookup first: a valid generation/lifetime match serves the old
	// answer (including under a deprecated prefix) and never recounts.
	if entry, ok := s.cache[rec.Name]; ok {
		if s.cacheEntryValidLocked(entry) {
			s.counts.cacheHits++
			result := entry.result
			result.Cached = true
			return result, nil
		}
		delete(s.cache, rec.Name)
	}

	p, err := s.selectLocked()
	if err != nil {
		s.counts.fallbacks++
		return SynthResult{}, err
	}

	// Budget checks are read-only and all mutations happen only after every
	// check passes, so a rejected request leaves no half-updated state.
	if s.cfg.MaxSynthesesPerPrefix > 0 && p.syntheses >= s.cfg.MaxSynthesesPerPrefix {
		return SynthResult{}, ErrSynthesisBudget
	}
	if s.cfg.MaxCacheEntries > 0 && len(s.cache) >= s.cfg.MaxCacheEntries {
		return SynthResult{}, ErrCacheBudget
	}

	answers := synthesizeAddresses(p.prefix, aAddrs)
	result := SynthResult{
		Name:        rec.Name,
		AAAA:        answers,
		PrefixID:    p.id,
		Prefix:      p.prefix.String(),
		Generation:  p.generation,
		Synthesized: true,
	}

	p.syntheses++
	s.counts.synthesized++
	s.cache[rec.Name] = &cacheEntry{
		name:       rec.Name,
		prefixID:   p.id,
		generation: p.generation,
		result:     result,
	}
	return result, nil
}

// Lookup returns the cached synthesis result of one name without counting a
// cache hit or mutating state.
func (s *Nat64PrefixSynthesizer) Lookup(name string) (SynthResult, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cache[name]
	if !ok {
		return SynthResult{}, false
	}
	if !s.cacheEntryValidLocked(entry) {
		delete(s.cache, name)
		return SynthResult{}, false
	}
	result := entry.result
	result.Cached = true
	return result, true
}

// Advance moves the logical clock and purges the caches of prefixes that
// have reached their valid lifetime.
func (s *Nat64PrefixSynthesizer) Advance(seconds uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock += seconds
	for _, p := range s.prefixes {
		if p.stateAt(s.clock) == PrefixExpired {
			s.counts.evictions += s.dropCacheForPrefixLocked(p.id)
		}
	}
	return nil
}

// Clock returns the current logical clock.
func (s *Nat64PrefixSynthesizer) Clock() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

// Stats reports prefix occupancy, cache occupancy and cumulative counters.
func (s *Nat64PrefixSynthesizer) Stats() SynthStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := SynthStats{
		Prefixes:    len(s.prefixes),
		CacheSize:   len(s.cache),
		Synthesized: s.counts.synthesized,
		Native:      s.counts.native,
		CacheHits:   s.counts.cacheHits,
		Evictions:   s.counts.evictions,
		Fallbacks:   s.counts.fallbacks,
	}
	for _, p := range s.prefixes {
		switch p.stateAt(s.clock) {
		case PrefixActive:
			stats.Active++
		case PrefixDeprecated:
			stats.Deprecated++
		case PrefixExpired:
			stats.Expired++
		}
	}
	return stats
}

// snapshotFile is the versioned JSON envelope written by Snapshot.
type snapshotFile struct {
	Version   int              `json:"version"`
	Config    SynthConfig      `json:"config"`
	Clock     uint64           `json:"clock"`
	NextOrder int              `json:"next_order"`
	Prefixes  []prefixSnapshot `json:"prefixes"`
	Cache     []cacheSnapshot  `json:"cache"`
	Counts    countsSnapshot   `json:"counts"`
}

type prefixSnapshot struct {
	ID             string `json:"id"`
	Prefix         string `json:"prefix"`
	PreferredSecs  uint64 `json:"preferred_secs"`
	ValidSecs      uint64 `json:"valid_secs"`
	RegisteredTick uint64 `json:"registered_tick"`
	LeaseStart     uint64 `json:"lease_start"`
	Generation     uint64 `json:"generation"`
	Order          int    `json:"order"`
	Syntheses      int    `json:"syntheses"`
}

type cacheSnapshot struct {
	Name       string      `json:"name"`
	PrefixID   string      `json:"prefix_id"`
	Generation uint64      `json:"generation"`
	Result     SynthResult `json:"result"`
}

type countsSnapshot struct {
	Synthesized int `json:"synthesized"`
	Native      int `json:"native"`
	CacheHits   int `json:"cache_hits"`
	Evictions   int `json:"evictions"`
	Fallbacks   int `json:"fallbacks"`
}

// Snapshot exports the configuration, clock, prefixes, cache and counters.
func (s *Nat64PrefixSynthesizer) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snap := snapshotFile{
		Version:   snapshotVersion,
		Config:    s.cfg,
		Clock:     s.clock,
		NextOrder: s.nextOrder,
		Prefixes:  make([]prefixSnapshot, 0, len(s.prefixes)),
		Cache:     make([]cacheSnapshot, 0, len(s.cache)),
		Counts: countsSnapshot{
			Synthesized: s.counts.synthesized,
			Native:      s.counts.native,
			CacheHits:   s.counts.cacheHits,
			Evictions:   s.counts.evictions,
			Fallbacks:   s.counts.fallbacks,
		},
	}
	for _, p := range s.prefixes {
		snap.Prefixes = append(snap.Prefixes, prefixSnapshot{
			ID:             p.id,
			Prefix:         p.prefix.String(),
			PreferredSecs:  p.preferredSecs,
			ValidSecs:      p.validSecs,
			RegisteredTick: p.registeredTick,
			LeaseStart:     p.leaseStart,
			Generation:     p.generation,
			Order:          p.order,
			Syntheses:      p.syntheses,
		})
	}
	sort.Slice(snap.Prefixes, func(i, j int) bool {
		return snap.Prefixes[i].Order < snap.Prefixes[j].Order
	})
	for _, entry := range s.cache {
		snap.Cache = append(snap.Cache, cacheSnapshot{
			Name:       entry.name,
			PrefixID:   entry.prefixID,
			Generation: entry.generation,
			Result:     entry.result,
		})
	}
	sort.Slice(snap.Cache, func(i, j int) bool {
		return snap.Cache[i].Name < snap.Cache[j].Name
	})

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole synthesizer state from a snapshot. Any
// malformed or unsupported payload returns ErrBadSnapshot and leaves the
// current state untouched.
func (s *Nat64PrefixSynthesizer) Restore(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	newPrefixes := make(map[string]*prefixEntry, len(snap.Prefixes))
	orders := make(map[int]struct{}, len(snap.Prefixes))
	maxOrder := -1
	for _, ps := range snap.Prefixes {
		if strings.TrimSpace(ps.ID) == "" {
			return ErrBadSnapshot
		}
		prefix, err := netip.ParsePrefix(ps.Prefix)
		if err != nil || !prefix.IsValid() || !prefix.Addr().Is6() {
			return ErrBadSnapshot
		}
		bits := prefix.Bits()
		if bits < 32 || bits > 96 || bits%8 != 0 || prefix != prefix.Masked() {
			return ErrBadSnapshot
		}
		if ps.ValidSecs == 0 || ps.PreferredSecs > ps.ValidSecs {
			return ErrBadSnapshot
		}
		if ps.Generation < 1 || ps.Order < 0 || ps.Syntheses < 0 {
			return ErrBadSnapshot
		}
		if ps.RegisteredTick > snap.Clock || ps.LeaseStart > snap.Clock {
			return ErrBadSnapshot
		}
		if _, duplicate := newPrefixes[ps.ID]; duplicate {
			return ErrBadSnapshot
		}
		if _, duplicate := orders[ps.Order]; duplicate {
			return ErrBadSnapshot
		}
		newPrefixes[ps.ID] = &prefixEntry{
			id:             ps.ID,
			prefix:         prefix,
			preferredSecs:  ps.PreferredSecs,
			validSecs:      ps.ValidSecs,
			registeredTick: ps.RegisteredTick,
			leaseStart:     ps.LeaseStart,
			generation:     ps.Generation,
			order:          ps.Order,
			syntheses:      ps.Syntheses,
		}
		orders[ps.Order] = struct{}{}
		if ps.Order > maxOrder {
			maxOrder = ps.Order
		}
	}

	newCache := make(map[string]*cacheEntry, len(snap.Cache))
	for _, cs := range snap.Cache {
		if cs.Name == "" {
			return ErrBadSnapshot
		}
		p, ok := newPrefixes[cs.PrefixID]
		if !ok || cs.Generation != p.generation {
			return ErrBadSnapshot
		}
		if cs.Result.PrefixID != cs.PrefixID ||
			cs.Result.Generation != cs.Generation ||
			!cs.Result.Synthesized || cs.Result.Native ||
			len(cs.Result.AAAA) == 0 {
			return ErrBadSnapshot
		}
		for _, address := range cs.Result.AAAA {
			if _, err := netip.ParseAddr(address); err != nil {
				return ErrBadSnapshot
			}
		}
		if _, duplicate := newCache[cs.Name]; duplicate {
			return ErrBadSnapshot
		}
		newCache[cs.Name] = &cacheEntry{
			name:       cs.Name,
			prefixID:   cs.PrefixID,
			generation: cs.Generation,
			result:     cs.Result,
		}
	}

	nextOrder := snap.NextOrder
	if nextOrder <= maxOrder {
		nextOrder = maxOrder + 1
	}

	s.cfg = snap.Config
	s.clock = snap.Clock
	s.nextOrder = nextOrder
	s.prefixes = newPrefixes
	s.cache = newCache
	s.counts = counters{
		synthesized: snap.Counts.Synthesized,
		native:      snap.Counts.Native,
		cacheHits:   snap.Counts.CacheHits,
		evictions:   snap.Counts.Evictions,
		fallbacks:   snap.Counts.Fallbacks,
	}
	return nil
}
