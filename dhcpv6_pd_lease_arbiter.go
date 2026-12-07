package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

const snapshotFormatVersion = 1

// Errors reported while arbitrating delegated prefixes.
var (
	ErrInvalidArgument   = errors.New("invalid lease argument")
	ErrInvalidPrefixLen  = errors.New("requested prefix length out of range")
	ErrDuplicateLease    = errors.New("client already holds a prefix of this length")
	ErrClientLimit       = errors.New("client prefix limit reached")
	ErrLeaseLimit        = errors.New("lease limit reached")
	ErrPoolExhausted     = errors.New("prefix pool exhausted")
	ErrUnknownLease      = errors.New("lease not found")
	ErrLeaseExpired      = errors.New("lease expired")
	ErrRenewWindowClosed = errors.New("renew window closed")
	ErrBadSnapshot       = errors.New("malformed lease snapshot")
)

// Lease states and renewal phases.
const (
	LeaseStateActive    = "active"
	LeasePhaseSteady    = "steady"
	LeasePhaseRenewing  = "renewing"
	LeasePhaseRebinding = "rebinding"
)

// PdLeaseConfig carries the delegable pool and the bounds of one IA_PD
// lease. A non-positive MaxPool, MaxLeases or MaxPerClient means unlimited.
type PdLeaseConfig struct {
	Pool         []string
	MaxPool      int
	MaxLeases    int
	MaxPerClient int
	MinPrefixLen int
	MaxPrefixLen int
	Preferred    int
	Valid        int
	T1           int
	T2           int
	Retirement   int
}

// PdLease is one delegated prefix and its lifetimes.
type PdLease struct {
	ClientID   string
	Prefix     string
	PrefixLen  int
	Preferred  int
	Valid      int
	T1         int
	T2         int
	Generation uint64
	GrantedAt  int
	ExpiresAt  int
	State      string
}

// RetiredPrefix is a prefix that left a lease and cannot be delegated until
// its retirement period ends.
type RetiredPrefix struct {
	Prefix     string
	Generation uint64
	RetiredAt  int
	ReleaseAt  int
}

// PdLeaseStats reports the aggregate counters of the arbiter.
type PdLeaseStats struct {
	Pool       int
	Leases     int
	Clients    int
	FreeBlocks int
	Retired    int
	Granted    uint64
	Renewed    uint64
	Rebound    uint64
	Released   uint64
	Expired    uint64
}

type snapshotEnvelope struct {
	Version      int               `json:"version"`
	Clock        int               `json:"clock"`
	Leases       []PdLease         `json:"leases"`
	FreePrefixes []string          `json:"free_prefixes"`
	Retired      []RetiredPrefix   `json:"retired"`
	Generations  map[string]uint64 `json:"generations"`
	Stats        PdLeaseStats      `json:"stats"`
}

type allocationPlan struct {
	index  int
	target string
	extra  []string
}

// Dhcpv6PdLeaseArbiter owns the delegable pool, the active leases, the
// per-prefix generations and the retirement queue.
type Dhcpv6PdLeaseArbiter struct {
	cfg PdLeaseConfig

	mu sync.Mutex

	clock        int
	freePrefixes []string
	leases       map[string]map[string]PdLease
	retired      []RetiredPrefix
	generations  map[string]uint64
	stats        PdLeaseStats
}

// NewDhcpv6PdLeaseArbiter builds an arbiter from the configured pool.
func NewDhcpv6PdLeaseArbiter(cfg PdLeaseConfig) *Dhcpv6PdLeaseArbiter {
	cfg = normalizeConfig(cfg)
	arbiter := &Dhcpv6PdLeaseArbiter{
		cfg:          cfg,
		freePrefixes: append([]string(nil), cfg.Pool...),
		leases:       make(map[string]map[string]PdLease),
		generations:  make(map[string]uint64),
	}
	sortPrefixTexts(arbiter.freePrefixes)
	for _, prefix := range arbiter.freePrefixes {
		arbiter.generations[prefix] = 0
	}
	return arbiter
}

// Config returns the normalized configuration.
func (a *Dhcpv6PdLeaseArbiter) Config() PdLeaseConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.cfg
	cfg.Pool = append([]string(nil), a.cfg.Pool...)
	return cfg
}

// Now returns the logical clock.
func (a *Dhcpv6PdLeaseArbiter) Now() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.clock
}

// Advance moves the logical clock forward and expires leases and retirement
// entries whose deadline has been reached.
func (a *Dhcpv6PdLeaseArbiter) Advance(seconds int) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if seconds < 0 {
		seconds = 0
	}
	a.clock += seconds
	a.sweepLocked(a.clock)
	return a.clock
}

// Request delegates one prefix of the requested length to the client.
func (a *Dhcpv6PdLeaseArbiter) Request(clientID string, prefixLen int) (PdLease, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	clientID = normalizeClientID(clientID)
	if clientID == "" {
		return PdLease{}, ErrInvalidArgument
	}
	if prefixLen < a.cfg.MinPrefixLen || prefixLen > a.cfg.MaxPrefixLen {
		return PdLease{}, ErrInvalidPrefixLen
	}

	clientLeases := a.leases[clientID]
	for _, lease := range clientLeases {
		if lease.PrefixLen == prefixLen {
			return PdLease{}, ErrDuplicateLease
		}
	}
	if a.cfg.MaxPerClient > 0 && len(clientLeases) >= a.cfg.MaxPerClient {
		return PdLease{}, ErrClientLimit
	}
	if a.cfg.MaxLeases > 0 && a.countLeasesLocked() >= a.cfg.MaxLeases {
		return PdLease{}, ErrLeaseLimit
	}

	plan, err := a.planAllocationLocked(prefixLen)
	if err != nil {
		return PdLease{}, err
	}
	lease := a.commitAllocationLocked(clientID, prefixLen, plan)
	a.stats.Granted++
	return lease, nil
}

// Renew extends an existing lease on the same prefix.
func (a *Dhcpv6PdLeaseArbiter) Renew(clientID, prefix string) (PdLease, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	lease, ok := a.leaseLocked(clientID, prefix)
	if !ok {
		return PdLease{}, ErrUnknownLease
	}
	if a.clock >= lease.ExpiresAt {
		return PdLease{}, ErrUnknownLease
	}
	if a.clock >= lease.GrantedAt+lease.T2 {
		return PdLease{}, ErrRenewWindowClosed
	}

	lease.GrantedAt = a.clock
	lease.ExpiresAt = a.clock + lease.Valid
	a.putLeaseLocked(lease)
	a.stats.Renewed++
	return lease, nil
}

// Rebind replaces the lease with a fresh prefix and retires the old one.
func (a *Dhcpv6PdLeaseArbiter) Rebind(clientID, prefix string, prefixLen int) (PdLease, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	clientID = normalizeClientID(clientID)
	if clientID == "" {
		return PdLease{}, ErrInvalidArgument
	}
	if prefixLen < a.cfg.MinPrefixLen || prefixLen > a.cfg.MaxPrefixLen {
		return PdLease{}, ErrInvalidPrefixLen
	}

	oldLease, ok := a.leaseLocked(clientID, prefix)
	if !ok {
		return PdLease{}, ErrUnknownLease
	}

	plan, err := a.planAllocationLocked(prefixLen)
	if err != nil {
		return PdLease{}, err
	}

	replacement := a.commitAllocationLocked(clientID, prefixLen, plan)
	if _, ok := a.removeLeaseLocked(clientID, oldLease.Prefix); !ok {
		return PdLease{}, ErrUnknownLease
	}

	a.bumpGenerationLocked(oldLease.Prefix)
	retired := RetiredPrefix{
		Prefix:     oldLease.Prefix,
		Generation: a.generations[oldLease.Prefix],
		RetiredAt:  a.clock,
		ReleaseAt:  a.clock + a.cfg.Retirement,
	}
	a.retired = append(a.retired, retired)
	sortRetiredPrefixes(a.retired)
	a.stats.Rebound++
	return replacement, nil
}

// Release returns a prefix to the free pool and invalidates the lease.
func (a *Dhcpv6PdLeaseArbiter) Release(clientID, prefix string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	lease, ok := a.leaseLocked(clientID, prefix)
	if !ok {
		return ErrUnknownLease
	}

	if _, ok := a.removeLeaseLocked(clientID, lease.Prefix); !ok {
		return ErrUnknownLease
	}
	a.addFreePrefixLocked(lease.Prefix)
	a.bumpGenerationLocked(lease.Prefix)
	a.stats.Released++
	return nil
}

// Lease returns one active lease.
func (a *Dhcpv6PdLeaseArbiter) Lease(clientID, prefix string) (PdLease, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.leaseLocked(clientID, prefix)
}

// ClientLeases returns every active lease of one client in deterministic
// order.
func (a *Dhcpv6PdLeaseArbiter) ClientLeases(clientID string) []PdLease {
	a.mu.Lock()
	defer a.mu.Unlock()

	clientID = normalizeClientID(clientID)
	clientLeases := a.leases[clientID]
	result := make([]PdLease, 0, len(clientLeases))
	for _, lease := range clientLeases {
		result = append(result, lease)
	}
	sortLeases(result)
	return result
}

// Leases returns every active lease in deterministic order.
func (a *Dhcpv6PdLeaseArbiter) Leases() []PdLease {
	a.mu.Lock()
	defer a.mu.Unlock()

	result := make([]PdLease, 0, a.countLeasesLocked())
	for _, clientLeases := range a.leases {
		for _, lease := range clientLeases {
			result = append(result, lease)
		}
	}
	sortLeases(result)
	return result
}

// Retired returns the retirement queue in deterministic order.
func (a *Dhcpv6PdLeaseArbiter) Retired() []RetiredPrefix {
	a.mu.Lock()
	defer a.mu.Unlock()
	sortRetiredPrefixes(a.retired)
	return append([]RetiredPrefix(nil), a.retired...)
}

// FreePrefixes returns the free blocks in deterministic order.
func (a *Dhcpv6PdLeaseArbiter) FreePrefixes() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	sortPrefixTexts(a.freePrefixes)
	return append([]string(nil), a.freePrefixes...)
}

// Generation returns the generation counter of one prefix.
func (a *Dhcpv6PdLeaseArbiter) Generation(prefix string) uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	canonical, ok := canonicalPrefixText(prefix)
	if !ok {
		return 0
	}
	return a.generations[canonical]
}

// Phase reports the renewal phase of one lease.
func (a *Dhcpv6PdLeaseArbiter) Phase(clientID, prefix string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	lease, ok := a.leaseLocked(clientID, prefix)
	if !ok || a.clock >= lease.ExpiresAt {
		return "", false
	}
	if a.clock >= lease.GrantedAt+lease.T2 {
		return LeasePhaseRebinding, true
	}
	if a.clock >= lease.GrantedAt+lease.T1 {
		return LeasePhaseRenewing, true
	}
	return LeasePhaseSteady, true
}

// Stats reports derived counts and cumulative counters.
func (a *Dhcpv6PdLeaseArbiter) Stats() PdLeaseStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.statsLocked()
}

// Snapshot exports the clock, leases, free blocks, retirement queue,
// generations and counters.
func (a *Dhcpv6PdLeaseArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	sortPrefixTexts(a.freePrefixes)
	sortRetiredPrefixes(a.retired)
	leases := a.leasesLockedSorted()
	generations := make(map[string]uint64, len(a.generations))
	for prefix, generation := range a.generations {
		generations[prefix] = generation
	}

	payload := snapshotEnvelope{
		Version:      snapshotFormatVersion,
		Clock:        a.clock,
		Leases:       leases,
		FreePrefixes: append([]string(nil), a.freePrefixes...),
		Retired:      append([]RetiredPrefix(nil), a.retired...),
		Generations:  generations,
		Stats:        a.statsLocked(),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the whole runtime state with a snapshot.
func (a *Dhcpv6PdLeaseArbiter) Restore(data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(data) == 0 {
		return fmt.Errorf("%w: empty payload", ErrBadSnapshot)
	}

	var payload snapshotEnvelope
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if payload.Version != snapshotFormatVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrBadSnapshot, payload.Version)
	}
	if payload.Clock < 0 {
		return fmt.Errorf("%w: negative clock", ErrBadSnapshot)
	}

	freeParsed, freeCanonical, err := parsePrefixList(payload.FreePrefixes)
	if err != nil {
		return err
	}

	leaseByClient := make(map[string]map[string]PdLease)
	leaseOutput := make([]PdLease, 0, len(payload.Leases))
	leaseParsed := make([]netip.Prefix, 0, len(payload.Leases))
	seenLeaseKeys := make(map[string]struct{})
	for _, lease := range payload.Leases {
		clientID := normalizeClientID(lease.ClientID)
		if clientID == "" {
			return badSnapshotError("lease has an empty client ID")
		}
		prefix, canonical, ok := parseIPv6Prefix(lease.Prefix)
		if !ok {
			return badSnapshotError("invalid lease prefix %q", lease.Prefix)
		}
		if lease.PrefixLen != prefix.Bits() {
			return badSnapshotError("lease prefix length %d does not match %s", lease.PrefixLen, canonical)
		}
		lease.ClientID = clientID
		lease.Prefix = canonical
		lease.State = LeaseStateActive

		leaseKey := clientID + "\x00" + canonical
		if _, exists := seenLeaseKeys[leaseKey]; exists {
			return badSnapshotError("duplicate lease %s for %s", canonical, clientID)
		}
		seenLeaseKeys[leaseKey] = struct{}{}
		if leaseByClient[clientID] == nil {
			leaseByClient[clientID] = make(map[string]PdLease)
		}
		leaseByClient[clientID][canonical] = lease
		leaseOutput = append(leaseOutput, lease)
		leaseParsed = append(leaseParsed, prefix)
	}

	retiredOutput := make([]RetiredPrefix, 0, len(payload.Retired))
	retiredParsed := make([]netip.Prefix, 0, len(payload.Retired))
	for _, retired := range payload.Retired {
		prefix, canonical, ok := parseIPv6Prefix(retired.Prefix)
		if !ok {
			return badSnapshotError("invalid retired prefix %q", retired.Prefix)
		}
		if retired.RetiredAt < 0 || retired.ReleaseAt < retired.RetiredAt {
			return badSnapshotError("invalid retirement interval for %s", canonical)
		}
		retired.Prefix = canonical
		retiredOutput = append(retiredOutput, retired)
		retiredParsed = append(retiredParsed, prefix)
	}

	generations := make(map[string]uint64, len(payload.Generations))
	for rawPrefix, generation := range payload.Generations {
		_, canonical, ok := parseIPv6Prefix(rawPrefix)
		if !ok {
			return badSnapshotError("invalid generation prefix %q", rawPrefix)
		}
		if _, exists := generations[canonical]; exists {
			return badSnapshotError("duplicate generation prefix %s", canonical)
		}
		generations[canonical] = generation
	}

	currentPrefixes := make([]netip.Prefix, 0, len(freeParsed)+len(leaseParsed)+len(retiredParsed))
	currentPrefixes = append(currentPrefixes, freeParsed...)
	currentPrefixes = append(currentPrefixes, leaseParsed...)
	currentPrefixes = append(currentPrefixes, retiredParsed...)
	if err := ensurePrefixesDisjoint(currentPrefixes); err != nil {
		return err
	}

	sortPrefixTexts(freeCanonical)
	sortRetiredPrefixes(retiredOutput)
	sortLeases(leaseOutput)

	a.clock = payload.Clock
	a.freePrefixes = freeCanonical
	a.leases = leaseByClient
	a.retired = retiredOutput
	a.generations = generations
	a.stats = payload.Stats
	return nil
}

func normalizeConfig(cfg PdLeaseConfig) PdLeaseConfig {
	cfg.Pool = normalizePool(cfg.Pool, cfg.MaxPool)

	if cfg.MinPrefixLen < 0 {
		cfg.MinPrefixLen = 0
	}
	if cfg.MaxPrefixLen < 0 || cfg.MaxPrefixLen > 128 {
		cfg.MaxPrefixLen = 128
	}
	if cfg.MinPrefixLen > 128 {
		cfg.MinPrefixLen = 128
	}
	if cfg.MinPrefixLen > cfg.MaxPrefixLen {
		cfg.MinPrefixLen, cfg.MaxPrefixLen = cfg.MaxPrefixLen, cfg.MinPrefixLen
	}

	if cfg.Preferred <= 0 {
		cfg.Preferred = 3600
	}
	if cfg.Valid <= cfg.Preferred {
		cfg.Valid = cfg.Preferred * 2
	}
	if cfg.T1 <= 0 {
		cfg.T1 = cfg.Preferred / 2
	}
	if cfg.T2 <= 0 {
		cfg.T2 = cfg.Preferred * 4 / 5
	}
	if cfg.Retirement < 0 {
		cfg.Retirement = 0
	}

	if cfg.T1 < 0 {
		cfg.T1 = 0
	}
	if cfg.T2 <= cfg.T1 {
		cfg.T2 = cfg.T1 + 1
	}
	if cfg.T2 >= cfg.Valid {
		cfg.T2 = cfg.Valid - 1
	}
	if cfg.T1 >= cfg.T2 {
		cfg.T1 = cfg.T2 - 1
	}
	if cfg.T1 < 0 {
		cfg.T1 = 0
	}

	return cfg
}

func normalizePool(input []string, maxPool int) []string {
	accepted := make([]string, 0, len(input))
	roots := make([]netip.Prefix, 0, len(input))

	for _, raw := range input {
		if maxPool > 0 && len(accepted) >= maxPool {
			break
		}
		prefix, canonical, ok := parseIPv6Prefix(raw)
		if !ok {
			continue
		}
		overlaps := false
		for _, root := range roots {
			if prefix.Overlaps(root) {
				overlaps = true
				break
			}
		}
		if overlaps {
			continue
		}
		roots = append(roots, prefix)
		accepted = append(accepted, canonical)
	}

	sortPrefixTexts(accepted)
	return accepted
}

func normalizeClientID(clientID string) string {
	return strings.TrimSpace(clientID)
}

func parseIPv6Prefix(value string) (netip.Prefix, string, bool) {
	prefix, err := netip.ParsePrefix(value)
	if err != nil || !prefix.IsValid() || !prefix.Addr().Is6() {
		return netip.Prefix{}, "", false
	}
	prefix = prefix.Masked()
	return prefix, prefix.String(), true
}

func canonicalPrefixText(value string) (string, bool) {
	_, canonical, ok := parseIPv6Prefix(strings.TrimSpace(value))
	return canonical, ok
}

func comparePrefixText(left, right string) int {
	leftPrefix, _, leftOK := parseIPv6Prefix(left)
	rightPrefix, _, rightOK := parseIPv6Prefix(right)
	if !leftOK || !rightOK {
		return strings.Compare(left, right)
	}
	if result := leftPrefix.Addr().Compare(rightPrefix.Addr()); result != 0 {
		return result
	}
	return leftPrefix.Bits() - rightPrefix.Bits()
}

func sortPrefixTexts(values []string) {
	sort.SliceStable(values, func(i, j int) bool {
		return comparePrefixText(values[i], values[j]) < 0
	})
}

func sortLeases(leases []PdLease) {
	sort.SliceStable(leases, func(i, j int) bool {
		if leases[i].ClientID != leases[j].ClientID {
			return leases[i].ClientID < leases[j].ClientID
		}
		return comparePrefixText(leases[i].Prefix, leases[j].Prefix) < 0
	})
}

func sortRetiredPrefixes(retired []RetiredPrefix) {
	sort.SliceStable(retired, func(i, j int) bool {
		if retired[i].ReleaseAt != retired[j].ReleaseAt {
			return retired[i].ReleaseAt < retired[j].ReleaseAt
		}
		return comparePrefixText(retired[i].Prefix, retired[j].Prefix) < 0
	})
}

func parsePrefixList(values []string) ([]netip.Prefix, []string, error) {
	parsed := make([]netip.Prefix, 0, len(values))
	canonical := make([]string, 0, len(values))
	for _, value := range values {
		prefix, text, ok := parseIPv6Prefix(value)
		if !ok {
			return nil, nil, badSnapshotError("invalid prefix %q", value)
		}
		parsed = append(parsed, prefix)
		canonical = append(canonical, text)
	}
	return parsed, canonical, nil
}

func ensurePrefixesDisjoint(prefixes []netip.Prefix) error {
	for i := 0; i < len(prefixes); i++ {
		for j := i + 1; j < len(prefixes); j++ {
			if prefixes[i].Overlaps(prefixes[j]) {
				return badSnapshotError("snapshot prefix sets are not mutually exclusive")
			}
		}
	}
	return nil
}

func badSnapshotError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadSnapshot, fmt.Sprintf(format, args...))
}

func (a *Dhcpv6PdLeaseArbiter) leaseLocked(clientID, prefix string) (PdLease, bool) {
	clientID = normalizeClientID(clientID)
	canonical, ok := canonicalPrefixText(prefix)
	if !ok {
		return PdLease{}, false
	}
	clientLeases := a.leases[clientID]
	if clientLeases == nil {
		return PdLease{}, false
	}
	lease, ok := clientLeases[canonical]
	return lease, ok
}

func (a *Dhcpv6PdLeaseArbiter) putLeaseLocked(lease PdLease) {
	if a.leases[lease.ClientID] == nil {
		a.leases[lease.ClientID] = make(map[string]PdLease)
	}
	a.leases[lease.ClientID][lease.Prefix] = lease
}

func (a *Dhcpv6PdLeaseArbiter) removeLeaseLocked(clientID, prefix string) (PdLease, bool) {
	clientLeases := a.leases[clientID]
	if clientLeases == nil {
		return PdLease{}, false
	}
	lease, ok := clientLeases[prefix]
	if !ok {
		return PdLease{}, false
	}
	delete(clientLeases, prefix)
	if len(clientLeases) == 0 {
		delete(a.leases, clientID)
	}
	return lease, true
}

func (a *Dhcpv6PdLeaseArbiter) countLeasesLocked() int {
	total := 0
	for _, clientLeases := range a.leases {
		total += len(clientLeases)
	}
	return total
}

func (a *Dhcpv6PdLeaseArbiter) leasesLockedSorted() []PdLease {
	result := make([]PdLease, 0, a.countLeasesLocked())
	for _, clientLeases := range a.leases {
		for _, lease := range clientLeases {
			result = append(result, lease)
		}
	}
	sortLeases(result)
	return result
}

func (a *Dhcpv6PdLeaseArbiter) statsLocked() PdLeaseStats {
	stats := a.stats
	stats.Pool = len(a.cfg.Pool)
	stats.Leases = a.countLeasesLocked()
	stats.Clients = len(a.leases)
	stats.FreeBlocks = len(a.freePrefixes)
	stats.Retired = len(a.retired)
	return stats
}

func (a *Dhcpv6PdLeaseArbiter) planAllocationLocked(targetLen int) (allocationPlan, error) {
	bestIndex := -1
	for index, block := range a.freePrefixes {
		prefix, _, ok := parseIPv6Prefix(block)
		if !ok || prefix.Bits() > targetLen {
			continue
		}
		if bestIndex == -1 || comparePrefixText(block, a.freePrefixes[bestIndex]) < 0 {
			bestIndex = index
		}
	}
	if bestIndex == -1 {
		return allocationPlan{}, ErrPoolExhausted
	}

	target, extra, err := carvePrefix(a.freePrefixes[bestIndex], targetLen)
	if err != nil {
		return allocationPlan{}, ErrPoolExhausted
	}
	return allocationPlan{index: bestIndex, target: target, extra: extra}, nil
}

func (a *Dhcpv6PdLeaseArbiter) commitAllocationLocked(clientID string, prefixLen int, plan allocationPlan) PdLease {
	selected := a.freePrefixes[plan.index]
	a.freePrefixes = append(a.freePrefixes[:plan.index], a.freePrefixes[plan.index+1:]...)
	a.freePrefixes = append(a.freePrefixes, plan.extra...)
	sortPrefixTexts(a.freePrefixes)

	generation := a.generations[plan.target]
	lease := PdLease{
		ClientID:   clientID,
		Prefix:     plan.target,
		PrefixLen:  prefixLen,
		Preferred:  a.cfg.Preferred,
		Valid:      a.cfg.Valid,
		T1:         a.cfg.T1,
		T2:         a.cfg.T2,
		Generation: generation,
		GrantedAt:  a.clock,
		ExpiresAt:  a.clock + a.cfg.Valid,
		State:      LeaseStateActive,
	}
	a.putLeaseLocked(lease)
	a.generations[plan.target] = generation
	if _, exists := a.generations[selected]; !exists {
		a.generations[selected] = 0
	}
	for _, block := range plan.extra {
		if _, exists := a.generations[block]; !exists {
			a.generations[block] = 0
		}
	}
	return lease
}

func (a *Dhcpv6PdLeaseArbiter) addFreePrefixLocked(prefix string) {
	canonical, ok := canonicalPrefixText(prefix)
	if !ok {
		return
	}
	for _, existing := range a.freePrefixes {
		if existing == canonical {
			return
		}
	}
	a.freePrefixes = append(a.freePrefixes, canonical)
	sortPrefixTexts(a.freePrefixes)
}

func (a *Dhcpv6PdLeaseArbiter) bumpGenerationLocked(prefix string) {
	canonical, ok := canonicalPrefixText(prefix)
	if !ok {
		return
	}
	a.generations[canonical]++
}

func (a *Dhcpv6PdLeaseArbiter) sweepLocked(now int) {
	expired := make([]PdLease, 0)
	for _, clientLeases := range a.leases {
		for _, lease := range clientLeases {
			if lease.ExpiresAt <= now {
				expired = append(expired, lease)
			}
		}
	}

	for _, lease := range expired {
		if _, ok := a.removeLeaseLocked(lease.ClientID, lease.Prefix); !ok {
			continue
		}
		a.addFreePrefixLocked(lease.Prefix)
		a.bumpGenerationLocked(lease.Prefix)
		a.stats.Expired++
	}

	remainingRetired := make([]RetiredPrefix, 0, len(a.retired))
	for _, retired := range a.retired {
		if retired.ReleaseAt <= now {
			a.addFreePrefixLocked(retired.Prefix)
			continue
		}
		remainingRetired = append(remainingRetired, retired)
	}
	a.retired = remainingRetired
	sortRetiredPrefixes(a.retired)
	sortPrefixTexts(a.freePrefixes)
}

func carvePrefix(block string, targetLen int) (string, []string, error) {
	current, _, ok := parseIPv6Prefix(block)
	if !ok {
		return "", nil, ErrInvalidArgument
	}
	if current.Bits() > targetLen || targetLen > 128 {
		return "", nil, ErrInvalidPrefixLen
	}

	highBlocks := make([]string, 0, targetLen-current.Bits())
	for current.Bits() < targetLen {
		nextBits := current.Bits() + 1
		low := netip.PrefixFrom(current.Addr(), nextBits).Masked()

		address := current.Addr().As16()
		bitIndex := current.Bits()
		address[bitIndex/8] |= byte(1 << (7 - bitIndex%8))
		high := netip.PrefixFrom(netip.AddrFrom16(address), nextBits).Masked()

		highBlocks = append(highBlocks, high.String())
		current = low
	}
	return current.String(), highBlocks, nil
}
