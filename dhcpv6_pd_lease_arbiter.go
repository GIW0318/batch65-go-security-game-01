package task

import (
	"errors"
	"sync"
)

// errNotImplemented marks every operation whose behaviour still has to be
// supplied.
var errNotImplemented = errors.New("not implemented")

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

// Dhcpv6PdLeaseArbiter owns the delegable pool, the active leases, the
// per-prefix generations and the retirement queue.
type Dhcpv6PdLeaseArbiter struct {
	cfg PdLeaseConfig

	mu sync.Mutex
}

// NewDhcpv6PdLeaseArbiter builds an arbiter from the configured pool.
func NewDhcpv6PdLeaseArbiter(cfg PdLeaseConfig) *Dhcpv6PdLeaseArbiter {
	return &Dhcpv6PdLeaseArbiter{cfg: cfg}
}

// Config returns the normalized configuration.
func (a *Dhcpv6PdLeaseArbiter) Config() PdLeaseConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// Now returns the logical clock.
func (a *Dhcpv6PdLeaseArbiter) Now() int {
	return 0
}

// Advance moves the logical clock forward and expires leases and retirement
// entries whose deadline has been reached.
func (a *Dhcpv6PdLeaseArbiter) Advance(seconds int) int {
	return 0
}

// Request delegates one prefix of the requested length to the client.
func (a *Dhcpv6PdLeaseArbiter) Request(clientID string, prefixLen int) (PdLease, error) {
	return PdLease{}, errNotImplemented
}

// Renew extends an existing lease on the same prefix.
func (a *Dhcpv6PdLeaseArbiter) Renew(clientID, prefix string) (PdLease, error) {
	return PdLease{}, errNotImplemented
}

// Rebind replaces the lease with a fresh prefix and retires the old one.
func (a *Dhcpv6PdLeaseArbiter) Rebind(clientID, prefix string, prefixLen int) (PdLease, error) {
	return PdLease{}, errNotImplemented
}

// Release returns a prefix to the free pool and invalidates the lease.
func (a *Dhcpv6PdLeaseArbiter) Release(clientID, prefix string) error {
	return errNotImplemented
}

// Lease returns one active lease.
func (a *Dhcpv6PdLeaseArbiter) Lease(clientID, prefix string) (PdLease, bool) {
	return PdLease{}, false
}

// ClientLeases returns every active lease of one client in deterministic
// order.
func (a *Dhcpv6PdLeaseArbiter) ClientLeases(clientID string) []PdLease {
	return nil
}

// Leases returns every active lease in deterministic order.
func (a *Dhcpv6PdLeaseArbiter) Leases() []PdLease {
	return nil
}

// Retired returns the retirement queue in deterministic order.
func (a *Dhcpv6PdLeaseArbiter) Retired() []RetiredPrefix {
	return nil
}

// FreePrefixes returns the free blocks in deterministic order.
func (a *Dhcpv6PdLeaseArbiter) FreePrefixes() []string {
	return nil
}

// Generation returns the generation counter of one prefix.
func (a *Dhcpv6PdLeaseArbiter) Generation(prefix string) uint64 {
	return 0
}

// Phase reports the renewal phase of one lease.
func (a *Dhcpv6PdLeaseArbiter) Phase(clientID, prefix string) (string, bool) {
	return "", false
}

// Stats reports derived counts and cumulative counters.
func (a *Dhcpv6PdLeaseArbiter) Stats() PdLeaseStats {
	return PdLeaseStats{}
}

// Snapshot exports the clock, leases, free blocks, retirement queue,
// generations and counters.
func (a *Dhcpv6PdLeaseArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole runtime state with a snapshot.
func (a *Dhcpv6PdLeaseArbiter) Restore(data []byte) error {
	return errNotImplemented
}
