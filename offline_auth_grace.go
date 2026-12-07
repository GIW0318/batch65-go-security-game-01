package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while writing device caches, evaluating offline
// authentication and restoring snapshots.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrStaleGeneration  = errors.New("stale cache generation")
	ErrDeviceBound      = errors.New("device bound to another account")
	ErrDeviceBudget     = errors.New("device budget exhausted")
	ErrCacheMissing     = errors.New("offline cache missing")
	ErrAccountMismatch  = errors.New("account mismatch")
	ErrMaterialMismatch = errors.New("material digest mismatch")
	ErrGraceExhausted   = errors.New("offline grace exhausted")
	ErrStepRegression   = errors.New("step regression")
	ErrSnapshotInvalid  = errors.New("malformed offline cache snapshot")
)

// OfflineAuthConfig carries the offline grace length and the bound on cached
// devices. A non-positive grace allows offline use only at the step of the
// last online verification; a non-positive budget means no bound.
type OfflineAuthConfig struct {
	GraceSteps   int
	DeviceBudget int
}

// CacheRecord is the cache written by one successful online verification.
type CacheRecord struct {
	AccountID      string
	DeviceID       string
	MaterialDigest string
	LastOnlineStep int64
	GraceSteps     int
	Generation     int
}

// OfflineDecision is the outcome of one offline verification.
type OfflineDecision struct {
	Allowed        bool
	AccountID      string
	DeviceID       string
	LastOnlineStep int64
	Remaining      int
	Generation     int
}

// OfflineStats reports cache occupancy and decision counters.
type OfflineStats struct {
	Devices           int
	Caches            int
	CurrentStep       int64
	CurrentGeneration int
	OnlineWrites      int
	OfflineAllowed    int
	OfflineDenied     int
	Revoked           int
}

// OfflineAuthGrace owns the per-device offline caches, the monotonic step
// clock and the cache generation.
type OfflineAuthGrace struct {
	cfg OfflineAuthConfig
	mu  sync.Mutex
}

// NewOfflineAuthGrace builds an empty registry with the given configuration.
func NewOfflineAuthGrace(cfg OfflineAuthConfig) *OfflineAuthGrace {
	return &OfflineAuthGrace{cfg: cfg}
}

// Config returns the configuration the registry was built with.
func (g *OfflineAuthGrace) Config() OfflineAuthConfig {
	return g.cfg
}

// SetStep moves the logical step forward. A smaller step is rejected.
func (g *OfflineAuthGrace) SetStep(step int64) error {
	return errNotImplemented
}

// CurrentStep returns the current logical step.
func (g *OfflineAuthGrace) CurrentStep() int64 {
	return 0
}

// OnlineVerify writes the device cache and advances the cache generation.
func (g *OfflineAuthGrace) OnlineVerify(accountID, deviceID, material string, generation int) (CacheRecord, error) {
	return CacheRecord{}, errNotImplemented
}

// OfflineVerify evaluates one offline authentication against the cache.
func (g *OfflineAuthGrace) OfflineVerify(accountID, deviceID, material string) (OfflineDecision, error) {
	return OfflineDecision{}, errNotImplemented
}

// Cached returns the cache of one device.
func (g *OfflineAuthGrace) Cached(deviceID string) (CacheRecord, bool) {
	return CacheRecord{}, false
}

// RevokeDevice drops the cache of one device.
func (g *OfflineAuthGrace) RevokeDevice(deviceID string) error {
	return errNotImplemented
}

// Stats reports cache occupancy and counters.
func (g *OfflineAuthGrace) Stats() OfflineStats {
	return OfflineStats{}
}

// Snapshot exports the step, generation, caches and counters.
func (g *OfflineAuthGrace) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole state from a snapshot.
func (g *OfflineAuthGrace) Restore(data []byte) error {
	return errNotImplemented
}
