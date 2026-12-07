package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors returned by the mount error degrade guard.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrMountExists    = errors.New("mount already registered")
	ErrMountNotFound  = errors.New("mount not found")
	ErrMountLimit     = errors.New("mount limit reached")
	ErrReadOnly       = errors.New("mount is read-only")
	ErrRecoveryDenied = errors.New("recovery denied")
	ErrNotReadOnly    = errors.New("mount is not read-only")
	ErrDirtyBudget    = errors.New("dirty page budget exhausted")
	ErrStaleWriter    = errors.New("stale write token")
	ErrBadSnapshot    = errors.New("malformed mount guard snapshot")
)

// FsErrorConfig carries the bounds used by one guard instance.
type FsErrorConfig struct {
	WindowTicks        int
	ErrorThreshold     int
	MaxErrorsPerWindow int
	MaxDirtyPages      int
	MaxMounts          int
}

// RecoveryCredential authorizes an explicit recovery request.
type RecoveryCredential struct {
	Issuer     string
	Generation int
}

// WriteToken is handed out per mount generation and must be refreshed after a
// read-only transition.
type WriteToken struct {
	MountID    string
	Generation int
}

// ErrorCounters reports metadata error totals for one mount.
type ErrorCounters struct {
	Total      int
	Window     int
	Dropped    int
	ByCategory map[string]int
}

// MountStatus reports the lifecycle state of one mount.
type MountStatus struct {
	MountID        string
	ReadOnly       bool
	Generation     int
	Tick           int
	DirtyPages     int
	CommittedPages int
	DiscardedPages int
}

// FsErrorStats aggregates the whole guard.
type FsErrorStats struct {
	Mounts         int
	ReadOnlyMounts int
	TotalErrors    int
	DroppedErrors  int
	CommittedPages int
	DiscardedPages int
}

const (
	snapshotMagic   = "gsb/batch65-go-safety-sys-07/fs-error-degrade-guard"
	snapshotVersion = 1
)

// mountState is the per-mount bookkeeping guarded by FsErrorDegradeGuard.mu.
type mountState struct {
	id             string
	readOnly       bool
	generation     int
	tick           int
	categoryWindow map[string]int
	totalErrors    int
	droppedErrors  int
	dirtyPages     []string
	committedPages int
	discardedPages int
}

// FsErrorDegradeGuard tracks per-mount metadata errors and flips a mount to
// read-only once a category crosses its threshold.
type FsErrorDegradeGuard struct {
	cfg    FsErrorConfig
	mu     sync.Mutex
	mounts map[string]*mountState
}

// NewFsErrorDegradeGuard builds an empty guard with the given bounds.
func NewFsErrorDegradeGuard(cfg FsErrorConfig) *FsErrorDegradeGuard {
	return &FsErrorDegradeGuard{
		cfg:    cfg,
		mounts: make(map[string]*mountState),
	}
}

// Config returns the bounds the guard was built with.
func (g *FsErrorDegradeGuard) Config() FsErrorConfig {
	return g.cfg
}

func blankIdentifier(value string) bool {
	return strings.TrimSpace(value) == ""
}

// countersLocked returns a detached copy of the mount counters so callers can
// never mutate the guard state through the returned map.
func (m *mountState) countersLocked() ErrorCounters {
	byCategory := make(map[string]int, len(m.categoryWindow))
	window := 0
	for category, count := range m.categoryWindow {
		byCategory[category] = count
		window += count
	}
	return ErrorCounters{
		Total:      m.totalErrors,
		Window:     window,
		Dropped:    m.droppedErrors,
		ByCategory: byCategory,
	}
}

// enterReadOnlyLocked performs the one-way active -> read-only transition and
// truncates every staged-but-uncommitted dirty page at the commit boundary.
// The caller must hold g.mu.
func (m *mountState) enterReadOnlyLocked() {
	if m.readOnly {
		return
	}
	m.readOnly = true
	m.generation++
	m.discardedPages += len(m.dirtyPages)
	m.dirtyPages = nil
}

// Mount registers one mount point in the active state.
func (g *FsErrorDegradeGuard) Mount(mountID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if blankIdentifier(mountID) {
		return ErrInvalidRequest
	}
	if _, exists := g.mounts[mountID]; exists {
		return ErrMountExists
	}
	if g.cfg.MaxMounts > 0 && len(g.mounts) >= g.cfg.MaxMounts {
		return ErrMountLimit
	}

	g.mounts[mountID] = &mountState{
		id:             mountID,
		generation:     1,
		categoryWindow: make(map[string]int),
	}
	return nil
}

// AdvanceTick moves the deterministic window clock of one mount by one tick
// and returns the position inside the current window. Reaching WindowTicks
// opens a fresh window and clears the per-category window counts; cumulative
// totals are untouched.
func (g *FsErrorDegradeGuard) AdvanceTick(mountID string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if blankIdentifier(mountID) {
		return 0, ErrInvalidRequest
	}
	mount, ok := g.mounts[mountID]
	if !ok {
		return 0, ErrMountNotFound
	}

	mount.tick++
	if mount.tick >= g.cfg.WindowTicks {
		mount.categoryWindow = make(map[string]int)
		mount.tick = 0
	}
	return mount.tick, nil
}

// RecordError records one metadata error of the given category. Category
// counts are kept per category inside the current window; a category that
// reaches ErrorThreshold flips the whole mount to read-only in the same
// critical section. Errors beyond MaxErrorsPerWindow for one category are
// counted as dropped and never push the category past its cap.
func (g *FsErrorDegradeGuard) RecordError(mountID, category string) (ErrorCounters, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if blankIdentifier(mountID) {
		return ErrorCounters{}, ErrInvalidRequest
	}
	mount, ok := g.mounts[mountID]
	if !ok {
		return ErrorCounters{}, ErrMountNotFound
	}
	if blankIdentifier(category) {
		return ErrorCounters{}, ErrInvalidRequest
	}
	if mount.readOnly {
		return ErrorCounters{}, ErrReadOnly
	}

	if mount.categoryWindow[category] >= g.cfg.MaxErrorsPerWindow {
		mount.droppedErrors++
		return mount.countersLocked(), nil
	}

	mount.categoryWindow[category]++
	mount.totalErrors++
	if mount.categoryWindow[category] >= g.cfg.ErrorThreshold {
		mount.enterReadOnlyLocked()
	}
	return mount.countersLocked(), nil
}

// OpenWrite hands out a write token for the current mount generation.
func (g *FsErrorDegradeGuard) OpenWrite(mountID string) (WriteToken, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if blankIdentifier(mountID) {
		return WriteToken{}, ErrInvalidRequest
	}
	mount, ok := g.mounts[mountID]
	if !ok {
		return WriteToken{}, ErrMountNotFound
	}
	if mount.readOnly {
		return WriteToken{}, ErrReadOnly
	}
	return WriteToken{MountID: mount.id, Generation: mount.generation}, nil
}

// Write authorizes one write carrying a valid token. The read-only check and
// the token-generation check run under the guard lock, so a concurrent
// read-only transition immediately invalidates every outstanding token.
func (g *FsErrorDegradeGuard) Write(token WriteToken, length int) error {
	_ = length

	g.mu.Lock()
	defer g.mu.Unlock()

	if blankIdentifier(token.MountID) {
		return ErrInvalidRequest
	}
	mount, ok := g.mounts[token.MountID]
	if !ok {
		return ErrMountNotFound
	}
	if mount.readOnly {
		return ErrReadOnly
	}
	if token.Generation != mount.generation {
		return ErrStaleWriter
	}
	return nil
}

// ChangeMetadata accepts one metadata change request while the mount is active.
func (g *FsErrorDegradeGuard) ChangeMetadata(mountID, kind string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if blankIdentifier(mountID) {
		return ErrInvalidRequest
	}
	mount, ok := g.mounts[mountID]
	if !ok {
		return ErrMountNotFound
	}
	if blankIdentifier(kind) {
		return ErrInvalidRequest
	}
	if mount.readOnly {
		return ErrReadOnly
	}
	return nil
}

// StageDirty registers one dirty page and returns the number of pages now
// pending at the commit boundary.
func (g *FsErrorDegradeGuard) StageDirty(mountID, pageID string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if blankIdentifier(mountID) {
		return 0, ErrInvalidRequest
	}
	mount, ok := g.mounts[mountID]
	if !ok {
		return 0, ErrMountNotFound
	}
	if blankIdentifier(pageID) {
		return 0, ErrInvalidRequest
	}
	if mount.readOnly {
		return 0, ErrReadOnly
	}
	if len(mount.dirtyPages) >= g.cfg.MaxDirtyPages {
		return 0, ErrDirtyBudget
	}

	mount.dirtyPages = append(mount.dirtyPages, pageID)
	return len(mount.dirtyPages), nil
}

// Commit moves every page currently registered at the boundary into the
// committed count and returns how many whole pages were committed.
func (g *FsErrorDegradeGuard) Commit(mountID string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if blankIdentifier(mountID) {
		return 0, ErrInvalidRequest
	}
	mount, ok := g.mounts[mountID]
	if !ok {
		return 0, ErrMountNotFound
	}

	committed := len(mount.dirtyPages)
	mount.committedPages += committed
	mount.dirtyPages = nil
	return committed, nil
}

// RequestRecovery explicitly clears the read-only state. The credential must
// carry a non-empty issuer and a generation not lower than the mount's
// current generation. A successful recovery bumps the generation once, clears
// the error counters and reopens writes; old tokens stay invalid.
func (g *FsErrorDegradeGuard) RequestRecovery(mountID string, cred RecoveryCredential) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if blankIdentifier(mountID) {
		return ErrInvalidRequest
	}
	mount, ok := g.mounts[mountID]
	if !ok {
		return ErrMountNotFound
	}
	if !mount.readOnly {
		return ErrNotReadOnly
	}
	if blankIdentifier(cred.Issuer) || cred.Generation < mount.generation {
		return ErrRecoveryDenied
	}

	mount.readOnly = false
	mount.generation++
	mount.tick = 0
	mount.categoryWindow = make(map[string]int)
	mount.totalErrors = 0
	mount.droppedErrors = 0
	return nil
}

// State reports one mount status.
func (g *FsErrorDegradeGuard) State(mountID string) (MountStatus, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	mount, ok := g.mounts[mountID]
	if !ok {
		return MountStatus{}, false
	}
	return MountStatus{
		MountID:        mount.id,
		ReadOnly:       mount.readOnly,
		Generation:     mount.generation,
		Tick:           mount.tick,
		DirtyPages:     len(mount.dirtyPages),
		CommittedPages: mount.committedPages,
		DiscardedPages: mount.discardedPages,
	}, true
}

// Counters reports the error counters of one mount.
func (g *FsErrorDegradeGuard) Counters(mountID string) (ErrorCounters, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	mount, ok := g.mounts[mountID]
	if !ok {
		return ErrorCounters{}, false
	}
	return mount.countersLocked(), true
}

// Stats aggregates every registered mount.
func (g *FsErrorDegradeGuard) Stats() FsErrorStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := FsErrorStats{}
	for _, mount := range g.mounts {
		stats.Mounts++
		if mount.readOnly {
			stats.ReadOnlyMounts++
		}
		stats.TotalErrors += mount.totalErrors
		stats.DroppedErrors += mount.droppedErrors
		stats.CommittedPages += mount.committedPages
		stats.DiscardedPages += mount.discardedPages
	}
	return stats
}

// snapshotEnvelope is the versioned, self-describing snapshot payload.
type snapshotEnvelope struct {
	Magic   string          `json:"magic"`
	Version int             `json:"version"`
	Mounts  []snapshotMount `json:"mounts"`
}

type snapshotMount struct {
	MountID        string         `json:"mount_id"`
	ReadOnly       bool           `json:"read_only"`
	Generation     int            `json:"generation"`
	Tick           int            `json:"tick"`
	Categories     map[string]int `json:"categories"`
	TotalErrors    int            `json:"total_errors"`
	DroppedErrors  int            `json:"dropped_errors"`
	DirtyPages     []string       `json:"dirty_pages"`
	CommittedPages int            `json:"committed_pages"`
	DiscardedPages int            `json:"discarded_pages"`
}

// Snapshot exports every mount status and counter as a versioned JSON blob.
func (g *FsErrorDegradeGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	ids := make([]string, 0, len(g.mounts))
	for mountID := range g.mounts {
		ids = append(ids, mountID)
	}
	sort.Strings(ids)

	envelope := snapshotEnvelope{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Mounts:  make([]snapshotMount, 0, len(ids)),
	}
	for _, mountID := range ids {
		mount := g.mounts[mountID]
		categories := make(map[string]int, len(mount.categoryWindow))
		for category, count := range mount.categoryWindow {
			categories[category] = count
		}
		dirtyPages := append([]string(nil), mount.dirtyPages...)
		envelope.Mounts = append(envelope.Mounts, snapshotMount{
			MountID:        mount.id,
			ReadOnly:       mount.readOnly,
			Generation:     mount.generation,
			Tick:           mount.tick,
			Categories:     categories,
			TotalErrors:    mount.totalErrors,
			DroppedErrors:  mount.droppedErrors,
			DirtyPages:     dirtyPages,
			CommittedPages: mount.committedPages,
			DiscardedPages: mount.discardedPages,
		})
	}
	return json.Marshal(envelope)
}

// Restore replaces the whole guard state from a snapshot. Empty or
// unrecognizable payloads return ErrBadSnapshot and leave the current state
// untouched; generation values are restored verbatim and never regress.
func (g *FsErrorDegradeGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	restored := make(map[string]*mountState, len(envelope.Mounts))
	for _, recorded := range envelope.Mounts {
		if blankIdentifier(recorded.MountID) {
			return ErrBadSnapshot
		}
		if _, duplicate := restored[recorded.MountID]; duplicate {
			return ErrBadSnapshot
		}
		if recorded.Generation < 1 || recorded.Tick < 0 ||
			recorded.TotalErrors < 0 || recorded.DroppedErrors < 0 ||
			recorded.CommittedPages < 0 || recorded.DiscardedPages < 0 {
			return ErrBadSnapshot
		}

		categories := make(map[string]int, len(recorded.Categories))
		for category, count := range recorded.Categories {
			if blankIdentifier(category) || count < 0 {
				return ErrBadSnapshot
			}
			categories[category] = count
		}
		dirtyPages := make([]string, 0, len(recorded.DirtyPages))
		for _, pageID := range recorded.DirtyPages {
			if blankIdentifier(pageID) {
				return ErrBadSnapshot
			}
			dirtyPages = append(dirtyPages, pageID)
		}

		restored[recorded.MountID] = &mountState{
			id:             recorded.MountID,
			readOnly:       recorded.ReadOnly,
			generation:     recorded.Generation,
			tick:           recorded.Tick,
			categoryWindow: categories,
			totalErrors:    recorded.TotalErrors,
			droppedErrors:  recorded.DroppedErrors,
			dirtyPages:     dirtyPages,
			committedPages: recorded.CommittedPages,
			discardedPages: recorded.DiscardedPages,
		}
	}

	g.mu.Lock()
	g.mounts = restored
	g.mu.Unlock()
	return nil
}
