package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while configuring access ports and admitting frames.
var (
	ErrInvalidConfig = errors.New("invalid port configuration")
	ErrPortBudget    = errors.New("port budget exhausted")
	ErrPortUnknown   = errors.New("port is not configured")
	ErrPortNotFound  = errors.New("port not found")
	ErrInvalidFrame  = errors.New("invalid frame")
	ErrBadSnapshot   = errors.New("malformed admission snapshot")
)

const (
	minVLANID = 1
	maxVLANID = 4094

	reasonStackedTags   = "stacked VLAN tags are not permitted on access ports"
	reasonNativeTagged  = "tagged frames on the native VLAN are forbidden"
	reasonTagNotAllowed = "VLAN tag is not permitted on this port"
)

// AdmissionConfig carries the bound on configured access ports. A
// non-positive value means no bound.
type AdmissionConfig struct {
	MaxPorts int
}

// PortInfo describes one access port and its tag admission counters.
type PortInfo struct {
	PortID         string
	NativeVLAN     int
	AllowedTags    []int
	Generation     int
	Admitted       uint64
	Dropped        uint64
	StackedDropped uint64
}

// Frame is one ingress frame. Tags are ordered from outer to inner.
type Frame struct {
	PortID       string
	Tags         []int
	PayloadBytes int
}

// Verdict is the admission outcome of one frame.
type Verdict struct {
	PortID     string
	Admitted   bool
	VLAN       int
	Tagged     bool
	Generation int
	Reason     string
}

// AdmissionStats aggregates per-port admission counters.
type AdmissionStats struct {
	Ports            int
	Admitted         uint64
	Dropped          uint64
	StackedDropped   uint64
	Reconfigurations int
}

// portState is the owned, mutable state of one configured port.
type portState struct {
	info PortInfo
}

// VlanPortAdmission owns access port configuration and tag admission.
type VlanPortAdmission struct {
	cfg              AdmissionConfig
	reconfigurations int
	ports            map[string]*portState
	mu               sync.Mutex
}

// NewVlanPortAdmission builds an empty admission table with the given port
// bound.
func NewVlanPortAdmission(cfg AdmissionConfig) *VlanPortAdmission {
	return &VlanPortAdmission{
		cfg:   cfg,
		ports: make(map[string]*portState),
	}
}

// Config returns the limits the table was built with.
func (v *VlanPortAdmission) Config() AdmissionConfig {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.cfg
}

// ConfigurePort replaces the native VLAN and allowed tag set of one port and
// advances its configuration generation.
func (v *VlanPortAdmission) ConfigurePort(portID string, nativeVLAN int, allowedTags []int) (PortInfo, error) {
	if strings.TrimSpace(portID) == "" || !validVLANID(nativeVLAN) {
		return PortInfo{}, ErrInvalidConfig
	}
	for _, tag := range allowedTags {
		if !validVLANID(tag) {
			return PortInfo{}, ErrInvalidConfig
		}
	}
	allowed := normalizeTags(allowedTags)

	v.mu.Lock()
	defer v.mu.Unlock()

	state, ok := v.ports[portID]
	if !ok {
		if v.cfg.MaxPorts > 0 && len(v.ports) >= v.cfg.MaxPorts {
			return PortInfo{}, ErrPortBudget
		}
		state = &portState{info: PortInfo{PortID: portID, Generation: 1}}
		v.ports[portID] = state
	} else {
		state.info.Generation++
		v.reconfigurations++
	}
	state.info.NativeVLAN = nativeVLAN
	state.info.AllowedTags = allowed
	return clonePortInfo(state.info), nil
}

// Port returns one configured port.
func (v *VlanPortAdmission) Port(portID string) (PortInfo, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	state, ok := v.ports[portID]
	if !ok {
		return PortInfo{}, false
	}
	return clonePortInfo(state.info), true
}

// Ports returns every configured port ordered by port identifier.
func (v *VlanPortAdmission) Ports() []PortInfo {
	v.mu.Lock()
	defer v.mu.Unlock()
	ports := make([]PortInfo, 0, len(v.ports))
	for _, state := range v.ports {
		ports = append(ports, clonePortInfo(state.info))
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].PortID < ports[j].PortID })
	return ports
}

// Admit decides whether one ingress frame may enter its VLAN. The whole
// judgment runs under one lock, so each frame is evaluated against a single
// configuration generation and counter updates cannot be lost.
func (v *VlanPortAdmission) Admit(frame Frame) (Verdict, error) {
	if strings.TrimSpace(frame.PortID) == "" {
		return Verdict{}, ErrInvalidFrame
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	state, ok := v.ports[frame.PortID]
	if !ok {
		return Verdict{}, ErrPortUnknown
	}
	info := &state.info
	verdict := Verdict{PortID: frame.PortID, Generation: info.Generation}

	switch {
	case len(frame.Tags) >= 2:
		verdict.Tagged = true
		verdict.Reason = reasonStackedTags
		info.Dropped++
		info.StackedDropped++
	case len(frame.Tags) == 0:
		verdict.Admitted = true
		verdict.VLAN = info.NativeVLAN
		info.Admitted++
	default:
		tag := frame.Tags[0]
		verdict.Tagged = true
		switch {
		case tag == info.NativeVLAN:
			verdict.Reason = reasonNativeTagged
			info.Dropped++
		case tagAllowed(info.AllowedTags, tag):
			verdict.Admitted = true
			verdict.VLAN = tag
			info.Admitted++
		default:
			verdict.Reason = reasonTagNotAllowed
			info.Dropped++
		}
	}
	return verdict, nil
}

// RemovePort removes one configured port and its counters.
func (v *VlanPortAdmission) RemovePort(portID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.ports[portID]; !ok {
		return ErrPortNotFound
	}
	delete(v.ports, portID)
	return nil
}

// Generation returns the current configuration generation of one port.
func (v *VlanPortAdmission) Generation(portID string) (int, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	state, ok := v.ports[portID]
	if !ok {
		return 0, false
	}
	return state.info.Generation, true
}

// ResetCounters zeroes the admission counters of one port without changing
// its configuration generation.
func (v *VlanPortAdmission) ResetCounters(portID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	state, ok := v.ports[portID]
	if !ok {
		return ErrPortNotFound
	}
	state.info.Admitted = 0
	state.info.Dropped = 0
	state.info.StackedDropped = 0
	return nil
}

// Stats reports aggregate admission counters.
func (v *VlanPortAdmission) Stats() AdmissionStats {
	v.mu.Lock()
	defer v.mu.Unlock()
	stats := AdmissionStats{
		Ports:            len(v.ports),
		Reconfigurations: v.reconfigurations,
	}
	for _, state := range v.ports {
		stats.Admitted += state.info.Admitted
		stats.Dropped += state.info.Dropped
		stats.StackedDropped += state.info.StackedDropped
	}
	return stats
}

// snapshotData is the on-wire format of Snapshot/Restore.
type snapshotData struct {
	Config           AdmissionConfig `json:"config"`
	Reconfigurations int             `json:"reconfigurations"`
	Ports            []snapshotPort  `json:"ports"`
}

type snapshotPort struct {
	PortID         string `json:"port_id"`
	NativeVLAN     int    `json:"native_vlan"`
	AllowedTags    []int  `json:"allowed_tags"`
	Generation     int    `json:"generation"`
	Admitted       uint64 `json:"admitted"`
	Dropped        uint64 `json:"dropped"`
	StackedDropped uint64 `json:"stacked_dropped"`
}

// Snapshot exports port configurations, generations and counters.
func (v *VlanPortAdmission) Snapshot() ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	snap := snapshotData{
		Config:           v.cfg,
		Reconfigurations: v.reconfigurations,
		Ports:            make([]snapshotPort, 0, len(v.ports)),
	}
	for portID, state := range v.ports {
		info := state.info
		snap.Ports = append(snap.Ports, snapshotPort{
			PortID:         portID,
			NativeVLAN:     info.NativeVLAN,
			AllowedTags:    append([]int(nil), info.AllowedTags...),
			Generation:     info.Generation,
			Admitted:       info.Admitted,
			Dropped:        info.Dropped,
			StackedDropped: info.StackedDropped,
		})
	}
	sort.Slice(snap.Ports, func(i, j int) bool { return snap.Ports[i].PortID < snap.Ports[j].PortID })
	return json.Marshal(snap)
}

// Restore replaces the whole admission state from a snapshot. The new state
// is fully built and validated before it is installed, so a malformed
// snapshot leaves the existing configuration untouched.
func (v *VlanPortAdmission) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}

	ports := make(map[string]*portState, len(snap.Ports))
	for _, sp := range snap.Ports {
		if strings.TrimSpace(sp.PortID) == "" || !validVLANID(sp.NativeVLAN) || sp.Generation < 1 {
			return ErrBadSnapshot
		}
		for _, tag := range sp.AllowedTags {
			if !validVLANID(tag) {
				return ErrBadSnapshot
			}
		}
		if _, dup := ports[sp.PortID]; dup {
			return ErrBadSnapshot
		}
		ports[sp.PortID] = &portState{info: PortInfo{
			PortID:         sp.PortID,
			NativeVLAN:     sp.NativeVLAN,
			AllowedTags:    normalizeTags(sp.AllowedTags),
			Generation:     sp.Generation,
			Admitted:       sp.Admitted,
			Dropped:        sp.Dropped,
			StackedDropped: sp.StackedDropped,
		}}
	}
	if snap.Config.MaxPorts > 0 && len(ports) > snap.Config.MaxPorts {
		return ErrBadSnapshot
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	v.cfg = snap.Config
	v.reconfigurations = snap.Reconfigurations
	v.ports = ports
	return nil
}

func validVLANID(id int) bool {
	return id >= minVLANID && id <= maxVLANID
}

func normalizeTags(tags []int) []int {
	seen := make(map[int]struct{}, len(tags))
	unique := make([]int, 0, len(tags))
	for _, tag := range tags {
		if _, dup := seen[tag]; dup {
			continue
		}
		seen[tag] = struct{}{}
		unique = append(unique, tag)
	}
	sort.Ints(unique)
	return unique
}

func tagAllowed(sorted []int, tag int) bool {
	idx := sort.SearchInts(sorted, tag)
	return idx < len(sorted) && sorted[idx] == tag
}

func clonePortInfo(info PortInfo) PortInfo {
	info.AllowedTags = append([]int(nil), info.AllowedTags...)
	return info
}
