package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-net-13"
)

var (
	tupleA = impl.FourTuple{SourceAddr: "10.1.0.5", SourcePort: 40001, DestAddr: "10.2.0.9", DestPort: 8443, Protocol: "tcp"}
	tupleB = impl.FourTuple{SourceAddr: "10.1.0.6", SourcePort: 40002, DestAddr: "10.2.0.10", DestPort: 9443, Protocol: "tcp"}
)

func newGuard(maxMappings, maxBypass int) *impl.TransparentProxyOriginGuard {
	return impl.NewTransparentProxyOriginGuard(impl.OriginConfig{MaxMappings: maxMappings, MaxBypass: maxBypass}, "127.0.0.1", 15001)
}

func TestBypassAddressSetValidatesAndCaps(t *testing.T) {
	g := newGuard(4, 3)
	if err := g.AddBypassAddress(""); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("blank address error = %v, want ErrInvalidArgument", err)
	}
	if err := g.AddBypassAddress("10.9.0.1"); err != nil {
		t.Fatalf("AddBypassAddress failed: %v", err)
	}
	if err := g.AddBypassAddress("10.9.0.1"); err != nil {
		t.Fatalf("repeated AddBypassAddress failed: %v", err)
	}
	addrs, ports := g.BypassSize()
	if addrs != 1 || ports != 0 {
		t.Fatalf("bypass size = %d/%d, want 1/0", addrs, ports)
	}
	if err := g.AddBypassAddress("10.9.0.2"); err != nil {
		t.Fatalf("second address failed: %v", err)
	}
	if err := g.AddBypassAddress("10.9.0.3"); err != nil {
		t.Fatalf("third address failed: %v", err)
	}
	if err := g.AddBypassAddress("10.9.0.4"); !errors.Is(err, impl.ErrBypassBudget) {
		t.Fatalf("over-cap address error = %v, want ErrBypassBudget", err)
	}
}

func TestBypassPortSetValidatesAndCaps(t *testing.T) {
	g := newGuard(4, 2)
	if err := g.AddBypassPort(0); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero port error = %v, want ErrInvalidArgument", err)
	}
	if err := g.AddBypassPort(70000); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("oversized port error = %v, want ErrInvalidArgument", err)
	}
	if err := g.AddBypassPort(443); err != nil {
		t.Fatalf("AddBypassPort(443) failed: %v", err)
	}
	if err := g.AddBypassPort(443); err != nil {
		t.Fatalf("repeated AddBypassPort(443) failed: %v", err)
	}
	if err := g.AddBypassPort(8443); err != nil {
		t.Fatalf("AddBypassPort(8443) failed: %v", err)
	}
	if err := g.AddBypassPort(9443); !errors.Is(err, impl.ErrBypassBudget) {
		t.Fatalf("over-cap port error = %v, want ErrBypassBudget", err)
	}
	addrs, ports := g.BypassSize()
	if addrs != 0 || ports != 2 {
		t.Fatalf("bypass size = %d/%d, want 0/2", addrs, ports)
	}
}

func TestRegisterValidatesTuple(t *testing.T) {
	g := newGuard(4, 4)
	bad := []impl.FourTuple{
		{SourceAddr: "", SourcePort: 40001, DestAddr: "10.2.0.9", DestPort: 8443, Protocol: "tcp"},
		{SourceAddr: "10.1.0.5", SourcePort: 40001, DestAddr: "", DestPort: 8443, Protocol: "tcp"},
		{SourceAddr: "10.1.0.5", SourcePort: 40001, DestAddr: "10.2.0.9", DestPort: 8443, Protocol: ""},
		{SourceAddr: "10.1.0.5", SourcePort: 0, DestAddr: "10.2.0.9", DestPort: 8443, Protocol: "tcp"},
		{SourceAddr: "10.1.0.5", SourcePort: 40001, DestAddr: "10.2.0.9", DestPort: 70000, Protocol: "tcp"},
	}
	for i, tuple := range bad {
		if _, err := g.Register(tuple, "10.2.0.9", 8443); !errors.Is(err, impl.ErrInvalidArgument) {
			t.Fatalf("bad tuple %d error = %v, want ErrInvalidArgument", i, err)
		}
	}
	if _, err := g.Register(tupleA, "", 8443); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("blank origin error = %v, want ErrInvalidArgument", err)
	}
	if _, err := g.Register(tupleA, "10.2.0.9", 0); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero origin port error = %v, want ErrInvalidArgument", err)
	}
	if stats := g.Stats(); stats.Mappings != 0 {
		t.Fatalf("stats = %+v, want no mappings", stats)
	}
}

func TestRegisterKeepsFirstOrigin(t *testing.T) {
	g := newGuard(4, 4)
	first, err := g.Register(tupleA, "10.2.0.9", 8443)
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if !first.Proxied || first.OriginAddr != "10.2.0.9" || first.OriginPort != 8443 {
		t.Fatalf("first record = %+v, want a proxied record for 10.2.0.9:8443", first)
	}
	second, err := g.Register(tupleA, "10.2.0.10", 9443)
	if err != nil {
		t.Fatalf("second Register failed: %v", err)
	}
	if second.OriginAddr != "10.2.0.9" || second.OriginPort != 8443 {
		t.Fatalf("second record = %+v, want the first origin", second)
	}
	record, state := g.Lookup(tupleA)
	if state != impl.LookupActive || record.OriginAddr != "10.2.0.9" {
		t.Fatalf("lookup = %+v/%q, want the active first origin", record, state)
	}
	if stats := g.Stats(); stats.Mappings != 1 {
		t.Fatalf("stats = %+v, want one mapping", stats)
	}
}

func TestRegisterRejectsListenAddress(t *testing.T) {
	g := newGuard(4, 4)
	if _, err := g.Register(tupleA, "127.0.0.1", 8443); !errors.Is(err, impl.ErrLoopback) {
		t.Fatalf("listen address error = %v, want ErrLoopback", err)
	}
	if stats := g.Stats(); stats.Mappings != 0 {
		t.Fatalf("stats = %+v, want no mapping", stats)
	}
	if _, state := g.Lookup(tupleA); state != impl.LookupAbsent {
		t.Fatalf("lookup state = %q, want absent", state)
	}
}

func TestMappingBudgetRejectsNewTuple(t *testing.T) {
	g := newGuard(1, 4)
	if _, err := g.Register(tupleA, "10.2.0.9", 8443); err != nil {
		t.Fatalf("first Register failed: %v", err)
	}
	if _, err := g.Register(tupleB, "10.2.0.10", 9443); !errors.Is(err, impl.ErrMappingBudget) {
		t.Fatalf("second Register error = %v, want ErrMappingBudget", err)
	}
	if _, state := g.Lookup(tupleB); state != impl.LookupAbsent {
		t.Fatalf("lookup state = %q, want the rejected tuple to stay absent", state)
	}
	if stats := g.Stats(); stats.Mappings != 1 {
		t.Fatalf("stats = %+v, want one mapping", stats)
	}
}

func TestBypassDestinationIsForwardedWithoutMapping(t *testing.T) {
	g := newGuard(4, 4)
	if err := g.AddBypassPort(8443); err != nil {
		t.Fatalf("AddBypassPort failed: %v", err)
	}
	if err := g.AddBypassAddress("10.2.0.77"); err != nil {
		t.Fatalf("AddBypassAddress failed: %v", err)
	}
	portTuple := tupleA
	record, err := g.Register(portTuple, portTuple.DestAddr, portTuple.DestPort)
	if err != nil {
		t.Fatalf("bypass Register failed: %v", err)
	}
	if record.Proxied {
		t.Fatalf("bypass record = %+v, want a non-proxied record", record)
	}
	verdict, err := g.Resolve(portTuple, portTuple.DestAddr, portTuple.DestPort)
	if err != nil {
		t.Fatalf("bypass Resolve failed: %v", err)
	}
	if !verdict.Allowed || !verdict.Bypass || verdict.UpstreamAddr != portTuple.DestAddr || verdict.UpstreamPort != portTuple.DestPort {
		t.Fatalf("bypass verdict = %+v, want the original destination", verdict)
	}
	addrTuple := tupleB
	addrTuple.DestAddr = "10.2.0.77"
	addrTuple.DestPort = 443
	record, err = g.Register(addrTuple, addrTuple.DestAddr, addrTuple.DestPort)
	if err != nil {
		t.Fatalf("address bypass Register failed: %v", err)
	}
	if record.Proxied {
		t.Fatalf("address bypass record = %+v, want a non-proxied record", record)
	}
	if stats := g.Stats(); stats.Mappings != 0 {
		t.Fatalf("stats = %+v, want bypass connections out of the mapping count", stats)
	}
}

func TestResolveUsesRegisteredOrigin(t *testing.T) {
	g := newGuard(4, 4)
	if _, err := g.Register(tupleA, "10.2.0.9", 8443); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	verdict, err := g.Resolve(tupleA, "10.2.0.9", 8443)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if !verdict.Allowed || verdict.Bypass {
		t.Fatalf("verdict = %+v, want an allowed proxied connection", verdict)
	}
	if verdict.UpstreamAddr != "10.2.0.9" || verdict.UpstreamPort != 8443 {
		t.Fatalf("upstream = %s:%d, want 10.2.0.9:8443", verdict.UpstreamAddr, verdict.UpstreamPort)
	}
	if stats := g.Stats(); stats.Forwarded != 1 {
		t.Fatalf("stats = %+v, want one forwarded connection", stats)
	}
}

func TestResolveRejectsMismatchedClaim(t *testing.T) {
	g := newGuard(4, 4)
	if _, err := g.Register(tupleA, "10.2.0.9", 8443); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if _, err := g.Resolve(tupleA, "10.2.0.10", 8443); !errors.Is(err, impl.ErrLoopback) {
		t.Fatalf("address mismatch error = %v, want ErrLoopback", err)
	}
	if _, err := g.Resolve(tupleA, "10.2.0.9", 9443); !errors.Is(err, impl.ErrLoopback) {
		t.Fatalf("port mismatch error = %v, want ErrLoopback", err)
	}
	if stats := g.Stats(); stats.Rejected != 2 || stats.Forwarded != 0 {
		t.Fatalf("stats = %+v, want two rejections", stats)
	}
}

func TestResolveWithoutMappingFails(t *testing.T) {
	g := newGuard(4, 4)
	if _, err := g.Resolve(tupleA, "10.2.0.9", 8443); !errors.Is(err, impl.ErrNoMapping) {
		t.Fatalf("unmapped resolve error = %v, want ErrNoMapping", err)
	}
	if stats := g.Stats(); stats.Forwarded != 0 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
}

func TestCloseMovesMappingToClosed(t *testing.T) {
	g := newGuard(4, 4)
	if _, err := g.Register(tupleA, "10.2.0.9", 8443); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if err := g.Close(tupleA); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	record, state := g.Lookup(tupleA)
	if state != impl.LookupClosed || !record.Closed || record.Proxied {
		t.Fatalf("lookup = %+v/%q, want a closed record", record, state)
	}
	if record.OriginAddr != "10.2.0.9" {
		t.Fatalf("closed origin = %q, want the pre-close origin", record.OriginAddr)
	}
	if _, err := g.Resolve(tupleA, "10.2.0.9", 8443); !errors.Is(err, impl.ErrMappingClosed) {
		t.Fatalf("resolve after close error = %v, want ErrMappingClosed", err)
	}
	if stats := g.Stats(); stats.Mappings != 0 || stats.ClosedMappings != 1 {
		t.Fatalf("stats = %+v, want zero live and one closed mapping", stats)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	g := newGuard(4, 4)
	if _, err := g.Register(tupleA, "10.2.0.9", 8443); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if err := g.Close(tupleA); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if err := g.Close(tupleA); err != nil {
		t.Fatalf("repeated Close failed: %v", err)
	}
	if err := g.Close(tupleB); !errors.Is(err, impl.ErrNoMapping) {
		t.Fatalf("unknown Close error = %v, want ErrNoMapping", err)
	}
	if stats := g.Stats(); stats.ClosedMappings != 1 {
		t.Fatalf("stats = %+v, want one closed mapping", stats)
	}
}

func TestClosedTupleRegistersFreshOrigin(t *testing.T) {
	g := newGuard(4, 4)
	if _, err := g.Register(tupleA, "10.2.0.9", 8443); err != nil {
		t.Fatalf("first Register failed: %v", err)
	}
	if err := g.Close(tupleA); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	record, err := g.Register(tupleA, "10.2.0.11", 9443)
	if err != nil {
		t.Fatalf("fresh Register failed: %v", err)
	}
	if !record.Proxied || record.OriginAddr != "10.2.0.11" || record.OriginPort != 9443 {
		t.Fatalf("fresh record = %+v, want the new origin 10.2.0.11:9443", record)
	}
	active, state := g.Lookup(tupleA)
	if state != impl.LookupActive || active.OriginAddr != "10.2.0.11" {
		t.Fatalf("lookup = %+v/%q, want the fresh active origin", active, state)
	}
	if stats := g.Stats(); stats.Mappings != 1 || stats.ClosedMappings != 0 {
		t.Fatalf("stats = %+v, want one live and no closed mapping", stats)
	}
}

func TestConcurrentRegisterCreatesOneMapping(t *testing.T) {
	g := newGuard(8, 4)
	const workers = 32
	var wg sync.WaitGroup
	start := make(chan struct{})
	records := make(chan impl.OriginRecord, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			record, err := g.Register(tupleA, "10.2.0.9", 8443)
			records <- record
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(records)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Register error = %v, want nil", err)
		}
	}
	count := 0
	for record := range records {
		count++
		if record.OriginAddr != "10.2.0.9" || record.OriginPort != 8443 || !record.Proxied {
			t.Fatalf("record = %+v, want the single registered origin", record)
		}
	}
	if count != workers {
		t.Fatalf("records = %d, want %d", count, workers)
	}
	if stats := g.Stats(); stats.Mappings != 1 {
		t.Fatalf("stats = %+v, want exactly one mapping", stats)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	g := newGuard(4, 4)
	if err := g.AddBypassAddress("10.2.0.77"); err != nil {
		t.Fatalf("AddBypassAddress failed: %v", err)
	}
	if err := g.AddBypassPort(8443); err != nil {
		t.Fatalf("AddBypassPort failed: %v", err)
	}
	if _, err := g.Register(tupleA, "10.2.0.9", 8443); err != nil {
		t.Fatalf("Register tupleA failed: %v", err)
	}
	if _, err := g.Register(tupleB, "10.2.0.10", 9443); err != nil {
		t.Fatalf("Register tupleB failed: %v", err)
	}
	if err := g.Close(tupleB); err != nil {
		t.Fatalf("Close tupleB failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGuard(4, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, state := restored.Lookup(tupleA); state != impl.LookupActive {
		t.Fatalf("restored tupleA state = %q, want active", state)
	}
	if record, state := restored.Lookup(tupleB); state != impl.LookupClosed || !record.Closed {
		t.Fatalf("restored tupleB = %+v/%q, want closed", record, state)
	}
	addrs, ports := restored.BypassSize()
	if addrs != 1 || ports != 1 {
		t.Fatalf("restored bypass size = %d/%d, want 1/1", addrs, ports)
	}
	bypassTuple := impl.FourTuple{SourceAddr: "10.1.0.7", SourcePort: 40003, DestAddr: "10.2.0.77", DestPort: 443, Protocol: "tcp"}
	verdict, err := restored.Resolve(bypassTuple, bypassTuple.DestAddr, bypassTuple.DestPort)
	if err != nil || !verdict.Allowed || !verdict.Bypass {
		t.Fatalf("restored bypass verdict = %+v/%v, want a bypass", verdict, err)
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
}
