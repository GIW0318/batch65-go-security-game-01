package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while inheriting creation masks, registering directory
// defaults and evaluating file creation requests.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrInvalidMode     = errors.New("invalid mode")
	ErrProcessExists   = errors.New("process already exists")
	ErrProcessNotFound = errors.New("process not found")
	ErrProcessBudget   = errors.New("process budget exhausted")
	ErrDirExists       = errors.New("directory already exists")
	ErrDirNotFound     = errors.New("directory not found")
	ErrRestrictedWrite = errors.New("restricted directory rejects group or other write")
	ErrEmptyMode       = errors.New("creation mode has no permission bits")
	ErrBadSnapshot     = errors.New("malformed creation snapshot")
)

const (
	// permBits covers the nine file permission bits (owner/group/other,
	// read/write/execute). Setuid/setgid/sticky bits are not permission
	// bits for this arbiter.
	permBits uint32 = 0o00000777
	// groupWriteBit is the group write permission (020).
	groupWriteBit uint32 = 0o00000020
	// otherWriteBit is the other write permission (002).
	otherWriteBit uint32 = 0o00000002

	snapshotFormat  = "gsb/batch65-go-safety-sys-02/umask-creation-arbiter"
	snapshotVersion = 1
)

// MaskConfig carries the fixed mask used on the privileged creation path and
// the bound on registered processes. A non-positive MaxProcesses means no
// bound.
type MaskConfig struct {
	PrivilegedMask uint32
	MaxProcesses   int
}

// CreateRequest is one file creation request. Mode carries permission bits
// only. Privileged selects the fixed mask from the registry instead of the
// mask of ProcessID.
type CreateRequest struct {
	ProcessID  string
	DirID      string
	Name       string
	Mode       uint32
	Privileged bool
}

// CreatedFile is the record returned for a successful creation.
type CreatedFile struct {
	ProcessID     string
	DirID         string
	Name          string
	RequestedMode uint32
	FinalMode     uint32
	Privileged    bool
	Ordinal       int
}

// UmaskStats reports registered processes, directories, restricted
// directories and creation outcomes.
type UmaskStats struct {
	Processes   int
	Directories int
	Restricted  int
	Created     int
	Rejected    int
}

// processRecord stores the current creation mask of one process and the
// parent it was derived from. The mask is a value copy taken at Derive time,
// so parent and child records never alias.
type processRecord struct {
	mask   uint32
	parent string
}

// dirRecord stores the optional default access-control mask and the
// restricted marker of one directory.
type dirRecord struct {
	acl        uint32
	hasACL     bool
	restricted bool
}

// snapshotProcess is the serializable form of a process record.
type snapshotProcess struct {
	ID     string `json:"id"`
	Mask   uint32 `json:"mask"`
	Parent string `json:"parent"`
}

// snapshotDir is the serializable form of a directory record.
type snapshotDir struct {
	ID         string `json:"id"`
	ACL        uint32 `json:"acl"`
	HasACL     bool   `json:"has_acl"`
	Restricted bool   `json:"restricted"`
}

// snapshotPayload is the full arbiter state exported by Snapshot.
type snapshotPayload struct {
	Format    string            `json:"format"`
	Version   int               `json:"version"`
	Config    MaskConfig        `json:"config"`
	Ordinal   int               `json:"ordinal"`
	Created   int               `json:"created"`
	Rejected  int               `json:"rejected"`
	Processes []snapshotProcess `json:"processes"`
	Dirs      []snapshotDir     `json:"dirs"`
}

// UmaskCreationArbiter owns process creation masks, their inheritance tree,
// per-directory default access masks and creation evaluation. Every exported
// method is safe for concurrent use; all evaluation and state mutation
// happens under the single mutex.
type UmaskCreationArbiter struct {
	cfg       MaskConfig
	mu        sync.Mutex
	processes map[string]*processRecord
	dirs      map[string]*dirRecord

	// ordinal is the sequence number assigned to the last successful
	// creation; it starts at zero and the first success receives 1.
	ordinal  int
	created  int
	rejected int
}

// NewUmaskCreationArbiter builds an empty arbiter with the given fixed mask
// and process bound.
func NewUmaskCreationArbiter(cfg MaskConfig) *UmaskCreationArbiter {
	return &UmaskCreationArbiter{
		cfg:       cfg,
		processes: make(map[string]*processRecord),
		dirs:      make(map[string]*dirRecord),
	}
}

// Config returns the configuration the arbiter was built with. Restoring a
// snapshot also restores the fixed mask and budget recorded in it.
func (a *UmaskCreationArbiter) Config() MaskConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// blankID reports whether an identifier is empty or whitespace only.
func blankID(id string) bool {
	return strings.TrimSpace(id) == ""
}

// validMode reports whether mode contains permission bits only.
func validMode(mode uint32) bool {
	return mode&^permBits == 0
}

// CreateRoot registers a root process with its initial creation mask.
func (a *UmaskCreationArbiter) CreateRoot(processID string, mask uint32) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if blankID(processID) {
		return ErrInvalidRequest
	}
	if !validMode(mask) {
		return ErrInvalidMode
	}
	if _, exists := a.processes[processID]; exists {
		return ErrProcessExists
	}
	if a.cfg.MaxProcesses > 0 && len(a.processes) >= a.cfg.MaxProcesses {
		return ErrProcessBudget
	}

	a.processes[processID] = &processRecord{mask: mask}
	return nil
}

// CreateDir registers a directory that can carry a default access mask and a
// restricted marker.
func (a *UmaskCreationArbiter) CreateDir(dirID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if blankID(dirID) {
		return ErrInvalidRequest
	}
	if _, exists := a.dirs[dirID]; exists {
		return ErrDirExists
	}

	a.dirs[dirID] = &dirRecord{}
	return nil
}

// SetMask replaces the creation mask of one process only.
func (a *UmaskCreationArbiter) SetMask(processID string, mask uint32) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !validMode(mask) {
		return ErrInvalidMode
	}
	process, ok := a.processes[processID]
	if !ok {
		return ErrProcessNotFound
	}

	process.mask = mask
	return nil
}

// MaskOf returns the current creation mask of one process.
func (a *UmaskCreationArbiter) MaskOf(processID string) (uint32, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	process, ok := a.processes[processID]
	if !ok {
		return 0, false
	}
	return process.mask, true
}

// Derive creates a child process that inherits a value snapshot of the
// parent's current mask. Later mask changes on either side never propagate.
func (a *UmaskCreationArbiter) Derive(parentID, childID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if blankID(childID) {
		return ErrInvalidRequest
	}
	if _, exists := a.processes[childID]; exists {
		return ErrProcessExists
	}
	parent, ok := a.processes[parentID]
	if !ok {
		return ErrProcessNotFound
	}
	if a.cfg.MaxProcesses > 0 && len(a.processes) >= a.cfg.MaxProcesses {
		return ErrProcessBudget
	}

	a.processes[childID] = &processRecord{
		mask:   parent.mask,
		parent: parentID,
	}
	return nil
}

// ResetPrivileged forces the registered fixed mask onto one process and
// returns the mask now in effect. Other processes are untouched.
func (a *UmaskCreationArbiter) ResetPrivileged(processID string) (uint32, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	process, ok := a.processes[processID]
	if !ok {
		return 0, ErrProcessNotFound
	}

	process.mask = a.cfg.PrivilegedMask
	return a.cfg.PrivilegedMask, nil
}

// SetDefaultACL records the default access mask of one directory. A repeated
// registration overwrites the previous mask.
func (a *UmaskCreationArbiter) SetDefaultACL(dirID string, mask uint32) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !validMode(mask) {
		return ErrInvalidMode
	}
	dir, ok := a.dirs[dirID]
	if !ok {
		return ErrDirNotFound
	}

	dir.acl = mask
	dir.hasACL = true
	return nil
}

// DefaultACL returns the default access mask recorded for one directory.
func (a *UmaskCreationArbiter) DefaultACL(dirID string) (uint32, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	dir, ok := a.dirs[dirID]
	if !ok || !dir.hasACL {
		return 0, false
	}
	return dir.acl, true
}

// MarkRestricted marks one directory as restricted for group or other write
// bits. The marker only affects creations performed after the call.
func (a *UmaskCreationArbiter) MarkRestricted(dirID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	dir, ok := a.dirs[dirID]
	if !ok {
		return ErrDirNotFound
	}

	dir.restricted = true
	return nil
}

// Create evaluates one creation request against the process mask (or the
// privileged fixed mask) and the directory default access mask. Evaluation
// and the ACL read happen in one critical section; every step only clears
// permission bits.
func (a *UmaskCreationArbiter) Create(req CreateRequest) (CreatedFile, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if blankID(req.ProcessID) || blankID(req.DirID) || blankID(req.Name) {
		return CreatedFile{}, ErrInvalidRequest
	}
	process, ok := a.processes[req.ProcessID]
	if !ok {
		return CreatedFile{}, ErrProcessNotFound
	}
	dir, ok := a.dirs[req.DirID]
	if !ok {
		return CreatedFile{}, ErrDirNotFound
	}
	if !validMode(req.Mode) {
		return CreatedFile{}, ErrInvalidMode
	}

	// Step one: clear the bits carried by the creation mask. On the
	// privileged path the registered fixed mask replaces the process mask
	// entirely, so the process's own mask is ignored.
	creationMask := process.mask
	if req.Privileged {
		creationMask = a.cfg.PrivilegedMask
	}
	afterCreationMask := req.Mode &^ creationMask

	// Step two: intersect with the directory default access mask when one is
	// registered. With no default ACL the first-step result stands alone.
	finalMode := afterCreationMask
	if dir.hasACL {
		finalMode = afterCreationMask & dir.acl
	}

	// Both operations are bit-clearing, so finalMode is always a subset of
	// the requested mode. An empty result is a rejection counted after
	// evaluation.
	if finalMode == 0 {
		a.rejected++
		return CreatedFile{}, ErrEmptyMode
	}

	// The restricted-write policy is applied to the evaluated mode, never to
	// the raw request, so bits already removed by either evaluation step do
	// not trigger the rejection.
	if dir.restricted && finalMode&(groupWriteBit|otherWriteBit) != 0 {
		a.rejected++
		return CreatedFile{}, ErrRestrictedWrite
	}

	a.ordinal++
	a.created++

	return CreatedFile{
		ProcessID:     req.ProcessID,
		DirID:         req.DirID,
		Name:          req.Name,
		RequestedMode: req.Mode,
		FinalMode:     finalMode,
		Privileged:    req.Privileged,
		Ordinal:       a.ordinal,
	}, nil
}

// Stats reports the current arbiter occupancy and counters.
func (a *UmaskCreationArbiter) Stats() UmaskStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	restricted := 0
	for _, dir := range a.dirs {
		if dir.restricted {
			restricted++
		}
	}

	return UmaskStats{
		Processes:   len(a.processes),
		Directories: len(a.dirs),
		Restricted:  restricted,
		Created:     a.created,
		Rejected:    a.rejected,
	}
}

// Snapshot exports all masks, inheritance records, directory defaults,
// restricted markers, the fixed mask and counters as a self-contained JSON
// payload.
func (a *UmaskCreationArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	payload := snapshotPayload{
		Format:    snapshotFormat,
		Version:   snapshotVersion,
		Config:    a.cfg,
		Ordinal:   a.ordinal,
		Created:   a.created,
		Rejected:  a.rejected,
		Processes: make([]snapshotProcess, 0, len(a.processes)),
		Dirs:      make([]snapshotDir, 0, len(a.dirs)),
	}

	for id, process := range a.processes {
		payload.Processes = append(payload.Processes, snapshotProcess{
			ID:     id,
			Mask:   process.mask,
			Parent: process.parent,
		})
	}
	for id, dir := range a.dirs {
		payload.Dirs = append(payload.Dirs, snapshotDir{
			ID:         id,
			ACL:        dir.acl,
			HasACL:     dir.hasACL,
			Restricted: dir.restricted,
		})
	}

	sort.Slice(payload.Processes, func(i, j int) bool {
		return payload.Processes[i].ID < payload.Processes[j].ID
	})
	sort.Slice(payload.Dirs, func(i, j int) bool {
		return payload.Dirs[i].ID < payload.Dirs[j].ID
	})

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole arbiter state from a snapshot. The payload is
// fully decoded and validated before any live state is touched, so an empty
// or unrecognizable payload returns ErrBadSnapshot and leaves the current
// contents unchanged.
func (a *UmaskCreationArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if payload.Ordinal < 0 || payload.Created < 0 || payload.Rejected < 0 {
		return ErrBadSnapshot
	}

	processes := make(map[string]*processRecord, len(payload.Processes))
	for _, entry := range payload.Processes {
		if blankID(entry.ID) || !validMode(entry.Mask) {
			return ErrBadSnapshot
		}
		if _, duplicate := processes[entry.ID]; duplicate {
			return ErrBadSnapshot
		}
		processes[entry.ID] = &processRecord{mask: entry.Mask, parent: entry.Parent}
	}
	for _, process := range processes {
		if process.parent != "" {
			if _, ok := processes[process.parent]; !ok {
				return ErrBadSnapshot
			}
		}
	}

	dirs := make(map[string]*dirRecord, len(payload.Dirs))
	for _, entry := range payload.Dirs {
		if blankID(entry.ID) {
			return ErrBadSnapshot
		}
		if entry.HasACL && !validMode(entry.ACL) {
			return ErrBadSnapshot
		}
		if _, duplicate := dirs[entry.ID]; duplicate {
			return ErrBadSnapshot
		}
		dirs[entry.ID] = &dirRecord{
			acl:        entry.ACL,
			hasACL:     entry.HasACL,
			restricted: entry.Restricted,
		}
	}

	a.mu.Lock()
	a.cfg = payload.Config
	a.processes = processes
	a.dirs = dirs
	a.ordinal = payload.Ordinal
	a.created = payload.Created
	a.rejected = payload.Rejected
	a.mu.Unlock()

	return nil
}
