package task

import (
	"encoding/json"
	"errors"
	"sync"
)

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

const snapshotMarker = "sticky-dir-arbiter/v1"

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

// directoryRecord is the internal record of one directory, its sticky marker
// and the per-subject write registrations.
type directoryRecord struct {
	DirID    string
	Owner    string
	Sticky   bool
	Writable map[string]bool
	Entries  map[string]*entryRecord
}

// entryRecord is the internal ownership record of one directory entry.
type entryRecord struct {
	DirID   string
	Name    string
	Owner   string
	Symlink bool
	Target  string
}

// snapshotState is the serialized representation of the whole arbiter.
type snapshotState struct {
	Marker string            `json:"marker"`
	Dirs   []directoryRecord `json:"dirs"`
	Stats  ArbiterStats      `json:"stats"`
}

// StickyDirArbiter owns directories, their sticky markers, entry ownership
// records and per-subject write permissions.
type StickyDirArbiter struct {
	cfg   ArbiterConfig
	mu    sync.Mutex
	dirs  map[string]*directoryRecord
	stats ArbiterStats
}

// NewStickyDirArbiter builds an empty arbiter with the given step bound.
func NewStickyDirArbiter(cfg ArbiterConfig) *StickyDirArbiter {
	return &StickyDirArbiter{cfg: cfg, dirs: make(map[string]*directoryRecord)}
}

// Config returns the configuration the arbiter was built with.
func (a *StickyDirArbiter) Config() ArbiterConfig {
	return a.cfg
}

// CreateDir registers one directory with its owner and sticky marker.
func (a *StickyDirArbiter) CreateDir(dirID, owner string, sticky bool) error {
	if blank(dirID) || blank(owner) {
		return ErrInvalidRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.dirs[dirID]; ok {
		return ErrDirExists
	}
	a.dirs[dirID] = &directoryRecord{
		DirID:    dirID,
		Owner:    owner,
		Sticky:   sticky,
		Writable: make(map[string]bool),
		Entries:  make(map[string]*entryRecord),
	}
	a.stats.Dirs = len(a.dirs)
	return nil
}

// SetSticky changes the sticky marker of one directory.
func (a *StickyDirArbiter) SetSticky(dirID string, sticky bool) error {
	if blank(dirID) {
		return ErrInvalidRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	dir, ok := a.dirs[dirID]
	if !ok {
		return ErrDirNotFound
	}
	dir.Sticky = sticky
	return nil
}

// SetWritable records whether one subject may write to one directory.
func (a *StickyDirArbiter) SetWritable(dirID, subjectID string, writable bool) error {
	if blank(dirID) || blank(subjectID) {
		return ErrInvalidRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	dir, ok := a.dirs[dirID]
	if !ok {
		return ErrDirNotFound
	}
	dir.Writable[subjectID] = writable
	return nil
}

// Dir returns the state of one directory.
func (a *StickyDirArbiter) Dir(dirID string) (DirInfo, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	dir, ok := a.dirs[dirID]
	if !ok {
		return DirInfo{}, false
	}
	return DirInfo{
		DirID:   dir.DirID,
		Owner:   dir.Owner,
		Sticky:  dir.Sticky,
		Entries: len(dir.Entries),
	}, true
}

// PutEntry registers a regular directory entry with its owner.
func (a *StickyDirArbiter) PutEntry(dirID, name, owner string) error {
	return a.putEntry(dirID, name, owner, false, "")
}

// PutSymlink registers a directory entry that is a symbolic link.
func (a *StickyDirArbiter) PutSymlink(dirID, name, owner, target string) error {
	if blank(target) {
		return ErrInvalidRequest
	}
	return a.putEntry(dirID, name, owner, true, target)
}

func (a *StickyDirArbiter) putEntry(dirID, name, owner string, symlink bool, target string) error {
	if blank(dirID) || blank(name) || blank(owner) {
		return ErrInvalidRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	dir, ok := a.dirs[dirID]
	if !ok {
		return ErrDirNotFound
	}
	if _, ok := dir.Entries[name]; ok {
		return ErrEntryExists
	}
	dir.Entries[name] = &entryRecord{
		DirID:   dirID,
		Name:    name,
		Owner:   owner,
		Symlink: symlink,
		Target:  target,
	}
	a.stats.Entries++
	return nil
}

// Entry returns the state of one directory entry.
func (a *StickyDirArbiter) Entry(dirID, name string) (EntryInfo, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	dir, ok := a.dirs[dirID]
	if !ok {
		return EntryInfo{}, false
	}
	entry, ok := dir.Entries[name]
	if !ok {
		return EntryInfo{}, false
	}
	return EntryInfo{
		DirID:   entry.DirID,
		Name:    entry.Name,
		Owner:   entry.Owner,
		Symlink: entry.Symlink,
		Target:  entry.Target,
	}, true
}

// Delete adjudicates and performs removal of one directory entry.
func (a *StickyDirArbiter) Delete(subject Subject, dirID, name string) (Verdict, error) {
	if blank(dirID) || blank(name) {
		return Verdict{}, ErrInvalidRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	dir, ok := a.dirs[dirID]
	if !ok {
		return Verdict{}, ErrDirNotFound
	}
	entry, ok := dir.Entries[name]
	if !ok {
		return Verdict{}, ErrEntryNotFound
	}

	allowed, reason := a.canRemove(subject, dir, entry)
	if !allowed {
		a.stats.Denials++
		return Verdict{Allowed: false, Steps: 1, Reason: reason}, ErrDenied
	}

	delete(dir.Entries, name)
	a.stats.Entries--
	a.stats.Deletes++
	return Verdict{Allowed: true, Steps: 1, Reason: reason}, nil
}

// Rename adjudicates and performs a rename, including source, target and
// overwritten entry layers. All adjudication and the state mutation happen in
// one critical section so a failed layer never leaves partial changes.
func (a *StickyDirArbiter) Rename(subject Subject, srcDir, name, dstDir, newName string) (Verdict, error) {
	if blank(srcDir) || blank(name) || blank(dstDir) || blank(newName) {
		return Verdict{}, ErrInvalidRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	source, ok := a.dirs[srcDir]
	if !ok {
		return Verdict{}, ErrDirNotFound
	}
	entry, ok := source.Entries[name]
	if !ok {
		return Verdict{}, ErrEntryNotFound
	}
	target, ok := a.dirs[dstDir]
	if !ok {
		return Verdict{}, ErrDirNotFound
	}

	overwrite := false
	var replaced *entryRecord
	if existing, ok := target.Entries[newName]; ok && existing != entry {
		overwrite = true
		replaced = existing
	}
	steps := 2
	if overwrite {
		steps = 3
	}
	if a.cfg.MaxAdjudicationSteps > 0 && steps > a.cfg.MaxAdjudicationSteps {
		return Verdict{Allowed: false, Steps: steps, Reason: "adjudication step budget exhausted"}, ErrStepBudget
	}

	// Layer 1: source directory adjudication.
	if allowed, reason := a.canRemove(subject, source, entry); !allowed {
		a.stats.Denials++
		return Verdict{Allowed: false, Steps: 1, Reason: reason}, ErrDenied
	}

	// Layer 2: target directory write adjudication. Privileged subjects pass
	// every layer; otherwise the subject needs a registered write grant.
	if !subject.Privileged && !target.Writable[subject.ID] {
		a.stats.Denials++
		return Verdict{Allowed: false, Steps: 2, Reason: "target directory is not writable by subject"}, ErrDenied
	}

	// Layer 3: overwrite adjudication against the existing target entry.
	if overwrite {
		if !a.canOverwrite(subject, target, replaced) {
			a.stats.Denials++
			return Verdict{Allowed: false, Steps: 3, Reason: "subject may not overwrite the existing target entry"}, ErrDenied
		}
	}

	// Commit under the same lock: remove the source, remove the overwritten
	// entry (if any) and insert the entry under its new name with the original
	// owner and link attributes intact.
	delete(source.Entries, name)
	if overwrite {
		delete(target.Entries, newName)
	}
	moved := *entry
	moved.DirID = dstDir
	moved.Name = newName
	target.Entries[newName] = &moved
	if overwrite {
		a.stats.Entries--
	}
	a.stats.Renames++
	return Verdict{Allowed: true, Steps: steps, Reason: "rename committed"}, nil
}

// canRemove decides one removal/rename-source layer against a directory and
// the entry being moved or deleted. Sticky directories only allow the
// directory owner, the entry owner or a privileged subject; non-sticky
// directories only require a registered write grant.
func (a *StickyDirArbiter) canRemove(subject Subject, dir *directoryRecord, entry *entryRecord) (bool, string) {
	if subject.Privileged {
		return true, "privileged subject"
	}
	if dir.Sticky {
		if subject.ID == dir.Owner {
			return true, "subject owns the sticky directory"
		}
		if subject.ID == entry.Owner {
			return true, "subject owns the entry"
		}
		return false, "sticky directory: neither directory nor entry owner"
	}
	if dir.Writable[subject.ID] {
		return true, "subject has write permission"
	}
	return false, "directory is not writable by subject"
}

// canOverwrite decides the third rename layer against the entry that already
// occupies the target name. For a sticky target the directory owner, the
// existing entry owner or a privileged subject may overwrite; for a
// non-sticky target the layer-2 write grant is the gate.
func (a *StickyDirArbiter) canOverwrite(subject Subject, target *directoryRecord, replaced *entryRecord) bool {
	if subject.Privileged {
		return true
	}
	if target.Sticky {
		return subject.ID == target.Owner || subject.ID == replaced.Owner
	}
	return target.Writable[subject.ID]
}

// Stats reports directories, entries and operation counters.
func (a *StickyDirArbiter) Stats() ArbiterStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	dirs, entries := 0, 0
	for _, dir := range a.dirs {
		dirs++
		entries += len(dir.Entries)
	}
	a.stats.Dirs = dirs
	a.stats.Entries = entries
	return a.stats
}

// Snapshot exports directories, entries, write permissions and counters.
func (a *StickyDirArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	state := snapshotState{Marker: snapshotMarker, Stats: a.stats}
	for _, dir := range a.dirs {
		state.Dirs = append(state.Dirs, *dir)
	}
	data, err := json.Marshal(&state)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole arbiter state from a snapshot. Empty or
// unrecognized payloads are rejected without touching the current state.
func (a *StickyDirArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Marker != snapshotMarker || state.Dirs == nil {
		return ErrBadSnapshot
	}

	dirs := make(map[string]*directoryRecord, len(state.Dirs))
	for i := range state.Dirs {
		dir := state.Dirs[i]
		if blank(dir.DirID) || blank(dir.Owner) || dir.Writable == nil || dir.Entries == nil {
			return ErrBadSnapshot
		}
		if _, dup := dirs[dir.DirID]; dup {
			return ErrBadSnapshot
		}
		dirs[dir.DirID] = &dir
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.dirs = dirs
	a.stats = state.Stats
	a.recomputeCountsLocked()
	return nil
}

// recomputeCountsLocked keeps the aggregate counters consistent with the
// directory and entry records.
func (a *StickyDirArbiter) recomputeCountsLocked() {
	entries := 0
	for _, dir := range a.dirs {
		entries += len(dir.Entries)
	}
	a.stats.Dirs = len(a.dirs)
	a.stats.Entries = entries
}

// blank reports whether s is empty or contains only whitespace.
func blank(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\v' && r != '\f' {
			return false
		}
	}
	return true
}
