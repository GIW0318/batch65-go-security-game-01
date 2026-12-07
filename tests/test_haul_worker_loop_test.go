package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-18"
)

func defaultHaulConfig() impl.HaulConfig {
	return impl.HaulConfig{TravelFrames: 1, HarvestPerFrame: 2, CarryCap: 10, DropPercent: 50, WaitSlots: 2}
}

func newHaulLoop(cfg impl.HaulConfig) *impl.HaulWorkerLoop {
	return impl.NewHaulWorkerLoop(cfg)
}

func mustAddHaulUnit(t *testing.T, l *impl.HaulWorkerLoop, unitID string) {
	t.Helper()
	if err := l.AddUnit(unitID); err != nil {
		t.Fatalf("AddUnit(%q) failed: %v", unitID, err)
	}
}

func mustAddDeposit(t *testing.T, l *impl.HaulWorkerLoop, depositID string, amount int) {
	t.Helper()
	if err := l.AddDeposit(depositID, amount); err != nil {
		t.Fatalf("AddDeposit(%q, %d) failed: %v", depositID, amount, err)
	}
}

func mustAddDeliveryPoint(t *testing.T, l *impl.HaulWorkerLoop, pointID, ownerID string, slots int) {
	t.Helper()
	if err := l.AddDeliveryPoint(pointID, ownerID, slots); err != nil {
		t.Fatalf("AddDeliveryPoint(%q, %q, %d) failed: %v", pointID, ownerID, slots, err)
	}
}

func mustAssignHaul(t *testing.T, l *impl.HaulWorkerLoop, unitID, depositID, pointID string) {
	t.Helper()
	if err := l.Assign(unitID, depositID, pointID); err != nil {
		t.Fatalf("Assign(%q, %q, %q) failed: %v", unitID, depositID, pointID, err)
	}
}

func mustStep(t *testing.T, l *impl.HaulWorkerLoop) []impl.HaulEvent {
	t.Helper()
	events, err := l.Step()
	if err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	return events
}

func mustHaulUnit(t *testing.T, l *impl.HaulWorkerLoop, unitID string) impl.UnitState {
	t.Helper()
	state, ok := l.Unit(unitID)
	if !ok {
		t.Fatalf("Unit(%q) reported a missing unit", unitID)
	}
	return state
}

func TestAddUnitValidatesConfigAndDuplicates(t *testing.T) {
	broken := newHaulLoop(impl.HaulConfig{TravelFrames: 0, HarvestPerFrame: 2, CarryCap: 10, DropPercent: 50, WaitSlots: 2})
	if err := broken.AddUnit("u1"); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero travel config error = %v, want ErrInvalidConfig", err)
	}
	l := newHaulLoop(defaultHaulConfig())
	if err := l.AddUnit(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank unit error = %v, want ErrInvalidRequest", err)
	}
	mustAddHaulUnit(t, l, "u1")
	if err := l.AddUnit("u1"); !errors.Is(err, impl.ErrUnitExists) {
		t.Fatalf("duplicate unit error = %v, want ErrUnitExists", err)
	}
}

func TestAddDepositValidatesAmountAndDuplicates(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	if err := l.AddDeposit(" ", 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank deposit error = %v, want ErrInvalidRequest", err)
	}
	if err := l.AddDeposit("d1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero deposit error = %v, want ErrInvalidRequest", err)
	}
	if err := l.AddDeposit("d1", -4); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative deposit error = %v, want ErrInvalidRequest", err)
	}
	mustAddDeposit(t, l, "d1", 20)
	if err := l.AddDeposit("d1", 5); !errors.Is(err, impl.ErrDepositExists) {
		t.Fatalf("duplicate deposit error = %v, want ErrDepositExists", err)
	}
	if _, ok := l.Deposit("d1"); !ok {
		t.Fatal("Deposit reported a missing deposit")
	}
	if _, ok := l.Deposit("d2"); ok {
		t.Fatal("Deposit reported an unknown deposit")
	}
}

func TestAddDeliveryPointValidatesOwnerAndSlots(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	if err := l.AddDeliveryPoint(" ", "owner-a", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank point error = %v, want ErrInvalidRequest", err)
	}
	if err := l.AddDeliveryPoint("p1", " ", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank owner error = %v, want ErrInvalidRequest", err)
	}
	if err := l.AddDeliveryPoint("p1", "owner-a", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero slot error = %v, want ErrInvalidRequest", err)
	}
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	if err := l.AddDeliveryPoint("p1", "owner-a", 1); !errors.Is(err, impl.ErrDeliveryPointExists) {
		t.Fatalf("duplicate point error = %v, want ErrDeliveryPointExists", err)
	}
	point, ok := l.DeliveryPoint("p1")
	if !ok || point.OwnerID != "owner-a" || point.Slots != 1 || point.Waiting != 0 {
		t.Fatalf("point = %+v/%v, want owner-a with one slot", point, ok)
	}
}

func TestAssignValidatesTargetsAndIdleUnit(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	if err := l.Assign("ghost", "d1", "p1"); !errors.Is(err, impl.ErrUnitNotFound) {
		t.Fatalf("unknown unit error = %v, want ErrUnitNotFound", err)
	}
	mustAddHaulUnit(t, l, "u1")
	if err := l.Assign("u1", "ghost", "p1"); !errors.Is(err, impl.ErrDepositNotFound) {
		t.Fatalf("unknown deposit error = %v, want ErrDepositNotFound", err)
	}
	mustAddDeposit(t, l, "d1", 20)
	if err := l.Assign("u1", "d1", "ghost"); !errors.Is(err, impl.ErrDeliveryPointNotFound) {
		t.Fatalf("unknown point error = %v, want ErrDeliveryPointNotFound", err)
	}
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	if err := l.Assign("u1", "d1", "p1"); !errors.Is(err, impl.ErrUnitBusy) {
		t.Fatalf("second assignment error = %v, want ErrUnitBusy", err)
	}
	state := mustHaulUnit(t, l, "u1")
	if state.Phase != "outbound" || state.TravelLeft != 1 || state.DepositID != "d1" || state.PointID != "p1" {
		t.Fatalf("unit state = %+v, want an outbound run to d1 and p1", state)
	}
}

func TestUnitTravelsThenStartsHarvesting(t *testing.T) {
	cfg := defaultHaulConfig()
	cfg.TravelFrames = 2
	l := newHaulLoop(cfg)
	mustAddHaulUnit(t, l, "u1")
	mustAddDeposit(t, l, "d1", 50)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	if state := mustHaulUnit(t, l, "u1"); state.TravelLeft != 2 {
		t.Fatalf("travel left = %d, want 2", state.TravelLeft)
	}
	mustStep(t, l)
	if state := mustHaulUnit(t, l, "u1"); state.Phase != "outbound" || state.TravelLeft != 1 {
		t.Fatalf("state = %+v, want one remaining travel frame", state)
	}
	mustStep(t, l)
	if state := mustHaulUnit(t, l, "u1"); state.Phase != "harvesting" || state.Cargo != 0 {
		t.Fatalf("state = %+v, want harvesting with no cargo yet", state)
	}
	deposit, ok := l.Deposit("d1")
	if !ok || deposit.Remaining != 50 {
		t.Fatalf("deposit = %+v/%v, want the arrival frame to leave 50 units", deposit, ok)
	}
}

func TestHarvestFillsCargoToCarryCap(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddDeposit(t, l, "d1", 100)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	mustStep(t, l)
	for i := 0; i < 5; i++ {
		mustStep(t, l)
	}
	state := mustHaulUnit(t, l, "u1")
	if state.Phase != "inbound" || state.Cargo != 10 || state.TravelLeft != 1 {
		t.Fatalf("state = %+v, want an inbound run with a full cargo of 10", state)
	}
	deposit, ok := l.Deposit("d1")
	if !ok || deposit.Remaining != 90 {
		t.Fatalf("deposit = %+v/%v, want 90 units left after harvesting five times", deposit, ok)
	}
}

func TestDeliveryCreditsOwnerAndClearsCargo(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddDeposit(t, l, "d1", 100)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	mustStep(t, l)
	for i := 0; i < 5; i++ {
		mustStep(t, l)
	}
	mustStep(t, l)
	state := mustHaulUnit(t, l, "u1")
	if state.Phase != "idle" || state.Cargo != 0 {
		t.Fatalf("state = %+v, want an idle unit with an empty load", state)
	}
	if got := l.Delivered("owner-a"); got != 10 {
		t.Fatalf("delivered to owner-a = %d, want 10", got)
	}
	point, ok := l.DeliveryPoint("p1")
	if !ok || point.Delivered != 10 || point.Waiting != 0 {
		t.Fatalf("point = %+v/%v, want one delivery of 10 and no waiting units", point, ok)
	}
}

func TestDeliverySlotsServeUnitsInIdentifierOrder(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddHaulUnit(t, l, "u2")
	mustAddDeposit(t, l, "d1", 100)
	mustAddDeposit(t, l, "d2", 100)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	mustAssignHaul(t, l, "u2", "d2", "p1")
	for i := 0; i < 7; i++ {
		mustStep(t, l)
	}
	first := mustHaulUnit(t, l, "u1")
	if first.Phase != "idle" || l.Delivered("owner-a") != 10 {
		t.Fatalf("first unit = %+v, want u1 to take the only arrival slot", first)
	}
	second := mustHaulUnit(t, l, "u2")
	if second.Phase != "waiting" {
		t.Fatalf("second unit = %+v, want u2 to wait for the next frame", second)
	}
	if point, ok := l.DeliveryPoint("p1"); !ok || point.Waiting != 1 {
		t.Fatalf("point = %+v/%v, want one waiting unit", point, ok)
	}
	mustStep(t, l)
	if got := l.Delivered("owner-a"); got != 20 {
		t.Fatalf("delivered to owner-a = %d, want 20 after the waiting unit ran", got)
	}
	if point, ok := l.DeliveryPoint("p1"); !ok || point.Waiting != 0 {
		t.Fatalf("point = %+v/%v, want no waiting units after the second frame", point, ok)
	}
}

func TestDepositRemainingDropsPerHarvestFrame(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddDeposit(t, l, "d1", 7)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	mustStep(t, l)
	mustStep(t, l)
	mustStep(t, l)
	deposit, ok := l.Deposit("d1")
	if !ok || deposit.Remaining != 3 {
		t.Fatalf("deposit = %+v/%v, want 3 units after two harvest frames", deposit, ok)
	}
	if state := mustHaulUnit(t, l, "u1"); state.Cargo != 4 {
		t.Fatalf("cargo = %d, want 4 after two harvest frames", state.Cargo)
	}
}

func TestKnockDownDropsConfiguredShareAndRespawnClearsPhase(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddDeposit(t, l, "d1", 100)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	mustStep(t, l)
	for i := 0; i < 3; i++ {
		mustStep(t, l)
	}
	record, err := l.KnockDown("u1")
	if err != nil {
		t.Fatalf("KnockDown failed: %v", err)
	}
	if record.CargoBefore != 6 || record.Dropped != 3 {
		t.Fatalf("drop record = %+v, want 6 carried and 3 dropped", record)
	}
	state := mustHaulUnit(t, l, "u1")
	if state.Phase != "downed" || state.Cargo != 0 {
		t.Fatalf("state = %+v, want a downed unit with no cargo", state)
	}
	if err := l.Respawn("u1"); err != nil {
		t.Fatalf("Respawn failed: %v", err)
	}
	if state := mustHaulUnit(t, l, "u1"); state.Phase != "idle" {
		t.Fatalf("state = %+v, want idle after respawn", state)
	}
	if err := l.Respawn("u1"); !errors.Is(err, impl.ErrUnitNotDowned) {
		t.Fatalf("second respawn error = %v, want ErrUnitNotDowned", err)
	}
}

func TestDeliveryTotalsAreKeptPerOwner(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddHaulUnit(t, l, "u2")
	mustAddDeposit(t, l, "d1", 100)
	mustAddDeposit(t, l, "d2", 100)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAddDeliveryPoint(t, l, "p2", "owner-b", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	mustAssignHaul(t, l, "u2", "d2", "p2")
	for i := 0; i < 7; i++ {
		mustStep(t, l)
	}
	if got := l.Delivered("owner-a"); got != 10 {
		t.Fatalf("delivered to owner-a = %d, want 10", got)
	}
	if got := l.Delivered("owner-b"); got != 10 {
		t.Fatalf("delivered to owner-b = %d, want 10", got)
	}
	if got := l.Delivered("owner-c"); got != 0 {
		t.Fatalf("delivered to owner-c = %d, want 0", got)
	}
}

func TestStatsReportLoopOccupancy(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddDeposit(t, l, "d1", 100)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	for i := 0; i < 7; i++ {
		mustStep(t, l)
	}
	stats := l.Stats()
	if stats.Frame != 7 || stats.Units != 1 || stats.Deposits != 1 || stats.DeliveryPoints != 1 {
		t.Fatalf("stats = %+v, want frame 7 with one unit, deposit and point", stats)
	}
	if stats.Delivered != 10 || stats.Waiting != 0 || stats.Downed != 0 {
		t.Fatalf("stats = %+v, want 10 delivered and no waiting or downed units", stats)
	}
}

func TestSnapshotRestorePreservesHaulProgress(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddDeposit(t, l, "d1", 100)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	mustStep(t, l)
	mustStep(t, l)
	mustStep(t, l)
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newHaulLoop(impl.HaulConfig{TravelFrames: 5, HarvestPerFrame: 1, CarryCap: 1, DropPercent: 0, WaitSlots: 0})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != l.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), l.Config())
	}
	state := mustHaulUnit(t, restored, "u1")
	if state.Phase != "harvesting" || state.Cargo != 4 || state.TravelLeft != 0 {
		t.Fatalf("restored unit = %+v, want harvesting with cargo 4", state)
	}
	deposit, ok := restored.Deposit("d1")
	if !ok || deposit.Remaining != 96 {
		t.Fatalf("restored deposit = %+v/%v, want 96 units left", deposit, ok)
	}
	for i := 0; i < 4; i++ {
		mustStep(t, restored)
	}
	if got := restored.Delivered("owner-a"); got != 10 {
		t.Fatalf("delivered after restore = %d, want 10", got)
	}
	if stats := restored.Stats(); stats.Frame != 7 {
		t.Fatalf("frame after restore = %d, want 7", stats.Frame)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddDeposit(t, l, "d1", 100)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	mustAssignHaul(t, l, "u1", "d1", "p1")
	mustStep(t, l)
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore([]byte("not-a-haul-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if state := mustHaulUnit(t, l, "u1"); state.Phase != "harvesting" || state.DepositID != "d1" {
		t.Fatalf("state after bad restore = %+v, want the harvesting run kept", state)
	}
	if deposit, ok := l.Deposit("d1"); !ok || deposit.Remaining != 100 {
		t.Fatalf("deposit after bad restore = %+v/%v, want 100 units kept", deposit, ok)
	}
}

func TestConcurrentAssignAllowsOneWinner(t *testing.T) {
	l := newHaulLoop(defaultHaulConfig())
	mustAddHaulUnit(t, l, "u1")
	mustAddDeposit(t, l, "d1", 100)
	mustAddDeliveryPoint(t, l, "p1", "owner-a", 1)
	const workers = 12
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.Assign("u1", "d1", "p1"); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("successful assignments = %d, want exactly one", wins)
	}
	if state := mustHaulUnit(t, l, "u1"); state.Phase != "outbound" {
		t.Fatalf("state = %+v, want the winning assignment to start the run", state)
	}
}
