package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

// Errors reported while building the derivation graph and issuing proofs.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrNodeExists        = errors.New("node already registered")
	ErrNodeNotFound      = errors.New("node not registered")
	ErrPredicateNotFound = errors.New("predicate not registered")
	ErrAttributeBudget   = errors.New("attribute budget exhausted")
	ErrPredicateBudget   = errors.New("predicate budget exhausted")
	ErrNoDerivation      = errors.New("no derivation path")
	ErrDerivationCycle   = errors.New("derivation cycle")
	ErrSnapshotInvalid   = errors.New("malformed predicate snapshot")
)

// PredicateConfig carries the bounds on attributes and predicates. A
// non-positive value means no bound.
type PredicateConfig struct {
	MaxAttributes int
	MaxPredicates int
}

// Commitment is the digest released for one attribute in the coverage set.
type Commitment struct {
	Attribute string
	Digest    string
}

// PredicateClaim records the rule chosen for one requested predicate.
type PredicateClaim struct {
	Predicate  string
	Sources    []string
	Attributes []string
}

// PredicateCoverage is the minimal attribute set of one request.
type PredicateCoverage struct {
	Predicates []string
	Attributes []string
}

// PredicateProof is the material issued for one request.
type PredicateProof struct {
	Requested   []string
	Coverage    []string
	Commitments []Commitment
	Claims      []PredicateClaim
	Generation  int
}

// PredicateStats reports graph size and proof counters.
type PredicateStats struct {
	Attributes int
	Predicates int
	Rules      int
	Proofs     int
	Rejected   int
	Generation int
}

const (
	snapshotFormat  = "gsb/batch65-go-safety-auth-08/attribute-predicate-dag"
	snapshotVersion = 1
)

type nodeKind int

const (
	kindAttribute nodeKind = iota + 1
	kindPredicate
)

// ruleRecord is one registered derivation rule. Seq is the 1-based
// registration sequence; the slice index is also the stable rule index.
type ruleRecord struct {
	Seq     int      `json:"seq"`
	Target  string   `json:"target"`
	Sources []string `json:"sources"`
}

type snapAttribute struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type snapPredicate struct {
	Name string `json:"name"`
}

type snapshotPayload struct {
	Format     string          `json:"format"`
	Version    int             `json:"version"`
	Config     PredicateConfig `json:"config"`
	Generation int             `json:"generation"`
	Proofs     int             `json:"proofs"`
	Rejected   int             `json:"rejected"`
	Attributes []snapAttribute `json:"attributes"`
	Predicates []snapPredicate `json:"predicates"`
	Rules      []ruleRecord    `json:"rules"`
}

// AttributePredicateDag owns the attribute graph, derivation rules and proof
// issuance. Every exported method is safe for concurrent use.
type AttributePredicateDag struct {
	cfg PredicateConfig
	mu  sync.Mutex

	// kind is the shared attribute/predicate namespace.
	kind map[string]nodeKind

	// Attribute values and registration order.
	attrValues map[string]string
	attrOrder  []string

	// Predicate set and registration order.
	predSet   map[string]struct{}
	predOrder []string

	// Rules in global registration order. rulesByPred preserves per-target
	// registration order; ruleKeys maps target plus canonical source set to
	// the rule index inside rules.
	rules       []ruleRecord
	rulesByPred map[string][]int
	ruleKeys    map[string]map[string]int

	generation int
	proofs     int
	rejected   int
}

// NewAttributePredicateDag builds an empty graph with the given bounds.
func NewAttributePredicateDag(cfg PredicateConfig) *AttributePredicateDag {
	return &AttributePredicateDag{
		cfg:         cfg,
		kind:        make(map[string]nodeKind),
		attrValues:  make(map[string]string),
		predSet:     make(map[string]struct{}),
		rulesByPred: make(map[string][]int),
		ruleKeys:    make(map[string]map[string]int),
	}
}

// Config returns the configuration the graph was built with.
func (d *AttributePredicateDag) Config() PredicateConfig {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg
}

func isBlankName(name string) bool {
	return strings.TrimSpace(name) == ""
}

// canonicalSourceKey makes rule identity independent of source ordering.
func canonicalSourceKey(sources []string) string {
	ordered := append([]string(nil), sources...)
	sort.Strings(ordered)
	return strings.Join(ordered, "\x00")
}

// AddAttribute registers one attribute together with its original value.
func (d *AttributePredicateDag) AddAttribute(name, value string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if isBlankName(name) || value == "" {
		return ErrInvalidRequest
	}
	if _, exists := d.kind[name]; exists {
		return ErrNodeExists
	}
	if d.cfg.MaxAttributes > 0 && len(d.attrOrder) >= d.cfg.MaxAttributes {
		return ErrAttributeBudget
	}

	d.kind[name] = kindAttribute
	d.attrValues[name] = value
	d.attrOrder = append(d.attrOrder, name)
	d.generation++
	return nil
}

// AddPredicate registers one predicate node.
func (d *AttributePredicateDag) AddPredicate(name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if isBlankName(name) {
		return ErrInvalidRequest
	}
	if _, exists := d.kind[name]; exists {
		return ErrNodeExists
	}
	if d.cfg.MaxPredicates > 0 && len(d.predOrder) >= d.cfg.MaxPredicates {
		return ErrPredicateBudget
	}

	d.kind[name] = kindPredicate
	d.predSet[name] = struct{}{}
	d.predOrder = append(d.predOrder, name)
	d.generation++
	return nil
}

// AddRule registers one derivation rule: the predicate holds when every
// source holds. Re-registering the same source set in any order is a
// successful no-op that neither adds a rule nor advances the generation.
func (d *AttributePredicateDag) AddRule(predicate string, sources []string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.kind[predicate] != kindPredicate {
		return ErrPredicateNotFound
	}
	if len(sources) == 0 {
		return ErrInvalidRequest
	}
	for _, source := range sources {
		if _, exists := d.kind[source]; !exists {
			return ErrNodeNotFound
		}
	}

	key := canonicalSourceKey(sources)
	if byKey := d.ruleKeys[predicate]; byKey != nil {
		if _, exists := byKey[key]; exists {
			return nil
		}
	}

	index := len(d.rules)
	d.rules = append(d.rules, ruleRecord{
		Seq:     index + 1,
		Target:  predicate,
		Sources: append([]string(nil), sources...),
	})
	d.rulesByPred[predicate] = append(d.rulesByPred[predicate], index)
	if d.ruleKeys[predicate] == nil {
		d.ruleKeys[predicate] = make(map[string]int)
	}
	d.ruleKeys[predicate][key] = index
	d.generation++
	return nil
}

// cycleExistsLocked reports whether the predicate derivation union graph
// contains a directed cycle. Attribute nodes are leaves and never participate
// in cycles.
func (d *AttributePredicateDag) cycleExistsLocked() bool {
	const (
		unvisited = 0
		onStack   = 1
		finished  = 2
	)
	color := make(map[string]int, len(d.predOrder))

	var visit func(string) bool
	visit = func(name string) bool {
		switch color[name] {
		case onStack:
			return true
		case finished:
			return false
		}
		color[name] = onStack

		for _, ruleIndex := range d.rulesByPred[name] {
			rule := d.rules[ruleIndex]
			for _, source := range rule.Sources {
				if d.kind[source] == kindPredicate && visit(source) {
					return true
				}
			}
		}

		color[name] = finished
		return false
	}

	for _, name := range d.predOrder {
		if color[name] == unvisited && visit(name) {
			return true
		}
	}
	return false
}

// Validate reports a cycle in the derivation graph.
func (d *AttributePredicateDag) Validate() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cycleExistsLocked() {
		return ErrDerivationCycle
	}
	return nil
}

type derivation struct {
	ruleIndex  int
	attributes []string
	cost       int
}

// planPredicateLocked selects the minimum-attribute rule for one predicate
// and recursively expands its predicate sources. The graph is acyclic when
// this is called. Equal attribute counts resolve to the earliest registered
// rule because rules are scanned in registration order and only a strictly
// smaller cost replaces the current best.
func (d *AttributePredicateDag) planPredicateLocked(predicate string, memo map[string]*derivation) (*derivation, error) {
	if cached, ok := memo[predicate]; ok {
		return cached, nil
	}

	ruleIndexes := d.rulesByPred[predicate]
	if len(ruleIndexes) == 0 {
		return nil, ErrNoDerivation
	}

	var best *derivation
	for _, ruleIndex := range ruleIndexes {
		rule := d.rules[ruleIndex]
		attributeSet := make(map[string]struct{})

		for _, source := range rule.Sources {
			switch d.kind[source] {
			case kindAttribute:
				attributeSet[source] = struct{}{}
			case kindPredicate:
				sub, err := d.planPredicateLocked(source, memo)
				if err != nil {
					return nil, err
				}
				for _, attribute := range sub.attributes {
					attributeSet[attribute] = struct{}{}
				}
			default:
				return nil, ErrNodeNotFound
			}
		}

		attributes := make([]string, 0, len(attributeSet))
		for attribute := range attributeSet {
			attributes = append(attributes, attribute)
		}
		sort.Strings(attributes)

		candidate := &derivation{ruleIndex: ruleIndex, attributes: attributes, cost: len(attributes)}
		if best == nil || candidate.cost < best.cost {
			best = candidate
		}
	}

	memo[predicate] = best
	return best, nil
}

type requestPlan struct {
	unique   []string
	claims   []PredicateClaim
	coverage []string
}

// buildPlanLocked validates the request, rejects a cyclic graph for the whole
// request and computes the minimal union coverage plus one claim per unique
// requested predicate in first-appearance order.
func (d *AttributePredicateDag) buildPlanLocked(request []string) (requestPlan, error) {
	if len(request) == 0 {
		return requestPlan{}, ErrInvalidRequest
	}

	unique := make([]string, 0, len(request))
	seen := make(map[string]struct{}, len(request))
	for _, predicate := range request {
		if _, duplicate := seen[predicate]; duplicate {
			continue
		}
		seen[predicate] = struct{}{}
		unique = append(unique, predicate)
	}

	for _, predicate := range unique {
		if d.kind[predicate] != kindPredicate {
			return requestPlan{}, ErrPredicateNotFound
		}
	}

	if d.cycleExistsLocked() {
		return requestPlan{}, ErrDerivationCycle
	}

	memo := make(map[string]*derivation)
	claims := make([]PredicateClaim, 0, len(unique))
	coverageSet := make(map[string]struct{})

	for _, predicate := range unique {
		chosen, err := d.planPredicateLocked(predicate, memo)
		if err != nil {
			return requestPlan{}, err
		}
		rule := d.rules[chosen.ruleIndex]

		claims = append(claims, PredicateClaim{
			Predicate:  predicate,
			Sources:    append([]string(nil), rule.Sources...),
			Attributes: append([]string(nil), chosen.attributes...),
		})
		for _, attribute := range chosen.attributes {
			coverageSet[attribute] = struct{}{}
		}
	}

	coverage := make([]string, 0, len(coverageSet))
	for attribute := range coverageSet {
		coverage = append(coverage, attribute)
	}
	sort.Strings(coverage)

	return requestPlan{unique: unique, claims: claims, coverage: coverage}, nil
}

// Coverage computes the minimal attribute set of a predicate request without
// issuing a proof or touching issuance counters.
func (d *AttributePredicateDag) Coverage(predicates []string) (PredicateCoverage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	plan, err := d.buildPlanLocked(predicates)
	if err != nil {
		return PredicateCoverage{}, err
	}
	return PredicateCoverage{
		Predicates: append([]string(nil), plan.unique...),
		Attributes: append([]string(nil), plan.coverage...),
	}, nil
}

// commitmentDigest derives a one-way commitment over the attribute name and
// its original value. The raw value never appears in any proof field.
func commitmentDigest(name, value string) string {
	hasher := sha256.New()
	hasher.Write([]byte("attribute-predicate-dag/commitment/v1\n"))
	hasher.Write([]byte(name))
	hasher.Write([]byte{0})
	hasher.Write([]byte(value))
	return hex.EncodeToString(hasher.Sum(nil))
}

// Issue computes the minimal attribute set and issues the corresponding
// proof. A failed request leaves the graph unchanged and counts one rejection.
func (d *AttributePredicateDag) Issue(predicates []string) (PredicateProof, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	plan, err := d.buildPlanLocked(predicates)
	if err != nil {
		d.rejected++
		return PredicateProof{}, err
	}

	commitments := make([]Commitment, 0, len(plan.coverage))
	for _, attribute := range plan.coverage {
		commitments = append(commitments, Commitment{
			Attribute: attribute,
			Digest:    commitmentDigest(attribute, d.attrValues[attribute]),
		})
	}

	proof := PredicateProof{
		Requested:   append([]string(nil), predicates...),
		Coverage:    append([]string(nil), plan.coverage...),
		Commitments: commitments,
		Claims:      plan.claims,
		Generation:  d.generation,
	}
	d.proofs++
	return proof, nil
}

// GraphGeneration returns the generation of the derivation graph.
func (d *AttributePredicateDag) GraphGeneration() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.generation
}

// Stats reports graph size and proof counters.
func (d *AttributePredicateDag) Stats() PredicateStats {
	d.mu.Lock()
	defer d.mu.Unlock()
	return PredicateStats{
		Attributes: len(d.attrOrder),
		Predicates: len(d.predOrder),
		Rules:      len(d.rules),
		Proofs:     d.proofs,
		Rejected:   d.rejected,
		Generation: d.generation,
	}
}

// Snapshot exports attributes with their original values, predicates, rules in
// registration order, the graph generation and the issuance counters.
func (d *AttributePredicateDag) Snapshot() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	snap := snapshotPayload{
		Format:     snapshotFormat,
		Version:    snapshotVersion,
		Config:     d.cfg,
		Generation: d.generation,
		Proofs:     d.proofs,
		Rejected:   d.rejected,
		Attributes: make([]snapAttribute, 0, len(d.attrOrder)),
		Predicates: make([]snapPredicate, 0, len(d.predOrder)),
		Rules:      make([]ruleRecord, 0, len(d.rules)),
	}
	for _, name := range d.attrOrder {
		snap.Attributes = append(snap.Attributes, snapAttribute{Name: name, Value: d.attrValues[name]})
	}
	for _, name := range d.predOrder {
		snap.Predicates = append(snap.Predicates, snapPredicate{Name: name})
	}
	for _, rule := range d.rules {
		snap.Rules = append(snap.Rules, ruleRecord{
			Seq:     rule.Seq,
			Target:  rule.Target,
			Sources: append([]string(nil), rule.Sources...),
		})
	}

	return json.Marshal(snap)
}

func decodeSnapshot(data []byte) (*snapshotPayload, error) {
	if len(data) == 0 {
		return nil, ErrSnapshotInvalid
	}

	var snap snapshotPayload
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&snap); err != nil {
		return nil, ErrSnapshotInvalid
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, ErrSnapshotInvalid
	}

	if snap.Format != snapshotFormat || snap.Version != snapshotVersion {
		return nil, ErrSnapshotInvalid
	}
	if snap.Generation < 0 || snap.Proofs < 0 || snap.Rejected < 0 {
		return nil, ErrSnapshotInvalid
	}

	names := make(map[string]nodeKind, len(snap.Attributes)+len(snap.Predicates))
	for _, attribute := range snap.Attributes {
		if isBlankName(attribute.Name) || attribute.Value == "" {
			return nil, ErrSnapshotInvalid
		}
		if _, exists := names[attribute.Name]; exists {
			return nil, ErrSnapshotInvalid
		}
		names[attribute.Name] = kindAttribute
	}
	for _, predicate := range snap.Predicates {
		if isBlankName(predicate.Name) {
			return nil, ErrSnapshotInvalid
		}
		if _, exists := names[predicate.Name]; exists {
			return nil, ErrSnapshotInvalid
		}
		names[predicate.Name] = kindPredicate
	}

	seenRuleKeys := make(map[string]map[string]struct{})
	for _, rule := range snap.Rules {
		if names[rule.Target] != kindPredicate {
			return nil, ErrSnapshotInvalid
		}
		if len(rule.Sources) == 0 {
			return nil, ErrSnapshotInvalid
		}
		for _, source := range rule.Sources {
			if _, exists := names[source]; !exists {
				return nil, ErrSnapshotInvalid
			}
		}
		key := canonicalSourceKey(rule.Sources)
		if seenRuleKeys[rule.Target] == nil {
			seenRuleKeys[rule.Target] = make(map[string]struct{})
		}
		if _, duplicate := seenRuleKeys[rule.Target][key]; duplicate {
			return nil, ErrSnapshotInvalid
		}
		seenRuleKeys[rule.Target][key] = struct{}{}
	}

	return &snap, nil
}

// Restore replaces the whole graph state from a snapshot. A nil, empty or
// unrecognized payload returns ErrSnapshotInvalid and leaves the current
// state unchanged.
func (d *AttributePredicateDag) Restore(data []byte) error {
	snap, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	d.cfg = snap.Config
	d.kind = make(map[string]nodeKind, len(snap.Attributes)+len(snap.Predicates))
	d.attrValues = make(map[string]string, len(snap.Attributes))
	d.attrOrder = make([]string, 0, len(snap.Attributes))
	for _, attribute := range snap.Attributes {
		d.kind[attribute.Name] = kindAttribute
		d.attrValues[attribute.Name] = attribute.Value
		d.attrOrder = append(d.attrOrder, attribute.Name)
	}

	d.predSet = make(map[string]struct{}, len(snap.Predicates))
	d.predOrder = make([]string, 0, len(snap.Predicates))
	for _, predicate := range snap.Predicates {
		d.kind[predicate.Name] = kindPredicate
		d.predSet[predicate.Name] = struct{}{}
		d.predOrder = append(d.predOrder, predicate.Name)
	}

	d.rules = make([]ruleRecord, 0, len(snap.Rules))
	d.rulesByPred = make(map[string][]int)
	d.ruleKeys = make(map[string]map[string]int)
	for index, rule := range snap.Rules {
		d.rules = append(d.rules, ruleRecord{
			Seq:     index + 1,
			Target:  rule.Target,
			Sources: append([]string(nil), rule.Sources...),
		})
		d.rulesByPred[rule.Target] = append(d.rulesByPred[rule.Target], index)
		if d.ruleKeys[rule.Target] == nil {
			d.ruleKeys[rule.Target] = make(map[string]int)
		}
		d.ruleKeys[rule.Target][canonicalSourceKey(rule.Sources)] = index
	}

	d.generation = snap.Generation
	d.proofs = snap.Proofs
	d.rejected = snap.Rejected
	return nil
}
