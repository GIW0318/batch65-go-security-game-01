package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while building the duty conflict graph and deciding grants.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrDutyExists      = errors.New("duty already registered")
	ErrDutyNotFound    = errors.New("duty not registered")
	ErrDutyNotGranted  = errors.New("duty not granted")
	ErrDutyBudget      = errors.New("duty budget exhausted")
	ErrDutyConflict    = errors.New("duty conflict")
	ErrSubjectUnknown  = errors.New("subject unknown")
	ErrSnapshotInvalid = errors.New("malformed duty snapshot")
)

// DutyClosureConfig carries the bound on duties held by one subject. A
// non-positive value means no bound.
type DutyClosureConfig struct {
	MaxDutiesPerSubject int
}

// DutyPair is one unordered pair of duties.
type DutyPair struct {
	Left  string
	Right string
}

// GrantResult reports the outcome of one grant attempt.
type GrantResult struct {
	SubjectID  string
	DutyID     string
	Granted    bool
	Generation int
	Conflicts  []DutyPair
	Suppressed []DutyPair
}

// Exemption is one time limited waiver for a single duty pair.
type Exemption struct {
	SubjectID   string
	DutyA       string
	DutyB       string
	UntilStep   int64
	CreatedStep int64
}

// ConflictReport lists the unresolved and exempted duty pairs of a subject.
type ConflictReport struct {
	SubjectID  string
	Unresolved []DutyPair
	Suppressed []DutyPair
	Step       int64
	Generation int
}

// DutyStats reports graph size and grant counters.
type DutyStats struct {
	Duties            int
	Conflicts         int
	Subjects          int
	Grants            int
	RejectedGrants    int
	Exemptions        int
	ExpiredExemptions int
	Generation        int
}

type subjectDuties struct {
	granted map[string]struct{}
}

// DutyConflictClosure owns the duty graph, subject grants and pair exemptions.
type DutyConflictClosure struct {
	cfg DutyClosureConfig
	mu  sync.Mutex

	step       int64
	generation int
	duties     map[string]struct{}
	edges      map[DutyPair]struct{}
	adjacency  map[string]map[string]struct{}
	subjects   map[string]*subjectDuties
	exemptions map[string]map[DutyPair]Exemption
	grants     int
	rejected   int
}

// NewDutyConflictClosure builds an empty closure with the given bound.
func NewDutyConflictClosure(cfg DutyClosureConfig) *DutyConflictClosure {
	c := &DutyConflictClosure{
		cfg:        cfg,
		duties:     make(map[string]struct{}),
		edges:      make(map[DutyPair]struct{}),
		adjacency:  make(map[string]map[string]struct{}),
		subjects:   make(map[string]*subjectDuties),
		exemptions: make(map[string]map[DutyPair]Exemption),
	}
	return c
}

// Config returns the configuration the closure was built with.
func (c *DutyConflictClosure) Config() DutyClosureConfig {
	return c.cfg
}

// SetStep moves the logical step forward. A smaller step is rejected.
func (c *DutyConflictClosure) SetStep(step int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if step < c.step {
		return ErrInvalidRequest
	}
	c.step = step
	return nil
}

// CurrentStep returns the current logical step.
func (c *DutyConflictClosure) CurrentStep() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.step
}

// AddDuty registers one duty node.
func (c *DutyConflictClosure) AddDuty(dutyID string) error {
	if strings.TrimSpace(dutyID) == "" {
		return ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.duties[dutyID]; ok {
		return ErrDutyExists
	}
	c.duties[dutyID] = struct{}{}
	c.adjacency[dutyID] = make(map[string]struct{})
	c.generation++
	return nil
}

// DeclareConflict adds one undirected conflict edge between two duties.
func (c *DutyConflictClosure) DeclareConflict(dutyA, dutyB string) error {
	if dutyA == dutyB {
		return ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.duties[dutyA]; !ok {
		return ErrDutyNotFound
	}
	if _, ok := c.duties[dutyB]; !ok {
		return ErrDutyNotFound
	}

	pair := orderedPair(dutyA, dutyB)
	if _, ok := c.edges[pair]; ok {
		return nil
	}
	c.edges[pair] = struct{}{}
	c.adjacency[pair.Left][pair.Right] = struct{}{}
	c.adjacency[pair.Right][pair.Left] = struct{}{}
	c.generation++
	return nil
}

// GraphGeneration returns the generation of the conflict graph.
func (c *DutyConflictClosure) GraphGeneration() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.generation
}

// Grant grants one duty to a subject after checking the conflict closure.
func (c *DutyConflictClosure) Grant(subjectID, dutyID string) (GrantResult, error) {
	if strings.TrimSpace(subjectID) == "" || strings.TrimSpace(dutyID) == "" {
		return GrantResult{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.duties[dutyID]; !ok {
		return GrantResult{}, ErrDutyNotFound
	}

	subject := c.subjects[subjectID]
	if subject != nil {
		if _, ok := subject.granted[dutyID]; ok {
			return GrantResult{
				SubjectID:  subjectID,
				DutyID:     dutyID,
				Granted:    false,
				Generation: c.generation,
			}, nil
		}
	}

	if c.cfg.MaxDutiesPerSubject > 0 && subject != nil && len(subject.granted) >= c.cfg.MaxDutiesPerSubject {
		c.rejected++
		return GrantResult{}, ErrDutyBudget
	}

	conflicts, suppressed := c.pairStatusAgainstGrants(subjectID, dutyID)
	if len(conflicts) != 0 {
		c.rejected++
		return GrantResult{}, ErrDutyConflict
	}

	if subject == nil {
		subject = &subjectDuties{granted: make(map[string]struct{})}
		c.subjects[subjectID] = subject
	}
	subject.granted[dutyID] = struct{}{}
	c.grants++

	return GrantResult{
		SubjectID:  subjectID,
		DutyID:     dutyID,
		Granted:    true,
		Generation: c.generation,
		Conflicts:  conflicts,
		Suppressed: suppressed,
	}, nil
}

// Revoke removes one granted duty from a subject.
func (c *DutyConflictClosure) Revoke(subjectID, dutyID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	subject, ok := c.subjects[subjectID]
	if !ok {
		return ErrSubjectUnknown
	}
	if _, ok := subject.granted[dutyID]; !ok {
		return ErrDutyNotGranted
	}
	delete(subject.granted, dutyID)
	return nil
}

// Duties returns the granted duties of one subject in lexicographic order.
func (c *DutyConflictClosure) Duties(subjectID string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	subject, ok := c.subjects[subjectID]
	if !ok {
		return nil, ErrSubjectUnknown
	}
	duties := make([]string, 0, len(subject.granted))
	for dutyID := range subject.granted {
		duties = append(duties, dutyID)
	}
	sort.Strings(duties)
	return duties, nil
}

// Exempt registers a time limited waiver for one duty pair of a subject.
func (c *DutyConflictClosure) Exempt(subjectID, dutyA, dutyB string, untilStep int64) (Exemption, error) {
	if strings.TrimSpace(subjectID) == "" || strings.TrimSpace(dutyA) == "" || strings.TrimSpace(dutyB) == "" || dutyA == dutyB {
		return Exemption{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if untilStep <= c.step {
		return Exemption{}, ErrInvalidRequest
	}
	if _, ok := c.subjects[subjectID]; !ok {
		return Exemption{}, ErrSubjectUnknown
	}
	if _, ok := c.duties[dutyA]; !ok {
		return Exemption{}, ErrDutyNotFound
	}
	if _, ok := c.duties[dutyB]; !ok {
		return Exemption{}, ErrDutyNotFound
	}

	pair := orderedPair(dutyA, dutyB)
	exemption := Exemption{
		SubjectID:   subjectID,
		DutyA:       pair.Left,
		DutyB:       pair.Right,
		UntilStep:   untilStep,
		CreatedStep: c.step,
	}
	subjectExemptions := c.exemptions[subjectID]
	if subjectExemptions == nil {
		subjectExemptions = make(map[DutyPair]Exemption)
		c.exemptions[subjectID] = subjectExemptions
	}
	subjectExemptions[pair] = exemption
	return exemption, nil
}

// Conflicts reports unresolved and exempted duty pairs of one subject.
func (c *DutyConflictClosure) Conflicts(subjectID string) (ConflictReport, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	subject, ok := c.subjects[subjectID]
	if !ok {
		return ConflictReport{}, ErrSubjectUnknown
	}

	unresolvedSet := make(map[DutyPair]struct{})
	suppressedSet := make(map[DutyPair]struct{})

	duties := make([]string, 0, len(c.duties))
	for dutyID := range c.duties {
		duties = append(duties, dutyID)
	}
	sort.Strings(duties)

	for i := 0; i < len(duties); i++ {
		for j := i + 1; j < len(duties); j++ {
			_, leftGranted := subject.granted[duties[i]]
			_, rightGranted := subject.granted[duties[j]]
			if !leftGranted && !rightGranted {
				continue
			}
			if !c.connected(duties[i], duties[j]) {
				continue
			}
			pair := orderedPair(duties[i], duties[j])
			if c.exemptionActive(subjectID, pair) {
				suppressedSet[pair] = struct{}{}
			} else {
				unresolvedSet[pair] = struct{}{}
			}
		}
	}

	unresolved := pairSetToSortedSlice(unresolvedSet)
	suppressed := pairSetToSortedSlice(suppressedSet)
	return ConflictReport{
		SubjectID:  subjectID,
		Unresolved: unresolved,
		Suppressed: suppressed,
		Step:       c.step,
		Generation: c.generation,
	}, nil
}

// Stats reports graph size and grant counters.
func (c *DutyConflictClosure) Stats() DutyStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	activeExemptions := 0
	expiredExemptions := 0
	for _, subjectExemptions := range c.exemptions {
		for _, exemption := range subjectExemptions {
			if c.step < exemption.UntilStep {
				activeExemptions++
			} else {
				expiredExemptions++
			}
		}
	}

	return DutyStats{
		Duties:            len(c.duties),
		Conflicts:         len(c.edges),
		Subjects:          len(c.subjects),
		Grants:            c.grants,
		RejectedGrants:    c.rejected,
		Exemptions:        activeExemptions,
		ExpiredExemptions: expiredExemptions,
		Generation:        c.generation,
	}
}

type dutySnapshotSubject struct {
	SubjectID string   `json:"subject_id"`
	Duties    []string `json:"duties"`
}

type dutySnapshot struct {
	Version        int                   `json:"version"`
	Step           int64                 `json:"step"`
	Generation     int                   `json:"generation"`
	Grants         int                   `json:"grants"`
	RejectedGrants int                   `json:"rejected_grants"`
	Duties         []string              `json:"duties"`
	Conflicts      []DutyPair            `json:"conflicts"`
	Subjects       []dutySnapshotSubject `json:"subjects"`
	Exemptions     []Exemption           `json:"exemptions"`
}

const dutySnapshotVersion = 1

// Snapshot exports the graph, grants, exemptions and counters.
func (c *DutyConflictClosure) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	duties := make([]string, 0, len(c.duties))
	for dutyID := range c.duties {
		duties = append(duties, dutyID)
	}
	sort.Strings(duties)

	conflicts := make([]DutyPair, 0, len(c.edges))
	for pair := range c.edges {
		conflicts = append(conflicts, pair)
	}
	sortDutyPairs(conflicts)

	subjectIDs := make([]string, 0, len(c.subjects))
	for subjectID := range c.subjects {
		subjectIDs = append(subjectIDs, subjectID)
	}
	sort.Strings(subjectIDs)
	subjects := make([]dutySnapshotSubject, 0, len(subjectIDs))
	for _, subjectID := range subjectIDs {
		subjectDutyIDs := make([]string, 0, len(c.subjects[subjectID].granted))
		for dutyID := range c.subjects[subjectID].granted {
			subjectDutyIDs = append(subjectDutyIDs, dutyID)
		}
		sort.Strings(subjectDutyIDs)
		subjects = append(subjects, dutySnapshotSubject{SubjectID: subjectID, Duties: subjectDutyIDs})
	}

	exemptions := make([]Exemption, 0)
	for _, subjectExemptions := range c.exemptions {
		for _, exemption := range subjectExemptions {
			exemptions = append(exemptions, exemption)
		}
	}
	sort.Slice(exemptions, func(i, j int) bool {
		if exemptions[i].SubjectID != exemptions[j].SubjectID {
			return exemptions[i].SubjectID < exemptions[j].SubjectID
		}
		if exemptions[i].DutyA != exemptions[j].DutyA {
			return exemptions[i].DutyA < exemptions[j].DutyA
		}
		return exemptions[i].DutyB < exemptions[j].DutyB
	})

	snapshot := dutySnapshot{
		Version:        dutySnapshotVersion,
		Step:           c.step,
		Generation:     c.generation,
		Grants:         c.grants,
		RejectedGrants: c.rejected,
		Duties:         duties,
		Conflicts:      conflicts,
		Subjects:       subjects,
		Exemptions:     exemptions,
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole closure state from a snapshot.
func (c *DutyConflictClosure) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrSnapshotInvalid
	}

	var snapshot dutySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != dutySnapshotVersion {
		return ErrSnapshotInvalid
	}
	if snapshot.Step < 0 || snapshot.Generation < 0 || snapshot.Grants < 0 || snapshot.RejectedGrants < 0 {
		return ErrSnapshotInvalid
	}

	duties := make(map[string]struct{}, len(snapshot.Duties))
	for _, dutyID := range snapshot.Duties {
		if strings.TrimSpace(dutyID) == "" {
			return ErrSnapshotInvalid
		}
		if _, ok := duties[dutyID]; ok {
			return ErrSnapshotInvalid
		}
		duties[dutyID] = struct{}{}
	}

	edges := make(map[DutyPair]struct{}, len(snapshot.Conflicts))
	adjacency := make(map[string]map[string]struct{}, len(duties))
	for dutyID := range duties {
		adjacency[dutyID] = make(map[string]struct{})
	}
	for _, edge := range snapshot.Conflicts {
		if edge.Left == edge.Right {
			return ErrSnapshotInvalid
		}
		if _, ok := duties[edge.Left]; !ok {
			return ErrSnapshotInvalid
		}
		if _, ok := duties[edge.Right]; !ok {
			return ErrSnapshotInvalid
		}
		pair := orderedPair(edge.Left, edge.Right)
		if _, ok := edges[pair]; ok {
			return ErrSnapshotInvalid
		}
		edges[pair] = struct{}{}
		adjacency[pair.Left][pair.Right] = struct{}{}
		adjacency[pair.Right][pair.Left] = struct{}{}
	}

	subjects := make(map[string]*subjectDuties, len(snapshot.Subjects))
	for _, subject := range snapshot.Subjects {
		if strings.TrimSpace(subject.SubjectID) == "" {
			return ErrSnapshotInvalid
		}
		if _, ok := subjects[subject.SubjectID]; ok {
			return ErrSnapshotInvalid
		}
		granted := make(map[string]struct{}, len(subject.Duties))
		for _, dutyID := range subject.Duties {
			if _, ok := duties[dutyID]; !ok {
				return ErrSnapshotInvalid
			}
			if _, ok := granted[dutyID]; ok {
				return ErrSnapshotInvalid
			}
			granted[dutyID] = struct{}{}
		}
		subjects[subject.SubjectID] = &subjectDuties{granted: granted}
	}

	exemptions := make(map[string]map[DutyPair]Exemption)
	for _, exemption := range snapshot.Exemptions {
		if strings.TrimSpace(exemption.SubjectID) == "" || strings.TrimSpace(exemption.DutyA) == "" || strings.TrimSpace(exemption.DutyB) == "" || exemption.DutyA == exemption.DutyB {
			return ErrSnapshotInvalid
		}
		if exemption.CreatedStep < 0 || exemption.CreatedStep > snapshot.Step || exemption.UntilStep <= exemption.CreatedStep {
			return ErrSnapshotInvalid
		}
		if _, ok := subjects[exemption.SubjectID]; !ok {
			return ErrSnapshotInvalid
		}
		if _, ok := duties[exemption.DutyA]; !ok {
			return ErrSnapshotInvalid
		}
		if _, ok := duties[exemption.DutyB]; !ok {
			return ErrSnapshotInvalid
		}
		pair := orderedPair(exemption.DutyA, exemption.DutyB)
		if _, ok := exemptions[exemption.SubjectID]; !ok {
			exemptions[exemption.SubjectID] = make(map[DutyPair]Exemption)
		}
		if _, ok := exemptions[exemption.SubjectID][pair]; ok {
			return ErrSnapshotInvalid
		}
		exemption.DutyA = pair.Left
		exemption.DutyB = pair.Right
		exemptions[exemption.SubjectID][pair] = exemption
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.step = snapshot.Step
	c.generation = snapshot.Generation
	c.duties = duties
	c.edges = edges
	c.adjacency = adjacency
	c.subjects = subjects
	c.exemptions = exemptions
	c.grants = snapshot.Grants
	c.rejected = snapshot.RejectedGrants
	return nil
}

func orderedPair(a, b string) DutyPair {
	if a < b {
		return DutyPair{Left: a, Right: b}
	}
	return DutyPair{Left: b, Right: a}
}

func sortDutyPairs(pairs []DutyPair) {
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Left != pairs[j].Left {
			return pairs[i].Left < pairs[j].Left
		}
		return pairs[i].Right < pairs[j].Right
	})
}

func pairSetToSortedSlice(pairs map[DutyPair]struct{}) []DutyPair {
	result := make([]DutyPair, 0, len(pairs))
	for pair := range pairs {
		result = append(result, pair)
	}
	sortDutyPairs(result)
	return result
}

func (c *DutyConflictClosure) connected(a, b string) bool {
	if a == b {
		return true
	}
	seen := map[string]struct{}{a: {}}
	queue := []string{a}
	for len(queue) != 0 {
		current := queue[0]
		queue = queue[1:]
		for next := range c.adjacency[current] {
			if next == b {
				return true
			}
			if _, ok := seen[next]; ok {
				continue
			}
			seen[next] = struct{}{}
			queue = append(queue, next)
		}
	}
	return false
}

func (c *DutyConflictClosure) exemptionActive(subjectID string, pair DutyPair) bool {
	exemption, ok := c.exemptions[subjectID][pair]
	return ok && c.step < exemption.UntilStep
}

func (c *DutyConflictClosure) pairStatusAgainstGrants(subjectID, dutyID string) ([]DutyPair, []DutyPair) {
	subject := c.subjects[subjectID]
	if subject == nil {
		return []DutyPair{}, []DutyPair{}
	}

	conflicts := make([]DutyPair, 0)
	suppressed := make([]DutyPair, 0)
	for grantedDutyID := range subject.granted {
		if !c.connected(dutyID, grantedDutyID) {
			continue
		}
		pair := orderedPair(dutyID, grantedDutyID)
		if c.exemptionActive(subjectID, pair) {
			suppressed = append(suppressed, pair)
		} else {
			conflicts = append(conflicts, pair)
		}
	}
	sortDutyPairs(conflicts)
	sortDutyPairs(suppressed)
	return conflicts, suppressed
}
