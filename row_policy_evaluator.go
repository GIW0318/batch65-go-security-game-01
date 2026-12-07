package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while compiling policies and evaluating row visibility.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrTableExists     = errors.New("table already exists")
	ErrTableNotFound   = errors.New("table not found")
	ErrPolicyExists    = errors.New("policy already exists")
	ErrPolicyNotFound  = errors.New("policy not found")
	ErrPolicyBudget    = errors.New("policy budget exhausted")
	ErrPredicateDepth  = errors.New("predicate depth budget exhausted")
	ErrRoleBudget      = errors.New("role budget exhausted")
	ErrPolicyMode      = errors.New("invalid policy mode")
	ErrPredicateColumn = errors.New("predicate column not found")
	ErrPredicateType   = errors.New("predicate type mismatch")
	ErrPredicateOp     = errors.New("unknown predicate operator")
	ErrNotCommitted    = errors.New("no committed policy generation")
	ErrBadSnapshot     = errors.New("malformed policy snapshot")
)

// PolicyConfig bounds the policies one table keeps. A non-positive bound means
// that dimension is not capped.
type PolicyConfig struct {
	MaxPoliciesPerTable int
	MaxPredicateDepth   int
	MaxRolesPerPolicy   int
}

// ColumnDef is one column of a table definition.
type ColumnDef struct {
	Name string
	Type string
}

// Row is one candidate row; every value is carried as text and converted by
// the declared column type.
type Row struct {
	ID     string
	Values map[string]string
}

// Predicate is one row predicate. A leaf carries Column, Op and Value; All and
// Any combine child predicates.
type Predicate struct {
	Column string
	Op     string
	Value  string
	All    []Predicate
	Any    []Predicate
}

// RowPolicy is one row level policy of a table.
type RowPolicy struct {
	PolicyID  string
	Table     string
	Roles     []string
	Modes     []string
	Predicate Predicate
}

// EvalResult is the visible row set of one query together with the generation
// it was evaluated against.
type EvalResult struct {
	Table      string
	Generation int
	Visible    []string
	Denied     bool
	Evaluated  int
}

// PolicyStats reports the current evaluator occupancy.
type PolicyStats struct {
	Tables      int
	Policies    int
	Generation  int
	Evaluations int
}

// RowPolicyEvaluator owns table definitions, draft policies and the committed
// policy generation.
type RowPolicyEvaluator struct {
	cfg PolicyConfig
	mu  sync.Mutex
}

// NewRowPolicyEvaluator builds an empty evaluator with the given bounds.
func NewRowPolicyEvaluator(cfg PolicyConfig) *RowPolicyEvaluator {
	return &RowPolicyEvaluator{cfg: cfg}
}

// Config returns the bounds the evaluator was built with.
func (e *RowPolicyEvaluator) Config() PolicyConfig {
	return e.cfg
}

// CreateTable registers one table definition in the draft.
func (e *RowPolicyEvaluator) CreateTable(table string, columns []ColumnDef) error {
	return errNotImplemented
}

// ReplaceTable replaces the column set of one table in the draft.
func (e *RowPolicyEvaluator) ReplaceTable(table string, columns []ColumnDef) error {
	return errNotImplemented
}

// AddPolicy registers one row policy in the draft.
func (e *RowPolicyEvaluator) AddPolicy(policy RowPolicy) error {
	return errNotImplemented
}

// RemovePolicy drops one policy from the draft.
func (e *RowPolicyEvaluator) RemovePolicy(policyID string) error {
	return errNotImplemented
}

// Commit publishes the draft as a new generation and returns the generation
// number.
func (e *RowPolicyEvaluator) Commit() (int, error) {
	return 0, errNotImplemented
}

// Evaluate returns the visible row set for one role set.
func (e *RowPolicyEvaluator) Evaluate(table string, roles []string, rows []Row) (EvalResult, error) {
	return EvalResult{}, errNotImplemented
}

// Policies returns the draft policies of one table ordered by policy
// identifier.
func (e *RowPolicyEvaluator) Policies(table string) []RowPolicy {
	return nil
}

// Stats reports the current evaluator occupancy.
func (e *RowPolicyEvaluator) Stats() PolicyStats {
	return PolicyStats{}
}

// Snapshot exports tables, policies, the committed generation and counters.
func (e *RowPolicyEvaluator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole evaluator state from a snapshot.
func (e *RowPolicyEvaluator) Restore(data []byte) error {
	return errNotImplemented
}
