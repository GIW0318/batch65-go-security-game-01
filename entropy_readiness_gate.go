package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"sync"
)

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

	bootID      string
	ready       bool
	collected   int
	quota       int
	sources     map[string]struct{}
	creditTotal int
	seedings    int
	bytesRead   int
	resets      int
}

// NewEntropyReadinessGate builds a gate with the given threshold and caps.
func NewEntropyReadinessGate(cfg EntropyConfig) *EntropyReadinessGate {
	return &EntropyReadinessGate{
		cfg:     cfg,
		bootID:  cfg.InitialBootID,
		sources: make(map[string]struct{}),
	}
}

// Config returns the thresholds and caps the gate was built with.
func (g *EntropyReadinessGate) Config() EntropyConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// Contribute adds credit from one source for the current collection round.
func (g *EntropyReadinessGate) Contribute(sourceID string, credit int) (EntropyStatus, error) {
	if sourceID == "" || credit <= 0 {
		return EntropyStatus{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ready && g.quota > 0 {
		return g.statusLocked(), nil
	}
	if _, seen := g.sources[sourceID]; seen {
		return g.statusLocked(), nil
	}

	g.sources[sourceID] = struct{}{}

	accepted := credit
	if g.cfg.MaxSourceCredit >= 0 && accepted > g.cfg.MaxSourceCredit {
		accepted = g.cfg.MaxSourceCredit
	}
	if accepted < 0 {
		accepted = 0
	}

	g.collected = saturatingAdd(g.collected, accepted)
	g.creditTotal = saturatingAdd(g.creditTotal, accepted)

	if g.collected >= g.cfg.ReadyThreshold {
		g.seedLocked()
	}

	return g.statusLocked(), nil
}

// ReadBlocking reads bytes after the gate has become ready.
func (g *EntropyReadinessGate) ReadBlocking(n int) (EntropyReadResult, error) {
	return g.read(n, ErrNotReady)
}

// ReadNonBlocking reads bytes without waiting for collection.
func (g *EntropyReadinessGate) ReadNonBlocking(n int) (EntropyReadResult, error) {
	return g.read(n, ErrWouldBlock)
}

// ObserveBoot compares the current boot identity with the given one and resets
// readiness when it changed.
func (g *EntropyReadinessGate) ObserveBoot(bootID string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if bootID == g.bootID {
		return false, nil
	}

	g.bootID = bootID
	g.resetRoundLocked()
	g.ready = false
	g.quota = 0
	g.resets++
	return true, nil
}

// Status reports the current readiness ledger.
func (g *EntropyReadinessGate) Status() EntropyStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.statusLocked()
}

// Ready reports whether the readiness flag is set.
func (g *EntropyReadinessGate) Ready() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ready
}

// Quota reports the remaining seeded bytes.
func (g *EntropyReadinessGate) Quota() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.quota
}

// Stats aggregates the gate.
func (g *EntropyReadinessGate) Stats() EntropyStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return EntropyStats{
		Sources:     len(g.sources),
		CreditTotal: g.creditTotal,
		Seedings:    g.seedings,
		BytesRead:   g.bytesRead,
		Resets:      g.resets,
	}
}

// Snapshot exports the boot identity and cumulative counters.
func (g *EntropyReadinessGate) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return json.Marshal(entropySnapshot{
		Magic:       entropySnapshotMagic,
		Version:     entropySnapshotVersion,
		BootID:      g.bootID,
		CreditTotal: g.creditTotal,
		Seedings:    g.seedings,
		BytesRead:   g.bytesRead,
	})
}

// Restore replaces the persisted counters and clears readiness as a recovery
// event.
func (g *EntropyReadinessGate) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot entropySnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != entropySnapshotMagic ||
		snapshot.Version != entropySnapshotVersion ||
		snapshot.CreditTotal < 0 ||
		snapshot.Seedings < 0 ||
		snapshot.BytesRead < 0 {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.bootID = snapshot.BootID
	g.creditTotal = snapshot.CreditTotal
	g.seedings = snapshot.Seedings
	g.bytesRead = snapshot.BytesRead
	g.resetRoundLocked()
	g.ready = false
	g.quota = 0
	g.resets++
	return nil
}

const (
	entropySnapshotMagic   = "gsb/batch65-go-safety-sys-11/entropy-readiness-gate"
	entropySnapshotVersion = 1
)

type entropySnapshot struct {
	Magic       string `json:"magic"`
	Version     int    `json:"version"`
	BootID      string `json:"boot_id"`
	CreditTotal int    `json:"credit_total"`
	Seedings    int    `json:"seedings"`
	BytesRead   int    `json:"bytes_read"`
}

func (g *EntropyReadinessGate) read(n int, unavailable error) (EntropyReadResult, error) {
	result := EntropyReadResult{Requested: n}
	if n < 0 {
		return result, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.cfg.MaxReadLen >= 0 && n > g.cfg.MaxReadLen {
		return result, ErrReadTooLarge
	}
	if !g.ready {
		return result, unavailable
	}
	if g.quota <= 0 {
		return result, ErrQuotaExhausted
	}

	granted := n
	if granted > g.quota {
		granted = g.quota
	}

	result.Data = make([]byte, granted)
	result.Granted = granted
	g.quota -= granted
	g.bytesRead = saturatingAdd(g.bytesRead, granted)
	result.QuotaLeft = g.quota
	return result, nil
}

func (g *EntropyReadinessGate) seedLocked() {
	seeded := g.collected
	if g.cfg.MaxSeededBytes >= 0 && seeded > g.cfg.MaxSeededBytes {
		seeded = g.cfg.MaxSeededBytes
	}
	if seeded < 0 {
		seeded = 0
	}

	g.ready = true
	g.quota = seeded
	g.seedings++
	g.resetRoundLocked()
}

func (g *EntropyReadinessGate) resetRoundLocked() {
	g.collected = 0
	g.sources = make(map[string]struct{})
}

func (g *EntropyReadinessGate) statusLocked() EntropyStatus {
	return EntropyStatus{
		State:        g.stateLocked(),
		Ready:        g.ready,
		Collected:    g.collected,
		CreditTotal:  g.creditTotal,
		Quota:        g.quota,
		BootID:       g.bootID,
		Contributors: len(g.sources),
	}
}

func (g *EntropyReadinessGate) stateLocked() string {
	if !g.ready {
		return EntropyCollecting
	}
	if g.quota > 0 {
		return EntropyReady
	}
	return EntropyQuotaExhausted
}

func saturatingAdd(left, right int) int {
	if right > 0 && left > math.MaxInt-right {
		return math.MaxInt
	}
	if right < 0 && left < math.MinInt-right {
		return math.MinInt
	}
	return left + right
}
