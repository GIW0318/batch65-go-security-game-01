package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// DeviceAccessRuleChain owns access groups, their ordered rule chains and the
// generation used for each open decision.
type DeviceAccessRuleChain struct {
	cfg AccessConfig
	mu  sync.Mutex
}

// NewDeviceAccessRuleChain builds an empty access chain registry.
func NewDeviceAccessRuleChain(cfg AccessConfig) *DeviceAccessRuleChain {
	return &DeviceAccessRuleChain{cfg: cfg}
}

// Config returns the bounds the registry was built with.
func (c *DeviceAccessRuleChain) Config() AccessConfig {
	return c.cfg
}

// CreateGroup registers one root access group with an empty chain.
func (c *DeviceAccessRuleChain) CreateGroup(groupID string) error {
	return errNotImplemented
}

// CreateSubgroup registers a subgroup whose chain is a snapshot of the parent
// chain at creation time.
func (c *DeviceAccessRuleChain) CreateSubgroup(parentGroupID, groupID string) error {
	return errNotImplemented
}

// AppendRule appends one rule to the end of a group chain and returns its
// index.
func (c *DeviceAccessRuleChain) AppendRule(groupID string, rule Rule) (int, error) {
	return 0, errNotImplemented
}

// ReplaceChain replaces the whole chain of a root group and returns the new
// generation.
func (c *DeviceAccessRuleChain) ReplaceChain(groupID string, rules []Rule) (int, error) {
	return 0, errNotImplemented
}

// Rules returns a copy of the current chain and its generation.
func (c *DeviceAccessRuleChain) Rules(groupID string) ([]Rule, int, bool) {
	return nil, 0, false
}

// GroupInfo returns the depth, chain size and generation of one group.
func (c *DeviceAccessRuleChain) GroupInfo(groupID string) (GroupInfo, bool) {
	return GroupInfo{}, false
}

// Groups returns registered group identifiers in creation order.
func (c *DeviceAccessRuleChain) Groups() []string {
	return nil
}

// Open adjudicates one device open against the current chain generation.
func (c *DeviceAccessRuleChain) Open(groupID string, dev DeviceRef) (Decision, error) {
	return Decision{}, errNotImplemented
}

// Stats reports groups, total rules and open outcomes.
func (c *DeviceAccessRuleChain) Stats() AccessStats {
	return AccessStats{}
}

// Snapshot exports groups, chains, inheritance boundaries and counters.
func (c *DeviceAccessRuleChain) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole registry state from a snapshot.
func (c *DeviceAccessRuleChain) Restore(data []byte) error {
	return errNotImplemented
}
