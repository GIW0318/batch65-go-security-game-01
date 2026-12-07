package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Interrupt priority levels.
const (
	PrioritySuspend = 1
	PriorityEnd     = 2
)

// Errors reported while beginning, advancing, interrupting and resuming a
// dialogue session.
var (
	ErrInvalidLine        = errors.New("invalid dialogue line")
	ErrNoSession          = errors.New("no dialogue session")
	ErrSessionActive      = errors.New("dialogue session already active")
	ErrInvalidInterrupt   = errors.New("invalid interrupt")
	ErrDuplicateInterrupt = errors.New("duplicate interrupt id")
	ErrNotSuspended       = errors.New("dialogue is not suspended")
	ErrSuspendExpired     = errors.New("suspension expired")
	ErrFrameBackwards     = errors.New("frame moved backwards")
	ErrBadSnapshot        = errors.New("malformed dialogue snapshot")
)

// DialogueConfig carries the bounds applied to one session. Non-positive
// values mean the corresponding bound is not enforced.
type DialogueConfig struct {
	MaxSuspensions   int
	SuspendRetention int
}

// Line is one dialogue line.
type Line struct {
	Text          string
	Interruptible bool
}

// Event records one arbitration outcome.
type Event struct {
	Kind        string
	Frame       int
	LineIndex   int
	Cursor      int
	InterruptID string
}

// StepResult reports the session position and arbitration events after one
// frame.
type StepResult struct {
	Frame     int
	LineIndex int
	Cursor    int
	State     string
	Events    []Event
}

// DialogueStatus reports the session position and suspension bookkeeping.
type DialogueStatus struct {
	State        string
	LineIndex    int
	Cursor       int
	Suspensions  int
	SavedLine    int
	SavedCursor  int
	SuspendUntil int
}

// DialogueStats reports the arbiter counters.
type DialogueStats struct {
	Begun     int
	Steps     int
	Ended     int
	Suspended int
	Resumed   int
	Abandoned int
	Discarded int
}

// DialogueInterruptArbiter owns the dialogue session, the in line cursor and
// the pending interrupt registration.
type DialogueInterruptArbiter struct {
	cfg DialogueConfig
	mu  sync.Mutex
}

// NewDialogueInterruptArbiter builds an empty arbiter with the given bounds.
func NewDialogueInterruptArbiter(cfg DialogueConfig) *DialogueInterruptArbiter {
	return &DialogueInterruptArbiter{cfg: cfg}
}

// Config returns the bounds the arbiter was built with.
func (a *DialogueInterruptArbiter) Config() DialogueConfig {
	return a.cfg
}

// Frame reports the current arbiter frame.
func (a *DialogueInterruptArbiter) Frame() int {
	return 0
}

// SetFrame moves the arbiter clock forward.
func (a *DialogueInterruptArbiter) SetFrame(frame int) error {
	return errNotImplemented
}

// Begin starts a dialogue session over the given lines.
func (a *DialogueInterruptArbiter) Begin(lines []Line) error {
	return errNotImplemented
}

// Post registers one interrupt for the current frame.
func (a *DialogueInterruptArbiter) Post(id string, priority int) error {
	return errNotImplemented
}

// Step advances the cursor by one unit and arbitrates the pending interrupts.
func (a *DialogueInterruptArbiter) Step() (StepResult, error) {
	return StepResult{}, errNotImplemented
}

// Resume continues a suspended dialogue from the saved line and cursor.
func (a *DialogueInterruptArbiter) Resume() error {
	return errNotImplemented
}

// Status reports the current session.
func (a *DialogueInterruptArbiter) Status() DialogueStatus {
	return DialogueStatus{}
}

// Stats reports the arbiter counters.
func (a *DialogueInterruptArbiter) Stats() DialogueStats {
	return DialogueStats{}
}

// Snapshot exports the clock, session position, suspension state and seen
// interrupt ids.
func (a *DialogueInterruptArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *DialogueInterruptArbiter) Restore(data []byte) error {
	return errNotImplemented
}
