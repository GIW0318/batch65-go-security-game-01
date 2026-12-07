package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Errors reported by core dump admission and pipe filtering.
var (
	ErrInvalidConfig     = errors.New("invalid configuration")
	ErrInvalidRequest    = errors.New("invalid request")
	ErrProcessExists     = errors.New("process already registered")
	ErrProcessLimit      = errors.New("process limit reached")
	ErrUnknownProcess    = errors.New("unknown process")
	ErrUnknownTicket     = errors.New("unknown dump ticket")
	ErrInvalidSize       = errors.New("invalid dump size")
	ErrNotDumpable       = errors.New("process is not dumpable")
	ErrSuidDumpForbidden = errors.New("suid dump forbidden")
	ErrSuidReadOnly      = errors.New("suid dump allows read-only filter only")
	ErrCoreLimitZero     = errors.New("core limit is zero")
	ErrFilterExpansion   = errors.New("filter may not expand dump range")
	ErrFilterEmpty       = errors.New("filter selects no memory regions")
	ErrDumpTooLarge      = errors.New("dump exceeds per-dump limit")
	ErrProcessBudget     = errors.New("process dump budget exhausted")
	ErrGlobalBudget      = errors.New("global dump budget exhausted")
	ErrDumpInProgress    = errors.New("dump already in progress")
	ErrBadSnapshot       = errors.New("malformed dump snapshot")
)

// RejectReason is the stable reason attached to an admission decision.
type RejectReason string

// Stable admission reasons.
const (
	ReasonAllowed         RejectReason = "allowed"
	ReasonUnknownProcess  RejectReason = "unknown_process"
	ReasonDumpInProgress  RejectReason = "dump_in_progress"
	ReasonInvalidSize     RejectReason = "invalid_size"
	ReasonNotDumpable     RejectReason = "not_dumpable"
	ReasonSuidForbidden   RejectReason = "suid_dumpable_forbidden"
	ReasonSuidReadOnly    RejectReason = "suid_dumpable_read_only"
	ReasonCoreLimitZero   RejectReason = "core_limit_zero"
	ReasonFilterExpansion RejectReason = "filter_expansion"
	ReasonFilterEmpty     RejectReason = "filter_empty"
	ReasonDumpTooLarge    RejectReason = "dump_too_large"
	ReasonProcessBudget   RejectReason = "process_budget_exceeded"
	ReasonGlobalBudget    RejectReason = "global_budget_exceeded"
)

// DumpConfig holds the admission policy and the dump budgets.
type DumpConfig struct {
	SuidDumpable  int
	MaxDumpBytes  int64
	ProcessBudget int64
	GlobalBudget  int64
	MaxProcesses  int
}

// ProcessOptions describes one registered process.
type ProcessOptions struct {
	Name       string
	Suid       bool
	Dumpable   bool
	CoreLimit  int64
	FilterMask uint64
}

// DumpRequest is one core dump admission request.
type DumpRequest struct {
	PID        int
	Size       int64
	FilterMask uint64
	Writable   bool
}

// Ticket identifies one dump admitted to the pipe filter.
type Ticket struct {
	ID         int
	PID        int
	Size       int64
	FilterMask uint64
	Writable   bool
}

// Admission is the pure decision for one dump request.
type Admission struct {
	Allowed    bool
	Reason     RejectReason
	FilterMask uint64
	Size       int64
}

// ProcessState is a read-only view of one registered process.
type ProcessState struct {
	PID           int
	Name          string
	Suid          bool
	Dumpable      bool
	CoreLimit     int64
	FilterMask    uint64
	UsedBytes     int64
	ReservedBytes int64
	InProgress    bool
}

// DumpStats aggregates admission, completion and budget counters.
type DumpStats struct {
	Admitted      int
	Rejected      int
	Completed     int
	Aborted       int
	ReservedBytes int64
	ConsumedBytes int64
}

type processEntry struct {
	name          string
	suid          bool
	dumpable      bool
	coreLimit     int64
	filterMask    uint64
	usedBytes     int64
	reservedBytes int64
}

// CoredumpPipeFilter owns core dump admission, budgets and pipe tickets.
type CoredumpPipeFilter struct {
	mu             sync.Mutex
	cfg            DumpConfig
	suidDumpable   int
	nextTicket     int
	processes      map[int]*processEntry
	active         map[int]Ticket
	globalUsed     int64
	globalReserved int64
	stats          DumpStats
}

const snapshotVersion = 1

type snapshotProcess struct {
	PID           int    `json:"pid"`
	Name          string `json:"name"`
	Suid          bool   `json:"suid"`
	Dumpable      bool   `json:"dumpable"`
	CoreLimit     int64  `json:"core_limit"`
	FilterMask    uint64 `json:"filter_mask"`
	UsedBytes     int64  `json:"used_bytes"`
	ReservedBytes int64  `json:"reserved_bytes"`
}

type snapshotState struct {
	Version        int               `json:"version"`
	Config         DumpConfig        `json:"config"`
	SuidDumpable   int               `json:"suid_dumpable"`
	NextTicket     int               `json:"next_ticket"`
	GlobalUsed     int64             `json:"global_used"`
	GlobalReserved int64             `json:"global_reserved"`
	Stats          DumpStats         `json:"stats"`
	Processes      []snapshotProcess `json:"processes"`
}

// NewCoredumpPipeFilter validates cfg and returns an empty filter.
func NewCoredumpPipeFilter(cfg DumpConfig) (*CoredumpPipeFilter, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	return &CoredumpPipeFilter{
		cfg:          cfg,
		suidDumpable: cfg.SuidDumpable,
		nextTicket:   1,
		processes:    make(map[int]*processEntry),
		active:       make(map[int]Ticket),
	}, nil
}

// Config returns the admission policy and budgets.
func (f *CoredumpPipeFilter) Config() DumpConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg
}

// SetSuidDumpable replaces the suid dump policy.
func (f *CoredumpPipeFilter) SetSuidDumpable(mode int) error {
	if !validSuidDumpable(mode) {
		return ErrInvalidConfig
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.suidDumpable = mode
	return nil
}

// SuidDumpable returns the current suid dump policy.
func (f *CoredumpPipeFilter) SuidDumpable() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.suidDumpable
}

// RegisterProcess adds a process to the admission ledger.
func (f *CoredumpPipeFilter) RegisterProcess(pid int, opts ProcessOptions) error {
	if pid <= 0 || opts.Name == "" || opts.CoreLimit < 0 {
		return ErrInvalidRequest
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.processes[pid]; ok {
		return ErrProcessExists
	}
	if len(f.processes) >= f.cfg.MaxProcesses {
		return ErrProcessLimit
	}
	f.processes[pid] = &processEntry{
		name:       opts.Name,
		suid:       opts.Suid,
		dumpable:   opts.Dumpable,
		coreLimit:  opts.CoreLimit,
		filterMask: opts.FilterMask,
	}
	return nil
}

// SetProcessDumpable changes the dumpable flag of one process.
func (f *CoredumpPipeFilter) SetProcessDumpable(pid int, dumpable bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	process, ok := f.processes[pid]
	if !ok {
		return ErrUnknownProcess
	}
	process.dumpable = dumpable
	return nil
}

// SetCoreLimit changes RLIMIT_CORE of one process.
func (f *CoredumpPipeFilter) SetCoreLimit(pid int, bytes int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	process, ok := f.processes[pid]
	if !ok {
		return ErrUnknownProcess
	}
	if bytes < 0 {
		return ErrInvalidRequest
	}
	process.coreLimit = bytes
	return nil
}

// SetFilterMask replaces the coredump_filter bitmap of one process.
func (f *CoredumpPipeFilter) SetFilterMask(pid int, mask uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	process, ok := f.processes[pid]
	if !ok {
		return ErrUnknownProcess
	}
	process.filterMask = mask
	return nil
}

// FilterMask returns the coredump_filter bitmap of one process.
func (f *CoredumpPipeFilter) FilterMask(pid int) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	process, ok := f.processes[pid]
	if !ok {
		return 0, ErrUnknownProcess
	}
	return process.filterMask, nil
}

// ProcessState returns a snapshot of one process.
func (f *CoredumpPipeFilter) ProcessState(pid int) (ProcessState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	process, ok := f.processes[pid]
	if !ok {
		return ProcessState{}, ErrUnknownProcess
	}
	_, inProgress := f.active[pid]
	return ProcessState{
		PID:           pid,
		Name:          process.name,
		Suid:          process.suid,
		Dumpable:      process.dumpable,
		CoreLimit:     process.coreLimit,
		FilterMask:    process.filterMask,
		UsedBytes:     process.usedBytes,
		ReservedBytes: process.reservedBytes,
		InProgress:    inProgress,
	}, nil
}

// Admit judges one dump request without reserving budget.
func (f *CoredumpPipeFilter) Admit(req DumpRequest) (Admission, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.admitLocked(req)
}

// BeginDump admits one dump and reserves its budget atomically.
func (f *CoredumpPipeFilter) BeginDump(req DumpRequest) (Ticket, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	admission, err := f.admitLocked(req)
	if err != nil {
		f.stats.Rejected++
		return Ticket{}, err
	}

	ticket := Ticket{
		ID:         f.nextTicket,
		PID:        req.PID,
		Size:       admission.Size,
		FilterMask: admission.FilterMask,
		Writable:   req.Writable,
	}
	f.nextTicket++
	process := f.processes[req.PID]
	process.reservedBytes += ticket.Size
	f.globalReserved += ticket.Size
	f.active[req.PID] = ticket
	f.stats.Admitted++
	f.stats.ReservedBytes += ticket.Size
	return ticket, nil
}

// FinishDump commits or aborts one admitted dump.
func (f *CoredumpPipeFilter) FinishDump(ticketID int, success bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	var ticket Ticket
	found := false
	for _, active := range f.active {
		if active.ID == ticketID {
			ticket = active
			found = true
			break
		}
	}
	if !found {
		return ErrUnknownTicket
	}
	process := f.processes[ticket.PID]
	if process == nil {
		return ErrUnknownTicket
	}

	delete(f.active, ticket.PID)
	process.reservedBytes -= ticket.Size
	f.globalReserved -= ticket.Size
	f.stats.ReservedBytes -= ticket.Size
	if success {
		process.usedBytes += ticket.Size
		f.globalUsed += ticket.Size
		f.stats.Completed++
		f.stats.ConsumedBytes += ticket.Size
	} else {
		f.stats.Aborted++
	}
	return nil
}

// ActiveTicket returns the in-flight ticket of one process, if any.
func (f *CoredumpPipeFilter) ActiveTicket(pid int) (Ticket, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ticket, ok := f.active[pid]
	return ticket, ok
}

// Stats returns the current counters and budget totals.
func (f *CoredumpPipeFilter) Stats() DumpStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stats
}

// Snapshot exports a deterministic copy of the filter state.
func (f *CoredumpPipeFilter) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.active) != 0 {
		return nil, ErrDumpInProgress
	}

	processes := make([]snapshotProcess, 0, len(f.processes))
	for pid, process := range f.processes {
		processes = append(processes, snapshotProcess{
			PID:           pid,
			Name:          process.name,
			Suid:          process.suid,
			Dumpable:      process.dumpable,
			CoreLimit:     process.coreLimit,
			FilterMask:    process.filterMask,
			UsedBytes:     process.usedBytes,
			ReservedBytes: process.reservedBytes,
		})
	}
	sort.Slice(processes, func(i, j int) bool {
		return processes[i].PID < processes[j].PID
	})

	state := snapshotState{
		Version:        snapshotVersion,
		Config:         f.cfg,
		SuidDumpable:   f.suidDumpable,
		NextTicket:     f.nextTicket,
		GlobalUsed:     f.globalUsed,
		GlobalReserved: f.globalReserved,
		Stats:          f.stats,
		Processes:      processes,
	}
	data, err := json.Marshal(state)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the filter state from a snapshot.
func (f *CoredumpPipeFilter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(state); err != nil {
		return ErrBadSnapshot
	}

	processes := make(map[int]*processEntry, len(state.Processes))
	for _, process := range state.Processes {
		processes[process.PID] = &processEntry{
			name:          process.Name,
			suid:          process.Suid,
			dumpable:      process.Dumpable,
			coreLimit:     process.CoreLimit,
			filterMask:    process.FilterMask,
			usedBytes:     process.UsedBytes,
			reservedBytes: process.ReservedBytes,
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg = state.Config
	f.suidDumpable = state.SuidDumpable
	f.nextTicket = state.NextTicket
	f.processes = processes
	f.active = make(map[int]Ticket)
	f.globalUsed = state.GlobalUsed
	f.globalReserved = state.GlobalReserved
	f.stats = state.Stats
	return nil
}

func validateConfig(cfg DumpConfig) error {
	if !validSuidDumpable(cfg.SuidDumpable) ||
		cfg.MaxDumpBytes <= 0 ||
		cfg.ProcessBudget <= 0 ||
		cfg.GlobalBudget <= 0 ||
		cfg.MaxProcesses < 1 ||
		cfg.MaxProcesses > 64 {
		return ErrInvalidConfig
	}
	return nil
}

func validSuidDumpable(mode int) bool {
	return mode >= 0 && mode <= 2
}

func withinBudget(budget, used, reserved, amount int64) bool {
	if budget <= 0 || used < 0 || reserved < 0 || amount < 0 {
		return false
	}
	if used > budget {
		return false
	}
	remaining := budget - used
	if reserved > remaining {
		return false
	}
	return amount <= remaining-reserved
}

func denied(reason RejectReason, err error) (Admission, error) {
	return Admission{Allowed: false, Reason: reason}, err
}

func (f *CoredumpPipeFilter) admitLocked(req DumpRequest) (Admission, error) {
	process, ok := f.processes[req.PID]
	if !ok {
		return denied(ReasonUnknownProcess, ErrUnknownProcess)
	}
	if _, ok := f.active[req.PID]; ok {
		return denied(ReasonDumpInProgress, ErrDumpInProgress)
	}
	if req.Size <= 0 {
		return denied(ReasonInvalidSize, ErrInvalidSize)
	}
	if !process.dumpable {
		return denied(ReasonNotDumpable, ErrNotDumpable)
	}
	if process.suid {
		switch f.suidDumpable {
		case 0:
			return denied(ReasonSuidForbidden, ErrSuidDumpForbidden)
		case 1:
			if req.Writable {
				return denied(ReasonSuidReadOnly, ErrSuidReadOnly)
			}
		}
	}
	if process.coreLimit == 0 {
		return denied(ReasonCoreLimitZero, ErrCoreLimitZero)
	}
	if req.FilterMask&^process.filterMask != 0 {
		return denied(ReasonFilterExpansion, ErrFilterExpansion)
	}
	if req.FilterMask == 0 {
		return denied(ReasonFilterEmpty, ErrFilterEmpty)
	}

	actualSize := req.Size
	if actualSize > process.coreLimit {
		actualSize = process.coreLimit
	}
	if actualSize > f.cfg.MaxDumpBytes {
		return denied(ReasonDumpTooLarge, ErrDumpTooLarge)
	}
	if !withinBudget(f.cfg.ProcessBudget, process.usedBytes, process.reservedBytes, actualSize) {
		return denied(ReasonProcessBudget, ErrProcessBudget)
	}
	if !withinBudget(f.cfg.GlobalBudget, f.globalUsed, f.globalReserved, actualSize) {
		return denied(ReasonGlobalBudget, ErrGlobalBudget)
	}
	return Admission{
		Allowed:    true,
		Reason:     ReasonAllowed,
		FilterMask: req.FilterMask,
		Size:       actualSize,
	}, nil
}

func validateSnapshot(state snapshotState) error {
	if err := validateConfig(state.Config); err != nil {
		return err
	}
	if !validSuidDumpable(state.SuidDumpable) || state.NextTicket < 1 {
		return ErrBadSnapshot
	}
	if state.Processes == nil || len(state.Processes) > state.Config.MaxProcesses {
		return ErrBadSnapshot
	}
	if state.GlobalUsed < 0 || state.GlobalUsed > state.Config.GlobalBudget {
		return ErrBadSnapshot
	}
	if state.GlobalReserved < 0 ||
		state.GlobalReserved > state.Config.GlobalBudget-state.GlobalUsed {
		return ErrBadSnapshot
	}
	if state.Stats.Admitted < 0 ||
		state.Stats.Rejected < 0 ||
		state.Stats.Completed < 0 ||
		state.Stats.Aborted < 0 ||
		state.Stats.ReservedBytes < 0 ||
		state.Stats.ConsumedBytes < 0 ||
		state.Stats.ReservedBytes != state.GlobalReserved ||
		state.Stats.ConsumedBytes != state.GlobalUsed {
		return ErrBadSnapshot
	}

	seen := make(map[int]struct{}, len(state.Processes))
	lastPID := 0
	var processReservedTotal int64
	var processUsedTotal int64
	for _, process := range state.Processes {
		if process.PID <= 0 || process.PID <= lastPID || process.Name == "" || process.CoreLimit < 0 {
			return ErrBadSnapshot
		}
		if _, ok := seen[process.PID]; ok {
			return ErrBadSnapshot
		}
		seen[process.PID] = struct{}{}
		lastPID = process.PID
		if process.UsedBytes < 0 || process.UsedBytes > state.Config.ProcessBudget {
			return ErrBadSnapshot
		}
		if process.ReservedBytes < 0 ||
			!withinBudget(state.Config.ProcessBudget, process.UsedBytes, process.ReservedBytes, 0) {
			return ErrBadSnapshot
		}
		processReservedTotal += process.ReservedBytes
		processUsedTotal += process.UsedBytes
	}
	if processReservedTotal != state.GlobalReserved || processUsedTotal != state.GlobalUsed {
		return ErrBadSnapshot
	}
	return nil
}
