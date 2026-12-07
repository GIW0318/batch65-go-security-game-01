package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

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

	mounts      map[string]MountInfo
	generations map[string]int
	parents     map[string]bool
	objects     map[string]*ObjectInfo
	handles     map[string]string
	workdirs    map[string]string

	records       []UnmountRecord
	recordsByPath map[string]int
	nextObjectSeq int
}

const snapshotVersion = "lazy-unmount-warden/v1"

type snapshotHandle struct {
	HandleID string `json:"handleID"`
	ObjectID string `json:"objectID"`
}

type snapshotWorkdir struct {
	ProcessID string `json:"processID"`
	ObjectID  string `json:"objectID"`
}

type wardenSnapshot struct {
	Version       string            `json:"version"`
	Mounts        []MountInfo       `json:"mounts"`
	Objects       []ObjectInfo      `json:"objects"`
	Handles       []snapshotHandle  `json:"handles"`
	Workdirs      []snapshotWorkdir `json:"workdirs"`
	Records       []UnmountRecord   `json:"records"`
	Generations   map[string]int    `json:"generations"`
	Parents       map[string]bool   `json:"parents"`
	NextObjectSeq int               `json:"nextObjectSeq"`
}

// NewLazyUnmountWarden builds an empty namespace with the given bounds.
func NewLazyUnmountWarden(cfg LazyConfig) *LazyUnmountWarden {
	return &LazyUnmountWarden{
		cfg:           cfg,
		mounts:        make(map[string]MountInfo),
		generations:   make(map[string]int),
		parents:       make(map[string]bool),
		objects:       make(map[string]*ObjectInfo),
		handles:       make(map[string]string),
		workdirs:      make(map[string]string),
		recordsByPath: make(map[string]int),
		nextObjectSeq: 1,
	}
}

// Config returns the bounds the namespace was built with.
func (w *LazyUnmountWarden) Config() LazyConfig {
	return w.cfg
}

// Mount makes a new visible mount at path with a fresh object identity.
func (w *LazyUnmountWarden) Mount(path, deviceID string) (MountInfo, error) {
	if blank(path) || blank(deviceID) {
		return MountInfo{}, ErrInvalidRequest
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	if _, ok := w.mounts[path]; ok {
		return MountInfo{}, ErrMountExists
	}

	objectID := w.freshObjectID()
	generation := w.generations[path] + 1
	if generation < 1 {
		generation = 1
	}
	object := &ObjectInfo{ObjectID: objectID, DeviceID: deviceID}
	w.objects[objectID] = object
	mount := MountInfo{
		Path:       path,
		DeviceID:   deviceID,
		Generation: generation,
		ObjectID:   objectID,
	}
	w.mounts[path] = mount
	w.generations[path] = generation
	return mount, nil
}

// MountAt returns the visible mount at path.
func (w *LazyUnmountWarden) MountAt(path string) (MountInfo, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	mount, ok := w.mounts[path]
	return mount, ok
}

// SetParentWritable records whether the parent directory of path accepts
// writes from the caller.
func (w *LazyUnmountWarden) SetParentWritable(path string, writable bool) error {
	if blank(path) {
		return ErrInvalidRequest
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.parents[path] = writable
	return nil
}

// Lock marks the visible mount at path as locked against lazy unmount.
func (w *LazyUnmountWarden) Lock(path string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	mount, ok := w.mounts[path]
	if !ok {
		return ErrMountNotFound
	}
	mount.Locked = true
	w.mounts[path] = mount
	return nil
}

// Unlock clears the locked marker of the visible mount at path.
func (w *LazyUnmountWarden) Unlock(path string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	mount, ok := w.mounts[path]
	if !ok {
		return ErrMountNotFound
	}
	mount.Locked = false
	w.mounts[path] = mount
	return nil
}

// LazyUnmount detaches the visible mount at path while keeping its underlying
// object alive for existing references.
func (w *LazyUnmountWarden) LazyUnmount(path string) (UnmountRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	mount, visible := w.mounts[path]
	if !visible {
		if index, ok := w.recordsByPath[path]; ok {
			return w.records[index], nil
		}
		return UnmountRecord{}, ErrMountNotFound
	}
	if !w.parents[path] {
		return UnmountRecord{}, ErrParentDenied
	}
	if mount.Locked {
		return UnmountRecord{}, ErrMountLocked
	}
	if w.cfg.MaxDetachRecords > 0 && len(w.records) >= w.cfg.MaxDetachRecords {
		return UnmountRecord{}, ErrRecordBudget
	}

	record := UnmountRecord{
		RecordID:   len(w.records) + 1,
		Path:       path,
		ObjectID:   mount.ObjectID,
		Generation: mount.Generation,
		Detached:   true,
	}
	w.records = append(w.records, record)
	w.recordsByPath[path] = len(w.records) - 1
	delete(w.mounts, path)

	object := w.objects[mount.ObjectID]
	object.Detached = true
	if object.Refs == 0 {
		object.PendingRelease = true
	}
	return record, nil
}

// Open creates a handle bound to the object of the visible mount at path.
func (w *LazyUnmountWarden) Open(path, handleID string) (ObjectInfo, error) {
	if blank(path) || blank(handleID) {
		return ObjectInfo{}, ErrInvalidRequest
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	mount, ok := w.mounts[path]
	if !ok {
		return ObjectInfo{}, ErrMountNotFound
	}
	if _, ok := w.handles[handleID]; ok {
		return ObjectInfo{}, ErrHandleExists
	}
	object := w.objects[mount.ObjectID]
	if w.cfg.MaxRefsPerObject > 0 && object.Refs >= w.cfg.MaxRefsPerObject {
		return ObjectInfo{}, ErrRefBudget
	}
	w.handles[handleID] = object.ObjectID
	object.Refs++
	return *object, nil
}

// Write appends bytes to the object behind one handle and returns the new
// size.
func (w *LazyUnmountWarden) Write(handleID string, bytes int) (int, error) {
	if bytes < 0 {
		return 0, ErrInvalidRequest
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	objectID, ok := w.handles[handleID]
	if !ok {
		return 0, ErrHandleNotFound
	}
	object := w.objects[objectID]
	object.Size += bytes
	return object.Size, nil
}

// Close releases one handle.
func (w *LazyUnmountWarden) Close(handleID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	objectID, ok := w.handles[handleID]
	if !ok {
		return ErrHandleNotFound
	}
	delete(w.handles, handleID)
	w.release(objectID)
	return nil
}

// EnterDir makes the object of the visible mount at path the working
// directory of one process.
func (w *LazyUnmountWarden) EnterDir(path, processID string) error {
	if blank(processID) {
		return ErrInvalidRequest
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	mount, ok := w.mounts[path]
	if !ok {
		return ErrMountNotFound
	}
	if _, ok := w.workdirs[processID]; ok {
		return ErrWorkdirExists
	}
	object := w.objects[mount.ObjectID]
	if w.cfg.MaxRefsPerObject > 0 && object.Refs >= w.cfg.MaxRefsPerObject {
		return ErrRefBudget
	}
	w.workdirs[processID] = object.ObjectID
	object.Refs++
	return nil
}

// LeaveDir releases the working directory reference of one process.
func (w *LazyUnmountWarden) LeaveDir(processID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	objectID, ok := w.workdirs[processID]
	if !ok {
		return ErrWorkdirNotFound
	}
	delete(w.workdirs, processID)
	w.release(objectID)
	return nil
}

// ObjectInfo returns the state of one underlying object.
func (w *LazyUnmountWarden) ObjectInfo(objectID string) (ObjectInfo, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	object, ok := w.objects[objectID]
	if !ok {
		return ObjectInfo{}, false
	}
	return *object, true
}

// Records returns detach records in creation order.
func (w *LazyUnmountWarden) Records() []UnmountRecord {
	w.mu.Lock()
	defer w.mu.Unlock()
	records := make([]UnmountRecord, len(w.records))
	copy(records, w.records)
	return records
}

// Sweep reclaims every detached object whose references reached zero and
// returns how many objects were reclaimed.
func (w *LazyUnmountWarden) Sweep() int {
	w.mu.Lock()
	defer w.mu.Unlock()

	reclaimed := 0
	for objectID, object := range w.objects {
		if object.Detached && object.Refs == 0 && object.PendingRelease && !object.Reclaimed {
			object.PendingRelease = false
			object.Reclaimed = true
			reclaimed++
			for i := range w.records {
				if w.records[i].ObjectID == objectID {
					w.records[i].Reclaimed = true
				}
			}
		}
	}
	return reclaimed
}

// Stats reports visible mounts, objects, records and references.
func (w *LazyUnmountWarden) Stats() LazyStats {
	w.mu.Lock()
	defer w.mu.Unlock()

	stats := LazyStats{
		Mounts:   len(w.mounts),
		Objects:  len(w.objects),
		Records:  len(w.records),
		Handles:  len(w.handles),
		Workdirs: len(w.workdirs),
	}
	for _, object := range w.objects {
		if object.Detached && !object.Reclaimed {
			stats.Detached++
		}
		if object.PendingRelease && !object.Reclaimed {
			stats.Pending++
		}
		if object.Reclaimed {
			stats.Reclaimed++
		}
	}
	return stats
}

// Snapshot exports mounts, objects, handles, workdirs and detach records.
func (w *LazyUnmountWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	snapshot := wardenSnapshot{
		Version:       snapshotVersion,
		Mounts:        make([]MountInfo, 0, len(w.mounts)),
		Objects:       make([]ObjectInfo, 0, len(w.objects)),
		Handles:       make([]snapshotHandle, 0, len(w.handles)),
		Workdirs:      make([]snapshotWorkdir, 0, len(w.workdirs)),
		Records:       make([]UnmountRecord, len(w.records)),
		Generations:   make(map[string]int, len(w.generations)),
		Parents:       make(map[string]bool, len(w.parents)),
		NextObjectSeq: w.nextObjectSeq,
	}
	copy(snapshot.Records, w.records)
	for _, mount := range w.mounts {
		snapshot.Mounts = append(snapshot.Mounts, mount)
	}
	sort.Slice(snapshot.Mounts, func(i, j int) bool {
		if snapshot.Mounts[i].Path != snapshot.Mounts[j].Path {
			return snapshot.Mounts[i].Path < snapshot.Mounts[j].Path
		}
		return snapshot.Mounts[i].Generation < snapshot.Mounts[j].Generation
	})
	for _, object := range w.objects {
		snapshot.Objects = append(snapshot.Objects, *object)
	}
	sort.Slice(snapshot.Objects, func(i, j int) bool {
		return snapshot.Objects[i].ObjectID < snapshot.Objects[j].ObjectID
	})
	for handleID, objectID := range w.handles {
		snapshot.Handles = append(snapshot.Handles, snapshotHandle{HandleID: handleID, ObjectID: objectID})
	}
	sort.Slice(snapshot.Handles, func(i, j int) bool {
		return snapshot.Handles[i].HandleID < snapshot.Handles[j].HandleID
	})
	for processID, objectID := range w.workdirs {
		snapshot.Workdirs = append(snapshot.Workdirs, snapshotWorkdir{ProcessID: processID, ObjectID: objectID})
	}
	sort.Slice(snapshot.Workdirs, func(i, j int) bool {
		return snapshot.Workdirs[i].ProcessID < snapshot.Workdirs[j].ProcessID
	})
	for path, generation := range w.generations {
		snapshot.Generations[path] = generation
	}
	for path, writable := range w.parents {
		snapshot.Parents[path] = writable
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole namespace state from a snapshot.
func (w *LazyUnmountWarden) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snapshot wardenSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	restored, err := buildRestoredState(w.cfg, snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.mounts = restored.mounts
	w.generations = restored.generations
	w.parents = restored.parents
	w.objects = restored.objects
	w.handles = restored.handles
	w.workdirs = restored.workdirs
	w.records = restored.records
	w.recordsByPath = restored.recordsByPath
	w.nextObjectSeq = restored.nextObjectSeq
	return nil
}

func (w *LazyUnmountWarden) freshObjectID() string {
	for {
		objectID := fmt.Sprintf("object-%d", w.nextObjectSeq)
		w.nextObjectSeq++
		if _, exists := w.objects[objectID]; !exists {
			return objectID
		}
	}
}

func (w *LazyUnmountWarden) release(objectID string) {
	object := w.objects[objectID]
	if object.Refs > 0 {
		object.Refs--
	}
	if object.Refs == 0 && object.Detached && !object.Reclaimed {
		object.PendingRelease = true
	}
}

func buildRestoredState(cfg LazyConfig, snapshot wardenSnapshot) (*LazyUnmountWarden, error) {
	if snapshot.Version != snapshotVersion || snapshot.NextObjectSeq < 1 {
		return nil, ErrBadSnapshot
	}
	restored := NewLazyUnmountWarden(cfg)
	restored.nextObjectSeq = snapshot.NextObjectSeq

	for _, object := range snapshot.Objects {
		if blank(object.ObjectID) || blank(object.DeviceID) || object.Refs < 0 || object.Size < 0 {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.objects[object.ObjectID]; exists {
			return nil, ErrBadSnapshot
		}
		if object.Reclaimed {
			if object.Refs != 0 || object.PendingRelease || !object.Detached {
				return nil, ErrBadSnapshot
			}
		} else if object.PendingRelease {
			if object.Refs != 0 || !object.Detached {
				return nil, ErrBadSnapshot
			}
		}
		if !object.Detached && (object.PendingRelease || object.Reclaimed) {
			return nil, ErrBadSnapshot
		}
		copy := object
		restored.objects[copy.ObjectID] = &copy
	}

	mountObjects := make(map[string]bool)
	for _, mount := range snapshot.Mounts {
		if blank(mount.Path) || blank(mount.DeviceID) || mount.Generation < 1 || blank(mount.ObjectID) {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.mounts[mount.Path]; exists {
			return nil, ErrBadSnapshot
		}
		object, ok := restored.objects[mount.ObjectID]
		if !ok || object.DeviceID != mount.DeviceID || object.Detached || object.PendingRelease || object.Reclaimed {
			return nil, ErrBadSnapshot
		}
		if mountObjects[mount.ObjectID] {
			return nil, ErrBadSnapshot
		}
		mountObjects[mount.ObjectID] = true
		restored.mounts[mount.Path] = mount
	}

	referenceCounts := make(map[string]int)
	for _, handle := range snapshot.Handles {
		if blank(handle.HandleID) || blank(handle.ObjectID) {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.handles[handle.HandleID]; exists {
			return nil, ErrBadSnapshot
		}
		object, ok := restored.objects[handle.ObjectID]
		if !ok || object.Reclaimed {
			return nil, ErrBadSnapshot
		}
		restored.handles[handle.HandleID] = handle.ObjectID
		referenceCounts[handle.ObjectID]++
	}
	for _, workdir := range snapshot.Workdirs {
		if blank(workdir.ProcessID) || blank(workdir.ObjectID) {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.workdirs[workdir.ProcessID]; exists {
			return nil, ErrBadSnapshot
		}
		object, ok := restored.objects[workdir.ObjectID]
		if !ok || object.Reclaimed {
			return nil, ErrBadSnapshot
		}
		restored.workdirs[workdir.ProcessID] = workdir.ObjectID
		referenceCounts[workdir.ObjectID]++
	}
	for objectID, object := range restored.objects {
		if object.Refs != referenceCounts[objectID] {
			return nil, ErrBadSnapshot
		}
	}

	recordObjects := make(map[string]bool)
	pathGenerations := make(map[string]int)
	for i, record := range snapshot.Records {
		if record.RecordID != i+1 || blank(record.Path) || blank(record.ObjectID) ||
			record.Generation < 1 || !record.Detached {
			return nil, ErrBadSnapshot
		}
		object, ok := restored.objects[record.ObjectID]
		if !ok || !object.Detached || object.Reclaimed != record.Reclaimed {
			return nil, ErrBadSnapshot
		}
		if recordObjects[record.ObjectID] {
			return nil, ErrBadSnapshot
		}
		recordObjects[record.ObjectID] = true
		restored.records = append(restored.records, record)
		restored.recordsByPath[record.Path] = i
		if pathGenerations[record.Path] < record.Generation {
			pathGenerations[record.Path] = record.Generation
		}
	}

	generations := make(map[string]int)
	for path, generation := range snapshot.Generations {
		if blank(path) || generation < 0 {
			return nil, ErrBadSnapshot
		}
		generations[path] = generation
	}
	for path, mount := range restored.mounts {
		if generations[path] < mount.Generation {
			generations[path] = mount.Generation
		}
	}
	for path, generation := range pathGenerations {
		if generations[path] < generation {
			generations[path] = generation
		}
	}
	restored.generations = generations

	for path, writable := range snapshot.Parents {
		if blank(path) {
			return nil, ErrBadSnapshot
		}
		restored.parents[path] = writable
	}
	return restored, nil
}

func blank(value string) bool {
	return strings.TrimSpace(value) == ""
}
