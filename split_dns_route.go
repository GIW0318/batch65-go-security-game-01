package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Route destinations used by split DNS rules and configuration.
const (
	DestinationTunnel = "tunnel"
	DestinationBypass = "bypass"
)

const snapshotFormat = "gsb/batch65-go-safety-net-09/split-dns-route/v1"

const snapshotVersion = 1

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

type snapshotPayload struct {
	Format  string      `json:"format"`
	Version int         `json:"version"`
	Config  RouteConfig `json:"config"`
	Rules   []RouteRule `json:"rules"`
	Stats   RouteStats  `json:"stats"`
}

// SplitDnsRoute owns the split rule set and routes queries to the tunnel or
// bypass resolver.
type SplitDnsRoute struct {
	cfg   RouteConfig
	rules map[string]RouteRule
	stats RouteStats
	mu    sync.Mutex
}

// NewSplitDnsRoute builds an empty rule set with the given configuration.
func NewSplitDnsRoute(cfg RouteConfig) *SplitDnsRoute {
	return &SplitDnsRoute{
		cfg:   cfg,
		rules: make(map[string]RouteRule),
	}
}

// Config returns the route configuration the set was built with.
func (r *SplitDnsRoute) Config() RouteConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// SetDefaultDestination replaces the destination used when no rule matches.
func (r *SplitDnsRoute) SetDefaultDestination(dest string) error {
	if dest != DestinationTunnel && dest != DestinationBypass {
		return ErrInvalidConfig
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg.DefaultDestination = dest
	return nil
}

// AddRule registers one exact-name or suffix rule.
func (r *SplitDnsRoute) AddRule(rule RouteRule) error {
	if err := validateRule(rule); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rules == nil {
		r.rules = make(map[string]RouteRule)
	}
	if _, exists := r.rules[rule.RuleID]; exists {
		return ErrRuleExists
	}
	if r.cfg.MaxRules > 0 && len(r.rules) >= r.cfg.MaxRules {
		return ErrRuleBudget
	}

	r.rules[rule.RuleID] = rule
	r.refreshRuleStatsLocked()
	return nil
}

// RemoveRule removes one rule by identifier.
func (r *SplitDnsRoute) RemoveRule(ruleID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.rules[ruleID]; !exists {
		return ErrRuleNotFound
	}
	delete(r.rules, ruleID)
	r.refreshRuleStatsLocked()
	return nil
}

// Rule returns one registered rule.
func (r *SplitDnsRoute) Rule(ruleID string) (RouteRule, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rule, ok := r.rules[ruleID]
	return rule, ok
}

// Rules returns every registered rule ordered by rule identifier.
func (r *SplitDnsRoute) Rules() []RouteRule {
	r.mu.Lock()
	defer r.mu.Unlock()

	rules := make([]RouteRule, 0, len(r.rules))
	for _, rule := range r.rules {
		rules = append(rules, rule)
	}
	sort.Slice(rules, func(i, j int) bool {
		return rules[i].RuleID < rules[j].RuleID
	})
	return rules
}

// Match resolves the destination of one name without touching a resolver.
func (r *SplitDnsRoute) Match(name string) (MatchResult, error) {
	normalized, ok := normalizeDomain(name)
	if !ok {
		return MatchResult{}, ErrInvalidQuery
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	return r.matchNormalizedLocked(normalized)
}

// Resolve routes one query and rejects bypass queries that carry tunnel
// identity.
func (r *SplitDnsRoute) Resolve(query Query) (Decision, error) {
	if strings.TrimSpace(query.QueryID) == "" {
		return Decision{}, ErrInvalidQuery
	}
	normalized, ok := normalizeDomain(query.Name)
	if !ok {
		return Decision{}, ErrInvalidQuery
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	match, err := r.matchNormalizedLocked(normalized)
	if err != nil {
		return Decision{}, err
	}

	var resolver string
	switch match.Destination {
	case DestinationTunnel:
		resolver = r.cfg.TunnelResolver
	case DestinationBypass:
		if r.bypassCarriesTunnelIdentityLocked(query) {
			r.stats.RejectedLeaks++
			return Decision{}, ErrTunnelLeak
		}
		resolver = r.cfg.BypassResolver
	default:
		return Decision{}, ErrInvalidConfig
	}

	decision := Decision{
		QueryID:        query.QueryID,
		NormalizedName: normalized,
		Destination:    match.Destination,
		MatchedRule:    match.MatchedRule,
		Specificity:    match.Specificity,
		Resolver:       resolver,
	}

	r.stats.Queries++
	switch match.Destination {
	case DestinationTunnel:
		r.stats.TunnelQueries++
	case DestinationBypass:
		r.stats.BypassQueries++
	}
	return decision, nil
}

// Stats reports rule occupancy and resolution counters.
func (r *SplitDnsRoute) Stats() RouteStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

// Snapshot exports rules, the default destination and counters.
func (r *SplitDnsRoute) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rules := make([]RouteRule, 0, len(r.rules))
	for _, rule := range r.rules {
		rules = append(rules, rule)
	}
	sort.Slice(rules, func(i, j int) bool {
		return rules[i].RuleID < rules[j].RuleID
	})

	payload := snapshotPayload{
		Format:  snapshotFormat,
		Version: snapshotVersion,
		Config:  r.cfg,
		Rules:   rules,
		Stats:   r.stats,
	}
	return json.Marshal(payload)
}

// Restore replaces the whole route state from a snapshot.
func (r *SplitDnsRoute) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if !validSnapshotConfig(payload.Config) || !validSnapshotStats(payload.Stats) {
		return ErrBadSnapshot
	}

	rules := make(map[string]RouteRule, len(payload.Rules))
	for _, rule := range payload.Rules {
		if err := validateRule(rule); err != nil {
			return ErrBadSnapshot
		}
		if _, exists := rules[rule.RuleID]; exists {
			return ErrBadSnapshot
		}
		rules[rule.RuleID] = rule
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = payload.Config
	r.rules = rules
	r.stats = payload.Stats
	r.refreshRuleStatsLocked()
	return nil
}

func validateRule(rule RouteRule) error {
	if strings.TrimSpace(rule.RuleID) == "" || strings.TrimSpace(rule.Name) == "" {
		return ErrInvalidRule
	}
	if rule.Destination != DestinationTunnel && rule.Destination != DestinationBypass {
		return ErrInvalidRule
	}
	if rule.Suffix && strings.HasPrefix(strings.TrimSpace(rule.Name), ".") {
		return ErrInvalidRule
	}
	return nil
}

func normalizeDomain(name string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" {
		return "", false
	}
	normalized = strings.TrimSuffix(normalized, ".")
	if normalized == "" {
		return "", false
	}
	return normalized, true
}

func labelCount(name string) int {
	return strings.Count(name, ".") + 1
}

func (r *SplitDnsRoute) effectiveDefaultLocked() string {
	if r.cfg.DefaultDestination == "" {
		return DestinationTunnel
	}
	return r.cfg.DefaultDestination
}

func (r *SplitDnsRoute) refreshRuleStatsLocked() {
	r.stats.Rules = 0
	r.stats.TunnelRules = 0
	r.stats.BypassRules = 0
	for _, rule := range r.rules {
		r.stats.Rules++
		switch rule.Destination {
		case DestinationTunnel:
			r.stats.TunnelRules++
		case DestinationBypass:
			r.stats.BypassRules++
		}
	}
}

func (r *SplitDnsRoute) matchNormalizedLocked(normalized string) (MatchResult, error) {
	var exactMatches []RouteRule
	for _, rule := range r.rules {
		if rule.Suffix {
			continue
		}
		ruleName, ok := normalizeDomain(rule.Name)
		if ok && ruleName == normalized {
			exactMatches = append(exactMatches, rule)
		}
	}

	if len(exactMatches) > 0 {
		if len(exactMatches) > 1 {
			r.stats.AmbiguousMatches++
			return MatchResult{}, ErrAmbiguousMatch
		}
		rule := exactMatches[0]
		ruleName, _ := normalizeDomain(rule.Name)
		return MatchResult{
			Name:        normalized,
			Destination: rule.Destination,
			MatchedRule: rule.RuleID,
			Specificity: labelCount(ruleName),
		}, nil
	}

	bestSpecificity := 0
	var bestMatches []RouteRule
	for _, rule := range r.rules {
		if !rule.Suffix {
			continue
		}
		suffix, ok := normalizeDomain(rule.Name)
		if !ok {
			continue
		}
		if normalized != suffix && !strings.HasSuffix(normalized, "."+suffix) {
			continue
		}

		specificity := labelCount(suffix)
		switch {
		case specificity > bestSpecificity:
			bestSpecificity = specificity
			bestMatches = []RouteRule{rule}
		case specificity == bestSpecificity:
			bestMatches = append(bestMatches, rule)
		}
	}

	if len(bestMatches) > 1 {
		r.stats.AmbiguousMatches++
		return MatchResult{}, ErrAmbiguousMatch
	}
	if len(bestMatches) == 1 {
		rule := bestMatches[0]
		return MatchResult{
			Name:        normalized,
			Destination: rule.Destination,
			MatchedRule: rule.RuleID,
			Specificity: bestSpecificity,
		}, nil
	}

	return MatchResult{
		Name:        normalized,
		Destination: r.effectiveDefaultLocked(),
		MatchedRule: "",
		Specificity: 0,
	}, nil
}

func (r *SplitDnsRoute) bypassCarriesTunnelIdentityLocked(query Query) bool {
	if query.TunnelMarker != "" {
		return true
	}
	return sameResolverAddress(query.ResolverAddr, r.cfg.TunnelResolver)
}

func sameResolverAddress(actual string, configured string) bool {
	actual = strings.TrimSpace(actual)
	configured = strings.TrimSpace(configured)
	return actual != "" && configured != "" && strings.EqualFold(actual, configured)
}

func validSnapshotConfig(cfg RouteConfig) bool {
	switch cfg.DefaultDestination {
	case "", DestinationTunnel, DestinationBypass:
		return true
	default:
		return false
	}
}

func validSnapshotStats(stats RouteStats) bool {
	return stats.Rules >= 0 &&
		stats.TunnelRules >= 0 &&
		stats.BypassRules >= 0 &&
		stats.Queries >= 0 &&
		stats.TunnelQueries >= 0 &&
		stats.BypassQueries >= 0 &&
		stats.RejectedLeaks >= 0 &&
		stats.AmbiguousMatches >= 0 &&
		stats.TunnelQueries+stats.BypassQueries == stats.Queries
}
