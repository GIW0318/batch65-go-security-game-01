package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering haul units, deposits and delivery points,
// assigning runs and stepping the loop.
var (
	ErrInvalidConfig         = errors.New("invalid haul config")
	ErrInvalidRequest        = errors.New("invalid haul request")
	ErrUnitExists            = errors.New("haul unit already exists")
	ErrUnitNotFound          = errors.New("haul unit not found")
	ErrUnitBusy              = errors.New("haul unit is not idle")
	ErrUnitDowned            = errors.New("haul unit already downed")
	ErrUnitNotDowned         = errors.New("haul unit is not downed")
	ErrDepositExists         = errors.New("deposit already exists")
	ErrDepositNotFound       = errors.New("deposit not found")
	ErrDeliveryPointExists   = errors.New("delivery point already exists")
	ErrDeliveryPointNotFound = errors.New("delivery point not found")
	ErrBadSnapshot           = errors.New("malformed haul snapshot")
)

// HaulConfig carries the travel and harvest timing plus the hard budgets.
type HaulConfig struct {
	TravelFrames    int
	HarvestPerFrame int
	CarryCap        int
	DropPercent     int
	WaitSlots       int
}

// UnitState is the outward view of one haul unit.
type UnitState struct {
	UnitID     string
	Phase      string
	Cargo      int
	DepositID  string
	PointID    string
	TravelLeft int
}

// DepositState reports the remaining amount of one resource deposit.
type DepositState struct {
	DepositID string
	Remaining int
}

// DeliveryPointState reports one delivery point and its waiting positions.
type DeliveryPointState struct {
	PointID   string
	OwnerID   string
	Slots     int
	Waiting   int
	Delivered int
}

// HaulEvent is one deterministic transition produced by a step.
type HaulEvent struct {
	Frame   int
	UnitID  string
	Kind    string
	Amount  int
	OwnerID string
}

// DropRecord reports the cargo lost when a unit is knocked down.
type DropRecord struct {
	UnitID      string
	CargoBefore int
	Dropped     int
}

// HaulStats reports loop occupancy and delivery totals.
type HaulStats struct {
	Frame          int
	Units          int
	Deposits       int
	DeliveryPoints int
	Delivered      int
	Waiting        int
	Downed         int
}

// HaulWorkerLoop owns haul units, resource deposits, delivery points and their
// deterministic frame-by-frame progress.
type HaulWorkerLoop struct {
	cfg HaulConfig
	mu  sync.Mutex
}

// NewHaulWorkerLoop builds an empty loop with the given timing and budgets.
func NewHaulWorkerLoop(cfg HaulConfig) *HaulWorkerLoop {
	return &HaulWorkerLoop{cfg: cfg}
}

// Config returns the timing and budget policy the loop was built with.
func (l *HaulWorkerLoop) Config() HaulConfig {
	return l.cfg
}

// AddUnit registers one haul unit in the idle phase.
func (l *HaulWorkerLoop) AddUnit(unitID string) error {
	return errNotImplemented
}

// AddDeposit registers one resource deposit with a positive remaining amount.
func (l *HaulWorkerLoop) AddDeposit(depositID string, amount int) error {
	return errNotImplemented
}

// AddDeliveryPoint registers one delivery point with its owner and active slot
// count.
func (l *HaulWorkerLoop) AddDeliveryPoint(pointID, ownerID string, slots int) error {
	return errNotImplemented
}

// Assign starts one idle unit towards a deposit and a delivery point.
func (l *HaulWorkerLoop) Assign(unitID, depositID, pointID string) error {
	return errNotImplemented
}

// Step advances the whole loop by exactly one frame and returns the transitions
// in deterministic unit identifier order.
func (l *HaulWorkerLoop) Step() ([]HaulEvent, error) {
	return nil, errNotImplemented
}

// Unit reports one unit's phase, cargo and run targets.
func (l *HaulWorkerLoop) Unit(unitID string) (UnitState, bool) {
	return UnitState{}, false
}

// Deposit reports one deposit's remaining amount.
func (l *HaulWorkerLoop) Deposit(depositID string) (DepositState, bool) {
	return DepositState{}, false
}

// DeliveryPoint reports one delivery point's slots, waiting units and delivered
// total.
func (l *HaulWorkerLoop) DeliveryPoint(pointID string) (DeliveryPointState, bool) {
	return DeliveryPointState{}, false
}

// Delivered returns how much cargo has been credited to one owner.
func (l *HaulWorkerLoop) Delivered(ownerID string) int {
	return 0
}

// KnockDown takes one unit down, dropping the configured share of its cargo.
func (l *HaulWorkerLoop) KnockDown(unitID string) (DropRecord, error) {
	return DropRecord{}, errNotImplemented
}

// Respawn returns one downed unit to the idle phase without cargo.
func (l *HaulWorkerLoop) Respawn(unitID string) error {
	return errNotImplemented
}

// Stats reports units, deposits, delivery points and delivery totals.
func (l *HaulWorkerLoop) Stats() HaulStats {
	return HaulStats{}
}

// Snapshot exports the frame, configuration, units, deposits, delivery points
// and owner totals.
func (l *HaulWorkerLoop) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole loop state from a snapshot.
func (l *HaulWorkerLoop) Restore(data []byte) error {
	return errNotImplemented
}
