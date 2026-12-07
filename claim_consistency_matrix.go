package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering sources, claims and subjects and while
// evaluating the consistency matrix.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrSourceExists     = errors.New("source already exists")
	ErrSourceUnknown    = errors.New("source unknown")
	ErrClaimExists      = errors.New("claim already registered")
	ErrClaimUnknown     = errors.New("claim unknown")
	ErrSubjectExists    = errors.New("subject already registered")
	ErrSubjectUnknown   = errors.New("subject unknown")
	ErrClaimMalformed   = errors.New("claim value malformed")
	ErrClaimBudget      = errors.New("claim budget exhausted")
	ErrAuthorityMissing = errors.New("claim authority missing")
	ErrBadSnapshot      = errors.New("malformed claim matrix snapshot")
)

// ClaimKind is the declared value type of one claim.
type ClaimKind string

const (
	ClaimKindString ClaimKind = "string"
	ClaimKindBool   ClaimKind = "bool"
	ClaimKindInt    ClaimKind = "int"
	ClaimKindList   ClaimKind = "list"
)

// ClaimMatrixConfig bounds the number of claims one subject may carry. A
// non-positive value means no bound.
type ClaimMatrixConfig struct {
	MaxClaimsPerSubject int
}

// NormalizedClaim is one claim after normalization against its authority.
type NormalizedClaim struct {
	Name          string
	Kind          ClaimKind
	Value         string
	Sources       []string
	Authority     string
	Authoritative bool
}

// ClaimConflict records one non-authoritative value that disagrees with the
// authority value of the same claim.
type ClaimConflict struct {
	Name           string
	Authority      string
	AuthorityValue string
	Source         string
	SourceValue    string
}

// ClaimReport is the outcome of one consistency evaluation.
type ClaimReport struct {
	SubjectID string
	Accepted  bool
	Claims    []NormalizedClaim
	Conflicts []ClaimConflict
	Missing   []string
}

// ClaimStats reports registry and evaluation counters.
type ClaimStats struct {
	Sources       int
	Subjects      int
	Claims        int
	Submissions   int
	ConflictsSeen int
	Evaluations   int
}

// ClaimConsistencyMatrix owns sources, claim definitions, subjects and the
// values submitted for each subject.
type ClaimConsistencyMatrix struct {
	cfg ClaimMatrixConfig
	mu  sync.Mutex
}

// NewClaimConsistencyMatrix builds an empty matrix with the given bound.
func NewClaimConsistencyMatrix(cfg ClaimMatrixConfig) *ClaimConsistencyMatrix {
	return &ClaimConsistencyMatrix{cfg: cfg}
}

// Config returns the bound the matrix was built with.
func (m *ClaimConsistencyMatrix) Config() ClaimMatrixConfig {
	return m.cfg
}

// RegisterSource registers one claim source.
func (m *ClaimConsistencyMatrix) RegisterSource(sourceID string) error {
	return errNotImplemented
}

// RegisterClaim registers one claim name, its value kind and one authoritative
// source. An empty authority is allowed but blocks evaluation.
func (m *ClaimConsistencyMatrix) RegisterClaim(name string, kind ClaimKind, authority string) error {
	return errNotImplemented
}

// RegisterSubject registers one subject.
func (m *ClaimConsistencyMatrix) RegisterSubject(subjectID string) error {
	return errNotImplemented
}

// Submit stores the claims one source reports for one subject.
func (m *ClaimConsistencyMatrix) Submit(subjectID, sourceID string, claims map[string]string) error {
	return errNotImplemented
}

// Evaluate normalizes every claim of one subject and compares the values of all
// sources against the authority value.
func (m *ClaimConsistencyMatrix) Evaluate(subjectID string) (ClaimReport, error) {
	return ClaimReport{}, errNotImplemented
}

// Lookup returns the last report produced for one subject.
func (m *ClaimConsistencyMatrix) Lookup(subjectID string) (ClaimReport, bool) {
	return ClaimReport{}, false
}

// SetAuthority replaces the authority source of one claim.
func (m *ClaimConsistencyMatrix) SetAuthority(name, sourceID string) error {
	return errNotImplemented
}

// Stats reports registry and evaluation counters.
func (m *ClaimConsistencyMatrix) Stats() ClaimStats {
	return ClaimStats{}
}

// Snapshot exports sources, claim definitions, subjects and submitted values.
func (m *ClaimConsistencyMatrix) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole matrix state from a snapshot.
func (m *ClaimConsistencyMatrix) Restore(data []byte) error {
	return errNotImplemented
}
