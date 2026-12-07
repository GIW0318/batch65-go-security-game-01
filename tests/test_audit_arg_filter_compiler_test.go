package task

import (
	"errors"
	"slices"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-13"
)

func newAuditCompiler(cfg impl.AuditConfig) *impl.AuditArgFilterCompiler {
	return impl.NewAuditArgFilterCompiler(cfg)
}

func auditRule(id, action string, syscall int, fields ...impl.FieldCond) impl.AuditRule {
	return impl.AuditRule{
		ID:      id,
		Action:  action,
		Arch:    impl.ArchX8664,
		Syscall: syscall,
		Fields:  fields,
	}
}

func mustLoadRule(t *testing.T, c *impl.AuditArgFilterCompiler, rule impl.AuditRule) {
	t.Helper()
	if err := c.LoadRule(rule); err != nil {
		t.Fatalf("LoadRule(%q) failed: %v", rule.ID, err)
	}
}

func mustMatch(t *testing.T, c *impl.AuditArgFilterCompiler, event impl.AuditEvent) impl.MatchResult {
	t.Helper()
	res, err := c.Match(event)
	if err != nil {
		t.Fatalf("Match(arch=%q, syscall=%d) failed: %v", event.Arch, event.Syscall, err)
	}
	return res
}

func event(arch string, syscall int, args map[string]uint64) impl.AuditEvent {
	ev := impl.AuditEvent{Arch: arch, Syscall: syscall, Args: map[string]impl.ArgValue{}}
	for name, value := range args {
		ev.Args[name] = impl.ArgValue{Value: value}
	}
	return ev
}

func TestLoadRuleValidatesFields(t *testing.T) {
	valid := newAuditCompiler(impl.AuditConfig{MaxRules: 4, MaxFieldsPerRule: 4, MaxFieldsPerMatch: 4})
	bad := []impl.AuditRule{
		{ID: "", Action: impl.ActionAlways, Arch: impl.ArchX8664, Syscall: 0},
		{ID: "r1", Action: "deny", Arch: impl.ArchX8664, Syscall: 0},
		{ID: "r1", Action: impl.ActionAlways, Arch: "mips", Syscall: 0},
		{ID: "r1", Action: impl.ActionAlways, Arch: impl.ArchX8664, Syscall: -1},
		auditRule("r1", impl.ActionAlways, 1, impl.FieldCond{Name: "", Op: impl.OpEqual}),
		auditRule("r1", impl.ActionAlways, 1, impl.FieldCond{Name: "fd", Op: "gt"}),
		auditRule("r1", impl.ActionAlways, 1,
			impl.FieldCond{Name: "fd", Op: impl.OpEqual},
			impl.FieldCond{Name: "fd", Op: impl.OpNotEqual}),
	}
	for _, rule := range bad {
		if err := valid.LoadRule(rule); !errors.Is(err, impl.ErrInvalidRule) {
			t.Fatalf("LoadRule(%+v) error = %v, want ErrInvalidRule", rule, err)
		}
	}
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 1, MaxFieldsPerRule: 1, MaxFieldsPerMatch: 4})
	twoFields := auditRule("r1", impl.ActionAlways, 1,
		impl.FieldCond{Name: "fd", Op: impl.OpEqual},
		impl.FieldCond{Name: "uid", Op: impl.OpEqual})
	if err := c.LoadRule(twoFields); !errors.Is(err, impl.ErrFieldBudget) {
		t.Fatalf("field budget error = %v, want ErrFieldBudget", err)
	}
	mustLoadRule(t, c, auditRule("r1", impl.ActionAlways, 1))
	if err := c.LoadRule(auditRule("r1", impl.ActionAlways, 2)); !errors.Is(err, impl.ErrRuleExists) {
		t.Fatalf("duplicate rule error = %v, want ErrRuleExists", err)
	}
	if err := c.LoadRule(auditRule("r2", impl.ActionAlways, 2)); !errors.Is(err, impl.ErrRuleBudget) {
		t.Fatalf("rule budget error = %v, want ErrRuleBudget", err)
	}
	if stats := c.Stats(); stats.Rules != 1 {
		t.Fatalf("stats after rejected loads = %+v, want one live rule", stats)
	}
}

func TestLoadPublishesGeneration(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4})
	if c.Generation() != 0 {
		t.Fatalf("initial generation = %d, want 0", c.Generation())
	}
	if info := c.RuleSet(); info.Ready || info.Rules != 0 {
		t.Fatalf("initial rule set = %+v, want an unpublished empty set", info)
	}
	mustLoadRule(t, c, auditRule("rule-b", impl.ActionAlways, 10))
	mustLoadRule(t, c, auditRule("rule-a", impl.ActionConditional, 11))
	if gen := c.Generation(); gen != 2 {
		t.Fatalf("generation after two loads = %d, want 2", gen)
	}
	rules := c.Rules()
	if len(rules) != 2 || rules[0].ID != "rule-a" || rules[1].ID != "rule-b" {
		t.Fatalf("rules = %+v, want rule-a then rule-b", rules)
	}
	if info := c.RuleSet(); info != (impl.RuleSetInfo{Generation: 2, Rules: 2, Ready: true}) {
		t.Fatalf("rule set = %+v, want generation 2 with two rules", info)
	}
	stats := c.Stats()
	if stats.Generation != 2 || stats.Rules != 2 || stats.Compiled != 2 {
		t.Fatalf("stats = %+v, want two compiled rules at generation 2", stats)
	}
	if rule, ok := c.Explain("rule-a"); !ok || rule.Syscall != 11 {
		t.Fatalf("Explain(rule-a) = %+v/%v, want syscall 11", rule, ok)
	}
	if _, ok := c.Explain("rule-ghost"); ok {
		t.Fatal("Explain reported a rule that was never loaded")
	}
}

func TestRemoveAndClearPublishGenerations(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4})
	mustLoadRule(t, c, auditRule("r1", impl.ActionAlways, 1))
	mustLoadRule(t, c, auditRule("r2", impl.ActionAlways, 2))
	if err := c.RemoveRule("r9"); !errors.Is(err, impl.ErrRuleUnknown) {
		t.Fatalf("remove unknown rule error = %v, want ErrRuleUnknown", err)
	}
	if err := c.RemoveRule("r1"); err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	if gen := c.Generation(); gen != 3 {
		t.Fatalf("generation after removal = %d, want 3", gen)
	}
	if rules := c.Rules(); len(rules) != 1 || rules[0].ID != "r2" {
		t.Fatalf("rules after removal = %+v, want only r2", rules)
	}
	if stats := c.Stats(); stats.Rules != 1 || stats.Compiled != 2 {
		t.Fatalf("stats after removal = %+v, want one live rule and two compilations", stats)
	}
	if err := c.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	if gen := c.Generation(); gen != 4 {
		t.Fatalf("generation after clear = %d, want 4", gen)
	}
	if rules := c.Rules(); len(rules) != 0 {
		t.Fatalf("rules after clear = %+v, want none", rules)
	}
	if info := c.RuleSet(); !info.Ready || info.Rules != 0 || info.Generation != 4 {
		t.Fatalf("rule set after clear = %+v, want ready empty generation 4", info)
	}
	if err := c.RemoveRule("r2"); !errors.Is(err, impl.ErrRuleUnknown) {
		t.Fatalf("remove after clear error = %v, want ErrRuleUnknown", err)
	}
}

func TestReplaceRulesAtomicOnInvalid(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4})
	mustLoadRule(t, c, auditRule("r1", impl.ActionNever, 59))
	if res := mustMatch(t, c, event(impl.ArchX8664, 59, nil)); res.RuleID != "r1" {
		t.Fatalf("match before replace = %+v, want r1", res)
	}
	bad := []impl.AuditRule{
		auditRule("r2", impl.ActionAlways, 59),
		{ID: "", Action: impl.ActionAlways, Arch: impl.ArchX8664},
	}
	if _, err := c.ReplaceRules(bad); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("replace with invalid rule error = %v, want ErrInvalidRule", err)
	}
	if gen := c.Generation(); gen != 1 {
		t.Fatalf("generation after rejected replace = %d, want 1", gen)
	}
	res := mustMatch(t, c, event(impl.ArchX8664, 59, nil))
	if res.RuleID != "r1" || res.Action != impl.ActionNever || res.Generation != 1 {
		t.Fatalf("match after rejected replace = %+v, want r1 at generation 1", res)
	}
	if rules := c.Rules(); len(rules) != 1 || rules[0].ID != "r1" {
		t.Fatalf("rules after rejected replace = %+v, want only r1", rules)
	}
}

func TestReplaceRulesSwapsWholeSet(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4})
	mustLoadRule(t, c, auditRule("old", impl.ActionNever, 59))
	gen, err := c.ReplaceRules([]impl.AuditRule{
		auditRule("new-cond", impl.ActionConditional, 257),
		auditRule("new-always", impl.ActionAlways, 257),
	})
	if err != nil || gen != 2 {
		t.Fatalf("ReplaceRules = %d/%v, want generation 2", gen, err)
	}
	if res := mustMatch(t, c, event(impl.ArchX8664, 59, nil)); res.Matched || res.RuleID != "" {
		t.Fatalf("retired rule still matched: %+v", res)
	}
	res := mustMatch(t, c, event(impl.ArchX8664, 257, nil))
	if res.RuleID != "new-always" || res.Action != impl.ActionAlways || res.Generation != 2 {
		t.Fatalf("replacement match = %+v, want new-always at generation 2", res)
	}
	if info := c.RuleSet(); info.Generation != 2 || info.Rules != 2 {
		t.Fatalf("rule set after replace = %+v, want two rules at generation 2", info)
	}
	gen, err = c.ReplaceRules(nil)
	if err != nil || gen != 3 {
		t.Fatalf("ReplaceRules(nil) = %d/%v, want generation 3", gen, err)
	}
	if info := c.RuleSet(); info.Rules != 0 {
		t.Fatalf("rule set after empty replace = %+v, want no rules", info)
	}
}

func TestOperatorsEqualityMaskAndNotEqual(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 8})
	mustLoadRule(t, c, auditRule("eq", impl.ActionAlways, 1, impl.FieldCond{Name: "fd", Op: impl.OpEqual, Value: 3}))
	mustLoadRule(t, c, auditRule("mask", impl.ActionAlways, 2, impl.FieldCond{Name: "flags", Op: impl.OpMask, Value: 0x2}))
	mustLoadRule(t, c, auditRule("ne", impl.ActionAlways, 3, impl.FieldCond{Name: "uid", Op: impl.OpNotEqual, Value: 0}))

	if res := mustMatch(t, c, event(impl.ArchX8664, 1, map[string]uint64{"fd": 3})); res.RuleID != "eq" {
		t.Fatalf("equal match = %+v, want eq", res)
	}
	if res := mustMatch(t, c, event(impl.ArchX8664, 1, map[string]uint64{"fd": 4})); res.Matched {
		t.Fatalf("unequal value matched: %+v", res)
	}
	if res := mustMatch(t, c, event(impl.ArchX8664, 2, map[string]uint64{"flags": 0x6})); res.RuleID != "mask" {
		t.Fatalf("mask match = %+v, want mask", res)
	}
	if res := mustMatch(t, c, event(impl.ArchX8664, 2, map[string]uint64{"flags": 0x5})); res.Matched {
		t.Fatalf("mask without the required bits matched: %+v", res)
	}
	if res := mustMatch(t, c, event(impl.ArchX8664, 3, map[string]uint64{"uid": 1000})); res.RuleID != "ne" {
		t.Fatalf("not-equal match = %+v, want ne", res)
	}
	if res := mustMatch(t, c, event(impl.ArchX8664, 3, map[string]uint64{"uid": 0})); res.Matched {
		t.Fatalf("equal value matched a not-equal rule: %+v", res)
	}
}

func TestMissingFieldsCollected(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4})
	mustLoadRule(t, c, auditRule("r-path", impl.ActionAlways, 5,
		impl.FieldCond{Name: "path", Op: impl.OpEqual, Value: 1},
		impl.FieldCond{Name: "uid", Op: impl.OpEqual, Value: 2}))
	mustLoadRule(t, c, auditRule("r-dev", impl.ActionAlways, 5,
		impl.FieldCond{Name: "dev", Op: impl.OpEqual, Value: 7}))
	res := mustMatch(t, c, event(impl.ArchX8664, 5, map[string]uint64{"uid": 2}))
	if res.Matched || res.Action != "" || res.RuleID != "" {
		t.Fatalf("missing field match = %+v, want no match and no action", res)
	}
	if !slices.Equal(res.Missing, []string{"dev", "path"}) {
		t.Fatalf("missing fields = %v, want [dev path]", res.Missing)
	}
	if stats := c.Stats(); stats.Misses != 1 || stats.Matches != 0 {
		t.Fatalf("stats after missing fields = %+v, want one miss", stats)
	}
	full := event(impl.ArchX8664, 5, map[string]uint64{"path": 1, "uid": 2, "dev": 7})
	if res := mustMatch(t, c, full); !res.Matched || res.RuleID != "r-dev" || len(res.Missing) != 0 {
		t.Fatalf("complete match = %+v, want r-dev with no missing fields", res)
	}
}

func TestNoRuleMatches(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4})
	mustLoadRule(t, c, auditRule("r1", impl.ActionNever, 1))
	res := mustMatch(t, c, event(impl.ArchX8664, 99, map[string]uint64{"fd": 1}))
	if res.Matched || res.Action != "" || res.RuleID != "" || len(res.Missing) != 0 {
		t.Fatalf("unmatched event result = %+v, want an empty result", res)
	}
	if res.Generation != 1 {
		t.Fatalf("unmatched generation = %d, want 1", res.Generation)
	}
	if stats := c.Stats(); stats.Misses != 1 || stats.Matches != 0 {
		t.Fatalf("stats = %+v, want one miss", stats)
	}
}

func TestActionPriority(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 8})
	mustLoadRule(t, c, auditRule("cond", impl.ActionConditional, 42))
	mustLoadRule(t, c, auditRule("always", impl.ActionAlways, 42))
	mustLoadRule(t, c, auditRule("never", impl.ActionNever, 42))
	res := mustMatch(t, c, event(impl.ArchX8664, 42, nil))
	if res.RuleID != "never" || res.Action != impl.ActionNever {
		t.Fatalf("arbitration = %+v, want the never rule", res)
	}
	if err := c.RemoveRule("never"); err != nil {
		t.Fatalf("RemoveRule(never) failed: %v", err)
	}
	res = mustMatch(t, c, event(impl.ArchX8664, 42, nil))
	if res.RuleID != "always" || res.Action != impl.ActionAlways {
		t.Fatalf("arbitration after removing never = %+v, want the always rule", res)
	}
	if err := c.RemoveRule("always"); err != nil {
		t.Fatalf("RemoveRule(always) failed: %v", err)
	}
	res = mustMatch(t, c, event(impl.ArchX8664, 42, nil))
	if res.RuleID != "cond" || res.Action != impl.ActionConditional {
		t.Fatalf("arbitration after removing always = %+v, want the conditional rule", res)
	}
}

func TestPriorityIndependentOfRegistrationOrder(t *testing.T) {
	orderA := []impl.AuditRule{
		auditRule("cond", impl.ActionConditional, 7),
		auditRule("always", impl.ActionAlways, 7),
		auditRule("never", impl.ActionNever, 7),
	}
	orderB := []impl.AuditRule{
		auditRule("never", impl.ActionNever, 7),
		auditRule("always", impl.ActionAlways, 7),
		auditRule("cond", impl.ActionConditional, 7),
	}
	first := newAuditCompiler(impl.AuditConfig{MaxRules: 8})
	second := newAuditCompiler(impl.AuditConfig{MaxRules: 8})
	for _, rule := range orderA {
		mustLoadRule(t, first, rule)
	}
	for _, rule := range orderB {
		mustLoadRule(t, second, rule)
	}
	resA := mustMatch(t, first, event(impl.ArchX8664, 7, nil))
	resB := mustMatch(t, second, event(impl.ArchX8664, 7, nil))
	if resA.RuleID != "never" || resB.RuleID != "never" || resA.Action != resB.Action {
		t.Fatalf("order dependent arbitration: %+v vs %+v", resA, resB)
	}
	tie := newAuditCompiler(impl.AuditConfig{MaxRules: 8})
	mustLoadRule(t, tie, auditRule("rule-b", impl.ActionAlways, 8))
	mustLoadRule(t, tie, auditRule("rule-a", impl.ActionAlways, 8))
	if res := mustMatch(t, tie, event(impl.ArchX8664, 8, nil)); res.RuleID != "rule-a" {
		t.Fatalf("tie break = %+v, want rule-a", res)
	}
}

func TestFieldBudgetOnEvent(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4, MaxFieldsPerMatch: 1})
	mustLoadRule(t, c, auditRule("r1", impl.ActionAlways, 1, impl.FieldCond{Name: "fd", Op: impl.OpEqual, Value: 1}))
	if res := mustMatch(t, c, event(impl.ArchX8664, 1, map[string]uint64{"fd": 1})); !res.Matched {
		t.Fatalf("one argument did not match: %+v", res)
	}
	ev := event(impl.ArchX8664, 1, map[string]uint64{"fd": 1, "uid": 2})
	if _, err := c.Match(ev); !errors.Is(err, impl.ErrFieldBudget) {
		t.Fatalf("oversized event error = %v, want ErrFieldBudget", err)
	}
	if stats := c.Stats(); stats.Rejected != 1 || stats.Matches != 1 {
		t.Fatalf("stats = %+v, want one rejection and one match", stats)
	}
}

func TestInvalidEventRejected(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4})
	bad := []impl.AuditEvent{
		{Arch: "", Syscall: 1},
		{Arch: "mips", Syscall: 1},
		{Arch: impl.ArchARM64, Syscall: -1},
	}
	for _, ev := range bad {
		if _, err := c.Match(ev); !errors.Is(err, impl.ErrInvalidEvent) {
			t.Fatalf("Match(%+v) error = %v, want ErrInvalidEvent", ev, err)
		}
	}
	if stats := c.Stats(); stats.Rejected != 3 || stats.Matches != 0 || stats.Misses != 0 {
		t.Fatalf("stats after invalid events = %+v, want three rejections", stats)
	}
}

func TestMatchReportsGenerationAndCounters(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4})
	mustLoadRule(t, c, auditRule("r1", impl.ActionNever, 59))
	res := mustMatch(t, c, event(impl.ArchX8664, 59, nil))
	if res.Generation != c.Generation() {
		t.Fatalf("match generation = %d, want %d", res.Generation, c.Generation())
	}
	mustLoadRule(t, c, auditRule("r2", impl.ActionAlways, 60))
	second := mustMatch(t, c, event(impl.ArchX8664, 59, nil))
	if second.Generation != 2 || second.RuleID != "r1" {
		t.Fatalf("second match = %+v, want r1 at generation 2", second)
	}
	missed := mustMatch(t, c, event(impl.ArchX8664, 61, nil))
	if missed.Generation != 2 || missed.Matched {
		t.Fatalf("miss result = %+v, want an unmatched generation 2 result", missed)
	}
	stats := c.Stats()
	if stats.Matches != 2 || stats.Misses != 1 || stats.Generation != 2 || stats.Rules != 2 {
		t.Fatalf("stats = %+v, want two matches, one miss and two rules", stats)
	}
}

func TestConcurrentMatchDuringReplace(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4})
	mustLoadRule(t, c, auditRule("current", impl.ActionAlways, 59))

	const workers = 8
	const rounds = 50
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < rounds; j++ {
				res, err := c.Match(event(impl.ArchX8664, 59, nil))
				if err != nil {
					errs <- err
					return
				}
				switch res.Generation {
				case 1:
					if res.RuleID != "current" || res.Action != impl.ActionAlways {
						errs <- errors.New("generation 1 match used the wrong rule")
						return
					}
				case 2:
					if res.RuleID != "next" || res.Action != impl.ActionNever {
						errs <- errors.New("generation 2 match used the wrong rule")
						return
					}
				default:
					errs <- errors.New("match used an unexpected generation")
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := c.ReplaceRules([]impl.AuditRule{auditRule("next", impl.ActionNever, 59)}); err != nil {
			errs <- err
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent match error: %v", err)
	}
	if gen := c.Generation(); gen != 2 {
		t.Fatalf("final generation = %d, want 2", gen)
	}
	if stats := c.Stats(); stats.Matches != workers*rounds {
		t.Fatalf("matches = %d, want %d", stats.Matches, workers*rounds)
	}
	if res := mustMatch(t, c, event(impl.ArchX8664, 59, nil)); res.RuleID != "next" || res.Generation != 2 {
		t.Fatalf("match after replace = %+v, want next at generation 2", res)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	c := newAuditCompiler(impl.AuditConfig{MaxRules: 4, MaxFieldsPerRule: 2, MaxFieldsPerMatch: 2})
	mustLoadRule(t, c, auditRule("r1", impl.ActionConditional, 1, impl.FieldCond{Name: "fd", Op: impl.OpEqual, Value: 4}))
	mustLoadRule(t, c, auditRule("r2", impl.ActionNever, 2))
	if _, err := c.ReplaceRules([]impl.AuditRule{auditRule("r3", impl.ActionAlways, 2)}); err != nil {
		t.Fatalf("ReplaceRules failed: %v", err)
	}
	before := mustMatch(t, c, event(impl.ArchX8664, 2, nil))
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAuditCompiler(impl.AuditConfig{MaxRules: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != c.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), c.Config())
	}
	if restored.Generation() != c.Generation() {
		t.Fatalf("restored generation = %d, want %d", restored.Generation(), c.Generation())
	}
	if rules := restored.Rules(); len(rules) != 1 || rules[0].ID != "r3" {
		t.Fatalf("restored rules = %+v, want only r3", rules)
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
	after := mustMatch(t, restored, event(impl.ArchX8664, 2, nil))
	if after.RuleID != before.RuleID || after.Action != before.Action || after.Generation != before.Generation {
		t.Fatalf("restored match = %+v, want %+v", after, before)
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore([]byte("{\"version\":999}")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("version restore error = %v, want ErrBadSnapshot", err)
	}
	if restored.Generation() != c.Generation() {
		t.Fatalf("generation after bad restore = %d, want %d", restored.Generation(), c.Generation())
	}
	mustLoadRule(t, restored, auditRule("r4", impl.ActionAlways, 3))
	if gen := restored.Generation(); gen != c.Generation()+1 {
		t.Fatalf("generation after load = %d, want %d", gen, c.Generation()+1)
	}
}
