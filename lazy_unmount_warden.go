package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while mounting, detaching and releasing mount objects.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrMountExists     = errors.New("mount already exists")
	ErrMountNotFound   = errors.New("mount not found")
	ErrParentDenied    = errors.New("parent directory not writable")
	ErrMountLocked     = errors.New("mount is locked")
	ErrRecordBudget    = errors.New("detach record budget exhausted")
	ErrRefBudget       = errors.New("object reference budget exhausted")
	ErrHandleExists    = errors.New("handle already exists")
	ErrHandleNotFound  = errors.New("handle not found")
	ErrWorkdirExists   = errors.New("workdir already exists")
	ErrWorkdirNotFound = errors.New("workdir not found")
	ErrBadSnapshot     = errors.New("malformed unmount snapshot")
)

// LazyConfig carries the bound on detach records per namespace and the bound
// on references kept per object. Non-positive values mean no bound.
type LazyConfig struct {
	MaxDetachRecords int
	MaxRefsPerObject int
}

// MountInfo describes one visible mount point.
type MountInfo struct {
	Path       string
	DeviceID   string
	Generation int
	ObjectID   string
	Locked     bool
}

// ObjectInfo describes one underlying mount object and its references.
type ObjectInfo struct {
	ObjectID       string
	DeviceID       string
	Refs           int
	Detached       bool
	PendingRelease bool
	Reclaimed      bool
	Size           int
}

// UnmountRecord is the first result returned for one lazy unmount request.
type UnmountRecord struct {
	RecordID   int
	Path       string
	ObjectID   string
	Generation int
	Detached   bool
	Reclaimed  bool
}

// LazyStats reports the current namespace occupancy.
type LazyStats struct {
	Mounts    int
	Objects   int
	Detached  int
	Pending   int
	Reclaimed int
	Records   int
	Handles   int
	Workdirs  int
}

// LazyUnmountWarden owns visible mounts, detached objects, references and
// detach records for one namespace.
type LazyUnmountWarden struct {
	cfg LazyConfig
	mu  sync.Mutex
}

// NewLazyUnmountWarden builds an empty namespace with the given bounds.
func NewLazyUnmountWarden(cfg LazyConfig) *LazyUnmountWarden {
	return &LazyUnmountWarden{cfg: cfg}
}

// Config returns the bounds the namespace was built with.
func (w *LazyUnmountWarden) Config() LazyConfig {
	return w.cfg
}

// Mount makes a new visible mount at path with a fresh object identity.
func (w *LazyUnmountWarden) Mount(path, deviceID string) (MountInfo, error) {
	return MountInfo{}, errNotImplemented
}

// MountAt returns the visible mount at path.
func (w *LazyUnmountWarden) MountAt(path string) (MountInfo, bool) {
	return MountInfo{}, false
}

// SetParentWritable records whether the parent directory of path accepts
// writes from the caller.
func (w *LazyUnmountWarden) SetParentWritable(path string, writable bool) error {
	return errNotImplemented
}

// Lock marks the visible mount at path as locked against lazy unmount.
func (w *LazyUnmountWarden) Lock(path string) error {
	return errNotImplemented
}

// Unlock clears the locked marker of the visible mount at path.
func (w *LazyUnmountWarden) Unlock(path string) error {
	return errNotImplemented
}

// LazyUnmount detaches the visible mount at path while keeping its underlying
// object alive for existing references.
func (w *LazyUnmountWarden) LazyUnmount(path string) (UnmountRecord, error) {
	return UnmountRecord{}, errNotImplemented
}

// Open creates a handle bound to the object of the visible mount at path.
func (w *LazyUnmountWarden) Open(path, handleID string) (ObjectInfo, error) {
	return ObjectInfo{}, errNotImplemented
}

// Write appends bytes to the object behind one handle and returns the new
// size.
func (w *LazyUnmountWarden) Write(handleID string, bytes int) (int, error) {
	return 0, errNotImplemented
}

// Close releases one handle.
func (w *LazyUnmountWarden) Close(handleID string) error {
	return errNotImplemented
}

// EnterDir makes the object of the visible mount at path the working
// directory of one process.
func (w *LazyUnmountWarden) EnterDir(path, processID string) error {
	return errNotImplemented
}

// LeaveDir releases the working directory reference of one process.
func (w *LazyUnmountWarden) LeaveDir(processID string) error {
	return errNotImplemented
}

// ObjectInfo returns the state of one underlying object.
func (w *LazyUnmountWarden) ObjectInfo(objectID string) (ObjectInfo, bool) {
	return ObjectInfo{}, false
}

// Records returns detach records in creation order.
func (w *LazyUnmountWarden) Records() []UnmountRecord {
	return nil
}

// Sweep reclaims every detached object whose references reached zero and
// returns how many objects were reclaimed.
func (w *LazyUnmountWarden) Sweep() int {
	return 0
}

// Stats reports visible mounts, objects, records and references.
func (w *LazyUnmountWarden) Stats() LazyStats {
	return LazyStats{}
}

// Snapshot exports mounts, objects, handles, workdirs and detach records.
func (w *LazyUnmountWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole namespace state from a snapshot.
func (w *LazyUnmountWarden) Restore(data []byte) error {
	return errNotImplemented
}
