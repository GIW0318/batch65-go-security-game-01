package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-net-09"
)

const (
	tunnelResolver = "10.0.0.53:53"
	bypassResolver = "192.0.2.53:53"
)

func newRoute(defaultDestination string) *impl.SplitDnsRoute {
	return newRouteWithMax(defaultDestination, 8)
}

func newRouteWithMax(defaultDestination string, maxRules int) *impl.SplitDnsRoute {
	return impl.NewSplitDnsRoute(impl.RouteConfig{
		DefaultDestination: defaultDestination,
		TunnelResolver:     tunnelResolver,
		BypassResolver:     bypassResolver,
		MaxRules:           maxRules,
	})
}

func mustAddRule(t *testing.T, r *impl.SplitDnsRoute, rule impl.RouteRule) {
	t.Helper()
	if err := r.AddRule(rule); err != nil {
		t.Fatalf("AddRule(%+v) failed: %v", rule, err)
	}
}

func TestAddRuleValidatesInput(t *testing.T) {
	r := newRoute(impl.DestinationTunnel)
	cases := []struct {
		name string
		rule impl.RouteRule
	}{
		{"blank identifier", impl.RouteRule{RuleID: " ", Name: "example.com", Destination: impl.DestinationTunnel}},
		{"blank name", impl.RouteRule{RuleID: "r1", Name: "", Destination: impl.DestinationTunnel}},
		{"unknown destination", impl.RouteRule{RuleID: "r1", Name: "example.com", Destination: "elsewhere"}},
		{"leading dot suffix", impl.RouteRule{RuleID: "r1", Name: ".example.com", Suffix: true, Destination: impl.DestinationBypass}},
	}
	for _, tc := range cases {
		if err := r.AddRule(tc.rule); !errors.Is(err, impl.ErrInvalidRule) {
			t.Fatalf("%s error = %v, want ErrInvalidRule", tc.name, err)
		}
	}
	mustAddRule(t, r, impl.RouteRule{RuleID: "r1", Name: "example.com", Destination: impl.DestinationTunnel})
	if err := r.AddRule(impl.RouteRule{RuleID: "r1", Name: "other.com", Destination: impl.DestinationBypass}); !errors.Is(err, impl.ErrRuleExists) {
		t.Fatalf("duplicate rule error = %v, want ErrRuleExists", err)
	}
	if stats := r.Stats(); stats.Rules != 1 {
		t.Fatalf("rules = %d, want 1", stats.Rules)
	}
}

func TestAddRuleBudget(t *testing.T) {
	r := newRouteWithMax(impl.DestinationTunnel, 1)
	mustAddRule(t, r, impl.RouteRule{RuleID: "r1", Name: "example.com", Destination: impl.DestinationTunnel})
	if err := r.AddRule(impl.RouteRule{RuleID: "r2", Name: "other.com", Destination: impl.DestinationBypass}); !errors.Is(err, impl.ErrRuleBudget) {
		t.Fatalf("second rule error = %v, want ErrRuleBudget", err)
	}
	if stats := r.Stats(); stats.Rules != 1 {
		t.Fatalf("rules = %d, want 1", stats.Rules)
	}
}

func TestRuleLookupAndRemove(t *testing.T) {
	r := newRoute(impl.DestinationTunnel)
	mustAddRule(t, r, impl.RouteRule{RuleID: "r1", Name: "example.com", Suffix: true, Destination: impl.DestinationBypass, Priority: 7})
	rule, ok := r.Rule("r1")
	if !ok || rule.Name != "example.com" || !rule.Suffix || rule.Destination != impl.DestinationBypass || rule.Priority != 7 {
		t.Fatalf("rule = %+v/%v, want the registered suffix rule", rule, ok)
	}
	if rules := r.Rules(); len(rules) != 1 || rules[0].RuleID != "r1" {
		t.Fatalf("rules = %+v, want one rule r1", rules)
	}
	if err := r.RemoveRule("r-missing"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("remove unknown rule error = %v, want ErrRuleNotFound", err)
	}
	if err := r.RemoveRule("r1"); err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	if _, ok := r.Rule("r1"); ok {
		t.Fatal("removed rule is still reported")
	}
	if stats := r.Stats(); stats.Rules != 0 {
		t.Fatalf("rules = %d, want 0", stats.Rules)
	}
}

func TestExactRuleBeatsSuffix(t *testing.T) {
	r := newRoute(impl.DestinationTunnel)
	mustAddRule(t, r, impl.RouteRule{RuleID: "suffix-example", Name: "example.com", Suffix: true, Destination: impl.DestinationBypass, Priority: 99})
	mustAddRule(t, r, impl.RouteRule{RuleID: "exact-api", Name: "api.example.com", Destination: impl.DestinationTunnel, Priority: 1})
	exact, err := r.Match("api.example.com")
	if err != nil {
		t.Fatalf("Match(api.example.com) failed: %v", err)
	}
	if exact.Destination != impl.DestinationTunnel || exact.MatchedRule != "exact-api" {
		t.Fatalf("exact match = %+v, want the exact tunnel rule", exact)
	}
	if exact.Specificity <= 0 {
		t.Fatalf("exact specificity = %d, want a positive value", exact.Specificity)
	}
	suffix, err := r.Match("www.example.com")
	if err != nil {
		t.Fatalf("Match(www.example.com) failed: %v", err)
	}
	if suffix.Destination != impl.DestinationBypass || suffix.MatchedRule != "suffix-example" {
		t.Fatalf("suffix match = %+v, want the suffix bypass rule", suffix)
	}
}

func TestLongestSuffixWins(t *testing.T) {
	r := newRoute(impl.DestinationBypass)
	mustAddRule(t, r, impl.RouteRule{RuleID: "suffix-com", Name: "com", Suffix: true, Destination: impl.DestinationTunnel})
	mustAddRule(t, r, impl.RouteRule{RuleID: "suffix-example", Name: "example.com", Suffix: true, Destination: impl.DestinationBypass})
	deep, err := r.Match("a.example.com")
	if err != nil {
		t.Fatalf("Match(a.example.com) failed: %v", err)
	}
	if deep.Destination != impl.DestinationBypass || deep.MatchedRule != "suffix-example" {
		t.Fatalf("deep match = %+v, want the longer suffix rule", deep)
	}
	shallow, err := r.Match("other.com")
	if err != nil {
		t.Fatalf("Match(other.com) failed: %v", err)
	}
	if shallow.Destination != impl.DestinationTunnel || shallow.MatchedRule != "suffix-com" {
		t.Fatalf("shallow match = %+v, want the shorter suffix rule", shallow)
	}
}

func TestAmbiguousEqualSpecificityRejected(t *testing.T) {
	r := newRoute(impl.DestinationTunnel)
	mustAddRule(t, r, impl.RouteRule{RuleID: "r1", Name: "example.com", Suffix: true, Destination: impl.DestinationTunnel})
	mustAddRule(t, r, impl.RouteRule{RuleID: "r2", Name: "example.com", Suffix: true, Destination: impl.DestinationBypass})
	if _, err := r.Match("a.example.com"); !errors.Is(err, impl.ErrAmbiguousMatch) {
		t.Fatalf("equal specificity error = %v, want ErrAmbiguousMatch", err)
	}
	if stats := r.Stats(); stats.AmbiguousMatches != 1 {
		t.Fatalf("ambiguous matches = %d, want 1", stats.AmbiguousMatches)
	}
}

func TestSetDefaultDestinationValidates(t *testing.T) {
	r := newRoute(impl.DestinationTunnel)
	if err := r.SetDefaultDestination("elsewhere"); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("invalid default error = %v, want ErrInvalidConfig", err)
	}
	if err := r.SetDefaultDestination(impl.DestinationBypass); err != nil {
		t.Fatalf("SetDefaultDestination failed: %v", err)
	}
	if cfg := r.Config(); cfg.DefaultDestination != impl.DestinationBypass {
		t.Fatalf("default destination = %q, want bypass", cfg.DefaultDestination)
	}
	if err := r.SetDefaultDestination(impl.DestinationTunnel); err != nil {
		t.Fatalf("SetDefaultDestination back to tunnel failed: %v", err)
	}
	if cfg := r.Config(); cfg.DefaultDestination != impl.DestinationTunnel {
		t.Fatalf("default destination = %q, want tunnel", cfg.DefaultDestination)
	}
}

func TestExplicitBypassDefaultRoutesUnmatched(t *testing.T) {
	r := newRoute(impl.DestinationBypass)
	mustAddRule(t, r, impl.RouteRule{RuleID: "internal", Name: "internal.example.com", Destination: impl.DestinationTunnel})
	match, err := r.Match("public.example.org")
	if err != nil {
		t.Fatalf("Match(public.example.org) failed: %v", err)
	}
	if match.Destination != impl.DestinationBypass || match.MatchedRule != "" {
		t.Fatalf("unmatched result = %+v, want the explicit bypass default", match)
	}
	decision, err := r.Resolve(impl.Query{QueryID: "q1", Name: "public.example.org"})
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if decision.Destination != impl.DestinationBypass || decision.Resolver != bypassResolver {
		t.Fatalf("decision = %+v, want the bypass resolver", decision)
	}
	if stats := r.Stats(); stats.Queries != 1 || stats.BypassQueries != 1 {
		t.Fatalf("stats = %+v, want one bypass query", stats)
	}
}

func TestTunnelDecisionUsesTunnelResolver(t *testing.T) {
	r := newRoute(impl.DestinationBypass)
	mustAddRule(t, r, impl.RouteRule{RuleID: "corp", Name: "corp.example.com", Destination: impl.DestinationTunnel})
	decision, err := r.Resolve(impl.Query{QueryID: "q1", Name: "corp.example.com"})
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if decision.Destination != impl.DestinationTunnel || decision.MatchedRule != "corp" {
		t.Fatalf("decision = %+v, want the tunnel rule", decision)
	}
	if decision.Resolver != tunnelResolver {
		t.Fatalf("resolver = %q, want %q", decision.Resolver, tunnelResolver)
	}
	if stats := r.Stats(); stats.TunnelQueries != 1 || stats.Queries != 1 {
		t.Fatalf("stats = %+v, want one tunnel query", stats)
	}
}

func TestBypassLeakWithTunnelMarkerRejected(t *testing.T) {
	r := newRoute(impl.DestinationTunnel)
	mustAddRule(t, r, impl.RouteRule{RuleID: "public", Name: "public.example.org", Destination: impl.DestinationBypass})
	if _, err := r.Resolve(impl.Query{QueryID: "q1", Name: "public.example.org", TunnelMarker: "tun-01"}); !errors.Is(err, impl.ErrTunnelLeak) {
		t.Fatalf("tunnel marker error = %v, want ErrTunnelLeak", err)
	}
	if stats := r.Stats(); stats.RejectedLeaks != 1 || stats.Queries != 0 {
		t.Fatalf("stats after leak = %+v, want one rejection and no accepted query", stats)
	}
	decision, err := r.Resolve(impl.Query{QueryID: "q2", Name: "public.example.org"})
	if err != nil {
		t.Fatalf("clean bypass query failed: %v", err)
	}
	if decision.Resolver != bypassResolver {
		t.Fatalf("clean resolver = %q, want %q", decision.Resolver, bypassResolver)
	}
}

func TestBypassLeakWithTunnelResolverRejected(t *testing.T) {
	r := newRoute(impl.DestinationTunnel)
	mustAddRule(t, r, impl.RouteRule{RuleID: "public", Name: "public.example.org", Destination: impl.DestinationBypass})
	if _, err := r.Resolve(impl.Query{QueryID: "q1", Name: "public.example.org", ResolverAddr: tunnelResolver}); !errors.Is(err, impl.ErrTunnelLeak) {
		t.Fatalf("tunnel resolver error = %v, want ErrTunnelLeak", err)
	}
	if _, err := r.Resolve(impl.Query{QueryID: "q2", Name: "public.example.org", ResolverAddr: bypassResolver}); err != nil {
		t.Fatalf("bypass resolver query failed: %v", err)
	}
}

func TestResolveValidatesQuery(t *testing.T) {
	r := newRoute(impl.DestinationTunnel)
	if _, err := r.Resolve(impl.Query{QueryID: " ", Name: "example.com"}); !errors.Is(err, impl.ErrInvalidQuery) {
		t.Fatalf("blank query id error = %v, want ErrInvalidQuery", err)
	}
	if _, err := r.Resolve(impl.Query{QueryID: "q1", Name: " "}); !errors.Is(err, impl.ErrInvalidQuery) {
		t.Fatalf("blank query name error = %v, want ErrInvalidQuery", err)
	}
	if _, err := r.Match(" "); !errors.Is(err, impl.ErrInvalidQuery) {
		t.Fatalf("blank match name error = %v, want ErrInvalidQuery", err)
	}
	if stats := r.Stats(); stats.Queries != 0 {
		t.Fatalf("queries = %d, want 0", stats.Queries)
	}
}

func TestConcurrentResolveConsistent(t *testing.T) {
	r := newRoute(impl.DestinationBypass)
	mustAddRule(t, r, impl.RouteRule{RuleID: "corp", Name: "corp.example.com", Suffix: true, Destination: impl.DestinationTunnel})
	const workers = 32
	var wg sync.WaitGroup
	decisions := make(chan impl.Decision, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			decision, err := r.Resolve(impl.Query{QueryID: fmt.Sprintf("q-%d", idx), Name: "host.corp.example.com"})
			decisions <- decision
			errs <- err
		}(i)
	}
	wg.Wait()
	close(decisions)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Resolve error = %v, want nil", err)
		}
	}
	for decision := range decisions {
		if decision.Destination != impl.DestinationTunnel || decision.MatchedRule != "corp" || decision.Resolver != tunnelResolver {
			t.Fatalf("concurrent decision = %+v, want the tunnel rule", decision)
		}
	}
	if stats := r.Stats(); stats.Queries != workers || stats.TunnelQueries != workers {
		t.Fatalf("stats = %+v, want %d tunnel queries", stats, workers)
	}
}

func TestSnapshotRestorePreservesRules(t *testing.T) {
	r := newRoute(impl.DestinationBypass)
	mustAddRule(t, r, impl.RouteRule{RuleID: "corp", Name: "corp.example.com", Suffix: true, Destination: impl.DestinationTunnel})
	mustAddRule(t, r, impl.RouteRule{RuleID: "public", Name: "public.example.org", Destination: impl.DestinationBypass})
	if _, err := r.Resolve(impl.Query{QueryID: "q1", Name: "host.corp.example.com"}); err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRoute(impl.DestinationTunnel)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != r.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), r.Config())
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	match, err := restored.Match("host.corp.example.com")
	if err != nil || match.MatchedRule != "corp" || match.Destination != impl.DestinationTunnel {
		t.Fatalf("restored match = %+v/%v, want the corp tunnel rule", match, err)
	}
	rule, ok := restored.Rule("public")
	if !ok || rule.Destination != impl.DestinationBypass || rule.Name != "public.example.org" {
		t.Fatalf("restored rule = %+v/%v, want the public bypass rule", rule, ok)
	}
	if err := restored.RemoveRule("public"); err != nil {
		t.Fatalf("RemoveRule after restore failed: %v", err)
	}
	if _, ok := restored.Rule("public"); ok {
		t.Fatal("removed rule survived after restore")
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	r := newRoute(impl.DestinationTunnel)
	mustAddRule(t, r, impl.RouteRule{RuleID: "corp", Name: "corp.example.com", Destination: impl.DestinationTunnel})
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	match, err := r.Match("corp.example.com")
	if err != nil || match.MatchedRule != "corp" {
		t.Fatalf("match after bad restore = %+v/%v, want the corp rule", match, err)
	}
	if stats := r.Stats(); stats.Rules != 1 {
		t.Fatalf("rules = %d, want 1", stats.Rules)
	}
}
