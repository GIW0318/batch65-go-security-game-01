package task

import (
	"errors"
	"sync"
)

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
	ErrMappingReadOnly      = errors.New("mapping is read-only")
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

	mu       sync.Mutex
	files    map[string]*fileEntry
	mappings map[string]*mappingEntry

	writes    int
	truncates int
	stale     int
}

type fileEntry struct {
	state FileState
	data  []byte
}

type mappingEntry struct {
	mapping Mapping
}

// NewMmapTruncateFence builds an empty fence with the supplied bounds.
func NewMmapTruncateFence(cfg MappingConfig) *MmapTruncateFence {
	return &MmapTruncateFence{
		cfg:      cfg,
		files:    make(map[string]*fileEntry),
		mappings: make(map[string]*mappingEntry),
	}
}

// Config returns the bounds the fence was built with.
func (f *MmapTruncateFence) Config() MappingConfig {
	return f.cfg
}

func (f *MmapTruncateFence) initLocked() {
	if f.files == nil {
		f.files = make(map[string]*fileEntry)
	}
	if f.mappings == nil {
		f.mappings = make(map[string]*mappingEntry)
	}
}

func (f *MmapTruncateFence) activeMappingsForFileLocked(file string) int {
	active := 0
	for _, entry := range f.mappings {
		if !entry.mapping.Closed && entry.mapping.File == file {
			active++
		}
	}
	return active
}

func (f *MmapTruncateFence) advanceWritableGenerationsLocked(file string, generation int) {
	for _, entry := range f.mappings {
		if !entry.mapping.Closed && entry.mapping.Writable && entry.mapping.File == file {
			entry.mapping.Generation = generation
		}
	}
}

// CreateFile registers one file with a zeroed body of the given length.
func (f *MmapTruncateFence) CreateFile(name string, length int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	if length < 0 {
		return ErrBadLength
	}
	if length > f.cfg.MaxFileLength {
		return ErrLengthLimit
	}
	if _, exists := f.files[name]; exists {
		return ErrFileExists
	}

	f.files[name] = &fileEntry{
		state: FileState{Name: name, Length: length, Generation: 1},
		data:  make([]byte, length),
	}
	return nil
}

// FileLength returns the current length of one file.
func (f *MmapTruncateFence) FileLength(name string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	file, ok := f.files[name]
	if !ok {
		return 0, ErrFileNotFound
	}
	return file.state.Length, nil
}

// FileGeneration returns the current length generation of one file.
func (f *MmapTruncateFence) FileGeneration(name string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	file, ok := f.files[name]
	if !ok {
		return 0, ErrFileNotFound
	}
	return file.state.Generation, nil
}

// MapFile maps one range of one file.
func (f *MmapTruncateFence) MapFile(id, file string, offset, length int, writable bool) (Mapping, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	if offset < 0 || length <= 0 {
		return Mapping{}, ErrBadLength
	}
	if _, exists := f.mappings[id]; exists {
		return Mapping{}, ErrMappingExists
	}

	target, ok := f.files[file]
	if !ok {
		return Mapping{}, ErrFileNotFound
	}
	if length > f.cfg.MaxMappingLength {
		return Mapping{}, ErrMappingLimit
	}
	if f.activeMappingsForFileLocked(file) >= f.cfg.MaxMappingsPerFile {
		return Mapping{}, ErrMappingLimit
	}
	if offset > target.state.Length || length > target.state.Length-offset {
		return Mapping{}, ErrMapBeyondEOF
	}

	entry := &mappingEntry{mapping: Mapping{
		ID:         id,
		File:       file,
		Offset:     offset,
		Length:     length,
		Writable:   writable,
		Generation: target.state.Generation,
		Closed:     false,
	}}
	f.mappings[id] = entry
	return entry.mapping, nil
}

// Write writes data through one mapping, extending the file when the write
// reaches past the mapped length.
func (f *MmapTruncateFence) Write(mappingID string, offset int, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	entry, ok := f.mappings[mappingID]
	if !ok {
		return ErrMappingNotFound
	}
	mapping := &entry.mapping
	if mapping.Closed {
		return ErrMappingClosed
	}

	file, ok := f.files[mapping.File]
	if !ok {
		return ErrFileNotFound
	}
	if mapping.Generation != file.state.Generation {
		f.stale++
		return ErrMappingStale
	}
	if !mapping.Writable {
		return ErrMappingReadOnly
	}
	if offset < 0 {
		return ErrBadLength
	}
	if len(data) > 0 && offset > int(^uint(0)>>1)-len(data) {
		return ErrBadLength
	}

	writeEnd := offset + len(data)
	if writeEnd > mapping.Length {
		if writeEnd > f.cfg.MaxMappingLength {
			return ErrWriteLimit
		}
		if mapping.Offset > int(^uint(0)>>1)-writeEnd {
			return ErrWriteLimit
		}

		absoluteEnd := mapping.Offset + writeEnd
		lengthChanged := absoluteEnd > file.state.Length
		if lengthChanged && absoluteEnd > f.cfg.MaxFileLength {
			return ErrWriteLimit
		}
		if lengthChanged && file.state.Generation+1 > f.cfg.MaxGeneration {
			return ErrGenerationLimit
		}

		if lengthChanged {
			file.data = append(file.data, make([]byte, absoluteEnd-file.state.Length)...)
			file.state.Length = absoluteEnd
			file.state.Generation++
			f.advanceWritableGenerationsLocked(mapping.File, file.state.Generation)
		}
		mapping.Length = writeEnd
	}

	start := mapping.Offset + offset
	copy(file.data[start:start+len(data)], data)
	f.writes++
	return nil
}

// Read returns a copy of bytes visible through one mapping.
func (f *MmapTruncateFence) Read(mappingID string, offset, length int) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	entry, ok := f.mappings[mappingID]
	if !ok {
		return nil, ErrMappingNotFound
	}
	mapping := &entry.mapping
	if mapping.Closed {
		return nil, ErrMappingClosed
	}

	file, ok := f.files[mapping.File]
	if !ok {
		return nil, ErrFileNotFound
	}
	if mapping.Generation != file.state.Generation {
		f.stale++
		return nil, ErrMappingStale
	}
	if offset < 0 || length < 0 || offset > mapping.Length || length > mapping.Length-offset {
		return nil, ErrReadBeyondMapping
	}

	start := mapping.Offset + offset
	end := start + length
	out := make([]byte, length)
	copy(out, file.data[start:end])
	return out, nil
}

// Truncate changes the length of one file while fencing writable mappings.
func (f *MmapTruncateFence) Truncate(file string, newLen int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	target, ok := f.files[file]
	if !ok {
		return ErrFileNotFound
	}
	if newLen < 0 {
		return ErrBadLength
	}
	if newLen > f.cfg.MaxFileLength {
		return ErrLengthLimit
	}
	if newLen == target.state.Length {
		return nil
	}

	for _, entry := range f.mappings {
		mapping := entry.mapping
		if mapping.Closed || !mapping.Writable || mapping.File != file {
			continue
		}
		if mapping.Offset+mapping.Length > newLen {
			return ErrTruncateBelowMapping
		}
	}
	if target.state.Generation+1 > f.cfg.MaxGeneration {
		return ErrGenerationLimit
	}

	if newLen < target.state.Length {
		target.data = target.data[:newLen]
	} else {
		target.data = append(target.data, make([]byte, newLen-target.state.Length)...)
	}
	target.state.Length = newLen
	target.state.Generation++
	f.advanceWritableGenerationsLocked(file, target.state.Generation)
	f.truncates++
	return nil
}

// Close unregisters one mapping. Closing the same mapping again is a no-op.
func (f *MmapTruncateFence) Close(mappingID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	entry, ok := f.mappings[mappingID]
	if !ok {
		return ErrMappingNotFound
	}
	if entry.mapping.Closed {
		return nil
	}
	entry.mapping.Closed = true
	return nil
}

// Mapping returns a copy of one mapping record.
func (f *MmapTruncateFence) Mapping(mappingID string) (Mapping, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	entry, ok := f.mappings[mappingID]
	if !ok {
		return Mapping{}, false
	}
	return entry.mapping, true
}

// Stats returns the current counters.
func (f *MmapTruncateFence) Stats() FenceStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	stats := FenceStats{
		Files:     len(f.files),
		Mappings:  len(f.mappings),
		Writes:    f.writes,
		Truncates: f.truncates,
		Stale:     f.stale,
	}
	for _, entry := range f.mappings {
		if entry.mapping.Closed {
			stats.Closed++
		} else {
			stats.Active++
		}
	}
	return stats
}
