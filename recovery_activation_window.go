package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Recovery record status values.
const (
	RecoveryPending    = "pending"
	RecoveryReady      = "ready"
	RecoveryActive     = "active"
	RecoveryRevoked    = "revoked"
	RecoverySuperseded = "superseded"
	RecoveryDropped    = "dropped"
)

// Errors reported while registering, revoking and activating recovery
// credentials.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrStepRollback      = errors.New("step rollback")
	ErrCredentialExists  = errors.New("credential already registered")
	ErrPendingExists     = errors.New("pending credential exists")
	ErrCredentialUnknown = errors.New("credential unknown")
	ErrNotReady          = errors.New("cooldown not finished")
	ErrRevoked           = errors.New("credential revoked")
	ErrSuperseded        = errors.New("credential superseded")
	ErrAlreadyActive     = errors.New("credential already active")
	ErrDropped           = errors.New("credential dropped")
	ErrNoActive          = errors.New("no active credential")
	ErrBadSnapshot       = errors.New("malformed recovery window snapshot")
)

// RecoveryConfig carries the number of logical steps a new recovery
// credential must wait before it may be activated.
type RecoveryConfig struct {
	CooldownSteps int
}

// ActivationRecord is one registered recovery credential. ActivatedStep is -1
// until the credential has been activated.
type ActivationRecord struct {
	CredentialID   string
	RegisteredStep int
	ActivateAtStep int
	Revoked        bool
	ActivatedStep  int
	Superseded     bool
	Dropped        bool
}

// RecoveryStats reports registration and transition counters.
type RecoveryStats struct {
	Registered int
	Revoked    int
	Activated  int
	Superseded int
	Dropped    int
	Rejected   int
}

// RecoveryActivationWindow owns the recovery records of one account, the
// logical step and the single currently active credential.
type RecoveryActivationWindow struct {
	cfg RecoveryConfig
	mu  sync.Mutex
}

// NewRecoveryActivationWindow builds an empty window with the given cooldown.
func NewRecoveryActivationWindow(cfg RecoveryConfig) *RecoveryActivationWindow {
	return &RecoveryActivationWindow{cfg: cfg}
}

// Config returns the cooldown the window was built with.
func (w *RecoveryActivationWindow) Config() RecoveryConfig {
	return w.cfg
}

// SetStep moves the logical step forward. Backward moves are rejected.
func (w *RecoveryActivationWindow) SetStep(step int) error {
	return errNotImplemented
}

// Step returns the current logical step.
func (w *RecoveryActivationWindow) Step() int {
	return 0
}

// RegisterCredential starts the cooldown for a new recovery credential.
func (w *RecoveryActivationWindow) RegisterCredential(credentialID string) (ActivationRecord, error) {
	return ActivationRecord{}, errNotImplemented
}

// Revoke marks a not-yet-active credential as revoked.
func (w *RecoveryActivationWindow) Revoke(credentialID string) error {
	return errNotImplemented
}

// Activate switches the active credential once the cooldown has elapsed.
func (w *RecoveryActivationWindow) Activate(credentialID string) (ActivationRecord, error) {
	return ActivationRecord{}, errNotImplemented
}

// DropActive removes the current active credential without activating any
// pending record.
func (w *RecoveryActivationWindow) DropActive() error {
	return errNotImplemented
}

// ActiveCredential returns the currently active credential identifier.
func (w *RecoveryActivationWindow) ActiveCredential() (string, bool) {
	return "", false
}

// Record returns a copy of one activation record.
func (w *RecoveryActivationWindow) Record(credentialID string) (ActivationRecord, bool) {
	return ActivationRecord{}, false
}

// Status returns the current status of one credential at the current step.
func (w *RecoveryActivationWindow) Status(credentialID string) string {
	return ""
}

// Stats reports registration and transition counters.
func (w *RecoveryActivationWindow) Stats() RecoveryStats {
	return RecoveryStats{}
}

// Snapshot exports the step, records, active credential and counters.
func (w *RecoveryActivationWindow) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole window state from a snapshot.
func (w *RecoveryActivationWindow) Restore(data []byte) error {
	return errNotImplemented
}
