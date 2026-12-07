package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering lockfile data and while verifying a
// dependency closure.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrDuplicateEntry  = errors.New("duplicate lock entry")
	ErrEntryNotFound   = errors.New("lock entry not found")
	ErrEntryBudget     = errors.New("lock entry budget exhausted")
	ErrDigestLength    = errors.New("lock digest too long")
	ErrDigestMissing   = errors.New("lock digest missing")
	ErrDigestMismatch  = errors.New("lock digest mismatch")
	ErrMissingEntry    = errors.New("closure entry missing from lockfile")
	ErrExtraEntry      = errors.New("lockfile entry outside closure")
	ErrVersionConflict = errors.New("module version conflict")
	ErrDepthBudget     = errors.New("closure depth budget exhausted")
	ErrNoArtifact      = errors.New("artifact content missing")
	ErrNotVerified     = errors.New("closure not verified")
	ErrBadSnapshot     = errors.New("malformed lockfile snapshot")
)

// LockfileConfig bounds the closure the guard is willing to verify. A
// non-positive bound means that dimension is not capped.
type LockfileConfig struct {
	MaxClosureDepth int
	MaxLockEntries  int
	MaxDigestLength int
}

// LockRef names one module path at one version.
type LockRef struct {
	Path    string
	Version string
}

// LockEntry is one lockfile row: a module path, a version, a content digest
// and an optional source hint.
type LockEntry struct {
	Path    string
	Version string
	Digest  string
	Source  string
}

// Requirement is one parent to child edge in the dependency graph.
type Requirement struct {
	Parent LockRef
	Child  LockRef
}

// VerifyReport summarizes one closure verification.
type VerifyReport struct {
	LockEntries    int
	Roots          int
	ClosureEntries int
	MaxDepth       int
	Confirmed      int
	Extras         int
}

// GuardStats reports the current guard occupancy.
type GuardStats struct {
	LockEntries  int
	Roots        int
	Requirements int
	Artifacts    int
	Replaces     int
	Verified     bool
}

// LockfileIntegrityGuard owns lockfile entries, the dependency graph, artifact
// contents and the last verification result.
type LockfileIntegrityGuard struct {
	cfg LockfileConfig
	mu  sync.Mutex
}

// NewLockfileIntegrityGuard builds an empty guard with the given bounds.
func NewLockfileIntegrityGuard(cfg LockfileConfig) *LockfileIntegrityGuard {
	return &LockfileIntegrityGuard{cfg: cfg}
}

// Config returns the bounds the guard was built with.
func (g *LockfileIntegrityGuard) Config() LockfileConfig {
	return g.cfg
}

// AddLockEntry registers one lockfile entry.
func (g *LockfileIntegrityGuard) AddLockEntry(entry LockEntry) error {
	return errNotImplemented
}

// RemoveLockEntry drops the entry of one module path and version.
func (g *LockfileIntegrityGuard) RemoveLockEntry(path, version string) error {
	return errNotImplemented
}

// LockEntries returns the registered entries ordered by path and version.
func (g *LockfileIntegrityGuard) LockEntries() []LockEntry {
	return nil
}

// SetRoots declares the direct dependencies the closure starts from.
func (g *LockfileIntegrityGuard) SetRoots(roots []LockRef) error {
	return errNotImplemented
}

// AddRequirement registers one parent to child dependency edge.
func (g *LockfileIntegrityGuard) AddRequirement(parent, child LockRef) error {
	return errNotImplemented
}

// AddReplace registers a replacement that redirects one reference to another
// module path and version.
func (g *LockfileIntegrityGuard) AddReplace(from, to LockRef) error {
	return errNotImplemented
}

// AddArtifact stores the content used to recompute the digest of one module
// version.
func (g *LockfileIntegrityGuard) AddArtifact(path, version, content string) error {
	return errNotImplemented
}

// DigestFor returns the digest bound to one module path, version and content.
func (g *LockfileIntegrityGuard) DigestFor(path, version, content string) string {
	return ""
}

// Verify expands the closure and compares it with the lockfile entries.
func (g *LockfileIntegrityGuard) Verify() (VerifyReport, error) {
	return VerifyReport{}, errNotImplemented
}

// InstallableEntries returns the verified closure entries, never a partial
// set.
func (g *LockfileIntegrityGuard) InstallableEntries() ([]LockEntry, error) {
	return nil, errNotImplemented
}

// Snapshot exports entries, roots, requirements, replacements and artifacts.
func (g *LockfileIntegrityGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *LockfileIntegrityGuard) Restore(data []byte) error {
	return errNotImplemented
}

// Stats reports the current guard occupancy.
func (g *LockfileIntegrityGuard) Stats() GuardStats {
	return GuardStats{}
}
