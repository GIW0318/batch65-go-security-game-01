package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-dev-05"
)

func newFlagPropagator(cfg impl.FlagConfig) *impl.WorldFlagPropagator {
	return impl.NewWorldFlagPropagator(cfg)
}

func defaultFlagConfig() impl.FlagConfig {
	return impl.FlagConfig{
		MaxFlagsPerGroup: 5,
		MaxClosureRounds: 5,
		MaxCommitDepth:   3,
	}
}

func mustRule(t *testing.T, p *impl.WorldFlagPropagator, from, to string) {
	t.Helper()
	if err := p.AddRule(from, to); err != nil {
		t.Fatalf("AddRule(%q, %q) failed: %v", from, to, err)
	}
}

func mustConflict(t *testing.T, p *impl.WorldFlagPropagator, a, b string) {
	t.Helper()
	if err := p.AddConflict(a, b); err != nil {
		t.Fatalf("AddConflict(%q, %q) failed: %v", a, b, err)
	}
}

func mustCommit(t *testing.T, p *impl.WorldFlagPropagator, group int, flags []string) impl.CommitResult {
	t.Helper()
	result, err := p.Commit(group, flags)
	if err != nil {
		t.Fatalf("Commit(%d, %v) failed: %v", group, flags, err)
	}
	return result
}

func sameStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestAddRuleValidatesEndpoints(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	if err := p.AddRule("", "b"); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("blank source error = %v, want ErrInvalidRule", err)
	}
	if err := p.AddRule("a", " "); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("blank target error = %v, want ErrInvalidRule", err)
	}
	if err := p.AddRule("a", "a"); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("self rule error = %v, want ErrInvalidRule", err)
	}
	mustRule(t, p, "a", "b")
	mustRule(t, p, "a", "b")
	if stats := p.Stats(); stats.Rules != 1 {
		t.Fatalf("rules = %d, want one registered rule", stats.Rules)
	}
}

func TestAddConflictValidatesPair(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	if err := p.AddConflict("", "b"); !errors.Is(err, impl.ErrInvalidConflict) {
		t.Fatalf("blank pair error = %v, want ErrInvalidConflict", err)
	}
	if err := p.AddConflict("a", "a"); !errors.Is(err, impl.ErrInvalidConflict) {
		t.Fatalf("self conflict error = %v, want ErrInvalidConflict", err)
	}
	mustConflict(t, p, "a", "b")
	if stats := p.Stats(); stats.Conflicts != 1 {
		t.Fatalf("conflicts = %d, want 1", stats.Conflicts)
	}
}

func TestCommitWritesDirectAndDerivedFlags(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	mustRule(t, p, "a", "b")
	result := mustCommit(t, p, 1, []string{"a"})
	if result.Group != 1 || !sameStrings(result.Flags, []string{"a", "b"}) || !sameStrings(result.Derived, []string{"b"}) {
		t.Fatalf("commit result = %+v, want flags a,b and derived b", result)
	}
	if !p.Has("a") || !p.Has("b") {
		t.Fatal("direct or derived flag is missing after commit")
	}
	if stats := p.Stats(); stats.Flags != 2 || stats.Groups != 1 || stats.Commits != 1 {
		t.Fatalf("stats after commit = %+v, want 2 flags, 1 group and 1 commit", stats)
	}
}

func TestCommitComputesChainedClosure(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	mustRule(t, p, "a", "b")
	mustRule(t, p, "b", "c")
	result := mustCommit(t, p, 1, []string{"a"})
	if !sameStrings(result.Flags, []string{"a", "b", "c"}) {
		t.Fatalf("closure flags = %v, want a,b,c", result.Flags)
	}
	if !sameStrings(result.Derived, []string{"b", "c"}) {
		t.Fatalf("derived flags = %v, want b,c", result.Derived)
	}
	if !p.Has("c") {
		t.Fatal("chained derived flag c is missing")
	}
}

func TestCommitRejectsConflictAtomically(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	mustRule(t, p, "a", "x")
	mustConflict(t, p, "x", "y")
	if _, err := p.Commit(1, []string{"a"}); !errors.Is(err, impl.ErrGroupConflict) {
		t.Fatalf("conflicting commit error = %v, want ErrGroupConflict", err)
	}
	if p.Has("a") || p.Has("x") {
		t.Fatal("rejected commit left direct or derived flags behind")
	}
	if stats := p.Stats(); stats.Flags != 0 || stats.Groups != 0 {
		t.Fatalf("stats after conflict = %+v, want no flags and no groups", stats)
	}
	result := mustCommit(t, p, 2, []string{"y"})
	if !sameStrings(result.Flags, []string{"y"}) {
		t.Fatalf("subsequent commit = %+v, want the single flag y", result)
	}
}

func TestCommitRejectsOversizedGroup(t *testing.T) {
	cfg := defaultFlagConfig()
	cfg.MaxFlagsPerGroup = 2
	p := newFlagPropagator(cfg)
	if _, err := p.Commit(1, []string{"a", "b", "c"}); !errors.Is(err, impl.ErrGroupBudget) {
		t.Fatalf("oversized group error = %v, want ErrGroupBudget", err)
	}
	if p.Has("a") || p.Has("b") || p.Has("c") {
		t.Fatal("rejected group left flags behind")
	}
	if stats := p.Stats(); stats.Groups != 0 {
		t.Fatalf("groups after rejected group = %d, want 0", stats.Groups)
	}
}

func TestCommitRejectsExhaustedClosureRounds(t *testing.T) {
	cfg := defaultFlagConfig()
	cfg.MaxClosureRounds = 2
	p := newFlagPropagator(cfg)
	mustRule(t, p, "a", "b")
	mustRule(t, p, "b", "c")
	mustRule(t, p, "c", "d")
	mustRule(t, p, "d", "e")
	if _, err := p.Commit(1, []string{"a"}); !errors.Is(err, impl.ErrClosureBudget) {
		t.Fatalf("closure budget error = %v, want ErrClosureBudget", err)
	}
	if p.Has("a") || p.Has("b") || p.Has("e") {
		t.Fatal("closure budget rejection left flags behind")
	}
	if stats := p.Stats(); stats.Groups != 0 {
		t.Fatalf("groups after closure budget = %d, want 0", stats.Groups)
	}
}

func TestCommitIsIdempotentPerGroup(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	first := mustCommit(t, p, 1, []string{"a"})
	second := mustCommit(t, p, 1, []string{"b"})
	if !sameStrings(second.Flags, first.Flags) {
		t.Fatalf("repeat commit flags = %v, want the first result %v", second.Flags, first.Flags)
	}
	if p.Has("b") {
		t.Fatal("repeat commit with different flags changed the flag set")
	}
	if stats := p.Stats(); stats.Commits != 1 || stats.Groups != 1 || stats.Flags != 1 {
		t.Fatalf("stats after repeat commit = %+v, want one commit, one group and one flag", stats)
	}
}

func TestCommitRejectsBeyondDepth(t *testing.T) {
	cfg := defaultFlagConfig()
	cfg.MaxCommitDepth = 2
	p := newFlagPropagator(cfg)
	mustCommit(t, p, 1, []string{"a"})
	mustCommit(t, p, 2, []string{"b"})
	if _, err := p.Commit(3, []string{"c"}); !errors.Is(err, impl.ErrDepthBudget) {
		t.Fatalf("depth budget error = %v, want ErrDepthBudget", err)
	}
	if p.Has("c") {
		t.Fatal("rejected depth commit left its flag behind")
	}
	if stats := p.Stats(); stats.Groups != 2 {
		t.Fatalf("groups after depth rejection = %d, want 2", stats.Groups)
	}
}

func TestFlagsAreSortedAndHasMatches(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	mustCommit(t, p, 1, []string{"m", "a"})
	mustCommit(t, p, 2, []string{"b"})
	if flags := p.Flags(); !sameStrings(flags, []string{"a", "b", "m"}) {
		t.Fatalf("Flags = %v, want a,b,m", flags)
	}
	if !p.Has("a") || !p.Has("b") || !p.Has("m") || p.Has("z") {
		t.Fatal("Has disagrees with the committed flag set")
	}
}

func TestGroupsListActiveCommits(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	mustCommit(t, p, 1, []string{"b", "a"})
	mustCommit(t, p, 2, []string{"c"})
	groups := p.Groups()
	if len(groups) != 2 {
		t.Fatalf("Groups length = %d, want 2", len(groups))
	}
	if groups[0].Group != 1 || !sameStrings(groups[0].Flags, []string{"a", "b"}) || !groups[0].Active {
		t.Fatalf("first group = %+v, want group 1 with flags a,b", groups[0])
	}
	if groups[1].Group != 2 || !sameStrings(groups[1].Flags, []string{"c"}) {
		t.Fatalf("second group = %+v, want group 2 with flag c", groups[1])
	}
}

func TestRevokeRemovesDirectAndDerivedFlags(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	mustRule(t, p, "a", "b")
	mustCommit(t, p, 1, []string{"a"})
	result, err := p.Revoke(1)
	if err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if result.Group != 1 || len(result.Groups) != 1 || result.Groups[0] != 1 {
		t.Fatalf("revoke result = %+v, want group 1 rolled back", result)
	}
	if !sameStrings(result.Removed, []string{"a", "b"}) {
		t.Fatalf("removed flags = %v, want a,b", result.Removed)
	}
	if p.Has("a") || p.Has("b") {
		t.Fatal("revoked group left direct or derived flags behind")
	}
	if groups := p.Groups(); len(groups) != 0 {
		t.Fatalf("groups after revoke = %+v, want none", groups)
	}
	if stats := p.Stats(); stats.Revokes != 1 {
		t.Fatalf("revokes = %d, want 1", stats.Revokes)
	}
}

func TestRevokeUnknownGroupFails(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	if _, err := p.Revoke(9); !errors.Is(err, impl.ErrGroupNotFound) {
		t.Fatalf("unknown revoke error = %v, want ErrGroupNotFound", err)
	}
	mustCommit(t, p, 1, []string{"a"})
	if _, err := p.Revoke(1); err != nil {
		t.Fatalf("first revoke failed: %v", err)
	}
	if _, err := p.Revoke(1); !errors.Is(err, impl.ErrGroupNotFound) {
		t.Fatalf("second revoke error = %v, want ErrGroupNotFound", err)
	}
}

func TestSnapshotRestorePreservesRulesAndGroups(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	mustRule(t, p, "a", "b")
	mustRule(t, p, "x", "y")
	mustConflict(t, p, "x", "y")
	mustCommit(t, p, 1, []string{"a"})
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newFlagPropagator(defaultFlagConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !restored.Has("a") || !restored.Has("b") {
		t.Fatal("restored propagator lost committed flags")
	}
	if groups := restored.Groups(); len(groups) != 1 || groups[0].Group != 1 {
		t.Fatalf("restored groups = %+v, want group 1", groups)
	}
	mustCommit(t, restored, 2, []string{"c"})
	if !restored.Has("c") {
		t.Fatal("new commit after restore did not apply")
	}
	if _, err := restored.Commit(3, []string{"x"}); !errors.Is(err, impl.ErrGroupConflict) {
		t.Fatalf("restored conflict error = %v, want ErrGroupConflict", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsFlags(t *testing.T) {
	p := newFlagPropagator(defaultFlagConfig())
	mustCommit(t, p, 1, []string{"a"})
	if err := p.Restore([]byte("not-a-flag-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if !p.Has("a") {
		t.Fatal("flag set changed after rejected restore")
	}
	if groups := p.Groups(); len(groups) != 1 || groups[0].Group != 1 {
		t.Fatalf("groups after bad restore = %+v, want group 1 intact", groups)
	}
}
