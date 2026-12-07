package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while removing and renaming directory entries under sticky
// directory rules.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrDirExists      = errors.New("directory already exists")
	ErrDirNotFound    = errors.New("directory not found")
	ErrEntryExists    = errors.New("entry already exists")
	ErrEntryNotFound  = errors.New("entry not found")
	ErrDenied         = errors.New("operation denied by directory arbitration")
	ErrStepBudget     = errors.New("adjudication step budget exhausted")
	ErrBadSnapshot    = errors.New("malformed sticky directory snapshot")
)

// ArbiterConfig carries the bound on adjudication steps for one operation. A
// non-positive value means no bound.
type ArbiterConfig struct {
	MaxAdjudicationSteps int
}

// Subject is the caller of a directory operation.
type Subject struct {
	ID         string
	Privileged bool
}

// DirInfo describes one directory and its entry count.
type DirInfo struct {
	DirID   string
	Owner   string
	Sticky  bool
	Entries int
}

// EntryInfo describes one directory entry. Symlink reports whether the entry
// is a link and Target carries the link target.
type EntryInfo struct {
	DirID   string
	Name    string
	Owner   string
	Symlink bool
	Target  string
}

// Verdict reports the outcome and number of adjudication layers for one
// operation.
type Verdict struct {
	Allowed bool
	Steps   int
	Reason  string
}

// ArbiterStats reports directories, entries and operation outcomes.
type ArbiterStats struct {
	Dirs    int
	Entries int
	Deletes int
	Renames int
	Denials int
}

// StickyDirArbiter owns directories, their sticky markers, entry ownership
// records and per-subject write permissions.
type StickyDirArbiter struct {
	cfg ArbiterConfig
	mu  sync.Mutex
}

// NewStickyDirArbiter builds an empty arbiter with the given step bound.
func NewStickyDirArbiter(cfg ArbiterConfig) *StickyDirArbiter {
	return &StickyDirArbiter{cfg: cfg}
}

// Config returns the configuration the arbiter was built with.
func (a *StickyDirArbiter) Config() ArbiterConfig {
	return a.cfg
}

// CreateDir registers one directory with its owner and sticky marker.
func (a *StickyDirArbiter) CreateDir(dirID, owner string, sticky bool) error {
	return errNotImplemented
}

// SetSticky changes the sticky marker of one directory.
func (a *StickyDirArbiter) SetSticky(dirID string, sticky bool) error {
	return errNotImplemented
}

// SetWritable records whether one subject may write to one directory.
func (a *StickyDirArbiter) SetWritable(dirID, subjectID string, writable bool) error {
	return errNotImplemented
}

// Dir returns the state of one directory.
func (a *StickyDirArbiter) Dir(dirID string) (DirInfo, bool) {
	return DirInfo{}, false
}

// PutEntry registers a regular directory entry with its owner.
func (a *StickyDirArbiter) PutEntry(dirID, name, owner string) error {
	return errNotImplemented
}

// PutSymlink registers a directory entry that is a symbolic link.
func (a *StickyDirArbiter) PutSymlink(dirID, name, owner, target string) error {
	return errNotImplemented
}

// Entry returns the state of one directory entry.
func (a *StickyDirArbiter) Entry(dirID, name string) (EntryInfo, bool) {
	return EntryInfo{}, false
}

// Delete adjudicates and performs removal of one directory entry.
func (a *StickyDirArbiter) Delete(subject Subject, dirID, name string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// Rename adjudicates and performs a rename, including source, target and
// overwritten entry layers.
func (a *StickyDirArbiter) Rename(subject Subject, srcDir, name, dstDir, newName string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// Stats reports directories, entries and operation counters.
func (a *StickyDirArbiter) Stats() ArbiterStats {
	return ArbiterStats{}
}

// Snapshot exports directories, entries, write permissions and counters.
func (a *StickyDirArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *StickyDirArbiter) Restore(data []byte) error {
	return errNotImplemented
}
