package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-05"
)

func newWarden(maxProcesses int) *impl.NoNewPrivsWarden {
	return impl.NewNoNewPrivsWarden(impl.WardenConfig{MaxProcesses: maxProcesses})
}

func mustRoot(t *testing.T, w *impl.NoNewPrivsWarden, processID, image string) impl.ProcessState {
	t.Helper()
	state, err := w.CreateRoot(processID, image)
	if err != nil {
		t.Fatalf("CreateRoot(%q, %q) failed: %v", processID, image, err)
	}
	return state
}

func mustRegister(t *testing.T, w *impl.NoNewPrivsWarden, profile impl.FileProfile) {
	t.Helper()
	if err := w.RegisterFile(profile); err != nil {
		t.Fatalf("RegisterFile(%+v) failed: %v", profile, err)
	}
}

func mustFlag(t *testing.T, w *impl.NoNewPrivsWarden, processID string) impl.ProcessState {
	t.Helper()
	state, err := w.SetNoNewPrivs(processID)
	if err != nil {
		t.Fatalf("SetNoNewPrivs(%q) failed: %v", processID, err)
	}
	return state
}

func TestCreateRootValidatesAndRejectsDuplicates(t *testing.T) {
	w := newWarden(8)
	if _, err := w.CreateRoot(" ", "/bin/init"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank process error = %v, want ErrInvalidRequest", err)
	}
	if _, err := w.CreateRoot("root", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank image error = %v, want ErrInvalidRequest", err)
	}
	state := mustRoot(t, w, "root", "/sbin/init")
	if state.NoNewPrivs || state.Image != "/sbin/init" || state.Generation != 1 {
		t.Fatalf("root state = %+v, want unset flag on /sbin/init generation 1", state)
	}
	if _, err := w.CreateRoot("root", "/bin/other"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate root error = %v, want ErrProcessExists", err)
	}
	if _, ok := w.Process("ghost"); ok {
		t.Fatal("Process reported an unknown process")
	}
}

func TestSpawnInheritsFlagAndImage(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	mustFlag(t, w, "root")
	child, err := w.Spawn("root", "child")
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if !child.NoNewPrivs || child.Image != "/sbin/init" || child.Parent != "root" {
		t.Fatalf("child state = %+v, want inherited flag and image", child)
	}
	if _, err := w.Spawn("ghost", "orphan"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown parent error = %v, want ErrProcessNotFound", err)
	}
	if _, err := w.Spawn("root", "child"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate child error = %v, want ErrProcessExists", err)
	}
	parent, ok := w.Process("root")
	if !ok || !parent.NoNewPrivs {
		t.Fatalf("parent = %+v/%v, want flag still set", parent, ok)
	}
}

func TestSetNoNewPrivsIsIdempotent(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	first := mustFlag(t, w, "root")
	if !first.NoNewPrivs {
		t.Fatalf("first set state = %+v, want flag set", first)
	}
	second := mustFlag(t, w, "root")
	if !second.NoNewPrivs || second.Image != first.Image {
		t.Fatalf("second set state = %+v, want unchanged set flag", second)
	}
	if stats := w.Stats(); stats.Flagged != 1 || stats.Processes != 1 {
		t.Fatalf("stats = %+v, want one flagged process", stats)
	}
	if _, err := w.SetNoNewPrivs("ghost"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process error = %v, want ErrProcessNotFound", err)
	}
}

func TestClearNoNewPrivsAlwaysFails(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	if err := w.ClearNoNewPrivs("root"); !errors.Is(err, impl.ErrImmutableFlag) {
		t.Fatalf("clear before set error = %v, want ErrImmutableFlag", err)
	}
	mustFlag(t, w, "root")
	if err := w.ClearNoNewPrivs("root"); !errors.Is(err, impl.ErrImmutableFlag) {
		t.Fatalf("clear after set error = %v, want ErrImmutableFlag", err)
	}
	if state, ok := w.Process("root"); !ok || !state.NoNewPrivs {
		t.Fatalf("process after clear = %+v/%v, want flag still set", state, ok)
	}
	if err := w.ClearNoNewPrivs("ghost"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown clear error = %v, want ErrProcessNotFound", err)
	}
}

func TestRegisterFileValidatesAndRejectsDuplicate(t *testing.T) {
	w := newWarden(8)
	if err := w.RegisterFile(impl.FileProfile{Path: " ", SetID: true}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank path error = %v, want ErrInvalidRequest", err)
	}
	if err := w.RegisterFile(impl.FileProfile{Path: "/bin/bad", Capabilities: []string{" "}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank capability error = %v, want ErrInvalidRequest", err)
	}
	profile := impl.FileProfile{Path: "/usr/bin/helper", SetID: true, Capabilities: []string{"cap_sys_admin"}}
	mustRegister(t, w, profile)
	if err := w.RegisterFile(profile); !errors.Is(err, impl.ErrFileExists) {
		t.Fatalf("duplicate profile error = %v, want ErrFileExists", err)
	}
	stored, ok := w.File("/usr/bin/helper")
	if !ok || !stored.SetID || len(stored.Capabilities) != 1 {
		t.Fatalf("stored profile = %+v/%v, want the registered markers", stored, ok)
	}
	if _, ok := w.File("/usr/bin/ghost"); ok {
		t.Fatal("File reported an unknown profile")
	}
}

func TestExecWithoutFlagAllowsPrivilegedFile(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	mustRegister(t, w, impl.FileProfile{
		Path:               "/usr/bin/privileged",
		SetID:              true,
		Capabilities:       []string{"cap_sys_admin"},
		SecurityTransition: true,
	})
	decision, err := w.Exec(impl.ExecRequest{ProcessID: "root", Path: "/usr/bin/privileged"})
	if err != nil {
		t.Fatalf("Exec without flag failed: %v", err)
	}
	if !decision.Allowed || decision.NoNewPrivs || decision.Image != "/usr/bin/privileged" {
		t.Fatalf("decision = %+v, want an allowed exec with the unset flag", decision)
	}
	state, ok := w.Process("root")
	if !ok || state.Image != "/usr/bin/privileged" || state.NoNewPrivs {
		t.Fatalf("process after exec = %+v/%v, want replaced image and unset flag", state, ok)
	}
	if stats := w.Stats(); stats.Execs != 1 || stats.Denied != 0 {
		t.Fatalf("stats = %+v, want one exec and no denials", stats)
	}
}

func TestExecWithFlagDeniesSetIDAndKeepsImage(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	mustFlag(t, w, "root")
	mustRegister(t, w, impl.FileProfile{Path: "/usr/bin/setuid", SetID: true})
	decision, err := w.Exec(impl.ExecRequest{ProcessID: "root", Path: "/usr/bin/setuid"})
	if !errors.Is(err, impl.ErrExecDenied) {
		t.Fatalf("setid exec error = %v, want ErrExecDenied", err)
	}
	if decision.Allowed || !decision.NoNewPrivs || decision.Image != "/sbin/init" {
		t.Fatalf("decision = %+v, want a denied exec keeping /sbin/init", decision)
	}
	state, ok := w.Process("root")
	if !ok || state.Image != "/sbin/init" || !state.NoNewPrivs {
		t.Fatalf("process after denied exec = %+v/%v, want original image and set flag", state, ok)
	}
	if stats := w.Stats(); stats.Execs != 1 || stats.Denied != 1 {
		t.Fatalf("stats = %+v, want one exec and one denial", stats)
	}
}

func TestExecWithFlagDeniesSecurityTransition(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	mustFlag(t, w, "root")
	mustRegister(t, w, impl.FileProfile{Path: "/usr/bin/transition", SecurityTransition: true})
	if _, err := w.Exec(impl.ExecRequest{ProcessID: "root", Path: "/usr/bin/transition"}); !errors.Is(err, impl.ErrExecDenied) {
		t.Fatalf("transition exec error = %v, want ErrExecDenied", err)
	}
	if state, ok := w.Process("root"); !ok || state.Image != "/sbin/init" {
		t.Fatalf("process after transition = %+v/%v, want original image", state, ok)
	}
}

func TestExecWithFlagAllowsCleanFile(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	mustFlag(t, w, "root")
	mustRegister(t, w, impl.FileProfile{Path: "/usr/bin/clean"})
	decision, err := w.Exec(impl.ExecRequest{ProcessID: "root", Path: "/usr/bin/clean"})
	if err != nil {
		t.Fatalf("clean exec failed: %v", err)
	}
	if !decision.Allowed || !decision.NoNewPrivs || decision.Image != "/usr/bin/clean" {
		t.Fatalf("decision = %+v, want allowed exec with the set flag", decision)
	}
	state, ok := w.Process("root")
	if !ok || state.Image != "/usr/bin/clean" || !state.NoNewPrivs {
		t.Fatalf("process after clean exec = %+v/%v, want new image and set flag", state, ok)
	}
}

func TestExecUnknownProcessOrFileFailsClosed(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	if _, err := w.Exec(impl.ExecRequest{ProcessID: "ghost", Path: "/usr/bin/clean"}); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process error = %v, want ErrProcessNotFound", err)
	}
	mustFlag(t, w, "root")
	if _, err := w.Exec(impl.ExecRequest{ProcessID: "root", Path: "/usr/bin/ghost"}); !errors.Is(err, impl.ErrFileNotRegistered) {
		t.Fatalf("unknown file error = %v, want ErrFileNotRegistered", err)
	}
	if _, err := w.Exec(impl.ExecRequest{ProcessID: "root", Path: " "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank path error = %v, want ErrInvalidRequest", err)
	}
	if state, ok := w.Process("root"); !ok || state.Image != "/sbin/init" || !state.NoNewPrivs {
		t.Fatalf("process after failed execs = %+v/%v, want unchanged state", state, ok)
	}
}

func TestExecScriptKeepsFlag(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	mustFlag(t, w, "root")
	mustRegister(t, w, impl.FileProfile{Path: "/usr/bin/interpreter"})
	mustRegister(t, w, impl.FileProfile{Path: "/srv/script.sh"})
	decision, err := w.ExecScript("root", "/usr/bin/interpreter", "/srv/script.sh")
	if err != nil {
		t.Fatalf("ExecScript failed: %v", err)
	}
	if !decision.Allowed || decision.Image != "/usr/bin/interpreter" || !decision.NoNewPrivs {
		t.Fatalf("decision = %+v, want allowed interpreter exec with set flag", decision)
	}
	state, ok := w.Process("root")
	if !ok || state.Image != "/usr/bin/interpreter" || !state.NoNewPrivs {
		t.Fatalf("process after script exec = %+v/%v, want interpreter image and set flag", state, ok)
	}
	if _, err := w.ExecScript("root", "/usr/bin/interpreter", "/srv/missing.sh"); !errors.Is(err, impl.ErrFileNotRegistered) {
		t.Fatalf("unknown script error = %v, want ErrFileNotRegistered", err)
	}
	state, ok = w.Process("root")
	if !ok || state.Image != "/usr/bin/interpreter" {
		t.Fatalf("process after failed script = %+v/%v, want interpreter image", state, ok)
	}
}

func TestConcurrentExecUsesOneDecision(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	mustRegister(t, w, impl.FileProfile{Path: "/usr/bin/setuid", SetID: true})
	const flagWorkers = 16
	const execWorkers = 16
	var wg sync.WaitGroup
	decisions := make(chan impl.ExecDecision, execWorkers)
	errs := make(chan error, flagWorkers+execWorkers)
	for i := 0; i < flagWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := w.SetNoNewPrivs("root"); err != nil {
				errs <- err
			}
		}()
	}
	for i := 0; i < execWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decision, err := w.Exec(impl.ExecRequest{ProcessID: "root", Path: "/usr/bin/setuid"})
			if err != nil && !errors.Is(err, impl.ErrExecDenied) {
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
		t.Fatalf("concurrent operation error = %v, want only ErrExecDenied", err)
	}
	count := 0
	allowed := 0
	denied := 0
	for decision := range decisions {
		count++
		if decision.Allowed {
			allowed++
		} else {
			denied++
		}
		if decision.NoNewPrivs && decision.Allowed {
			t.Fatalf("decision = %+v, a set flag allowed a privileged file", decision)
		}
		if !decision.NoNewPrivs && !decision.Allowed {
			t.Fatalf("decision = %+v, an unset flag denied a privileged file", decision)
		}
	}
	if count != execWorkers || allowed+denied != execWorkers {
		t.Fatalf("decisions = %d (%d allowed, %d denied), want %d", count, allowed, denied, execWorkers)
	}
	if state, ok := w.Process("root"); !ok || !state.NoNewPrivs {
		t.Fatalf("process after concurrent run = %+v/%v, want flag set", state, ok)
	}
	if stats := w.Stats(); stats.Execs != execWorkers || stats.Denied != denied {
		t.Fatalf("stats = %+v, want %d execs and %d denials", stats, execWorkers, denied)
	}
}

func TestSnapshotRestorePreservesFlagsAndImages(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	if _, err := w.Spawn("root", "child"); err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	mustFlag(t, w, "child")
	mustRegister(t, w, impl.FileProfile{Path: "/usr/bin/clean"})
	mustRegister(t, w, impl.FileProfile{Path: "/usr/bin/setuid", SetID: true})
	if _, err := w.Exec(impl.ExecRequest{ProcessID: "child", Path: "/usr/bin/clean"}); err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWarden(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, ok := restored.Process("child")
	if !ok || !state.NoNewPrivs || state.Image != "/usr/bin/clean" || state.Parent != "root" {
		t.Fatalf("restored child = %+v/%v, want set flag on /usr/bin/clean", state, ok)
	}
	if err := restored.ClearNoNewPrivs("child"); !errors.Is(err, impl.ErrImmutableFlag) {
		t.Fatalf("clear after restore error = %v, want ErrImmutableFlag", err)
	}
	if restored.Stats() != w.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), w.Stats())
	}
	if _, err := restored.Exec(impl.ExecRequest{ProcessID: "child", Path: "/usr/bin/setuid"}); !errors.Is(err, impl.ErrExecDenied) {
		t.Fatalf("privileged exec after restore error = %v, want ErrExecDenied", err)
	}
	if state, ok := restored.Process("child"); !ok || state.Image != "/usr/bin/clean" {
		t.Fatalf("restored child after denied exec = %+v/%v, want /usr/bin/clean", state, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	w := newWarden(8)
	mustRoot(t, w, "root", "/sbin/init")
	if err := w.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	state, ok := w.Process("root")
	if !ok || state.NoNewPrivs || state.Image != "/sbin/init" {
		t.Fatalf("process after bad restore = %+v/%v, want the original root", state, ok)
	}
	if set := mustFlag(t, w, "root"); !set.NoNewPrivs {
		t.Fatalf("flag after bad restore = %+v, want it settable", set)
	}
}

func TestSpawnBudgetCapsProcesses(t *testing.T) {
	w := newWarden(2)
	mustRoot(t, w, "root", "/sbin/init")
	if _, err := w.Spawn("root", "child"); err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if _, err := w.Spawn("root", "third"); !errors.Is(err, impl.ErrProcessBudget) {
		t.Fatalf("budget error = %v, want ErrProcessBudget", err)
	}
	if stats := w.Stats(); stats.Processes != 2 {
		t.Fatalf("Processes = %d, want 2", stats.Processes)
	}
}
