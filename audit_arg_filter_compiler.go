package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while compiling audit rules and matching audit events.
var (
	ErrInvalidRule  = errors.New("invalid audit rule")
	ErrRuleExists   = errors.New("audit rule already exists")
	ErrRuleUnknown  = errors.New("audit rule unknown")
	ErrRuleBudget   = errors.New("audit rule budget exhausted")
	ErrFieldBudget  = errors.New("audit field budget exhausted")
	ErrInvalidEvent = errors.New("invalid audit event")
	ErrBadSnapshot  = errors.New("malformed audit rule snapshot")
)

// Rule actions ordered from strongest to weakest during arbitration.
const (
	ActionNever       = "never"
	ActionAlways      = "always"
	ActionConditional = "conditional"
)

// Field comparison operators accepted by a compiled rule.
const (
	OpEqual    = "eq"
	OpMask     = "mask"
	OpNotEqual = "ne"
)

// Architectures accepted by a compiled rule and a matching event.
const (
	ArchX8664 = "x86_64"
	ArchARM64 = "arm64"
)

// AuditConfig bounds the rule count, the comparisons carried by one rule and
// the arguments inspected by one match. A non-positive value means no bound.
type AuditConfig struct {
	MaxRules          int
	MaxFieldsPerRule  int
	MaxFieldsPerMatch int
}

// FieldCond is one field comparison inside a rule.
type FieldCond struct {
	Name  string
	Op    string
	Value uint64
}

// AuditRule is one compiled audit rule.
type AuditRule struct {
	ID      string
	Action  string
	Arch    string
	Syscall int
	Fields  []FieldCond
}

// ArgValue is one recorded system call argument.
type ArgValue struct {
	Value     uint64
	Truncated bool
}

// AuditEvent is one audited system call event.
type AuditEvent struct {
	Arch    string
	Syscall int
	Args    map[string]ArgValue
}

// RuleSetInfo describes the currently published rule set.
type RuleSetInfo struct {
	Generation int
	Rules      int
	Ready      bool
}

// MatchResult reports the arbitration outcome for one event.
type MatchResult struct {
	Matched    bool
	Action     string
	RuleID     string
	Missing    []string
	Generation int
}

// AuditStats reports compilation and matching counters.
type AuditStats struct {
	Generation int
	Rules      int
	Compiled   int
	Matches    int
	Misses     int
	Rejected   int
}

// AuditArgFilterCompiler owns the compiled audit rule set and its
// generation-bound matching snapshots.
type AuditArgFilterCompiler struct {
	cfg AuditConfig
	mu  sync.Mutex
}

// NewAuditArgFilterCompiler builds an empty compiler with no published rules.
func NewAuditArgFilterCompiler(cfg AuditConfig) *AuditArgFilterCompiler {
	return &AuditArgFilterCompiler{cfg: cfg}
}

// Config returns the bounds the compiler was built with.
func (c *AuditArgFilterCompiler) Config() AuditConfig {
	return c.cfg
}

// LoadRule compiles one rule and publishes it as the next generation.
func (c *AuditArgFilterCompiler) LoadRule(rule AuditRule) error {
	return errNotImplemented
}

// ReplaceRules compiles a whole rule list and publishes it atomically as the
// next generation. It returns the new generation.
func (c *AuditArgFilterCompiler) ReplaceRules(rules []AuditRule) (int, error) {
	return 0, errNotImplemented
}

// RemoveRule removes one rule and publishes the remaining set as a new
// generation.
func (c *AuditArgFilterCompiler) RemoveRule(ruleID string) error {
	return errNotImplemented
}

// Clear publishes an empty rule set as a new generation.
func (c *AuditArgFilterCompiler) Clear() error {
	return errNotImplemented
}

// Match arbitrates one event against exactly one rule set generation.
func (c *AuditArgFilterCompiler) Match(event AuditEvent) (MatchResult, error) {
	return MatchResult{}, errNotImplemented
}

// Generation returns the current rule set generation.
func (c *AuditArgFilterCompiler) Generation() int {
	return 0
}

// RuleSet describes the currently published rule set.
func (c *AuditArgFilterCompiler) RuleSet() RuleSetInfo {
	return RuleSetInfo{}
}

// Rules returns a copy of the published rules ordered by identifier.
func (c *AuditArgFilterCompiler) Rules() []AuditRule {
	return nil
}

// Explain returns one published rule by identifier.
func (c *AuditArgFilterCompiler) Explain(ruleID string) (AuditRule, bool) {
	return AuditRule{}, false
}

// Stats reports generations, rule counts and match counters.
func (c *AuditArgFilterCompiler) Stats() AuditStats {
	return AuditStats{}
}

// Snapshot exports the rule set, generation and counters.
func (c *AuditArgFilterCompiler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole compiler state from a snapshot.
func (c *AuditArgFilterCompiler) Restore(data []byte) error {
	return errNotImplemented
}
