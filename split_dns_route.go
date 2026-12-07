package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Route destinations used by split DNS rules and configuration.
const (
	DestinationTunnel = "tunnel"
	DestinationBypass = "bypass"
)

// Errors reported while registering split DNS rules and resolving queries.
var (
	ErrInvalidRule    = errors.New("invalid route rule")
	ErrRuleExists     = errors.New("route rule already exists")
	ErrRuleNotFound   = errors.New("route rule not found")
	ErrRuleBudget     = errors.New("route rule budget exhausted")
	ErrInvalidConfig  = errors.New("invalid route configuration")
	ErrAmbiguousMatch = errors.New("ambiguous route match")
	ErrTunnelLeak     = errors.New("bypass query carries tunnel identity")
	ErrInvalidQuery   = errors.New("invalid query")
	ErrBadSnapshot    = errors.New("malformed route snapshot")
)

// RouteConfig carries the default destination, the resolver addresses of the
// two paths and the rule bound.
type RouteConfig struct {
	DefaultDestination string
	TunnelResolver     string
	BypassResolver     string
	MaxRules           int
}

// RouteRule is one exact-name or suffix rule. Priority is display-only and
// never takes part in matching.
type RouteRule struct {
	RuleID      string
	Name        string
	Suffix      bool
	Destination string
	Priority    int
}

// Query is one name resolution request. TunnelMarker and ResolverAddr carry
// whatever the caller attached and are checked for bypass leakage.
type Query struct {
	QueryID      string
	Name         string
	TunnelMarker string
	ResolverAddr string
}

// MatchResult is the rule-only outcome for one name.
type MatchResult struct {
	Name        string
	Destination string
	MatchedRule string
	Specificity int
}

// Decision is the full outcome of one query including the resolver address.
type Decision struct {
	QueryID        string
	NormalizedName string
	Destination    string
	MatchedRule    string
	Specificity    int
	Resolver       string
}

// RouteStats reports rule occupancy and resolution counters.
type RouteStats struct {
	Rules            int
	TunnelRules      int
	BypassRules      int
	Queries          int
	TunnelQueries    int
	BypassQueries    int
	RejectedLeaks    int
	AmbiguousMatches int
}

// SplitDnsRoute owns the split rule set and routes queries to the tunnel or
// bypass resolver.
type SplitDnsRoute struct {
	cfg RouteConfig
	mu  sync.Mutex
}

// NewSplitDnsRoute builds an empty rule set with the given configuration.
func NewSplitDnsRoute(cfg RouteConfig) *SplitDnsRoute {
	return &SplitDnsRoute{cfg: cfg}
}

// Config returns the route configuration the set was built with.
func (r *SplitDnsRoute) Config() RouteConfig {
	return r.cfg
}

// SetDefaultDestination replaces the destination used when no rule matches.
func (r *SplitDnsRoute) SetDefaultDestination(dest string) error {
	return errNotImplemented
}

// AddRule registers one exact-name or suffix rule.
func (r *SplitDnsRoute) AddRule(rule RouteRule) error {
	return errNotImplemented
}

// RemoveRule removes one rule by identifier.
func (r *SplitDnsRoute) RemoveRule(ruleID string) error {
	return errNotImplemented
}

// Rule returns one registered rule.
func (r *SplitDnsRoute) Rule(ruleID string) (RouteRule, bool) {
	return RouteRule{}, false
}

// Rules returns every registered rule ordered by rule identifier.
func (r *SplitDnsRoute) Rules() []RouteRule {
	return nil
}

// Match resolves the destination of one name without touching a resolver.
func (r *SplitDnsRoute) Match(name string) (MatchResult, error) {
	return MatchResult{}, errNotImplemented
}

// Resolve routes one query and rejects bypass queries that carry tunnel
// identity.
func (r *SplitDnsRoute) Resolve(query Query) (Decision, error) {
	return Decision{}, errNotImplemented
}

// Stats reports rule occupancy and resolution counters.
func (r *SplitDnsRoute) Stats() RouteStats {
	return RouteStats{}
}

// Snapshot exports rules, the default destination and counters.
func (r *SplitDnsRoute) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole route state from a snapshot.
func (r *SplitDnsRoute) Restore(data []byte) error {
	return errNotImplemented
}
