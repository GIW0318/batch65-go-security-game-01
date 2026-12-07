package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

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
	return &TenantKeyNamespace{
		cfg:     cfg,
		nextGen: 1,
		tenants: make(map[string]*tenantNamespace),
	}
}

// Config returns the bounds the namespace was built with.
func (n *TenantKeyNamespace) Config() NamespaceConfig {
	return n.cfg
}

func blank(s string) bool {
	return strings.TrimSpace(s) == ""
}

func (n *TenantKeyNamespace) liveTenant(tenantID string) (*tenantNamespace, error) {
	if blank(tenantID) {
		return nil, ErrInvalidRequest
	}
	t, ok := n.tenants[tenantID]
	if !ok || t.destroyed {
		return nil, ErrTenantNotFound
	}
	return t, nil
}

func (t *tenantNamespace) view() TenantView {
	return TenantView{
		TenantID:   t.id,
		Generation: t.generation,
		Handles:    len(t.handles),
		Destroyed:  t.destroyed,
	}
}

// RegisterTenant creates a namespace and returns its generation. A destroyed
// tenant identifier may be registered again with a fresh generation.
func (n *TenantKeyNamespace) RegisterTenant(tenantID string) (TenantView, error) {
	if blank(tenantID) {
		return TenantView{}, ErrInvalidRequest
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if t, ok := n.tenants[tenantID]; ok && !t.destroyed {
		return TenantView{}, ErrTenantExists
	}
	t := &tenantNamespace{
		id:         tenantID,
		generation: n.nextGen,
		nextRev:    1,
		handles:    make(map[string]*handleEntry),
	}
	n.nextGen++
	n.tenants[tenantID] = t
	return t.view(), nil
}

// DestroyTenant retires a tenant namespace and keeps its generation tombstone.
func (n *TenantKeyNamespace) DestroyTenant(tenantID string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	t, err := n.liveTenant(tenantID)
	if err != nil {
		return err
	}
	t.destroyed = true
	t.handles = make(map[string]*handleEntry)
	n.tombstones++
	return nil
}

// RotateTenant advances the tenant generation and clears every handle.
func (n *TenantKeyNamespace) RotateTenant(tenantID string) (int64, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	t, err := n.liveTenant(tenantID)
	if err != nil {
		return 0, err
	}
	t.generation = n.nextGen
	n.nextGen++
	t.handles = make(map[string]*handleEntry)
	return t.generation, nil
}

// AssignHandle binds a handle string inside one tenant namespace.
func (n *TenantKeyNamespace) AssignHandle(tenantID, handle, keyID string) (HandleRef, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	t, err := n.liveTenant(tenantID)
	if err != nil {
		return HandleRef{}, err
	}
	if blank(handle) || blank(keyID) {
		return HandleRef{}, ErrInvalidRequest
	}
	if _, ok := t.handles[handle]; ok {
		return HandleRef{}, ErrHandleExists
	}
	if n.cfg.MaxHandlesPerTenant > 0 && len(t.handles) >= n.cfg.MaxHandlesPerTenant {
		return HandleRef{}, ErrHandleBudget
	}
	revision := t.nextRev
	t.nextRev++
	t.handles[handle] = &handleEntry{keyID: keyID, revision: revision}
	return HandleRef{
		TenantID:         t.id,
		TenantGeneration: t.generation,
		Handle:           handle,
		Revision:         revision,
	}, nil
}

// RemoveHandle drops one handle from a live tenant namespace.
func (n *TenantKeyNamespace) RemoveHandle(tenantID, handle string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	t, err := n.liveTenant(tenantID)
	if err != nil {
		return err
	}
	if _, ok := t.handles[handle]; !ok {
		return ErrHandleNotFound
	}
	delete(t.handles, handle)
	return nil
}

// ResolveHandle resolves a handle reference inside the caller's tenant context.
func (n *TenantKeyNamespace) ResolveHandle(contextTenantID string, ref HandleRef) (KeyRef, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	t, err := n.liveTenant(contextTenantID)
	if err != nil {
		return KeyRef{}, err
	}
	entry, ok := t.handles[ref.Handle]
	if !ok ||
		ref.TenantID != contextTenantID ||
		ref.TenantGeneration != t.generation ||
		entry.revision != ref.Revision {
		n.misses++
		return KeyRef{}, ErrHandleNotFound
	}
	n.resolutions++
	return KeyRef{
		TenantID:         t.id,
		TenantGeneration: t.generation,
		Handle:           ref.Handle,
		Revision:         entry.revision,
		KeyID:            entry.keyID,
	}, nil
}

// InspectTenant reports one namespace including destroyed tombstones.
func (n *TenantKeyNamespace) InspectTenant(tenantID string) (TenantView, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	t, ok := n.tenants[tenantID]
	if !ok {
		return TenantView{}, false
	}
	return t.view(), true
}

// Stats reports namespace occupancy and resolution counters.
func (n *TenantKeyNamespace) Stats() NamespaceStats {
	n.mu.Lock()
	defer n.mu.Unlock()
	stats := NamespaceStats{
		Destroyed:   n.tombstones,
		Resolutions: n.resolutions,
		Misses:      n.misses,
	}
	for _, t := range n.tenants {
		if t.destroyed {
			continue
		}
		stats.Tenants++
		stats.Handles += len(t.handles)
	}
	return stats
}

const snapshotVersion = 1

type snapshotHandle struct {
	KeyID    string `json:"keyID"`
	Revision int64  `json:"revision"`
}

type snapshotTenant struct {
	ID         string                    `json:"id"`
	Generation int64                     `json:"generation"`
	NextRev    int64                     `json:"nextRev"`
	Destroyed  bool                      `json:"destroyed"`
	Handles    map[string]snapshotHandle `json:"handles"`
}

type snapshot struct {
	Version     int              `json:"version"`
	Config      NamespaceConfig  `json:"config"`
	NextGen     int64            `json:"nextGen"`
	Tenants     []snapshotTenant `json:"tenants"`
	Tombstones  int              `json:"tombstones"`
	Resolutions int              `json:"resolutions"`
	Misses      int              `json:"misses"`
}

// Snapshot exports tenants, handles, generations and counters.
func (n *TenantKeyNamespace) Snapshot() ([]byte, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	snap := snapshot{
		Version:     snapshotVersion,
		Config:      n.cfg,
		NextGen:     n.nextGen,
		Tombstones:  n.tombstones,
		Resolutions: n.resolutions,
		Misses:      n.misses,
	}
	for _, t := range n.tenants {
		st := snapshotTenant{
			ID:         t.id,
			Generation: t.generation,
			NextRev:    t.nextRev,
			Destroyed:  t.destroyed,
			Handles:    make(map[string]snapshotHandle, len(t.handles)),
		}
		for handle, entry := range t.handles {
			st.Handles[handle] = snapshotHandle{KeyID: entry.keyID, Revision: entry.revision}
		}
		snap.Tenants = append(snap.Tenants, st)
	}
	return json.Marshal(snap)
}

// Restore replaces the whole namespace state from a snapshot.
func (n *TenantKeyNamespace) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion || snap.NextGen < 1 {
		return ErrBadSnapshot
	}
	tenants := make(map[string]*tenantNamespace, len(snap.Tenants))
	for _, st := range snap.Tenants {
		if blank(st.ID) || st.Generation < 1 || st.NextRev < 1 {
			return ErrBadSnapshot
		}
		if _, dup := tenants[st.ID]; dup {
			return ErrBadSnapshot
		}
		t := &tenantNamespace{
			id:         st.ID,
			generation: st.Generation,
			nextRev:    st.NextRev,
			destroyed:  st.Destroyed,
			handles:    make(map[string]*handleEntry, len(st.Handles)),
		}
		for handle, sh := range st.Handles {
			if blank(handle) || blank(sh.KeyID) || sh.Revision < 1 {
				return ErrBadSnapshot
			}
			t.handles[handle] = &handleEntry{keyID: sh.KeyID, revision: sh.Revision}
		}
		tenants[st.ID] = t
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.cfg = snap.Config
	n.nextGen = snap.NextGen
	n.tenants = tenants
	n.tombstones = snap.Tombstones
	n.resolutions = snap.Resolutions
	n.misses = snap.Misses
	return nil
}
