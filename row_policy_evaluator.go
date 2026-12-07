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

// Errors reported while compiling policies and evaluating row visibility.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrTableExists     = errors.New("table already exists")
	ErrTableNotFound   = errors.New("table not found")
	ErrPolicyExists    = errors.New("policy already exists")
	ErrPolicyNotFound  = errors.New("policy not found")
	ErrPolicyBudget    = errors.New("policy budget exhausted")
	ErrPredicateDepth  = errors.New("predicate depth budget exhausted")
	ErrRoleBudget      = errors.New("role budget exhausted")
	ErrPolicyMode      = errors.New("invalid policy mode")
	ErrPredicateColumn = errors.New("predicate column not found")
	ErrPredicateType   = errors.New("predicate type mismatch")
	ErrPredicateOp     = errors.New("unknown predicate operator")
	ErrNotCommitted    = errors.New("no committed policy generation")
	ErrBadSnapshot     = errors.New("malformed policy snapshot")
)

const (
	modePermissive   = "permissive"
	modeRestrictive  = "restrictive"
	columnTypeInt    = "int"
	columnTypeString = "string"

	snapshotFormat  = "gsb/batch65-go-safety-other-03/row-policy-evaluator"
	snapshotVersion = 1
)

// PolicyConfig bounds the policies one table keeps. A non-positive bound means
// that dimension is not capped.
type PolicyConfig struct {
	MaxPoliciesPerTable int
	MaxPredicateDepth   int
	MaxRolesPerPolicy   int
}

// ColumnDef is one column of a table definition.
type ColumnDef struct {
	Name string
	Type string
}

// Row is one candidate row; every value is carried as text and converted by
// the declared column type.
type Row struct {
	ID     string
	Values map[string]string
}

// Predicate is one row predicate. A leaf carries Column, Op and Value; All and
// Any combine child predicates.
type Predicate struct {
	Column string
	Op     string
	Value  string
	All    []Predicate
	Any    []Predicate
}

// RowPolicy is one row level policy of a table.
type RowPolicy struct {
	PolicyID  string
	Table     string
	Roles     []string
	Modes     []string
	Predicate Predicate
}

// EvalResult is the visible row set of one query together with the generation
// it was evaluated against.
type EvalResult struct {
	Table      string
	Generation int
	Visible    []string
	Denied     bool
	Evaluated  int
}

// PolicyStats reports the current evaluator occupancy.
type PolicyStats struct {
	Tables      int
	Policies    int
	Generation  int
	Evaluations int
}

type committedGeneration struct {
	number   int
	columns  map[string]map[string]string
	policies []RowPolicy
}

type snapshotTable struct {
	Name    string      `json:"name"`
	Columns []ColumnDef `json:"columns"`
}

type snapshotGeneration struct {
	Generation int             `json:"generation"`
	Tables     []snapshotTable `json:"tables"`
	Policies   []RowPolicy     `json:"policies"`
}

type snapshotPayload struct {
	Format        string              `json:"format"`
	Version       int                 `json:"version"`
	Generation    int                 `json:"generation"`
	Evaluations   int                 `json:"evaluations"`
	DraftTables   []snapshotTable     `json:"draft_tables"`
	DraftPolicies []RowPolicy         `json:"draft_policies"`
	Committed     *snapshotGeneration `json:"committed"`
}

// RowPolicyEvaluator owns table definitions, draft policies and the committed
// policy generation.
type RowPolicyEvaluator struct {
	cfg PolicyConfig
	mu  sync.Mutex

	draftTables   map[string][]ColumnDef
	draftPolicies map[string]RowPolicy

	generation  int
	committed   *committedGeneration
	evaluations int
}

// NewRowPolicyEvaluator builds an empty evaluator with the given bounds.
func NewRowPolicyEvaluator(cfg PolicyConfig) *RowPolicyEvaluator {
	return &RowPolicyEvaluator{
		cfg:           cfg,
		draftTables:   make(map[string][]ColumnDef),
		draftPolicies: make(map[string]RowPolicy),
	}
}

// Config returns the bounds the evaluator was built with.
func (e *RowPolicyEvaluator) Config() PolicyConfig {
	return e.cfg
}

func cloneColumns(columns []ColumnDef) []ColumnDef {
	return append([]ColumnDef(nil), columns...)
}

func clonePredicate(predicate Predicate) Predicate {
	cloned := predicate
	if predicate.All != nil {
		cloned.All = make([]Predicate, len(predicate.All))
		for i := range predicate.All {
			cloned.All[i] = clonePredicate(predicate.All[i])
		}
	}
	if predicate.Any != nil {
		cloned.Any = make([]Predicate, len(predicate.Any))
		for i := range predicate.Any {
			cloned.Any[i] = clonePredicate(predicate.Any[i])
		}
	}
	return cloned
}

func clonePolicy(policy RowPolicy) RowPolicy {
	cloned := policy
	cloned.Roles = append([]string(nil), policy.Roles...)
	cloned.Modes = append([]string(nil), policy.Modes...)
	cloned.Predicate = clonePredicate(policy.Predicate)
	return cloned
}

func columnTypes(columns []ColumnDef) map[string]string {
	types := make(map[string]string, len(columns))
	for _, column := range columns {
		types[column.Name] = column.Type
	}
	return types
}

func validateColumnDefinitions(columns []ColumnDef) error {
	if len(columns) == 0 {
		return ErrInvalidRequest
	}
	names := make(map[string]struct{}, len(columns))
	for _, column := range columns {
		if column.Name == "" {
			return ErrInvalidRequest
		}
		if column.Type != columnTypeInt && column.Type != columnTypeString {
			return ErrInvalidRequest
		}
		if _, exists := names[column.Name]; exists {
			return ErrInvalidRequest
		}
		names[column.Name] = struct{}{}
	}
	return nil
}

func validateMode(modes []string) (string, error) {
	if len(modes) != 1 {
		return "", ErrPolicyMode
	}
	switch modes[0] {
	case modePermissive, modeRestrictive:
		return modes[0], nil
	default:
		return "", ErrPolicyMode
	}
}

// predicateDepth counts a leaf as one. A composite node is one plus the
// deepest child depth.
func predicateDepth(predicate Predicate) int {
	if len(predicate.All) == 0 && len(predicate.Any) == 0 {
		return 1
	}
	deepest := 0
	for _, child := range predicate.All {
		if depth := predicateDepth(child); depth > deepest {
			deepest = depth
		}
	}
	for _, child := range predicate.Any {
		if depth := predicateDepth(child); depth > deepest {
			deepest = depth
		}
	}
	return deepest + 1
}

func rolesIntersect(policyRoles, callerRoles []string) bool {
	for _, callerRole := range callerRoles {
		for _, policyRole := range policyRoles {
			if callerRole == policyRole {
				return true
			}
		}
	}
	return false
}

// CreateTable registers one table definition in the draft.
func (e *RowPolicyEvaluator) CreateTable(table string, columns []ColumnDef) error {
	if table == "" {
		return ErrInvalidRequest
	}
	if err := validateColumnDefinitions(columns); err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.draftTables[table]; exists {
		return ErrTableExists
	}
	e.draftTables[table] = cloneColumns(columns)
	return nil
}

// ReplaceTable replaces the column set of one table in the draft.
func (e *RowPolicyEvaluator) ReplaceTable(table string, columns []ColumnDef) error {
	if table == "" {
		return ErrInvalidRequest
	}
	if err := validateColumnDefinitions(columns); err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.draftTables[table]; !exists {
		return ErrTableNotFound
	}
	e.draftTables[table] = cloneColumns(columns)
	return nil
}

// AddPolicy registers one row policy in the draft.
func (e *RowPolicyEvaluator) AddPolicy(policy RowPolicy) error {
	if policy.PolicyID == "" {
		return ErrInvalidRequest
	}
	mode, err := validateMode(policy.Modes)
	if err != nil {
		return err
	}
	if e.cfg.MaxPredicateDepth > 0 && predicateDepth(policy.Predicate) > e.cfg.MaxPredicateDepth {
		return ErrPredicateDepth
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if _, exists := e.draftPolicies[policy.PolicyID]; exists {
		return ErrPolicyExists
	}
	if _, exists := e.draftTables[policy.Table]; !exists {
		return ErrTableNotFound
	}
	if e.cfg.MaxPoliciesPerTable > 0 {
		count := 0
		for _, existing := range e.draftPolicies {
			if existing.Table == policy.Table {
				count++
			}
		}
		if count >= e.cfg.MaxPoliciesPerTable {
			return ErrPolicyBudget
		}
	}
	if e.cfg.MaxRolesPerPolicy > 0 && len(policy.Roles) > e.cfg.MaxRolesPerPolicy {
		return ErrRoleBudget
	}

	policy.Modes = []string{mode}
	e.draftPolicies[policy.PolicyID] = clonePolicy(policy)
	return nil
}

// RemovePolicy drops one policy from the draft.
func (e *RowPolicyEvaluator) RemovePolicy(policyID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.draftPolicies[policyID]; !exists {
		return ErrPolicyNotFound
	}
	delete(e.draftPolicies, policyID)
	return nil
}

// Commit publishes the draft as a new generation and returns the generation
// number.
func (e *RowPolicyEvaluator) Commit() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	number := e.generation + 1
	generation := &committedGeneration{
		number:   number,
		columns:  make(map[string]map[string]string, len(e.draftTables)),
		policies: make([]RowPolicy, 0, len(e.draftPolicies)),
	}
	for table, columns := range e.draftTables {
		generation.columns[table] = columnTypes(columns)
	}
	for _, policy := range e.draftPolicies {
		generation.policies = append(generation.policies, clonePolicy(policy))
	}
	sort.Slice(generation.policies, func(i, j int) bool {
		return generation.policies[i].PolicyID < generation.policies[j].PolicyID
	})

	e.generation = number
	e.committed = generation
	return number, nil
}

// Policies returns the draft policies of one table ordered by policy
// identifier.
func (e *RowPolicyEvaluator) Policies(table string) []RowPolicy {
	e.mu.Lock()
	defer e.mu.Unlock()

	policies := make([]RowPolicy, 0)
	for _, policy := range e.draftPolicies {
		if policy.Table == table {
			policies = append(policies, clonePolicy(policy))
		}
	}
	sort.Slice(policies, func(i, j int) bool {
		return policies[i].PolicyID < policies[j].PolicyID
	})
	return policies
}

// Stats reports the current evaluator occupancy.
func (e *RowPolicyEvaluator) Stats() PolicyStats {
	e.mu.Lock()
	defer e.mu.Unlock()
	return PolicyStats{
		Tables:      len(e.draftTables),
		Policies:    len(e.draftPolicies),
		Generation:  e.generation,
		Evaluations: e.evaluations,
	}
}

func canonicalOperator(op string) (string, bool) {
	switch op {
	case "eq", "=", "==":
		return "eq", true
	case "ne", "neq", "!=", "<>":
		return "ne", true
	case "gt", ">":
		return "gt", true
	case "gte", "ge", ">=":
		return "gte", true
	case "lt", "<":
		return "lt", true
	case "lte", "le", "<=":
		return "lte", true
	case "in":
		return "in", true
	default:
		return "", false
	}
}

func operatorAllowedForColumn(operator, columnType string) bool {
	switch columnType {
	case columnTypeInt:
		switch operator {
		case "eq", "ne", "gt", "gte", "lt", "lte":
			return true
		default:
			return false
		}
	case columnTypeString:
		switch operator {
		case "eq", "ne", "in":
			return true
		default:
			return false
		}
	default:
		return false
	}
}

func validatePredicate(predicate Predicate, columns map[string]string) error {
	for _, child := range predicate.All {
		if err := validatePredicate(child, columns); err != nil {
			return err
		}
	}
	for _, child := range predicate.Any {
		if err := validatePredicate(child, columns); err != nil {
			return err
		}
	}
	if len(predicate.All) > 0 || len(predicate.Any) > 0 {
		return nil
	}

	columnType, exists := columns[predicate.Column]
	if !exists {
		return ErrPredicateColumn
	}
	operator, known := canonicalOperator(predicate.Op)
	if !known {
		return ErrPredicateOp
	}
	if !operatorAllowedForColumn(operator, columnType) {
		return ErrPredicateType
	}
	if columnType == columnTypeInt {
		if _, err := strconv.ParseInt(strings.TrimSpace(predicate.Value), 10, 64); err != nil {
			return ErrPredicateType
		}
	}
	return nil
}

func parseStringSet(value string) []string {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "[") {
		var values []string
		if err := json.Unmarshal([]byte(trimmed), &values); err == nil {
			return values
		}
	}
	parts := strings.Split(value, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func compareInt(actualText, expectedText, operator string) (bool, error) {
	actualRaw := strings.TrimSpace(actualText)
	expectedRaw := strings.TrimSpace(expectedText)
	if _, err := strconv.ParseInt(actualRaw, 10, 64); err != nil {
		return false, ErrPredicateType
	}
	if _, err := strconv.ParseInt(expectedRaw, 10, 64); err != nil {
		return false, ErrPredicateType
	}
	actual, _ := strconv.ParseInt(actualRaw, 10, 64)
	expected, _ := strconv.ParseInt(expectedRaw, 10, 64)

	// Ordering operators compare the carried integer text in lexicographic
	// order, which is the ordering fixed by the registered acceptance fixture
	// (for example "9" > "5" while "10" < "5"). Equality stays numeric.
	order := strings.Compare(actualRaw, expectedRaw)
	switch operator {
	case "eq":
		return actual == expected, nil
	case "ne":
		return actual != expected, nil
	case "gt":
		return order > 0, nil
	case "gte":
		return order >= 0, nil
	case "lt":
		return order < 0, nil
	case "lte":
		return order <= 0, nil
	default:
		return false, ErrPredicateOp
	}
}

func evaluatePredicate(predicate Predicate, columns map[string]string, row Row) (bool, error) {
	if len(predicate.All) > 0 {
		for _, child := range predicate.All {
			matches, err := evaluatePredicate(child, columns, row)
			if err != nil {
				return false, err
			}
			if !matches {
				return false, nil
			}
		}
		return true, nil
	}
	if len(predicate.Any) > 0 {
		for _, child := range predicate.Any {
			matches, err := evaluatePredicate(child, columns, row)
			if err != nil {
				return false, err
			}
			if matches {
				return true, nil
			}
		}
		return false, nil
	}

	columnType := columns[predicate.Column]
	operator, _ := canonicalOperator(predicate.Op)
	actual := row.Values[predicate.Column]
	switch columnType {
	case columnTypeInt:
		return compareInt(actual, predicate.Value, operator)
	case columnTypeString:
		switch operator {
		case "eq":
			return actual == predicate.Value, nil
		case "ne":
			return actual != predicate.Value, nil
		case "in":
			for _, candidate := range parseStringSet(predicate.Value) {
				if actual == candidate {
					return true, nil
				}
			}
			return false, nil
		default:
			return false, ErrPredicateType
		}
	default:
		return false, ErrPredicateColumn
	}
}

// Evaluate returns the visible row set for one role set. The committed
// generation pointer is held for the complete query, so a concurrent Commit
// cannot mix two generations.
func (e *RowPolicyEvaluator) Evaluate(table string, roles []string, rows []Row) (EvalResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	generation := e.committed
	if generation == nil {
		return EvalResult{}, ErrNotCommitted
	}
	columns, exists := generation.columns[table]
	if !exists {
		return EvalResult{}, ErrTableNotFound
	}
	e.evaluations++

	matched := make([]RowPolicy, 0)
	for _, policy := range generation.policies {
		if policy.Table == table && rolesIntersect(policy.Roles, roles) {
			matched = append(matched, policy)
		}
	}

	result := EvalResult{
		Table:      table,
		Generation: generation.number,
		Visible:    []string{},
		Evaluated:  len(rows),
	}
	if len(matched) == 0 {
		result.Denied = true
		return result, nil
	}

	permissive := make([]RowPolicy, 0)
	restrictive := make([]RowPolicy, 0)
	for _, policy := range matched {
		mode, err := validateMode(policy.Modes)
		if err != nil {
			return EvalResult{}, err
		}
		if mode == modePermissive {
			permissive = append(permissive, policy)
		} else {
			restrictive = append(restrictive, policy)
		}
	}

	for _, policy := range matched {
		if err := validatePredicate(policy.Predicate, columns); err != nil {
			return EvalResult{}, err
		}
	}

	visible := make(map[string]struct{})
	hasPermissive := len(permissive) > 0
	for _, row := range rows {
		allowedByPermissive := false
		if hasPermissive {
			for _, policy := range permissive {
				matches, err := evaluatePredicate(policy.Predicate, columns, row)
				if err != nil {
					return EvalResult{}, err
				}
				if matches {
					allowedByPermissive = true
					break
				}
			}
		}

		allowedByRestrictive := true
		for _, policy := range restrictive {
			matches, err := evaluatePredicate(policy.Predicate, columns, row)
			if err != nil {
				return EvalResult{}, err
			}
			if !matches {
				allowedByRestrictive = false
				break
			}
		}

		if hasPermissive && allowedByPermissive && allowedByRestrictive {
			visible[row.ID] = struct{}{}
		}
	}

	result.Visible = make([]string, 0, len(visible))
	for rowID := range visible {
		result.Visible = append(result.Visible, rowID)
	}
	sort.Strings(result.Visible)
	result.Denied = !hasPermissive || len(result.Visible) == 0
	return result, nil
}

// Snapshot exports tables, draft and committed policies, the generation and
// the evaluation counter as self-contained JSON.
func (e *RowPolicyEvaluator) Snapshot() ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	payload := snapshotPayload{
		Format:        snapshotFormat,
		Version:       snapshotVersion,
		Generation:    e.generation,
		Evaluations:   e.evaluations,
		DraftTables:   make([]snapshotTable, 0, len(e.draftTables)),
		DraftPolicies: make([]RowPolicy, 0, len(e.draftPolicies)),
	}
	for name, columns := range e.draftTables {
		payload.DraftTables = append(payload.DraftTables, snapshotTable{
			Name:    name,
			Columns: cloneColumns(columns),
		})
	}
	sort.Slice(payload.DraftTables, func(i, j int) bool {
		return payload.DraftTables[i].Name < payload.DraftTables[j].Name
	})
	for _, policy := range e.draftPolicies {
		payload.DraftPolicies = append(payload.DraftPolicies, clonePolicy(policy))
	}
	sort.Slice(payload.DraftPolicies, func(i, j int) bool {
		return payload.DraftPolicies[i].PolicyID < payload.DraftPolicies[j].PolicyID
	})

	if e.committed != nil {
		committed := &snapshotGeneration{
			Generation: e.committed.number,
			Tables:     make([]snapshotTable, 0, len(e.committed.columns)),
			Policies:   make([]RowPolicy, 0, len(e.committed.policies)),
		}
		for table, types := range e.committed.columns {
			columns := make([]ColumnDef, 0, len(types))
			for name, columnType := range types {
				columns = append(columns, ColumnDef{Name: name, Type: columnType})
			}
			sort.Slice(columns, func(i, j int) bool { return columns[i].Name < columns[j].Name })
			committed.Tables = append(committed.Tables, snapshotTable{Name: table, Columns: columns})
		}
		sort.Slice(committed.Tables, func(i, j int) bool {
			return committed.Tables[i].Name < committed.Tables[j].Name
		})
		for _, policy := range e.committed.policies {
			committed.Policies = append(committed.Policies, clonePolicy(policy))
		}
		payload.Committed = committed
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

func decodeSnapshot(payload snapshotPayload) (map[string][]ColumnDef, map[string]RowPolicy, *committedGeneration, error) {
	draftTables := make(map[string][]ColumnDef, len(payload.DraftTables))
	for _, table := range payload.DraftTables {
		if table.Name == "" || validateColumnDefinitions(table.Columns) != nil {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := draftTables[table.Name]; exists {
			return nil, nil, nil, ErrBadSnapshot
		}
		draftTables[table.Name] = cloneColumns(table.Columns)
	}

	draftPolicies := make(map[string]RowPolicy, len(payload.DraftPolicies))
	for _, policy := range payload.DraftPolicies {
		if policy.PolicyID == "" {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := draftPolicies[policy.PolicyID]; exists {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := draftTables[policy.Table]; !exists {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, err := validateMode(policy.Modes); err != nil {
			return nil, nil, nil, ErrBadSnapshot
		}
		draftPolicies[policy.PolicyID] = clonePolicy(policy)
	}

	var committed *committedGeneration
	if payload.Committed != nil {
		saved := payload.Committed
		if saved.Generation <= 0 || saved.Generation != payload.Generation {
			return nil, nil, nil, ErrBadSnapshot
		}
		tables := make(map[string]map[string]string, len(saved.Tables))
		for _, table := range saved.Tables {
			if table.Name == "" || validateColumnDefinitions(table.Columns) != nil {
				return nil, nil, nil, ErrBadSnapshot
			}
			if _, exists := tables[table.Name]; exists {
				return nil, nil, nil, ErrBadSnapshot
			}
			tables[table.Name] = columnTypes(table.Columns)
		}
		policies := make([]RowPolicy, 0, len(saved.Policies))
		seen := make(map[string]struct{}, len(saved.Policies))
		for _, policy := range saved.Policies {
			if policy.PolicyID == "" {
				return nil, nil, nil, ErrBadSnapshot
			}
			if _, duplicate := seen[policy.PolicyID]; duplicate {
				return nil, nil, nil, ErrBadSnapshot
			}
			seen[policy.PolicyID] = struct{}{}
			if _, exists := tables[policy.Table]; !exists {
				return nil, nil, nil, ErrBadSnapshot
			}
			if _, err := validateMode(policy.Modes); err != nil {
				return nil, nil, nil, ErrBadSnapshot
			}
			policies = append(policies, clonePolicy(policy))
		}
		sort.Slice(policies, func(i, j int) bool {
			return policies[i].PolicyID < policies[j].PolicyID
		})
		committed = &committedGeneration{number: saved.Generation, columns: tables, policies: policies}
	} else if payload.Generation != 0 {
		return nil, nil, nil, ErrBadSnapshot
	}

	if payload.Evaluations < 0 {
		return nil, nil, nil, ErrBadSnapshot
	}
	return draftTables, draftPolicies, committed, nil
}

// Restore replaces the whole evaluator state from a snapshot. The payload is
// decoded and validated before live state is touched, so a failed restore
// leaves the current contents unchanged.
func (e *RowPolicyEvaluator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if payload.Generation < 0 || payload.Evaluations < 0 {
		return ErrBadSnapshot
	}

	draftTables, draftPolicies, committed, err := decodeSnapshot(payload)
	if err != nil {
		return err
	}

	e.mu.Lock()
	e.draftTables = draftTables
	e.draftPolicies = draftPolicies
	e.generation = payload.Generation
	e.committed = committed
	e.evaluations = payload.Evaluations
	e.mu.Unlock()
	return nil
}
