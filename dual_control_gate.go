package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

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

// Request lifecycle states. Requests advance pending -> approved -> executed
// in order; a withdrawal that leaves fewer than RequiredApprovals counted
// resets the request to pending so the quorum must be collected again.
const (
	StatePending  = "pending"
	StateApproved = "approved"
	StateExecuted = "executed"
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

// requestRecord keeps the bookkeeping that the public ControlRequest value
// does not carry: the counted approval set keyed by subject identifier and
// the credential identifiers minted for the request in issuance order.
type requestRecord struct {
	request       ControlRequest
	approvers     map[string]string
	credentialIDs []string
}

// snapshotEnvelope is the versioned JSON persistence format of the gate.
type snapshotEnvelope struct {
	Version     int                   `json:"version"`
	Tick        int                   `json:"tick"`
	CredSeq     int                   `json:"cred_seq"`
	Requests    []snapshotRequest     `json:"requests"`
	Credentials []ExecutionCredential `json:"credentials"`
}

type snapshotRequest struct {
	Request       ControlRequest    `json:"request"`
	Approvers     map[string]string `json:"approvers"`
	CredentialIDs []string          `json:"credential_ids"`
}

// DualControlGate owns control requests, approval sets, credentials and the
// logical tick used for credential lifetimes. All state transitions run under
// mu so that concurrent calls (including withdrawal racing issuance) commit
// in a single linearizable critical section.
type DualControlGate struct {
	cfg      DualControlConfig
	mu       sync.Mutex
	tick     int
	credSeq  int
	requests map[string]*requestRecord
	creds    map[string]*ExecutionCredential
}

// NewDualControlGate builds an empty gate with the given bounds.
func NewDualControlGate(cfg DualControlConfig) *DualControlGate {
	return &DualControlGate{
		cfg:      cfg,
		requests: make(map[string]*requestRecord),
		creds:    make(map[string]*ExecutionCredential),
	}
}

// Config returns the bounds the gate was built with.
func (g *DualControlGate) Config() DualControlConfig {
	return g.cfg
}

// Tick returns the current logical tick.
func (g *DualControlGate) Tick() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.tick
}

// Advance moves the logical tick forward and returns the new value.
func (g *DualControlGate) Advance(ticks int) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.tick += ticks
	return g.tick
}

func dutyGroupAccepted(groups []string, dutyGroup string) bool {
	for _, group := range groups {
		if group == dutyGroup {
			return true
		}
	}
	return false
}

// Submit registers one operation request. The action, target, parameter
// digest and initiator are fixed for the lifetime of the request.
func (g *DualControlGate) Submit(requestID, action, target, paramsDigest, initiator string) (ControlRequest, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if requestID == "" || action == "" || target == "" || paramsDigest == "" || initiator == "" {
		return ControlRequest{}, ErrInvalidRequest
	}
	groups := g.cfg.RequiredGroups[action]
	if len(groups) == 0 {
		return ControlRequest{}, ErrInvalidRequest
	}
	if _, exists := g.requests[requestID]; exists {
		return ControlRequest{}, ErrRequestExists
	}

	record := &requestRecord{
		request: ControlRequest{
			RequestID:    requestID,
			Action:       action,
			Target:       target,
			ParamsDigest: paramsDigest,
			Initiator:    initiator,
			Approvals:    0,
			State:        StatePending,
			Round:        0,
		},
		approvers: make(map[string]string),
	}
	g.requests[requestID] = record
	return record.request, nil
}

// Approve records one approval from one duty group member. The approver is
// identified by its subject identifier; distinct identifiers are distinct
// approvers even when they belong to the same natural person.
func (g *DualControlGate) Approve(requestID, approver, dutyGroup string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.requests[requestID]
	if !ok {
		return ErrRequestNotFound
	}
	request := &record.request
	if request.State == StateExecuted {
		return ErrRequestClosed
	}

	// Separation of duties is checked against the fixed initiator identity.
	if approver == request.Initiator {
		return ErrSelfApproval
	}
	if !dutyGroupAccepted(g.cfg.RequiredGroups[request.Action], dutyGroup) {
		return ErrDutyGroup
	}
	if _, already := record.approvers[approver]; already {
		return ErrDuplicateApproval
	}
	if len(record.approvers) >= g.cfg.MaxApprovers {
		return ErrApprovalLimit
	}

	record.approvers[approver] = dutyGroup
	request.Approvals = len(record.approvers)
	if request.Approvals >= g.cfg.RequiredApprovals {
		request.State = StateApproved
	}
	return nil
}

// Withdraw removes one recorded approval and immediately voids every
// credential of the request that has not been executed. Once the quorum is
// broken the request returns to pending and must be re-approved before a
// replacement credential can be issued.
func (g *DualControlGate) Withdraw(requestID, approver string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.requests[requestID]
	if !ok {
		return ErrRequestNotFound
	}
	request := &record.request
	if request.State == StateExecuted {
		return ErrRequestClosed
	}
	if _, ok := record.approvers[approver]; !ok {
		return fmt.Errorf("withdraw approval for %q by %q: %w", requestID, approver, ErrInvalidRequest)
	}

	delete(record.approvers, approver)
	request.Approvals = len(record.approvers)

	for _, credentialID := range record.credentialIDs {
		credential := g.creds[credentialID]
		if credential != nil && !credential.Used && !credential.Voided {
			credential.Voided = true
		}
	}

	if request.Approvals < g.cfg.RequiredApprovals {
		request.State = StatePending
	} else {
		request.State = StateApproved
	}
	return nil
}

// Issue signs the one-time execution credential of a request. Duplicate
// calls while a credential is still live return that same credential; a
// voided or consumed round is replaced by a new credential subject to the
// per-request round budget.
func (g *DualControlGate) Issue(requestID string) (ExecutionCredential, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.requests[requestID]
	if !ok {
		return ExecutionCredential{}, ErrRequestNotFound
	}
	request := &record.request
	if request.State == StateExecuted {
		return ExecutionCredential{}, ErrRequestClosed
	}

	// At most one live credential per request. A repeated issuance in the
	// same round is idempotent and returns the first credential.
	for _, credentialID := range record.credentialIDs {
		credential := g.creds[credentialID]
		if credential == nil || credential.Used || credential.Voided {
			continue
		}
		if g.tick >= credential.ExpiresTick {
			return ExecutionCredential{}, ErrCredentialExpired
		}
		return *credential, nil
	}

	if request.Approvals < g.cfg.RequiredApprovals {
		return ExecutionCredential{}, ErrNotEnoughApprovals
	}
	if request.Round >= g.cfg.MaxRounds {
		return ExecutionCredential{}, ErrRoundBudget
	}

	g.credSeq++
	credential := &ExecutionCredential{
		CredentialID: fmt.Sprintf("cred-%d", g.credSeq),
		RequestID:    requestID,
		ParamsDigest: request.ParamsDigest,
		IssuedTick:   g.tick,
		ExpiresTick:  g.tick + g.cfg.CredentialTTL,
	}
	g.creds[credential.CredentialID] = credential
	record.credentialIDs = append(record.credentialIDs, credential.CredentialID)
	request.Round++
	request.State = StateApproved
	return *credential, nil
}

// Execute validates a credential against the request parameter digest and the
// logical tick, then marks it consumed. A successful execution is idempotent:
// replays return the first result without taking effect again. A digest
// mismatch fails closed by voiding the credential so it can never be reused.
func (g *DualControlGate) Execute(credentialID, paramsDigest string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	credential, ok := g.creds[credentialID]
	if !ok {
		return ErrCredentialNotFound
	}
	record, ok := g.requests[credential.RequestID]
	if !ok {
		return ErrRequestNotFound
	}

	if credential.Voided {
		return ErrCredentialVoided
	}
	if credential.Used {
		return nil
	}
	if g.tick >= credential.ExpiresTick {
		return ErrCredentialExpired
	}
	if paramsDigest != record.request.ParamsDigest {
		credential.Voided = true
		return ErrParamsMismatch
	}

	credential.Used = true
	record.request.State = StateExecuted
	return nil
}

// Credential returns one credential by its identifier.
func (g *DualControlGate) Credential(credentialID string) (ExecutionCredential, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	credential, ok := g.creds[credentialID]
	if !ok {
		return ExecutionCredential{}, false
	}
	return *credential, true
}

// Request returns one control request by its identifier.
func (g *DualControlGate) Request(requestID string) (ControlRequest, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	record, ok := g.requests[requestID]
	if !ok {
		return ControlRequest{}, false
	}
	return record.request, true
}

// Stats reports the current gate occupancy.
func (g *DualControlGate) Stats() DualControlStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := DualControlStats{
		Requests:    len(g.requests),
		Credentials: len(g.creds),
	}
	for _, record := range g.requests {
		switch record.request.State {
		case StatePending:
			stats.Pending++
		case StateApproved:
			stats.Approved++
		case StateExecuted:
			stats.Executed++
		}
	}
	for _, credential := range g.creds {
		if credential.Voided {
			stats.Voided++
		}
	}
	return stats
}

// Snapshot exports the logical tick, approval sets, requests and credential
// states as versioned JSON.
func (g *DualControlGate) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := snapshotEnvelope{
		Version:     1,
		Tick:        g.tick,
		CredSeq:     g.credSeq,
		Requests:    make([]snapshotRequest, 0, len(g.requests)),
		Credentials: make([]ExecutionCredential, 0, len(g.creds)),
	}
	for _, record := range g.requests {
		approvalSet := make(map[string]string, len(record.approvers))
		for approver, group := range record.approvers {
			approvalSet[approver] = group
		}
		snapshot.Requests = append(snapshot.Requests, snapshotRequest{
			Request:       record.request,
			Approvers:     approvalSet,
			CredentialIDs: append([]string(nil), record.credentialIDs...),
		})
	}
	for _, credential := range g.creds {
		snapshot.Credentials = append(snapshot.Credentials, *credential)
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole gate state from a snapshot. Malformed snapshots
// are rejected with ErrBadSnapshot and leave the current state untouched.
func (g *DualControlGate) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotEnvelope
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Version != 1 {
		return ErrBadSnapshot
	}

	requests := make(map[string]*requestRecord, len(snapshot.Requests))
	for _, item := range snapshot.Requests {
		if item.Request.RequestID == "" {
			return ErrBadSnapshot
		}
		approvers := item.Approvers
		if approvers == nil {
			approvers = make(map[string]string)
		}
		credentialIDs := append([]string(nil), item.CredentialIDs...)
		request := item.Request
		request.Approvals = len(approvers)
		requests[item.Request.RequestID] = &requestRecord{
			request:       request,
			approvers:     approvers,
			credentialIDs: credentialIDs,
		}
	}

	credentials := make(map[string]*ExecutionCredential, len(snapshot.Credentials))
	for i := range snapshot.Credentials {
		credential := snapshot.Credentials[i]
		if credential.CredentialID == "" || credential.RequestID == "" {
			return ErrBadSnapshot
		}
		copied := credential
		credentials[copied.CredentialID] = &copied
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.tick = snapshot.Tick
	g.credSeq = snapshot.CredSeq
	g.requests = requests
	g.creds = credentials
	return nil
}
