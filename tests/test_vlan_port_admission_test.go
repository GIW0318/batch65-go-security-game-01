package task

import (
	"errors"
	"slices"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-net-08"
)

func newAdmission(maxPorts int) *impl.VlanPortAdmission {
	return impl.NewVlanPortAdmission(impl.AdmissionConfig{MaxPorts: maxPorts})
}

func mustConfigure(t *testing.T, v *impl.VlanPortAdmission, portID string, native int, allowed ...int) impl.PortInfo {
	t.Helper()
	info, err := v.ConfigurePort(portID, native, allowed)
	if err != nil {
		t.Fatalf("ConfigurePort(%q, %d, %v) failed: %v", portID, native, allowed, err)
	}
	return info
}

func mustAdmit(t *testing.T, v *impl.VlanPortAdmission, portID string, tags ...int) impl.Verdict {
	t.Helper()
	verdict, err := v.Admit(impl.Frame{PortID: portID, Tags: tags, PayloadBytes: 128})
	if err != nil {
		t.Fatalf("Admit(%q, %v) failed: %v", portID, tags, err)
	}
	return verdict
}

func TestConfigurePortValidatesInput(t *testing.T) {
	v := newAdmission(4)
	cases := []struct {
		name    string
		portID  string
		native  int
		allowed []int
	}{
		{"blank port", " ", 10, []int{20}},
		{"native zero", "port-1", 0, []int{20}},
		{"native above range", "port-1", 4095, []int{20}},
		{"allowed zero", "port-1", 10, []int{0}},
		{"allowed above range", "port-1", 10, []int{4095}},
	}
	for _, tc := range cases {
		if _, err := v.ConfigurePort(tc.portID, tc.native, tc.allowed); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("%s error = %v, want ErrInvalidConfig", tc.name, err)
		}
	}
	if stats := v.Stats(); stats.Ports != 0 {
		t.Fatalf("ports after rejected configurations = %d, want 0", stats.Ports)
	}
}

func TestConfigurePortAssignsGenerations(t *testing.T) {
	v := newAdmission(4)
	first := mustConfigure(t, v, "port-1", 10, 30, 20, 20)
	if first.Generation != 1 || first.NativeVLAN != 10 {
		t.Fatalf("first port = %+v, want generation 1 with native 10", first)
	}
	if !slices.Equal(first.AllowedTags, []int{20, 30}) {
		t.Fatalf("allowed tags = %v, want sorted deduplicated [20 30]", first.AllowedTags)
	}
	second := mustConfigure(t, v, "port-1", 11, 40)
	if second.Generation != 2 || second.NativeVLAN != 11 {
		t.Fatalf("second port = %+v, want generation 2 with native 11", second)
	}
	if !slices.Equal(second.AllowedTags, []int{40}) {
		t.Fatalf("replaced allowed tags = %v, want [40]", second.AllowedTags)
	}
	if stats := v.Stats(); stats.Reconfigurations != 1 {
		t.Fatalf("reconfigurations = %d, want 1", stats.Reconfigurations)
	}
}

func TestConfigurePortBudget(t *testing.T) {
	v := newAdmission(1)
	mustConfigure(t, v, "port-1", 10, 20)
	if _, err := v.ConfigurePort("port-2", 11, []int{30}); !errors.Is(err, impl.ErrPortBudget) {
		t.Fatalf("second port error = %v, want ErrPortBudget", err)
	}
	if _, ok := v.Port("port-2"); ok {
		t.Fatal("over-budget configuration was stored")
	}
	mustConfigure(t, v, "port-1", 12, 40)
	if stats := v.Stats(); stats.Ports != 1 {
		t.Fatalf("ports = %d, want 1", stats.Ports)
	}
}

func TestAdmitAllowedTag(t *testing.T) {
	v := newAdmission(4)
	mustConfigure(t, v, "port-1", 10, 20, 30)
	verdict := mustAdmit(t, v, "port-1", 20)
	if !verdict.Admitted || verdict.VLAN != 20 || !verdict.Tagged {
		t.Fatalf("verdict = %+v, want an admitted frame on VLAN 20", verdict)
	}
	if verdict.Generation != 1 || verdict.Reason != "" {
		t.Fatalf("verdict = %+v, want generation 1 and no failure reason", verdict)
	}
	info, ok := v.Port("port-1")
	if !ok || info.Admitted != 1 || info.Dropped != 0 {
		t.Fatalf("port = %+v/%v, want one admitted frame", info, ok)
	}
	if stats := v.Stats(); stats.Admitted != 1 || stats.Dropped != 0 {
		t.Fatalf("stats = %+v, want one admitted frame", stats)
	}
}

func TestAdmitDisallowedTag(t *testing.T) {
	v := newAdmission(4)
	mustConfigure(t, v, "port-1", 10, 20)
	verdict := mustAdmit(t, v, "port-1", 40)
	if verdict.Admitted {
		t.Fatalf("verdict = %+v, want a dropped frame", verdict)
	}
	if verdict.VLAN != 0 || !verdict.Tagged || verdict.Reason == "" {
		t.Fatalf("verdict = %+v, want no VLAN, tagged and a failure reason", verdict)
	}
	if verdict.Generation != 1 {
		t.Fatalf("verdict generation = %d, want 1", verdict.Generation)
	}
	info, ok := v.Port("port-1")
	if !ok || info.Dropped != 1 || info.Admitted != 0 {
		t.Fatalf("port = %+v/%v, want one dropped frame", info, ok)
	}
	if stats := v.Stats(); stats.Dropped != 1 {
		t.Fatalf("dropped = %d, want 1", stats.Dropped)
	}
}

func TestAdmitUnknownPort(t *testing.T) {
	v := newAdmission(4)
	if _, err := v.Admit(impl.Frame{PortID: "port-ghost", Tags: []int{20}}); !errors.Is(err, impl.ErrPortUnknown) {
		t.Fatalf("unknown port error = %v, want ErrPortUnknown", err)
	}
	if _, err := v.Admit(impl.Frame{PortID: " ", Tags: []int{20}}); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("blank port error = %v, want ErrInvalidFrame", err)
	}
	if stats := v.Stats(); stats.Admitted != 0 || stats.Dropped != 0 {
		t.Fatalf("stats after rejected frames = %+v, want no counters", stats)
	}
}

func TestAdmitStackedTagDropped(t *testing.T) {
	v := newAdmission(4)
	mustConfigure(t, v, "port-1", 10, 20, 30)
	verdict := mustAdmit(t, v, "port-1", 20, 30)
	if verdict.Admitted {
		t.Fatalf("verdict = %+v, want a dropped stacked frame", verdict)
	}
	if verdict.Reason == "" || verdict.VLAN != 0 {
		t.Fatalf("verdict = %+v, want a failure reason and no VLAN", verdict)
	}
	info, ok := v.Port("port-1")
	if !ok || info.StackedDropped != 1 || info.Dropped != 1 {
		t.Fatalf("port = %+v/%v, want one stacked drop", info, ok)
	}
	if stats := v.Stats(); stats.StackedDropped != 1 {
		t.Fatalf("stacked drops = %d, want 1", stats.StackedDropped)
	}
}

func TestGenerationReplacesAllowedSet(t *testing.T) {
	v := newAdmission(4)
	mustConfigure(t, v, "port-1", 10, 20)
	if verdict := mustAdmit(t, v, "port-1", 20); !verdict.Admitted {
		t.Fatalf("verdict = %+v, want the first generation to admit tag 20", verdict)
	}
	mustConfigure(t, v, "port-1", 10, 30)
	oldTag := mustAdmit(t, v, "port-1", 20)
	if oldTag.Admitted {
		t.Fatalf("old generation tag verdict = %+v, want a drop", oldTag)
	}
	if oldTag.Generation != 2 {
		t.Fatalf("old generation tag verdict generation = %d, want 2", oldTag.Generation)
	}
	newTag := mustAdmit(t, v, "port-1", 30)
	if !newTag.Admitted || newTag.VLAN != 30 || newTag.Generation != 2 {
		t.Fatalf("new generation tag verdict = %+v, want an admit on generation 2", newTag)
	}
	if stats := v.Stats(); stats.Admitted != 2 || stats.Dropped != 1 {
		t.Fatalf("stats = %+v, want two admits and one drop", stats)
	}
}

func TestRemovePort(t *testing.T) {
	v := newAdmission(4)
	if err := v.RemovePort("port-ghost"); !errors.Is(err, impl.ErrPortNotFound) {
		t.Fatalf("remove unknown port error = %v, want ErrPortNotFound", err)
	}
	mustConfigure(t, v, "port-1", 10, 20)
	if err := v.RemovePort("port-1"); err != nil {
		t.Fatalf("RemovePort failed: %v", err)
	}
	if _, ok := v.Port("port-1"); ok {
		t.Fatal("removed port is still reported")
	}
	if _, ok := v.Generation("port-1"); ok {
		t.Fatal("removed port still reports a generation")
	}
	if _, err := v.Admit(impl.Frame{PortID: "port-1", Tags: []int{20}}); !errors.Is(err, impl.ErrPortUnknown) {
		t.Fatalf("admit after removal error = %v, want ErrPortUnknown", err)
	}
	if err := v.RemovePort("port-1"); !errors.Is(err, impl.ErrPortNotFound) {
		t.Fatalf("second removal error = %v, want ErrPortNotFound", err)
	}
	if stats := v.Stats(); stats.Ports != 0 {
		t.Fatalf("ports = %d, want 0", stats.Ports)
	}
}

func TestResetCounters(t *testing.T) {
	v := newAdmission(4)
	if err := v.ResetCounters("port-ghost"); !errors.Is(err, impl.ErrPortNotFound) {
		t.Fatalf("reset unknown port error = %v, want ErrPortNotFound", err)
	}
	mustConfigure(t, v, "port-1", 10, 20)
	mustAdmit(t, v, "port-1", 20)
	mustAdmit(t, v, "port-1", 20)
	mustAdmit(t, v, "port-1", 40)
	if err := v.ResetCounters("port-1"); err != nil {
		t.Fatalf("ResetCounters failed: %v", err)
	}
	info, ok := v.Port("port-1")
	if !ok || info.Admitted != 0 || info.Dropped != 0 || info.StackedDropped != 0 {
		t.Fatalf("port after reset = %+v/%v, want zero counters", info, ok)
	}
	if info.Generation != 1 {
		t.Fatalf("generation after reset = %d, want 1", info.Generation)
	}
	if stats := v.Stats(); stats.Admitted != 0 || stats.Dropped != 0 {
		t.Fatalf("stats after reset = %+v, want zero counters", stats)
	}
}

func TestStatsAggregate(t *testing.T) {
	v := newAdmission(4)
	mustConfigure(t, v, "port-1", 10, 20)
	mustConfigure(t, v, "port-2", 11, 30)
	mustAdmit(t, v, "port-1", 20)
	mustAdmit(t, v, "port-1", 20)
	mustAdmit(t, v, "port-1", 40)
	mustAdmit(t, v, "port-2", 30)
	stats := v.Stats()
	if stats.Ports != 2 || stats.Admitted != 3 || stats.Dropped != 1 {
		t.Fatalf("stats = %+v, want two ports, three admits and one drop", stats)
	}
	mustConfigure(t, v, "port-2", 12, 40)
	if stats := v.Stats(); stats.Reconfigurations != 1 || stats.Ports != 2 {
		t.Fatalf("stats after reconfiguration = %+v, want one reconfiguration", stats)
	}
}

func TestConcurrentAdmitCounts(t *testing.T) {
	v := newAdmission(4)
	mustConfigure(t, v, "port-1", 10, 20)
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	admitted := make(chan bool, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			verdict, err := v.Admit(impl.Frame{PortID: "port-1", Tags: []int{20}, PayloadBytes: 64})
			errs <- err
			admitted <- verdict.Admitted
		}()
	}
	wg.Wait()
	close(errs)
	close(admitted)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Admit error = %v, want nil", err)
		}
	}
	count := 0
	for ok := range admitted {
		if ok {
			count++
		}
	}
	if count != workers {
		t.Fatalf("admitted frames = %d, want %d", count, workers)
	}
	info, ok := v.Port("port-1")
	if !ok || info.Admitted != workers {
		t.Fatalf("port admitted = %d, want %d", info.Admitted, workers)
	}
	if stats := v.Stats(); stats.Admitted != workers {
		t.Fatalf("stats admitted = %d, want %d", stats.Admitted, workers)
	}
}

func TestSnapshotRestorePreservesPorts(t *testing.T) {
	v := newAdmission(4)
	mustConfigure(t, v, "port-1", 10, 20)
	mustConfigure(t, v, "port-2", 11, 30)
	mustAdmit(t, v, "port-1", 20)
	mustAdmit(t, v, "port-2", 40)
	data, err := v.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAdmission(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != v.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), v.Config())
	}
	if restored.Stats() != v.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), v.Stats())
	}
	info, ok := restored.Port("port-1")
	if !ok || info.Generation != 1 || info.Admitted != 1 || !slices.Equal(info.AllowedTags, []int{20}) {
		t.Fatalf("restored port = %+v/%v, want generation 1 with one admit", info, ok)
	}
	verdict := mustAdmit(t, restored, "port-1", 20)
	if !verdict.Admitted || verdict.Generation != 1 {
		t.Fatalf("verdict after restore = %+v, want generation 1 admit", verdict)
	}
	next := mustConfigure(t, restored, "port-1", 10, 30)
	if next.Generation != 2 {
		t.Fatalf("generation after restore = %d, want 2", next.Generation)
	}
	if old := mustAdmit(t, restored, "port-1", 20); old.Admitted {
		t.Fatalf("old tag after restore verdict = %+v, want a drop", old)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	v := newAdmission(4)
	mustConfigure(t, v, "port-1", 10, 20)
	if err := v.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := v.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	info, ok := v.Port("port-1")
	if !ok || info.Generation != 1 {
		t.Fatalf("port after bad restore = %+v/%v, want generation 1", info, ok)
	}
	if verdict := mustAdmit(t, v, "port-1", 20); !verdict.Admitted {
		t.Fatalf("verdict after bad restore = %+v, want an admit", verdict)
	}
}

func TestPortListIsSorted(t *testing.T) {
	v := newAdmission(4)
	mustConfigure(t, v, "port-b", 10, 20)
	mustConfigure(t, v, "port-a", 11, 30)
	ports := v.Ports()
	if len(ports) != 2 {
		t.Fatalf("ports = %d, want 2", len(ports))
	}
	if ports[0].PortID != "port-a" || ports[1].PortID != "port-b" {
		t.Fatalf("port order = %q/%q, want port-a/port-b", ports[0].PortID, ports[1].PortID)
	}
	generation, ok := v.Generation("port-a")
	if !ok || generation != 1 {
		t.Fatalf("Generation(port-a) = %d/%v, want 1/true", generation, ok)
	}
	if _, ok := v.Port("port-missing"); ok {
		t.Fatal("Port reported an unknown port")
	}
}
