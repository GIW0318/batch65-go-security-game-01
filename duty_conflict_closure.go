package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while building the duty conflict graph and deciding grants.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrDutyExists      = errors.New("duty already registered")
	ErrDutyNotFound    = errors.New("duty not registered")
	ErrDutyNotGranted  = errors.New("duty not granted")
	ErrDutyBudget      = errors.New("duty budget exhausted")
	ErrDutyConflict    = errors.New("duty conflict")
	ErrSubjectUnknown  = errors.New("subject unknown")
	ErrSnapshotInvalid = errors.New("malformed duty snapshot")
)

// DutyClosureConfig carries the bound on duties held by one subject. A
// non-positive value means no bound.
type DutyClosureConfig struct {
	MaxDutiesPerSubject int
}

// DutyPair is one unordered pair of duties.
type DutyPair struct {
	Left  string
	Right string
}

// GrantResult reports the outcome of one grant attempt.
type GrantResult struct {
	SubjectID  string
	DutyID     string
	Granted    bool
	Generation int
	Conflicts  []DutyPair
	Suppressed []DutyPair
}

// Exemption is one time limited waiver for a single duty pair.
type Exemption struct {
	SubjectID   string
	DutyA       string
	DutyB       string
	UntilStep   int64
	CreatedStep int64
}

// ConflictReport lists the unresolved and exempted duty pairs of a subject.
type ConflictReport struct {
	SubjectID  string
	Unresolved []DutyPair
	Suppressed []DutyPair
	Step       int64
	Generation int
}

// DutyStats reports graph size and grant counters.
type DutyStats struct {
	Duties            int
	Conflicts         int
	Subjects          int
	Grants            int
	RejectedGrants    int
	Exemptions        int
	ExpiredExemptions int
	Generation        int
}

// DutyConflictClosure owns the duty graph, subject grants and pair exemptions.
type DutyConflictClosure struct {
	cfg DutyClosureConfig
	mu  sync.Mutex
}

// NewDutyConflictClosure builds an empty closure with the given bound.
func NewDutyConflictClosure(cfg DutyClosureConfig) *DutyConflictClosure {
	return &DutyConflictClosure{cfg: cfg}
}

// Config returns the configuration the closure was built with.
func (c *DutyConflictClosure) Config() DutyClosureConfig {
	return c.cfg
}

// SetStep moves the logical step forward. A smaller step is rejected.
func (c *DutyConflictClosure) SetStep(step int64) error {
	return errNotImplemented
}

// CurrentStep returns the current logical step.
func (c *DutyConflictClosure) CurrentStep() int64 {
	return 0
}

// AddDuty registers one duty node.
func (c *DutyConflictClosure) AddDuty(dutyID string) error {
	return errNotImplemented
}

// DeclareConflict adds one undirected conflict edge between two duties.
func (c *DutyConflictClosure) DeclareConflict(dutyA, dutyB string) error {
	return errNotImplemented
}

// GraphGeneration returns the generation of the conflict graph.
func (c *DutyConflictClosure) GraphGeneration() int {
	return 0
}

// Grant grants one duty to a subject after checking the conflict closure.
func (c *DutyConflictClosure) Grant(subjectID, dutyID string) (GrantResult, error) {
	return GrantResult{}, errNotImplemented
}

// Revoke removes one granted duty from a subject.
func (c *DutyConflictClosure) Revoke(subjectID, dutyID string) error {
	return errNotImplemented
}

// Duties returns the granted duties of one subject in lexicographic order.
func (c *DutyConflictClosure) Duties(subjectID string) ([]string, error) {
	return nil, errNotImplemented
}

// Exempt registers a time limited waiver for one duty pair of a subject.
func (c *DutyConflictClosure) Exempt(subjectID, dutyA, dutyB string, untilStep int64) (Exemption, error) {
	return Exemption{}, errNotImplemented
}

// Conflicts reports unresolved and exempted duty pairs of one subject.
func (c *DutyConflictClosure) Conflicts(subjectID string) (ConflictReport, error) {
	return ConflictReport{}, errNotImplemented
}

// Stats reports graph size and grant counters.
func (c *DutyConflictClosure) Stats() DutyStats {
	return DutyStats{}
}

// Snapshot exports the graph, grants, exemptions and counters.
func (c *DutyConflictClosure) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole closure state from a snapshot.
func (c *DutyConflictClosure) Restore(data []byte) error {
	return errNotImplemented
}
