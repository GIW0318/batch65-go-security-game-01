package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Swap area states.
const (
	SwapStateEnabled   = "enabled"
	SwapStateMigrating = "migrating"
	SwapStateDisabled  = "disabled"
)

// Errors returned by the swap area admission registry.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrAreaExists          = errors.New("swap area already registered")
	ErrBackingExists       = errors.New("backing already registered")
	ErrAreaNotFound        = errors.New("swap area not found")
	ErrPriorityConflict    = errors.New("priority already occupied")
	ErrUnencryptedDenied   = errors.New("unencrypted swap denied")
	ErrBudgetExceeded      = errors.New("swap page budget exceeded")
	ErrInvalidState        = errors.New("invalid swap area state")
	ErrStaleGeneration     = errors.New("stale swap area generation")
	ErrMigrationIncomplete = errors.New("swap migration incomplete")
	ErrBadSnapshot         = errors.New("malformed swap registry snapshot")
)

// SwapConfig carries the global policy and the page budgets.
type SwapConfig struct {
	AllowUnencrypted bool
	MaxAreas         int
	MaxTotalPages    int
	MaxAreaPages     int
}

// SwapArea is one registered backing area.
type SwapArea struct {
	AreaID       string
	BackingID    string
	Priority     int
	Encrypted    bool
	Pages        int
	PendingPages int
	State        string
	Generation   int
}

// DisablePlan reports how many pages still have to move before a disable can
// complete.
type DisablePlan struct {
	AreaID       string
	PendingPages int
	Generation   int
}

// SwapStats aggregates the whole registry.
type SwapStats struct {
	Areas        int
	Enabled      int
	Migrating    int
	Disabled     int
	EnabledPages int
}

// SwapAreaAdmission owns the swap area registrations, priority assignments and
// page migration progress.
type SwapAreaAdmission struct {
	cfg SwapConfig
	mu  sync.Mutex
}

// NewSwapAreaAdmission builds an empty registry with the given policy and
// budgets.
func NewSwapAreaAdmission(cfg SwapConfig) *SwapAreaAdmission {
	return &SwapAreaAdmission{cfg: cfg}
}

// Config returns the initial policy and budgets.
func (r *SwapAreaAdmission) Config() SwapConfig {
	return r.cfg
}

// SetPolicy updates the global admission policy for future enable and
// migration decisions.
func (r *SwapAreaAdmission) SetPolicy(allowUnencrypted bool) error {
	return errNotImplemented
}

// Enable registers and enables one swap area.
func (r *SwapAreaAdmission) Enable(areaID, backingID string, priority, pages int, encrypted bool) (SwapArea, error) {
	return SwapArea{}, errNotImplemented
}

// BeginDisable moves an enabled area into migration and returns the pending
// page count.
func (r *SwapAreaAdmission) BeginDisable(areaID string, generation int) (DisablePlan, error) {
	return DisablePlan{}, errNotImplemented
}

// MigratePages moves pages from a migrating area to another enabled area or to
// memory when targetAreaID is empty. It returns the remaining pending pages.
func (r *SwapAreaAdmission) MigratePages(areaID string, generation int, targetAreaID string, pages int) (int, error) {
	return 0, errNotImplemented
}

// FinishDisable completes a disable once no page is pending.
func (r *SwapAreaAdmission) FinishDisable(areaID string, generation int) error {
	return errNotImplemented
}

// Reclaim releases a disabled area record and its backing identifier.
func (r *SwapAreaAdmission) Reclaim(areaID string) error {
	return errNotImplemented
}

// State reports one area.
func (r *SwapAreaAdmission) State(areaID string) (SwapArea, bool) {
	return SwapArea{}, false
}

// LookupBacking reports the registered area for one backing identifier.
func (r *SwapAreaAdmission) LookupBacking(backingID string) (SwapArea, bool) {
	return SwapArea{}, false
}

// LookupPriority reports the enabled area holding one priority.
func (r *SwapAreaAdmission) LookupPriority(priority int) (SwapArea, bool) {
	return SwapArea{}, false
}

// Stats aggregates the registry.
func (r *SwapAreaAdmission) Stats() SwapStats {
	return SwapStats{}
}

// Snapshot exports registrations, migration progress, policy and generations.
func (r *SwapAreaAdmission) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole registry state from a snapshot.
func (r *SwapAreaAdmission) Restore(data []byte) error {
	return errNotImplemented
}
