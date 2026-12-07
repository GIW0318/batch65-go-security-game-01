package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg FactorCoverageConfig
	mu  sync.Mutex
}

// NewFactorCategoryCoverage builds an empty coverage table with the given
// requirement.
func NewFactorCategoryCoverage(cfg FactorCoverageConfig) *FactorCategoryCoverage {
	return &FactorCategoryCoverage{cfg: cfg}
}

// Config returns the requirement the table was built with.
func (f *FactorCategoryCoverage) Config() FactorCoverageConfig {
	return f.cfg
}

// RegisterFactor records one factor. The category is fixed at this point.
func (f *FactorCategoryCoverage) RegisterFactor(factor Factor) error {
	return errNotImplemented
}

// EnableFactor makes a registered factor available for coverage.
func (f *FactorCategoryCoverage) EnableFactor(factorID string) error {
	return errNotImplemented
}

// DisableFactor keeps the record but removes the factor from coverage.
func (f *FactorCategoryCoverage) DisableFactor(factorID string) error {
	return errNotImplemented
}

// RemoveFactor deletes one record and recomputes coverage.
func (f *FactorCategoryCoverage) RemoveFactor(factorID string) error {
	return errNotImplemented
}

// Factor returns a copy of one registered factor.
func (f *FactorCategoryCoverage) Factor(factorID string) (Factor, bool) {
	return Factor{}, false
}

// FactorsInCategory lists the factors of one category ordered by factor ID.
func (f *FactorCategoryCoverage) FactorsInCategory(category string) []Factor {
	return nil
}

// Coverage recomputes the distinct category coverage.
func (f *FactorCategoryCoverage) Coverage() CoverageReport {
	return CoverageReport{}
}

// Status returns the coverage conclusion without the full report.
func (f *FactorCategoryCoverage) Status() string {
	return ""
}

// Stats reports registered, enabled, disabled and distinct material counts.
func (f *FactorCategoryCoverage) Stats() FactorStats {
	return FactorStats{}
}

// Snapshot exports the factor records, requirement and counters.
func (f *FactorCategoryCoverage) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole table from a snapshot.
func (f *FactorCategoryCoverage) Restore(data []byte) error {
	return errNotImplemented
}
