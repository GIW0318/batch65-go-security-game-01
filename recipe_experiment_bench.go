package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
)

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

type recipeDefinition struct {
	ingredients map[string]int
}

type requestRecord struct {
	ingredientID string
	quantity     int
}

const snapshotVersion = 1

type benchSnapshot struct {
	Version     int                  `json:"version"`
	Ingredients []ingredientSnapshot `json:"ingredients"`
	Recipes     []recipeSnapshot     `json:"recipes"`
	Discovered  []string             `json:"discovered"`
	Contents    []IngredientStack    `json:"contents"`
	Requests    []requestSnapshot    `json:"requests"`
	Attempts    int                  `json:"attempts"`
}

type ingredientSnapshot struct {
	IngredientID   string `json:"ingredientID"`
	ResiduePercent int    `json:"residuePercent"`
}

type recipeSnapshot struct {
	RecipeID    string            `json:"recipeID"`
	Ingredients []IngredientStack `json:"ingredients"`
}

type requestSnapshot struct {
	RequestSeq   int64  `json:"requestSeq"`
	IngredientID string `json:"ingredientID"`
	Quantity     int    `json:"quantity"`
}

// RecipeExperimentBench owns the ingredient declarations, the hidden recipe
// table, the discovered recipe list and the current bench contents.
type RecipeExperimentBench struct {
	mu sync.RWMutex

	cfg BenchConfig

	ingredients map[string]int
	recipes     map[string]recipeDefinition
	recipeKeys  map[string]string
	keyRecipes  map[string]string

	discovered    []string
	discoveredSet map[string]bool

	contents map[string]int
	requests map[int64]requestRecord
	attempts int
}

// NewRecipeExperimentBench builds an empty bench with the given bounds.
func NewRecipeExperimentBench(cfg BenchConfig) *RecipeExperimentBench {
	return &RecipeExperimentBench{
		cfg:           cfg,
		ingredients:   make(map[string]int),
		recipes:       make(map[string]recipeDefinition),
		recipeKeys:    make(map[string]string),
		keyRecipes:    make(map[string]string),
		discoveredSet: make(map[string]bool),
		contents:      make(map[string]int),
		requests:      make(map[int64]requestRecord),
	}
}

// Config returns the bounds the bench was built with.
func (b *RecipeExperimentBench) Config() BenchConfig {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.cfg
}

// RegisterIngredient declares one ingredient and the percentage of its amount
// kept when an attempt misses.
func (b *RecipeExperimentBench) RegisterIngredient(ingredientID string, residuePercent int) error {
	if isBlankIdentifier(ingredientID) || residuePercent < 0 || residuePercent > 100 {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.ingredients[ingredientID]; exists {
		return ErrIngredientExists
	}
	b.ingredients[ingredientID] = residuePercent
	return nil
}

// RegisterRecipe declares one recipe by its ingredient multiset.
func (b *RecipeExperimentBench) RegisterRecipe(recipeID string, ingredients map[string]int) error {
	if isBlankIdentifier(recipeID) {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	stacks, err := b.validatedRecipeStacks(ingredients)
	if err != nil {
		return err
	}
	if _, exists := b.recipes[recipeID]; exists {
		return ErrRecipeExists
	}

	key := ingredientKeyFromStacks(stacks)
	if _, exists := b.keyRecipes[key]; exists {
		return ErrRecipeConflict
	}

	definition := recipeDefinition{
		ingredients: make(map[string]int, len(stacks)),
	}
	for _, stack := range stacks {
		definition.ingredients[stack.IngredientID] = stack.Quantity
	}
	b.recipes[recipeID] = definition
	b.recipeKeys[recipeID] = key
	b.keyRecipes[key] = recipeID
	return nil
}

// AddIngredient feeds one portion of an ingredient, keyed by request sequence
// number.
func (b *RecipeExperimentBench) AddIngredient(requestSeq int64, ingredientID string, qty int) error {
	if requestSeq <= 0 {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if record, exists := b.requests[requestSeq]; exists {
		if record.ingredientID == ingredientID && record.quantity == qty {
			return nil
		}
		return ErrDuplicateRequest
	}
	if _, exists := b.ingredients[ingredientID]; !exists {
		return ErrIngredientNotFound
	}
	if qty < 1 || qty > b.cfg.MaxBatchQty {
		return ErrInvalidQuantity
	}
	if _, exists := b.contents[ingredientID]; !exists && len(b.contents)+1 > b.cfg.MaxSlots {
		return ErrBenchFull
	}

	b.contents[ingredientID] += qty
	b.requests[requestSeq] = requestRecord{ingredientID: ingredientID, quantity: qty}
	return nil
}

// Attempt compares the bench contents with the recipe table and settles the
// result.
func (b *RecipeExperimentBench) Attempt() (ExperimentResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.contents) == 0 {
		return ExperimentResult{}, ErrEmptyBench
	}

	key := ingredientKeyFromMap(b.contents)
	if recipeID, exists := b.keyRecipes[key]; exists {
		b.attempts++
		outcome := OutcomeKnown
		if !b.discoveredSet[recipeID] {
			b.discoveredSet[recipeID] = true
			b.discovered = append(b.discovered, recipeID)
			outcome = OutcomeDiscovered
		}
		b.contents = make(map[string]int)
		return ExperimentResult{Outcome: outcome, RecipeID: recipeID}, nil
	}

	b.attempts++
	residue := make([]IngredientStack, 0, len(b.contents))
	remaining := make(map[string]int, len(b.contents))
	for ingredientID, quantity := range b.contents {
		kept := retainedQuantity(quantity, b.ingredients[ingredientID])
		if kept == 0 {
			continue
		}
		remaining[ingredientID] = kept
		residue = append(residue, IngredientStack{IngredientID: ingredientID, Quantity: kept})
	}
	sortIngredientStacks(residue)
	b.contents = remaining
	return ExperimentResult{Outcome: OutcomeFailed, Residue: residue}, nil
}

// Contents returns the bench contents ordered by ingredient identifier.
func (b *RecipeExperimentBench) Contents() []IngredientStack {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return ingredientStacksFromMap(b.contents)
}

// Discovered returns the identifiers of successfully discovered recipes in
// discovery order.
func (b *RecipeExperimentBench) Discovered() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	result := make([]string, len(b.discovered))
	copy(result, b.discovered)
	return result
}

// IsDiscovered reports whether one recipe has already been discovered.
func (b *RecipeExperimentBench) IsDiscovered(recipeID string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.discoveredSet[recipeID]
}

// Discard empties the bench without touching the recipe tables.
func (b *RecipeExperimentBench) Discard() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.contents = make(map[string]int)
	return nil
}

// Stats reports declared tables, discovered recipes and bench occupancy.
func (b *RecipeExperimentBench) Stats() BenchStats {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return BenchStats{
		Ingredients: len(b.ingredients),
		Recipes:     len(b.recipes),
		Discovered:  len(b.discovered),
		Contents:    len(b.contents),
		Attempts:    b.attempts,
	}
}

// Snapshot exports declarations, recipes, discoveries, contents and request
// records.
func (b *RecipeExperimentBench) Snapshot() ([]byte, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	snapshot := benchSnapshot{
		Version:     snapshotVersion,
		Ingredients: make([]ingredientSnapshot, 0, len(b.ingredients)),
		Recipes:     make([]recipeSnapshot, 0, len(b.recipes)),
		Discovered:  make([]string, len(b.discovered)),
		Contents:    ingredientStacksFromMap(b.contents),
		Requests:    make([]requestSnapshot, 0, len(b.requests)),
		Attempts:    b.attempts,
	}
	copy(snapshot.Discovered, b.discovered)

	for _, ingredientID := range sortedIngredientIDs(b.ingredients) {
		snapshot.Ingredients = append(snapshot.Ingredients, ingredientSnapshot{
			IngredientID:   ingredientID,
			ResiduePercent: b.ingredients[ingredientID],
		})
	}
	for _, recipeID := range sortedRecipeIDs(b.recipes) {
		definition := b.recipes[recipeID]
		snapshot.Recipes = append(snapshot.Recipes, recipeSnapshot{
			RecipeID:    recipeID,
			Ingredients: ingredientStacksFromMap(definition.ingredients),
		})
	}
	for _, requestSeq := range sortedRequestSeqs(b.requests) {
		record := b.requests[requestSeq]
		snapshot.Requests = append(snapshot.Requests, requestSnapshot{
			RequestSeq:   requestSeq,
			IngredientID: record.ingredientID,
			Quantity:     record.quantity,
		})
	}

	return json.Marshal(snapshot)
}

// Restore replaces the whole bench state from a snapshot.
func (b *RecipeExperimentBench) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	var snapshot benchSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}

	state, err := buildRestoredState(snapshot, b.cfg)
	if err != nil {
		return ErrBadSnapshot
	}

	b.ingredients = state.ingredients
	b.recipes = state.recipes
	b.recipeKeys = state.recipeKeys
	b.keyRecipes = state.keyRecipes
	b.discovered = state.discovered
	b.discoveredSet = state.discoveredSet
	b.contents = state.contents
	b.requests = state.requests
	b.attempts = state.attempts
	return nil
}

type restoredState struct {
	ingredients map[string]int
	recipes     map[string]recipeDefinition
	recipeKeys  map[string]string
	keyRecipes  map[string]string

	discovered    []string
	discoveredSet map[string]bool

	contents map[string]int
	requests map[int64]requestRecord
	attempts int
}

func buildRestoredState(snapshot benchSnapshot, cfg BenchConfig) (restoredState, error) {
	if snapshot.Version != snapshotVersion || snapshot.Attempts < 0 {
		return restoredState{}, ErrBadSnapshot
	}

	state := restoredState{
		ingredients:   make(map[string]int, len(snapshot.Ingredients)),
		recipes:       make(map[string]recipeDefinition, len(snapshot.Recipes)),
		recipeKeys:    make(map[string]string, len(snapshot.Recipes)),
		keyRecipes:    make(map[string]string, len(snapshot.Recipes)),
		discovered:    make([]string, 0, len(snapshot.Discovered)),
		discoveredSet: make(map[string]bool, len(snapshot.Discovered)),
		contents:      make(map[string]int, len(snapshot.Contents)),
		requests:      make(map[int64]requestRecord, len(snapshot.Requests)),
		attempts:      snapshot.Attempts,
	}

	for _, ingredient := range snapshot.Ingredients {
		if isBlankIdentifier(ingredient.IngredientID) || ingredient.ResiduePercent < 0 || ingredient.ResiduePercent > 100 {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.ingredients[ingredient.IngredientID]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		state.ingredients[ingredient.IngredientID] = ingredient.ResiduePercent
	}

	for _, recipe := range snapshot.Recipes {
		if isBlankIdentifier(recipe.RecipeID) || len(recipe.Ingredients) == 0 {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.recipes[recipe.RecipeID]; exists {
			return restoredState{}, ErrBadSnapshot
		}

		definition := recipeDefinition{ingredients: make(map[string]int, len(recipe.Ingredients))}
		for _, stack := range recipe.Ingredients {
			if stack.Quantity <= 0 {
				return restoredState{}, ErrBadSnapshot
			}
			if _, exists := state.ingredients[stack.IngredientID]; !exists {
				return restoredState{}, ErrBadSnapshot
			}
			if _, exists := definition.ingredients[stack.IngredientID]; exists {
				return restoredState{}, ErrBadSnapshot
			}
			definition.ingredients[stack.IngredientID] = stack.Quantity
		}
		key := ingredientKeyFromMap(definition.ingredients)
		if _, exists := state.keyRecipes[key]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		state.recipes[recipe.RecipeID] = definition
		state.recipeKeys[recipe.RecipeID] = key
		state.keyRecipes[key] = recipe.RecipeID
	}

	for _, recipeID := range snapshot.Discovered {
		if _, exists := state.recipes[recipeID]; !exists {
			return restoredState{}, ErrBadSnapshot
		}
		if state.discoveredSet[recipeID] {
			return restoredState{}, ErrBadSnapshot
		}
		state.discoveredSet[recipeID] = true
		state.discovered = append(state.discovered, recipeID)
	}

	for _, stack := range snapshot.Contents {
		if stack.Quantity <= 0 {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.ingredients[stack.IngredientID]; !exists {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.contents[stack.IngredientID]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		state.contents[stack.IngredientID] = stack.Quantity
	}
	if len(state.contents) > cfg.MaxSlots {
		return restoredState{}, ErrBadSnapshot
	}

	for _, request := range snapshot.Requests {
		if request.RequestSeq <= 0 || request.Quantity < 1 || request.Quantity > cfg.MaxBatchQty {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.ingredients[request.IngredientID]; !exists {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.requests[request.RequestSeq]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		state.requests[request.RequestSeq] = requestRecord{
			ingredientID: request.IngredientID,
			quantity:     request.Quantity,
		}
	}

	return state, nil
}

func (b *RecipeExperimentBench) validatedRecipeStacks(ingredients map[string]int) ([]IngredientStack, error) {
	if len(ingredients) == 0 {
		return nil, ErrInvalidRequest
	}

	stacks := make([]IngredientStack, 0, len(ingredients))
	for ingredientID, quantity := range ingredients {
		if quantity <= 0 {
			return nil, ErrInvalidRequest
		}
		if _, exists := b.ingredients[ingredientID]; !exists {
			return nil, ErrIngredientNotFound
		}
		stacks = append(stacks, IngredientStack{IngredientID: ingredientID, Quantity: quantity})
	}
	sortIngredientStacks(stacks)
	return stacks, nil
}

func isBlankIdentifier(identifier string) bool {
	return strings.TrimSpace(identifier) == ""
}

func retainedQuantity(quantity, residuePercent int) int {
	if quantity <= 0 || residuePercent <= 0 {
		return 0
	}
	return quantity/100*residuePercent + quantity%100*residuePercent/100
}

func ingredientStacksFromMap(ingredients map[string]int) []IngredientStack {
	stacks := make([]IngredientStack, 0, len(ingredients))
	for ingredientID, quantity := range ingredients {
		if quantity > 0 {
			stacks = append(stacks, IngredientStack{IngredientID: ingredientID, Quantity: quantity})
		}
	}
	sortIngredientStacks(stacks)
	return stacks
}

func sortIngredientStacks(stacks []IngredientStack) {
	sort.Slice(stacks, func(i, j int) bool {
		return stacks[i].IngredientID < stacks[j].IngredientID
	})
}

func sortedIngredientIDs(ingredients map[string]int) []string {
	identifiers := make([]string, 0, len(ingredients))
	for ingredientID := range ingredients {
		identifiers = append(identifiers, ingredientID)
	}
	sort.Strings(identifiers)
	return identifiers
}

func sortedRecipeIDs(recipes map[string]recipeDefinition) []string {
	identifiers := make([]string, 0, len(recipes))
	for recipeID := range recipes {
		identifiers = append(identifiers, recipeID)
	}
	sort.Strings(identifiers)
	return identifiers
}

func sortedRequestSeqs(requests map[int64]requestRecord) []int64 {
	sequences := make([]int64, 0, len(requests))
	for requestSeq := range requests {
		sequences = append(sequences, requestSeq)
	}
	sort.Slice(sequences, func(i, j int) bool {
		return sequences[i] < sequences[j]
	})
	return sequences
}

func ingredientKeyFromMap(ingredients map[string]int) string {
	return ingredientKeyFromStacks(ingredientStacksFromMap(ingredients))
}

func ingredientKeyFromStacks(stacks []IngredientStack) string {
	var builder strings.Builder
	for _, stack := range stacks {
		builder.WriteString(strconv.Itoa(len(stack.IngredientID)))
		builder.WriteByte(':')
		builder.WriteString(stack.IngredientID)
		builder.WriteByte('=')
		builder.WriteString(strconv.Itoa(stack.Quantity))
		builder.WriteByte(';')
	}
	return builder.String()
}
