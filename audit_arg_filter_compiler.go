package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"sync/atomic"
)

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

	// mu protects cfg, generation and current. Rules inside a snapshot are
	// never mutated after publication, so matches may use a captured snapshot
	// without holding the lock.
	mu         sync.RWMutex
	generation int
	current    *ruleSnapshot

	compiled atomic.Int64
	matches  atomic.Int64
	misses   atomic.Int64
	rejected atomic.Int64
}

// ruleSnapshot is one immutable, generation-bound view of the rule set.
type ruleSnapshot struct {
	generation int
	rules      []compiledRule
}

// compiledRule is a validated copy of an audit rule. Fields are copied so
// callers cannot mutate the published rule set through their input values.
type compiledRule struct {
	rule AuditRule
}

const snapshotVersion = 1

// NewAuditArgFilterCompiler builds an empty compiler with no published rules.
func NewAuditArgFilterCompiler(cfg AuditConfig) *AuditArgFilterCompiler {
	return &AuditArgFilterCompiler{cfg: cfg}
}

// Config returns the bounds the compiler was built with.
func (c *AuditArgFilterCompiler) Config() AuditConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

func validAction(action string) bool {
	switch action {
	case ActionNever, ActionAlways, ActionConditional:
		return true
	default:
		return false
	}
}

func validArch(arch string) bool {
	switch arch {
	case ArchX8664, ArchARM64:
		return true
	default:
		return false
	}
}

func validOp(op string) bool {
	switch op {
	case OpEqual, OpMask, OpNotEqual:
		return true
	default:
		return false
	}
}

func actionRank(action string) int {
	switch action {
	case ActionNever:
		return 0
	case ActionAlways:
		return 1
	case ActionConditional:
		return 2
	default:
		return 3
	}
}

// compileRule validates and copies one rule. The returned rule owns its field
// slice, so later caller mutations cannot affect published state.
func compileRule(cfg AuditConfig, rule AuditRule) (compiledRule, error) {
	if rule.ID == "" || !validAction(rule.Action) || !validArch(rule.Arch) || rule.Syscall < 0 {
		return compiledRule{}, ErrInvalidRule
	}
	if cfg.MaxFieldsPerRule > 0 && len(rule.Fields) > cfg.MaxFieldsPerRule {
		return compiledRule{}, ErrFieldBudget
	}

	var fields []FieldCond
	if rule.Fields != nil {
		fields = make([]FieldCond, len(rule.Fields))
	}
	seen := make(map[string]struct{}, len(rule.Fields))
	for i, field := range rule.Fields {
		if field.Name == "" || !validOp(field.Op) {
			return compiledRule{}, ErrInvalidRule
		}
		if _, ok := seen[field.Name]; ok {
			return compiledRule{}, ErrInvalidRule
		}
		seen[field.Name] = struct{}{}
		fields[i] = field
	}

	rule.Fields = fields
	return compiledRule{rule: rule}, nil
}

func sortCompiledRules(rules []compiledRule) {
	sort.Slice(rules, func(i, j int) bool { return rules[i].rule.ID < rules[j].rule.ID })
}

// compileRuleSet compiles a complete replacement set. It performs no mutation
// of compiler state, which lets callers reject the whole set atomically.
func compileRuleSet(cfg AuditConfig, rules []AuditRule) ([]compiledRule, error) {
	if cfg.MaxRules > 0 && len(rules) > cfg.MaxRules {
		return nil, ErrRuleBudget
	}

	out := make([]compiledRule, 0, len(rules))
	seen := make(map[string]struct{}, len(rules))
	for _, rule := range rules {
		if _, ok := seen[rule.ID]; ok {
			return nil, ErrRuleExists
		}
		compiled, err := compileRule(cfg, rule)
		if err != nil {
			return nil, err
		}
		seen[rule.ID] = struct{}{}
		out = append(out, compiled)
	}
	sortCompiledRules(out)
	return out, nil
}

func copyRule(rule AuditRule) AuditRule {
	if rule.Fields != nil {
		fields := make([]FieldCond, len(rule.Fields))
		copy(fields, rule.Fields)
		rule.Fields = fields
	}
	return rule
}

// publishLocked installs a complete new rule set and advances the generation
// exactly once. The caller must hold c.mu for writing.
func (c *AuditArgFilterCompiler) publishLocked(rules []compiledRule, compiledDelta int) int {
	c.generation++
	next := &ruleSnapshot{generation: c.generation, rules: rules}
	c.current = next
	if compiledDelta > 0 {
		c.compiled.Add(int64(compiledDelta))
	}
	return c.generation
}

// LoadRule compiles one rule and publishes it as the next generation.
func (c *AuditArgFilterCompiler) LoadRule(rule AuditRule) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	compiled, err := compileRule(c.cfg, rule)
	if err != nil {
		c.rejected.Add(1)
		return err
	}

	var live []compiledRule
	if c.current != nil {
		live = c.current.rules
	}
	for _, existing := range live {
		if existing.rule.ID == rule.ID {
			c.rejected.Add(1)
			return ErrRuleExists
		}
	}
	if c.cfg.MaxRules > 0 && len(live) >= c.cfg.MaxRules {
		c.rejected.Add(1)
		return ErrRuleBudget
	}

	next := make([]compiledRule, 0, len(live)+1)
	next = append(next, live...)
	next = append(next, compiled)
	sortCompiledRules(next)
	c.publishLocked(next, 1)
	return nil
}

// ReplaceRules compiles a whole rule list and publishes it atomically as the
// next generation. It returns the new generation.
func (c *AuditArgFilterCompiler) ReplaceRules(rules []AuditRule) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	compiled, err := compileRuleSet(c.cfg, rules)
	if err != nil {
		c.rejected.Add(1)
		return 0, err
	}
	gen := c.publishLocked(compiled, len(compiled))
	return gen, nil
}

// RemoveRule removes one rule and publishes the remaining set as a new
// generation.
func (c *AuditArgFilterCompiler) RemoveRule(ruleID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	var live []compiledRule
	if c.current != nil {
		live = c.current.rules
	}
	found := false
	next := make([]compiledRule, 0, len(live))
	for _, rule := range live {
		if rule.rule.ID == ruleID {
			found = true
			continue
		}
		next = append(next, rule)
	}
	if !found {
		c.rejected.Add(1)
		return ErrRuleUnknown
	}
	c.publishLocked(next, 0)
	return nil
}

// Clear publishes an empty rule set as a new generation.
func (c *AuditArgFilterCompiler) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.publishLocked(nil, 0)
	return nil
}

// Match arbitrates one event against exactly one rule set generation.
func (c *AuditArgFilterCompiler) Match(event AuditEvent) (MatchResult, error) {
	if !validArch(event.Arch) || event.Syscall < 0 {
		c.rejected.Add(1)
		return MatchResult{}, ErrInvalidEvent
	}

	c.mu.RLock()
	snapshot := c.current
	maxFields := c.cfg.MaxFieldsPerMatch
	c.mu.RUnlock()

	if maxFields > 0 && len(event.Args) > maxFields {
		c.rejected.Add(1)
		return MatchResult{}, ErrFieldBudget
	}

	result := MatchResult{}
	if snapshot != nil {
		result.Generation = snapshot.generation
	}

	missingSet := make(map[string]struct{})
	var best *compiledRule
	for i := 0; snapshot != nil && i < len(snapshot.rules); i++ {
		rule := &snapshot.rules[i]
		if rule.rule.Arch != event.Arch || rule.rule.Syscall != event.Syscall {
			continue
		}

		ruleMatched := true
		for _, field := range rule.rule.Fields {
			arg, ok := event.Args[field.Name]
			if !ok {
				missingSet[field.Name] = struct{}{}
				ruleMatched = false
				continue
			}
			switch field.Op {
			case OpEqual:
				if arg.Value != field.Value {
					ruleMatched = false
				}
			case OpMask:
				if arg.Value&field.Value != field.Value {
					ruleMatched = false
				}
			case OpNotEqual:
				if arg.Value == field.Value {
					ruleMatched = false
				}
			}
		}
		if !ruleMatched {
			continue
		}

		if best == nil {
			best = rule
			continue
		}
		bestRank := actionRank(best.rule.Action)
		ruleRank := actionRank(rule.rule.Action)
		if ruleRank < bestRank || (ruleRank == bestRank && rule.rule.ID < best.rule.ID) {
			best = rule
		}
	}

	if len(missingSet) > 0 {
		result.Missing = make([]string, 0, len(missingSet))
		for name := range missingSet {
			result.Missing = append(result.Missing, name)
		}
		sort.Strings(result.Missing)
	}

	if best == nil {
		c.misses.Add(1)
		return result, nil
	}

	result.Matched = true
	result.Action = best.rule.Action
	result.RuleID = best.rule.ID
	c.matches.Add(1)
	return result, nil
}

// Generation returns the current rule set generation.
func (c *AuditArgFilterCompiler) Generation() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.generation
}

// RuleSet describes the currently published rule set.
func (c *AuditArgFilterCompiler) RuleSet() RuleSetInfo {
	c.mu.RLock()
	defer c.mu.RUnlock()
	info := RuleSetInfo{Generation: c.generation}
	if c.current != nil {
		info.Rules = len(c.current.rules)
		info.Ready = true
	}
	return info
}

// Rules returns a copy of the published rules ordered by identifier.
func (c *AuditArgFilterCompiler) Rules() []AuditRule {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.current == nil || len(c.current.rules) == 0 {
		return nil
	}
	out := make([]AuditRule, len(c.current.rules))
	for i, rule := range c.current.rules {
		out[i] = copyRule(rule.rule)
	}
	return out
}

// Explain returns one published rule by identifier.
func (c *AuditArgFilterCompiler) Explain(ruleID string) (AuditRule, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.current == nil {
		return AuditRule{}, false
	}
	for _, rule := range c.current.rules {
		if rule.rule.ID == ruleID {
			return copyRule(rule.rule), true
		}
	}
	return AuditRule{}, false
}

// Stats reports generations, rule counts and match counters.
func (c *AuditArgFilterCompiler) Stats() AuditStats {
	c.mu.RLock()
	rules := 0
	if c.current != nil {
		rules = len(c.current.rules)
	}
	generation := c.generation
	c.mu.RUnlock()
	return AuditStats{
		Generation: generation,
		Rules:      rules,
		Compiled:   int(c.compiled.Load()),
		Matches:    int(c.matches.Load()),
		Misses:     int(c.misses.Load()),
		Rejected:   int(c.rejected.Load()),
	}
}

type snapshotPayload struct {
	Version    int         `json:"version"`
	Config     AuditConfig `json:"config"`
	Generation int         `json:"generation"`
	Published  bool        `json:"published"`
	Rules      []AuditRule `json:"rules"`
	Compiled   int         `json:"compiled"`
	Matches    int         `json:"matches"`
	Misses     int         `json:"misses"`
	Rejected   int         `json:"rejected"`
}

// Snapshot exports the rule set, generation and counters.
func (c *AuditArgFilterCompiler) Snapshot() ([]byte, error) {
	c.mu.RLock()
	payload := snapshotPayload{
		Version:    snapshotVersion,
		Config:     c.cfg,
		Generation: c.generation,
		Compiled:   int(c.compiled.Load()),
		Matches:    int(c.matches.Load()),
		Misses:     int(c.misses.Load()),
		Rejected:   int(c.rejected.Load()),
	}
	if c.current != nil {
		payload.Published = true
		payload.Rules = make([]AuditRule, len(c.current.rules))
		for i, rule := range c.current.rules {
			payload.Rules[i] = copyRule(rule.rule)
		}
	}
	c.mu.RUnlock()

	return json.Marshal(payload)
}

// Restore replaces the whole compiler state from a snapshot.
func (c *AuditArgFilterCompiler) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion || payload.Generation < 0 ||
		payload.Compiled < 0 || payload.Matches < 0 || payload.Misses < 0 || payload.Rejected < 0 {
		return ErrBadSnapshot
	}

	compiled, err := compileRuleSet(payload.Config, payload.Rules)
	if err != nil {
		return ErrBadSnapshot
	}
	if !payload.Published && len(compiled) != 0 {
		return ErrBadSnapshot
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = payload.Config
	c.generation = payload.Generation
	if payload.Published {
		c.current = &ruleSnapshot{generation: payload.Generation, rules: compiled}
	} else {
		c.current = nil
	}
	c.compiled.Store(int64(payload.Compiled))
	c.matches.Store(int64(payload.Matches))
	c.misses.Store(int64(payload.Misses))
	c.rejected.Store(int64(payload.Rejected))
	return nil
}
