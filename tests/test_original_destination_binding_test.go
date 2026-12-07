package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch65-go-safety-net-06"
)

var bindingNow = time.Date(2026, 11, 3, 9, 15, 0, 0, time.UTC)

func newBindingTable(max int) *impl.OriginalDestinationBinding {
	b := impl.NewOriginalDestinationBinding(impl.BindingConfig{MaxRecords: max})
	b.SetNow(bindingNow)
	return b
}

func mustRecord(t *testing.T, b *impl.OriginalDestinationBinding, recordID, mark, address string, port int) impl.DestinationRecord {
	t.Helper()
	rec, err := b.RegisterRecord(recordID, mark, address, port)
	if err != nil {
		t.Fatalf("RegisterRecord(%q, %q, %q, %d) failed: %v", recordID, mark, address, port, err)
	}
	return rec
}

func mustTakeover(t *testing.T, b *impl.OriginalDestinationBinding, connID, recordID, mark string) impl.Binding {
	t.Helper()
	binding, err := b.Takeover(impl.TakeoverRequest{ConnID: connID, RecordID: recordID, Mark: mark})
	if err != nil {
		t.Fatalf("Takeover(%q, %q, %q) failed: %v", connID, recordID, mark, err)
	}
	return binding
}

func TestRegisterRecordValidatesInput(t *testing.T) {
	b := newBindingTable(4)
	cases := []struct {
		name     string
		recordID string
		mark     string
		address  string
		port     int
	}{
		{"blank record", " ", "mark-1", "10.0.0.5", 443},
		{"blank mark", "rec-1", "", "10.0.0.5", 443},
		{"blank address", "rec-1", "mark-1", " ", 443},
		{"port above range", "rec-1", "mark-1", "10.0.0.5", 70000},
	}
	for _, tc := range cases {
		if _, err := b.RegisterRecord(tc.recordID, tc.mark, tc.address, tc.port); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("%s error = %v, want ErrInvalidRequest", tc.name, err)
		}
	}
	if stats := b.Stats(); stats.Records != 0 {
		t.Fatalf("records after rejected registrations = %d, want 0", stats.Records)
	}
}

func TestRegisterRecordRejectsDuplicateAndBudget(t *testing.T) {
	b := newBindingTable(1)
	first := mustRecord(t, b, "rec-1", "mark-1", "10.0.0.5", 8443)
	if first.Generation != 1 {
		t.Fatalf("first record generation = %d, want 1", first.Generation)
	}
	if _, err := b.RegisterRecord("rec-1", "mark-2", "10.0.0.6", 443); !errors.Is(err, impl.ErrRecordExists) {
		t.Fatalf("duplicate record error = %v, want ErrRecordExists", err)
	}
	if _, err := b.RegisterRecord("rec-2", "mark-2", "10.0.0.6", 443); !errors.Is(err, impl.ErrRecordBudget) {
		t.Fatalf("record budget error = %v, want ErrRecordBudget", err)
	}
	if stats := b.Stats(); stats.Records != 1 {
		t.Fatalf("records = %d, want 1", stats.Records)
	}
}

func TestLookupRecordRoundTrip(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	rec, ok := b.LookupRecord("rec-1")
	if !ok {
		t.Fatal("LookupRecord missed rec-1")
	}
	if rec.RecordID != "rec-1" || rec.Mark != "mark-1" || rec.Address != "192.0.2.10" || rec.Port != 8443 {
		t.Fatalf("record = %+v, want rec-1/mark-1/192.0.2.10/8443", rec)
	}
	if rec.Generation != 1 {
		t.Fatalf("record generation = %d, want 1", rec.Generation)
	}
	if rec.BoundConn != "" || rec.Consumed || rec.Retired {
		t.Fatalf("fresh record = %+v, want unbound, unconsumed and not retired", rec)
	}
	if _, ok := b.LookupRecord("rec-missing"); ok {
		t.Fatal("LookupRecord reported an unknown record")
	}
}

func TestTakeoverBindsRecordedTarget(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	binding, err := b.Takeover(impl.TakeoverRequest{
		ConnID:     "conn-1",
		RecordID:   "rec-1",
		Mark:       "mark-1",
		HeaderHost: "attacker.example",
		HeaderPort: 9999,
	})
	if err != nil {
		t.Fatalf("Takeover failed: %v", err)
	}
	if binding.ConnID != "conn-1" || binding.RecordID != "rec-1" || binding.Address != "192.0.2.10" || binding.Port != 8443 {
		t.Fatalf("binding = %+v, want conn-1/rec-1/192.0.2.10/8443", binding)
	}
	if binding.Generation != 1 || !binding.BoundAt.Equal(bindingNow) {
		t.Fatalf("binding generation/clock = %d/%v, want 1/%v", binding.Generation, binding.BoundAt, bindingNow)
	}
	stored, ok := b.Binding("conn-1")
	if !ok || stored.Address != "192.0.2.10" || stored.Port != 8443 {
		t.Fatalf("Binding(conn-1) = %+v/%v, want the recorded target", stored, ok)
	}
	target, err := b.ForwardTarget("conn-1")
	if err != nil {
		t.Fatalf("ForwardTarget failed: %v", err)
	}
	if target.Address != "192.0.2.10" || target.Port != 8443 || target.Generation != 1 {
		t.Fatalf("forward target = %+v, want the recorded destination", target)
	}
	if target.Address == "attacker.example" || target.Port == 9999 {
		t.Fatal("forward target came from the request header")
	}
}

func TestTakeoverRequiresKnownRecord(t *testing.T) {
	b := newBindingTable(4)
	if _, err := b.Takeover(impl.TakeoverRequest{ConnID: "conn-1", RecordID: "rec-missing", Mark: "mark-1"}); !errors.Is(err, impl.ErrRecordMissing) {
		t.Fatalf("missing record error = %v, want ErrRecordMissing", err)
	}
	if stats := b.Stats(); stats.RejectedTakeovers != 1 || stats.ActiveBindings != 0 {
		t.Fatalf("stats after missing record = %+v, want one rejection and no binding", stats)
	}
	if _, err := b.ForwardTarget("conn-1"); !errors.Is(err, impl.ErrNoBinding) {
		t.Fatalf("forward without binding error = %v, want ErrNoBinding", err)
	}
}

func TestTakeoverRejectsMarkMismatch(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	if _, err := b.Takeover(impl.TakeoverRequest{ConnID: "conn-1", RecordID: "rec-1", Mark: "mark-forged"}); !errors.Is(err, impl.ErrMarkMismatch) {
		t.Fatalf("mark mismatch error = %v, want ErrMarkMismatch", err)
	}
	if _, ok := b.Binding("conn-1"); ok {
		t.Fatal("mark mismatch created a binding")
	}
	rec, ok := b.LookupRecord("rec-1")
	if !ok || rec.BoundConn != "" {
		t.Fatalf("record after mark mismatch = %+v/%v, want still unbound", rec, ok)
	}
	mustTakeover(t, b, "conn-1", "rec-1", "mark-1")
	if stats := b.Stats(); stats.RejectedTakeovers != 1 || stats.ActiveBindings != 1 {
		t.Fatalf("stats after recovery = %+v, want one rejection and one binding", stats)
	}
}

func TestTakeoverRejectsRetiredRecord(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	if err := b.RetireRecord("rec-missing"); !errors.Is(err, impl.ErrRecordNotFound) {
		t.Fatalf("retire unknown record error = %v, want ErrRecordNotFound", err)
	}
	if err := b.RetireRecord("rec-1"); err != nil {
		t.Fatalf("RetireRecord failed: %v", err)
	}
	rec, ok := b.LookupRecord("rec-1")
	if !ok || !rec.Retired {
		t.Fatalf("record after retirement = %+v/%v, want retired", rec, ok)
	}
	if _, err := b.Takeover(impl.TakeoverRequest{ConnID: "conn-1", RecordID: "rec-1", Mark: "mark-1"}); !errors.Is(err, impl.ErrRecordRetired) {
		t.Fatalf("retired record takeover error = %v, want ErrRecordRetired", err)
	}
	if err := b.RetireRecord("rec-1"); err != nil {
		t.Fatalf("repeated retirement failed: %v", err)
	}
	if stats := b.Stats(); stats.RetiredRecords != 1 {
		t.Fatalf("retired records = %d, want 1", stats.RetiredRecords)
	}
}

func TestTakeoverRejectsConsumedRecord(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	if err := b.ConsumeRecord("rec-missing"); !errors.Is(err, impl.ErrRecordNotFound) {
		t.Fatalf("consume unknown record error = %v, want ErrRecordNotFound", err)
	}
	if err := b.ConsumeRecord("rec-1"); err != nil {
		t.Fatalf("ConsumeRecord failed: %v", err)
	}
	rec, ok := b.LookupRecord("rec-1")
	if !ok || !rec.Consumed || rec.BoundConn != "" {
		t.Fatalf("record after consumption = %+v/%v, want consumed and unbound", rec, ok)
	}
	if _, err := b.Takeover(impl.TakeoverRequest{ConnID: "conn-1", RecordID: "rec-1", Mark: "mark-1"}); !errors.Is(err, impl.ErrRecordConsumed) {
		t.Fatalf("consumed record takeover error = %v, want ErrRecordConsumed", err)
	}
	if err := b.ConsumeRecord("rec-1"); !errors.Is(err, impl.ErrRecordConsumed) {
		t.Fatalf("repeated consumption error = %v, want ErrRecordConsumed", err)
	}
	if stats := b.Stats(); stats.ConsumedRecords != 1 {
		t.Fatalf("consumed records = %d, want 1", stats.ConsumedRecords)
	}
}

func TestOneRecordCannotBindTwoConnections(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	mustTakeover(t, b, "conn-1", "rec-1", "mark-1")
	if _, err := b.Takeover(impl.TakeoverRequest{ConnID: "conn-2", RecordID: "rec-1", Mark: "mark-1"}); !errors.Is(err, impl.ErrRecordBound) {
		t.Fatalf("second connection error = %v, want ErrRecordBound", err)
	}
	if _, ok := b.Binding("conn-2"); ok {
		t.Fatal("second connection received a binding")
	}
	if stats := b.Stats(); stats.ActiveBindings != 1 || stats.RejectedTakeovers != 1 {
		t.Fatalf("stats = %+v, want one binding and one rejection", stats)
	}
	if _, err := b.ForwardTarget("conn-1"); err != nil {
		t.Fatalf("first connection lost its target: %v", err)
	}
}

func TestForwardTargetRequiresBinding(t *testing.T) {
	b := newBindingTable(4)
	if _, err := b.ForwardTarget("conn-ghost"); !errors.Is(err, impl.ErrNoBinding) {
		t.Fatalf("unknown connection forward error = %v, want ErrNoBinding", err)
	}
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	mustTakeover(t, b, "conn-1", "rec-1", "mark-1")
	if _, err := b.ForwardTarget("conn-1"); err != nil {
		t.Fatalf("bound connection forward failed: %v", err)
	}
	if err := b.CloseConnection("conn-1"); err != nil {
		t.Fatalf("CloseConnection failed: %v", err)
	}
	if _, err := b.ForwardTarget("conn-1"); !errors.Is(err, impl.ErrNoBinding) {
		t.Fatalf("closed connection forward error = %v, want ErrNoBinding", err)
	}
}

func TestCloseConnectionIsTerminal(t *testing.T) {
	b := newBindingTable(4)
	if err := b.CloseConnection("conn-ghost"); !errors.Is(err, impl.ErrNoBinding) {
		t.Fatalf("close unknown connection error = %v, want ErrNoBinding", err)
	}
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	mustTakeover(t, b, "conn-1", "rec-1", "mark-1")
	if err := b.CloseConnection("conn-1"); err != nil {
		t.Fatalf("close bound connection failed: %v", err)
	}
	if err := b.CloseConnection("conn-1"); !errors.Is(err, impl.ErrNoBinding) {
		t.Fatalf("repeated close error = %v, want ErrNoBinding", err)
	}
	if _, ok := b.Binding("conn-1"); ok {
		t.Fatal("closed connection still reports a binding")
	}
	if _, err := b.Takeover(impl.TakeoverRequest{ConnID: "conn-2", RecordID: "rec-1", Mark: "mark-1"}); !errors.Is(err, impl.ErrRecordBound) {
		t.Fatalf("reuse after close error = %v, want ErrRecordBound", err)
	}
	rec, ok := b.LookupRecord("rec-1")
	if !ok || rec.BoundConn != "conn-1" {
		t.Fatalf("record after close = %+v/%v, want it to remain attached to conn-1", rec, ok)
	}
}

func TestRetireRecordAbortsActiveBinding(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	mustTakeover(t, b, "conn-1", "rec-1", "mark-1")
	if err := b.RetireRecord("rec-1"); err != nil {
		t.Fatalf("RetireRecord on an active record failed: %v", err)
	}
	if _, err := b.ForwardTarget("conn-1"); !errors.Is(err, impl.ErrStaleBinding) {
		t.Fatalf("forward after retirement error = %v, want ErrStaleBinding", err)
	}
	if _, ok := b.Binding("conn-1"); !ok {
		t.Fatal("retirement discarded the binding record")
	}
	if err := b.CloseConnection("conn-1"); err != nil {
		t.Fatalf("CloseConnection after retirement failed: %v", err)
	}
	if _, err := b.Takeover(impl.TakeoverRequest{ConnID: "conn-2", RecordID: "rec-1", Mark: "mark-1"}); !errors.Is(err, impl.ErrRecordRetired) {
		t.Fatalf("takeover after retirement error = %v, want ErrRecordRetired", err)
	}
}

func TestConcurrentTakeoverHasSingleWinner(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := b.Takeover(impl.TakeoverRequest{
				ConnID:   fmt.Sprintf("conn-%d", idx),
				RecordID: "rec-1",
				Mark:     "mark-1",
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	winners := 0
	for err := range errs {
		if err == nil {
			winners++
			continue
		}
		if !errors.Is(err, impl.ErrRecordBound) {
			t.Fatalf("losing takeover error = %v, want ErrRecordBound", err)
		}
	}
	if winners != 1 {
		t.Fatalf("successful takeovers = %d, want 1", winners)
	}
	if stats := b.Stats(); stats.ActiveBindings != 1 {
		t.Fatalf("active bindings = %d, want 1", stats.ActiveBindings)
	}
}

func TestSnapshotRestorePreservesBindings(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	mustRecord(t, b, "rec-2", "mark-2", "198.51.100.7", 443)
	mustTakeover(t, b, "conn-1", "rec-1", "mark-1")
	if err := b.ConsumeRecord("rec-2"); err != nil {
		t.Fatalf("ConsumeRecord failed: %v", err)
	}
	if _, err := b.Takeover(impl.TakeoverRequest{ConnID: "conn-2", RecordID: "rec-2", Mark: "mark-2"}); !errors.Is(err, impl.ErrRecordConsumed) {
		t.Fatalf("consumed record takeover error = %v, want ErrRecordConsumed", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBindingTable(4)
	restored.SetNow(bindingNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != b.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), b.Config())
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	binding, ok := restored.Binding("conn-1")
	if !ok || binding.Address != "192.0.2.10" || binding.Port != 8443 || binding.Generation != 1 {
		t.Fatalf("restored binding = %+v/%v, want the recorded target", binding, ok)
	}
	if !binding.BoundAt.Equal(bindingNow) {
		t.Fatalf("restored bound at = %v, want %v", binding.BoundAt, bindingNow)
	}
	target, err := restored.ForwardTarget("conn-1")
	if err != nil || target.Address != "192.0.2.10" || target.Port != 8443 {
		t.Fatalf("restored forward target = %+v/%v, want 192.0.2.10:8443", target, err)
	}
	rec, ok := restored.LookupRecord("rec-2")
	if !ok || !rec.Consumed {
		t.Fatalf("restored record = %+v/%v, want consumed", rec, ok)
	}
	if _, err := restored.Takeover(impl.TakeoverRequest{ConnID: "conn-9", RecordID: "rec-2", Mark: "mark-2"}); !errors.Is(err, impl.ErrRecordConsumed) {
		t.Fatalf("takeover after restore error = %v, want ErrRecordConsumed", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	b := newBindingTable(4)
	mustRecord(t, b, "rec-1", "mark-1", "192.0.2.10", 8443)
	mustTakeover(t, b, "conn-1", "rec-1", "mark-1")
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, err := b.ForwardTarget("conn-1"); err != nil {
		t.Fatalf("binding lost after malformed restore: %v", err)
	}
	if _, ok := b.LookupRecord("rec-1"); !ok {
		t.Fatal("record lost after malformed restore")
	}
	if stats := b.Stats(); stats.ActiveBindings != 1 {
		t.Fatalf("active bindings = %d, want 1", stats.ActiveBindings)
	}
}
