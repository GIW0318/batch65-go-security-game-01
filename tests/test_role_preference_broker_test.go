package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-12"
)

func newBroker(maxPreferences, overflowCap int) *impl.RolePreferenceBroker {
	return impl.NewRolePreferenceBroker(impl.BrokerConfig{
		MaxPreferences: maxPreferences,
		OverflowCap:    overflowCap,
	})
}

func mustBrokerRole(t *testing.T, r *impl.RolePreferenceBroker, roleID string, slots int) {
	t.Helper()
	if err := r.RegisterRole(roleID, slots); err != nil {
		t.Fatalf("RegisterRole(%q, %d) failed: %v", roleID, slots, err)
	}
}

func mustBrokerPlayer(t *testing.T, r *impl.RolePreferenceBroker, playerID string, joinFrame int) {
	t.Helper()
	if err := r.RegisterPlayer(impl.Player{ID: playerID, JoinFrame: joinFrame}); err != nil {
		t.Fatalf("RegisterPlayer(%q, %d) failed: %v", playerID, joinFrame, err)
	}
}

func mustDeclare(t *testing.T, r *impl.RolePreferenceBroker, playerID string, roles []string) {
	t.Helper()
	if err := r.Declare(playerID, roles); err != nil {
		t.Fatalf("Declare(%q, %v) failed: %v", playerID, roles, err)
	}
}

func mustResolve(t *testing.T, r *impl.RolePreferenceBroker) impl.Resolution {
	t.Helper()
	res, err := r.Resolve()
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	return res
}

func TestRegisterRoleValidates(t *testing.T) {
	r := newBroker(3, 2)
	if err := r.RegisterRole(" ", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank role error = %v, want ErrInvalidRequest", err)
	}
	if err := r.RegisterRole("r1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero slot error = %v, want ErrInvalidRequest", err)
	}
	mustBrokerRole(t, r, "r1", 2)
	role, ok := r.Role("r1")
	if !ok || role.Slots != 2 || role.Used != 0 {
		t.Fatalf("Role(r1) = %+v/%v, want two free slots", role, ok)
	}
	if err := r.RegisterRole("r1", 2); !errors.Is(err, impl.ErrRoleExists) {
		t.Fatalf("duplicate role error = %v, want ErrRoleExists", err)
	}
	if _, ok := r.Role("ghost"); ok {
		t.Fatal("Role(ghost) reported an unknown role")
	}
	if stats := r.Stats(); stats.Roles != 1 {
		t.Fatalf("role count = %d, want 1", stats.Roles)
	}
}

func TestRegisterPlayerValidates(t *testing.T) {
	r := newBroker(3, 2)
	if err := r.RegisterPlayer(impl.Player{ID: "", JoinFrame: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	if err := r.RegisterPlayer(impl.Player{ID: "p1", JoinFrame: -1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative join frame error = %v, want ErrInvalidRequest", err)
	}
	mustBrokerPlayer(t, r, "p1", 5)
	if err := r.RegisterPlayer(impl.Player{ID: "p1", JoinFrame: 6}); !errors.Is(err, impl.ErrPlayerExists) {
		t.Fatalf("duplicate player error = %v, want ErrPlayerExists", err)
	}
	if stats := r.Stats(); stats.Players != 1 {
		t.Fatalf("player count = %d, want 1", stats.Players)
	}
}

func TestDeclareReplacesPreferences(t *testing.T) {
	r := newBroker(2, 4)
	mustBrokerRole(t, r, "r1", 2)
	mustBrokerRole(t, r, "r2", 2)
	mustBrokerRole(t, r, "r3", 2)
	mustBrokerPlayer(t, r, "p1", 1)
	if err := r.Declare("ghost", []string{"r1"}); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player declaration error = %v, want ErrPlayerNotFound", err)
	}
	if err := r.Declare("p1", []string{"r1", "ghost"}); !errors.Is(err, impl.ErrRoleNotFound) {
		t.Fatalf("unknown role declaration error = %v, want ErrRoleNotFound", err)
	}
	if err := r.Declare("p1", []string{"r1", "r1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate declaration error = %v, want ErrInvalidRequest", err)
	}
	if err := r.Declare("p1", []string{"r1", "r2", "r3"}); !errors.Is(err, impl.ErrPreferenceLimit) {
		t.Fatalf("preference overflow error = %v, want ErrPreferenceLimit", err)
	}
	mustDeclare(t, r, "p1", []string{"r1", "r2"})
	if stats := r.Stats(); stats.Declared != 1 {
		t.Fatalf("declared count = %d, want 1", stats.Declared)
	}
	mustResolve(t, r)
	if err := r.Declare("p1", []string{"r2"}); !errors.Is(err, impl.ErrResolved) {
		t.Fatalf("declaration after resolve error = %v, want ErrResolved", err)
	}
}

func TestResolveRequiresPlayersAndDeclarations(t *testing.T) {
	r := newBroker(2, 2)
	if _, err := r.Resolve(); !errors.Is(err, impl.ErrNoPlayers) {
		t.Fatalf("empty resolve error = %v, want ErrNoPlayers", err)
	}
	mustBrokerRole(t, r, "r1", 1)
	mustBrokerPlayer(t, r, "p1", 1)
	if _, err := r.Resolve(); !errors.Is(err, impl.ErrNoDeclaration) {
		t.Fatalf("undeclared resolve error = %v, want ErrNoDeclaration", err)
	}
	if stats := r.Stats(); stats.Resolved != 0 {
		t.Fatalf("resolved count = %d, want 0", stats.Resolved)
	}
}

func TestResolveFirstChoicePriority(t *testing.T) {
	r := newBroker(3, 2)
	mustBrokerRole(t, r, "r1", 1)
	mustBrokerRole(t, r, "r2", 1)
	mustBrokerPlayer(t, r, "p1", 1)
	mustBrokerPlayer(t, r, "p2", 2)
	mustDeclare(t, r, "p1", []string{"r1", "r2"})
	mustDeclare(t, r, "p2", []string{"r1", "r2"})
	res := mustResolve(t, r)
	if len(res.Assignments) != 2 {
		t.Fatalf("assignments = %d, want 2", len(res.Assignments))
	}
	first, ok := r.AssignmentOf("p1")
	if !ok || first.RoleID != "r1" || first.Choice != 0 {
		t.Fatalf("p1 assignment = %+v/%v, want r1 as first choice", first, ok)
	}
	second, ok := r.AssignmentOf("p2")
	if !ok || second.RoleID != "r2" || second.Choice != 1 {
		t.Fatalf("p2 assignment = %+v/%v, want r2 as second choice", second, ok)
	}
	if len(res.Overflow) != 0 {
		t.Fatalf("overflow = %v, want none", res.Overflow)
	}
	remaining := r.RemainingSlots()
	if remaining["r1"] != 0 || remaining["r2"] != 0 {
		t.Fatalf("remaining slots = %v, want both filled", remaining)
	}
}

func TestResolveTieBreaksByPlayerID(t *testing.T) {
	r := newBroker(3, 2)
	mustBrokerRole(t, r, "r1", 1)
	mustBrokerRole(t, r, "r2", 1)
	mustBrokerPlayer(t, r, "b", 1)
	mustBrokerPlayer(t, r, "a", 1)
	mustDeclare(t, r, "b", []string{"r1", "r2"})
	mustDeclare(t, r, "a", []string{"r1", "r2"})
	mustResolve(t, r)
	a, ok := r.AssignmentOf("a")
	if !ok || a.RoleID != "r1" || a.Choice != 0 {
		t.Fatalf("a assignment = %+v/%v, want r1", a, ok)
	}
	b, ok := r.AssignmentOf("b")
	if !ok || b.RoleID != "r2" || b.Choice != 1 {
		t.Fatalf("b assignment = %+v/%v, want r2 as second choice", b, ok)
	}
}

func TestOverflowFillsRemainingRole(t *testing.T) {
	r := newBroker(3, 4)
	mustBrokerRole(t, r, "r1", 1)
	mustBrokerRole(t, r, "r2", 1)
	mustBrokerPlayer(t, r, "p1", 1)
	mustBrokerPlayer(t, r, "p2", 2)
	mustDeclare(t, r, "p1", []string{"r1"})
	mustDeclare(t, r, "p2", []string{"r1"})
	res := mustResolve(t, r)
	if len(res.Overflow) != 1 || res.Overflow[0] != "p2" {
		t.Fatalf("overflow pool = %v, want [p2]", res.Overflow)
	}
	if len(res.Unplaced) != 0 {
		t.Fatalf("unplaced = %v, want none", res.Unplaced)
	}
	seat, ok := r.AssignmentOf("p2")
	if !ok || seat.RoleID != "r2" || !seat.Overflow || seat.Choice != -1 {
		t.Fatalf("p2 overflow seat = %+v/%v, want r2 with choice -1", seat, ok)
	}
	if stats := r.Stats(); stats.Overflowed != 1 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want one overflow and no rejection", stats)
	}
}

func TestOverflowCapLeavesUnplaced(t *testing.T) {
	r := newBroker(2, 1)
	mustBrokerRole(t, r, "r1", 1)
	mustBrokerPlayer(t, r, "p0", 1)
	mustBrokerPlayer(t, r, "p1", 2)
	mustBrokerPlayer(t, r, "p2", 3)
	mustDeclare(t, r, "p0", []string{"r1"})
	mustDeclare(t, r, "p1", []string{"r1"})
	mustDeclare(t, r, "p2", []string{"r1"})
	res := mustResolve(t, r)
	if len(res.Overflow) != 1 || res.Overflow[0] != "p1" {
		t.Fatalf("overflow pool = %v, want the capped pool [p1]", res.Overflow)
	}
	if !reflect.DeepEqual(res.Unplaced, []string{"p1", "p2"}) {
		t.Fatalf("unplaced = %v, want [p1 p2]", res.Unplaced)
	}
	if stats := r.Stats(); stats.Overflowed != 2 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want two overflow candidates and one rejection", stats)
	}
}

func TestResolveIsIdempotent(t *testing.T) {
	r := newBroker(3, 4)
	mustBrokerRole(t, r, "r1", 2)
	mustBrokerRole(t, r, "r2", 1)
	mustBrokerPlayer(t, r, "p1", 1)
	mustBrokerPlayer(t, r, "p2", 2)
	mustDeclare(t, r, "p1", []string{"r1", "r2"})
	mustDeclare(t, r, "p2", []string{"r1"})
	first := mustResolve(t, r)
	second := mustResolve(t, r)
	if !reflect.DeepEqual(first.Assignments, second.Assignments) {
		t.Fatalf("second resolution = %+v, want %+v", second.Assignments, first.Assignments)
	}
	if stats := r.Stats(); stats.Resolved != 1 {
		t.Fatalf("resolved count = %d, want 1", stats.Resolved)
	}
	remaining := r.RemainingSlots()
	if remaining["r1"] != 0 || remaining["r2"] != 1 {
		t.Fatalf("remaining slots after repeated resolve = %v, want r1 full and r2 one free", remaining)
	}
}

func TestChangeRoleBeforeLock(t *testing.T) {
	r := newBroker(3, 4)
	mustBrokerRole(t, r, "r1", 1)
	mustBrokerRole(t, r, "r2", 2)
	mustBrokerPlayer(t, r, "p1", 1)
	mustBrokerPlayer(t, r, "p2", 2)
	mustBrokerPlayer(t, r, "p3", 3)
	mustDeclare(t, r, "p1", []string{"r1"})
	mustDeclare(t, r, "p2", []string{"r2"})
	mustDeclare(t, r, "p3", []string{"r2"})
	mustResolve(t, r)
	if err := r.ChangeRole("p1", "r2"); !errors.Is(err, impl.ErrRoleFull) {
		t.Fatalf("full role error = %v, want ErrRoleFull", err)
	}
	if err := r.ChangeRole("p3", "r1"); err != nil {
		t.Fatalf("move to free role failed: %v", err)
	}
	seat, ok := r.AssignmentOf("p3")
	if !ok || seat.RoleID != "r1" || !seat.Overflow || seat.Choice != -1 {
		t.Fatalf("moved seat = %+v/%v, want r1 overflow seat", seat, ok)
	}
	remaining := r.RemainingSlots()
	if remaining["r1"] != 0 || remaining["r2"] != 1 {
		t.Fatalf("remaining slots after move = %v, want r1 full and r2 one free", remaining)
	}
	if err := r.ChangeRole("p2", "r2"); err != nil {
		t.Fatalf("same-role move failed: %v", err)
	}
	if err := r.ChangeRole("p2", "ghost"); !errors.Is(err, impl.ErrRoleNotFound) {
		t.Fatalf("unknown target error = %v, want ErrRoleNotFound", err)
	}
	if err := r.ChangeRole("ghost", "r1"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player error = %v, want ErrPlayerNotFound", err)
	}
	if stats := r.Stats(); stats.Moves != 1 {
		t.Fatalf("move count = %d, want 1", stats.Moves)
	}
}

func TestChangeRoleRequiresResolution(t *testing.T) {
	r := newBroker(2, 2)
	mustBrokerRole(t, r, "r1", 1)
	mustBrokerPlayer(t, r, "p1", 1)
	mustDeclare(t, r, "p1", []string{"r1"})
	if err := r.ChangeRole("p1", "r1"); !errors.Is(err, impl.ErrNotResolved) {
		t.Fatalf("early move error = %v, want ErrNotResolved", err)
	}
}

func TestLockCannotRepeat(t *testing.T) {
	r := newBroker(2, 2)
	if err := r.Lock(); !errors.Is(err, impl.ErrNotResolved) {
		t.Fatalf("early lock error = %v, want ErrNotResolved", err)
	}
	mustBrokerRole(t, r, "r1", 1)
	mustBrokerPlayer(t, r, "p1", 1)
	mustDeclare(t, r, "p1", []string{"r1"})
	mustResolve(t, r)
	if err := r.Lock(); err != nil {
		t.Fatalf("Lock failed: %v", err)
	}
	if err := r.Lock(); !errors.Is(err, impl.ErrLocked) {
		t.Fatalf("second lock error = %v, want ErrLocked", err)
	}
	if stats := r.Stats(); stats.Locked != 1 {
		t.Fatalf("lock count = %d, want 1", stats.Locked)
	}
}

func TestConcurrentResolveSingleAdjudication(t *testing.T) {
	r := newBroker(2, 8)
	mustBrokerRole(t, r, "r1", 2)
	mustBrokerRole(t, r, "r2", 2)
	for i := 0; i < 8; i++ {
		playerID := "p" + string(rune('a'+i))
		mustBrokerPlayer(t, r, playerID, i)
		mustDeclare(t, r, playerID, []string{"r1", "r2"})
	}
	const workers = 24
	var wg sync.WaitGroup
	results := make(chan impl.Resolution, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := r.Resolve()
			results <- res
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent resolve error = %v, want nil", err)
		}
	}
	var want []impl.Assignment
	for res := range results {
		if len(res.Assignments) != 4 {
			t.Fatalf("assignments = %d, want 4", len(res.Assignments))
		}
		if want == nil {
			want = res.Assignments
			continue
		}
		if !reflect.DeepEqual(res.Assignments, want) {
			t.Fatalf("concurrent resolutions diverged: %+v vs %+v", res.Assignments, want)
		}
	}
	if stats := r.Stats(); stats.Resolved != 1 {
		t.Fatalf("resolved count = %d, want 1", stats.Resolved)
	}
	remaining := r.RemainingSlots()
	if remaining["r1"] != 0 || remaining["r2"] != 0 {
		t.Fatalf("remaining slots = %v, want both full", remaining)
	}
}

func TestSnapshotRestorePreservesSeats(t *testing.T) {
	r := newBroker(3, 4)
	mustBrokerRole(t, r, "r1", 2)
	mustBrokerRole(t, r, "r2", 2)
	mustBrokerPlayer(t, r, "p1", 1)
	mustBrokerPlayer(t, r, "p2", 2)
	mustDeclare(t, r, "p1", []string{"r1"})
	mustDeclare(t, r, "p2", []string{"r1", "r2"})
	mustResolve(t, r)
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBroker(3, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	if !reflect.DeepEqual(restored.Assignments(), r.Assignments()) {
		t.Fatalf("restored assignments = %+v, want %+v", restored.Assignments(), r.Assignments())
	}
	if !reflect.DeepEqual(restored.RemainingSlots(), r.RemainingSlots()) {
		t.Fatalf("restored slots = %v, want %v", restored.RemainingSlots(), r.RemainingSlots())
	}
	if err := restored.ChangeRole("p2", "r2"); err != nil {
		t.Fatalf("move after restore failed: %v", err)
	}
	if err := restored.Lock(); err != nil {
		t.Fatalf("lock after restore failed: %v", err)
	}
}

func TestAssignmentAccessors(t *testing.T) {
	r := newBroker(2, 2)
	mustBrokerRole(t, r, "r1", 1)
	mustBrokerRole(t, r, "r2", 1)
	mustBrokerPlayer(t, r, "p1", 1)
	mustBrokerPlayer(t, r, "p2", 2)
	mustDeclare(t, r, "p1", []string{"r1"})
	mustDeclare(t, r, "p2", []string{"r2"})
	mustResolve(t, r)
	assignments := r.Assignments()
	if len(assignments) != 2 || assignments[0].PlayerID != "p1" || assignments[1].PlayerID != "p2" {
		t.Fatalf("assignments = %+v, want p1 then p2", assignments)
	}
	assignments[0].PlayerID = "hacked"
	again := r.Assignments()
	if again[0].PlayerID != "p1" {
		t.Fatalf("assignment changed through a returned slice: %+v", again)
	}
	if _, ok := r.AssignmentOf("ghost"); ok {
		t.Fatal("AssignmentOf(ghost) reported a seat")
	}
	if pool := r.OverflowPool(); len(pool) != 0 {
		t.Fatalf("overflow pool = %v, want empty", pool)
	}
}
