package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while configuring access ports and admitting frames.
var (
	ErrInvalidConfig = errors.New("invalid port configuration")
	ErrPortBudget    = errors.New("port budget exhausted")
	ErrPortUnknown   = errors.New("port is not configured")
	ErrPortNotFound  = errors.New("port not found")
	ErrInvalidFrame  = errors.New("invalid frame")
	ErrBadSnapshot   = errors.New("malformed admission snapshot")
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

// VlanPortAdmission owns access port configuration and tag admission.
type VlanPortAdmission struct {
	cfg AdmissionConfig
	mu  sync.Mutex
}

// NewVlanPortAdmission builds an empty admission table with the given port
// bound.
func NewVlanPortAdmission(cfg AdmissionConfig) *VlanPortAdmission {
	return &VlanPortAdmission{cfg: cfg}
}

// Config returns the limits the table was built with.
func (v *VlanPortAdmission) Config() AdmissionConfig {
	return v.cfg
}

// ConfigurePort replaces the native VLAN and allowed tag set of one port and
// advances its configuration generation.
func (v *VlanPortAdmission) ConfigurePort(portID string, nativeVLAN int, allowedTags []int) (PortInfo, error) {
	return PortInfo{}, errNotImplemented
}

// Port returns one configured port.
func (v *VlanPortAdmission) Port(portID string) (PortInfo, bool) {
	return PortInfo{}, false
}

// Ports returns every configured port ordered by port identifier.
func (v *VlanPortAdmission) Ports() []PortInfo {
	return nil
}

// Admit decides whether one ingress frame may enter its VLAN.
func (v *VlanPortAdmission) Admit(frame Frame) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// RemovePort removes one configured port and its counters.
func (v *VlanPortAdmission) RemovePort(portID string) error {
	return errNotImplemented
}

// Generation returns the current configuration generation of one port.
func (v *VlanPortAdmission) Generation(portID string) (int, bool) {
	return 0, false
}

// ResetCounters zeroes the admission counters of one port without changing
// its configuration generation.
func (v *VlanPortAdmission) ResetCounters(portID string) error {
	return errNotImplemented
}

// Stats reports aggregate admission counters.
func (v *VlanPortAdmission) Stats() AdmissionStats {
	return AdmissionStats{}
}

// Snapshot exports port configurations, generations and counters.
func (v *VlanPortAdmission) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole admission state from a snapshot.
func (v *VlanPortAdmission) Restore(data []byte) error {
	return errNotImplemented
}
