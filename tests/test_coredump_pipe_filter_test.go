package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-sys-09"
)

func testConfig() impl.DumpConfig {
	return impl.DumpConfig{
		SuidDumpable:  2,
		MaxDumpBytes:  4096,
		ProcessBudget: 8192,
		GlobalBudget:  65536,
		MaxProcesses:  8,
	}
}

func newDumpFilter(t *testing.T, cfg impl.DumpConfig) *impl.CoredumpPipeFilter {
	t.Helper()
	filter, err := impl.NewCoredumpPipeFilter(cfg)
	if err != nil {
		t.Fatalf("NewCoredumpPipeFilter(%+v) error = %v", cfg, err)
	}
	if filter == nil {
		t.Fatal("NewCoredumpPipeFilter returned nil")
	}
	return filter
}

func mustRegisterProcess(t *testing.T, filter *impl.CoredumpPipeFilter, pid int, opts impl.ProcessOptions) {
	t.Helper()
	if err := filter.RegisterProcess(pid, opts); err != nil {
		t.Fatalf("RegisterProcess(%d, %+v) error = %v", pid, opts, err)
	}
}

func mustBeginDump(t *testing.T, filter *impl.CoredumpPipeFilter, req impl.DumpRequest) impl.Ticket {
	t.Helper()
	ticket, err := filter.BeginDump(req)
	if err != nil {
		t.Fatalf("BeginDump(%+v) error = %v", req, err)
	}
	return ticket
}

func mustFinishDump(t *testing.T, filter *impl.CoredumpPipeFilter, ticketID int, success bool) {
	t.Helper()
	if err := filter.FinishDump(ticketID, success); err != nil {
		t.Fatalf("FinishDump(%d, %v) error = %v", ticketID, success, err)
	}
}

func standardOptions() impl.ProcessOptions {
	return impl.ProcessOptions{
		Name:       "worker",
		Dumpable:   true,
		CoreLimit:  4096,
		FilterMask: 0xF,
	}
}

func TestNewCoredumpPipeFilterValidatesConfig(t *testing.T) {
	if _, err := impl.NewCoredumpPipeFilter(testConfig()); err != nil {
		t.Fatalf("NewCoredumpPipeFilter(valid) error = %v", err)
	}
	base := testConfig()
	cases := []struct {
		name string
		cfg  impl.DumpConfig
	}{
		{"suid mode", func() impl.DumpConfig { c := base; c.SuidDumpable = 3; return c }()},
		{"max dump zero", func() impl.DumpConfig { c := base; c.MaxDumpBytes = 0; return c }()},
		{"process budget negative", func() impl.DumpConfig { c := base; c.ProcessBudget = -1; return c }()},
		{"global budget zero", func() impl.DumpConfig { c := base; c.GlobalBudget = 0; return c }()},
		{"process cap zero", func() impl.DumpConfig { c := base; c.MaxProcesses = 0; return c }()},
		{"process cap large", func() impl.DumpConfig { c := base; c.MaxProcesses = 65; return c }()},
	}
	for _, tc := range cases {
		if _, err := impl.NewCoredumpPipeFilter(tc.cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("%s: error = %v, want ErrInvalidConfig", tc.name, err)
		}
	}
}

func TestRegisterProcessValidation(t *testing.T) {
	filter := newDumpFilter(t, testConfig())
	opts := standardOptions()

	if err := filter.RegisterProcess(0, opts); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("pid 0 error = %v, want ErrInvalidRequest", err)
	}
	emptyName := opts
	emptyName.Name = ""
	if err := filter.RegisterProcess(1, emptyName); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty name error = %v, want ErrInvalidRequest", err)
	}
	negativeLimit := opts
	negativeLimit.CoreLimit = -1
	if err := filter.RegisterProcess(1, negativeLimit); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative core limit error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterProcess(t, filter, 101, opts)
	if err := filter.RegisterProcess(101, opts); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate pid error = %v, want ErrProcessExists", err)
	}
	state, err := filter.ProcessState(101)
	if err != nil {
		t.Fatalf("ProcessState(101) error = %v", err)
	}
	if state.PID != 101 || state.Name != "worker" || state.Suid || !state.Dumpable || state.CoreLimit != 4096 || state.FilterMask != 0xF || state.UsedBytes != 0 || state.ReservedBytes != 0 || state.InProgress {
		t.Fatalf("registered state = %+v, want initial process state", state)
	}

	limitedCfg := testConfig()
	limitedCfg.MaxProcesses = 2
	limited := newDumpFilter(t, limitedCfg)
	mustRegisterProcess(t, limited, 201, opts)
	mustRegisterProcess(t, limited, 202, opts)
	if err := limited.RegisterProcess(203, opts); !errors.Is(err, impl.ErrProcessLimit) {
		t.Fatalf("third process error = %v, want ErrProcessLimit", err)
	}
}

func TestSuidDumpableZeroRejectsBeforeBudget(t *testing.T) {
	cfg := testConfig()
	cfg.SuidDumpable = 0
	filter := newDumpFilter(t, cfg)
	opts := standardOptions()
	opts.Suid = true
	mustRegisterProcess(t, filter, 301, opts)

	req := impl.DumpRequest{PID: 301, Size: 512, FilterMask: 0x1, Writable: false}
	if _, err := filter.BeginDump(req); !errors.Is(err, impl.ErrSuidDumpForbidden) {
		t.Fatalf("suid mode 0 BeginDump error = %v, want ErrSuidDumpForbidden", err)
	}
	admission, err := filter.Admit(req)
	if !errors.Is(err, impl.ErrSuidDumpForbidden) {
		t.Fatalf("suid mode 0 Admit error = %v, want ErrSuidDumpForbidden", err)
	}
	if admission.Allowed || admission.Reason != impl.ReasonSuidForbidden || admission.FilterMask != 0 || admission.Size != 0 {
		t.Fatalf("admission = %+v, want denied suid reason with zero fields", admission)
	}
	stats := filter.Stats()
	if stats.Admitted != 0 || stats.Rejected != 1 || stats.ReservedBytes != 0 || stats.ConsumedBytes != 0 {
		t.Fatalf("stats = %+v, want one rejection and untouched budgets", stats)
	}
	state, err := filter.ProcessState(301)
	if err != nil {
		t.Fatalf("ProcessState(301) error = %v", err)
	}
	if state.UsedBytes != 0 || state.ReservedBytes != 0 || state.InProgress {
		t.Fatalf("state = %+v, want no budget and no ticket", state)
	}
	if _, ok := filter.ActiveTicket(301); ok {
		t.Fatal("ActiveTicket(301) = true, want false")
	}
}

func TestSuidDumpableOneAllowsReadOnlyOnly(t *testing.T) {
	cfg := testConfig()
	cfg.SuidDumpable = 1
	filter := newDumpFilter(t, cfg)
	opts := standardOptions()
	opts.Suid = true
	mustRegisterProcess(t, filter, 401, opts)

	writable := impl.DumpRequest{PID: 401, Size: 512, FilterMask: 0x1, Writable: true}
	if _, err := filter.BeginDump(writable); !errors.Is(err, impl.ErrSuidReadOnly) {
		t.Fatalf("writable BeginDump error = %v, want ErrSuidReadOnly", err)
	}
	admission, err := filter.Admit(writable)
	if !errors.Is(err, impl.ErrSuidReadOnly) {
		t.Fatalf("writable Admit error = %v, want ErrSuidReadOnly", err)
	}
	if admission.Allowed || admission.Reason != impl.ReasonSuidReadOnly {
		t.Fatalf("admission = %+v, want read-only rejection", admission)
	}

	readOnly := writable
	readOnly.Writable = false
	ticket := mustBeginDump(t, filter, readOnly)
	if ticket.Writable || ticket.FilterMask != 0x1 || ticket.Size != 512 {
		t.Fatalf("ticket = %+v, want a read-only ticket for 512 bytes", ticket)
	}
	mustFinishDump(t, filter, ticket.ID, true)
	state, err := filter.ProcessState(401)
	if err != nil {
		t.Fatalf("ProcessState(401) error = %v", err)
	}
	if state.UsedBytes != 512 || state.InProgress {
		t.Fatalf("state = %+v, want 512 committed bytes and no ticket", state)
	}
}

func TestSuidDumpableTwoAndNonSuidProcess(t *testing.T) {
	cfg := testConfig()
	cfg.SuidDumpable = 2
	filter := newDumpFilter(t, cfg)
	opts := standardOptions()
	opts.Suid = true
	mustRegisterProcess(t, filter, 501, opts)

	ticket := mustBeginDump(t, filter, impl.DumpRequest{PID: 501, Size: 256, FilterMask: 0x3, Writable: true})
	if !ticket.Writable || ticket.FilterMask != 0x3 {
		t.Fatalf("ticket = %+v, want a writable suid ticket", ticket)
	}
	mustFinishDump(t, filter, ticket.ID, true)

	zeroCfg := testConfig()
	zeroCfg.SuidDumpable = 0
	zero := newDumpFilter(t, zeroCfg)
	plain := standardOptions()
	plain.Suid = false
	mustRegisterProcess(t, zero, 502, plain)
	plainTicket := mustBeginDump(t, zero, impl.DumpRequest{PID: 502, Size: 256, FilterMask: 0x3, Writable: true})
	if plainTicket.PID != 502 {
		t.Fatalf("ticket = %+v, want pid 502", plainTicket)
	}
	mustFinishDump(t, zero, plainTicket.ID, true)
}

func TestUnknownProcessAndNotDumpable(t *testing.T) {
	filter := newDumpFilter(t, testConfig())
	req := impl.DumpRequest{PID: 999, Size: 128, FilterMask: 0x1}
	if _, err := filter.BeginDump(req); !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("unknown pid BeginDump error = %v, want ErrUnknownProcess", err)
	}
	admission, err := filter.Admit(req)
	if !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("unknown pid Admit error = %v, want ErrUnknownProcess", err)
	}
	if admission.Allowed || admission.Reason != impl.ReasonUnknownProcess {
		t.Fatalf("admission = %+v, want unknown process rejection", admission)
	}

	opts := standardOptions()
	opts.Dumpable = false
	mustRegisterProcess(t, filter, 601, opts)
	req.PID = 601
	if _, err := filter.BeginDump(req); !errors.Is(err, impl.ErrNotDumpable) {
		t.Fatalf("not dumpable BeginDump error = %v, want ErrNotDumpable", err)
	}
	admission, err = filter.Admit(req)
	if !errors.Is(err, impl.ErrNotDumpable) || admission.Reason != impl.ReasonNotDumpable {
		t.Fatalf("not dumpable admission = %+v, error = %v", admission, err)
	}
	stats := filter.Stats()
	if stats.Rejected != 2 || stats.ReservedBytes != 0 || stats.ConsumedBytes != 0 {
		t.Fatalf("stats = %+v, want two rejections and untouched budgets", stats)
	}
}

func TestCoreLimitZeroPrecedesEmptyFilter(t *testing.T) {
	filter := newDumpFilter(t, testConfig())
	zeroCore := standardOptions()
	zeroCore.CoreLimit = 0
	zeroCore.FilterMask = 0
	mustRegisterProcess(t, filter, 701, zeroCore)

	req := impl.DumpRequest{PID: 701, Size: 100, FilterMask: 0}
	if _, err := filter.BeginDump(req); !errors.Is(err, impl.ErrCoreLimitZero) {
		t.Fatalf("zero core BeginDump error = %v, want ErrCoreLimitZero", err)
	}
	admission, err := filter.Admit(req)
	if !errors.Is(err, impl.ErrCoreLimitZero) || admission.Reason != impl.ReasonCoreLimitZero {
		t.Fatalf("zero core admission = %+v, error = %v, want core limit reason", admission, err)
	}

	zeroFilter := standardOptions()
	zeroFilter.CoreLimit = 4096
	zeroFilter.FilterMask = 0
	mustRegisterProcess(t, filter, 702, zeroFilter)
	req.PID = 702
	if _, err := filter.BeginDump(req); !errors.Is(err, impl.ErrFilterEmpty) {
		t.Fatalf("empty filter BeginDump error = %v, want ErrFilterEmpty", err)
	}
	admission, err = filter.Admit(req)
	if !errors.Is(err, impl.ErrFilterEmpty) || admission.Reason != impl.ReasonFilterEmpty {
		t.Fatalf("empty filter admission = %+v, error = %v, want empty filter reason", admission, err)
	}
	if stats := filter.Stats(); stats.Rejected != 2 || stats.ReservedBytes != 0 || stats.ConsumedBytes != 0 {
		t.Fatalf("stats = %+v, want two rejections and untouched budgets", stats)
	}
}

func TestFilterExpansionRejectedWithoutMutation(t *testing.T) {
	filter := newDumpFilter(t, testConfig())
	opts := standardOptions()
	opts.FilterMask = 0x3
	mustRegisterProcess(t, filter, 801, opts)

	req := impl.DumpRequest{PID: 801, Size: 256, FilterMask: 0x7}
	admission, err := filter.Admit(req)
	if !errors.Is(err, impl.ErrFilterExpansion) {
		t.Fatalf("expanding Admit error = %v, want ErrFilterExpansion", err)
	}
	if admission.Allowed || admission.Reason != impl.ReasonFilterExpansion || admission.FilterMask != 0 || admission.Size != 0 {
		t.Fatalf("admission = %+v, want filter expansion rejection with zero fields", admission)
	}
	if _, err := filter.BeginDump(req); !errors.Is(err, impl.ErrFilterExpansion) {
		t.Fatalf("expanding BeginDump error = %v, want ErrFilterExpansion", err)
	}
	mask, err := filter.FilterMask(801)
	if err != nil {
		t.Fatalf("FilterMask(801) error = %v", err)
	}
	if mask != 0x3 {
		t.Fatalf("filter mask = %#x, want 0x3", mask)
	}
	state, err := filter.ProcessState(801)
	if err != nil {
		t.Fatalf("ProcessState(801) error = %v", err)
	}
	if state.FilterMask != 0x3 || state.UsedBytes != 0 || state.ReservedBytes != 0 || state.InProgress {
		t.Fatalf("state = %+v, want unchanged filter and budgets", state)
	}
	if stats := filter.Stats(); stats.Rejected != 1 || stats.ReservedBytes != 0 || stats.ConsumedBytes != 0 {
		t.Fatalf("stats = %+v, want one rejection and untouched budgets", stats)
	}
}

func TestFilterShrinksAndEmptyFilterRejected(t *testing.T) {
	filter := newDumpFilter(t, testConfig())
	opts := standardOptions()
	opts.FilterMask = 0xF
	mustRegisterProcess(t, filter, 901, opts)

	req := impl.DumpRequest{PID: 901, Size: 300, FilterMask: 0x5}
	admission, err := filter.Admit(req)
	if err != nil {
		t.Fatalf("shrinking Admit error = %v", err)
	}
	if !admission.Allowed || admission.Reason != impl.ReasonAllowed || admission.FilterMask != 0x5 || admission.Size != 300 {
		t.Fatalf("admission = %+v, want allowed shrink to 0x5", admission)
	}
	ticket := mustBeginDump(t, filter, req)
	if ticket.FilterMask != 0x5 || ticket.Size != 300 {
		t.Fatalf("ticket = %+v, want effective filter 0x5 and size 300", ticket)
	}
	mustFinishDump(t, filter, ticket.ID, true)

	empty := impl.DumpRequest{PID: 901, Size: 100, FilterMask: 0}
	admission, err = filter.Admit(empty)
	if !errors.Is(err, impl.ErrFilterEmpty) || admission.Reason != impl.ReasonFilterEmpty {
		t.Fatalf("empty admission = %+v, error = %v, want ErrFilterEmpty", admission, err)
	}
	stats := filter.Stats()
	if stats.Admitted != 1 || stats.Completed != 1 || stats.Rejected != 0 || stats.ConsumedBytes != 300 {
		t.Fatalf("stats = %+v, want one completed 300 byte dump", stats)
	}
}

func TestDumpSizeAndCoreLimitTruncation(t *testing.T) {
	filter := newDumpFilter(t, testConfig())
	truncated := standardOptions()
	truncated.CoreLimit = 1024
	mustRegisterProcess(t, filter, 1001, truncated)

	ticket := mustBeginDump(t, filter, impl.DumpRequest{PID: 1001, Size: 8192, FilterMask: 0xF})
	if ticket.Size != 1024 {
		t.Fatalf("ticket size = %d, want 1024 after RLIMIT_CORE truncation", ticket.Size)
	}
	mustFinishDump(t, filter, ticket.ID, true)

	uncapped := standardOptions()
	uncapped.CoreLimit = 8192
	mustRegisterProcess(t, filter, 1002, uncapped)
	if _, err := filter.BeginDump(impl.DumpRequest{PID: 1002, Size: 8192, FilterMask: 0xF}); !errors.Is(err, impl.ErrDumpTooLarge) {
		t.Fatalf("oversized dump error = %v, want ErrDumpTooLarge", err)
	}
	for _, size := range []int64{0, -1} {
		if _, err := filter.Admit(impl.DumpRequest{PID: 1001, Size: size, FilterMask: 0x1}); !errors.Is(err, impl.ErrInvalidSize) {
			t.Fatalf("size %d error = %v, want ErrInvalidSize", size, err)
		}
	}
	state, err := filter.ProcessState(1002)
	if err != nil {
		t.Fatalf("ProcessState(1002) error = %v", err)
	}
	if state.UsedBytes != 0 || state.ReservedBytes != 0 {
		t.Fatalf("state = %+v, want no budget consumed by rejected dump", state)
	}
}

func TestProcessBudgetCap(t *testing.T) {
	cfg := testConfig()
	cfg.ProcessBudget = 1000
	cfg.GlobalBudget = 100000
	filter := newDumpFilter(t, cfg)
	mustRegisterProcess(t, filter, 1101, standardOptions())

	first := mustBeginDump(t, filter, impl.DumpRequest{PID: 1101, Size: 600, FilterMask: 0xF})
	mustFinishDump(t, filter, first.ID, true)
	if _, err := filter.BeginDump(impl.DumpRequest{PID: 1101, Size: 500, FilterMask: 0xF}); !errors.Is(err, impl.ErrProcessBudget) {
		t.Fatalf("over process budget error = %v, want ErrProcessBudget", err)
	}
	state, err := filter.ProcessState(1101)
	if err != nil {
		t.Fatalf("ProcessState(1101) error = %v", err)
	}
	if state.UsedBytes != 600 || state.ReservedBytes != 0 {
		t.Fatalf("state = %+v, want 600 used bytes and no reservation", state)
	}

	second := mustBeginDump(t, filter, impl.DumpRequest{PID: 1101, Size: 400, FilterMask: 0xF})
	mustFinishDump(t, filter, second.ID, true)
	if _, err := filter.BeginDump(impl.DumpRequest{PID: 1101, Size: 1, FilterMask: 0xF}); !errors.Is(err, impl.ErrProcessBudget) {
		t.Fatalf("exhausted process budget error = %v, want ErrProcessBudget", err)
	}
	if stats := filter.Stats(); stats.ConsumedBytes != 1000 || stats.Completed != 2 || stats.ReservedBytes != 0 {
		t.Fatalf("stats = %+v, want 1000 consumed bytes and two completions", stats)
	}
}

func TestGlobalBudgetCap(t *testing.T) {
	cfg := testConfig()
	cfg.ProcessBudget = 1000
	cfg.GlobalBudget = 1000
	filter := newDumpFilter(t, cfg)
	mustRegisterProcess(t, filter, 1201, standardOptions())
	mustRegisterProcess(t, filter, 1202, standardOptions())

	first := mustBeginDump(t, filter, impl.DumpRequest{PID: 1201, Size: 600, FilterMask: 0xF})
	if _, err := filter.BeginDump(impl.DumpRequest{PID: 1202, Size: 500, FilterMask: 0xF}); !errors.Is(err, impl.ErrGlobalBudget) {
		t.Fatalf("global budget error = %v, want ErrGlobalBudget", err)
	}
	state, err := filter.ProcessState(1202)
	if err != nil {
		t.Fatalf("ProcessState(1202) error = %v", err)
	}
	if state.UsedBytes != 0 || state.ReservedBytes != 0 || state.InProgress {
		t.Fatalf("state = %+v, want no budget and no ticket", state)
	}

	mustFinishDump(t, filter, first.ID, false)
	second := mustBeginDump(t, filter, impl.DumpRequest{PID: 1202, Size: 500, FilterMask: 0xF})
	mustFinishDump(t, filter, second.ID, true)
	if _, err := filter.BeginDump(impl.DumpRequest{PID: 1201, Size: 600, FilterMask: 0xF}); !errors.Is(err, impl.ErrGlobalBudget) {
		t.Fatalf("exhausted global budget error = %v, want ErrGlobalBudget", err)
	}
	if stats := filter.Stats(); stats.ConsumedBytes != 500 || stats.Completed != 1 || stats.Aborted != 1 || stats.ReservedBytes != 0 {
		t.Fatalf("stats = %+v, want 500 consumed bytes, one completion and one abort", stats)
	}
}

func TestConcurrentDumpSingleTicket(t *testing.T) {
	cfg := testConfig()
	cfg.ProcessBudget = 1 << 20
	cfg.GlobalBudget = 1 << 20
	filter := newDumpFilter(t, cfg)
	mustRegisterProcess(t, filter, 1301, standardOptions())

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	tickets := make(chan impl.Ticket, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticket, err := filter.BeginDump(impl.DumpRequest{PID: 1301, Size: 128, FilterMask: 0xF})
			if err != nil {
				errs <- err
				return
			}
			tickets <- ticket
		}()
	}
	wg.Wait()
	close(errs)
	close(tickets)

	inProgress := 0
	for err := range errs {
		if !errors.Is(err, impl.ErrDumpInProgress) {
			t.Fatalf("concurrent BeginDump error = %v, want ErrDumpInProgress", err)
		}
		inProgress++
	}
	admitted := 0
	for range tickets {
		admitted++
	}
	if admitted != 1 || inProgress != workers-1 {
		t.Fatalf("admitted = %d, in progress = %d, want 1 and %d", admitted, inProgress, workers-1)
	}
	active, ok := filter.ActiveTicket(1301)
	if !ok || active.PID != 1301 || active.Size != 128 {
		t.Fatalf("active ticket = %+v, ok = %v, want one 128 byte ticket", active, ok)
	}
	if stats := filter.Stats(); stats.Admitted != 1 || stats.Rejected != workers-1 || stats.ReservedBytes != 128 {
		t.Fatalf("stats = %+v, want one admitted and %d rejected", stats, workers-1)
	}
	mustFinishDump(t, filter, active.ID, false)
}

func TestFinishDumpCommitAndAbort(t *testing.T) {
	filter := newDumpFilter(t, testConfig())
	mustRegisterProcess(t, filter, 1401, standardOptions())

	committed := mustBeginDump(t, filter, impl.DumpRequest{PID: 1401, Size: 400, FilterMask: 0xF})
	mustFinishDump(t, filter, committed.ID, true)
	state, err := filter.ProcessState(1401)
	if err != nil {
		t.Fatalf("ProcessState(1401) error = %v", err)
	}
	if state.UsedBytes != 400 || state.InProgress {
		t.Fatalf("state = %+v, want 400 committed bytes and no ticket", state)
	}
	if err := filter.FinishDump(committed.ID, true); !errors.Is(err, impl.ErrUnknownTicket) {
		t.Fatalf("double finish error = %v, want ErrUnknownTicket", err)
	}
	if err := filter.FinishDump(9999, false); !errors.Is(err, impl.ErrUnknownTicket) {
		t.Fatalf("unknown ticket error = %v, want ErrUnknownTicket", err)
	}

	aborted := mustBeginDump(t, filter, impl.DumpRequest{PID: 1401, Size: 300, FilterMask: 0xF})
	mustFinishDump(t, filter, aborted.ID, false)
	state, err = filter.ProcessState(1401)
	if err != nil {
		t.Fatalf("ProcessState(1401) error = %v", err)
	}
	if state.UsedBytes != 400 || state.ReservedBytes != 0 || state.InProgress {
		t.Fatalf("state = %+v, want the aborted reservation refunded", state)
	}
	stats := filter.Stats()
	if stats.Admitted != 2 || stats.Completed != 1 || stats.Aborted != 1 || stats.ReservedBytes != 0 || stats.ConsumedBytes != 400 {
		t.Fatalf("stats = %+v, want two admissions, one completion, one abort", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	cfg := testConfig()
	filter := newDumpFilter(t, cfg)
	mustRegisterProcess(t, filter, 1501, standardOptions())
	second := standardOptions()
	second.FilterMask = 0x3
	mustRegisterProcess(t, filter, 1502, second)

	first := mustBeginDump(t, filter, impl.DumpRequest{PID: 1501, Size: 256, FilterMask: 0xF})
	mustFinishDump(t, filter, first.ID, true)
	if err := filter.SetFilterMask(1502, 0x1); err != nil {
		t.Fatalf("SetFilterMask(1502) error = %v", err)
	}
	snapshot, err := filter.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v", err)
	}
	if len(snapshot) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	inflight := mustBeginDump(t, filter, impl.DumpRequest{PID: 1502, Size: 128, FilterMask: 0x1})
	if _, err := filter.Snapshot(); !errors.Is(err, impl.ErrDumpInProgress) {
		t.Fatalf("Snapshot with inflight error = %v, want ErrDumpInProgress", err)
	}
	if err := filter.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil Restore error = %v, want ErrBadSnapshot", err)
	}
	if err := filter.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage Restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := filter.ActiveTicket(1502); !ok {
		t.Fatal("rejected Restore changed the inflight ticket")
	}

	mustFinishDump(t, filter, inflight.ID, false)
	if err := filter.SetSuidDumpable(0); err != nil {
		t.Fatalf("SetSuidDumpable(0) error = %v", err)
	}
	mustRegisterProcess(t, filter, 1503, standardOptions())
	if err := filter.Restore(snapshot); err != nil {
		t.Fatalf("Restore error = %v", err)
	}
	if got := filter.Config(); got != cfg {
		t.Fatalf("Config after restore = %+v, want %+v", got, cfg)
	}
	if got := filter.SuidDumpable(); got != 2 {
		t.Fatalf("SuidDumpable after restore = %d, want 2", got)
	}
	state, err := filter.ProcessState(1501)
	if err != nil {
		t.Fatalf("ProcessState(1501) error = %v", err)
	}
	if state.FilterMask != 0xF || state.UsedBytes != 256 {
		t.Fatalf("restored state = %+v, want filter 0xF and 256 used bytes", state)
	}
	state, err = filter.ProcessState(1502)
	if err != nil {
		t.Fatalf("ProcessState(1502) error = %v", err)
	}
	if state.FilterMask != 0x1 || state.UsedBytes != 0 {
		t.Fatalf("restored state = %+v, want filter 0x1 and no used bytes", state)
	}
	if _, err := filter.ProcessState(1503); !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("ProcessState(1503) error = %v, want ErrUnknownProcess", err)
	}
	stats := filter.Stats()
	if stats.Admitted != 1 || stats.Completed != 1 || stats.Aborted != 0 || stats.ReservedBytes != 0 || stats.ConsumedBytes != 256 {
		t.Fatalf("restored stats = %+v, want the pre-snapshot counters", stats)
	}

	resumed := mustBeginDump(t, filter, impl.DumpRequest{PID: 1501, Size: 100, FilterMask: 0xF})
	if resumed.ID != 2 {
		t.Fatalf("resumed ticket id = %d, want 2 from the restored counter", resumed.ID)
	}
	mustFinishDump(t, filter, resumed.ID, true)
}
