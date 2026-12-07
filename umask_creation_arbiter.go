package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// UmaskCreationArbiter owns process creation masks, their inheritance tree,
// per-directory default access masks and creation evaluation.
type UmaskCreationArbiter struct {
	cfg MaskConfig
	mu  sync.Mutex
}

// NewUmaskCreationArbiter builds an empty arbiter with the given fixed mask
// and process bound.
func NewUmaskCreationArbiter(cfg MaskConfig) *UmaskCreationArbiter {
	return &UmaskCreationArbiter{cfg: cfg}
}

// Config returns the configuration the arbiter was built with.
func (a *UmaskCreationArbiter) Config() MaskConfig {
	return a.cfg
}

// CreateRoot registers a root process with its initial creation mask.
func (a *UmaskCreationArbiter) CreateRoot(processID string, mask uint32) error {
	return errNotImplemented
}

// CreateDir registers a directory that can carry a default access mask and a
// restricted marker.
func (a *UmaskCreationArbiter) CreateDir(dirID string) error {
	return errNotImplemented
}

// SetMask replaces the creation mask of one process.
func (a *UmaskCreationArbiter) SetMask(processID string, mask uint32) error {
	return errNotImplemented
}

// MaskOf returns the current creation mask of one process.
func (a *UmaskCreationArbiter) MaskOf(processID string) (uint32, bool) {
	return 0, false
}

// Derive creates a child process that inherits a snapshot of the parent mask.
func (a *UmaskCreationArbiter) Derive(parentID, childID string) error {
	return errNotImplemented
}

// ResetPrivileged forces the registered fixed mask onto one process and
// returns the mask now in effect.
func (a *UmaskCreationArbiter) ResetPrivileged(processID string) (uint32, error) {
	return 0, errNotImplemented
}

// SetDefaultACL records the default access mask of one directory.
func (a *UmaskCreationArbiter) SetDefaultACL(dirID string, mask uint32) error {
	return errNotImplemented
}

// DefaultACL returns the default access mask recorded for one directory.
func (a *UmaskCreationArbiter) DefaultACL(dirID string) (uint32, bool) {
	return 0, false
}

// MarkRestricted marks one directory as restricted for group or other write
// bits.
func (a *UmaskCreationArbiter) MarkRestricted(dirID string) error {
	return errNotImplemented
}

// Create evaluates one creation request against the process mask and the
// directory default access mask.
func (a *UmaskCreationArbiter) Create(req CreateRequest) (CreatedFile, error) {
	return CreatedFile{}, errNotImplemented
}

// Stats reports the current arbiter occupancy and counters.
func (a *UmaskCreationArbiter) Stats() UmaskStats {
	return UmaskStats{}
}

// Snapshot exports all masks, inheritance records, directory defaults,
// restricted markers and counters.
func (a *UmaskCreationArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *UmaskCreationArbiter) Restore(data []byte) error {
	return errNotImplemented
}
