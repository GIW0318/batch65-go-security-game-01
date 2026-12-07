package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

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
	cfg            OfflineAuthConfig
	mu             sync.Mutex
	step           int64
	generation     int
	caches         map[string]CacheRecord
	onlineWrites   int
	offlineAllowed int
	offlineDenied  int
	revoked        int
}

// NewOfflineAuthGrace builds an empty registry with the given configuration.
func NewOfflineAuthGrace(cfg OfflineAuthConfig) *OfflineAuthGrace {
	return &OfflineAuthGrace{
		cfg:    cfg,
		caches: make(map[string]CacheRecord),
	}
}

// Config returns the configuration the registry was built with.
func (g *OfflineAuthGrace) Config() OfflineAuthConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetStep moves the logical step forward. A smaller step is rejected.
func (g *OfflineAuthGrace) SetStep(step int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if step < g.step {
		return ErrStepRegression
	}
	g.step = step
	return nil
}

// CurrentStep returns the current logical step.
func (g *OfflineAuthGrace) CurrentStep() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.step
}

// OnlineVerify writes the device cache and advances the cache generation.
func (g *OfflineAuthGrace) OnlineVerify(accountID, deviceID, material string, generation int) (CacheRecord, error) {
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(deviceID) == "" || strings.TrimSpace(material) == "" {
		return CacheRecord{}, ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if generation != g.generation {
		return CacheRecord{}, ErrStaleGeneration
	}
	if record, ok := g.caches[deviceID]; ok && record.AccountID != accountID {
		return CacheRecord{}, ErrDeviceBound
	}
	if _, ok := g.caches[deviceID]; !ok && g.cfg.DeviceBudget > 0 && len(g.caches) >= g.cfg.DeviceBudget {
		return CacheRecord{}, ErrDeviceBudget
	}
	g.generation++
	record := CacheRecord{
		AccountID:      accountID,
		DeviceID:       deviceID,
		MaterialDigest: digestMaterial(material),
		LastOnlineStep: g.step,
		GraceSteps:     effectiveGrace(g.cfg.GraceSteps),
		Generation:     g.generation,
	}
	g.caches[deviceID] = record
	g.onlineWrites++
	return record, nil
}

// OfflineVerify evaluates one offline authentication against the cache.
func (g *OfflineAuthGrace) OfflineVerify(accountID, deviceID, material string) (OfflineDecision, error) {
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(deviceID) == "" || strings.TrimSpace(material) == "" {
		return OfflineDecision{}, ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	record, ok := g.caches[deviceID]
	if !ok {
		g.offlineDenied++
		return OfflineDecision{}, ErrCacheMissing
	}
	if record.AccountID != accountID {
		g.offlineDenied++
		return OfflineDecision{}, ErrAccountMismatch
	}
	if record.MaterialDigest != digestMaterial(material) {
		g.offlineDenied++
		return OfflineDecision{}, ErrMaterialMismatch
	}
	elapsed := g.step - record.LastOnlineStep
	remaining := record.GraceSteps - int(elapsed)
	if elapsed > int64(record.GraceSteps) {
		g.offlineDenied++
		return OfflineDecision{}, ErrGraceExhausted
	}
	g.offlineAllowed++
	return OfflineDecision{
		Allowed:        true,
		AccountID:      record.AccountID,
		DeviceID:       record.DeviceID,
		LastOnlineStep: record.LastOnlineStep,
		Remaining:      remaining,
		Generation:     record.Generation,
	}, nil
}

// Cached returns the cache of one device.
func (g *OfflineAuthGrace) Cached(deviceID string) (CacheRecord, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	record, ok := g.caches[deviceID]
	return record, ok
}

// RevokeDevice drops the cache of one device.
func (g *OfflineAuthGrace) RevokeDevice(deviceID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.caches[deviceID]; !ok {
		return ErrCacheMissing
	}
	delete(g.caches, deviceID)
	g.revoked++
	return nil
}

// Stats reports cache occupancy and counters.
func (g *OfflineAuthGrace) Stats() OfflineStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return OfflineStats{
		Devices:           len(g.caches),
		Caches:            len(g.caches),
		CurrentStep:       g.step,
		CurrentGeneration: g.generation,
		OnlineWrites:      g.onlineWrites,
		OfflineAllowed:    g.offlineAllowed,
		OfflineDenied:     g.offlineDenied,
		Revoked:           g.revoked,
	}
}

const offlineAuthSnapshotVersion = "offline-auth-grace/v1"

type offlineAuthSnapshot struct {
	Version        string                 `json:"version"`
	Step           int64                  `json:"step"`
	Generation     int                    `json:"generation"`
	Caches         map[string]CacheRecord `json:"caches"`
	OnlineWrites   int                    `json:"online_writes"`
	OfflineAllowed int                    `json:"offline_allowed"`
	OfflineDenied  int                    `json:"offline_denied"`
	Revoked        int                    `json:"revoked"`
}

// Snapshot exports the step, generation, caches and counters.
func (g *OfflineAuthGrace) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	caches := make(map[string]CacheRecord, len(g.caches))
	for deviceID, record := range g.caches {
		caches[deviceID] = record
	}
	payload, err := json.Marshal(offlineAuthSnapshot{
		Version:        offlineAuthSnapshotVersion,
		Step:           g.step,
		Generation:     g.generation,
		Caches:         caches,
		OnlineWrites:   g.onlineWrites,
		OfflineAllowed: g.offlineAllowed,
		OfflineDenied:  g.offlineDenied,
		Revoked:        g.revoked,
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// Restore replaces the whole state from a snapshot.
func (g *OfflineAuthGrace) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrSnapshotInvalid
	}
	var snapshot offlineAuthSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrSnapshotInvalid
	}
	if snapshot.Version != offlineAuthSnapshotVersion ||
		snapshot.Step < 0 ||
		snapshot.Generation < 0 ||
		snapshot.OnlineWrites < 0 ||
		snapshot.OfflineAllowed < 0 ||
		snapshot.OfflineDenied < 0 ||
		snapshot.Revoked < 0 {
		return ErrSnapshotInvalid
	}
	caches := make(map[string]CacheRecord, len(snapshot.Caches))
	for deviceID, record := range snapshot.Caches {
		if strings.TrimSpace(deviceID) == "" ||
			strings.TrimSpace(record.DeviceID) == "" ||
			strings.TrimSpace(record.AccountID) == "" ||
			strings.TrimSpace(record.MaterialDigest) == "" ||
			record.LastOnlineStep < 0 ||
			record.Generation <= 0 ||
			record.Generation > snapshot.Generation ||
			record.GraceSteps < 0 ||
			record.DeviceID != deviceID {
			return ErrSnapshotInvalid
		}
		caches[deviceID] = record
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.step = snapshot.Step
	g.generation = snapshot.Generation
	g.caches = caches
	g.onlineWrites = snapshot.OnlineWrites
	g.offlineAllowed = snapshot.OfflineAllowed
	g.offlineDenied = snapshot.OfflineDenied
	g.revoked = snapshot.Revoked
	return nil
}

func effectiveGrace(grace int) int {
	if grace <= 0 {
		return 0
	}
	return grace
}

func digestMaterial(material string) string {
	sum := sha256.Sum256([]byte(material))
	return hex.EncodeToString(sum[:])
}
