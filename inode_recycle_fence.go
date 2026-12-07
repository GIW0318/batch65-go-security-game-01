package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors returned by the inode recycle fence.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrNumberExhausted = errors.New("inode number exhausted")
	ErrInodeNotFound   = errors.New("inode not found")
	ErrInodeRecycled   = errors.New("inode already recycled")
	ErrInodeInUse      = errors.New("inode still has open references")
	ErrInvalidState    = errors.New("invalid inode state")
	ErrOpenRefLimit    = errors.New("open reference limit reached")
	ErrStaleHandle     = errors.New("stale inode handle")
	ErrInvalidHandle   = errors.New("invalid inode handle")
	ErrBadSnapshot     = errors.New("malformed inode snapshot")
)

// Inode states.
const (
	InodeActive   = "active"
	InodeOrphaned = "orphaned"
	InodeRecycled = "recycled"
)

// InodeConfig carries the bounds of the recycle fence.
type InodeConfig struct {
	MaxFreeNumbers int
	MaxOpenRefs    int
	MaxInodes      int
	MaxGeneration  int
}

// InodeHandle identifies one inode generation.
type InodeHandle struct {
	Number     int
	Generation int
}

// Inode is one index node record.
type Inode struct {
	Number     int
	Generation int
	Links      int
	OpenRefs   int
	State      string
	Content    string
}

// InodeStats aggregates the whole fence.
type InodeStats struct {
	Inodes      int
	Active      int
	Orphaned    int
	Recycled    int
	FreeNumbers int
	OpenRefs    int
	Retained    int
}

// InodeRecycleFence owns inode records, the free number set and generation
// bookkeeping.
type InodeRecycleFence struct {
	cfg InodeConfig
	mu  sync.Mutex
}

// NewInodeRecycleFence builds an empty fence with the given bounds.
func NewInodeRecycleFence(cfg InodeConfig) *InodeRecycleFence {
	return &InodeRecycleFence{cfg: cfg}
}

// Config returns the bounds the fence was built with.
func (f *InodeRecycleFence) Config() InodeConfig {
	return f.cfg
}

// Allocate creates one inode on the smallest reusable number.
func (f *InodeRecycleFence) Allocate(content string) (InodeHandle, error) {
	return InodeHandle{}, errNotImplemented
}

// Open adds one open reference to the inode named by the handle.
func (f *InodeRecycleFence) Open(handle InodeHandle) (Inode, error) {
	return Inode{}, errNotImplemented
}

// Close drops one open reference from the inode named by the handle.
func (f *InodeRecycleFence) Close(handle InodeHandle) error {
	return errNotImplemented
}

// Read returns the content of the inode named by the handle.
func (f *InodeRecycleFence) Read(handle InodeHandle) (string, error) {
	return "", errNotImplemented
}

// Write replaces the content of the inode named by the handle.
func (f *InodeRecycleFence) Write(handle InodeHandle, content string) error {
	return errNotImplemented
}

// Link adds one hard link and returns the resulting link count.
func (f *InodeRecycleFence) Link(handle InodeHandle) (int, error) {
	return 0, errNotImplemented
}

// Unlink removes one hard link and returns the resulting link count.
func (f *InodeRecycleFence) Unlink(handle InodeHandle) (int, error) {
	return 0, errNotImplemented
}

// Reclaim returns an orphaned inode number to the free set.
func (f *InodeRecycleFence) Reclaim(number int) (bool, error) {
	return false, errNotImplemented
}

// Lookup reports one inode record.
func (f *InodeRecycleFence) Lookup(number int) (Inode, bool) {
	return Inode{}, false
}

// FreeNumbers returns the reusable inode numbers in ascending order.
func (f *InodeRecycleFence) FreeNumbers() []int {
	return nil
}

// Stats aggregates the fence.
func (f *InodeRecycleFence) Stats() InodeStats {
	return InodeStats{}
}

// Snapshot exports inode records, the free set and generation bookkeeping.
func (f *InodeRecycleFence) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole fence state from a snapshot.
func (f *InodeRecycleFence) Restore(data []byte) error {
	return errNotImplemented
}
