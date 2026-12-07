package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg WardenConfig
	mu  sync.Mutex
}

// NewNoNewPrivsWarden builds an empty warden with the given process bound.
func NewNoNewPrivsWarden(cfg WardenConfig) *NoNewPrivsWarden {
	return &NoNewPrivsWarden{cfg: cfg}
}

// Config returns the configuration the warden was built with.
func (w *NoNewPrivsWarden) Config() WardenConfig {
	return w.cfg
}

// CreateRoot registers a root process with its initial image and an unset
// flag.
func (w *NoNewPrivsWarden) CreateRoot(processID, image string) (ProcessState, error) {
	return ProcessState{}, errNotImplemented
}

// Spawn registers a child process that inherits the parent flag snapshot and
// image.
func (w *NoNewPrivsWarden) Spawn(parentID, childID string) (ProcessState, error) {
	return ProcessState{}, errNotImplemented
}

// Process returns the state of one process.
func (w *NoNewPrivsWarden) Process(processID string) (ProcessState, bool) {
	return ProcessState{}, false
}

// SetNoNewPrivs moves the flag from unset to set and returns the new state.
func (w *NoNewPrivsWarden) SetNoNewPrivs(processID string) (ProcessState, error) {
	return ProcessState{}, errNotImplemented
}

// ClearNoNewPrivs always fails because the flag is irreversible.
func (w *NoNewPrivsWarden) ClearNoNewPrivs(processID string) error {
	return errNotImplemented
}

// RegisterFile records the privilege markers of one executable.
func (w *NoNewPrivsWarden) RegisterFile(profile FileProfile) error {
	return errNotImplemented
}

// File returns the registered profile of one executable.
func (w *NoNewPrivsWarden) File(path string) (FileProfile, bool) {
	return FileProfile{}, false
}

// Exec adjudicates one exec request and replaces the process image when
// allowed.
func (w *NoNewPrivsWarden) Exec(req ExecRequest) (ExecDecision, error) {
	return ExecDecision{}, errNotImplemented
}

// ExecScript adjudicates interpreter execution with the script as its input.
func (w *NoNewPrivsWarden) ExecScript(processID, interpreterPath, scriptPath string) (ExecDecision, error) {
	return ExecDecision{}, errNotImplemented
}

// Stats reports process and file counters.
func (w *NoNewPrivsWarden) Stats() WardenStats {
	return WardenStats{}
}

// Snapshot exports processes, flags, images, file profiles and counters.
func (w *NoNewPrivsWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole warden state from a snapshot.
func (w *NoNewPrivsWarden) Restore(data []byte) error {
	return errNotImplemented
}
