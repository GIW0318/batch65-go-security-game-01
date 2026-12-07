package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Errors reported while building device access chains and adjudicating device
// opens.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrGroupExists     = errors.New("group already exists")
	ErrGroupNotFound   = errors.New("group not found")
	ErrRuleInvalid     = errors.New("invalid device access rule")
	ErrRuleBudget      = errors.New("rule budget exhausted")
	ErrWildcardBudget  = errors.New("wildcard budget exhausted")
	ErrDepthBudget     = errors.New("inheritance depth budget exhausted")
	ErrLoosenDenied    = errors.New("subgroup rule would loosen inherited denial")
	ErrReplaceSubgroup = errors.New("subgroup chains are append only")
	ErrBadSnapshot     = errors.New("malformed device access snapshot")
)

// Rule is one device access rule. Type is char, block or the wildcard "*".
// Major and Minor are device numbers or -1 for a whole segment wildcard.
type Rule struct {
	Type  string
	Major int
	Minor int
	Allow bool
}

// DeviceRef identifies one device open request.
type DeviceRef struct {
	Type  string
	Major int
	Minor int
}

// Decision is the result of one device open adjudication.
type Decision struct {
	Allowed    bool
	Matched    bool
	RuleIndex  int
	Generation int
}

// GroupInfo describes one access group and its inherited chain prefix.
type GroupInfo struct {
	GroupID    string
	Depth      int
	Rules      int
	Inherited  int
	Generation int
}

// AccessConfig carries chain and inheritance bounds. Non-positive values mean
// no bound.
type AccessConfig struct {
	MaxRulesPerChain int
	MaxInheritDepth  int
	MaxWildcards     int
}

// AccessStats reports groups, chains and open outcomes.
type AccessStats struct {
	Groups         int
	TotalRules     int
	Opens          int
	Allowed        int
	Denied         int
	DefaultDenials int
}

const (
	// wildcardSegment marks one whole device-number segment as a wildcard.
	wildcardSegment = -1

	snapshotMagic   = "gsb/batch65-go-safety-sys-04/device-access-rule-chain"
	snapshotVersion = 1
)

// groupState is the mutable state of one registered group. Chain is the
// complete ordered chain currently in effect for the group. Inherited is the
// length of the prefix copied from the parent chain when the subgroup was
// created as an inheritance snapshot.
type groupState struct {
	id         string
	depth      int
	chain      []Rule
	inherited  int
	generation int
}

// snapshotData is the serialized representation of the whole registry.
type snapshotData struct {
	Magic   string        `json:"magic"`
	Version int           `json:"version"`
	Order   []string      `json:"order"`
	Groups  []groupRecord `json:"groups"`
	Stats   AccessStats   `json:"stats"`
}

type groupRecord struct {
	ID         string `json:"id"`
	Depth      int    `json:"depth"`
	Chain      []Rule `json:"chain"`
	Inherited  int    `json:"inherited"`
	Generation int    `json:"generation"`
}

// DeviceAccessRuleChain owns access groups, their ordered rule chains and the
// generation used for each open decision.
type DeviceAccessRuleChain struct {
	cfg    AccessConfig
	mu     sync.Mutex
	order  []string
	groups map[string]*groupState
	stats  AccessStats
}

// NewDeviceAccessRuleChain builds an empty access chain registry.
func NewDeviceAccessRuleChain(cfg AccessConfig) *DeviceAccessRuleChain {
	return &DeviceAccessRuleChain{
		cfg:    cfg,
		groups: make(map[string]*groupState),
	}
}

// Config returns the bounds the registry was built with.
func (c *DeviceAccessRuleChain) Config() AccessConfig {
	return c.cfg
}

// CreateGroup registers one root access group with an empty chain.
func (c *DeviceAccessRuleChain) CreateGroup(groupID string) error {
	if isBlankID(groupID) {
		return ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.groups[groupID]; exists {
		return ErrGroupExists
	}
	c.groups[groupID] = &groupState{
		id:         groupID,
		depth:      0,
		chain:      []Rule{},
		generation: 1,
	}
	c.order = append(c.order, groupID)
	return nil
}

// CreateSubgroup registers a subgroup whose chain is an immutable snapshot of
// the parent chain at creation time.
func (c *DeviceAccessRuleChain) CreateSubgroup(parentGroupID, groupID string) error {
	if isBlankID(groupID) {
		return ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	parent, ok := c.groups[parentGroupID]
	if !ok {
		return ErrGroupNotFound
	}
	if _, exists := c.groups[groupID]; exists {
		return ErrGroupExists
	}

	newDepth := parent.depth + 1
	if c.cfg.MaxInheritDepth > 0 && newDepth > c.cfg.MaxInheritDepth {
		return ErrDepthBudget
	}

	snapshot := cloneRules(parent.chain)
	c.groups[groupID] = &groupState{
		id:         groupID,
		depth:      newDepth,
		chain:      snapshot,
		inherited:  len(snapshot),
		generation: 1,
	}
	c.order = append(c.order, groupID)
	return nil
}

// AppendRule appends one rule to the end of a group chain and returns its
// index.
func (c *DeviceAccessRuleChain) AppendRule(groupID string, rule Rule) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	group, ok := c.groups[groupID]
	if !ok {
		return 0, ErrGroupNotFound
	}
	if !validRule(rule) {
		return 0, ErrRuleInvalid
	}
	if c.cfg.MaxRulesPerChain > 0 && len(group.chain) >= c.cfg.MaxRulesPerChain {
		return 0, ErrRuleBudget
	}
	if isWildcardRule(rule) && c.cfg.MaxWildcards > 0 &&
		countWildcardRules(group.chain) >= c.cfg.MaxWildcards {
		return 0, ErrWildcardBudget
	}
	if group.depth > 0 && rule.Allow && c.intersectsInheritedDenial(group, rule) {
		return 0, ErrLoosenDenied
	}

	index := len(group.chain)
	group.chain = append(group.chain, rule)
	return index, nil
}

// ReplaceChain replaces the whole chain of a root group and returns the new
// generation. Subgroup chains are append only.
func (c *DeviceAccessRuleChain) ReplaceChain(groupID string, rules []Rule) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	group, ok := c.groups[groupID]
	if !ok {
		return 0, ErrGroupNotFound
	}
	if group.depth != 0 {
		return 0, ErrReplaceSubgroup
	}
	for _, rule := range rules {
		if !validRule(rule) {
			return 0, ErrRuleInvalid
		}
	}
	if c.cfg.MaxRulesPerChain > 0 && len(rules) > c.cfg.MaxRulesPerChain {
		return 0, ErrRuleBudget
	}
	if c.cfg.MaxWildcards > 0 && countWildcardRules(rules) > c.cfg.MaxWildcards {
		return 0, ErrWildcardBudget
	}

	// Publish a fresh slice and bump the generation in one critical section;
	// in-flight opens either captured the old complete chain or read this one.
	group.chain = cloneRules(rules)
	group.generation++
	return group.generation, nil
}

// Rules returns a copy of the current chain and its generation.
func (c *DeviceAccessRuleChain) Rules(groupID string) ([]Rule, int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	group, ok := c.groups[groupID]
	if !ok {
		return nil, 0, false
	}
	return cloneRules(group.chain), group.generation, true
}

// GroupInfo returns the depth, chain size and generation of one group.
func (c *DeviceAccessRuleChain) GroupInfo(groupID string) (GroupInfo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	group, ok := c.groups[groupID]
	if !ok {
		return GroupInfo{}, false
	}
	return GroupInfo{
		GroupID:    group.id,
		Depth:      group.depth,
		Rules:      len(group.chain),
		Inherited:  group.inherited,
		Generation: group.generation,
	}, true
}

// Groups returns registered group identifiers in creation order.
func (c *DeviceAccessRuleChain) Groups() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.order...)
}

// Open adjudicates one device open against the current chain generation. The
// whole scan runs while the registry lock is held, so replacement and
// adjudication never interleave and one open always uses one generation.
func (c *DeviceAccessRuleChain) Open(groupID string, dev DeviceRef) (Decision, error) {
	if !validDevice(dev) {
		return Decision{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	group, ok := c.groups[groupID]
	if !ok {
		return Decision{}, ErrGroupNotFound
	}

	decision := adjudicate(group.chain, group.generation, dev)

	c.stats.Opens++
	if decision.Allowed {
		c.stats.Allowed++
	} else {
		c.stats.Denied++
		if !decision.Matched {
			c.stats.DefaultDenials++
		}
	}
	return decision, nil
}

// Stats reports groups, total rules and open outcomes.
func (c *DeviceAccessRuleChain) Stats() AccessStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lockedStats()
}

func (c *DeviceAccessRuleChain) lockedStats() AccessStats {
	stats := c.stats
	stats.Groups = len(c.order)
	totalRules := 0
	for _, groupID := range c.order {
		totalRules += len(c.groups[groupID].chain)
	}
	stats.TotalRules = totalRules
	return stats
}

// Snapshot exports groups, inheritance depth and boundaries, chains,
// generations and cumulative counters.
func (c *DeviceAccessRuleChain) Snapshot() ([]byte, error) {
	c.mu.Lock()
	snapshot := snapshotData{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Order:   append([]string(nil), c.order...),
		Stats:   c.lockedStats(),
	}
	for _, groupID := range c.order {
		group := c.groups[groupID]
		snapshot.Groups = append(snapshot.Groups, groupRecord{
			ID:         group.id,
			Depth:      group.depth,
			Chain:      cloneRules(group.chain),
			Inherited:  group.inherited,
			Generation: group.generation,
		})
	}
	c.mu.Unlock()

	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole registry state from a snapshot. The payload is
// fully decoded and validated before the live state is touched, so a bad
// payload leaves the current registry unchanged.
func (c *DeviceAccessRuleChain) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&snapshot); err != nil {
		return ErrBadSnapshot
	}

	groups := make(map[string]*groupState, len(snapshot.Groups))
	for _, record := range snapshot.Groups {
		groups[record.ID] = &groupState{
			id:         record.ID,
			depth:      record.Depth,
			chain:      cloneRules(record.Chain),
			inherited:  record.Inherited,
			generation: record.Generation,
		}
	}
	order := append([]string(nil), snapshot.Order...)

	c.mu.Lock()
	c.groups = groups
	c.order = order
	c.stats = snapshot.Stats
	c.mu.Unlock()
	return nil
}

func isBlankID(id string) bool {
	return strings.TrimSpace(id) == ""
}

func validRule(rule Rule) bool {
	return validRuleType(rule.Type) && validSegment(rule.Major) && validSegment(rule.Minor)
}

func validRuleType(ruleType string) bool {
	return ruleType == "char" || ruleType == "block" || ruleType == "*"
}

// validSegment accepts a non-negative device number or the -1 whole-segment
// wildcard; every other negative value is invalid.
func validSegment(value int) bool {
	return value >= 0 || value == wildcardSegment
}

func validDevice(dev DeviceRef) bool {
	return (dev.Type == "char" || dev.Type == "block") && dev.Major >= 0 && dev.Minor >= 0
}

func cloneRules(rules []Rule) []Rule {
	cloned := make([]Rule, len(rules))
	copy(cloned, rules)
	return cloned
}

func isWildcardRule(rule Rule) bool {
	return rule.Type == "*" || rule.Major == wildcardSegment || rule.Minor == wildcardSegment
}

// countWildcardRules counts chain entries that contain at least one
// whole-segment wildcard.
func countWildcardRules(rules []Rule) int {
	count := 0
	for _, rule := range rules {
		if isWildcardRule(rule) {
			count++
		}
	}
	return count
}

// ruleMatches reports whether one rule covers the device. Wildcards apply to a
// whole segment only; there is no prefix or range matching.
func ruleMatches(rule Rule, dev DeviceRef) bool {
	if rule.Type != "*" && rule.Type != dev.Type {
		return false
	}
	if rule.Major != wildcardSegment && rule.Major != dev.Major {
		return false
	}
	if rule.Minor != wildcardSegment && rule.Minor != dev.Minor {
		return false
	}
	return true
}

// adjudicate scans the chain from head to tail and keeps the last matching
// rule. With no match it returns the zero-value default denial (Matched and
// Allowed false, RuleIndex 0).
func adjudicate(rules []Rule, generation int, dev DeviceRef) Decision {
	decision := Decision{Generation: generation}
	for index := range rules {
		if ruleMatches(rules[index], dev) {
			decision.Matched = true
			decision.RuleIndex = index
			decision.Allowed = rules[index].Allow
		}
	}
	return decision
}

// intersectsInheritedDenial reports whether the proposed allow rule's device
// set overlaps any denial captured in the group's inherited snapshot prefix.
func (c *DeviceAccessRuleChain) intersectsInheritedDenial(group *groupState, proposed Rule) bool {
	boundary := group.inherited
	if boundary > len(group.chain) {
		boundary = len(group.chain)
	}
	for _, inherited := range group.chain[:boundary] {
		if inherited.Allow {
			continue
		}
		if rulesOverlap(proposed, inherited) {
			return true
		}
	}
	return false
}

// rulesOverlap reports whether the device sets of two rules intersect. Each
// segment overlaps when the values are equal or at least one side is a
// whole-segment wildcard.
func rulesOverlap(a, b Rule) bool {
	return typeSegmentsOverlap(a.Type, b.Type) &&
		numberSegmentsOverlap(a.Major, b.Major) &&
		numberSegmentsOverlap(a.Minor, b.Minor)
}

func typeSegmentsOverlap(a, b string) bool {
	return a == "*" || b == "*" || a == b
}

func numberSegmentsOverlap(a, b int) bool {
	return a == wildcardSegment || b == wildcardSegment || a == b
}

func validateSnapshot(snapshot *snapshotData) error {
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return errors.New("unrecognized snapshot format")
	}
	if len(snapshot.Order) != len(snapshot.Groups) {
		return errors.New("snapshot order/group count mismatch")
	}

	ordered := make(map[string]bool, len(snapshot.Order))
	for _, id := range snapshot.Order {
		if isBlankID(id) || ordered[id] {
			return errors.New("invalid snapshot group order")
		}
		ordered[id] = true
	}

	seen := make(map[string]bool, len(snapshot.Groups))
	for _, record := range snapshot.Groups {
		if isBlankID(record.ID) || seen[record.ID] {
			return errors.New("invalid snapshot group id")
		}
		seen[record.ID] = true
		if !ordered[record.ID] {
			return errors.New("snapshot group missing from order")
		}
		if record.Depth < 0 || record.Generation < 1 {
			return errors.New("invalid snapshot group metadata")
		}
		if record.Inherited < 0 || record.Inherited > len(record.Chain) {
			return errors.New("invalid inheritance boundary")
		}
		if record.Depth == 0 && record.Inherited != 0 {
			return errors.New("root group must have no inheritance prefix")
		}
		for _, rule := range record.Chain {
			if !validRule(rule) {
				return errors.New("invalid rule inside snapshot")
			}
		}
	}

	stats := snapshot.Stats
	if stats.Groups < 0 || stats.TotalRules < 0 || stats.Opens < 0 ||
		stats.Allowed < 0 || stats.Denied < 0 || stats.DefaultDenials < 0 {
		return errors.New("negative snapshot counters")
	}
	return nil
}
