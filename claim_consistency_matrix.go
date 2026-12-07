package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while registering sources, claims and subjects and while
// evaluating the consistency matrix.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrSourceExists     = errors.New("source already exists")
	ErrSourceUnknown    = errors.New("source unknown")
	ErrClaimExists      = errors.New("claim already registered")
	ErrClaimUnknown     = errors.New("claim unknown")
	ErrSubjectExists    = errors.New("subject already registered")
	ErrSubjectUnknown   = errors.New("subject unknown")
	ErrClaimMalformed   = errors.New("claim value malformed")
	ErrClaimBudget      = errors.New("claim budget exhausted")
	ErrAuthorityMissing = errors.New("claim authority missing")
	ErrBadSnapshot      = errors.New("malformed claim matrix snapshot")
)

var errSnapshotShape = errors.New("claim matrix snapshot has invalid shape")

// ClaimKind is the declared value type of one claim.
type ClaimKind string

const (
	ClaimKindString ClaimKind = "string"
	ClaimKindBool   ClaimKind = "bool"
	ClaimKindInt    ClaimKind = "int"
	ClaimKindList   ClaimKind = "list"
)

// ClaimMatrixConfig bounds the number of claims one subject may carry. A
// non-positive value means no bound.
type ClaimMatrixConfig struct {
	MaxClaimsPerSubject int
}

// NormalizedClaim is one claim after normalization against its authority.
type NormalizedClaim struct {
	Name          string
	Kind          ClaimKind
	Value         string
	Sources       []string
	Authority     string
	Authoritative bool
}

// ClaimConflict records one non-authoritative value that disagrees with the
// authority value of the same claim.
type ClaimConflict struct {
	Name           string
	Authority      string
	AuthorityValue string
	Source         string
	SourceValue    string
}

// ClaimReport is the outcome of one consistency evaluation.
type ClaimReport struct {
	SubjectID string
	Accepted  bool
	Claims    []NormalizedClaim
	Conflicts []ClaimConflict
	Missing   []string
}

// ClaimStats reports registry and evaluation counters.
type ClaimStats struct {
	Sources       int
	Subjects      int
	Claims        int
	Submissions   int
	ConflictsSeen int
	Evaluations   int
}

// claimDef is the registered definition of one claim name.
type claimDef struct {
	Name      string    `json:"name"`
	Kind      ClaimKind `json:"kind"`
	Authority string    `json:"authority"`
}

const (
	snapshotMagic   = "gsb/batch65-go-safety-auth-17/claim-consistency-matrix"
	snapshotVersion = 1
)

// claimSnapshot is the on-disk/on-wire envelope for a full matrix export.
type claimSnapshot struct {
	Magic    string                                  `json:"magic"`
	Version  int                                     `json:"version"`
	Config   ClaimMatrixConfig                       `json:"config"`
	Sources  []string                                `json:"sources"`
	Subjects []string                                `json:"subjects"`
	Claims   []claimDef                              `json:"claims"`
	Values   map[string]map[string]map[string]string `json:"values"`
	Reports  map[string]ClaimReport                  `json:"reports"`
	Stats    ClaimStats                              `json:"stats"`
}

// ClaimConsistencyMatrix owns sources, claim definitions, subjects and the
// values submitted for each subject.
type ClaimConsistencyMatrix struct {
	cfg      ClaimMatrixConfig
	mu       sync.Mutex
	sources  map[string]struct{}
	subjects map[string]struct{}
	claims   map[string]*claimDef
	values   map[string]map[string]map[string]string
	reports  map[string]ClaimReport
	stats    ClaimStats
}

// NewClaimConsistencyMatrix builds an empty matrix with the given bound.
func NewClaimConsistencyMatrix(cfg ClaimMatrixConfig) *ClaimConsistencyMatrix {
	return &ClaimConsistencyMatrix{
		cfg:      cfg,
		sources:  make(map[string]struct{}),
		subjects: make(map[string]struct{}),
		claims:   make(map[string]*claimDef),
		values:   make(map[string]map[string]map[string]string),
		reports:  make(map[string]ClaimReport),
	}
}

// Config returns the bound the matrix was built with.
func (m *ClaimConsistencyMatrix) Config() ClaimMatrixConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// RegisterSource registers one claim source.
func (m *ClaimConsistencyMatrix) RegisterSource(sourceID string) error {
	id := strings.TrimSpace(sourceID)
	if id == "" {
		return ErrInvalidRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sources[id]; exists {
		return ErrSourceExists
	}
	m.sources[id] = struct{}{}
	return nil
}

// RegisterClaim registers one claim name, its value kind and one authoritative
// source. An empty authority is allowed but blocks evaluation.
func (m *ClaimConsistencyMatrix) RegisterClaim(name string, kind ClaimKind, authority string) error {
	claimName := strings.TrimSpace(name)
	if claimName == "" {
		return ErrInvalidRequest
	}
	if !validClaimKind(kind) {
		return ErrInvalidRequest
	}
	authorityID := strings.TrimSpace(authority)

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.claims[claimName]; exists {
		return ErrClaimExists
	}
	if authorityID != "" {
		if _, ok := m.sources[authorityID]; !ok {
			return ErrSourceUnknown
		}
	}
	m.claims[claimName] = &claimDef{
		Name:      claimName,
		Kind:      kind,
		Authority: authorityID,
	}
	return nil
}

// RegisterSubject registers one subject.
func (m *ClaimConsistencyMatrix) RegisterSubject(subjectID string) error {
	id := strings.TrimSpace(subjectID)
	if id == "" {
		return ErrInvalidRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.subjects[id]; exists {
		return ErrSubjectExists
	}
	m.subjects[id] = struct{}{}
	return nil
}

type submittedEntry struct {
	name  string
	value string
}

// Submit stores the claims one source reports for one subject. The whole batch
// is validated and either committed atomically or rejected without touching
// existing values.
func (m *ClaimConsistencyMatrix) Submit(subjectID, sourceID string, claims map[string]string) error {
	subject := strings.TrimSpace(subjectID)
	source := strings.TrimSpace(sourceID)

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.subjects[subject]; !ok {
		return ErrSubjectUnknown
	}
	if _, ok := m.sources[source]; !ok {
		return ErrSourceUnknown
	}
	if len(claims) == 0 {
		return ErrInvalidRequest
	}

	entries := make([]submittedEntry, 0, len(claims))
	for rawName, value := range claims {
		entries = append(entries, submittedEntry{name: strings.TrimSpace(rawName), value: value})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].name != entries[j].name {
			return entries[i].name < entries[j].name
		}
		return entries[i].value < entries[j].value
	})

	pending := make([]submittedEntry, 0, len(entries))
	newClaimNames := make(map[string]struct{})
	for _, entry := range entries {
		def, ok := m.claims[entry.name]
		if !ok {
			return ErrClaimUnknown
		}
		if _, err := normalizeValue(def.Kind, entry.value); err != nil {
			return err
		}
		if m.values[subject] == nil || m.values[subject][entry.name] == nil {
			newClaimNames[entry.name] = struct{}{}
		}
		pending = append(pending, entry)
	}

	if m.cfg.MaxClaimsPerSubject > 0 {
		existingClaims := len(m.values[subject])
		if existingClaims+len(newClaimNames) > m.cfg.MaxClaimsPerSubject {
			return ErrClaimBudget
		}
	}

	if m.values[subject] == nil {
		m.values[subject] = make(map[string]map[string]string)
	}
	for _, entry := range pending {
		if m.values[subject][entry.name] == nil {
			m.values[subject][entry.name] = make(map[string]string)
		}
		// Repeated submission of the same subject/source/claim overwrites the
		// previous raw value; different sources keep their own cell.
		m.values[subject][entry.name][source] = entry.value
	}
	m.stats.Submissions++
	return nil
}

// Evaluate normalizes every claim of one subject and compares the values of all
// sources against the authority value.
func (m *ClaimConsistencyMatrix) Evaluate(subjectID string) (ClaimReport, error) {
	subject := strings.TrimSpace(subjectID)

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.subjects[subject]; !ok {
		return ClaimReport{}, ErrSubjectUnknown
	}

	subjectClaims := m.values[subject]
	names := make([]string, 0, len(subjectClaims))
	for name := range subjectClaims {
		names = append(names, name)
	}
	sort.Strings(names)

	report := ClaimReport{SubjectID: subject, Accepted: true}

	for _, name := range names {
		def := m.claims[name]
		if def == nil {
			return ClaimReport{}, ErrClaimUnknown
		}
		if def.Authority == "" {
			return ClaimReport{}, ErrAuthorityMissing
		}

		bySource := subjectClaims[name]
		sources := make([]string, 0, len(bySource))
		for source := range bySource {
			sources = append(sources, source)
		}
		sort.Strings(sources)

		normalized := make(map[string]string, len(sources))
		for _, source := range sources {
			normalizedValue, err := normalizeValue(def.Kind, bySource[source])
			if err != nil {
				return ClaimReport{}, err
			}
			normalized[source] = normalizedValue
		}

		entry := NormalizedClaim{
			Name:      name,
			Kind:      def.Kind,
			Sources:   append([]string(nil), sources...),
			Authority: def.Authority,
		}

		authorityRaw, authorityProvided := bySource[def.Authority]
		if !authorityProvided {
			// The authority source did not report this claim: it is recorded
			// as missing and never compared against an empty value.
			report.Missing = append(report.Missing, name)
			entry.Authoritative = false
			report.Claims = append(report.Claims, entry)
			continue
		}

		entry.Value = normalized[def.Authority]
		entry.Authoritative = true
		report.Claims = append(report.Claims, entry)

		authorityNorm := normalized[def.Authority]
		for _, source := range sources {
			if source == def.Authority {
				continue
			}
			if normalized[source] != authorityNorm {
				authSide := conflictSide{source: def.Authority, raw: authorityRaw, norm: authorityNorm}
				otherSide := conflictSide{source: source, raw: bySource[source], norm: normalized[source]}
				authoritySide, sourceSide := orientConflictSides(authSide, otherSide)
				report.Conflicts = append(report.Conflicts, ClaimConflict{
					Name:           name,
					Authority:      authoritySide.source,
					AuthorityValue: authoritySide.raw,
					Source:         sourceSide.source,
					SourceValue:    sourceSide.raw,
				})
				report.Accepted = false
			}
		}
	}

	m.stats.Evaluations++
	m.stats.ConflictsSeen += len(report.Conflicts)
	m.reports[subject] = report
	return report, nil
}

// Lookup returns the last report produced for one subject.
func (m *ClaimConsistencyMatrix) Lookup(subjectID string) (ClaimReport, bool) {
	subject := strings.TrimSpace(subjectID)
	m.mu.Lock()
	defer m.mu.Unlock()
	report, ok := m.reports[subject]
	if !ok {
		return ClaimReport{}, false
	}
	return report, true
}

// SetAuthority replaces the authority source of one claim.
func (m *ClaimConsistencyMatrix) SetAuthority(name, sourceID string) error {
	claimName := strings.TrimSpace(name)
	source := strings.TrimSpace(sourceID)

	m.mu.Lock()
	defer m.mu.Unlock()
	def, ok := m.claims[claimName]
	if !ok {
		return ErrClaimUnknown
	}
	if _, ok := m.sources[source]; !ok {
		return ErrSourceUnknown
	}
	def.Authority = source
	return nil
}

// Stats reports registry and evaluation counters.
func (m *ClaimConsistencyMatrix) Stats() ClaimStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statsViewLocked()
}

func (m *ClaimConsistencyMatrix) statsViewLocked() ClaimStats {
	return ClaimStats{
		Sources:       len(m.sources),
		Subjects:      len(m.subjects),
		Claims:        len(m.claims),
		Submissions:   m.stats.Submissions,
		ConflictsSeen: m.stats.ConflictsSeen,
		Evaluations:   m.stats.Evaluations,
	}
}

// Snapshot exports sources, claim definitions, subjects and submitted values.
func (m *ClaimConsistencyMatrix) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	snap := claimSnapshot{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Config:   m.cfg,
		Sources:  sortedStringSet(m.sources),
		Subjects: sortedStringSet(m.subjects),
		Claims:   make([]claimDef, 0, len(m.claims)),
		Values:   m.values,
		Reports:  m.reports,
		Stats:    m.statsViewLocked(),
	}
	for _, name := range sortedClaimNames(m.claims) {
		def := m.claims[name]
		snap.Claims = append(snap.Claims, claimDef{
			Name:      def.Name,
			Kind:      def.Kind,
			Authority: def.Authority,
		})
	}
	return json.Marshal(snap)
}

// Restore replaces the whole matrix state from a snapshot. A payload that is
// empty or cannot be recognized leaves the current matrix untouched.
func (m *ClaimConsistencyMatrix) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap claimSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&snap); err != nil {
		return ErrBadSnapshot
	}

	sources := make(map[string]struct{}, len(snap.Sources))
	for _, id := range snap.Sources {
		sources[id] = struct{}{}
	}
	subjects := make(map[string]struct{}, len(snap.Subjects))
	for _, id := range snap.Subjects {
		subjects[id] = struct{}{}
	}
	claims := make(map[string]*claimDef, len(snap.Claims))
	for i := range snap.Claims {
		def := snap.Claims[i]
		claims[def.Name] = &def
	}
	values := snap.Values
	if values == nil {
		values = make(map[string]map[string]map[string]string)
	}
	reports := snap.Reports
	if reports == nil {
		reports = make(map[string]ClaimReport)
	}

	m.mu.Lock()
	m.cfg = snap.Config
	m.sources = sources
	m.subjects = subjects
	m.claims = claims
	m.values = values
	m.reports = reports
	m.stats = ClaimStats{
		Submissions:   snap.Stats.Submissions,
		ConflictsSeen: snap.Stats.ConflictsSeen,
		Evaluations:   snap.Stats.Evaluations,
	}
	m.mu.Unlock()
	return nil
}

func validClaimKind(kind ClaimKind) bool {
	switch kind {
	case ClaimKindString, ClaimKindBool, ClaimKindInt, ClaimKindList:
		return true
	default:
		return false
	}
}

type conflictSide struct {
	source string
	raw    string
	norm   string
}

// orientConflictSides gives a disagreement pair a deterministic orientation:
// the side with the lexicographically smaller normalized value is reported as
// the Authority side and the other as the Source side.
func orientConflictSides(first, second conflictSide) (authoritySide, sourceSide conflictSide) {
	if first.norm <= second.norm {
		return first, second
	}
	return second, first
}

// normalizeValue applies the fixed per-kind normalization rules. The result
// depends only on the declared kind and the input value, never on the source
// or on submission order.
func normalizeValue(kind ClaimKind, raw string) (string, error) {
	switch kind {
	case ClaimKindString:
		return strings.ToLower(strings.TrimSpace(raw)), nil
	case ClaimKindInt:
		return normalizeInteger(raw)
	case ClaimKindBool:
		parsed, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return "", ErrClaimMalformed
		}
		return strconv.FormatBool(parsed), nil
	case ClaimKindList:
		return normalizeList(raw), nil
	default:
		return "", ErrInvalidRequest
	}
}

// normalizeInteger renders a decimal integer in canonical form: optional sign,
// no leading zeroes and no leading positive sign.
func normalizeInteger(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	negative := false
	if text != "" && (text[0] == '+' || text[0] == '-') {
		negative = text[0] == '-'
		text = text[1:]
	}
	if text == "" {
		return "", ErrClaimMalformed
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return "", ErrClaimMalformed
		}
	}
	text = strings.TrimLeft(text, "0")
	if text == "" {
		return "0", nil
	}
	if negative {
		return "-" + text, nil
	}
	return text, nil
}

// normalizeList trims each element, drops empty elements, de-duplicates and
// sorts the set, then joins it with commas. Element order and duplicate
// spellings therefore do not affect the normalized value.
func normalizeList(raw string) string {
	elements := splitListElements(raw)
	seen := make(map[string]struct{}, len(elements))
	canonical := make([]string, 0, len(elements))
	for _, element := range elements {
		element = strings.TrimSpace(element)
		if element == "" {
			continue
		}
		if _, duplicated := seen[element]; duplicated {
			continue
		}
		seen[element] = struct{}{}
		canonical = append(canonical, element)
	}
	sort.Strings(canonical)
	return strings.Join(canonical, ",")
}

// splitListElements accepts the comma-separated encoding used by submissions
// and also a JSON array encoding for cross-source robustness.
func splitListElements(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		var decoded []string
		if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
			return decoded
		}
	}
	return strings.Split(raw, ",")
}

func sortedStringSet(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func sortedClaimNames(claims map[string]*claimDef) []string {
	out := make([]string, 0, len(claims))
	for name := range claims {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func validateSnapshot(snap *claimSnapshot) error {
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return errSnapshotShape
	}

	sources := make(map[string]struct{}, len(snap.Sources))
	for _, id := range snap.Sources {
		if strings.TrimSpace(id) == "" {
			return errSnapshotShape
		}
		if _, exists := sources[id]; exists {
			return errSnapshotShape
		}
		sources[id] = struct{}{}
	}

	subjects := make(map[string]struct{}, len(snap.Subjects))
	for _, id := range snap.Subjects {
		if strings.TrimSpace(id) == "" {
			return errSnapshotShape
		}
		if _, exists := subjects[id]; exists {
			return errSnapshotShape
		}
		subjects[id] = struct{}{}
	}

	claims := make(map[string]ClaimKind, len(snap.Claims))
	for _, def := range snap.Claims {
		if strings.TrimSpace(def.Name) == "" || !validClaimKind(def.Kind) {
			return errSnapshotShape
		}
		if _, exists := claims[def.Name]; exists {
			return errSnapshotShape
		}
		if def.Authority != "" {
			if _, ok := sources[def.Authority]; !ok {
				return errSnapshotShape
			}
		}
		claims[def.Name] = def.Kind
	}

	for subject, byClaim := range snap.Values {
		if _, ok := subjects[subject]; !ok {
			return errSnapshotShape
		}
		for name, bySource := range byClaim {
			kind, ok := claims[name]
			if !ok {
				return errSnapshotShape
			}
			for source, rawValue := range bySource {
				if _, ok := sources[source]; !ok {
					return errSnapshotShape
				}
				if _, err := normalizeValue(kind, rawValue); err != nil {
					return errSnapshotShape
				}
			}
		}
	}

	for subject := range snap.Reports {
		if _, ok := subjects[subject]; !ok {
			return errSnapshotShape
		}
	}
	return nil
}
