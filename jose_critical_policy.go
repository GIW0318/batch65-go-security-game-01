package task

import (
	"encoding/json"
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while parsing and evaluating a protected header.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrBadHeader           = errors.New("malformed protected header")
	ErrDuplicateParam      = errors.New("duplicate header parameter")
	ErrBadCritical         = errors.New("malformed critical list")
	ErrHeaderBudget        = errors.New("header exceeds budget")
	ErrCriticalUnsupported = errors.New("critical extension not implemented")
	ErrCriticalUnused      = errors.New("critical extension not applied")
	ErrBadSnapshot         = errors.New("malformed policy snapshot")
)

// JoseConfig carries the protected header size budget. A non-positive value
// means no budget.
type JoseConfig struct {
	MaxHeaderBytes int
}

// ProtectedHeader is a parsed protected header.
type ProtectedHeader struct {
	Params   map[string]json.RawMessage
	Critical []string
	Raw      []byte
}

// PolicyDecision is the outcome of evaluating one protected header.
type PolicyDecision struct {
	Accepted bool
	Critical []string
	Ignored  []string
}

// PolicyStats reports parse, accept, reject and usage counters.
type PolicyStats struct {
	Parsed   int
	Accepted int
	Rejected int
	Unused   int
	Pending  int
}

// JoseCriticalPolicy owns the implemented extension set and the pending
// confirmation marks of evaluated headers.
type JoseCriticalPolicy struct {
	cfg         JoseConfig
	implemented map[string]bool
	pending     map[string]PolicyDecision
	parsed      int
	accepted    int
	rejected    int
	unused      int
	mu          sync.Mutex
}

// NewJoseCriticalPolicy builds an empty policy with the given budget.
func NewJoseCriticalPolicy(cfg JoseConfig) *JoseCriticalPolicy {
	return &JoseCriticalPolicy{cfg: cfg}
}

// Config returns the budget the policy was built with.
func (p *JoseCriticalPolicy) Config() JoseConfig {
	return p.cfg
}

// SetImplemented replaces the extension names this end understands.
func (p *JoseCriticalPolicy) SetImplemented(exts []string) error {
	return errNotImplemented
}

// Implemented returns the understood extension names in ascending order.
func (p *JoseCriticalPolicy) Implemented() []string {
	return nil
}

// ParseHeader parses one protected header object.
func (p *JoseCriticalPolicy) ParseHeader(raw []byte) (ProtectedHeader, error) {
	return ProtectedHeader{}, errNotImplemented
}

// Evaluate checks the critical list against the implemented set.
func (p *JoseCriticalPolicy) Evaluate(h ProtectedHeader) (PolicyDecision, error) {
	return PolicyDecision{}, errNotImplemented
}

// ConfirmApplied records which critical extensions really took part in
// processing.
func (p *JoseCriticalPolicy) ConfirmApplied(h ProtectedHeader, applied []string) error {
	return errNotImplemented
}

// Validate runs parsing, evaluation and confirmation in one call.
func (p *JoseCriticalPolicy) Validate(raw []byte, applied []string) (PolicyDecision, error) {
	return PolicyDecision{}, errNotImplemented
}

// Stats reports policy counters.
func (p *JoseCriticalPolicy) Stats() PolicyStats {
	return PolicyStats{}
}

// Snapshot exports the implemented set, config and counters.
func (p *JoseCriticalPolicy) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the implemented set, config and counters.
func (p *JoseCriticalPolicy) Restore(data []byte) error {
	return errNotImplemented
}
