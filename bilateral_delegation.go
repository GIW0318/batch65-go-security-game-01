package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while proposing, accepting, rejecting and revoking
// delegations and while checking effective grants.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrInvalidDeadline   = errors.New("deadline is not ahead of the current step")
	ErrStepRegression    = errors.New("step regression")
	ErrDelegationUnknown = errors.New("delegation unknown")
	ErrNotDelegatee      = errors.New("caller is not the delegatee")
	ErrNotParty          = errors.New("caller is not a party of the delegation")
	ErrNotPending        = errors.New("delegation is not pending")
	ErrDelegationClosed  = errors.New("delegation is closed")
	ErrRecordBudget      = errors.New("record budget exhausted")
	ErrBadSnapshot       = errors.New("malformed delegation snapshot")
)

// DelegationConfig bounds one scope set and the number of records kept for one
// delegator/delegatee pair. Non-positive values mean no bound.
type DelegationConfig struct {
	MaxScopesPerDelegation int
	MaxRecordsPerPair      int
}

// Delegation states.
const (
	DelegationPending  = "pending"
	DelegationActive   = "active"
	DelegationRejected = "rejected"
	DelegationRevoked  = "revoked"
	DelegationExpired  = "expired"
)

// Delegation is one bilateral delegation record.
type Delegation struct {
	ID           string
	Delegator    string
	Delegatee    string
	Scopes       []string
	DeadlineStep int
	State        string
	ProposedStep int
	AcceptedStep int
	RevokedBy    string
	RevokedStep  int
}

// DelegationDecision is the grant decision for one scope.
type DelegationDecision struct {
	DelegationID string
	Delegator    string
	Delegatee    string
	Scope        string
	State        string
	Effective    bool
}

// DelegationStats reports record counts per state.
type DelegationStats struct {
	Records  int
	Pending  int
	Active   int
	Rejected int
	Revoked  int
	Expired  int
}

// BilateralDelegation owns delegation records and the current step.
type BilateralDelegation struct {
	cfg     DelegationConfig
	step    int
	records map[string]*Delegation
	mu      sync.Mutex
}

// NewBilateralDelegation builds an empty protocol state with the given bounds.
func NewBilateralDelegation(cfg DelegationConfig) *BilateralDelegation {
	return &BilateralDelegation{
		cfg:     cfg,
		records: make(map[string]*Delegation),
	}
}

// Config returns the bounds the protocol state was built with.
func (d *BilateralDelegation) Config() DelegationConfig {
	return d.cfg
}

// SetStep moves the module step forward.
func (d *BilateralDelegation) SetStep(step int) error {
	if step < 0 {
		return ErrInvalidRequest
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if step < d.step {
		return ErrStepRegression
	}
	d.step = step
	d.expireRecordsLocked()
	return nil
}

// Propose records a delegation proposal with its scope set and deadline step.
func (d *BilateralDelegation) Propose(delegator, delegatee string, scopes []string, deadlineStep int) (Delegation, error) {
	delegator = strings.TrimSpace(delegator)
	delegatee = strings.TrimSpace(delegatee)
	if delegator == "" || delegatee == "" || delegator == delegatee {
		return Delegation{}, ErrInvalidRequest
	}

	normalizedScopes, err := normalizeScopes(scopes)
	if err != nil {
		return Delegation{}, err
	}
	if d.cfg.MaxScopesPerDelegation > 0 && len(normalizedScopes) > d.cfg.MaxScopesPerDelegation {
		return Delegation{}, ErrInvalidRequest
	}

	id := delegationID(delegator, delegatee, normalizedScopes)

	d.mu.Lock()
	defer d.mu.Unlock()

	d.expireRecordsLocked()
	if existing, ok := d.records[id]; ok {
		switch existing.State {
		case DelegationRevoked, DelegationRejected, DelegationExpired:
			return Delegation{}, ErrDelegationClosed
		}
		if deadlineStep <= d.step {
			return Delegation{}, ErrInvalidDeadline
		}
		return cloneDelegation(existing), nil
	}

	if deadlineStep <= d.step {
		return Delegation{}, ErrInvalidDeadline
	}

	if d.cfg.MaxRecordsPerPair > 0 {
		count := 0
		for _, record := range d.records {
			if record.Delegator == delegator && record.Delegatee == delegatee {
				count++
			}
		}
		if count >= d.cfg.MaxRecordsPerPair {
			return Delegation{}, ErrRecordBudget
		}
	}

	record := &Delegation{
		ID:           id,
		Delegator:    delegator,
		Delegatee:    delegatee,
		Scopes:       normalizedScopes,
		DeadlineStep: deadlineStep,
		State:        DelegationPending,
		ProposedStep: d.step,
	}
	if d.records == nil {
		d.records = make(map[string]*Delegation)
	}
	d.records[id] = record
	return cloneDelegation(record), nil
}

// Accept is called by the delegatee and turns a pending proposal into an
// effective delegation.
func (d *BilateralDelegation) Accept(delegationID, by string) (Delegation, error) {
	by = strings.TrimSpace(by)

	d.mu.Lock()
	defer d.mu.Unlock()

	d.expireRecordsLocked()
	record, ok := d.records[delegationID]
	if !ok {
		return Delegation{}, ErrDelegationUnknown
	}
	if by != record.Delegatee {
		return Delegation{}, ErrNotDelegatee
	}
	if record.State != DelegationPending {
		return Delegation{}, ErrNotPending
	}

	record.State = DelegationActive
	record.AcceptedStep = d.step
	return cloneDelegation(record), nil
}

// Reject is called by the delegatee and closes a pending proposal without any
// grant effect.
func (d *BilateralDelegation) Reject(delegationID, by string) (Delegation, error) {
	by = strings.TrimSpace(by)

	d.mu.Lock()
	defer d.mu.Unlock()

	d.expireRecordsLocked()
	record, ok := d.records[delegationID]
	if !ok {
		return Delegation{}, ErrDelegationUnknown
	}
	if by != record.Delegatee {
		return Delegation{}, ErrNotDelegatee
	}
	if record.State != DelegationPending {
		return Delegation{}, ErrNotPending
	}

	record.State = DelegationRejected
	return cloneDelegation(record), nil
}

// Revoke is called by either party and terminates a pending or effective
// delegation immediately.
func (d *BilateralDelegation) Revoke(delegationID, by string) (Delegation, error) {
	by = strings.TrimSpace(by)

	d.mu.Lock()
	defer d.mu.Unlock()

	d.expireRecordsLocked()
	record, ok := d.records[delegationID]
	if !ok {
		return Delegation{}, ErrDelegationUnknown
	}
	if by != record.Delegator && by != record.Delegatee {
		return Delegation{}, ErrNotParty
	}
	if record.State != DelegationPending && record.State != DelegationActive {
		return Delegation{}, ErrDelegationClosed
	}

	record.State = DelegationRevoked
	record.RevokedBy = by
	record.RevokedStep = d.step
	return cloneDelegation(record), nil
}

// Check reports whether one scope is effective between a delegator and a
// delegatee at the current step.
func (d *BilateralDelegation) Check(delegator, delegatee, scope string) (DelegationDecision, error) {
	delegator = strings.TrimSpace(delegator)
	delegatee = strings.TrimSpace(delegatee)
	scope = strings.TrimSpace(scope)
	if delegator == "" || delegatee == "" || scope == "" {
		return DelegationDecision{}, ErrInvalidRequest
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	d.expireRecordsLocked()
	decision := DelegationDecision{
		Delegator: delegator,
		Delegatee: delegatee,
		Scope:     scope,
	}

	var bestActive, bestAny *Delegation
	for _, record := range d.records {
		if record.Delegator != delegator || record.Delegatee != delegatee || !containsScope(record.Scopes, scope) {
			continue
		}
		if betterRecord(record, bestAny) {
			bestAny = record
		}
		if record.State == DelegationActive && d.step <= record.DeadlineStep && betterRecord(record, bestActive) {
			bestActive = record
		}
	}

	if bestActive != nil {
		decision.DelegationID = bestActive.ID
		decision.State = bestActive.State
		decision.Effective = true
		return decision, nil
	}
	if bestAny != nil {
		decision.DelegationID = bestAny.ID
		decision.State = bestAny.State
	}
	return decision, nil
}

// Lookup returns one delegation record by its identifier.
func (d *BilateralDelegation) Lookup(delegationID string) (Delegation, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.expireRecordsLocked()
	record, ok := d.records[delegationID]
	if !ok {
		return Delegation{}, false
	}
	return cloneDelegation(record), true
}

// Stats reports record counts per state.
func (d *BilateralDelegation) Stats() DelegationStats {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.expireRecordsLocked()
	stats := DelegationStats{Records: len(d.records)}
	for _, record := range d.records {
		switch record.State {
		case DelegationPending:
			stats.Pending++
		case DelegationActive:
			stats.Active++
		case DelegationRejected:
			stats.Rejected++
		case DelegationRevoked:
			stats.Revoked++
		case DelegationExpired:
			stats.Expired++
		}
	}
	return stats
}

// Snapshot exports records, states and the current step.
func (d *BilateralDelegation) Snapshot() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.expireRecordsLocked()
	records := make([]Delegation, 0, len(d.records))
	for _, record := range d.records {
		records = append(records, cloneDelegation(record))
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })

	snapshot := delegationSnapshot{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Step:    d.step,
		Records: records,
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole protocol state from a snapshot.
func (d *BilateralDelegation) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot delegationSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion || snapshot.Step < 0 {
		return ErrBadSnapshot
	}

	records := make(map[string]*Delegation, len(snapshot.Records))
	for _, record := range snapshot.Records {
		if !validRecord(record) {
			return ErrBadSnapshot
		}
		if _, exists := records[record.ID]; exists {
			return ErrBadSnapshot
		}
		record.Scopes = append([]string(nil), record.Scopes...)
		stored := record
		records[record.ID] = &stored
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	d.step = snapshot.Step
	d.records = records
	d.expireRecordsLocked()
	return nil
}

const (
	snapshotMagic   = "gsb/batch65-go-safety-auth-19/bilateral-delegation"
	snapshotVersion = 1
)

type delegationSnapshot struct {
	Magic   string       `json:"magic"`
	Version int          `json:"version"`
	Step    int          `json:"step"`
	Records []Delegation `json:"records"`
}

func normalizeScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, ErrInvalidRequest
	}

	normalized := make([]string, 0, len(scopes))
	seen := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if scope == "" {
			return nil, ErrInvalidRequest
		}
		if _, ok := seen[scope]; ok {
			continue
		}
		seen[scope] = struct{}{}
		normalized = append(normalized, scope)
	}
	sort.Strings(normalized)
	return normalized, nil
}

func delegationID(delegator, delegatee string, scopes []string) string {
	hash := sha256.New()
	writeIDPart(hash, "bilateral-delegation")
	writeIDPart(hash, delegator)
	writeIDPart(hash, delegatee)
	for _, scope := range scopes {
		writeIDPart(hash, scope)
	}
	return "delegation-" + hex.EncodeToString(hash.Sum(nil))
}

func writeIDPart(hash interface{ Write([]byte) (int, error) }, part string) {
	var length [8]byte
	for i := uint(0); i < 8; i++ {
		length[7-i] = byte(uint64(len(part)) >> (i * 8))
	}
	_, _ = hash.Write(length[:])
	_, _ = hash.Write([]byte(part))
}

func cloneDelegation(record *Delegation) Delegation {
	clone := *record
	clone.Scopes = append([]string(nil), record.Scopes...)
	return clone
}

func containsScope(scopes []string, scope string) bool {
	for _, candidate := range scopes {
		if candidate == scope {
			return true
		}
	}
	return false
}

func betterRecord(candidate, current *Delegation) bool {
	if current == nil {
		return true
	}
	if len(candidate.Scopes) != len(current.Scopes) {
		return len(candidate.Scopes) < len(current.Scopes)
	}
	return candidate.ID < current.ID
}

func (d *BilateralDelegation) expireRecordsLocked() {
	for _, record := range d.records {
		if (record.State == DelegationPending || record.State == DelegationActive) && d.step > record.DeadlineStep {
			record.State = DelegationExpired
		}
	}
}

func validRecord(record Delegation) bool {
	if record.ID == "" || record.Delegator == "" || record.Delegatee == "" || record.Delegator == record.Delegatee {
		return false
	}
	if len(record.Scopes) == 0 {
		return false
	}
	for _, scope := range record.Scopes {
		if strings.TrimSpace(scope) == "" {
			return false
		}
	}
	switch record.State {
	case DelegationPending, DelegationActive, DelegationRejected, DelegationRevoked, DelegationExpired:
		return true
	default:
		return false
	}
}
