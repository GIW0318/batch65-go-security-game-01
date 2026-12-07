package task

import (
	"errors"
	"net/netip"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// Nat64PrefixSynthesizer owns the NAT64 prefix set, the logical clock and the
// synthesized AAAA cache.
type Nat64PrefixSynthesizer struct {
	cfg SynthConfig
	mu  sync.Mutex
}

// NewNat64PrefixSynthesizer builds an empty prefix set with the given bounds.
func NewNat64PrefixSynthesizer(cfg SynthConfig) *Nat64PrefixSynthesizer {
	return &Nat64PrefixSynthesizer{cfg: cfg}
}

// Config returns the bounds the synthesizer was built with.
func (s *Nat64PrefixSynthesizer) Config() SynthConfig {
	return s.cfg
}

// AddPrefix registers one NAT64 prefix and starts its lifetime.
func (s *Nat64PrefixSynthesizer) AddPrefix(spec PrefixSpec) error {
	return errNotImplemented
}

// RefreshPrefix updates the lifetimes of one prefix without touching its bytes.
func (s *Nat64PrefixSynthesizer) RefreshPrefix(spec PrefixSpec) error {
	return errNotImplemented
}

// RemovePrefix removes one prefix and drops the addresses synthesized from it.
func (s *Nat64PrefixSynthesizer) RemovePrefix(prefixID string) error {
	return errNotImplemented
}

// Prefix returns one registered prefix.
func (s *Nat64PrefixSynthesizer) Prefix(prefixID string) (PrefixRecord, bool) {
	return PrefixRecord{}, false
}

// Prefixes returns every registered prefix ordered by registration order.
func (s *Nat64PrefixSynthesizer) Prefixes() []PrefixRecord {
	return nil
}

// SelectPrefix returns the prefix that longest-prefix matching would use.
func (s *Nat64PrefixSynthesizer) SelectPrefix() (PrefixRecord, error) {
	return PrefixRecord{}, errNotImplemented
}

// Synthesize answers one record with native or synthesized AAAA addresses.
func (s *Nat64PrefixSynthesizer) Synthesize(rec DnsRecord) (SynthResult, error) {
	return SynthResult{}, errNotImplemented
}

// Lookup returns the cached synthesis result of one name.
func (s *Nat64PrefixSynthesizer) Lookup(name string) (SynthResult, bool) {
	return SynthResult{}, false
}

// Advance moves the logical clock and expires prefixes whose valid lifetime
// has ended.
func (s *Nat64PrefixSynthesizer) Advance(seconds uint64) error {
	return errNotImplemented
}

// Clock returns the current logical clock.
func (s *Nat64PrefixSynthesizer) Clock() uint64 {
	return 0
}

// Stats reports prefix occupancy, cache occupancy and counters.
func (s *Nat64PrefixSynthesizer) Stats() SynthStats {
	return SynthStats{}
}

// Snapshot exports the configuration, clock, prefixes, cache and counters.
func (s *Nat64PrefixSynthesizer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole synthesizer state from a snapshot.
func (s *Nat64PrefixSynthesizer) Restore(data []byte) error {
	return errNotImplemented
}
