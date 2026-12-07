package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

const (
	phaseIdle       = "idle"
	phaseOutbound   = "outbound"
	phaseHarvesting = "harvesting"
	phaseInbound    = "inbound"
	phaseWaiting    = "waiting"
	phaseDowned     = "downed"

	eventOutbound      = "outbound"
	eventArriveDeposit = "arrive_deposit"
	eventHarvest       = "harvest"
	eventInbound       = "inbound"
	eventWaiting       = "waiting"
	eventDeliver       = "deliver"
	eventIdle          = "idle"

	haulSnapshotMagic   = "gsb-haul-worker-loop"
	haulSnapshotVersion = 1

	// These hard limits keep every frame counter, capacity and queue budget
	// finite and keep arithmetic involving a full voyage within int bounds.
	maxTravelFrames    = 1_000_000
	maxHarvestPerFrame = 1_000_000
	maxCarryCap        = 1_000_000_000
	maxWaitSlots       = 1_000_000
	maxDeliverySlots   = 1_000_000
	maxDepositAmount   = 1_000_000_000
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

type haulUnit struct {
	id           string
	phase        string
	cargo        int
	depositID    string
	pointID      string
	travelLeft   int
	arrivalFrame int
	waitQueued   bool
}

type deposit struct {
	id        string
	remaining int
}

type deliveryPoint struct {
	id        string
	ownerID   string
	slots     int
	delivered int
	waiting   []string
}

// HaulWorkerLoop owns haul units, resource deposits, delivery points and their
// deterministic frame-by-frame progress.
type HaulWorkerLoop struct {
	cfg      HaulConfig
	mu       sync.Mutex
	frame    int
	units    map[string]*haulUnit
	deposits map[string]*deposit
	points   map[string]*deliveryPoint
	owners   map[string]int
}

// NewHaulWorkerLoop builds an empty loop with the given timing and budgets.
func NewHaulWorkerLoop(cfg HaulConfig) *HaulWorkerLoop {
	return &HaulWorkerLoop{
		cfg:      cfg,
		units:    make(map[string]*haulUnit),
		deposits: make(map[string]*deposit),
		points:   make(map[string]*deliveryPoint),
		owners:   make(map[string]int),
	}
}

func validateHaulConfig(cfg HaulConfig) error {
	if cfg.TravelFrames <= 0 || cfg.TravelFrames > maxTravelFrames {
		return ErrInvalidConfig
	}
	if cfg.HarvestPerFrame <= 0 || cfg.HarvestPerFrame > maxHarvestPerFrame {
		return ErrInvalidConfig
	}
	if cfg.CarryCap <= 0 || cfg.CarryCap > maxCarryCap {
		return ErrInvalidConfig
	}
	if cfg.DropPercent < 0 || cfg.DropPercent > 100 {
		return ErrInvalidConfig
	}
	if cfg.WaitSlots < 0 || cfg.WaitSlots > maxWaitSlots {
		return ErrInvalidConfig
	}
	return nil
}

func blankHaulID(id string) bool {
	return strings.TrimSpace(id) == ""
}

func (l *HaulWorkerLoop) unitIDs() []string {
	ids := make([]string, 0, len(l.units))
	for id := range l.units {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (l *HaulWorkerLoop) pointIDs() []string {
	ids := make([]string, 0, len(l.points))
	for id := range l.points {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (l *HaulWorkerLoop) depositIDs() []string {
	ids := make([]string, 0, len(l.deposits))
	for id := range l.deposits {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Config returns the timing and budget policy the loop was built with.
func (l *HaulWorkerLoop) Config() HaulConfig {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

// AddUnit registers one haul unit in the idle phase.
func (l *HaulWorkerLoop) AddUnit(unitID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := validateHaulConfig(l.cfg); err != nil {
		return err
	}
	if blankHaulID(unitID) {
		return ErrInvalidRequest
	}
	if _, ok := l.units[unitID]; ok {
		return ErrUnitExists
	}
	l.units[unitID] = &haulUnit{id: unitID, phase: phaseIdle}
	return nil
}

// AddDeposit registers one resource deposit with a positive remaining amount.
func (l *HaulWorkerLoop) AddDeposit(depositID string, amount int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := validateHaulConfig(l.cfg); err != nil {
		return err
	}
	if blankHaulID(depositID) || amount <= 0 || amount > maxDepositAmount {
		return ErrInvalidRequest
	}
	if _, ok := l.deposits[depositID]; ok {
		return ErrDepositExists
	}
	l.deposits[depositID] = &deposit{id: depositID, remaining: amount}
	return nil
}

// AddDeliveryPoint registers one delivery point with its owner and active slot
// count.
func (l *HaulWorkerLoop) AddDeliveryPoint(pointID, ownerID string, slots int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := validateHaulConfig(l.cfg); err != nil {
		return err
	}
	if blankHaulID(pointID) || blankHaulID(ownerID) || slots <= 0 || slots > maxDeliverySlots {
		return ErrInvalidRequest
	}
	if _, ok := l.points[pointID]; ok {
		return ErrDeliveryPointExists
	}
	l.points[pointID] = &deliveryPoint{
		id:      pointID,
		ownerID: ownerID,
		slots:   slots,
	}
	if _, ok := l.owners[ownerID]; !ok {
		l.owners[ownerID] = 0
	}
	return nil
}

// Assign starts one idle unit towards a deposit and a delivery point.
func (l *HaulWorkerLoop) Assign(unitID, depositID, pointID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := validateHaulConfig(l.cfg); err != nil {
		return err
	}
	if blankHaulID(unitID) || blankHaulID(depositID) || blankHaulID(pointID) {
		return ErrInvalidRequest
	}
	unit, ok := l.units[unitID]
	if !ok {
		return ErrUnitNotFound
	}
	if _, ok := l.deposits[depositID]; !ok {
		return ErrDepositNotFound
	}
	if _, ok := l.points[pointID]; !ok {
		return ErrDeliveryPointNotFound
	}
	if unit.phase != phaseIdle {
		return ErrUnitBusy
	}
	unit.phase = phaseOutbound
	unit.cargo = 0
	unit.depositID = depositID
	unit.pointID = pointID
	unit.travelLeft = l.cfg.TravelFrames
	unit.arrivalFrame = 0
	unit.waitQueued = false
	return nil
}

// Step advances the whole loop by exactly one frame and returns the transitions
// in deterministic unit identifier order.
func (l *HaulWorkerLoop) Step() ([]HaulEvent, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := validateHaulConfig(l.cfg); err != nil {
		return nil, err
	}

	l.frame++
	events := make([]HaulEvent, 0)
	ready := make([]string, 0)
	allIDs := l.unitIDs()

	for _, id := range allIDs {
		unit := l.units[id]
		switch unit.phase {
		case phaseOutbound:
			if unit.travelLeft > 0 {
				unit.travelLeft--
			}
			if unit.travelLeft > 0 {
				events = append(events, HaulEvent{
					Frame:  l.frame,
					UnitID: id,
					Kind:   eventOutbound,
					Amount: unit.travelLeft,
				})
				continue
			}
			dep, ok := l.deposits[unit.depositID]
			if !ok {
				unit.phase = phaseIdle
				unit.cargo = 0
				unit.depositID = ""
				unit.pointID = ""
				unit.travelLeft = 0
				events = append(events, HaulEvent{
					Frame:  l.frame,
					UnitID: id,
					Kind:   eventIdle,
				})
				continue
			}
			if dep.remaining <= 0 {
				unit.phase = phaseIdle
				unit.cargo = 0
				unit.depositID = ""
				unit.pointID = ""
				unit.travelLeft = 0
				unit.arrivalFrame = 0
				events = append(events, HaulEvent{
					Frame:  l.frame,
					UnitID: id,
					Kind:   eventIdle,
				})
				continue
			}
			unit.phase = phaseHarvesting
			unit.travelLeft = 0
			events = append(events, HaulEvent{
				Frame:  l.frame,
				UnitID: id,
				Kind:   eventArriveDeposit,
				Amount: dep.remaining,
			})

		case phaseHarvesting:
			dep, ok := l.deposits[unit.depositID]
			if !ok || dep.remaining <= 0 {
				if unit.cargo > 0 {
					unit.phase = phaseInbound
					unit.travelLeft = l.cfg.TravelFrames
					events = append(events, HaulEvent{
						Frame:  l.frame,
						UnitID: id,
						Kind:   eventInbound,
						Amount: unit.cargo,
					})
				} else {
					unit.phase = phaseIdle
					unit.depositID = ""
					unit.pointID = ""
					unit.travelLeft = 0
					events = append(events, HaulEvent{
						Frame:  l.frame,
						UnitID: id,
						Kind:   eventIdle,
					})
				}
				continue
			}

			space := l.cfg.CarryCap - unit.cargo
			if space < 0 {
				space = 0
			}
			amount := l.cfg.HarvestPerFrame
			if amount > space {
				amount = space
			}
			if amount > dep.remaining {
				amount = dep.remaining
			}
			if amount > 0 {
				dep.remaining -= amount
				unit.cargo += amount
				events = append(events, HaulEvent{
					Frame:  l.frame,
					UnitID: id,
					Kind:   eventHarvest,
					Amount: amount,
				})
			}
			if unit.cargo >= l.cfg.CarryCap || dep.remaining <= 0 {
				unit.phase = phaseInbound
				unit.travelLeft = l.cfg.TravelFrames
				unit.arrivalFrame = 0
				events = append(events, HaulEvent{
					Frame:  l.frame,
					UnitID: id,
					Kind:   eventInbound,
					Amount: unit.cargo,
				})
			}

		case phaseInbound:
			if unit.travelLeft > 0 {
				unit.travelLeft--
			}
			if unit.travelLeft > 0 {
				events = append(events, HaulEvent{
					Frame:  l.frame,
					UnitID: id,
					Kind:   eventInbound,
					Amount: unit.travelLeft,
				})
				continue
			}
			unit.arrivalFrame = l.frame
			ready = append(ready, id)

		case phaseWaiting, phaseIdle, phaseDowned:
			// Waiting units are arbitrated below. Idle and downed units do
			// not migrate during a frame.
		}
	}

	for _, pointID := range l.pointIDs() {
		point := l.points[pointID]
		slotsLeft := point.slots

		existing := make([]string, 0)
		for _, id := range allIDs {
			unit := l.units[id]
			if unit.phase == phaseWaiting && unit.pointID == pointID {
				existing = append(existing, id)
			}
		}
		sort.SliceStable(existing, func(i, j int) bool {
			left := l.units[existing[i]]
			right := l.units[existing[j]]
			if left.arrivalFrame != right.arrivalFrame {
				return left.arrivalFrame < right.arrivalFrame
			}
			return left.id < right.id
		})

		newArrivals := make([]string, 0)
		for _, id := range ready {
			if l.units[id].pointID == pointID {
				newArrivals = append(newArrivals, id)
			}
		}
		// ready already follows the allIDs order.
		candidates := append(existing, newArrivals...)

		for _, id := range candidates {
			unit := l.units[id]
			wasReady := unit.phase == phaseInbound
			if slotsLeft > 0 {
				amount := unit.cargo
				point.delivered += amount
				l.owners[point.ownerID] += amount
				if unit.waitQueued {
					removeQueued(point, id)
				}
				unit.phase = phaseIdle
				unit.cargo = 0
				unit.depositID = ""
				unit.pointID = ""
				unit.travelLeft = 0
				unit.arrivalFrame = 0
				unit.waitQueued = false
				slotsLeft--
				events = append(events, HaulEvent{
					Frame:   l.frame,
					UnitID:  id,
					Kind:    eventDeliver,
					Amount:  amount,
					OwnerID: point.ownerID,
				})
				continue
			}

			if unit.phase == phaseInbound {
				unit.phase = phaseWaiting
				unit.travelLeft = 0
				unit.arrivalFrame = l.frame
			}
			if !unit.waitQueued && len(point.waiting) < l.cfg.WaitSlots {
				point.waiting = append(point.waiting, id)
				unit.waitQueued = true
			}
			if wasReady {
				events = append(events, HaulEvent{
					Frame:  l.frame,
					UnitID: id,
					Kind:   eventWaiting,
					Amount: unit.cargo,
				})
			}
		}
	}

	sort.SliceStable(events, func(i, j int) bool {
		return events[i].UnitID < events[j].UnitID
	})
	return events, nil
}

func removeQueued(point *deliveryPoint, unitID string) {
	for i, id := range point.waiting {
		if id == unitID {
			copy(point.waiting[i:], point.waiting[i+1:])
			point.waiting = point.waiting[:len(point.waiting)-1]
			return
		}
	}
}

// Unit reports one unit's phase, cargo and run targets.
func (l *HaulWorkerLoop) Unit(unitID string) (UnitState, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	unit, ok := l.units[unitID]
	if !ok {
		return UnitState{}, false
	}
	return UnitState{
		UnitID:     unit.id,
		Phase:      unit.phase,
		Cargo:      unit.cargo,
		DepositID:  unit.depositID,
		PointID:    unit.pointID,
		TravelLeft: unit.travelLeft,
	}, true
}

// Deposit reports one deposit's remaining amount.
func (l *HaulWorkerLoop) Deposit(depositID string) (DepositState, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dep, ok := l.deposits[depositID]
	if !ok {
		return DepositState{}, false
	}
	return DepositState{DepositID: dep.id, Remaining: dep.remaining}, true
}

// DeliveryPoint reports one delivery point's slots, waiting units and delivered
// total.
func (l *HaulWorkerLoop) DeliveryPoint(pointID string) (DeliveryPointState, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	point, ok := l.points[pointID]
	if !ok {
		return DeliveryPointState{}, false
	}
	return DeliveryPointState{
		PointID:   point.id,
		OwnerID:   point.ownerID,
		Slots:     point.slots,
		Waiting:   len(point.waiting),
		Delivered: point.delivered,
	}, true
}

// Delivered returns how much cargo has been credited to one owner.
func (l *HaulWorkerLoop) Delivered(ownerID string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.owners[ownerID]
}

// KnockDown takes one unit down, dropping the configured share of its cargo.
func (l *HaulWorkerLoop) KnockDown(unitID string) (DropRecord, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := validateHaulConfig(l.cfg); err != nil {
		return DropRecord{}, err
	}
	if blankHaulID(unitID) {
		return DropRecord{}, ErrInvalidRequest
	}
	unit, ok := l.units[unitID]
	if !ok {
		return DropRecord{}, ErrUnitNotFound
	}
	if unit.phase == phaseDowned {
		return DropRecord{}, ErrUnitDowned
	}

	before := unit.cargo
	dropped := before * l.cfg.DropPercent / 100
	if unit.waitQueued {
		if point, ok := l.points[unit.pointID]; ok {
			removeQueued(point, unitID)
		}
	}
	unit.phase = phaseDowned
	unit.cargo = 0
	unit.depositID = ""
	unit.pointID = ""
	unit.travelLeft = 0
	unit.arrivalFrame = 0
	unit.waitQueued = false
	return DropRecord{
		UnitID:      unitID,
		CargoBefore: before,
		Dropped:     dropped,
	}, nil
}

// Respawn returns one downed unit to the idle phase without cargo.
func (l *HaulWorkerLoop) Respawn(unitID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := validateHaulConfig(l.cfg); err != nil {
		return err
	}
	if blankHaulID(unitID) {
		return ErrInvalidRequest
	}
	unit, ok := l.units[unitID]
	if !ok {
		return ErrUnitNotFound
	}
	if unit.phase != phaseDowned {
		return ErrUnitNotDowned
	}
	unit.phase = phaseIdle
	unit.cargo = 0
	unit.depositID = ""
	unit.pointID = ""
	unit.travelLeft = 0
	unit.arrivalFrame = 0
	unit.waitQueued = false
	return nil
}

// Stats reports units, deposits, delivery points and delivery totals.
func (l *HaulWorkerLoop) Stats() HaulStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	stats := HaulStats{
		Frame:          l.frame,
		Units:          len(l.units),
		Deposits:       len(l.deposits),
		DeliveryPoints: len(l.points),
	}
	for _, amount := range l.owners {
		stats.Delivered += amount
	}
	for _, point := range l.points {
		stats.Waiting += len(point.waiting)
	}
	for _, unit := range l.units {
		if unit.phase == phaseDowned {
			stats.Downed++
		}
	}
	return stats
}

type snapshotUnit struct {
	UnitID       string `json:"unit_id"`
	Phase        string `json:"phase"`
	Cargo        int    `json:"cargo"`
	DepositID    string `json:"deposit_id"`
	PointID      string `json:"point_id"`
	TravelLeft   int    `json:"travel_left"`
	ArrivalFrame int    `json:"arrival_frame"`
	WaitQueued   bool   `json:"wait_queued"`
}

type snapshotDeposit struct {
	DepositID string `json:"deposit_id"`
	Remaining int    `json:"remaining"`
}

type snapshotPoint struct {
	PointID   string   `json:"point_id"`
	OwnerID   string   `json:"owner_id"`
	Slots     int      `json:"slots"`
	Delivered int      `json:"delivered"`
	Waiting   []string `json:"waiting"`
}

type snapshotEnvelope struct {
	Magic    string            `json:"magic"`
	Version  int               `json:"version"`
	Frame    int               `json:"frame"`
	Config   HaulConfig        `json:"config"`
	Units    []snapshotUnit    `json:"units"`
	Deposits []snapshotDeposit `json:"deposits"`
	Points   []snapshotPoint   `json:"points"`
	Owners   map[string]int    `json:"owners"`
}

// Snapshot exports the frame, configuration, units, deposits, delivery points
// and owner totals.
func (l *HaulWorkerLoop) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := validateHaulConfig(l.cfg); err != nil {
		return nil, err
	}

	units := make([]snapshotUnit, 0, len(l.units))
	for _, id := range l.unitIDs() {
		unit := l.units[id]
		units = append(units, snapshotUnit{
			UnitID:       unit.id,
			Phase:        unit.phase,
			Cargo:        unit.cargo,
			DepositID:    unit.depositID,
			PointID:      unit.pointID,
			TravelLeft:   unit.travelLeft,
			ArrivalFrame: unit.arrivalFrame,
			WaitQueued:   unit.waitQueued,
		})
	}
	deposits := make([]snapshotDeposit, 0, len(l.deposits))
	for _, id := range l.depositIDs() {
		dep := l.deposits[id]
		deposits = append(deposits, snapshotDeposit{
			DepositID: dep.id,
			Remaining: dep.remaining,
		})
	}
	points := make([]snapshotPoint, 0, len(l.points))
	for _, id := range l.pointIDs() {
		point := l.points[id]
		waiting := append([]string(nil), point.waiting...)
		points = append(points, snapshotPoint{
			PointID:   point.id,
			OwnerID:   point.ownerID,
			Slots:     point.slots,
			Delivered: point.delivered,
			Waiting:   waiting,
		})
	}
	owners := make(map[string]int, len(l.owners))
	for owner, amount := range l.owners {
		owners[owner] = amount
	}
	envelope := snapshotEnvelope{
		Magic:    haulSnapshotMagic,
		Version:  haulSnapshotVersion,
		Frame:    l.frame,
		Config:   l.cfg,
		Units:    units,
		Deposits: deposits,
		Points:   points,
		Owners:   owners,
	}
	return json.Marshal(envelope)
}

// Restore replaces the whole loop state from a snapshot.
func (l *HaulWorkerLoop) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != haulSnapshotMagic || envelope.Version != haulSnapshotVersion {
		return ErrBadSnapshot
	}
	if validateHaulConfig(envelope.Config) != nil || envelope.Frame < 0 {
		return ErrBadSnapshot
	}

	units := make(map[string]*haulUnit, len(envelope.Units))
	for _, saved := range envelope.Units {
		if blankHaulID(saved.UnitID) {
			return ErrBadSnapshot
		}
		if _, exists := units[saved.UnitID]; exists {
			return ErrBadSnapshot
		}
		if !validPhase(saved.Phase) || saved.Cargo < 0 || saved.Cargo > envelope.Config.CarryCap {
			return ErrBadSnapshot
		}
		if saved.TravelLeft < 0 || saved.TravelLeft > envelope.Config.TravelFrames {
			return ErrBadSnapshot
		}
		if saved.ArrivalFrame < 0 || saved.ArrivalFrame > envelope.Frame {
			return ErrBadSnapshot
		}
		units[saved.UnitID] = &haulUnit{
			id:           saved.UnitID,
			phase:        saved.Phase,
			cargo:        saved.Cargo,
			depositID:    saved.DepositID,
			pointID:      saved.PointID,
			travelLeft:   saved.TravelLeft,
			arrivalFrame: saved.ArrivalFrame,
			waitQueued:   saved.WaitQueued,
		}
	}

	deposits := make(map[string]*deposit, len(envelope.Deposits))
	for _, saved := range envelope.Deposits {
		if blankHaulID(saved.DepositID) || saved.Remaining < 0 || saved.Remaining > maxDepositAmount {
			return ErrBadSnapshot
		}
		if _, exists := deposits[saved.DepositID]; exists {
			return ErrBadSnapshot
		}
		deposits[saved.DepositID] = &deposit{id: saved.DepositID, remaining: saved.Remaining}
	}

	points := make(map[string]*deliveryPoint, len(envelope.Points))
	ownerSums := make(map[string]int)
	for _, saved := range envelope.Points {
		if blankHaulID(saved.PointID) || blankHaulID(saved.OwnerID) || saved.Slots <= 0 || saved.Slots > maxDeliverySlots {
			return ErrBadSnapshot
		}
		if saved.Delivered < 0 || len(saved.Waiting) > envelope.Config.WaitSlots {
			return ErrBadSnapshot
		}
		if _, exists := points[saved.PointID]; exists {
			return ErrBadSnapshot
		}
		waiting := append([]string(nil), saved.Waiting...)
		seen := make(map[string]bool, len(waiting))
		for _, unitID := range waiting {
			if blankHaulID(unitID) || seen[unitID] {
				return ErrBadSnapshot
			}
			seen[unitID] = true
		}
		points[saved.PointID] = &deliveryPoint{
			id:        saved.PointID,
			ownerID:   saved.OwnerID,
			slots:     saved.Slots,
			delivered: saved.Delivered,
			waiting:   waiting,
		}
		ownerSums[saved.OwnerID] += saved.Delivered
	}

	owners := make(map[string]int, len(envelope.Owners))
	for owner, amount := range envelope.Owners {
		if blankHaulID(owner) || amount < 0 {
			return ErrBadSnapshot
		}
		owners[owner] = amount
		if amount != ownerSums[owner] {
			return ErrBadSnapshot
		}
	}
	for owner := range ownerSums {
		if _, ok := owners[owner]; !ok {
			return ErrBadSnapshot
		}
	}

	for _, id := range sortedHaulKeys(units) {
		unit := units[id]
		if !validSnapshotUnit(unit, envelope.Config, envelope.Frame, deposits, points) {
			return ErrBadSnapshot
		}
	}
	for pointID, point := range points {
		queued := make(map[string]bool, len(point.waiting))
		for _, unitID := range point.waiting {
			unit, ok := units[unitID]
			if !ok || unit.phase != phaseWaiting || unit.pointID != pointID || !unit.waitQueued {
				return ErrBadSnapshot
			}
			queued[unitID] = true
		}
		for _, unit := range units {
			if unit.phase == phaseWaiting && unit.pointID == pointID && unit.waitQueued && !queued[unit.id] {
				return ErrBadSnapshot
			}
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = envelope.Config
	l.frame = envelope.Frame
	l.units = units
	l.deposits = deposits
	l.points = points
	l.owners = owners
	return nil
}

func validPhase(phase string) bool {
	switch phase {
	case phaseIdle, phaseOutbound, phaseHarvesting, phaseInbound, phaseWaiting, phaseDowned:
		return true
	default:
		return false
	}
}

func sortedHaulKeys[T any](values map[string]T) []string {
	ids := make([]string, 0, len(values))
	for id := range values {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func validSnapshotUnit(
	unit *haulUnit,
	cfg HaulConfig,
	frame int,
	deposits map[string]*deposit,
	points map[string]*deliveryPoint,
) bool {
	switch unit.phase {
	case phaseIdle:
		return unit.cargo == 0 && unit.depositID == "" && unit.pointID == "" &&
			unit.travelLeft == 0 && unit.arrivalFrame == 0 && !unit.waitQueued
	case phaseDowned:
		return unit.cargo == 0 && unit.depositID == "" && unit.pointID == "" &&
			unit.travelLeft == 0 && unit.arrivalFrame == 0 && !unit.waitQueued
	case phaseOutbound:
		if unit.cargo != 0 || unit.travelLeft <= 0 || unit.travelLeft > cfg.TravelFrames || unit.waitQueued {
			return false
		}
	case phaseHarvesting:
		if unit.cargo >= cfg.CarryCap || unit.travelLeft != 0 || unit.waitQueued {
			return false
		}
	case phaseInbound:
		if unit.cargo <= 0 || unit.travelLeft <= 0 || unit.travelLeft > cfg.TravelFrames || unit.waitQueued {
			return false
		}
	case phaseWaiting:
		if unit.cargo <= 0 || unit.travelLeft != 0 || unit.arrivalFrame <= 0 || unit.arrivalFrame > frame {
			return false
		}
	default:
		return false
	}
	if unit.phase != phaseIdle && unit.phase != phaseDowned {
		if _, ok := deposits[unit.depositID]; !ok {
			return false
		}
		if _, ok := points[unit.pointID]; !ok {
			return false
		}
	}
	if unit.depositID != "" {
		dep, ok := deposits[unit.depositID]
		if !ok {
			return false
		}
		if unit.phase == phaseHarvesting && dep.remaining <= 0 {
			return false
		}
	}
	return true
}
