package task

import (
	"errors"
	"slices"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-vuln-03"
)

func newPickleJail(cfg impl.PickleConfig) *impl.PickleOpcodeJail {
	return impl.NewPickleOpcodeJail(cfg)
}

func allowOpcodes(t *testing.T, j *impl.PickleOpcodeJail, ops ...string) {
	t.Helper()
	for _, op := range ops {
		if err := j.AllowOpcode(op); err != nil {
			t.Fatalf("AllowOpcode(%q) failed: %v", op, err)
		}
	}
}

func pickleStream(lines ...string) []byte {
	out := []byte("PJ1\n")
	for _, line := range lines {
		out = append(out, line...)
		out = append(out, '\n')
	}
	return out
}

func mustValidate(t *testing.T, j *impl.PickleOpcodeJail, stream []byte) impl.StreamResult {
	t.Helper()
	res, err := j.Validate(stream)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	return res
}

func TestAllowOpcodeValidatesNames(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{})
	for _, op := range []string{"", " ", "int", "MARK", "NO NE"} {
		if err := j.AllowOpcode(op); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("AllowOpcode(%q) error = %v, want ErrInvalidRequest", op, err)
		}
	}
	allowOpcodes(t, j, impl.OpNone, impl.OpInt, impl.OpNone)
	if got := j.AllowedOpcodes(); !slices.Equal(got, []string{impl.OpInt, impl.OpNone}) {
		t.Fatalf("allowed opcodes = %v, want [INT NONE]", got)
	}
	got := j.AllowedOpcodes()
	got[0] = "BROKEN"
	if again := j.AllowedOpcodes(); again[0] != impl.OpInt {
		t.Fatalf("AllowedOpcodes leaked internal storage: %v", again)
	}
}

func TestAllowGlobalValidatesDottedNames(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{})
	bad := [][2]string{
		{"", "x"},
		{"os", ""},
		{"os.system", "x"},
		{"os", "sys tem"},
		{"os", "sys-tem"},
		{"o s", "system"},
	}
	for _, pair := range bad {
		if err := j.AllowGlobal(pair[0], pair[1]); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("AllowGlobal(%q, %q) error = %v, want ErrInvalidRequest", pair[0], pair[1], err)
		}
	}
	if err := j.AllowGlobal("os", "system"); err != nil {
		t.Fatalf("AllowGlobal(os, system) failed: %v", err)
	}
	if err := j.AllowGlobal("builtins", "len"); err != nil {
		t.Fatalf("AllowGlobal(builtins, len) failed: %v", err)
	}
	if err := j.AllowGlobal("os", "system"); err != nil {
		t.Fatalf("repeated AllowGlobal failed: %v", err)
	}
	if got := j.AllowedGlobals(); !slices.Equal(got, []string{"builtins.len", "os.system"}) {
		t.Fatalf("allowed globals = %v, want [builtins.len os.system]", got)
	}
}

func TestDecodeRejectsMalformedStreams(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{})
	bad := [][]byte{
		nil,
		[]byte(""),
		[]byte("PJ2\nSTOP\n"),
		[]byte("PJ1\n"),
		[]byte("PJ1\nSTOP"),
		[]byte("PJ1\nnone\nSTOP\n"),
		[]byte("PJ1\nNONE extra\nSTOP\n"),
		[]byte("PJ1\nINT\nSTOP\n"),
		[]byte("PJ1\n INT 1\nSTOP\n"),
		[]byte("PJ1\n\nSTOP\n"),
	}
	for _, stream := range bad {
		if _, err := j.Decode(stream); !errors.Is(err, impl.ErrBadStream) {
			t.Fatalf("Decode(%q) error = %v, want ErrBadStream", stream, err)
		}
	}
	instructions, err := j.Decode(pickleStream("INT 42", "PUT 0", "STOP"))
	if err != nil {
		t.Fatalf("Decode of a well formed stream failed: %v", err)
	}
	if len(instructions) != 3 {
		t.Fatalf("instructions = %+v, want three", instructions)
	}
	if instructions[0].Op != impl.OpInt || instructions[0].Arg != "42" || instructions[0].Line != 1 {
		t.Fatalf("first instruction = %+v, want INT 42 on line 1", instructions[0])
	}
	if instructions[2].Op != impl.OpStop || instructions[2].Arg != "" {
		t.Fatalf("last instruction = %+v, want STOP", instructions[2])
	}
}

func TestValidateRejectsUnadmittedOpcode(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{})
	allowOpcodes(t, j, impl.OpNone, impl.OpStop)
	if _, err := j.Validate(pickleStream("EXEC 1", "STOP")); !errors.Is(err, impl.ErrOpcode) {
		t.Fatalf("unadmitted opcode error = %v, want ErrOpcode", err)
	}
	if _, err := j.Validate(pickleStream("INT 1", "STOP")); !errors.Is(err, impl.ErrOpcode) {
		t.Fatalf("unadmitted INT error = %v, want ErrOpcode", err)
	}
	if stats := j.Stats(); stats.Validations != 2 || stats.Accepted != 0 || stats.Rejected != 2 {
		t.Fatalf("stats = %+v, want two rejections", stats)
	}
}

func TestValidateRequiresStop(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{})
	allowOpcodes(t, j, impl.OpNone)
	if _, err := j.Validate(pickleStream("NONE")); !errors.Is(err, impl.ErrNoStop) {
		t.Fatalf("missing stop error = %v, want ErrNoStop", err)
	}
	if stats := j.Stats(); stats.Rejected != 1 || stats.Accepted != 0 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
}

func TestValidateRejectsStackUnderflow(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{MaxStackDepth: 8})
	allowOpcodes(t, j, impl.OpNone, impl.OpPop, impl.OpDup, impl.OpTuple, impl.OpPut, impl.OpStop)
	streams := [][]byte{
		pickleStream("POP", "STOP"),
		pickleStream("DUP", "STOP"),
		pickleStream("TUPLE 2", "STOP"),
		pickleStream("NONE", "TUPLE 2", "STOP"),
		pickleStream("PUT 0", "STOP"),
	}
	for _, stream := range streams {
		if _, err := j.Validate(stream); !errors.Is(err, impl.ErrStackUnderflow) {
			t.Fatalf("Validate(%q) error = %v, want ErrStackUnderflow", stream, err)
		}
	}
	if stats := j.Stats(); stats.Rejected != len(streams) {
		t.Fatalf("rejections = %d, want %d", stats.Rejected, len(streams))
	}
}

func TestStackAndStreamBudget(t *testing.T) {
	stack := newPickleJail(impl.PickleConfig{MaxStackDepth: 2})
	allowOpcodes(t, stack, impl.OpNone, impl.OpStop)
	if _, err := stack.Validate(pickleStream("NONE", "NONE", "NONE", "STOP")); !errors.Is(err, impl.ErrStackBudget) {
		t.Fatalf("stack budget error = %v, want ErrStackBudget", err)
	}
	if _, err := stack.Validate(pickleStream("NONE", "NONE", "STOP")); err != nil {
		t.Fatalf("stack at the exact bound failed: %v", err)
	}
	streamBytes := newPickleJail(impl.PickleConfig{MaxStreamBytes: 8})
	allowOpcodes(t, streamBytes, impl.OpNone, impl.OpStop)
	if _, err := streamBytes.Validate(pickleStream("NONE", "STOP")); !errors.Is(err, impl.ErrStreamBudget) {
		t.Fatalf("stream budget error = %v, want ErrStreamBudget", err)
	}
}

func TestMemoSequentialWrites(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{MaxMemo: 4, MaxStackDepth: 8})
	allowOpcodes(t, j, impl.OpInt, impl.OpNone, impl.OpPut, impl.OpGet, impl.OpStop)
	res := mustValidate(t, j, pickleStream("INT 7", "PUT 0", "NONE", "PUT 1", "GET 0", "STOP"))
	if res.Memo != 2 || res.Stack != 3 || res.Ops != 5 || res.Objects != 0 {
		t.Fatalf("result = %+v, want two memo entries, depth 3 and five ops", res)
	}
	if stats := j.Stats(); stats.Accepted != 1 || stats.Ops != 5 {
		t.Fatalf("stats = %+v, want one accepted stream with five ops", stats)
	}
}

func TestMemoWritesMustBeInOrder(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{MaxMemo: 4})
	allowOpcodes(t, j, impl.OpNone, impl.OpPut, impl.OpStop)
	if _, err := j.Validate(pickleStream("NONE", "PUT 1", "STOP")); !errors.Is(err, impl.ErrMemoOrder) {
		t.Fatalf("first memo write error = %v, want ErrMemoOrder", err)
	}
	if _, err := j.Validate(pickleStream("NONE", "PUT 0", "NONE", "PUT 2", "STOP")); !errors.Is(err, impl.ErrMemoOrder) {
		t.Fatalf("skipped memo write error = %v, want ErrMemoOrder", err)
	}
	if stats := j.Stats(); stats.Rejected != 2 {
		t.Fatalf("rejections = %d, want 2", stats.Rejected)
	}
}

func TestMemoReferenceMustBeWritten(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{MaxMemo: 4, MaxStackDepth: 8})
	allowOpcodes(t, j, impl.OpNone, impl.OpPut, impl.OpGet, impl.OpStop)
	if _, err := j.Validate(pickleStream("GET 0", "STOP")); !errors.Is(err, impl.ErrMemoUnwritten) {
		t.Fatalf("empty memo reference error = %v, want ErrMemoUnwritten", err)
	}
	if _, err := j.Validate(pickleStream("NONE", "PUT 0", "GET 1", "STOP")); !errors.Is(err, impl.ErrMemoUnwritten) {
		t.Fatalf("future memo reference error = %v, want ErrMemoUnwritten", err)
	}
}

func TestGlobalResolutionIsExact(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{MaxStackDepth: 8})
	allowOpcodes(t, j, impl.OpGlobal, impl.OpStop)
	if err := j.AllowGlobal("builtins", "len"); err != nil {
		t.Fatalf("AllowGlobal failed: %v", err)
	}
	if err := j.AllowGlobal("os", "system"); err != nil {
		t.Fatalf("AllowGlobal failed: %v", err)
	}
	res := mustValidate(t, j, pickleStream("GLOBAL builtins.len", "STOP"))
	if res.Stack != 1 || !slices.Equal(res.Globals, []string{"builtins.len"}) {
		t.Fatalf("result = %+v, want one resolved builtins.len", res)
	}
	if _, err := j.Validate(pickleStream("GLOBAL builtins.lenx", "STOP")); !errors.Is(err, impl.ErrGlobalDenied) {
		t.Fatalf("suffix global error = %v, want ErrGlobalDenied", err)
	}
	if _, err := j.Validate(pickleStream("GLOBAL builtins", "STOP")); !errors.Is(err, impl.ErrBadStream) {
		t.Fatalf("undotted global error = %v, want ErrBadStream", err)
	}
	if stats := j.Stats(); stats.Globals != 1 || stats.Accepted != 1 || stats.Rejected != 2 {
		t.Fatalf("stats = %+v, want one accepted and two rejected", stats)
	}
}

func TestGlobalDeniedStopsValidation(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{MaxStackDepth: 8})
	allowOpcodes(t, j, impl.OpGlobal, impl.OpInt, impl.OpStop)
	stream := pickleStream("GLOBAL os.system", "INT 1", "STOP")
	if _, err := j.Validate(stream); !errors.Is(err, impl.ErrGlobalDenied) {
		t.Fatalf("denied global error = %v, want ErrGlobalDenied", err)
	}
	if stats := j.Stats(); stats.Accepted != 0 || stats.Rejected != 1 || stats.Globals != 0 {
		t.Fatalf("stats after denial = %+v, want a single rejection", stats)
	}
	if err := j.AllowGlobal("os", "system"); err != nil {
		t.Fatalf("AllowGlobal failed: %v", err)
	}
	res := mustValidate(t, j, stream)
	if res.Ops != 2 || res.Stack != 2 || !slices.Equal(res.Globals, []string{"os.system"}) {
		t.Fatalf("result after admission = %+v, want two ops with os.system resolved", res)
	}
	if stats := j.Stats(); stats.Accepted != 1 || stats.Globals != 1 {
		t.Fatalf("stats after admission = %+v, want one accepted validation", stats)
	}
}

func TestObjectBudgetAndResultShape(t *testing.T) {
	budget := newPickleJail(impl.PickleConfig{MaxObjects: 1, MaxStackDepth: 8})
	allowOpcodes(t, budget, impl.OpTuple, impl.OpList, impl.OpStop)
	if _, err := budget.Validate(pickleStream("TUPLE 0", "LIST 0", "STOP")); !errors.Is(err, impl.ErrObjectBudget) {
		t.Fatalf("object budget error = %v, want ErrObjectBudget", err)
	}
	j := newPickleJail(impl.PickleConfig{MaxObjects: 4, MaxStackDepth: 8, MaxMemo: 4})
	allowOpcodes(t, j, impl.OpInt, impl.OpStr, impl.OpTuple, impl.OpPut, impl.OpGet, impl.OpNone, impl.OpList, impl.OpStop)
	res := mustValidate(t, j, pickleStream("INT 1", "STR alpha", "TUPLE 2", "PUT 0", "GET 0", "NONE", "LIST 2", "STOP"))
	if res.Ops != 7 || res.Stack != 2 || res.Memo != 1 || res.Objects != 2 || len(res.Globals) != 0 {
		t.Fatalf("result = %+v, want seven ops, depth 2, one memo entry and two objects", res)
	}
}

func TestConcurrentValidationUsesOneRuleSnapshot(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{MaxOps: 4, MaxStackDepth: 4, MaxObjects: 2, MaxStreamBytes: 64})
	allowOpcodes(t, j, impl.OpNone, impl.OpStop)
	stream := pickleStream("INT 1", "STOP")

	const workers = 8
	const rounds = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for round := 0; round < rounds; round++ {
				_, err := j.Validate(stream)
				if err != nil && !errors.Is(err, impl.ErrOpcode) {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := j.AllowOpcode(impl.OpInt); err != nil {
			errs <- err
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent validation error: %v", err)
	}
	stats := j.Stats()
	total := workers * rounds
	if stats.Validations != total || stats.Accepted+stats.Rejected != total {
		t.Fatalf("stats = %+v, want %d balanced validations", stats, total)
	}
	res := mustValidate(t, j, stream)
	if res.Ops != 1 || res.Stack != 1 {
		t.Fatalf("result after admission = %+v, want one op at depth 1", res)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	j := newPickleJail(impl.PickleConfig{MaxOps: 8, MaxStackDepth: 8, MaxMemo: 4, MaxObjects: 4, MaxStreamBytes: 128})
	allowOpcodes(t, j, impl.OpInt, impl.OpPut, impl.OpGlobal, impl.OpStop)
	if err := j.AllowGlobal("builtins", "len"); err != nil {
		t.Fatalf("AllowGlobal failed: %v", err)
	}
	stream := pickleStream("INT 5", "PUT 0", "GLOBAL builtins.len", "STOP")
	before := mustValidate(t, j, stream)
	data, err := j.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPickleJail(impl.PickleConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if cfg := restored.Config(); cfg.MaxOps != 8 || cfg.MaxStackDepth != 8 || cfg.MaxStreamBytes != 128 {
		t.Fatalf("restored config = %+v, want the original bounds", cfg)
	}
	if got := restored.AllowedOpcodes(); !slices.Equal(got, j.AllowedOpcodes()) {
		t.Fatalf("restored opcodes = %v, want %v", got, j.AllowedOpcodes())
	}
	if got := restored.AllowedGlobals(); !slices.Equal(got, []string{"builtins.len"}) {
		t.Fatalf("restored globals = %v, want [builtins.len]", got)
	}
	if restored.Stats() != j.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), j.Stats())
	}
	after := mustValidate(t, restored, stream)
	if after.Ops != before.Ops || after.Stack != before.Stack || after.Memo != before.Memo ||
		after.Objects != before.Objects || !slices.Equal(after.Globals, before.Globals) {
		t.Fatalf("restored result = %+v, want %+v", after, before)
	}
	stateBefore := restored.Stats()
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if restored.Stats() != stateBefore {
		t.Fatalf("stats after bad restore = %+v, want %+v", restored.Stats(), stateBefore)
	}
	if err := restored.AllowOpcode(impl.OpTuple); err != nil {
		t.Fatalf("AllowOpcode after restore failed: %v", err)
	}
	if _, err := restored.Validate(pickleStream("TUPLE 0", "STOP")); err != nil {
		t.Fatalf("validate after restore failed: %v", err)
	}
}
