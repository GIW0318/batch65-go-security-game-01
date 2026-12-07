package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors returned by the entropy readiness gate.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrReadTooLarge   = errors.New("read length too large")
	ErrNotReady       = errors.New("entropy source is not ready")
	ErrWouldBlock     = errors.New("entropy source is temporarily unavailable")
	ErrQuotaExhausted = errors.New("seeded quota exhausted")
	ErrBadSnapshot    = errors.New("malformed entropy snapshot")
)

// Entropy states.
const (
	EntropyCollecting     = "collecting"
	EntropyReady          = "ready"
	EntropyQuotaExhausted = "quota_exhausted"
)

// EntropyConfig carries the readiness threshold and the byte caps.
type EntropyConfig struct {
	ReadyThreshold  int
	MaxSourceCredit int
	MaxSeededBytes  int
	MaxReadLen      int
	InitialBootID   string
}

// EntropyStatus reports the readiness ledger of one gate.
type EntropyStatus struct {
	State        string
	Ready        bool
	Collected    int
	CreditTotal  int
	Quota        int
	BootID       string
	Contributors int
}

// EntropyReadResult is one read result.
type EntropyReadResult struct {
	Data      []byte
	Requested int
	Granted   int
	QuotaLeft int
}

// EntropyStats aggregates the gate.
type EntropyStats struct {
	Sources     int
	CreditTotal int
	Seedings    int
	BytesRead   int
	Resets      int
}

// EntropyReadinessGate tracks source credit, the readiness flag and the seeded
// read quota.
type EntropyReadinessGate struct {
	cfg EntropyConfig
	mu  sync.Mutex
}

// NewEntropyReadinessGate builds a gate with the given threshold and caps.
func NewEntropyReadinessGate(cfg EntropyConfig) *EntropyReadinessGate {
	return &EntropyReadinessGate{cfg: cfg}
}

// Config returns the thresholds and caps the gate was built with.
func (g *EntropyReadinessGate) Config() EntropyConfig {
	return g.cfg
}

// Contribute adds credit from one source for the current collection round.
func (g *EntropyReadinessGate) Contribute(sourceID string, credit int) (EntropyStatus, error) {
	return EntropyStatus{}, errNotImplemented
}

// ReadBlocking reads bytes after the gate has become ready.
func (g *EntropyReadinessGate) ReadBlocking(n int) (EntropyReadResult, error) {
	return EntropyReadResult{}, errNotImplemented
}

// ReadNonBlocking reads bytes without waiting for collection.
func (g *EntropyReadinessGate) ReadNonBlocking(n int) (EntropyReadResult, error) {
	return EntropyReadResult{}, errNotImplemented
}

// ObserveBoot compares the current boot identity with the given one and resets
// readiness when it changed.
func (g *EntropyReadinessGate) ObserveBoot(bootID string) (bool, error) {
	return false, errNotImplemented
}

// Status reports the current readiness ledger.
func (g *EntropyReadinessGate) Status() EntropyStatus {
	return EntropyStatus{}
}

// Ready reports whether the readiness flag is set.
func (g *EntropyReadinessGate) Ready() bool {
	return false
}

// Quota reports the remaining seeded bytes.
func (g *EntropyReadinessGate) Quota() int {
	return 0
}

// Stats aggregates the gate.
func (g *EntropyReadinessGate) Stats() EntropyStats {
	return EntropyStats{}
}

// Snapshot exports the boot identity and cumulative counters.
func (g *EntropyReadinessGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the persisted counters and clears readiness as a recovery
// event.
func (g *EntropyReadinessGate) Restore(data []byte) error {
	return errNotImplemented
}
