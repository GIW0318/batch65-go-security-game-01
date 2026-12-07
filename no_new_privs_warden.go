package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Errors reported while inheriting the no-new-privs flag and adjudicating
// process image replacement.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrProcessExists     = errors.New("process already exists")
	ErrProcessNotFound   = errors.New("process not found")
	ErrProcessBudget     = errors.New("process budget exhausted")
	ErrImmutableFlag     = errors.New("no-new-privs flag cannot be cleared")
	ErrFileExists        = errors.New("file profile already exists")
	ErrFileNotRegistered = errors.New("file profile not registered")
	ErrExecDenied        = errors.New("exec denied by no-new-privs adjudication")
	ErrBadSnapshot       = errors.New("malformed no-new-privs snapshot")
)

// WardenConfig carries the bound on registered processes. A non-positive
// value means no bound.
type WardenConfig struct {
	MaxProcesses int
}

// FileProfile describes the privilege relevant markers of one executable.
type FileProfile struct {
	Path               string
	SetID              bool
	Capabilities       []string
	SecurityTransition bool
}

// ProcessState is the observable state of one process.
type ProcessState struct {
	ProcessID  string
	NoNewPrivs bool
	Image      string
	Parent     string
	Generation int
}

// ExecRequest asks to replace the image of one process.
type ExecRequest struct {
	ProcessID string
	Path      string
}

// ExecDecision reports the adjudication of one exec request.
type ExecDecision struct {
	Allowed    bool
	Reason     string
	Image      string
	NoNewPrivs bool
}

// WardenStats reports processes, flagged processes, exec outcomes and file
// profiles.
type WardenStats struct {
	Processes int
	Flagged   int
	Execs     int
	Denied    int
	Files     int
}

// NoNewPrivsWarden owns process flags, their inheritance tree, executable
// profiles and the exec adjudication table.
type NoNewPrivsWarden struct {
	cfg       WardenConfig
	mu        sync.Mutex
	processes map[string]ProcessState
	files     map[string]FileProfile
	execs     int
	denied    int
}

// NewNoNewPrivsWarden builds an empty warden with the given process bound.
func NewNoNewPrivsWarden(cfg WardenConfig) *NoNewPrivsWarden {
	return &NoNewPrivsWarden{
		cfg:       cfg,
		processes: make(map[string]ProcessState),
		files:     make(map[string]FileProfile),
	}
}

// Config returns the configuration the warden was built with.
func (w *NoNewPrivsWarden) Config() WardenConfig {
	return w.cfg
}

func blank(value string) bool {
	return strings.TrimSpace(value) == ""
}

// CreateRoot registers a root process with its initial image and an unset
// flag.
func (w *NoNewPrivsWarden) CreateRoot(processID, image string) (ProcessState, error) {
	if blank(processID) || blank(image) {
		return ProcessState{}, ErrInvalidRequest
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.processes[processID]; ok {
		return ProcessState{}, ErrProcessExists
	}
	if w.cfg.MaxProcesses > 0 && len(w.processes) >= w.cfg.MaxProcesses {
		return ProcessState{}, ErrProcessBudget
	}
	state := ProcessState{
		ProcessID:  processID,
		NoNewPrivs: false,
		Image:      image,
		Generation: 1,
	}
	w.processes[processID] = state
	return state, nil
}

// Spawn registers a child process that inherits the parent flag snapshot and
// image.
func (w *NoNewPrivsWarden) Spawn(parentID, childID string) (ProcessState, error) {
	if blank(childID) {
		return ProcessState{}, ErrInvalidRequest
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	parent, ok := w.processes[parentID]
	if !ok {
		return ProcessState{}, ErrProcessNotFound
	}
	if _, ok := w.processes[childID]; ok {
		return ProcessState{}, ErrProcessExists
	}
	if w.cfg.MaxProcesses > 0 && len(w.processes) >= w.cfg.MaxProcesses {
		return ProcessState{}, ErrProcessBudget
	}
	child := ProcessState{
		ProcessID:  childID,
		NoNewPrivs: parent.NoNewPrivs,
		Image:      parent.Image,
		Parent:     parentID,
		Generation: 1,
	}
	w.processes[childID] = child
	return child, nil
}

// Process returns the state of one process.
func (w *NoNewPrivsWarden) Process(processID string) (ProcessState, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.processes[processID]
	return state, ok
}

// SetNoNewPrivs moves the flag from unset to set and returns the new state.
func (w *NoNewPrivsWarden) SetNoNewPrivs(processID string) (ProcessState, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.processes[processID]
	if !ok {
		return ProcessState{}, ErrProcessNotFound
	}
	state.NoNewPrivs = true
	w.processes[processID] = state
	return state, nil
}

// ClearNoNewPrivs always fails because the flag is irreversible.
func (w *NoNewPrivsWarden) ClearNoNewPrivs(processID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.processes[processID]; !ok {
		return ErrProcessNotFound
	}
	return ErrImmutableFlag
}

// RegisterFile records the privilege markers of one executable.
func (w *NoNewPrivsWarden) RegisterFile(profile FileProfile) error {
	if blank(profile.Path) {
		return ErrInvalidRequest
	}
	for _, capability := range profile.Capabilities {
		if blank(capability) {
			return ErrInvalidRequest
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.files[profile.Path]; ok {
		return ErrFileExists
	}
	profile.Capabilities = append([]string(nil), profile.Capabilities...)
	w.files[profile.Path] = profile
	return nil
}

// File returns the registered profile of one executable.
func (w *NoNewPrivsWarden) File(path string) (FileProfile, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	profile, ok := w.files[path]
	if !ok {
		return FileProfile{}, false
	}
	profile.Capabilities = append([]string(nil), profile.Capabilities...)
	return profile, true
}

// grantsPrivilege reports whether the file profile would raise privileges for
// a process running under no-new-privs.
func grantsPrivilege(profile FileProfile) bool {
	return profile.SetID || len(profile.Capabilities) > 0 || profile.SecurityTransition
}

// adjudicateLocked decides one image replacement while the warden lock is
// held, so the decision and the image swap are atomic.
func (w *NoNewPrivsWarden) adjudicateLocked(processID, path string) (ExecDecision, error) {
	state, ok := w.processes[processID]
	if !ok {
		return ExecDecision{}, ErrProcessNotFound
	}
	if blank(path) {
		return ExecDecision{}, ErrInvalidRequest
	}
	profile, ok := w.files[path]
	if !ok {
		return ExecDecision{}, ErrFileNotRegistered
	}
	decision := ExecDecision{NoNewPrivs: state.NoNewPrivs}
	if state.NoNewPrivs && grantsPrivilege(profile) {
		decision.Allowed = false
		decision.Reason = "no-new-privs: target would raise privileges"
		decision.Image = state.Image
		w.execs++
		w.denied++
		return decision, ErrExecDenied
	}
	state.Image = path
	state.Generation++
	w.processes[processID] = state
	decision.Allowed = true
	decision.Image = state.Image
	w.execs++
	return decision, nil
}

// Exec adjudicates one exec request and replaces the process image when
// allowed.
func (w *NoNewPrivsWarden) Exec(req ExecRequest) (ExecDecision, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.adjudicateLocked(req.ProcessID, req.Path)
}

// ExecScript adjudicates interpreter execution with the script as its input.
func (w *NoNewPrivsWarden) ExecScript(processID, interpreterPath, scriptPath string) (ExecDecision, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.processes[processID]; !ok {
		return ExecDecision{}, ErrProcessNotFound
	}
	if blank(scriptPath) {
		return ExecDecision{}, ErrInvalidRequest
	}
	if _, ok := w.files[scriptPath]; !ok {
		return ExecDecision{}, ErrFileNotRegistered
	}
	return w.adjudicateLocked(processID, interpreterPath)
}

// Stats reports process and file counters.
func (w *NoNewPrivsWarden) Stats() WardenStats {
	w.mu.Lock()
	defer w.mu.Unlock()
	stats := WardenStats{
		Processes: len(w.processes),
		Execs:     w.execs,
		Denied:    w.denied,
		Files:     len(w.files),
	}
	for _, state := range w.processes {
		if state.NoNewPrivs {
			stats.Flagged++
		}
	}
	return stats
}

// snapshot is the serialized form of the whole warden state.
type snapshot struct {
	Version   int                     `json:"version"`
	Processes map[string]ProcessState `json:"processes"`
	Files     map[string]FileProfile  `json:"files"`
	Execs     int                     `json:"execs"`
	Denied    int                     `json:"denied"`
}

// Snapshot exports processes, flags, images, file profiles and counters.
func (w *NoNewPrivsWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	payload := snapshot{
		Version:   1,
		Processes: make(map[string]ProcessState, len(w.processes)),
		Files:     make(map[string]FileProfile, len(w.files)),
		Execs:     w.execs,
		Denied:    w.denied,
	}
	for id, state := range w.processes {
		payload.Processes[id] = state
	}
	for path, profile := range w.files {
		profile.Capabilities = append([]string(nil), profile.Capabilities...)
		payload.Files[path] = profile
	}
	return json.Marshal(payload)
}

// Restore replaces the whole warden state from a snapshot.
func (w *NoNewPrivsWarden) Restore(data []byte) error {
	var payload snapshot
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != 1 || payload.Processes == nil || payload.Files == nil || payload.Execs < 0 || payload.Denied < 0 {
		return ErrBadSnapshot
	}
	for id, state := range payload.Processes {
		if blank(id) || blank(state.ProcessID) || blank(state.Image) || state.Generation < 1 {
			return ErrBadSnapshot
		}
	}
	for path, profile := range payload.Files {
		if blank(path) || blank(profile.Path) {
			return ErrBadSnapshot
		}
		for _, capability := range profile.Capabilities {
			if blank(capability) {
				return ErrBadSnapshot
			}
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	processes := make(map[string]ProcessState, len(payload.Processes))
	for id, state := range payload.Processes {
		processes[id] = state
	}
	files := make(map[string]FileProfile, len(payload.Files))
	for path, profile := range payload.Files {
		profile.Capabilities = append([]string(nil), profile.Capabilities...)
		files[path] = profile
	}
	w.processes = processes
	w.files = files
	w.execs = payload.Execs
	w.denied = payload.Denied
	return nil
}
