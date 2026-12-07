package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while granting, consuming and revoking consent credentials.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrGrantNotFound     = errors.New("consent grant not found")
	ErrGrantRevoked      = errors.New("consent grant revoked")
	ErrPurposeNotGranted = errors.New("purpose not granted")
	ErrGrantBudget       = errors.New("consent grant budget exhausted")
	ErrPurposeBudget     = errors.New("purpose budget exhausted")
	ErrLinkDepth         = errors.New("link depth budget exhausted")
	ErrUseNotFound       = errors.New("downstream use not found")
	ErrBadSnapshot       = errors.New("malformed consent snapshot")
)

// State vocabulary used by credentials and downstream uses.
const (
	grantStateActive  = "active"
	grantStateRevoked = "revoked"

	useStateActive  = "active"
	useStateInvalid = "invalid"

	snapshotKind    = "consent-grant-registry"
	snapshotVersion = 1
)

// ConsentConfig bounds the credentials and support chains one registry keeps.
// A non-positive bound means that dimension is not capped.
type ConsentConfig struct {
	MaxGrantsPerSubject int
	MaxPurposesPerGrant int
	MaxLinkDepth        int
}

// ConsentGrant is one consent credential bound to a subject, a purpose set, an
// issuer and a version.
type ConsentGrant struct {
	GrantID  string
	Subject  string
	Issuer   string
	Purposes []string
	Version  int
	State    string
	Consumed int
}

// PurposeUse is one downstream use backed by a consent credential. Depth is
// the length of the support chain above the use.
type PurposeUse struct {
	UseID   string
	GrantID string
	Purpose string
	State   string
	Depth   int
}

// ConsentStats reports the current registry occupancy.
type ConsentStats struct {
	Subjects    int
	Grants      int
	Active      int
	Revoked     int
	Uses        int
	InvalidUses int
	Revocations int
}

type consentGrantRecord struct {
	grantID  string
	subject  string
	issuer   string
	purposes []string
	version  int
	state    string
	consumed int
}

type consentUseRecord struct {
	useID   string
	grantID string
	purpose string
	state   string
	depth   int
	parents map[string]struct{}
}

type consentRevocationRecord struct {
	subject  string
	purposes []string
	version  int
}

// ConsentGrantRegistry owns consent credentials, downstream uses, support
// edges and revocation records.
type ConsentGrantRegistry struct {
	cfg ConsentConfig
	mu  sync.Mutex

	grants      map[string]*consentGrantRecord
	bySubject   map[string][]*consentGrantRecord
	versionOf   map[string]int
	uses        map[string]*consentUseRecord
	children    map[string]map[string]struct{}
	revocations []consentRevocationRecord
	revokeKeys  map[string]struct{}
}

// NewConsentGrantRegistry builds an empty registry with the given bounds.
func NewConsentGrantRegistry(cfg ConsentConfig) *ConsentGrantRegistry {
	return &ConsentGrantRegistry{
		cfg:        cfg,
		grants:     make(map[string]*consentGrantRecord),
		bySubject:  make(map[string][]*consentGrantRecord),
		versionOf:  make(map[string]int),
		uses:       make(map[string]*consentUseRecord),
		children:   make(map[string]map[string]struct{}),
		revokeKeys: make(map[string]struct{}),
	}
}

// Config returns the bounds the registry was built with.
func (r *ConsentGrantRegistry) Config() ConsentConfig {
	return r.cfg
}

// normalizeConsentPurposes validates a purpose list and returns its
// dictionary-ordered, de-duplicated form. A blank entry or an empty set is an
// invalid request; an empty set never means "all purposes".
func normalizeConsentPurposes(purposes []string) ([]string, error) {
	seen := make(map[string]struct{}, len(purposes))
	normalized := make([]string, 0, len(purposes))
	for _, purpose := range purposes {
		if purpose == "" {
			return nil, ErrInvalidRequest
		}
		if _, ok := seen[purpose]; ok {
			continue
		}
		seen[purpose] = struct{}{}
		normalized = append(normalized, purpose)
	}
	if len(normalized) == 0 {
		return nil, ErrInvalidRequest
	}
	sort.Strings(normalized)
	return normalized, nil
}

func consentRevokeKey(subject string, purposes []string) string {
	return subject + "\x00" + strings.Join(purposes, "\x00")
}

func consentContainsPurpose(purposes []string, want string) bool {
	index := sort.SearchStrings(purposes, want)
	return index < len(purposes) && purposes[index] == want
}

func consentPurposesIntersect(granted, withdrawn []string) bool {
	for _, purpose := range withdrawn {
		if consentContainsPurpose(granted, purpose) {
			return true
		}
	}
	return false
}

func cloneConsentStrings(values []string) []string {
	return append(make([]string, 0, len(values)), values...)
}

func cloneConsentIntMap(input map[string]int) map[string]int {
	output := make(map[string]int, len(input))
	for key, value := range input {
		output[key] = value
	}
	return output
}

func consentGrantView(record *consentGrantRecord) ConsentGrant {
	return ConsentGrant{
		GrantID:  record.grantID,
		Subject:  record.subject,
		Issuer:   record.issuer,
		Purposes: cloneConsentStrings(record.purposes),
		Version:  record.version,
		State:    record.state,
		Consumed: record.consumed,
	}
}

func consentUseView(record *consentUseRecord) PurposeUse {
	return PurposeUse{
		UseID:   record.useID,
		GrantID: record.grantID,
		Purpose: record.purpose,
		State:   record.state,
		Depth:   record.depth,
	}
}

// Grant issues one consent credential for a subject and a purpose set.
func (r *ConsentGrantRegistry) Grant(subject string, purposes []string, issuer string) (ConsentGrant, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if subject == "" || issuer == "" {
		return ConsentGrant{}, ErrInvalidRequest
	}
	normalized, err := normalizeConsentPurposes(purposes)
	if err != nil {
		return ConsentGrant{}, err
	}
	if r.cfg.MaxPurposesPerGrant > 0 && len(normalized) > r.cfg.MaxPurposesPerGrant {
		return ConsentGrant{}, ErrPurposeBudget
	}
	if r.cfg.MaxGrantsPerSubject > 0 && len(r.bySubject[subject]) >= r.cfg.MaxGrantsPerSubject {
		return ConsentGrant{}, ErrGrantBudget
	}

	version := r.versionOf[subject] + 1
	grantID := fmt.Sprintf("grant-%s-v%d", subject, version)
	record := &consentGrantRecord{
		grantID:  grantID,
		subject:  subject,
		issuer:   issuer,
		purposes: normalized,
		version:  version,
		state:    grantStateActive,
	}
	r.grants[grantID] = record
	r.bySubject[subject] = append(r.bySubject[subject], record)
	r.versionOf[subject] = version

	return consentGrantView(record), nil
}

// Consume records one downstream use of a credential for one purpose.
func (r *ConsentGrantRegistry) Consume(grantID, purpose, useID string) (PurposeUse, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if useID == "" {
		return PurposeUse{}, ErrInvalidRequest
	}
	grant, ok := r.grants[grantID]
	if !ok {
		return PurposeUse{}, ErrGrantNotFound
	}
	if grant.state == grantStateRevoked {
		return PurposeUse{}, ErrGrantRevoked
	}
	if !consentContainsPurpose(grant.purposes, purpose) {
		return PurposeUse{}, ErrPurposeNotGranted
	}
	if existing, ok := r.uses[useID]; ok {
		if existing.grantID != grantID || existing.purpose != purpose {
			return PurposeUse{}, ErrInvalidRequest
		}
		return consentUseView(existing), nil
	}

	use := &consentUseRecord{
		useID:   useID,
		grantID: grantID,
		purpose: purpose,
		state:   useStateActive,
		parents: make(map[string]struct{}),
	}
	r.uses[useID] = use
	r.children[useID] = make(map[string]struct{})
	grant.consumed++

	return consentUseView(use), nil
}

// consentPathExists reports whether the support graph has a directed path from
// start to target following child-to-parent edges.
func (r *ConsentGrantRegistry) consentPathExists(start, target string) bool {
	if start == target {
		return true
	}
	visited := map[string]struct{}{start: {}}
	queue := []string{start}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for parentID := range r.uses[current].parents {
			if parentID == target {
				return true
			}
			if _, seen := visited[parentID]; !seen {
				visited[parentID] = struct{}{}
				queue = append(queue, parentID)
			}
		}
	}
	return false
}

// Link registers one support edge from a downstream use to its supporting
// use.
func (r *ConsentGrantRegistry) Link(childUseID, parentUseID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	child, ok := r.uses[childUseID]
	if !ok {
		return ErrUseNotFound
	}
	parent, ok := r.uses[parentUseID]
	if !ok {
		return ErrUseNotFound
	}
	if childUseID == parentUseID {
		return ErrInvalidRequest
	}
	if _, linked := child.parents[parentUseID]; linked {
		return nil
	}
	// Adding child -> parent closes a cycle if parent already reaches child.
	if r.consentPathExists(parentUseID, childUseID) {
		return ErrInvalidRequest
	}
	candidateDepth := parent.depth + 1
	if r.cfg.MaxLinkDepth > 0 && candidateDepth > r.cfg.MaxLinkDepth {
		return ErrLinkDepth
	}

	child.parents[parentUseID] = struct{}{}
	r.children[parentUseID][childUseID] = struct{}{}
	if candidateDepth > child.depth {
		child.depth = candidateDepth
	}
	return nil
}

// consentSupportLost reports whether a use can no longer reach any valid
// support: its own credential is revoked, or every registered supporting use
// is invalid. Uses without support edges are roots backed only by their own
// credential.
func (r *ConsentGrantRegistry) consentSupportLost(use *consentUseRecord) bool {
	grant := r.grants[use.grantID]
	if grant == nil || grant.state == grantStateRevoked {
		return true
	}
	if len(use.parents) == 0 {
		return false
	}
	for parentID := range use.parents {
		parent := r.uses[parentID]
		if parent != nil && parent.state == useStateActive {
			return false
		}
	}
	return true
}

// cascadeInvalidate propagates invalidation from revoked credentials through
// the support graph. It runs inside the caller's critical section so that
// credential revocation and every downstream state transition commit
// atomically.
func (r *ConsentGrantRegistry) cascadeInvalidate() {
	queue := make([]string, 0)
	for _, use := range r.uses {
		grant := r.grants[use.grantID]
		if grant != nil && grant.state == grantStateRevoked && use.state == useStateActive {
			use.state = useStateInvalid
			queue = append(queue, use.useID)
		}
	}
	for len(queue) > 0 {
		parentID := queue[0]
		queue = queue[1:]
		for childID := range r.children[parentID] {
			child := r.uses[childID]
			if child == nil || child.state == useStateInvalid {
				continue
			}
			if r.consentSupportLost(child) {
				child.state = useStateInvalid
				queue = append(queue, childID)
			}
		}
	}
}

// Revoke withdraws consent for a subject and a set of purposes, returning the
// number of newly invalidated credentials.
func (r *ConsentGrantRegistry) Revoke(subject string, purposes []string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if subject == "" {
		return 0, ErrInvalidRequest
	}
	normalized, err := normalizeConsentPurposes(purposes)
	if err != nil {
		return 0, err
	}
	key := consentRevokeKey(subject, normalized)
	if _, repeated := r.revokeKeys[key]; repeated {
		return 0, nil
	}

	// The revocation version pins the scope of this request to the highest
	// credential version existing at submission. Credentials issued later
	// carry higher versions and are outside this withdrawal.
	revocationVersion := r.versionOf[subject]
	r.revokeKeys[key] = struct{}{}
	r.revocations = append(r.revocations, consentRevocationRecord{
		subject:  subject,
		purposes: cloneConsentStrings(normalized),
		version:  revocationVersion,
	})

	newlyRevoked := 0
	for _, grant := range r.bySubject[subject] {
		if grant.state != grantStateActive {
			continue
		}
		if grant.version > revocationVersion {
			continue
		}
		if !consentPurposesIntersect(grant.purposes, normalized) {
			continue
		}
		grant.state = grantStateRevoked
		newlyRevoked++
	}

	// Credential revocation and downstream cascade commit in this same
	// critical section; no external observer can see a revoked credential
	// with a still-active dependent use.
	r.cascadeInvalidate()

	return newlyRevoked, nil
}

// GrantByID returns one credential by its identifier.
func (r *ConsentGrantRegistry) GrantByID(grantID string) (ConsentGrant, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.grants[grantID]
	if !ok {
		return ConsentGrant{}, false
	}
	return consentGrantView(record), true
}

// UseByID returns one downstream use by its identifier.
func (r *ConsentGrantRegistry) UseByID(useID string) (PurposeUse, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.uses[useID]
	if !ok {
		return PurposeUse{}, false
	}
	return consentUseView(record), true
}

// GrantsOf returns the credentials of one subject ordered by version.
func (r *ConsentGrantRegistry) GrantsOf(subject string) []ConsentGrant {
	r.mu.Lock()
	defer r.mu.Unlock()
	records := r.bySubject[subject]
	grants := make([]ConsentGrant, 0, len(records))
	for _, record := range records {
		grants = append(grants, consentGrantView(record))
	}
	sort.Slice(grants, func(i, j int) bool {
		return grants[i].Version < grants[j].Version
	})
	return grants
}

// Stats reports the current registry occupancy.
func (r *ConsentGrantRegistry) Stats() ConsentStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := ConsentStats{
		Subjects:    len(r.bySubject),
		Grants:      len(r.grants),
		Uses:        len(r.uses),
		Revocations: len(r.revocations),
	}
	for _, grant := range r.grants {
		if grant.state == grantStateRevoked {
			stats.Revoked++
		} else {
			stats.Active++
		}
	}
	for _, use := range r.uses {
		if use.state == useStateInvalid {
			stats.InvalidUses++
		}
	}
	return stats
}

type consentSnapshot struct {
	Kind            string                      `json:"kind"`
	Version         int                         `json:"version"`
	Config          ConsentConfig               `json:"config"`
	VersionCounters map[string]int              `json:"version_counters"`
	Grants          []consentSnapshotGrant      `json:"grants"`
	Uses            []consentSnapshotUse        `json:"uses"`
	Edges           []consentSnapshotEdge       `json:"edges"`
	Revocations     []consentSnapshotRevocation `json:"revocations"`
}

type consentSnapshotGrant struct {
	GrantID  string   `json:"grant_id"`
	Subject  string   `json:"subject"`
	Issuer   string   `json:"issuer"`
	Purposes []string `json:"purposes"`
	Version  int      `json:"version"`
	State    string   `json:"state"`
	Consumed int      `json:"consumed"`
}

type consentSnapshotUse struct {
	UseID   string `json:"use_id"`
	GrantID string `json:"grant_id"`
	Purpose string `json:"purpose"`
	State   string `json:"state"`
	Depth   int    `json:"depth"`
}

type consentSnapshotEdge struct {
	Child  string `json:"child"`
	Parent string `json:"parent"`
}

type consentSnapshotRevocation struct {
	Subject  string   `json:"subject"`
	Purposes []string `json:"purposes"`
	Version  int      `json:"version"`
}

// Snapshot exports grants, uses, support edges and revocation records.
func (r *ConsentGrantRegistry) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot := consentSnapshot{
		Kind:            snapshotKind,
		Version:         snapshotVersion,
		Config:          r.cfg,
		VersionCounters: cloneConsentIntMap(r.versionOf),
		Grants:          make([]consentSnapshotGrant, 0, len(r.grants)),
		Uses:            make([]consentSnapshotUse, 0, len(r.uses)),
		Edges:           make([]consentSnapshotEdge, 0),
		Revocations:     make([]consentSnapshotRevocation, 0, len(r.revocations)),
	}

	for _, grant := range r.grants {
		snapshot.Grants = append(snapshot.Grants, consentSnapshotGrant{
			GrantID:  grant.grantID,
			Subject:  grant.subject,
			Issuer:   grant.issuer,
			Purposes: cloneConsentStrings(grant.purposes),
			Version:  grant.version,
			State:    grant.state,
			Consumed: grant.consumed,
		})
	}
	sort.Slice(snapshot.Grants, func(i, j int) bool {
		return snapshot.Grants[i].GrantID < snapshot.Grants[j].GrantID
	})

	for _, use := range r.uses {
		snapshot.Uses = append(snapshot.Uses, consentSnapshotUse{
			UseID:   use.useID,
			GrantID: use.grantID,
			Purpose: use.purpose,
			State:   use.state,
			Depth:   use.depth,
		})
	}
	sort.Slice(snapshot.Uses, func(i, j int) bool {
		return snapshot.Uses[i].UseID < snapshot.Uses[j].UseID
	})

	for childID, use := range r.uses {
		for parentID := range use.parents {
			snapshot.Edges = append(snapshot.Edges, consentSnapshotEdge{Child: childID, Parent: parentID})
		}
	}
	sort.Slice(snapshot.Edges, func(i, j int) bool {
		if snapshot.Edges[i].Child != snapshot.Edges[j].Child {
			return snapshot.Edges[i].Child < snapshot.Edges[j].Child
		}
		return snapshot.Edges[i].Parent < snapshot.Edges[j].Parent
	})

	for _, revocation := range r.revocations {
		snapshot.Revocations = append(snapshot.Revocations, consentSnapshotRevocation{
			Subject:  revocation.subject,
			Purposes: cloneConsentStrings(revocation.purposes),
			Version:  revocation.version,
		})
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// decodeConsentSnapshot parses and validates a snapshot without touching the
// live registry. Any structural or referential problem is reported as an
// error so Restore can fail closed and preserve the current state.
func decodeConsentSnapshot(data []byte) (*consentSnapshot, error) {
	if len(data) == 0 {
		return nil, errors.New("empty snapshot")
	}
	var snapshot consentSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, err
	}
	if snapshot.Kind != snapshotKind || snapshot.Version != snapshotVersion {
		return nil, errors.New("unknown snapshot format")
	}

	grantByID := make(map[string]consentSnapshotGrant, len(snapshot.Grants))
	grantIdentity := make(map[string]struct{})
	for index := range snapshot.Grants {
		grant := &snapshot.Grants[index]
		if grant.GrantID == "" || grant.Subject == "" || grant.Issuer == "" {
			return nil, errors.New("snapshot grant missing identity")
		}
		if grant.Version < 1 {
			return nil, errors.New("snapshot grant has bad version")
		}
		if grant.State != grantStateActive && grant.State != grantStateRevoked {
			return nil, errors.New("snapshot grant has bad state")
		}
		if grant.Consumed < 0 {
			return nil, errors.New("snapshot grant has bad consumption")
		}
		if len(grant.Purposes) == 0 {
			return nil, errors.New("snapshot grant has empty purposes")
		}
		for _, purpose := range grant.Purposes {
			if purpose == "" {
				return nil, errors.New("snapshot grant has blank purpose")
			}
		}
		if !sort.StringsAreSorted(grant.Purposes) {
			return nil, errors.New("snapshot grant purposes not ordered")
		}
		for i := 1; i < len(grant.Purposes); i++ {
			if grant.Purposes[i-1] == grant.Purposes[i] {
				return nil, errors.New("snapshot grant purposes not de-duplicated")
			}
		}
		if _, exists := grantByID[grant.GrantID]; exists {
			return nil, errors.New("snapshot has duplicate grant id")
		}
		identity := grant.Subject + "\x00" + strconv.Itoa(grant.Version)
		if _, exists := grantIdentity[identity]; exists {
			return nil, errors.New("snapshot has duplicate subject/version")
		}
		grantIdentity[identity] = struct{}{}
		grantByID[grant.GrantID] = *grant
	}

	useByID := make(map[string]consentSnapshotUse, len(snapshot.Uses))
	for index := range snapshot.Uses {
		use := &snapshot.Uses[index]
		if use.UseID == "" {
			return nil, errors.New("snapshot use missing id")
		}
		if use.State != useStateActive && use.State != useStateInvalid {
			return nil, errors.New("snapshot use has bad state")
		}
		if use.Depth < 0 {
			return nil, errors.New("snapshot use has bad depth")
		}
		grant, ok := grantByID[use.GrantID]
		if !ok {
			return nil, errors.New("snapshot use references unknown grant")
		}
		if use.Purpose == "" || !consentContainsPurpose(grant.Purposes, use.Purpose) {
			return nil, errors.New("snapshot use purpose not granted")
		}
		if _, exists := useByID[use.UseID]; exists {
			return nil, errors.New("snapshot has duplicate use id")
		}
		useByID[use.UseID] = *use
	}

	edgeSet := make(map[string]struct{})
	adjacency := make(map[string][]string)
	for _, edge := range snapshot.Edges {
		if edge.Child == "" || edge.Parent == "" {
			return nil, errors.New("snapshot edge missing endpoint")
		}
		if edge.Child == edge.Parent {
			return nil, errors.New("snapshot has self support edge")
		}
		if _, ok := useByID[edge.Child]; !ok {
			return nil, errors.New("snapshot edge references unknown child")
		}
		if _, ok := useByID[edge.Parent]; !ok {
			return nil, errors.New("snapshot edge references unknown parent")
		}
		edgeKey := edge.Child + "\x00" + edge.Parent
		if _, exists := edgeSet[edgeKey]; exists {
			continue
		}
		edgeSet[edgeKey] = struct{}{}
		adjacency[edge.Child] = append(adjacency[edge.Child], edge.Parent)
	}
	if consentSnapshotHasCycle(adjacency, useByID) {
		return nil, errors.New("snapshot support graph has a cycle")
	}

	revocationKeys := make(map[string]struct{})
	for _, revocation := range snapshot.Revocations {
		if revocation.Subject == "" || revocation.Version < 0 || len(revocation.Purposes) == 0 {
			return nil, errors.New("snapshot revocation record invalid")
		}
		for _, purpose := range revocation.Purposes {
			if purpose == "" {
				return nil, errors.New("snapshot revocation has blank purpose")
			}
		}
		if !sort.StringsAreSorted(revocation.Purposes) {
			return nil, errors.New("snapshot revocation purposes not ordered")
		}
		for i := 1; i < len(revocation.Purposes); i++ {
			if revocation.Purposes[i-1] == revocation.Purposes[i] {
				return nil, errors.New("snapshot revocation purposes not de-duplicated")
			}
		}
		key := consentRevokeKey(revocation.Subject, revocation.Purposes)
		if _, exists := revocationKeys[key]; exists {
			return nil, errors.New("snapshot has duplicate revocation request")
		}
		revocationKeys[key] = struct{}{}
	}

	for subject, counter := range snapshot.VersionCounters {
		if subject == "" || counter < 0 {
			return nil, errors.New("snapshot version counter invalid")
		}
	}

	return &snapshot, nil
}

// consentSnapshotHasCycle performs a DFS coloring check over child-to-parent
// edges.
func consentSnapshotHasCycle(adjacency map[string][]string, useByID map[string]consentSnapshotUse) bool {
	const (
		unvisited = 0
		inStack   = 1
		done      = 2
	)
	color := make(map[string]int, len(useByID))
	var visit func(string) bool
	visit = func(node string) bool {
		color[node] = inStack
		for _, next := range adjacency[node] {
			switch color[next] {
			case inStack:
				return true
			case unvisited:
				if visit(next) {
					return true
				}
			}
		}
		color[node] = done
		return false
	}
	for useID := range useByID {
		if color[useID] == unvisited && visit(useID) {
			return true
		}
	}
	return false
}

// Restore replaces the whole registry state from a snapshot. A malformed
// snapshot returns ErrBadSnapshot and leaves the current state untouched.
func (r *ConsentGrantRegistry) Restore(data []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot, err := decodeConsentSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	grants := make(map[string]*consentGrantRecord, len(snapshot.Grants))
	bySubject := make(map[string][]*consentGrantRecord)
	for index := range snapshot.Grants {
		snapshotGrant := &snapshot.Grants[index]
		record := &consentGrantRecord{
			grantID:  snapshotGrant.GrantID,
			subject:  snapshotGrant.Subject,
			issuer:   snapshotGrant.Issuer,
			purposes: cloneConsentStrings(snapshotGrant.Purposes),
			version:  snapshotGrant.Version,
			state:    snapshotGrant.State,
			consumed: snapshotGrant.Consumed,
		}
		grants[record.grantID] = record
		bySubject[record.subject] = append(bySubject[record.subject], record)
	}
	for subject := range bySubject {
		sort.Slice(bySubject[subject], func(i, j int) bool {
			return bySubject[subject][i].version < bySubject[subject][j].version
		})
	}

	uses := make(map[string]*consentUseRecord, len(snapshot.Uses))
	children := make(map[string]map[string]struct{}, len(snapshot.Uses))
	for index := range snapshot.Uses {
		snapshotUse := &snapshot.Uses[index]
		uses[snapshotUse.UseID] = &consentUseRecord{
			useID:   snapshotUse.UseID,
			grantID: snapshotUse.GrantID,
			purpose: snapshotUse.Purpose,
			state:   snapshotUse.State,
			depth:   snapshotUse.Depth,
			parents: make(map[string]struct{}),
		}
		children[snapshotUse.UseID] = make(map[string]struct{})
	}
	for _, edge := range snapshot.Edges {
		child := uses[edge.Child]
		if _, linked := child.parents[edge.Parent]; linked {
			continue
		}
		child.parents[edge.Parent] = struct{}{}
		children[edge.Parent][edge.Child] = struct{}{}
	}

	revocations := make([]consentRevocationRecord, 0, len(snapshot.Revocations))
	revokeKeys := make(map[string]struct{}, len(snapshot.Revocations))
	for _, revocation := range snapshot.Revocations {
		purposes := cloneConsentStrings(revocation.Purposes)
		revocations = append(revocations, consentRevocationRecord{
			subject:  revocation.Subject,
			purposes: purposes,
			version:  revocation.Version,
		})
		revokeKeys[consentRevokeKey(revocation.Subject, purposes)] = struct{}{}
	}

	versionOf := cloneConsentIntMap(snapshot.VersionCounters)
	for _, grant := range grants {
		if grant.version > versionOf[grant.subject] {
			versionOf[grant.subject] = grant.version
		}
	}

	r.grants = grants
	r.bySubject = bySubject
	r.versionOf = versionOf
	r.uses = uses
	r.children = children
	r.revocations = revocations
	r.revokeKeys = revokeKeys
	return nil
}
