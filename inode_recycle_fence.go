package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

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

type inodeRecord struct {
	Number     int
	Generation int
	Links      int
	OpenRefs   int
	State      string
	Content    string
}

// InodeRecycleFence owns inode records, the free number set and generation
// bookkeeping.
type InodeRecycleFence struct {
	cfg         InodeConfig
	mu          sync.Mutex
	nodes       map[int]*inodeRecord
	free        map[int]bool
	generations map[int]int
	retained    int
}

const snapshotMagic = "gsb-inode-recycle-fence-v1"

type snapshotGeneration struct {
	Number     int `json:"number"`
	Generation int `json:"generation"`
}

type inodeSnapshot struct {
	Magic       string               `json:"magic"`
	Nodes       []Inode              `json:"nodes"`
	FreeNumbers []int                `json:"free_numbers"`
	Generations []snapshotGeneration `json:"generations"`
	Retained    int                  `json:"retained"`
}

// NewInodeRecycleFence builds an empty fence with the given bounds.
func NewInodeRecycleFence(cfg InodeConfig) *InodeRecycleFence {
	return &InodeRecycleFence{
		cfg:         cfg,
		nodes:       make(map[int]*inodeRecord),
		free:        make(map[int]bool),
		generations: make(map[int]int),
	}
}

// Config returns the bounds the fence was built with.
func (f *InodeRecycleFence) Config() InodeConfig {
	return f.cfg
}

// Allocate creates one inode on the smallest reusable number.
func (f *InodeRecycleFence) Allocate(content string) (InodeHandle, error) {
	if !validContent(content) {
		return InodeHandle{}, ErrInvalidRequest
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	number, generation, ok := f.allocationCandidateLocked()
	if !ok {
		return InodeHandle{}, ErrNumberExhausted
	}

	f.nodes[number] = &inodeRecord{
		Number:     number,
		Generation: generation,
		Links:      1,
		State:      InodeActive,
		Content:    content,
	}
	f.generations[number] = generation
	delete(f.free, number)

	return InodeHandle{Number: number, Generation: generation}, nil
}

// Open adds one open reference to the inode named by the handle.
func (f *InodeRecycleFence) Open(handle InodeHandle) (Inode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.handleRecordLocked(handle)
	if err != nil {
		return Inode{}, err
	}
	if record.OpenRefs >= effectiveLimit(f.cfg.MaxOpenRefs) {
		return Inode{}, ErrOpenRefLimit
	}

	record.OpenRefs++
	return asInode(record), nil
}

// Close drops one open reference from the inode named by the handle.
func (f *InodeRecycleFence) Close(handle InodeHandle) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.handleRecordLocked(handle)
	if err != nil {
		return err
	}
	if record.OpenRefs == 0 {
		return ErrInvalidHandle
	}

	record.OpenRefs--
	return nil
}

// Read returns the content of the inode named by the handle.
func (f *InodeRecycleFence) Read(handle InodeHandle) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.handleRecordLocked(handle)
	if err != nil {
		return "", err
	}
	return record.Content, nil
}

// Write replaces the content of the inode named by the handle.
func (f *InodeRecycleFence) Write(handle InodeHandle, content string) error {
	if !validContent(content) {
		return ErrInvalidRequest
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.handleRecordLocked(handle)
	if err != nil {
		return err
	}
	record.Content = content
	return nil
}

// Link adds one hard link and returns the resulting link count.
func (f *InodeRecycleFence) Link(handle InodeHandle) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.handleRecordLocked(handle)
	if err != nil {
		return 0, err
	}
	if record.State == InodeOrphaned {
		record.Links = 1
		record.State = InodeActive
	} else {
		record.Links++
	}
	return record.Links, nil
}

// Unlink removes one hard link and returns the resulting link count.
func (f *InodeRecycleFence) Unlink(handle InodeHandle) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.handleRecordLocked(handle)
	if err != nil {
		return 0, err
	}
	if record.State != InodeActive || record.Links <= 0 {
		return 0, ErrInvalidState
	}

	record.Links--
	if record.Links == 0 {
		record.State = InodeOrphaned
	}
	return record.Links, nil
}

// Reclaim returns an orphaned inode number to the free set.
func (f *InodeRecycleFence) Reclaim(number int) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.nodes[number]
	if !ok {
		return false, ErrInodeNotFound
	}
	if record.State != InodeOrphaned {
		return false, ErrInvalidState
	}
	if record.OpenRefs != 0 {
		return false, ErrInodeInUse
	}

	record.State = InodeRecycled
	if effectiveLimit(f.cfg.MaxFreeNumbers) > len(f.free) {
		f.free[number] = true
	} else {
		f.retained++
	}
	return true, nil
}

// Lookup reports one inode record.
func (f *InodeRecycleFence) Lookup(number int) (Inode, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.nodes[number]
	if !ok {
		return Inode{}, false
	}
	return asInode(record), true
}

// FreeNumbers returns the reusable inode numbers in ascending order.
func (f *InodeRecycleFence) FreeNumbers() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return sortedFreeNumbers(f.free)
}

// Stats aggregates the fence.
func (f *InodeRecycleFence) Stats() InodeStats {
	f.mu.Lock()
	defer f.mu.Unlock()

	stats := InodeStats{Inodes: len(f.nodes), FreeNumbers: len(f.free), Retained: f.retained}
	for _, record := range f.nodes {
		stats.OpenRefs += record.OpenRefs
		switch record.State {
		case InodeActive:
			stats.Active++
		case InodeOrphaned:
			stats.Orphaned++
		case InodeRecycled:
			stats.Recycled++
		}
	}
	return stats
}

// Snapshot exports inode records, the free set and generation bookkeeping.
func (f *InodeRecycleFence) Snapshot() ([]byte, error) {
	f.mu.Lock()
	records := make([]Inode, 0, len(f.nodes))
	for _, number := range sortedNodeNumbers(f.nodes) {
		records = append(records, asInode(f.nodes[number]))
	}
	freeNumbers := sortedFreeNumbers(f.free)
	generations := make([]snapshotGeneration, 0, len(f.generations))
	for _, number := range sortedGenerationNumbers(f.generations) {
		generations = append(generations, snapshotGeneration{
			Number:     number,
			Generation: f.generations[number],
		})
	}
	payload := inodeSnapshot{
		Magic:       snapshotMagic,
		Nodes:       records,
		FreeNumbers: freeNumbers,
		Generations: generations,
		Retained:    f.retained,
	}
	f.mu.Unlock()

	return json.Marshal(payload)
}

// Restore replaces the whole fence state from a snapshot.
func (f *InodeRecycleFence) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload inodeSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic {
		return ErrBadSnapshot
	}

	nodes, free, generations, retained, err := f.validateSnapshot(payload)
	if err != nil {
		return ErrBadSnapshot
	}

	f.mu.Lock()
	f.nodes = nodes
	f.free = free
	f.generations = generations
	f.retained = retained
	f.mu.Unlock()
	return nil
}

func (f *InodeRecycleFence) allocationCandidateLocked() (int, int, bool) {
	maxGeneration := f.cfg.MaxGeneration
	if maxGeneration < 1 {
		return 0, 0, false
	}

	bestFree := 0
	for number := range f.free {
		record, ok := f.nodes[number]
		if !ok || record.State != InodeRecycled || record.Generation >= maxGeneration {
			continue
		}
		if bestFree == 0 || number < bestFree {
			bestFree = number
		}
	}

	bestFresh := 0
	if len(f.nodes) < f.cfg.MaxInodes {
		for number := 1; number > 0; number++ {
			if _, exists := f.nodes[number]; exists {
				continue
			}
			if f.generations[number] >= maxGeneration {
				continue
			}
			bestFresh = number
			break
		}
	}

	switch {
	case bestFree == 0 && bestFresh == 0:
		return 0, 0, false
	case bestFree == 0:
		return bestFresh, generationAfter(f.generations[bestFresh]), true
	case bestFresh == 0 || bestFree <= bestFresh:
		return bestFree, f.nodes[bestFree].Generation + 1, true
	default:
		return bestFresh, generationAfter(f.generations[bestFresh]), true
	}
}

func (f *InodeRecycleFence) handleRecordLocked(handle InodeHandle) (*inodeRecord, error) {
	if handle.Number <= 0 || handle.Generation <= 0 {
		return nil, ErrInvalidHandle
	}
	record, ok := f.nodes[handle.Number]
	if !ok {
		return nil, ErrInodeNotFound
	}
	if handle.Generation != record.Generation {
		return nil, ErrStaleHandle
	}
	if record.State == InodeRecycled {
		return nil, ErrInodeRecycled
	}
	return record, nil
}

func (f *InodeRecycleFence) validateSnapshot(payload inodeSnapshot) (map[int]*inodeRecord, map[int]bool, map[int]int, int, error) {
	if effectiveLimit(f.cfg.MaxFreeNumbers) > 0 && len(payload.FreeNumbers) > effectiveLimit(f.cfg.MaxFreeNumbers) {
		return nil, nil, nil, 0, ErrBadSnapshot
	}
	if effectiveLimit(f.cfg.MaxFreeNumbers) == 0 && len(payload.FreeNumbers) > 0 {
		return nil, nil, nil, 0, ErrBadSnapshot
	}
	if len(payload.Nodes) > effectiveLimit(f.cfg.MaxInodes) {
		return nil, nil, nil, 0, ErrBadSnapshot
	}
	if payload.Retained < 0 {
		return nil, nil, nil, 0, ErrBadSnapshot
	}

	generations := make(map[int]int, len(payload.Generations))
	for _, generation := range payload.Generations {
		if generation.Number <= 0 || generation.Generation <= 0 || generation.Generation > f.cfg.MaxGeneration {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		if _, exists := generations[generation.Number]; exists {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		generations[generation.Number] = generation.Generation
	}

	nodes := make(map[int]*inodeRecord, len(payload.Nodes))
	for _, inode := range payload.Nodes {
		if inode.Number <= 0 || inode.Generation <= 0 || inode.Generation > f.cfg.MaxGeneration {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		if _, exists := nodes[inode.Number]; exists {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		if !validContent(inode.Content) || inode.Links < 0 || inode.OpenRefs < 0 {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		if inode.OpenRefs > effectiveLimit(f.cfg.MaxOpenRefs) {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		switch inode.State {
		case InodeActive:
			if inode.Links < 1 {
				return nil, nil, nil, 0, ErrBadSnapshot
			}
		case InodeOrphaned:
			if inode.Links != 0 {
				return nil, nil, nil, 0, ErrBadSnapshot
			}
		case InodeRecycled:
			if inode.Links != 0 || inode.OpenRefs != 0 {
				return nil, nil, nil, 0, ErrBadSnapshot
			}
		default:
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		if generation, exists := generations[inode.Number]; !exists || generation != inode.Generation {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		nodes[inode.Number] = &inodeRecord{
			Number:     inode.Number,
			Generation: inode.Generation,
			Links:      inode.Links,
			OpenRefs:   inode.OpenRefs,
			State:      inode.State,
			Content:    inode.Content,
		}
	}

	free := make(map[int]bool, len(payload.FreeNumbers))
	for _, number := range payload.FreeNumbers {
		if number <= 0 {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		if free[number] {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		record, exists := nodes[number]
		if !exists || record.State != InodeRecycled || record.OpenRefs != 0 {
			return nil, nil, nil, 0, ErrBadSnapshot
		}
		free[number] = true
	}

	recycledNotFree := 0
	for number, record := range nodes {
		if record.State == InodeRecycled && !free[number] {
			recycledNotFree++
		}
	}
	if recycledNotFree != payload.Retained {
		return nil, nil, nil, 0, ErrBadSnapshot
	}

	return nodes, free, generations, payload.Retained, nil
}

func validContent(content string) bool {
	return strings.TrimSpace(content) != ""
}

func effectiveLimit(limit int) int {
	if limit < 0 {
		return 0
	}
	return limit
}

func generationAfter(generation int) int {
	if generation < 0 {
		return 1
	}
	return generation + 1
}

func asInode(record *inodeRecord) Inode {
	return Inode{
		Number:     record.Number,
		Generation: record.Generation,
		Links:      record.Links,
		OpenRefs:   record.OpenRefs,
		State:      record.State,
		Content:    record.Content,
	}
}

func sortedFreeNumbers(free map[int]bool) []int {
	numbers := make([]int, 0, len(free))
	for number := range free {
		numbers = append(numbers, number)
	}
	sortInts(numbers)
	return numbers
}

func sortedNodeNumbers(nodes map[int]*inodeRecord) []int {
	numbers := make([]int, 0, len(nodes))
	for number := range nodes {
		numbers = append(numbers, number)
	}
	sortInts(numbers)
	return numbers
}

func sortedGenerationNumbers(generations map[int]int) []int {
	numbers := make([]int, 0, len(generations))
	for number := range generations {
		numbers = append(numbers, number)
	}
	sortInts(numbers)
	return numbers
}

func sortInts(numbers []int) {
	for i := 1; i < len(numbers); i++ {
		value := numbers[i]
		j := i
		for j > 0 && numbers[j-1] > value {
			numbers[j] = numbers[j-1]
			j--
		}
		numbers[j] = value
	}
}
