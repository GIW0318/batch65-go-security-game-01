package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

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

const (
	snapshotKind    = "gsb/batch65-go-game-dev-10/PotionCompositionArbiter"
	snapshotVersion = 1
)

// snapshotDocument is the versioned JSON representation of the full arbiter
// state. The self-describing kind/version lets Restore reject payloads that
// do not come from this implementation.
type snapshotDocument struct {
	Kind           string                    `json:"kind"`
	Version        int                       `json:"version"`
	Config         PotionConfig              `json:"config"`
	Components     map[string]int            `json:"components"`
	Materials      map[string]map[string]int `json:"materials"`
	ConflictPairs  [][2]string               `json:"conflict_pairs"`
	Cauldron       map[string]int            `json:"cauldron"`
	RoundMaterials []string                  `json:"round_materials"`
	Spent          map[string]bool           `json:"spent"`
	AddRequests    map[int64]string          `json:"add_requests"`
	BrewRecords    map[int64]BrewResult      `json:"brew_records"`
	BrewCount      int                       `json:"brew_count"`
	WasteCount     int                       `json:"waste_count"`
}

// PotionCompositionArbiter owns the component weights, the material table,
// the conflict pairs and the cauldron vector. All mutable state is guarded by
// mu so registration, feeding and brewing settle atomically even when
// callers invoke the arbiter concurrently.
type PotionCompositionArbiter struct {
	cfg PotionConfig
	mu  sync.Mutex

	components map[string]int
	materials  map[string]map[string]int
	pairs      map[[2]string]struct{}

	// cauldron is the accumulated component vector of the current round.
	cauldron map[string]int
	// roundMaterials holds the distinct materials loaded into the current
	// round. It enforces the one-material-once rule and the MaxMaterials
	// portion budget until a brew clears the round.
	roundMaterials map[string]struct{}

	// spent is the permanent consumption ledger: materials whose round was
	// settled by a brew (potion or waste) stay consumed and never return to
	// the available material table.
	spent map[string]bool

	addRequests map[int64]string
	brewRecords map[int64]BrewResult

	brewCount  int
	wasteCount int
}

// NewPotionCompositionArbiter builds an empty arbiter with the given bounds.
func NewPotionCompositionArbiter(cfg PotionConfig) *PotionCompositionArbiter {
	return &PotionCompositionArbiter{
		cfg:            cfg,
		components:     make(map[string]int),
		materials:      make(map[string]map[string]int),
		pairs:          make(map[[2]string]struct{}),
		cauldron:       make(map[string]int),
		roundMaterials: make(map[string]struct{}),
		spent:          make(map[string]bool),
		addRequests:    make(map[int64]string),
		brewRecords:    make(map[int64]BrewResult),
	}
}

// Config returns the configuration the arbiter was built with.
func (a *PotionCompositionArbiter) Config() PotionConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// RegisterComponent declares one component and its positive weight.
func (a *PotionCompositionArbiter) RegisterComponent(componentID string, weight int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if isBlankID(componentID) || weight <= 0 {
		return ErrInvalidRequest
	}
	if _, exists := a.components[componentID]; exists {
		return ErrComponentExists
	}
	a.components[componentID] = weight
	return nil
}

// RegisterMaterial declares one material by its complete component vector.
// Every entry is validated before the material is stored, so an invalid
// registration never writes a partial material table entry.
func (a *PotionCompositionArbiter) RegisterMaterial(materialID string, amounts map[string]int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if isBlankID(materialID) || len(amounts) == 0 {
		return ErrInvalidRequest
	}

	vector := make(map[string]int, len(amounts))
	for componentID, amount := range amounts {
		if amount <= 0 {
			return ErrInvalidRequest
		}
		if _, registered := a.components[componentID]; !registered {
			return ErrComponentNotFound
		}
		vector[componentID] = amount
	}

	if _, exists := a.materials[materialID]; exists {
		return ErrMaterialExists
	}
	a.materials[materialID] = vector
	return nil
}

// RegisterConflictPair declares two components that must not both cross the
// threshold. The pair is canonicalised before storage so the same pair in
// either argument order is treated as the same registration.
func (a *PotionCompositionArbiter) RegisterConflictPair(componentA, componentB string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if componentA == componentB {
		return ErrInvalidRequest
	}
	if _, ok := a.components[componentA]; !ok {
		return ErrComponentNotFound
	}
	if _, ok := a.components[componentB]; !ok {
		return ErrComponentNotFound
	}

	key := canonicalPair(componentA, componentB)
	if _, exists := a.pairs[key]; exists {
		return ErrConflictExists
	}
	a.pairs[key] = struct{}{}
	return nil
}

// AddMaterial feeds one material into the cauldron, keyed by request sequence
// number. A sequence is applied at most once: replaying the same sequence with
// the same material is a successful no-op, while reusing it with a different
// material returns ErrDuplicateRequest. All checks complete before the
// cauldron, occupancy set, consumption ledger or request log are mutated, so
// a rejected feed leaves every state marker unchanged.
func (a *PotionCompositionArbiter) AddMaterial(requestSeq int64, materialID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if requestSeq <= 0 {
		return ErrInvalidRequest
	}

	if recordedMaterial, replayed := a.addRequests[requestSeq]; replayed {
		if recordedMaterial == materialID {
			return nil
		}
		return ErrDuplicateRequest
	}

	vector, known := a.materials[materialID]
	if !known {
		return ErrMaterialNotFound
	}
	if a.spent[materialID] {
		return ErrMaterialSpent
	}
	if _, loaded := a.roundMaterials[materialID]; loaded {
		return ErrMaterialSpent
	}
	if len(a.roundMaterials) >= a.cfg.MaxMaterials {
		return ErrCauldronFull
	}

	for componentID, amount := range vector {
		a.cauldron[componentID] += amount
	}
	a.roundMaterials[materialID] = struct{}{}
	a.addRequests[requestSeq] = materialID
	return nil
}

// Brew settles the current cauldron round. Conflict adjudication occurs here,
// when the brew request enters, never at feeding time. A conflict pair is
// judged waste only when BOTH sides reach ConflictThreshold; a single
// crossing side stays a normal potion. For a potion the strength is the sum
// of component amount times registered weight and is truncated at
// StrengthCap; the excess is discarded rather than converted into any other
// effect. Settling (potion or waste) clears the cauldron and keeps every
// loaded material in the permanent spent ledger. A brew sequence settles
// once and replays return the original result.
func (a *PotionCompositionArbiter) Brew(requestSeq int64) (BrewResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if requestSeq <= 0 {
		return BrewResult{}, ErrInvalidRequest
	}
	if recorded, replayed := a.brewRecords[requestSeq]; replayed {
		return cloneBrewResult(recorded), nil
	}
	if len(a.cauldron) == 0 {
		return BrewResult{}, ErrEmptyCauldron
	}

	vector := a.sortedCauldronLocked()

	isWaste := false
	for pair := range a.pairs {
		if a.cauldron[pair[0]] >= a.cfg.ConflictThreshold &&
			a.cauldron[pair[1]] >= a.cfg.ConflictThreshold {
			isWaste = true
			break
		}
	}

	var result BrewResult
	if isWaste {
		result = BrewResult{
			Outcome:  BrewWaste,
			Strength: 0,
			Vector:   cloneComponentAmounts(vector),
		}
		a.wasteCount++
	} else {
		rawStrength := 0
		for componentID, amount := range a.cauldron {
			rawStrength += amount * a.components[componentID]
		}
		strength := rawStrength
		if strength > a.cfg.StrengthCap {
			strength = a.cfg.StrengthCap
		}
		result = BrewResult{
			Outcome:  BrewPotion,
			Strength: strength,
			Vector:   cloneComponentAmounts(vector),
		}
	}

	a.brewCount++

	for materialID := range a.roundMaterials {
		a.spent[materialID] = true
	}
	a.cauldron = make(map[string]int)
	a.roundMaterials = make(map[string]struct{})

	a.brewRecords[requestSeq] = cloneBrewResult(result)
	return cloneBrewResult(result), nil
}

// Cauldron returns the accumulated component amounts ordered by component
// identifier. The returned slice is an independent copy owned by the caller.
func (a *PotionCompositionArbiter) Cauldron() []ComponentAmount {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneComponentAmounts(a.sortedCauldronLocked())
}

// Spent reports whether a material has been consumed by a settled brew.
// Materials loaded into an unfinished round are governed by the cauldron
// occupancy rules and are not yet part of the permanent ledger.
func (a *PotionCompositionArbiter) Spent(materialID string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, known := a.materials[materialID]; !known {
		return false, ErrMaterialNotFound
	}
	return a.spent[materialID], nil
}

// Stats reports the declared tables, cauldron occupancy and brew counts.
func (a *PotionCompositionArbiter) Stats() PotionStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return PotionStats{
		Components:         len(a.components),
		Materials:          len(a.materials),
		Pairs:              len(a.pairs),
		CauldronComponents: len(a.cauldron),
		Brews:              a.brewCount,
		Waste:              a.wasteCount,
	}
}

// Snapshot exports the full arbiter state as a versioned JSON document
// covering component weights, the material table, conflict pairs, the
// cauldron vector, the round occupancy, spent markers, request logs and
// brew result records.
func (a *PotionCompositionArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	doc := snapshotDocument{
		Kind:           snapshotKind,
		Version:        snapshotVersion,
		Config:         a.cfg,
		Components:     make(map[string]int, len(a.components)),
		Materials:      make(map[string]map[string]int, len(a.materials)),
		ConflictPairs:  make([][2]string, 0, len(a.pairs)),
		Cauldron:       make(map[string]int, len(a.cauldron)),
		RoundMaterials: make([]string, 0, len(a.roundMaterials)),
		Spent:          make(map[string]bool, len(a.spent)),
		AddRequests:    make(map[int64]string, len(a.addRequests)),
		BrewRecords:    make(map[int64]BrewResult, len(a.brewRecords)),
		BrewCount:      a.brewCount,
		WasteCount:     a.wasteCount,
	}

	for componentID, weight := range a.components {
		doc.Components[componentID] = weight
	}
	for materialID, vector := range a.materials {
		copiedVector := make(map[string]int, len(vector))
		for componentID, amount := range vector {
			copiedVector[componentID] = amount
		}
		doc.Materials[materialID] = copiedVector
	}

	pairs := make([][2]string, 0, len(a.pairs))
	for pair := range a.pairs {
		pairs = append(pairs, pair)
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i][0] != pairs[j][0] {
			return pairs[i][0] < pairs[j][0]
		}
		return pairs[i][1] < pairs[j][1]
	})
	doc.ConflictPairs = pairs

	for componentID, amount := range a.cauldron {
		doc.Cauldron[componentID] = amount
	}
	for materialID := range a.roundMaterials {
		doc.RoundMaterials = append(doc.RoundMaterials, materialID)
	}
	sort.Strings(doc.RoundMaterials)
	for materialID, consumed := range a.spent {
		doc.Spent[materialID] = consumed
	}
	for seq, materialID := range a.addRequests {
		doc.AddRequests[seq] = materialID
	}
	for seq, result := range a.brewRecords {
		doc.BrewRecords[seq] = cloneBrewResult(result)
	}

	data, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the whole arbiter state from a snapshot. The payload is
// fully decoded and validated into a fresh state before the live arbiter is
// touched, so an empty or unrecognisable payload returns ErrBadSnapshot and
// leaves the existing contents unchanged.
func (a *PotionCompositionArbiter) Restore(data []byte) error {
	restored, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = restored.cfg
	a.components = restored.components
	a.materials = restored.materials
	a.pairs = restored.pairs
	a.cauldron = restored.cauldron
	a.roundMaterials = restored.roundMaterials
	a.spent = restored.spent
	a.addRequests = restored.addRequests
	a.brewRecords = restored.brewRecords
	a.brewCount = restored.brewCount
	a.wasteCount = restored.wasteCount
	return nil
}

// sortedCauldronLocked returns the cauldron vector ordered by component ID.
// The caller must hold a.mu.
func (a *PotionCompositionArbiter) sortedCauldronLocked() []ComponentAmount {
	amounts := make([]ComponentAmount, 0, len(a.cauldron))
	for componentID, amount := range a.cauldron {
		amounts = append(amounts, ComponentAmount{ComponentID: componentID, Amount: amount})
	}
	sort.Slice(amounts, func(i, j int) bool {
		return amounts[i].ComponentID < amounts[j].ComponentID
	})
	return amounts
}

func isBlankID(id string) bool {
	return strings.TrimSpace(id) == ""
}

func canonicalPair(componentA, componentB string) [2]string {
	if componentA > componentB {
		return [2]string{componentB, componentA}
	}
	return [2]string{componentA, componentB}
}

func cloneComponentAmounts(amounts []ComponentAmount) []ComponentAmount {
	cloned := make([]ComponentAmount, len(amounts))
	copy(cloned, amounts)
	return cloned
}

func cloneBrewResult(result BrewResult) BrewResult {
	result.Vector = cloneComponentAmounts(result.Vector)
	return result
}

// decodeSnapshot parses and validates a snapshot document and returns a
// fresh arbiter-shaped state. It never modifies the receiver.
func decodeSnapshot(data []byte) (*PotionCompositionArbiter, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, ErrBadSnapshot
	}

	var doc snapshotDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if doc.Kind != snapshotKind || doc.Version != snapshotVersion {
		return nil, ErrBadSnapshot
	}

	state := NewPotionCompositionArbiter(doc.Config)

	for componentID, weight := range doc.Components {
		if isBlankID(componentID) || weight <= 0 {
			return nil, ErrBadSnapshot
		}
		if _, duplicate := state.components[componentID]; duplicate {
			return nil, ErrBadSnapshot
		}
		state.components[componentID] = weight
	}

	for materialID, vector := range doc.Materials {
		if isBlankID(materialID) || len(vector) == 0 {
			return nil, ErrBadSnapshot
		}
		copiedVector := make(map[string]int, len(vector))
		for componentID, amount := range vector {
			if amount <= 0 {
				return nil, ErrBadSnapshot
			}
			if _, ok := state.components[componentID]; !ok {
				return nil, ErrBadSnapshot
			}
			copiedVector[componentID] = amount
		}
		if _, duplicate := state.materials[materialID]; duplicate {
			return nil, ErrBadSnapshot
		}
		state.materials[materialID] = copiedVector
	}

	for _, pair := range doc.ConflictPairs {
		if len(pair) != 2 || pair[0] == pair[1] {
			return nil, ErrBadSnapshot
		}
		if _, ok := state.components[pair[0]]; !ok {
			return nil, ErrBadSnapshot
		}
		if _, ok := state.components[pair[1]]; !ok {
			return nil, ErrBadSnapshot
		}
		key := canonicalPair(pair[0], pair[1])
		if _, duplicate := state.pairs[key]; duplicate {
			return nil, ErrBadSnapshot
		}
		state.pairs[key] = struct{}{}
	}

	for componentID, amount := range doc.Cauldron {
		if amount <= 0 {
			return nil, ErrBadSnapshot
		}
		if _, ok := state.components[componentID]; !ok {
			return nil, ErrBadSnapshot
		}
		state.cauldron[componentID] = amount
	}

	seenRoundMaterials := make(map[string]struct{}, len(doc.RoundMaterials))
	for _, materialID := range doc.RoundMaterials {
		if isBlankID(materialID) {
			return nil, ErrBadSnapshot
		}
		if _, ok := state.materials[materialID]; !ok {
			return nil, ErrBadSnapshot
		}
		if _, duplicate := seenRoundMaterials[materialID]; duplicate {
			return nil, ErrBadSnapshot
		}
		seenRoundMaterials[materialID] = struct{}{}
		state.roundMaterials[materialID] = struct{}{}
	}

	for materialID, consumed := range doc.Spent {
		if isBlankID(materialID) {
			return nil, ErrBadSnapshot
		}
		if _, ok := state.materials[materialID]; !ok {
			return nil, ErrBadSnapshot
		}
		if consumed {
			state.spent[materialID] = true
		}
	}

	for seq, materialID := range doc.AddRequests {
		if seq <= 0 {
			return nil, ErrBadSnapshot
		}
		if _, ok := state.materials[materialID]; !ok {
			return nil, ErrBadSnapshot
		}
		state.addRequests[seq] = materialID
	}

	wasteRecords := 0
	for seq, result := range doc.BrewRecords {
		if seq <= 0 {
			return nil, ErrBadSnapshot
		}
		if _, duplicate := state.brewRecords[seq]; duplicate {
			return nil, ErrBadSnapshot
		}
		if result.Outcome != BrewPotion && result.Outcome != BrewWaste {
			return nil, ErrBadSnapshot
		}
		if result.Strength < 0 {
			return nil, ErrBadSnapshot
		}
		if result.Outcome == BrewWaste && result.Strength != 0 {
			return nil, ErrBadSnapshot
		}

		vector := make([]ComponentAmount, 0, len(result.Vector))
		previousID := ""
		for index, item := range result.Vector {
			if isBlankID(item.ComponentID) || item.Amount <= 0 {
				return nil, ErrBadSnapshot
			}
			if _, ok := state.components[item.ComponentID]; !ok {
				return nil, ErrBadSnapshot
			}
			if index > 0 && item.ComponentID <= previousID {
				return nil, ErrBadSnapshot
			}
			previousID = item.ComponentID
			vector = append(vector, ComponentAmount{ComponentID: item.ComponentID, Amount: item.Amount})
		}

		if result.Outcome == BrewWaste {
			wasteRecords++
		}
		state.brewRecords[seq] = BrewResult{
			Outcome:  result.Outcome,
			Strength: result.Strength,
			Vector:   vector,
		}
	}

	if doc.BrewCount != len(doc.BrewRecords) || doc.WasteCount != wasteRecords {
		return nil, ErrBadSnapshot
	}
	if doc.WasteCount > doc.BrewCount {
		return nil, ErrBadSnapshot
	}

	state.brewCount = doc.BrewCount
	state.wasteCount = doc.WasteCount

	return state, nil
}
