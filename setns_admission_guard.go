package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Errors reported while admitting namespace handles and switching views.
var (
	ErrInvalidRequest        = errors.New("invalid request")
	ErrNamespaceExists       = errors.New("namespace already exists")
	ErrNamespaceUnknown      = errors.New("namespace unknown")
	ErrNamespaceDestroyed    = errors.New("namespace destroyed")
	ErrNamespaceNotDestroyed = errors.New("namespace not destroyed")
	ErrNamespaceBusy         = errors.New("namespace still in use")
	ErrOwnerRequired         = errors.New("owner user namespace required")
	ErrOwnerUnknown          = errors.New("owner user namespace unknown")
	ErrDepthBudget           = errors.New("owner chain depth budget exhausted")
	ErrHandleUnknown         = errors.New("handle unknown")
	ErrHandleStale           = errors.New("handle stale")
	ErrHandleBudget          = errors.New("handle budget exhausted")
	ErrRefBudget             = errors.New("namespace reference budget exhausted")
	ErrKindMismatch          = errors.New("declared kind does not match handle kind")
	ErrStaleGeneration       = errors.New("handle generation is stale")
	ErrOwnerBranch           = errors.New("target outside the granted owner branch")
	ErrNoGrant               = errors.New("caller holds no management grant")
	ErrMultiThreaded         = errors.New("process has more than one thread")
	ErrBadSnapshot           = errors.New("malformed setns snapshot")
)

const (
	rootNamespaceID = "root"

	snapshotFormat  = "gsb/batch65-go-safety-sys-12/setns-admission-guard"
	snapshotVersion = 1
)

// Namespace kinds accepted by CreateNamespace.
const (
	KindUser  = "user"
	KindMount = "mount"
	KindNet   = "net"
	KindPID   = "pid"
	KindIPC   = "ipc"
	KindUTS   = "uts"
)

// Namespace and handle states reported by Namespace and Handle.
const (
	StateActive = "active"
	StateDying  = "dying"
	StateValid  = "valid"
	StateJoined = "joined"
	StateStale  = "stale"
)

// SetnsConfig bounds the owner chain, the references held by one namespace and
// the number of live handles. A non-positive value means no bound.
type SetnsConfig struct {
	MaxOwnerDepth       int
	MaxRefsPerNamespace int
	MaxHandles          int
}

// NamespaceInfo describes one namespace and its owner chain position.
type NamespaceInfo struct {
	ID         string
	Kind       string
	Owner      string
	Generation int
	Refs       int
	State      string
}

// NamespaceHandle is one issued handle for one namespace generation.
type NamespaceHandle struct {
	ID         string
	Namespace  string
	Kind       string
	Generation int
	State      string
}

// ViewState is the namespace view held by the joining thread.
type ViewState struct {
	Namespace  string
	Kind       string
	Generation int
	Valid      bool
}

// AdmissionResult records the outcome of a join attempt. First reports whether
// this call performed the switch or replayed an earlier accepted result.
type AdmissionResult struct {
	Handle     string
	Namespace  string
	Kind       string
	Generation int
	Accepted   bool
	First      bool
	Reason     string
	View       ViewState
}

// SetnsStats reports guard occupancy and admission counters.
type SetnsStats struct {
	Namespaces int
	Handles    int
	Joins      int
	Refusals   int
	Switches   int
	Managers   int
}

type namespaceRecord struct {
	ID         string
	Kind       string
	Owner      string
	Generation int
	Refs       int
	State      string
}

func (n *namespaceRecord) info() NamespaceInfo {
	return NamespaceInfo{
		ID:         n.ID,
		Kind:       n.Kind,
		Owner:      n.Owner,
		Generation: n.Generation,
		Refs:       n.Refs,
		State:      n.State,
	}
}

type handleRecord struct {
	ID          string
	Namespace   string
	Kind        string
	Generation  int
	State       string
	Joined      bool
	HasFirst    bool
	FirstResult AdmissionResult
}

func (h *handleRecord) public() NamespaceHandle {
	return NamespaceHandle{
		ID:         h.ID,
		Namespace:  h.Namespace,
		Kind:       h.Kind,
		Generation: h.Generation,
		State:      h.State,
	}
}

type snapshotNamespace struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Owner      string `json:"owner"`
	Generation int    `json:"generation"`
	Refs       int    `json:"refs"`
	State      string `json:"state"`
}

type snapshotHandle struct {
	ID          string          `json:"id"`
	Namespace   string          `json:"namespace"`
	Kind        string          `json:"kind"`
	Generation  int             `json:"generation"`
	State       string          `json:"state"`
	Joined      bool            `json:"joined"`
	HasFirst    bool            `json:"has_first"`
	FirstResult AdmissionResult `json:"first_result"`
}

type snapshotCounts struct {
	Joins    int `json:"joins"`
	Refusals int `json:"refusals"`
	Switches int `json:"switches"`
}

type snapshotPayload struct {
	Format        string              `json:"format"`
	Version       int                 `json:"version"`
	Config        SetnsConfig         `json:"config"`
	Caller        string              `json:"caller"`
	ThreadCount   int                 `json:"thread_count"`
	NextHandleSeq int                 `json:"next_handle_seq"`
	View          ViewState           `json:"view"`
	Counts        snapshotCounts      `json:"counts"`
	Namespaces    []snapshotNamespace `json:"namespaces"`
	Handles       []snapshotHandle    `json:"handles"`
	Grants        map[string][]string `json:"grants"`
}

// SetnsAdmissionGuard owns namespaces, handles, management grants and the
// current thread view.
type SetnsAdmissionGuard struct {
	cfg SetnsConfig
	mu  sync.Mutex

	caller        string
	threadCount   int
	nextHandleSeq int

	namespaces map[string]*namespaceRecord
	handles    map[string]*handleRecord
	grants     map[string]map[string]struct{}
	view       ViewState

	joins    int
	refusals int
	switches int
}

var acceptedKinds = map[string]struct{}{
	KindUser:  {},
	KindMount: {},
	KindNet:   {},
	KindPID:   {},
	KindIPC:   {},
	KindUTS:   {},
}

func validNamespaceID(id string) bool {
	return strings.TrimSpace(id) != ""
}

func validKind(kind string) bool {
	_, ok := acceptedKinds[kind]
	return ok
}

// NewSetnsAdmissionGuard builds a guard that starts with the initial user
// namespace root and the caller view bound to root generation 1.
func NewSetnsAdmissionGuard(cfg SetnsConfig) *SetnsAdmissionGuard {
	g := &SetnsAdmissionGuard{
		cfg:         cfg,
		threadCount: 1,
		namespaces:  make(map[string]*namespaceRecord),
		handles:     make(map[string]*handleRecord),
		grants:      make(map[string]map[string]struct{}),
		view: ViewState{
			Namespace:  rootNamespaceID,
			Kind:       KindUser,
			Generation: 1,
			Valid:      true,
		},
	}
	g.namespaces[rootNamespaceID] = &namespaceRecord{
		ID:         rootNamespaceID,
		Kind:       KindUser,
		Owner:      "",
		Generation: 1,
		State:      StateActive,
	}
	return g
}

// Config returns the bounds the guard was built with.
func (g *SetnsAdmissionGuard) Config() SetnsConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

func (g *SetnsAdmissionGuard) liveHandleCountLocked() int {
	count := 0
	for _, handle := range g.handles {
		if handle.State == StateValid || handle.State == StateJoined {
			count++
		}
	}
	return count
}

func (g *SetnsAdmissionGuard) managerCountLocked() int {
	count := 0
	for _, callers := range g.grants {
		count += len(callers)
	}
	return count
}

// userChainDepthLocked counts user namespaces from the given user namespace
// through root. Root itself is depth one.
func (g *SetnsAdmissionGuard) userChainDepthLocked(id string) int {
	depth := 0
	current := id
	visited := make(map[string]struct{})
	for current != "" {
		if _, seen := visited[current]; seen {
			break
		}
		visited[current] = struct{}{}

		namespace, ok := g.namespaces[current]
		if !ok || namespace.Kind != KindUser {
			break
		}
		depth++
		if current == rootNamespaceID {
			break
		}
		current = namespace.Owner
	}
	return depth
}

// CreateNamespace registers one namespace under an existing user namespace.
func (g *SetnsAdmissionGuard) CreateNamespace(nsID, kind, owner string) (NamespaceInfo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validNamespaceID(nsID) || !validKind(kind) {
		return NamespaceInfo{}, ErrInvalidRequest
	}
	if _, exists := g.namespaces[nsID]; exists {
		return NamespaceInfo{}, ErrNamespaceExists
	}
	if owner == "" {
		return NamespaceInfo{}, ErrOwnerRequired
	}

	ownerNamespace, ok := g.namespaces[owner]
	if !ok || ownerNamespace.Kind != KindUser || ownerNamespace.State != StateActive {
		return NamespaceInfo{}, ErrOwnerUnknown
	}

	ownerDepth := g.userChainDepthLocked(owner)
	if kind == KindUser {
		candidateDepth := ownerDepth + 1
		if g.cfg.MaxOwnerDepth > 0 && candidateDepth > g.cfg.MaxOwnerDepth {
			return NamespaceInfo{}, ErrDepthBudget
		}
	} else if g.cfg.MaxOwnerDepth > 0 && ownerDepth > g.cfg.MaxOwnerDepth {
		return NamespaceInfo{}, ErrDepthBudget
	}

	namespace := &namespaceRecord{
		ID:         nsID,
		Kind:       kind,
		Owner:      owner,
		Generation: 1,
		State:      StateActive,
	}
	g.namespaces[nsID] = namespace
	return namespace.info(), nil
}

// Namespace returns a copy of one namespace record.
func (g *SetnsAdmissionGuard) Namespace(nsID string) (NamespaceInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[nsID]
	if !ok {
		return NamespaceInfo{}, false
	}
	return namespace.info(), true
}

// OpenHandle issues a handle bound to the current generation of a namespace.
func (g *SetnsAdmissionGuard) OpenHandle(nsID string) (NamespaceHandle, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[nsID]
	if !ok {
		return NamespaceHandle{}, ErrNamespaceUnknown
	}
	if namespace.State != StateActive {
		return NamespaceHandle{}, ErrNamespaceDestroyed
	}
	if g.cfg.MaxHandles > 0 && g.liveHandleCountLocked() >= g.cfg.MaxHandles {
		return NamespaceHandle{}, ErrHandleBudget
	}

	g.nextHandleSeq++
	handle := &handleRecord{
		ID:         fmt.Sprintf("handle-%d", g.nextHandleSeq),
		Namespace:  namespace.ID,
		Kind:       namespace.Kind,
		Generation: namespace.Generation,
		State:      StateValid,
	}
	g.handles[handle.ID] = handle
	return handle.public(), nil
}

// Handle returns a copy of one handle record.
func (g *SetnsAdmissionGuard) Handle(handleID string) (NamespaceHandle, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	handle, ok := g.handles[handleID]
	if !ok {
		return NamespaceHandle{}, false
	}
	return handle.public(), true
}

// SetCaller sets the identity used for subsequent join decisions.
func (g *SetnsAdmissionGuard) SetCaller(callerID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.caller = callerID
}

// AddManager grants one caller management ability over one user namespace.
func (g *SetnsAdmissionGuard) AddManager(userNSID, callerID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validNamespaceID(userNSID) || callerID == "" {
		return ErrInvalidRequest
	}
	userNamespace, ok := g.namespaces[userNSID]
	if !ok {
		return ErrNamespaceUnknown
	}
	if userNamespace.Kind != KindUser || userNamespace.State != StateActive {
		return ErrOwnerUnknown
	}

	callers, ok := g.grants[userNSID]
	if !ok {
		callers = make(map[string]struct{})
		g.grants[userNSID] = callers
	}
	callers[callerID] = struct{}{}
	return nil
}

// SetThreads records the thread count of the joining process.
func (g *SetnsAdmissionGuard) SetThreads(n int) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if n < 1 {
		return ErrInvalidRequest
	}
	g.threadCount = n
	return nil
}

func (g *SetnsAdmissionGuard) rejectJoinLocked(handleID string, handle *handleRecord, cause error) (AdmissionResult, error) {
	g.refusals++
	result := AdmissionResult{
		Handle:   handleID,
		Accepted: false,
		First:    false,
		Reason:   cause.Error(),
		View:     g.view,
	}
	if handle != nil {
		result.Namespace = handle.Namespace
		result.Kind = handle.Kind
		result.Generation = handle.Generation
	}
	return result, cause
}

// ancestorOrSelfLocked reports whether ancestorID is the authorization point
// itself or an ancestor user namespace of descendantID.
func (g *SetnsAdmissionGuard) ancestorOrSelfLocked(descendantID, ancestorID string) bool {
	current := descendantID
	visited := make(map[string]struct{})
	for current != "" {
		if current == ancestorID {
			return true
		}
		if _, seen := visited[current]; seen {
			return false
		}
		visited[current] = struct{}{}

		namespace, ok := g.namespaces[current]
		if !ok {
			return false
		}
		if current == rootNamespaceID {
			return false
		}
		current = namespace.Owner
	}
	return false
}

func (g *SetnsAdmissionGuard) authorizeLocked(caller string, target *namespaceRecord) error {
	authorizationPoint := target.ID
	if target.Kind != KindUser {
		authorizationPoint = target.Owner
		owner, ok := g.namespaces[authorizationPoint]
		if !ok || owner.Kind != KindUser || owner.State != StateActive {
			return ErrOwnerUnknown
		}
	}

	hasGrant := false
	for grantedNamespace, callers := range g.grants {
		if _, granted := callers[caller]; !granted {
			continue
		}
		hasGrant = true
		if g.ancestorOrSelfLocked(authorizationPoint, grantedNamespace) {
			return nil
		}
	}
	if !hasGrant {
		return ErrNoGrant
	}
	return ErrOwnerBranch
}

// Join admits one handle and, when accepted for the first time, replaces the
// whole thread view. Every decision and state mutation is serialized by g.mu.
func (g *SetnsAdmissionGuard) Join(handleID, claimKind string) (AdmissionResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	handle, handleKnown := g.handles[handleID]
	if handleKnown && handle.State == StateStale {
		return g.rejectJoinLocked(handleID, handle, ErrHandleStale)
	}
	if handleKnown && handle.State == StateJoined && handle.HasFirst {
		replayed := handle.FirstResult
		replayed.First = false
		return replayed, nil
	}

	if g.caller == "" {
		return g.rejectJoinLocked(handleID, nil, ErrInvalidRequest)
	}
	if !handleKnown {
		return g.rejectJoinLocked(handleID, nil, ErrHandleUnknown)
	}
	if handle.State != StateValid {
		return g.rejectJoinLocked(handleID, handle, ErrHandleStale)
	}
	if g.threadCount != 1 {
		return g.rejectJoinLocked(handleID, handle, ErrMultiThreaded)
	}
	if claimKind != handle.Kind {
		return g.rejectJoinLocked(handleID, handle, ErrKindMismatch)
	}

	target, ok := g.namespaces[handle.Namespace]
	if !ok || target.State != StateActive {
		return g.rejectJoinLocked(handleID, handle, ErrHandleStale)
	}
	if handle.Generation != target.Generation {
		return g.rejectJoinLocked(handleID, handle, ErrStaleGeneration)
	}
	if err := g.authorizeLocked(g.caller, target); err != nil {
		return g.rejectJoinLocked(handleID, handle, err)
	}
	if g.cfg.MaxRefsPerNamespace > 0 && target.Refs >= g.cfg.MaxRefsPerNamespace {
		return g.rejectJoinLocked(handleID, handle, ErrRefBudget)
	}

	view := ViewState{
		Namespace:  target.ID,
		Kind:       target.Kind,
		Generation: target.Generation,
		Valid:      true,
	}
	first := AdmissionResult{
		Handle:     handle.ID,
		Namespace:  target.ID,
		Kind:       target.Kind,
		Generation: target.Generation,
		Accepted:   true,
		First:      true,
		Reason:     "",
		View:       view,
	}

	target.Refs++
	handle.State = StateJoined
	handle.Joined = true
	handle.HasFirst = true
	handle.FirstResult = first
	g.view = view
	g.joins++
	g.switches++

	return first, nil
}

// Release closes one handle and drops its namespace reference when the handle
// had been joined.
func (g *SetnsAdmissionGuard) Release(handleID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	handle, ok := g.handles[handleID]
	if !ok {
		return ErrHandleUnknown
	}
	if handle.State == StateStale {
		return ErrHandleStale
	}

	if handle.State == StateJoined {
		if namespace, ok := g.namespaces[handle.Namespace]; ok && namespace.Refs > 0 {
			namespace.Refs--
		}
	}
	handle.State = StateStale
	handle.Joined = false
	return nil
}

// DestroyNamespace retires one idle namespace and invalidates its handles.
func (g *SetnsAdmissionGuard) DestroyNamespace(nsID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if nsID == rootNamespaceID {
		return ErrInvalidRequest
	}
	namespace, ok := g.namespaces[nsID]
	if !ok {
		return ErrNamespaceUnknown
	}
	if namespace.State != StateActive {
		return ErrNamespaceBusy
	}
	if namespace.Refs != 0 {
		return ErrNamespaceBusy
	}
	for _, child := range g.namespaces {
		if child.Owner == nsID && child.State == StateActive {
			return ErrNamespaceBusy
		}
	}

	namespace.State = StateDying
	namespace.Generation++
	for _, handle := range g.handles {
		if handle.Namespace == nsID && handle.State != StateStale {
			handle.State = StateStale
			handle.Joined = false
		}
	}
	return nil
}

// Collect removes one destroyed namespace from the guard.
func (g *SetnsAdmissionGuard) Collect(nsID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[nsID]
	if !ok {
		return ErrNamespaceUnknown
	}
	if namespace.State != StateDying {
		return ErrNamespaceNotDestroyed
	}
	delete(g.namespaces, nsID)
	return nil
}

// View returns the current thread view.
func (g *SetnsAdmissionGuard) View() ViewState {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.view
}

// Stats reports namespaces, live handles, joins, refusals, switches and grants.
func (g *SetnsAdmissionGuard) Stats() SetnsStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	return SetnsStats{
		Namespaces: len(g.namespaces),
		Handles:    g.liveHandleCountLocked(),
		Joins:      g.joins,
		Refusals:   g.refusals,
		Switches:   g.switches,
		Managers:   g.managerCountLocked(),
	}
}

// Snapshot exports namespaces, handles, grants, view and counters.
func (g *SetnsAdmissionGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	payload := snapshotPayload{
		Format:        snapshotFormat,
		Version:       snapshotVersion,
		Config:        g.cfg,
		Caller:        g.caller,
		ThreadCount:   g.threadCount,
		NextHandleSeq: g.nextHandleSeq,
		View:          g.view,
		Counts: snapshotCounts{
			Joins:    g.joins,
			Refusals: g.refusals,
			Switches: g.switches,
		},
		Namespaces: make([]snapshotNamespace, 0, len(g.namespaces)),
		Handles:    make([]snapshotHandle, 0, len(g.handles)),
		Grants:     make(map[string][]string, len(g.grants)),
	}

	for _, namespace := range g.namespaces {
		payload.Namespaces = append(payload.Namespaces, snapshotNamespace{
			ID:         namespace.ID,
			Kind:       namespace.Kind,
			Owner:      namespace.Owner,
			Generation: namespace.Generation,
			Refs:       namespace.Refs,
			State:      namespace.State,
		})
	}
	sort.Slice(payload.Namespaces, func(i, j int) bool {
		return payload.Namespaces[i].ID < payload.Namespaces[j].ID
	})

	for _, handle := range g.handles {
		payload.Handles = append(payload.Handles, snapshotHandle{
			ID:          handle.ID,
			Namespace:   handle.Namespace,
			Kind:        handle.Kind,
			Generation:  handle.Generation,
			State:       handle.State,
			Joined:      handle.Joined,
			HasFirst:    handle.HasFirst,
			FirstResult: handle.FirstResult,
		})
	}
	sort.Slice(payload.Handles, func(i, j int) bool {
		return payload.Handles[i].ID < payload.Handles[j].ID
	})

	for namespaceID, callers := range g.grants {
		callerIDs := make([]string, 0, len(callers))
		for callerID := range callers {
			callerIDs = append(callerIDs, callerID)
		}
		sort.Strings(callerIDs)
		payload.Grants[namespaceID] = callerIDs
	}

	return json.MarshalIndent(payload, "", "  ")
}

func validSnapshotNamespaceState(state string) bool {
	return state == StateActive || state == StateDying
}

func validSnapshotHandleState(state string) bool {
	return state == StateValid || state == StateJoined || state == StateStale
}

// Restore replaces the whole guard state from a snapshot. The payload is fully
// decoded and validated before the live state is replaced.
func (g *SetnsAdmissionGuard) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("%w: empty payload", ErrBadSnapshot)
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return fmt.Errorf("%w: unrecognized format or version", ErrBadSnapshot)
	}
	if payload.ThreadCount < 1 || payload.Counts.Joins < 0 || payload.Counts.Refusals < 0 || payload.Counts.Switches < 0 {
		return fmt.Errorf("%w: invalid counters or thread count", ErrBadSnapshot)
	}
	if !payload.View.Valid || payload.View.Namespace == "" || !validKind(payload.View.Kind) || payload.View.Generation < 1 {
		return fmt.Errorf("%w: invalid view", ErrBadSnapshot)
	}

	namespaces := make(map[string]*namespaceRecord, len(payload.Namespaces))
	for _, item := range payload.Namespaces {
		if item.ID == "" || !validKind(item.Kind) || item.Generation < 1 || !validSnapshotNamespaceState(item.State) {
			return fmt.Errorf("%w: invalid namespace %q", ErrBadSnapshot, item.ID)
		}
		if _, duplicate := namespaces[item.ID]; duplicate {
			return fmt.Errorf("%w: duplicate namespace %q", ErrBadSnapshot, item.ID)
		}
		namespaces[item.ID] = &namespaceRecord{
			ID:         item.ID,
			Kind:       item.Kind,
			Owner:      item.Owner,
			Generation: item.Generation,
			Refs:       item.Refs,
			State:      item.State,
		}
	}
	if _, ok := namespaces[rootNamespaceID]; !ok {
		return fmt.Errorf("%w: missing root namespace", ErrBadSnapshot)
	}

	handles := make(map[string]*handleRecord, len(payload.Handles))
	for _, item := range payload.Handles {
		if item.ID == "" || item.Namespace == "" || !validKind(item.Kind) || item.Generation < 1 || !validSnapshotHandleState(item.State) {
			return fmt.Errorf("%w: invalid handle %q", ErrBadSnapshot, item.ID)
		}
		if _, duplicate := handles[item.ID]; duplicate {
			return fmt.Errorf("%w: duplicate handle %q", ErrBadSnapshot, item.ID)
		}
		handles[item.ID] = &handleRecord{
			ID:          item.ID,
			Namespace:   item.Namespace,
			Kind:        item.Kind,
			Generation:  item.Generation,
			State:       item.State,
			Joined:      item.Joined,
			HasFirst:    item.HasFirst,
			FirstResult: item.FirstResult,
		}
	}

	grants := make(map[string]map[string]struct{}, len(payload.Grants))
	for namespaceID, callerIDs := range payload.Grants {
		if namespaceID == "" {
			return fmt.Errorf("%w: empty grant namespace", ErrBadSnapshot)
		}
		callers := make(map[string]struct{}, len(callerIDs))
		for _, callerID := range callerIDs {
			if callerID == "" {
				return fmt.Errorf("%w: empty grant caller", ErrBadSnapshot)
			}
			callers[callerID] = struct{}{}
		}
		grants[namespaceID] = callers
	}

	g.mu.Lock()
	g.cfg = payload.Config
	g.caller = payload.Caller
	g.threadCount = payload.ThreadCount
	g.nextHandleSeq = payload.NextHandleSeq
	g.namespaces = namespaces
	g.handles = handles
	g.grants = grants
	g.view = payload.View
	g.joins = payload.Counts.Joins
	g.refusals = payload.Counts.Refusals
	g.switches = payload.Counts.Switches
	g.mu.Unlock()

	return nil
}
