package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while creating files, mapping ranges, writing and
// truncating.
var (
	ErrBadLength            = errors.New("bad length")
	ErrFileExists           = errors.New("file already exists")
	ErrFileNotFound         = errors.New("file not found")
	ErrMappingExists        = errors.New("mapping already exists")
	ErrMappingNotFound      = errors.New("mapping not found")
	ErrMappingClosed        = errors.New("mapping closed")
	ErrMappingStale         = errors.New("mapping stale")
	ErrMapBeyondEOF         = errors.New("mapping beyond file length")
	ErrMappingLimit         = errors.New("mapping limit exceeded")
	ErrTruncateBelowMapping = errors.New("truncate below writable mapping")
	ErrWriteLimit           = errors.New("write limit exceeded")
	ErrLengthLimit          = errors.New("file length limit exceeded")
	ErrGenerationLimit      = errors.New("generation limit exceeded")
	ErrReadBeyondMapping    = errors.New("read beyond mapping length")
)

// MappingConfig carries the hard bounds applied to files and mappings.
type MappingConfig struct {
	MaxMappingsPerFile int
	MaxMappingLength   int
	MaxFileLength      int
	MaxGeneration      int
}

// FileState is one tracked file with a monotonic length generation.
type FileState struct {
	Name       string
	Length     int
	Generation int
}

// Mapping is one mapped range of one file.
type Mapping struct {
	ID         string
	File       string
	Offset     int
	Length     int
	Writable   bool
	Generation int
	Closed     bool
}

// FenceStats reports mapping and file counters.
type FenceStats struct {
	Files     int
	Mappings  int
	Active    int
	Closed    int
	Writes    int
	Truncates int
	Stale     int
}

// MmapTruncateFence tracks mapped ranges and file length generations, fences
// writes and truncations against each other and keeps the map records current.
type MmapTruncateFence struct {
	cfg MappingConfig
	mu  sync.Mutex
}

// NewMmapTruncateFence builds an empty fence with the supplied bounds.
func NewMmapTruncateFence(cfg MappingConfig) *MmapTruncateFence {
	return &MmapTruncateFence{cfg: cfg}
}

// Config returns the bounds the fence was built with.
func (f *MmapTruncateFence) Config() MappingConfig {
	return f.cfg
}

// CreateFile registers one file with a zeroed body of the given length.
func (f *MmapTruncateFence) CreateFile(name string, length int) error {
	return errNotImplemented
}

// FileLength returns the current length of one file.
func (f *MmapTruncateFence) FileLength(name string) (int, error) {
	return 0, errNotImplemented
}

// FileGeneration returns the current length generation of one file.
func (f *MmapTruncateFence) FileGeneration(name string) (int, error) {
	return 0, errNotImplemented
}

// MapFile maps one range of one file.
func (f *MmapTruncateFence) MapFile(id, file string, offset, length int, writable bool) (Mapping, error) {
	return Mapping{}, errNotImplemented
}

// Write writes data through one mapping, extending the file when the write
// reaches past the mapped length.
func (f *MmapTruncateFence) Write(mappingID string, offset int, data []byte) error {
	return errNotImplemented
}

// Read returns a copy of bytes visible through one mapping.
func (f *MmapTruncateFence) Read(mappingID string, offset, length int) ([]byte, error) {
	return nil, errNotImplemented
}

// Truncate changes the length of one file while fencing writable mappings.
func (f *MmapTruncateFence) Truncate(file string, newLen int) error {
	return errNotImplemented
}

// Close unregisters one mapping. Closing the same mapping again is a no-op.
func (f *MmapTruncateFence) Close(mappingID string) error {
	return errNotImplemented
}

// Mapping returns a copy of one mapping record.
func (f *MmapTruncateFence) Mapping(mappingID string) (Mapping, bool) {
	return Mapping{}, false
}

// Stats returns the current counters.
func (f *MmapTruncateFence) Stats() FenceStats {
	return FenceStats{}
}
