package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while building the derivation graph and issuing proofs.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrNodeExists        = errors.New("node already registered")
	ErrNodeNotFound      = errors.New("node not registered")
	ErrPredicateNotFound = errors.New("predicate not registered")
	ErrAttributeBudget   = errors.New("attribute budget exhausted")
	ErrPredicateBudget   = errors.New("predicate budget exhausted")
	ErrNoDerivation      = errors.New("no derivation path")
	ErrDerivationCycle   = errors.New("derivation cycle")
	ErrSnapshotInvalid   = errors.New("malformed predicate snapshot")
)

// PredicateConfig carries the bounds on attributes and predicates. A
// non-positive value means no bound.
type PredicateConfig struct {
	MaxAttributes int
	MaxPredicates int
}

// Commitment is the digest released for one attribute in the coverage set.
type Commitment struct {
	Attribute string
	Digest    string
}

// PredicateClaim records the rule chosen for one requested predicate.
type PredicateClaim struct {
	Predicate  string
	Sources    []string
	Attributes []string
}

// PredicateCoverage is the minimal attribute set of one request.
type PredicateCoverage struct {
	Predicates []string
	Attributes []string
}

// PredicateProof is the material issued for one request.
type PredicateProof struct {
	Requested   []string
	Coverage    []string
	Commitments []Commitment
	Claims      []PredicateClaim
	Generation  int
}

// PredicateStats reports graph size and proof counters.
type PredicateStats struct {
	Attributes int
	Predicates int
	Rules      int
	Proofs     int
	Rejected   int
	Generation int
}

// AttributePredicateDag owns the attribute graph, derivation rules and proof
// issuance.
type AttributePredicateDag struct {
	cfg PredicateConfig
	mu  sync.Mutex
}

// NewAttributePredicateDag builds an empty graph with the given bounds.
func NewAttributePredicateDag(cfg PredicateConfig) *AttributePredicateDag {
	return &AttributePredicateDag{cfg: cfg}
}

// Config returns the configuration the graph was built with.
func (d *AttributePredicateDag) Config() PredicateConfig {
	return d.cfg
}

// AddAttribute registers one attribute together with its original value.
func (d *AttributePredicateDag) AddAttribute(name, value string) error {
	return errNotImplemented
}

// AddPredicate registers one predicate node.
func (d *AttributePredicateDag) AddPredicate(name string) error {
	return errNotImplemented
}

// AddRule registers one derivation rule: the predicate holds when every
// source holds.
func (d *AttributePredicateDag) AddRule(predicate string, sources []string) error {
	return errNotImplemented
}

// Validate reports a cycle in the derivation graph.
func (d *AttributePredicateDag) Validate() error {
	return errNotImplemented
}

// Coverage computes the minimal attribute set of a predicate request.
func (d *AttributePredicateDag) Coverage(predicates []string) (PredicateCoverage, error) {
	return PredicateCoverage{}, errNotImplemented
}

// Issue computes the minimal attribute set and issues the corresponding proof.
func (d *AttributePredicateDag) Issue(predicates []string) (PredicateProof, error) {
	return PredicateProof{}, errNotImplemented
}

// GraphGeneration returns the generation of the derivation graph.
func (d *AttributePredicateDag) GraphGeneration() int {
	return 0
}

// Stats reports graph size and proof counters.
func (d *AttributePredicateDag) Stats() PredicateStats {
	return PredicateStats{}
}

// Snapshot exports attributes, predicates, rules and counters.
func (d *AttributePredicateDag) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole graph state from a snapshot.
func (d *AttributePredicateDag) Restore(data []byte) error {
	return errNotImplemented
}
