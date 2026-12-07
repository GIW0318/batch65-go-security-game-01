package task

import (
	"encoding/json"
	"errors"
	"sync"
)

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

// snapshotVersion marks payloads produced by this implementation so that
// Restore can reject unrecognized data.
const snapshotVersion = 1

// windowSnapshot is the on-disk representation of a window. The activation
// step is stored verbatim and must never be recomputed on restore.
type windowSnapshot struct {
	Version  int                `json:"version"`
	Config   RecoveryConfig     `json:"config"`
	Step     int                `json:"step"`
	ActiveID string             `json:"active_id"`
	Records  []ActivationRecord `json:"records"`
	Stats    RecoveryStats      `json:"stats"`
}

// RecoveryActivationWindow owns the recovery records of one account, the
// logical step and the single currently active credential. Every state
// transition happens under mu so that activating a new credential and
// superseding the old one is one atomic migration.
type RecoveryActivationWindow struct {
	mu       sync.Mutex
	cfg      RecoveryConfig
	step     int
	records  []ActivationRecord
	index    map[string]int
	activeID string
	stats    RecoveryStats
}

// NewRecoveryActivationWindow builds an empty window with the given cooldown.
func NewRecoveryActivationWindow(cfg RecoveryConfig) *RecoveryActivationWindow {
	return &RecoveryActivationWindow{
		cfg:   cfg,
		index: make(map[string]int),
	}
}

// Config returns the cooldown the window was built with.
func (w *RecoveryActivationWindow) Config() RecoveryConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cfg
}

// reject counts a rejected request and returns the given error. Callers must
// hold w.mu.
func (w *RecoveryActivationWindow) reject(err error) error {
	w.stats.Rejected++
	return err
}

// SetStep moves the logical step forward. Backward moves are rejected.
func (w *RecoveryActivationWindow) SetStep(step int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if step < 0 {
		return w.reject(ErrInvalidRequest)
	}
	if step < w.step {
		return w.reject(ErrStepRollback)
	}
	w.step = step
	return nil
}

// Step returns the current logical step.
func (w *RecoveryActivationWindow) Step() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.step
}

// RegisterCredential starts the cooldown for a new recovery credential. The
// activation step is derived once from the current step and the configured
// cooldown and is immutable afterwards.
func (w *RecoveryActivationWindow) RegisterCredential(credentialID string) (ActivationRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if credentialID == "" {
		return ActivationRecord{}, w.reject(ErrInvalidRequest)
	}
	if _, ok := w.index[credentialID]; ok {
		return ActivationRecord{}, w.reject(ErrCredentialExists)
	}
	for i := range w.records {
		existing := &w.records[i]
		if existing.ActivatedStep == -1 && !existing.Revoked {
			return ActivationRecord{}, w.reject(ErrPendingExists)
		}
	}
	activateAtStep := w.step
	if w.cfg.CooldownSteps > 0 {
		activateAtStep = w.step + w.cfg.CooldownSteps
	}
	record := ActivationRecord{
		CredentialID:   credentialID,
		RegisteredStep: w.step,
		ActivateAtStep: activateAtStep,
		ActivatedStep:  -1,
	}
	w.index[credentialID] = len(w.records)
	w.records = append(w.records, record)
	w.stats.Registered++
	return record, nil
}

// Revoke marks a not-yet-active credential as revoked. The currently active
// credential is never touched.
func (w *RecoveryActivationWindow) Revoke(credentialID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	idx, ok := w.index[credentialID]
	if !ok {
		return w.reject(ErrCredentialUnknown)
	}
	record := &w.records[idx]
	if record.Revoked {
		return w.reject(ErrRevoked)
	}
	if record.ActivatedStep >= 0 {
		return w.reject(ErrAlreadyActive)
	}
	record.Revoked = true
	w.stats.Revoked++
	return nil
}

// Activate switches the active credential once the cooldown has elapsed. The
// previous active credential is superseded in the same locked transition, so
// at most one credential is ever usable.
func (w *RecoveryActivationWindow) Activate(credentialID string) (ActivationRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	idx, ok := w.index[credentialID]
	if !ok {
		return ActivationRecord{}, w.reject(ErrCredentialUnknown)
	}
	record := &w.records[idx]
	switch {
	case record.Revoked:
		return ActivationRecord{}, w.reject(ErrRevoked)
	case record.Dropped:
		return ActivationRecord{}, w.reject(ErrDropped)
	case record.Superseded:
		return ActivationRecord{}, w.reject(ErrSuperseded)
	case record.ActivatedStep >= 0:
		return ActivationRecord{}, w.reject(ErrAlreadyActive)
	case w.step < record.ActivateAtStep:
		return ActivationRecord{}, w.reject(ErrNotReady)
	}
	if w.activeID != "" {
		previous := &w.records[w.index[w.activeID]]
		previous.Superseded = true
		w.stats.Superseded++
	}
	record.ActivatedStep = w.step
	w.activeID = credentialID
	w.stats.Activated++
	return *record, nil
}

// DropActive removes the current active credential without activating any
// pending record.
func (w *RecoveryActivationWindow) DropActive() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.activeID == "" {
		return w.reject(ErrNoActive)
	}
	record := &w.records[w.index[w.activeID]]
	record.Dropped = true
	w.activeID = ""
	w.stats.Dropped++
	return nil
}

// ActiveCredential returns the currently active credential identifier.
func (w *RecoveryActivationWindow) ActiveCredential() (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.activeID, w.activeID != ""
}

// Record returns a copy of one activation record.
func (w *RecoveryActivationWindow) Record(credentialID string) (ActivationRecord, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	idx, ok := w.index[credentialID]
	if !ok {
		return ActivationRecord{}, false
	}
	return w.records[idx], true
}

// statusOf derives the current status from the step and the record flags.
// Callers must hold w.mu.
func (w *RecoveryActivationWindow) statusOf(record *ActivationRecord) string {
	switch {
	case record.Revoked:
		return RecoveryRevoked
	case record.Dropped:
		return RecoveryDropped
	case record.Superseded:
		return RecoverySuperseded
	case record.ActivatedStep >= 0:
		return RecoveryActive
	case w.step >= record.ActivateAtStep:
		return RecoveryReady
	default:
		return RecoveryPending
	}
}

// Status returns the current status of one credential at the current step.
func (w *RecoveryActivationWindow) Status(credentialID string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	idx, ok := w.index[credentialID]
	if !ok {
		return ""
	}
	return w.statusOf(&w.records[idx])
}

// Stats reports registration and transition counters.
func (w *RecoveryActivationWindow) Stats() RecoveryStats {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stats
}

// Snapshot exports the step, records, active credential and counters. Record
// order and every flag, including the immutable activation step, survive the
// round trip verbatim.
func (w *RecoveryActivationWindow) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	payload := windowSnapshot{
		Version:  snapshotVersion,
		Config:   w.cfg,
		Step:     w.step,
		ActiveID: w.activeID,
		Records:  w.records,
		Stats:    w.stats,
	}
	return json.Marshal(payload)
}

// Restore replaces the whole window state from a snapshot. Malformed or
// unrecognized payloads are rejected without touching the current window.
func (w *RecoveryActivationWindow) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload windowSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	restoredIndex := make(map[string]int, len(payload.Records))
	for i, record := range payload.Records {
		if record.CredentialID == "" {
			return ErrBadSnapshot
		}
		if _, duplicated := restoredIndex[record.CredentialID]; duplicated {
			return ErrBadSnapshot
		}
		restoredIndex[record.CredentialID] = i
	}
	if payload.ActiveID != "" {
		if _, ok := restoredIndex[payload.ActiveID]; !ok {
			return ErrBadSnapshot
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.cfg = payload.Config
	w.step = payload.Step
	w.records = payload.Records
	w.index = restoredIndex
	w.activeID = payload.ActiveID
	w.stats = payload.Stats
	return nil
}
