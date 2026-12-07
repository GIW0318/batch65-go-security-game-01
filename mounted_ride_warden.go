package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while summoning mounts, binding riders and settling hits.
var (
	ErrInvalidID      = errors.New("invalid rider or mount id")
	ErrInvalidHit     = errors.New("invalid hit damage")
	ErrMountExists    = errors.New("mount already summoned")
	ErrMountNotFound  = errors.New("mount not found")
	ErrRiderBudget    = errors.New("rider mount budget exhausted")
	ErrMountRouted    = errors.New("mount is routed")
	ErrNotFollowing   = errors.New("mount is not following")
	ErrMountBusy      = errors.New("mount is ridden by another rider")
	ErrAlreadyRiding  = errors.New("rider already riding another mount")
	ErrNotRiding      = errors.New("rider is not riding")
	ErrStunned        = errors.New("rider is in fall stun")
	ErrCooldown       = errors.New("remount cooldown active")
	ErrFrameBackwards = errors.New("frame moved backwards")
	ErrBadSnapshot    = errors.New("malformed ride snapshot")
)

const (
	mountFollowing = "following"
	mountRidden    = "ridden"
	mountRouted    = "routed"

	rideSnapshotVersion = 1
)

// RideConfig carries the bounds applied to one rider and to one dismount.
// Non-positive values mean the corresponding bound is not enforced.
type RideConfig struct {
	MaxMountsPerRider int
	DismountThreshold int
	RemountCooldown   int
	FallStunFrames    int
}

// Mount is one summoned mount.
type Mount struct {
	MountID     string
	RiderID     string
	State       string
	SummonFrame int
}

// RideState reports the ride status of one rider.
type RideState struct {
	RiderID       string
	MountID       string
	MountState    string
	Riding        bool
	Stunned       bool
	StunUntil     int
	CooldownUntil int
	HitDamage     int
}

// RideStats reports the warden counters.
type RideStats struct {
	Summoned   int
	Mounted    int
	Dismounted int
	Defeated   int
}

type mountRecord struct {
	id          string
	ownerID     string
	state       string
	summonFrame int
	mountedBy   string
}

type riderRecord struct {
	id            string
	mountIDs      []string
	binding       string
	hitDamage     int
	stunUntil     int
	cooldownUntil int
}

type snapshotMount struct {
	MountID     string `json:"mount_id"`
	RiderID     string `json:"rider_id"`
	State       string `json:"state"`
	SummonFrame int    `json:"summon_frame"`
	MountedBy   string `json:"mounted_by,omitempty"`
}

type snapshotRider struct {
	RiderID       string   `json:"rider_id"`
	MountIDs      []string `json:"mount_ids,omitempty"`
	Binding       string   `json:"binding,omitempty"`
	HitDamage     int      `json:"hit_damage"`
	StunUntil     int      `json:"stun_until"`
	CooldownUntil int      `json:"cooldown_until"`
}

type rideSnapshot struct {
	Version int             `json:"version"`
	Config  RideConfig      `json:"config"`
	Frame   int             `json:"frame"`
	Mounts  []snapshotMount `json:"mounts"`
	Riders  []snapshotRider `json:"riders"`
	Stats   RideStats       `json:"stats"`
}

// MountedRideWarden owns mounts, rider bindings and the dismount threshold
// accounting.
type MountedRideWarden struct {
	cfg    RideConfig
	mu     sync.Mutex
	frame  int
	mounts map[string]*mountRecord
	riders map[string]*riderRecord
	stats  RideStats
}

// NewMountedRideWarden builds an empty warden with the given bounds.
func NewMountedRideWarden(cfg RideConfig) *MountedRideWarden {
	return &MountedRideWarden{
		cfg:    cfg,
		mounts: make(map[string]*mountRecord),
		riders: make(map[string]*riderRecord),
	}
}

// Config returns the bounds the warden was built with.
func (w *MountedRideWarden) Config() RideConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cfg
}

// Frame reports the current warden frame.
func (w *MountedRideWarden) Frame() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frame
}

// SetFrame moves the warden clock forward.
func (w *MountedRideWarden) SetFrame(frame int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if frame < w.frame {
		return ErrFrameBackwards
	}
	w.frame = frame
	return nil
}

// Summon registers one mount for a rider in the following state.
func (w *MountedRideWarden) Summon(riderID, mountID string) (Mount, error) {
	riderID = strings.TrimSpace(riderID)
	mountID = strings.TrimSpace(mountID)
	if riderID == "" || mountID == "" {
		return Mount{}, ErrInvalidID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, exists := w.mounts[mountID]; exists {
		return Mount{}, ErrMountExists
	}
	rider := w.ensureRider(riderID)
	if w.cfg.MaxMountsPerRider > 0 && w.aliveMountCount(rider) >= w.cfg.MaxMountsPerRider {
		return Mount{}, ErrRiderBudget
	}

	mount := &mountRecord{
		id:          mountID,
		ownerID:     riderID,
		state:       mountFollowing,
		summonFrame: w.frame,
	}
	w.mounts[mountID] = mount
	rider.mountIDs = append(rider.mountIDs, mountID)
	w.stats.Summoned++

	return Mount{
		MountID:     mount.id,
		RiderID:     mount.ownerID,
		State:       mount.state,
		SummonFrame: mount.summonFrame,
	}, nil
}

// Ride binds the rider to one following mount and transfers movement control.
func (w *MountedRideWarden) Ride(riderID, mountID string) (RideState, error) {
	riderID = strings.TrimSpace(riderID)
	mountID = strings.TrimSpace(mountID)
	if riderID == "" || mountID == "" {
		return RideState{}, ErrInvalidID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	rider := w.riders[riderID]
	if rider != nil && rider.binding != "" {
		if rider.binding == mountID {
			return w.riderState(rider), nil
		}
		return w.riderState(rider), ErrAlreadyRiding
	}

	mount, exists := w.mounts[mountID]
	if !exists {
		return rideStateFor(riderID, rider, w.frame), ErrMountNotFound
	}
	if mount.state == mountRouted {
		return rideStateFor(riderID, rider, w.frame), ErrMountRouted
	}
	if mount.state == mountRidden {
		if mount.mountedBy == riderID {
			return rideStateFor(riderID, rider, w.frame), nil
		}
		return rideStateFor(riderID, rider, w.frame), ErrMountBusy
	}
	if mount.state != mountFollowing {
		return rideStateFor(riderID, rider, w.frame), ErrNotFollowing
	}
	if rider != nil && w.frame < rider.stunUntil {
		return w.riderState(rider), ErrStunned
	}
	if rider != nil && w.frame < rider.cooldownUntil {
		return w.riderState(rider), ErrCooldown
	}

	rider = w.ensureRider(riderID)
	rider.binding = mountID
	rider.hitDamage = 0
	mount.state = mountRidden
	mount.mountedBy = riderID
	w.stats.Mounted++

	return w.riderState(rider), nil
}

// ApplyHit accumulates damage on the rider and dismounts when the threshold is
// crossed.
func (w *MountedRideWarden) ApplyHit(riderID string, damage int) (RideState, error) {
	riderID = strings.TrimSpace(riderID)
	if riderID == "" {
		return RideState{}, ErrInvalidID
	}
	if damage <= 0 {
		return RideState{}, ErrInvalidHit
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	rider := w.riders[riderID]
	if rider == nil || rider.binding == "" {
		return RideState{}, ErrNotRiding
	}
	mount := w.mounts[rider.binding]
	if mount == nil || mount.state != mountRidden {
		return RideState{}, ErrNotRiding
	}

	rider.hitDamage += damage
	if w.cfg.DismountThreshold > 0 && rider.hitDamage >= w.cfg.DismountThreshold {
		w.dismount(rider, mount)
		return w.stateForMount(rider, mount), nil
	}
	return w.riderState(rider), nil
}

// DefeatMount routes one mount and forces its rider down when it was ridden.
func (w *MountedRideWarden) DefeatMount(mountID string) (RideState, error) {
	mountID = strings.TrimSpace(mountID)
	if mountID == "" {
		return RideState{}, ErrInvalidID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	mount, exists := w.mounts[mountID]
	if !exists {
		return RideState{}, ErrMountNotFound
	}
	if mount.state == mountRouted {
		if rider := w.riders[mount.ownerID]; rider != nil {
			return w.stateForMount(rider, mount), nil
		}
		return RideState{MountID: mount.id, MountState: mount.state}, nil
	}

	wasRidden := mount.state == mountRidden
	riderID := mount.mountedBy
	if riderID == "" {
		riderID = mount.ownerID
	}
	rider := w.riders[riderID]

	mount.state = mountRouted
	mount.mountedBy = ""
	w.stats.Defeated++

	if wasRidden && rider != nil {
		w.stats.Dismounted++
		rider.binding = ""
		rider.hitDamage = 0
		rider.stunUntil = w.frame + w.cfg.FallStunFrames
		rider.cooldownUntil = w.frame + w.cfg.RemountCooldown
	}

	if rider == nil {
		rider = w.riders[mount.ownerID]
	}
	if rider == nil {
		return RideState{MountID: mount.id, MountState: mount.state}, nil
	}
	return w.stateForMount(rider, mount), nil
}

// Advance moves the warden clock forward.
func (w *MountedRideWarden) Advance(toFrame int) error {
	return w.SetFrame(toFrame)
}

// Current reports the ride status of one rider.
func (w *MountedRideWarden) Current(riderID string) (RideState, bool) {
	riderID = strings.TrimSpace(riderID)
	if riderID == "" {
		return RideState{}, false
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	rider := w.riders[riderID]
	if rider == nil {
		return RideState{}, false
	}
	if rider.binding != "" {
		if mount := w.mounts[rider.binding]; mount != nil {
			return w.stateForMount(rider, mount), true
		}
	}
	if len(rider.mountIDs) == 0 {
		return RideState{}, false
	}
	for i := len(rider.mountIDs) - 1; i >= 0; i-- {
		mount := w.mounts[rider.mountIDs[i]]
		if mount != nil && mount.state != mountRouted {
			return w.stateForMount(rider, mount), true
		}
	}
	for i := len(rider.mountIDs) - 1; i >= 0; i-- {
		mount := w.mounts[rider.mountIDs[i]]
		if mount != nil {
			return w.stateForMount(rider, mount), true
		}
	}
	return RideState{}, false
}

// Stats reports the warden counters.
func (w *MountedRideWarden) Stats() RideStats {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stats
}

// Snapshot exports the clock, mounts, rider bindings and pending timers.
func (w *MountedRideWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	keys := make([]string, 0, len(w.mounts))
	for id := range w.mounts {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	mounts := make([]snapshotMount, 0, len(keys))
	for _, id := range keys {
		mount := w.mounts[id]
		mounts = append(mounts, snapshotMount{
			MountID:     mount.id,
			RiderID:     mount.ownerID,
			State:       mount.state,
			SummonFrame: mount.summonFrame,
			MountedBy:   mount.mountedBy,
		})
	}

	keys = keys[:0]
	for id := range w.riders {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	riders := make([]snapshotRider, 0, len(keys))
	for _, id := range keys {
		rider := w.riders[id]
		riders = append(riders, snapshotRider{
			RiderID:       rider.id,
			MountIDs:      append([]string(nil), rider.mountIDs...),
			Binding:       rider.binding,
			HitDamage:     rider.hitDamage,
			StunUntil:     rider.stunUntil,
			CooldownUntil: rider.cooldownUntil,
		})
	}

	data, err := json.Marshal(rideSnapshot{
		Version: rideSnapshotVersion,
		Config:  w.cfg,
		Frame:   w.frame,
		Mounts:  mounts,
		Riders:  riders,
		Stats:   w.stats,
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole warden state from a snapshot.
func (w *MountedRideWarden) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap rideSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || snap.Version != rideSnapshotVersion {
		return ErrBadSnapshot
	}
	if snap.Frame < 0 || snap.Stats.Summoned < 0 || snap.Stats.Mounted < 0 ||
		snap.Stats.Dismounted < 0 || snap.Stats.Defeated < 0 {
		return ErrBadSnapshot
	}

	mounts := make(map[string]*mountRecord, len(snap.Mounts))
	for _, saved := range snap.Mounts {
		if strings.TrimSpace(saved.MountID) == "" || strings.TrimSpace(saved.RiderID) == "" {
			return ErrBadSnapshot
		}
		if saved.State != mountFollowing && saved.State != mountRidden && saved.State != mountRouted {
			return ErrBadSnapshot
		}
		if _, exists := mounts[saved.MountID]; exists {
			return ErrBadSnapshot
		}
		mounts[saved.MountID] = &mountRecord{
			id:          saved.MountID,
			ownerID:     saved.RiderID,
			state:       saved.State,
			summonFrame: saved.SummonFrame,
			mountedBy:   saved.MountedBy,
		}
	}

	riders := make(map[string]*riderRecord, len(snap.Riders))
	referenced := make(map[string]bool, len(snap.Mounts))
	for _, saved := range snap.Riders {
		if strings.TrimSpace(saved.RiderID) == "" || saved.HitDamage < 0 {
			return ErrBadSnapshot
		}
		if _, exists := riders[saved.RiderID]; exists {
			return ErrBadSnapshot
		}
		rider := &riderRecord{
			id:            saved.RiderID,
			mountIDs:      append([]string(nil), saved.MountIDs...),
			binding:       saved.Binding,
			hitDamage:     saved.HitDamage,
			stunUntil:     saved.StunUntil,
			cooldownUntil: saved.CooldownUntil,
		}
		for _, mountID := range rider.mountIDs {
			mount := mounts[mountID]
			if mount == nil || mount.ownerID != rider.id || referenced[mountID] {
				return ErrBadSnapshot
			}
			referenced[mountID] = true
		}
		if rider.binding != "" {
			mount := mounts[rider.binding]
			if mount == nil || mount.state != mountRidden || mount.mountedBy != rider.id {
				return ErrBadSnapshot
			}
		}
		riders[rider.id] = rider
	}

	for id, mount := range mounts {
		if owner := riders[mount.ownerID]; owner == nil || !referenced[id] {
			return ErrBadSnapshot
		}
		if mount.state == mountRidden {
			if mount.mountedBy == "" {
				return ErrBadSnapshot
			}
			rider := riders[mount.mountedBy]
			if rider == nil || rider.binding != mount.id {
				return ErrBadSnapshot
			}
			continue
		}
		if mount.mountedBy != "" {
			return ErrBadSnapshot
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.cfg = snap.Config
	w.frame = snap.Frame
	w.mounts = mounts
	w.riders = riders
	w.stats = snap.Stats
	return nil
}

func (w *MountedRideWarden) ensureRider(riderID string) *riderRecord {
	if rider := w.riders[riderID]; rider != nil {
		return rider
	}
	rider := &riderRecord{id: riderID}
	w.riders[riderID] = rider
	return rider
}

func (w *MountedRideWarden) aliveMountCount(rider *riderRecord) int {
	count := 0
	for _, mountID := range rider.mountIDs {
		if mount := w.mounts[mountID]; mount != nil && mount.state != mountRouted {
			count++
		}
	}
	return count
}

func (w *MountedRideWarden) dismount(rider *riderRecord, mount *mountRecord) {
	mount.state = mountFollowing
	mount.mountedBy = ""
	rider.binding = ""
	rider.hitDamage = 0
	rider.stunUntil = w.frame + w.cfg.FallStunFrames
	rider.cooldownUntil = w.frame + w.cfg.RemountCooldown
	w.stats.Dismounted++
}

func (w *MountedRideWarden) riderState(rider *riderRecord) RideState {
	state := RideState{
		RiderID:       rider.id,
		Stunned:       w.frame < rider.stunUntil,
		StunUntil:     rider.stunUntil,
		CooldownUntil: rider.cooldownUntil,
		HitDamage:     rider.hitDamage,
	}
	if rider.binding == "" {
		return state
	}
	mount := w.mounts[rider.binding]
	if mount == nil {
		return state
	}
	state.MountID = mount.id
	state.MountState = mount.state
	state.Riding = mount.state == mountRidden && mount.mountedBy == rider.id
	return state
}

func (w *MountedRideWarden) stateForMount(rider *riderRecord, mount *mountRecord) RideState {
	return RideState{
		RiderID:       rider.id,
		MountID:       mount.id,
		MountState:    mount.state,
		Riding:        mount.state == mountRidden && mount.mountedBy == rider.id,
		Stunned:       w.frame < rider.stunUntil,
		StunUntil:     rider.stunUntil,
		CooldownUntil: rider.cooldownUntil,
		HitDamage:     rider.hitDamage,
	}
}

func rideStateFor(riderID string, rider *riderRecord, frame int) RideState {
	if rider == nil {
		return RideState{RiderID: riderID}
	}
	return RideState{
		RiderID:       rider.id,
		Stunned:       frame < rider.stunUntil,
		StunUntil:     rider.stunUntil,
		CooldownUntil: rider.cooldownUntil,
		HitDamage:     rider.hitDamage,
	}
}
