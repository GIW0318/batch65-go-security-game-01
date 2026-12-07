package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while declaring ingredients and recipes, feeding the bench
// and committing an experiment.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrIngredientExists   = errors.New("ingredient already declared")
	ErrIngredientNotFound = errors.New("ingredient not declared")
	ErrRecipeExists       = errors.New("recipe already declared")
	ErrRecipeConflict     = errors.New("recipe already covers this ingredient multiset")
	ErrInvalidQuantity    = errors.New("quantity outside the allowed range")
	ErrBenchFull          = errors.New("bench slot budget exhausted")
	ErrEmptyBench         = errors.New("bench is empty")
	ErrDuplicateRequest   = errors.New("request sequence already used")
	ErrBadSnapshot        = errors.New("malformed experiment snapshot")
)

// BenchConfig carries the hard bounds of the experiment bench.
type BenchConfig struct {
	MaxSlots    int
	MaxBatchQty int
}

// IngredientStack is one ingredient and the amount currently on the bench.
type IngredientStack struct {
	IngredientID string
	Quantity     int
}

// ExperimentOutcome is the result class of one synthesis attempt.
type ExperimentOutcome string

// Attempt outcomes.
const (
	OutcomeDiscovered ExperimentOutcome = "discovered"
	OutcomeKnown      ExperimentOutcome = "known"
	OutcomeFailed     ExperimentOutcome = "failed"
)

// ExperimentResult reports what one attempt produced and what stayed behind.
type ExperimentResult struct {
	Outcome  ExperimentOutcome
	RecipeID string
	Residue  []IngredientStack
}

// BenchStats reports the declared tables and the current bench contents.
type BenchStats struct {
	Ingredients int
	Recipes     int
	Discovered  int
	Contents    int
	Attempts    int
}

// RecipeExperimentBench owns the ingredient declarations, the hidden recipe
// table, the discovered recipe list and the current bench contents.
type RecipeExperimentBench struct {
	cfg BenchConfig
}

// NewRecipeExperimentBench builds an empty bench with the given bounds.
func NewRecipeExperimentBench(cfg BenchConfig) *RecipeExperimentBench {
	return &RecipeExperimentBench{cfg: cfg}
}

// Config returns the bounds the bench was built with.
func (b *RecipeExperimentBench) Config() BenchConfig {
	return b.cfg
}

// RegisterIngredient declares one ingredient and the percentage of its amount
// kept when an attempt misses.
func (b *RecipeExperimentBench) RegisterIngredient(ingredientID string, residuePercent int) error {
	return errNotImplemented
}

// RegisterRecipe declares one recipe by its ingredient multiset.
func (b *RecipeExperimentBench) RegisterRecipe(recipeID string, ingredients map[string]int) error {
	return errNotImplemented
}

// AddIngredient feeds one portion of an ingredient, keyed by request sequence
// number.
func (b *RecipeExperimentBench) AddIngredient(requestSeq int64, ingredientID string, qty int) error {
	return errNotImplemented
}

// Attempt compares the bench contents with the recipe table and settles the
// result.
func (b *RecipeExperimentBench) Attempt() (ExperimentResult, error) {
	return ExperimentResult{}, errNotImplemented
}

// Contents returns the bench contents ordered by ingredient identifier.
func (b *RecipeExperimentBench) Contents() []IngredientStack {
	return nil
}

// Discovered returns the identifiers of successfully discovered recipes in
// discovery order.
func (b *RecipeExperimentBench) Discovered() []string {
	return nil
}

// IsDiscovered reports whether one recipe has already been discovered.
func (b *RecipeExperimentBench) IsDiscovered(recipeID string) bool {
	return false
}

// Discard empties the bench without touching the recipe tables.
func (b *RecipeExperimentBench) Discard() error {
	return errNotImplemented
}

// Stats reports declared tables, discovered recipes and bench occupancy.
func (b *RecipeExperimentBench) Stats() BenchStats {
	return BenchStats{}
}

// Snapshot exports declarations, recipes, discoveries, contents and request
// records.
func (b *RecipeExperimentBench) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole bench state from a snapshot.
func (b *RecipeExperimentBench) Restore(data []byte) error {
	return errNotImplemented
}
