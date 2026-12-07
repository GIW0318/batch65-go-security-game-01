package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg  DelegationConfig
	step int
	mu   sync.Mutex
}

// NewBilateralDelegation builds an empty protocol state with the given bounds.
func NewBilateralDelegation(cfg DelegationConfig) *BilateralDelegation {
	return &BilateralDelegation{cfg: cfg}
}

// Config returns the bounds the protocol state was built with.
func (d *BilateralDelegation) Config() DelegationConfig {
	return d.cfg
}

// SetStep moves the module step forward.
func (d *BilateralDelegation) SetStep(step int) error {
	return errNotImplemented
}

// Propose records a delegation proposal with its scope set and deadline step.
func (d *BilateralDelegation) Propose(delegator, delegatee string, scopes []string, deadlineStep int) (Delegation, error) {
	return Delegation{}, errNotImplemented
}

// Accept is called by the delegatee and turns a pending proposal into an
// effective delegation.
func (d *BilateralDelegation) Accept(delegationID, by string) (Delegation, error) {
	return Delegation{}, errNotImplemented
}

// Reject is called by the delegatee and closes a pending proposal without any
// grant effect.
func (d *BilateralDelegation) Reject(delegationID, by string) (Delegation, error) {
	return Delegation{}, errNotImplemented
}

// Revoke is called by either party and terminates a pending or effective
// delegation immediately.
func (d *BilateralDelegation) Revoke(delegationID, by string) (Delegation, error) {
	return Delegation{}, errNotImplemented
}

// Check reports whether one scope is effective between a delegator and a
// delegatee at the current step.
func (d *BilateralDelegation) Check(delegator, delegatee, scope string) (DelegationDecision, error) {
	return DelegationDecision{}, errNotImplemented
}

// Lookup returns one delegation record by its identifier.
func (d *BilateralDelegation) Lookup(delegationID string) (Delegation, bool) {
	return Delegation{}, false
}

// Stats reports record counts per state.
func (d *BilateralDelegation) Stats() DelegationStats {
	return DelegationStats{}
}

// Snapshot exports records, states and the current step.
func (d *BilateralDelegation) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole protocol state from a snapshot.
func (d *BilateralDelegation) Restore(data []byte) error {
	return errNotImplemented
}
