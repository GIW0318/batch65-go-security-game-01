package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"sync"
)

// Factor categories. Every factor belongs to exactly one category.
const (
	CategoryKnowledge  = "knowledge"
	CategoryPossession = "possession"
	CategoryInherence  = "inherence"
)

// Coverage conclusions reported by Coverage and Status.
const (
	CoverageNeedsMore = "needs_more"
	CoverageSatisfied = "satisfied"
)

// Errors reported while registering factors and while computing coverage.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrUnknownCategory = errors.New("unknown factor category")
	ErrFactorExists    = errors.New("factor already registered")
	ErrFactorNotFound  = errors.New("factor not found")
	ErrBadSnapshot     = errors.New("malformed factor coverage snapshot")
)

// snapshotVersion marks payloads produced and accepted by Snapshot/Restore.
const snapshotVersion = 1

// FactorCoverageConfig carries the number of distinct categories the account
// must cover. A non-positive value is treated as one category.
type FactorCoverageConfig struct {
	MinCategories int
}

// Factor is one registered authentication factor. Category is fixed when the
// factor is registered and Material is the fingerprint of its key material.
type Factor struct {
	FactorID         string
	Category         string
	Material         string
	Enabled          bool
	VerificationStep int
}

// CoverageReport is the result of one coverage computation.
type CoverageReport struct {
	DistinctCategories int
	Categories         []string
	CountedFactors     int
	IgnoredDuplicates  int
	Satisfied          bool
	Status             string
}

// FactorStats reports registered factors and recomputation activity.
type FactorStats struct {
	Registered     int
	Enabled        int
	Disabled       int
	Materials      int
	Recomputations int
}

// FactorCategoryCoverage owns the factor records and the coverage requirement.
type FactorCategoryCoverage struct {
	cfg            FactorCoverageConfig
	mu             sync.Mutex
	factors        []Factor
	index          map[string]int
	recomputations int
}

// snapshotEnvelope is the on-disk representation of one coverage table.
type snapshotEnvelope struct {
	Version        int              `json:"version"`
	MinCategories  int              `json:"min_categories"`
	Recomputations int              `json:"recomputations"`
	Factors        []snapshotFactor `json:"factors"`
}

// snapshotFactor keeps one record in registration order.
type snapshotFactor struct {
	FactorID         string `json:"factor_id"`
	Category         string `json:"category"`
	Material         string `json:"material"`
	Enabled          bool   `json:"enabled"`
	VerificationStep int    `json:"verification_step"`
}

// NewFactorCategoryCoverage builds an empty coverage table with the given
// requirement.
func NewFactorCategoryCoverage(cfg FactorCoverageConfig) *FactorCategoryCoverage {
	return &FactorCategoryCoverage{
		cfg:   cfg,
		index: make(map[string]int),
	}
}

// Config returns the requirement the table was built with.
func (f *FactorCategoryCoverage) Config() FactorCoverageConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg
}

// RegisterFactor records one factor. The category is fixed at this point.
func (f *FactorCategoryCoverage) RegisterFactor(factor Factor) error {
	if factor.FactorID == "" || factor.Material == "" {
		return ErrInvalidRequest
	}
	if !isKnownCategory(factor.Category) {
		return ErrUnknownCategory
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.index[factor.FactorID]; exists {
		return ErrFactorExists
	}
	f.index[factor.FactorID] = len(f.factors)
	f.factors = append(f.factors, factor)
	f.recomputations++
	return nil
}

// EnableFactor makes a registered factor available for coverage.
func (f *FactorCategoryCoverage) EnableFactor(factorID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	position, ok := f.index[factorID]
	if !ok {
		return ErrFactorNotFound
	}
	if !f.factors[position].Enabled {
		f.factors[position].Enabled = true
		f.recomputations++
	}
	return nil
}

// DisableFactor keeps the record but removes the factor from coverage.
func (f *FactorCategoryCoverage) DisableFactor(factorID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	position, ok := f.index[factorID]
	if !ok {
		return ErrFactorNotFound
	}
	if f.factors[position].Enabled {
		f.factors[position].Enabled = false
		f.recomputations++
	}
	return nil
}

// RemoveFactor deletes one record and recomputes coverage.
func (f *FactorCategoryCoverage) RemoveFactor(factorID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	position, ok := f.index[factorID]
	if !ok {
		return ErrFactorNotFound
	}
	f.factors = append(f.factors[:position], f.factors[position+1:]...)
	delete(f.index, factorID)
	for i := position; i < len(f.factors); i++ {
		f.index[f.factors[i].FactorID] = i
	}
	f.recomputations++
	return nil
}

// Factor returns a copy of one registered factor.
func (f *FactorCategoryCoverage) Factor(factorID string) (Factor, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	position, ok := f.index[factorID]
	if !ok {
		return Factor{}, false
	}
	return f.factors[position], true
}

// FactorsInCategory lists the factors of one category ordered by factor ID.
func (f *FactorCategoryCoverage) FactorsInCategory(category string) []Factor {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := make([]Factor, 0)
	for _, factor := range f.factors {
		if factor.Category == category {
			result = append(result, factor)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].FactorID < result[j].FactorID
	})
	return result
}

// Coverage recomputes the distinct category coverage.
func (f *FactorCategoryCoverage) Coverage() CoverageReport {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.computeCoverageLocked()
}

// Status returns the coverage conclusion without the full report.
func (f *FactorCategoryCoverage) Status() string {
	return f.Coverage().Status
}

// Stats reports registered, enabled, disabled and distinct material counts.
func (f *FactorCategoryCoverage) Stats() FactorStats {
	f.mu.Lock()
	defer f.mu.Unlock()

	stats := FactorStats{
		Registered:     len(f.factors),
		Recomputations: f.recomputations,
	}
	materials := make(map[string]struct{}, len(f.factors))
	for _, factor := range f.factors {
		if factor.Enabled {
			stats.Enabled++
		} else {
			stats.Disabled++
		}
		materials[factor.Material] = struct{}{}
	}
	stats.Materials = len(materials)
	return stats
}

// Snapshot exports the factor records, requirement and counters.
func (f *FactorCategoryCoverage) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	envelope := snapshotEnvelope{
		Version:        snapshotVersion,
		MinCategories:  f.cfg.MinCategories,
		Recomputations: f.recomputations,
		Factors:        make([]snapshotFactor, 0, len(f.factors)),
	}
	for _, factor := range f.factors {
		envelope.Factors = append(envelope.Factors, snapshotFactor{
			FactorID:         factor.FactorID,
			Category:         factor.Category,
			Material:         factor.Material,
			Enabled:          factor.Enabled,
			VerificationStep: factor.VerificationStep,
		})
	}
	return json.Marshal(envelope)
}

// Restore replaces the whole table from a snapshot. Malformed payloads leave
// the existing records and requirement untouched.
func (f *FactorCategoryCoverage) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return ErrBadSnapshot
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ErrBadSnapshot
	}
	if envelope.Version != snapshotVersion || envelope.Factors == nil {
		return ErrBadSnapshot
	}

	factors := make([]Factor, 0, len(envelope.Factors))
	index := make(map[string]int, len(envelope.Factors))
	for _, record := range envelope.Factors {
		if record.FactorID == "" || record.Material == "" || !isKnownCategory(record.Category) {
			return ErrBadSnapshot
		}
		if _, exists := index[record.FactorID]; exists {
			return ErrBadSnapshot
		}
		index[record.FactorID] = len(factors)
		factors = append(factors, Factor{
			FactorID:         record.FactorID,
			Category:         record.Category,
			Material:         record.Material,
			Enabled:          record.Enabled,
			VerificationStep: record.VerificationStep,
		})
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg = FactorCoverageConfig{MinCategories: envelope.MinCategories}
	f.factors = factors
	f.index = index
	f.recomputations = envelope.Recomputations
	return nil
}

// computeCoverageLocked derives coverage purely from the current records and
// their registration order. The earliest surviving record of a material owns
// its category; later records sharing that material are ignored duplicates.
func (f *FactorCategoryCoverage) computeCoverageLocked() CoverageReport {
	ownedMaterials := make(map[string]struct{}, len(f.factors))
	coveredCategories := make(map[string]struct{})
	countedFactors := 0
	ignoredDuplicates := 0

	for _, factor := range f.factors {
		if _, claimed := ownedMaterials[factor.Material]; claimed {
			ignoredDuplicates++
			continue
		}
		ownedMaterials[factor.Material] = struct{}{}
		if factor.Enabled {
			countedFactors++
			coveredCategories[factor.Category] = struct{}{}
		}
	}

	orderedCategories := []string{CategoryKnowledge, CategoryPossession, CategoryInherence}
	categories := make([]string, 0, len(coveredCategories))
	for _, category := range orderedCategories {
		if _, covered := coveredCategories[category]; covered {
			categories = append(categories, category)
		}
	}

	required := f.cfg.MinCategories
	if required <= 0 {
		required = 1
	}
	satisfied := len(coveredCategories) >= required
	status := CoverageNeedsMore
	if satisfied {
		status = CoverageSatisfied
	}

	return CoverageReport{
		DistinctCategories: len(coveredCategories),
		Categories:         categories,
		CountedFactors:     countedFactors,
		IgnoredDuplicates:  ignoredDuplicates,
		Satisfied:          satisfied,
		Status:             status,
	}
}

// isKnownCategory reports whether category is one of the three fixed factors.
func isKnownCategory(category string) bool {
	switch category {
	case CategoryKnowledge, CategoryPossession, CategoryInherence:
		return true
	default:
		return false
	}
}
