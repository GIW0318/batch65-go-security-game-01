package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering tenants and resolving key handles.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrTenantExists   = errors.New("tenant already registered")
	ErrTenantNotFound = errors.New("tenant not found")
	ErrHandleExists   = errors.New("handle already assigned")
	ErrHandleNotFound = errors.New("handle not found")
	ErrHandleBudget   = errors.New("handle budget exhausted")
	ErrBadSnapshot    = errors.New("malformed namespace snapshot")
)

// NamespaceConfig carries the per-tenant handle bound. A non-positive value
// means no bound.
type NamespaceConfig struct {
	MaxHandlesPerTenant int
}

// HandleRef is one handle as handed out to a caller. The revision changes every
// time the handle string is assigned inside the tenant.
type HandleRef struct {
	TenantID         string
	TenantGeneration int64
	Handle           string
	Revision         int64
}

// KeyRef is the resolved key behind a handle reference.
type KeyRef struct {
	TenantID         string
	TenantGeneration int64
	Handle           string
	Revision         int64
	KeyID            string
}

// TenantView describes one tenant namespace.
type TenantView struct {
	TenantID   string
	Generation int64
	Handles    int
	Destroyed  bool
}

// NamespaceStats reports live tenants, tombstones, handles and resolutions.
type NamespaceStats struct {
	Tenants     int
	Destroyed   int
	Handles     int
	Resolutions int
	Misses      int
}

type handleEntry struct {
	keyID    string
	revision int64
}

type tenantNamespace struct {
	id         string
	generation int64
	nextRev    int64
	handles    map[string]*handleEntry
	destroyed  bool
}

// TenantKeyNamespace owns one key handle namespace per tenant.
type TenantKeyNamespace struct {
	cfg         NamespaceConfig
	nextGen     int64
	tenants     map[string]*tenantNamespace
	tombstones  int
	resolutions int
	misses      int
	mu          sync.Mutex
}

// NewTenantKeyNamespace builds an empty set of tenant namespaces.
func NewTenantKeyNamespace(cfg NamespaceConfig) *TenantKeyNamespace {
	return &TenantKeyNamespace{cfg: cfg}
}

// Config returns the bounds the namespace was built with.
func (n *TenantKeyNamespace) Config() NamespaceConfig {
	return n.cfg
}

// RegisterTenant creates a namespace and returns its generation. A destroyed
// tenant identifier may be registered again with a fresh generation.
func (n *TenantKeyNamespace) RegisterTenant(tenantID string) (TenantView, error) {
	return TenantView{}, errNotImplemented
}

// DestroyTenant retires a tenant namespace and keeps its generation tombstone.
func (n *TenantKeyNamespace) DestroyTenant(tenantID string) error {
	return errNotImplemented
}

// RotateTenant advances the tenant generation and clears every handle.
func (n *TenantKeyNamespace) RotateTenant(tenantID string) (int64, error) {
	return 0, errNotImplemented
}

// AssignHandle binds a handle string inside one tenant namespace.
func (n *TenantKeyNamespace) AssignHandle(tenantID, handle, keyID string) (HandleRef, error) {
	return HandleRef{}, errNotImplemented
}

// RemoveHandle drops one handle from a live tenant namespace.
func (n *TenantKeyNamespace) RemoveHandle(tenantID, handle string) error {
	return errNotImplemented
}

// ResolveHandle resolves a handle reference inside the caller's tenant context.
func (n *TenantKeyNamespace) ResolveHandle(contextTenantID string, ref HandleRef) (KeyRef, error) {
	return KeyRef{}, errNotImplemented
}

// InspectTenant reports one namespace including destroyed tombstones.
func (n *TenantKeyNamespace) InspectTenant(tenantID string) (TenantView, bool) {
	return TenantView{}, false
}

// Stats reports namespace occupancy and resolution counters.
func (n *TenantKeyNamespace) Stats() NamespaceStats {
	return NamespaceStats{}
}

// Snapshot exports tenants, handles, generations and counters.
func (n *TenantKeyNamespace) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole namespace state from a snapshot.
func (n *TenantKeyNamespace) Restore(data []byte) error {
	return errNotImplemented
}
