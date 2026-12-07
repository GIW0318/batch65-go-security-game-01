package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported by the dormancy clock while registering, authenticating and
// restoring credentials.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrCredentialExists   = errors.New("credential already registered")
	ErrCredentialNotFound = errors.New("credential not found")
	ErrCredentialDormant  = errors.New("credential dormant")
	ErrCredentialDisabled = errors.New("credential disabled")
	ErrSecretMismatch     = errors.New("secret mismatch")
	ErrRestoreNotNeeded   = errors.New("restoration not needed")
	ErrRestoreMismatch    = errors.New("possession proof mismatch")
	ErrNoRestore          = errors.New("no restoration in progress")
	ErrStepRegression     = errors.New("step regression")
	ErrBadSnapshot        = errors.New("malformed dormancy snapshot")
)

// DormancyConfig carries the default dormancy threshold used when a credential
// is registered without an explicit one.
type DormancyConfig struct {
	DefaultThreshold int64
}

// CredentialState is the externally visible state of one credential.
type CredentialState string

const (
	StateActive         CredentialState = "active"
	StateDormant        CredentialState = "dormant"
	StatePendingRestore CredentialState = "pending_restore"
	StateDisabled       CredentialState = "disabled"
)

// CredentialStatus is one credential as reported by Status and List.
type CredentialStatus struct {
	CredentialID   string
	State          CredentialState
	LastUsedStep   int64
	Threshold      int64
	Generation     int64
	PendingRestore bool
	ChallengeID    string
}

// AuthResult is returned by a successful authentication.
type AuthResult struct {
	CredentialID string
	Generation   int64
	Step         int64
}

// RestoreChallenge is handed out when a dormant credential starts a possession
// proof.
type RestoreChallenge struct {
	ChallengeID  string
	CredentialID string
	Step         int64
}

// DormancyStats reports occupancy and counters.
type DormancyStats struct {
	Credentials     int
	Active          int
	Dormant         int
	PendingRestores int
	Disabled        int
	Authentications int
	Denials         int
	Restores        int
	RestoreFailures int
}

type credentialEntry struct {
	secret     string
	recovery   string
	threshold  int64
	lastUsed   int64
	generation int64
	disabled   bool
	challenge  string
}

// CredentialDormancyClock owns credential activity records and the restoration
// challenges used to wake dormant credentials.
type CredentialDormancyClock struct {
	cfg             DormancyConfig
	step            int64
	nextGeneration  int64
	nextChallenge   int64
	credentials     map[string]*credentialEntry
	authentications int
	denials         int
	restores        int
	restoreFailures int
	mu              sync.Mutex
}

// NewCredentialDormancyClock builds an empty clock with the given defaults.
func NewCredentialDormancyClock(cfg DormancyConfig) *CredentialDormancyClock {
	return &CredentialDormancyClock{cfg: cfg}
}

// Config returns the defaults the clock was built with.
func (c *CredentialDormancyClock) Config() DormancyConfig {
	return c.cfg
}

// SetStep advances the logical step. A step below the current one is rejected.
func (c *CredentialDormancyClock) SetStep(step int64) error {
	return errNotImplemented
}

// CurrentStep reports the current logical step.
func (c *CredentialDormancyClock) CurrentStep() int64 {
	return c.step
}

// Register records a credential using the configured default threshold.
func (c *CredentialDormancyClock) Register(credentialID, secret, recoveryProof string) error {
	return errNotImplemented
}

// RegisterWithThreshold records a credential with an explicit threshold.
func (c *CredentialDormancyClock) RegisterWithThreshold(credentialID, secret, recoveryProof string, threshold int64) error {
	return errNotImplemented
}

// Disable permanently disables a credential.
func (c *CredentialDormancyClock) Disable(credentialID string) error {
	return errNotImplemented
}

// Authenticate checks the state and the secret of a credential.
func (c *CredentialDormancyClock) Authenticate(credentialID, secret string) (AuthResult, error) {
	return AuthResult{}, errNotImplemented
}

// BeginRestore opens a possession proof challenge for a dormant credential.
func (c *CredentialDormancyClock) BeginRestore(credentialID string) (RestoreChallenge, error) {
	return RestoreChallenge{}, errNotImplemented
}

// CompleteRestore finishes a possession proof and wakes the credential.
func (c *CredentialDormancyClock) CompleteRestore(credentialID, challengeID, proof string) error {
	return errNotImplemented
}

// Status reports one credential.
func (c *CredentialDormancyClock) Status(credentialID string) (CredentialStatus, bool) {
	return CredentialStatus{}, false
}

// List reports every credential ordered by identifier.
func (c *CredentialDormancyClock) List() []CredentialStatus {
	return nil
}

// Stats reports state counts and counters.
func (c *CredentialDormancyClock) Stats() DormancyStats {
	return DormancyStats{}
}

// Snapshot exports the whole clock state.
func (c *CredentialDormancyClock) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole clock state from a snapshot.
func (c *CredentialDormancyClock) Restore(data []byte) error {
	return errNotImplemented
}
