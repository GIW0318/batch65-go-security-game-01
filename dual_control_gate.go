package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while collecting approvals and executing one-time
// credentials.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrRequestExists      = errors.New("control request already exists")
	ErrRequestNotFound    = errors.New("control request not found")
	ErrSelfApproval       = errors.New("initiator cannot approve own request")
	ErrDutyGroup          = errors.New("approver duty group not accepted")
	ErrDuplicateApproval  = errors.New("approver already counted")
	ErrApprovalLimit      = errors.New("approval budget exhausted")
	ErrNotEnoughApprovals = errors.New("not enough approvals")
	ErrCredentialNotFound = errors.New("execution credential not found")
	ErrCredentialExpired  = errors.New("execution credential expired")
	ErrCredentialVoided   = errors.New("execution credential voided")
	ErrCredentialUsed     = errors.New("execution credential already used")
	ErrParamsMismatch     = errors.New("parameter digest mismatch")
	ErrRequestClosed      = errors.New("control request closed")
	ErrRoundBudget        = errors.New("issue round budget exhausted")
	ErrBadSnapshot        = errors.New("malformed dual control snapshot")
)

// DualControlConfig carries the approval threshold, the credential lifetime in
// logical ticks and the approval and round budgets. RequiredGroups maps one
// action to the duty groups whose members may approve it.
type DualControlConfig struct {
	RequiredApprovals int
	CredentialTTL     int
	MaxApprovers      int
	MaxRounds         int
	RequiredGroups    map[string][]string
}

// ControlRequest is one operation waiting for approvals.
type ControlRequest struct {
	RequestID    string
	Action       string
	Target       string
	ParamsDigest string
	Initiator    string
	Approvals    int
	State        string
	Round        int
}

// ExecutionCredential is the one-time right to execute one approved request.
type ExecutionCredential struct {
	CredentialID string
	RequestID    string
	ParamsDigest string
	IssuedTick   int
	ExpiresTick  int
	Used         bool
	Voided       bool
}

// DualControlStats reports the current gate occupancy.
type DualControlStats struct {
	Requests    int
	Pending     int
	Approved    int
	Executed    int
	Credentials int
	Voided      int
}

// DualControlGate owns control requests, approval sets, credentials and the
// logical tick used for credential lifetimes.
type DualControlGate struct {
	cfg DualControlConfig
	mu  sync.Mutex
}

// NewDualControlGate builds an empty gate with the given bounds.
func NewDualControlGate(cfg DualControlConfig) *DualControlGate {
	return &DualControlGate{cfg: cfg}
}

// Config returns the bounds the gate was built with.
func (g *DualControlGate) Config() DualControlConfig {
	return g.cfg
}

// Tick returns the current logical tick.
func (g *DualControlGate) Tick() int {
	return 0
}

// Advance moves the logical tick forward and returns the new value.
func (g *DualControlGate) Advance(ticks int) int {
	return 0
}

// Submit registers one operation request.
func (g *DualControlGate) Submit(requestID, action, target, paramsDigest, initiator string) (ControlRequest, error) {
	return ControlRequest{}, errNotImplemented
}

// Approve records one approval from one duty group member.
func (g *DualControlGate) Approve(requestID, approver, dutyGroup string) error {
	return errNotImplemented
}

// Withdraw removes one approval and voids an unexecuted credential.
func (g *DualControlGate) Withdraw(requestID, approver string) error {
	return errNotImplemented
}

// Issue signs the one-time execution credential of a request.
func (g *DualControlGate) Issue(requestID string) (ExecutionCredential, error) {
	return ExecutionCredential{}, errNotImplemented
}

// Execute runs the request behind one credential after rechecking the
// parameter digest.
func (g *DualControlGate) Execute(credentialID, paramsDigest string) error {
	return errNotImplemented
}

// Credential returns one credential by its identifier.
func (g *DualControlGate) Credential(credentialID string) (ExecutionCredential, bool) {
	return ExecutionCredential{}, false
}

// Request returns one control request by its identifier.
func (g *DualControlGate) Request(requestID string) (ControlRequest, bool) {
	return ControlRequest{}, false
}

// Stats reports the current gate occupancy.
func (g *DualControlGate) Stats() DualControlStats {
	return DualControlStats{}
}

// Snapshot exports requests, approvals, credentials and the logical tick.
func (g *DualControlGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole gate state from a snapshot.
func (g *DualControlGate) Restore(data []byte) error {
	return errNotImplemented
}
