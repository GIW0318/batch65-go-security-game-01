package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while declaring components, materials and conflict pairs,
// feeding the cauldron and settling a brew.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrComponentExists   = errors.New("component already declared")
	ErrComponentNotFound = errors.New("component not declared")
	ErrMaterialExists    = errors.New("material already declared")
	ErrMaterialNotFound  = errors.New("material not declared")
	ErrMaterialSpent     = errors.New("material already consumed")
	ErrConflictExists    = errors.New("conflict pair already declared")
	ErrCauldronFull      = errors.New("cauldron material budget exhausted")
	ErrEmptyCauldron     = errors.New("cauldron is empty")
	ErrDuplicateRequest  = errors.New("request sequence already used")
	ErrBadSnapshot       = errors.New("malformed potion snapshot")
)

// PotionConfig carries the cauldron budget, the per-side conflict threshold
// and the finished potion cap.
type PotionConfig struct {
	MaxMaterials      int
	ConflictThreshold int
	StrengthCap       int
}

// ComponentAmount is one component and its accumulated amount.
type ComponentAmount struct {
	ComponentID string
	Amount      int
}

// BrewOutcome is the result class of one brew.
type BrewOutcome string

// Brew outcomes.
const (
	BrewPotion BrewOutcome = "potion"
	BrewWaste  BrewOutcome = "waste"
)

// BrewResult reports what one brew produced.
type BrewResult struct {
	Outcome  BrewOutcome
	Strength int
	Vector   []ComponentAmount
}

// PotionStats reports the declared tables and the current cauldron occupancy.
type PotionStats struct {
	Components         int
	Materials          int
	Pairs              int
	CauldronComponents int
	Brews              int
	Waste              int
}

// PotionCompositionArbiter owns the component weights, the material table,
// the conflict pairs and the cauldron vector.
type PotionCompositionArbiter struct {
	cfg PotionConfig
}

// NewPotionCompositionArbiter builds an empty arbiter with the given bounds.
func NewPotionCompositionArbiter(cfg PotionConfig) *PotionCompositionArbiter {
	return &PotionCompositionArbiter{cfg: cfg}
}

// Config returns the configuration the arbiter was built with.
func (a *PotionCompositionArbiter) Config() PotionConfig {
	return a.cfg
}

// RegisterComponent declares one component and its weight.
func (a *PotionCompositionArbiter) RegisterComponent(componentID string, weight int) error {
	return errNotImplemented
}

// RegisterMaterial declares one material by its component vector.
func (a *PotionCompositionArbiter) RegisterMaterial(materialID string, amounts map[string]int) error {
	return errNotImplemented
}

// RegisterConflictPair declares two components that must not both cross the
// threshold.
func (a *PotionCompositionArbiter) RegisterConflictPair(componentA, componentB string) error {
	return errNotImplemented
}

// AddMaterial feeds one material into the cauldron, keyed by request sequence
// number.
func (a *PotionCompositionArbiter) AddMaterial(requestSeq int64, materialID string) error {
	return errNotImplemented
}

// Brew settles the cauldron contents and clears the cauldron.
func (a *PotionCompositionArbiter) Brew(requestSeq int64) (BrewResult, error) {
	return BrewResult{}, errNotImplemented
}

// Cauldron returns the accumulated component amounts ordered by component
// identifier.
func (a *PotionCompositionArbiter) Cauldron() []ComponentAmount {
	return nil
}

// Spent reports whether one material has already been consumed.
func (a *PotionCompositionArbiter) Spent(materialID string) (bool, error) {
	return false, errNotImplemented
}

// Stats reports declared tables, cauldron occupancy and brew counts.
func (a *PotionCompositionArbiter) Stats() PotionStats {
	return PotionStats{}
}

// Snapshot exports components, materials, conflict pairs, cauldron contents,
// consumed flags and brew records.
func (a *PotionCompositionArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *PotionCompositionArbiter) Restore(data []byte) error {
	return errNotImplemented
}
