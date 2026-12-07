package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-04"
)

func newChain(cfg impl.AccessConfig) *impl.DeviceAccessRuleChain {
	return impl.NewDeviceAccessRuleChain(cfg)
}

func mustGroup(t *testing.T, c *impl.DeviceAccessRuleChain, groupID string) {
	t.Helper()
	if err := c.CreateGroup(groupID); err != nil {
		t.Fatalf("CreateGroup(%q) failed: %v", groupID, err)
	}
}

func mustSubgroup(t *testing.T, c *impl.DeviceAccessRuleChain, parentID, groupID string) {
	t.Helper()
	if err := c.CreateSubgroup(parentID, groupID); err != nil {
		t.Fatalf("CreateSubgroup(%q, %q) failed: %v", parentID, groupID, err)
	}
}

func mustAppend(t *testing.T, c *impl.DeviceAccessRuleChain, groupID string, rule impl.Rule) int {
	t.Helper()
	index, err := c.AppendRule(groupID, rule)
	if err != nil {
		t.Fatalf("AppendRule(%q, %+v) failed: %v", groupID, rule, err)
	}
	return index
}

func mustOpen(t *testing.T, c *impl.DeviceAccessRuleChain, groupID string, dev impl.DeviceRef) impl.Decision {
	t.Helper()
	decision, err := c.Open(groupID, dev)
	if err != nil {
		t.Fatalf("Open(%q, %+v) failed: %v", groupID, dev, err)
	}
	return decision
}

func TestCreateGroupValidatesAndRejectsDuplicates(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	if err := c.CreateGroup(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank group error = %v, want ErrInvalidRequest", err)
	}
	mustGroup(t, c, "root")
	if err := c.CreateGroup("root"); !errors.Is(err, impl.ErrGroupExists) {
		t.Fatalf("duplicate group error = %v, want ErrGroupExists", err)
	}
	info, ok := c.GroupInfo("root")
	if !ok || info.Depth != 0 || info.Rules != 0 || info.Inherited != 0 || info.Generation != 1 {
		t.Fatalf("root group = %+v/%v, want depth 0, empty chain, generation 1", info, ok)
	}
	groups := c.Groups()
	if len(groups) != 1 || groups[0] != "root" {
		t.Fatalf("Groups = %v, want [root]", groups)
	}
}

func TestCreateSubgroupSnapshotsParentRules(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	first := impl.Rule{Type: "char", Major: 1, Minor: 0, Allow: true}
	second := impl.Rule{Type: "block", Major: 2, Minor: 0, Allow: false}
	mustAppend(t, c, "root", first)
	mustAppend(t, c, "root", second)
	mustSubgroup(t, c, "root", "child")
	rules, generation, ok := c.Rules("child")
	if !ok || generation != 1 || len(rules) != 2 {
		t.Fatalf("child rules = %+v generation %d/%v, want two rules at generation 1", rules, generation, ok)
	}
	if !reflect.DeepEqual(rules, []impl.Rule{first, second}) {
		t.Fatalf("child rules = %+v, want %+v", rules, []impl.Rule{first, second})
	}
	info, ok := c.GroupInfo("child")
	if !ok || info.Depth != 1 || info.Rules != 2 || info.Inherited != 2 {
		t.Fatalf("child info = %+v/%v, want depth 1 with two inherited rules", info, ok)
	}
}

func TestCreateSubgroupRejectsUnknownDuplicateAndDepth(t *testing.T) {
	c := newChain(impl.AccessConfig{MaxInheritDepth: 1})
	if err := c.CreateSubgroup("ghost", "child"); !errors.Is(err, impl.ErrGroupNotFound) {
		t.Fatalf("unknown parent error = %v, want ErrGroupNotFound", err)
	}
	mustGroup(t, c, "root")
	mustSubgroup(t, c, "root", "child")
	if err := c.CreateSubgroup("root", "child"); !errors.Is(err, impl.ErrGroupExists) {
		t.Fatalf("duplicate subgroup error = %v, want ErrGroupExists", err)
	}
	if err := c.CreateSubgroup("child", "grandchild"); !errors.Is(err, impl.ErrDepthBudget) {
		t.Fatalf("depth error = %v, want ErrDepthBudget", err)
	}
	if _, ok := c.GroupInfo("grandchild"); ok {
		t.Fatal("depth rejection still registered the grandchild")
	}
}

func TestAppendRuleValidatesAndReturnsIndex(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	cases := []impl.Rule{
		{Type: "tape", Major: 1, Minor: 1, Allow: true},
		{Type: "char", Major: -2, Minor: 1, Allow: true},
		{Type: "char", Major: 1, Minor: -2, Allow: true},
	}
	for _, rule := range cases {
		if _, err := c.AppendRule("root", rule); !errors.Is(err, impl.ErrRuleInvalid) {
			t.Fatalf("AppendRule(%+v) error = %v, want ErrRuleInvalid", rule, err)
		}
	}
	if _, err := c.AppendRule("ghost", impl.Rule{Type: "char", Major: 1, Minor: 1, Allow: true}); !errors.Is(err, impl.ErrGroupNotFound) {
		t.Fatalf("unknown group error = %v, want ErrGroupNotFound", err)
	}
	if index := mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 1, Allow: true}); index != 0 {
		t.Fatalf("first index = %d, want 0", index)
	}
	if index := mustAppend(t, c, "root", impl.Rule{Type: "block", Major: 2, Minor: 2, Allow: false}); index != 1 {
		t.Fatalf("second index = %d, want 1", index)
	}
}

func TestLastMatchingRuleWins(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	device := impl.DeviceRef{Type: "char", Major: 1, Minor: 3}
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: true})
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: false})
	denied := mustOpen(t, c, "root", device)
	if denied.Allowed || !denied.Matched || denied.RuleIndex != 1 {
		t.Fatalf("decision with trailing deny = %+v, want deny from rule 1", denied)
	}
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: true})
	allowed := mustOpen(t, c, "root", device)
	if !allowed.Allowed || !allowed.Matched || allowed.RuleIndex != 2 || allowed.Generation != 1 {
		t.Fatalf("decision with trailing allow = %+v, want allow from rule 2 generation 1", allowed)
	}
	stats := c.Stats()
	if stats.Opens != 2 || stats.Allowed != 1 || stats.Denied != 1 {
		t.Fatalf("stats = %+v, want two opens with one allow and one deny", stats)
	}
}

func TestNoMatchDefaultsToDeny(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: true})
	decision := mustOpen(t, c, "root", impl.DeviceRef{Type: "char", Major: 1, Minor: 4})
	if decision.Allowed || decision.Matched || decision.RuleIndex != 0 || decision.Generation != 1 {
		t.Fatalf("decision = %+v, want unmatched default deny at generation 1", decision)
	}
	stats := c.Stats()
	if stats.DefaultDenials != 1 || stats.Denied != 1 || stats.Allowed != 0 {
		t.Fatalf("stats = %+v, want one default denial", stats)
	}
}

func TestTypeWildcardMatchesAnyDeviceType(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	mustAppend(t, c, "root", impl.Rule{Type: "*", Major: 1, Minor: 3, Allow: true})
	for _, deviceType := range []string{"char", "block"} {
		decision := mustOpen(t, c, "root", impl.DeviceRef{Type: deviceType, Major: 1, Minor: 3})
		if !decision.Allowed || !decision.Matched || decision.RuleIndex != 0 {
			t.Fatalf("%s decision = %+v, want allow from rule 0", deviceType, decision)
		}
	}
	other := mustOpen(t, c, "root", impl.DeviceRef{Type: "char", Major: 2, Minor: 3})
	if other.Allowed || other.Matched {
		t.Fatalf("different device decision = %+v, want default deny", other)
	}
}

func TestSegmentWildcardsMatchWholeSegments(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: -1, Minor: 5, Allow: true})
	decision := mustOpen(t, c, "root", impl.DeviceRef{Type: "char", Major: 9, Minor: 5})
	if !decision.Allowed || !decision.Matched {
		t.Fatalf("matching segment decision = %+v, want allow", decision)
	}
	for _, device := range []impl.DeviceRef{
		{Type: "char", Major: 9, Minor: 6},
		{Type: "block", Major: 9, Minor: 5},
	} {
		denied := mustOpen(t, c, "root", device)
		if denied.Allowed || denied.Matched {
			t.Fatalf("non-matching device %+v decision = %+v, want default deny", device, denied)
		}
	}
}

func TestSubgroupCannotLoosenParentDeny(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: false})
	mustSubgroup(t, c, "root", "child")
	if _, err := c.AppendRule("child", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: true}); !errors.Is(err, impl.ErrLoosenDenied) {
		t.Fatalf("loosening append error = %v, want ErrLoosenDenied", err)
	}
	if index := mustAppend(t, c, "child", impl.Rule{Type: "char", Major: 2, Minor: 3, Allow: true}); index != 1 {
		t.Fatalf("append index = %d, want 1", index)
	}
	rules, generation, ok := c.Rules("child")
	if !ok || generation != 1 || len(rules) != 2 || rules[1].Major != 2 {
		t.Fatalf("child rules = %+v generation %d/%v, want the inherited deny plus one allow", rules, generation, ok)
	}
	if decision := mustOpen(t, c, "child", impl.DeviceRef{Type: "char", Major: 1, Minor: 3}); decision.Allowed {
		t.Fatalf("inherited deny decision = %+v, want deny", decision)
	}
	if decision := mustOpen(t, c, "child", impl.DeviceRef{Type: "char", Major: 2, Minor: 3}); !decision.Allowed {
		t.Fatalf("appended allow decision = %+v, want allow", decision)
	}
}

func TestSubgroupCanAppendStricterDeny(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	mustAppend(t, c, "root", impl.Rule{Type: "*", Major: -1, Minor: -1, Allow: true})
	mustSubgroup(t, c, "root", "child")
	if index := mustAppend(t, c, "child", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: false}); index != 1 {
		t.Fatalf("append index = %d, want 1", index)
	}
	if decision := mustOpen(t, c, "child", impl.DeviceRef{Type: "char", Major: 1, Minor: 3}); decision.Allowed {
		t.Fatalf("child device decision = %+v, want deny", decision)
	}
	if decision := mustOpen(t, c, "root", impl.DeviceRef{Type: "char", Major: 1, Minor: 3}); !decision.Allowed {
		t.Fatalf("root device decision = %+v, want allow", decision)
	}
}

func TestReplaceChainBumpsGeneration(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: true})
	generation, err := c.ReplaceChain("root", []impl.Rule{{Type: "char", Major: 1, Minor: 3, Allow: false}})
	if err != nil || generation != 2 {
		t.Fatalf("ReplaceChain = %d/%v, want generation 2", generation, err)
	}
	rules, current, ok := c.Rules("root")
	if !ok || current != 2 || len(rules) != 1 || rules[0].Allow {
		t.Fatalf("replaced chain = %+v generation %d/%v, want one deny at generation 2", rules, current, ok)
	}
	decision := mustOpen(t, c, "root", impl.DeviceRef{Type: "char", Major: 1, Minor: 3})
	if decision.Allowed || !decision.Matched || decision.RuleIndex != 0 || decision.Generation != 2 {
		t.Fatalf("decision after replacement = %+v, want deny at generation 2", decision)
	}
}

func TestReplaceChainRejectsSubgroupAndBudgets(t *testing.T) {
	c := newChain(impl.AccessConfig{MaxRulesPerChain: 2, MaxWildcards: 1})
	mustGroup(t, c, "root")
	mustSubgroup(t, c, "root", "child")
	if _, err := c.ReplaceChain("child", []impl.Rule{{Type: "char", Major: 1, Minor: 1, Allow: true}}); !errors.Is(err, impl.ErrReplaceSubgroup) {
		t.Fatalf("subgroup replacement error = %v, want ErrReplaceSubgroup", err)
	}
	rules := []impl.Rule{
		{Type: "char", Major: 1, Minor: 1, Allow: true},
		{Type: "char", Major: 1, Minor: 2, Allow: true},
		{Type: "char", Major: 1, Minor: 3, Allow: true},
	}
	if _, err := c.ReplaceChain("root", rules); !errors.Is(err, impl.ErrRuleBudget) {
		t.Fatalf("rule budget error = %v, want ErrRuleBudget", err)
	}
	wildcards := []impl.Rule{
		{Type: "*", Major: 1, Minor: 1, Allow: true},
		{Type: "char", Major: -1, Minor: 2, Allow: true},
	}
	if _, err := c.ReplaceChain("root", wildcards); !errors.Is(err, impl.ErrWildcardBudget) {
		t.Fatalf("wildcard budget error = %v, want ErrWildcardBudget", err)
	}
	if info, ok := c.GroupInfo("root"); !ok || info.Generation != 1 || info.Rules != 0 {
		t.Fatalf("root after rejected replacements = %+v/%v, want empty chain at generation 1", info, ok)
	}
}

func TestRuleAndWildcardBudgetsOnAppend(t *testing.T) {
	c := newChain(impl.AccessConfig{MaxRulesPerChain: 2})
	mustGroup(t, c, "root")
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 1, Allow: true})
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 2, Allow: true})
	if _, err := c.AppendRule("root", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: true}); !errors.Is(err, impl.ErrRuleBudget) {
		t.Fatalf("rule budget error = %v, want ErrRuleBudget", err)
	}
	rules, _, _ := c.Rules("root")
	if len(rules) != 2 {
		t.Fatalf("chain length = %d, want 2", len(rules))
	}
	wild := newChain(impl.AccessConfig{MaxWildcards: 1})
	mustGroup(t, wild, "root")
	mustAppend(t, wild, "root", impl.Rule{Type: "*", Major: 1, Minor: 1, Allow: true})
	if _, err := wild.AppendRule("root", impl.Rule{Type: "char", Major: -1, Minor: 2, Allow: true}); !errors.Is(err, impl.ErrWildcardBudget) {
		t.Fatalf("wildcard budget error = %v, want ErrWildcardBudget", err)
	}
	wildRules, _, _ := wild.Rules("root")
	if len(wildRules) != 1 {
		t.Fatalf("wildcard chain length = %d, want 1", len(wildRules))
	}
}

func TestConcurrentReplaceAndOpenUseOneGeneration(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	mustAppend(t, c, "root", impl.Rule{Type: "*", Major: -1, Minor: -1, Allow: true})
	device := impl.DeviceRef{Type: "char", Major: 1, Minor: 1}
	const workers = 32
	var wg sync.WaitGroup
	decisions := make(chan impl.Decision, workers)
	errs := make(chan error, workers)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := c.ReplaceChain("root", []impl.Rule{{Type: "*", Major: -1, Minor: -1, Allow: false}}); err != nil {
			errs <- err
		}
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decision, err := c.Open("root", device)
			if err != nil {
				errs <- err
				return
			}
			decisions <- decision
		}()
	}
	wg.Wait()
	close(errs)
	close(decisions)
	for err := range errs {
		t.Fatalf("concurrent operation error = %v, want nil", err)
	}
	count := 0
	for decision := range decisions {
		count++
		switch decision.Generation {
		case 1:
			if !decision.Allowed {
				t.Fatalf("generation 1 decision = %+v, want allow", decision)
			}
		case 2:
			if decision.Allowed {
				t.Fatalf("generation 2 decision = %+v, want deny", decision)
			}
		default:
			t.Fatalf("decision generation = %d, want 1 or 2", decision.Generation)
		}
	}
	if count != workers {
		t.Fatalf("decisions = %d, want %d", count, workers)
	}
	if info, ok := c.GroupInfo("root"); !ok || info.Generation != 2 {
		t.Fatalf("final group = %+v/%v, want generation 2", info, ok)
	}
	if stats := c.Stats(); stats.Opens != workers || stats.Allowed+stats.Denied != workers {
		t.Fatalf("stats = %+v, want %d counted opens", stats, workers)
	}
}

func TestSnapshotRestorePreservesChainsAndGenerations(t *testing.T) {
	c := newChain(impl.AccessConfig{})
	mustGroup(t, c, "root")
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 1, Minor: 3, Allow: true})
	mustAppend(t, c, "root", impl.Rule{Type: "char", Major: 2, Minor: 3, Allow: false})
	mustSubgroup(t, c, "root", "child")
	if _, err := c.ReplaceChain("root", []impl.Rule{{Type: "char", Major: 1, Minor: 3, Allow: false}}); err != nil {
		t.Fatalf("ReplaceChain failed: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newChain(impl.AccessConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if groups := restored.Groups(); len(groups) != 2 || groups[0] != "root" || groups[1] != "child" {
		t.Fatalf("restored groups = %v, want [root child]", groups)
	}
	rootInfo, ok := restored.GroupInfo("root")
	if !ok || rootInfo.Generation != 2 || rootInfo.Rules != 1 {
		t.Fatalf("restored root = %+v/%v, want one rule at generation 2", rootInfo, ok)
	}
	childInfo, ok := restored.GroupInfo("child")
	if !ok || childInfo.Generation != 1 || childInfo.Rules != 2 || childInfo.Inherited != 2 {
		t.Fatalf("restored child = %+v/%v, want two inherited rules at generation 1", childInfo, ok)
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
	if decision := mustOpen(t, restored, "root", impl.DeviceRef{Type: "char", Major: 1, Minor: 3}); decision.Allowed || decision.Generation != 2 {
		t.Fatalf("restored root decision = %+v, want deny at generation 2", decision)
	}
	if decision := mustOpen(t, restored, "child", impl.DeviceRef{Type: "char", Major: 1, Minor: 3}); !decision.Allowed || decision.Generation != 1 {
		t.Fatalf("restored child decision = %+v, want allow at generation 1", decision)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if info, ok := restored.GroupInfo("root"); !ok || info.Generation != 2 || info.Rules != 1 {
		t.Fatalf("root after bad restore = %+v/%v, want generation 2 with one rule", info, ok)
	}
}
