package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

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

const snapshotVersion int64 = 1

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
// challenges used to wake dormant credentials. Every operation holds mu so the
// step, dormancy judgment and restoration flow observe one consistent state.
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
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// stateOf derives the externally visible state of an entry from the shared
// logical step. It never mutates the entry, so reads cannot refresh activity.
func stateOf(entry *credentialEntry, step int64) CredentialState {
	switch {
	case entry.disabled:
		return StateDisabled
	case entry.challenge != "":
		return StatePendingRestore
	case step-entry.lastUsed > entry.threshold:
		return StateDormant
	default:
		return StateActive
	}
}

func (c *CredentialDormancyClock) statusLocked(credentialID string, entry *credentialEntry) CredentialStatus {
	return CredentialStatus{
		CredentialID:   credentialID,
		State:          stateOf(entry, c.step),
		LastUsedStep:   entry.lastUsed,
		Threshold:      entry.threshold,
		Generation:     entry.generation,
		PendingRestore: entry.challenge != "",
		ChallengeID:    entry.challenge,
	}
}

// SetStep advances the logical step. A step below the current one is rejected.
func (c *CredentialDormancyClock) SetStep(step int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if step < c.step {
		return ErrStepRegression
	}
	c.step = step
	return nil
}

// CurrentStep reports the current logical step.
func (c *CredentialDormancyClock) CurrentStep() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.step
}

// register validates the request and stores the credential. The last used step
// is stamped with the current step and generations grow from one.
func (c *CredentialDormancyClock) register(credentialID, secret, recoveryProof string, threshold int64, hasThreshold bool) error {
	if strings.TrimSpace(credentialID) == "" || strings.TrimSpace(secret) == "" || strings.TrimSpace(recoveryProof) == "" {
		return ErrInvalidRequest
	}
	if !hasThreshold {
		threshold = c.cfg.DefaultThreshold
	}
	if threshold < 0 {
		return ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.credentials == nil {
		c.credentials = make(map[string]*credentialEntry)
	}
	if _, exists := c.credentials[credentialID]; exists {
		return ErrCredentialExists
	}
	c.nextGeneration++
	c.credentials[credentialID] = &credentialEntry{
		secret:     secret,
		recovery:   recoveryProof,
		threshold:  threshold,
		lastUsed:   c.step,
		generation: c.nextGeneration,
	}
	return nil
}

// Register records a credential using the configured default threshold.
func (c *CredentialDormancyClock) Register(credentialID, secret, recoveryProof string) error {
	return c.register(credentialID, secret, recoveryProof, 0, false)
}

// RegisterWithThreshold records a credential with an explicit threshold.
func (c *CredentialDormancyClock) RegisterWithThreshold(credentialID, secret, recoveryProof string, threshold int64) error {
	return c.register(credentialID, secret, recoveryProof, threshold, true)
}

// Disable permanently disables a credential. Repeated calls are successful.
func (c *CredentialDormancyClock) Disable(credentialID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.credentials[credentialID]
	if !ok {
		return ErrCredentialNotFound
	}
	entry.disabled = true
	return nil
}

// Authenticate checks the state and the secret of a credential. Only a
// successful authentication advances the last used step, and it advances to the
// step captured when the judgment began.
func (c *CredentialDormancyClock) Authenticate(credentialID, secret string) (AuthResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	step := c.step
	entry, ok := c.credentials[credentialID]
	if !ok {
		c.denials++
		return AuthResult{}, ErrCredentialNotFound
	}
	if entry.disabled {
		c.denials++
		return AuthResult{}, ErrCredentialDisabled
	}
	if entry.challenge != "" || step-entry.lastUsed > entry.threshold {
		c.denials++
		return AuthResult{}, ErrCredentialDormant
	}
	if entry.secret != secret {
		c.denials++
		return AuthResult{}, ErrSecretMismatch
	}

	entry.lastUsed = step
	c.authentications++
	return AuthResult{
		CredentialID: credentialID,
		Generation:   entry.generation,
		Step:         step,
	}, nil
}

// BeginRestore opens a possession proof challenge for a dormant credential.
// Calling it again while a challenge is outstanding returns that challenge.
func (c *CredentialDormancyClock) BeginRestore(credentialID string) (RestoreChallenge, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.credentials[credentialID]
	if !ok {
		return RestoreChallenge{}, ErrCredentialNotFound
	}
	if entry.disabled {
		return RestoreChallenge{}, ErrCredentialDisabled
	}
	if entry.challenge != "" {
		return RestoreChallenge{
			ChallengeID:  entry.challenge,
			CredentialID: credentialID,
			Step:         c.step,
		}, nil
	}
	if c.step-entry.lastUsed <= entry.threshold {
		return RestoreChallenge{}, ErrRestoreNotNeeded
	}

	c.nextChallenge++
	challengeID := "rc-" + strconv.FormatInt(c.nextChallenge, 10)
	entry.challenge = challengeID
	return RestoreChallenge{
		ChallengeID:  challengeID,
		CredentialID: credentialID,
		Step:         c.step,
	}, nil
}

// CompleteRestore finishes a possession proof and wakes the credential. A wrong
// challenge leaves the challenge intact; a wrong proof consumes it and the
// credential stays dormant.
func (c *CredentialDormancyClock) CompleteRestore(credentialID, challengeID, proof string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.credentials[credentialID]
	if !ok {
		return ErrCredentialNotFound
	}
	if entry.disabled {
		return ErrCredentialDisabled
	}
	if entry.challenge == "" || challengeID != entry.challenge {
		return ErrNoRestore
	}
	if proof != entry.recovery {
		entry.challenge = ""
		c.restoreFailures++
		return ErrRestoreMismatch
	}

	entry.challenge = ""
	entry.lastUsed = c.step
	c.restores++
	return nil
}

// Status reports one credential without touching its last used step.
func (c *CredentialDormancyClock) Status(credentialID string) (CredentialStatus, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.credentials[credentialID]
	if !ok {
		return CredentialStatus{}, false
	}
	return c.statusLocked(credentialID, entry), true
}

// List reports every credential ordered by identifier.
func (c *CredentialDormancyClock) List() []CredentialStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make([]string, 0, len(c.credentials))
	for credentialID := range c.credentials {
		ids = append(ids, credentialID)
	}
	sort.Strings(ids)
	list := make([]CredentialStatus, 0, len(ids))
	for _, credentialID := range ids {
		list = append(list, c.statusLocked(credentialID, c.credentials[credentialID]))
	}
	return list
}

// Stats reports state counts and counters.
func (c *CredentialDormancyClock) Stats() DormancyStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	stats := DormancyStats{
		Credentials:     len(c.credentials),
		Authentications: c.authentications,
		Denials:         c.denials,
		Restores:        c.restores,
		RestoreFailures: c.restoreFailures,
	}
	for _, entry := range c.credentials {
		switch stateOf(entry, c.step) {
		case StateActive:
			stats.Active++
		case StateDormant:
			stats.Dormant++
		case StatePendingRestore:
			stats.PendingRestores++
		case StateDisabled:
			stats.Disabled++
		}
	}
	return stats
}

type credentialSnapshot struct {
	CredentialID string `json:"credential_id"`
	Secret       string `json:"secret"`
	Recovery     string `json:"recovery"`
	Threshold    int64  `json:"threshold"`
	LastUsed     int64  `json:"last_used_step"`
	Generation   int64  `json:"generation"`
	Disabled     bool   `json:"disabled"`
	Challenge    string `json:"challenge,omitempty"`
}

type dormancySnapshot struct {
	Version         int64                `json:"version"`
	Config          DormancyConfig       `json:"config"`
	Step            int64                `json:"step"`
	NextGeneration  int64                `json:"next_generation"`
	NextChallenge   int64                `json:"next_challenge"`
	Authentications int                  `json:"authentications"`
	Denials         int                  `json:"denials"`
	Restores        int                  `json:"restores"`
	RestoreFailures int                  `json:"restore_failures"`
	Credentials     []credentialSnapshot `json:"credentials"`
}

// Snapshot exports the whole clock state, including outstanding challenges and
// every counter.
func (c *CredentialDormancyClock) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ids := make([]string, 0, len(c.credentials))
	for credentialID := range c.credentials {
		ids = append(ids, credentialID)
	}
	sort.Strings(ids)

	snap := dormancySnapshot{
		Version:         snapshotVersion,
		Config:          c.cfg,
		Step:            c.step,
		NextGeneration:  c.nextGeneration,
		NextChallenge:   c.nextChallenge,
		Authentications: c.authentications,
		Denials:         c.denials,
		Restores:        c.restores,
		RestoreFailures: c.restoreFailures,
		Credentials:     make([]credentialSnapshot, 0, len(ids)),
	}
	for _, credentialID := range ids {
		entry := c.credentials[credentialID]
		snap.Credentials = append(snap.Credentials, credentialSnapshot{
			CredentialID: credentialID,
			Secret:       entry.secret,
			Recovery:     entry.recovery,
			Threshold:    entry.threshold,
			LastUsed:     entry.lastUsed,
			Generation:   entry.generation,
			Disabled:     entry.disabled,
			Challenge:    entry.challenge,
		})
	}
	return json.Marshal(snap)
}

// Restore replaces the whole clock state from a snapshot. Bad payloads are
// rejected before any existing state is touched.
func (c *CredentialDormancyClock) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap dormancySnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	credentials := make(map[string]*credentialEntry, len(snap.Credentials))
	for _, record := range snap.Credentials {
		if _, exists := credentials[record.CredentialID]; exists {
			return ErrBadSnapshot
		}
		credentials[record.CredentialID] = &credentialEntry{
			secret:     record.Secret,
			recovery:   record.Recovery,
			threshold:  record.Threshold,
			lastUsed:   record.LastUsed,
			generation: record.Generation,
			disabled:   record.Disabled,
			challenge:  record.Challenge,
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = snap.Config
	c.step = snap.Step
	c.nextGeneration = snap.NextGeneration
	c.nextChallenge = snap.NextChallenge
	c.authentications = snap.Authentications
	c.denials = snap.Denials
	c.restores = snap.Restores
	c.restoreFailures = snap.RestoreFailures
	c.credentials = credentials
	return nil
}
