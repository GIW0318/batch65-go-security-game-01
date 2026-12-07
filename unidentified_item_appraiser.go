package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering items and benches, appraising items and
// restoring conclusions.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrItemExists        = errors.New("item already registered")
	ErrItemNotFound      = errors.New("item not found")
	ErrBenchExists       = errors.New("bench already registered")
	ErrBenchNotFound     = errors.New("bench not found")
	ErrBenchGradeTooLow  = errors.New("bench grade below item requirement")
	ErrAttemptsExhausted = errors.New("appraisal attempts exhausted")
	ErrNotAppraised      = errors.New("item has no appraisal conclusion")
	ErrDuplicateRequest  = errors.New("request sequence already used")
	ErrBadSnapshot       = errors.New("malformed appraisal snapshot")
)

// AppraisalConfig carries the reveal range and the appraisal budgets.
type AppraisalConfig struct {
	MaxGrade    int
	MaxAttempts int
	FakePercent int
}

// ItemStatus is the appraisal state of one unidentified item.
type ItemStatus string

// Item appraisal states.
const (
	ItemUnappraised ItemStatus = "unappraised"
	ItemAppraised   ItemStatus = "appraised"
)

// Item is one item registered with the appraisal service.
type Item struct {
	ItemID        string
	Category      string
	Appearance    string
	Seed          int64
	GradeRequired int
	Status        ItemStatus
	RevealedGrade int
	Genuine       bool
	Tradable      bool
	AppraiserID   string
	Attempts      int
}

// AppraisalResult is the conclusion bound to one item.
type AppraisalResult struct {
	ItemID        string
	Genuine       bool
	RevealedGrade int
	AppraiserID   string
	Attempts      int
}

// AppraiserStats reports the registered items, conclusions and benches.
type AppraiserStats struct {
	Items     int
	Appraised int
	Genuine   int
	Fake      int
	Benches   int
	Attempts  int
}

// UnidentifiedItemAppraiser owns items, appraisal benches, conclusions and
// the appraiser binding of every conclusion.
type UnidentifiedItemAppraiser struct {
	cfg AppraisalConfig
}

// NewUnidentifiedItemAppraiser builds an empty appraisal service.
func NewUnidentifiedItemAppraiser(cfg AppraisalConfig) *UnidentifiedItemAppraiser {
	return &UnidentifiedItemAppraiser{cfg: cfg}
}

// Config returns the configuration the service was built with.
func (a *UnidentifiedItemAppraiser) Config() AppraisalConfig {
	return a.cfg
}

// AddBench registers one appraisal bench with its grade.
func (a *UnidentifiedItemAppraiser) AddBench(benchID string, grade int) error {
	return errNotImplemented
}

// RegisterItem registers one unidentified item with its required grade.
func (a *UnidentifiedItemAppraiser) RegisterItem(itemID, category, appearance string, seed int64, gradeRequired int) error {
	return errNotImplemented
}

// Inspect returns one item; before appraisal the conclusion fields stay
// hidden.
func (a *UnidentifiedItemAppraiser) Inspect(itemID string) (Item, bool) {
	return Item{}, false
}

// Appraise resolves one appraisal request against a bench.
func (a *UnidentifiedItemAppraiser) Appraise(requestSeq int64, appraiserID, itemID, benchID string) (AppraisalResult, error) {
	return AppraisalResult{}, errNotImplemented
}

// Conclusion returns the conclusion bound to one item.
func (a *UnidentifiedItemAppraiser) Conclusion(itemID string) (AppraisalResult, bool) {
	return AppraisalResult{}, false
}

// Attempts returns how many appraisal attempts one item has consumed.
func (a *UnidentifiedItemAppraiser) Attempts(itemID string) (int, bool) {
	return 0, false
}

// Tradable reports whether one appraised item may be traded.
func (a *UnidentifiedItemAppraiser) Tradable(itemID string) (bool, error) {
	return false, errNotImplemented
}

// Stats reports items, conclusions, benches and total attempts.
func (a *UnidentifiedItemAppraiser) Stats() AppraiserStats {
	return AppraiserStats{}
}

// Snapshot exports items, benches, conclusions, attempts and request records.
func (a *UnidentifiedItemAppraiser) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole appraisal state from a snapshot.
func (a *UnidentifiedItemAppraiser) Restore(data []byte) error {
	return errNotImplemented
}
