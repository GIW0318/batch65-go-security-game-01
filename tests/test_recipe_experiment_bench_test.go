package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-dev-07"
)

func newExperimentBench(slots, batch int) *impl.RecipeExperimentBench {
	return impl.NewRecipeExperimentBench(impl.BenchConfig{MaxSlots: slots, MaxBatchQty: batch})
}

func mustIngredient(t *testing.T, b *impl.RecipeExperimentBench, id string, residue int) {
	t.Helper()
	if err := b.RegisterIngredient(id, residue); err != nil {
		t.Fatalf("RegisterIngredient(%q, %d) failed: %v", id, residue, err)
	}
}

func mustRecipe(t *testing.T, b *impl.RecipeExperimentBench, id string, ingredients map[string]int) {
	t.Helper()
	if err := b.RegisterRecipe(id, ingredients); err != nil {
		t.Fatalf("RegisterRecipe(%q) failed: %v", id, err)
	}
}

func mustAdd(t *testing.T, b *impl.RecipeExperimentBench, seq int64, id string, qty int) {
	t.Helper()
	if err := b.AddIngredient(seq, id, qty); err != nil {
		t.Fatalf("AddIngredient(%d, %q, %d) failed: %v", seq, id, qty, err)
	}
}

func TestRegisterIngredientValidation(t *testing.T) {
	b := newExperimentBench(3, 4)
	if err := b.RegisterIngredient(" ", 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank ingredient error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterIngredient("flour", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative residue error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterIngredient("flour", 101); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("residue above 100 error = %v, want ErrInvalidRequest", err)
	}
	mustIngredient(t, b, "flour", 50)
	if err := b.RegisterIngredient("flour", 50); !errors.Is(err, impl.ErrIngredientExists) {
		t.Fatalf("duplicate ingredient error = %v, want ErrIngredientExists", err)
	}
}

func TestRegisterRecipeValidatesIngredients(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	if err := b.RegisterRecipe("", map[string]int{"flour": 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank recipe error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterRecipe("bread", map[string]int{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty ingredient map error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterRecipe("bread", map[string]int{"flour": 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero amount error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterRecipe("bread", map[string]int{"sugar": 1}); !errors.Is(err, impl.ErrIngredientNotFound) {
		t.Fatalf("unknown ingredient error = %v, want ErrIngredientNotFound", err)
	}
	if err := b.RegisterRecipe("bread", map[string]int{"flour": 1}); err != nil {
		t.Fatalf("valid recipe failed: %v", err)
	}
}

func TestRegisterRecipeRejectsDuplicateIDAndMultiset(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	mustIngredient(t, b, "water", 25)
	mustRecipe(t, b, "bread", map[string]int{"flour": 2, "water": 1})
	if err := b.RegisterRecipe("bread", map[string]int{"flour": 1}); !errors.Is(err, impl.ErrRecipeExists) {
		t.Fatalf("duplicate recipe id error = %v, want ErrRecipeExists", err)
	}
	if err := b.RegisterRecipe("loaf", map[string]int{"water": 1, "flour": 2}); !errors.Is(err, impl.ErrRecipeConflict) {
		t.Fatalf("duplicate multiset error = %v, want ErrRecipeConflict", err)
	}
}

func TestAddIngredientRequiresRegisteredIngredient(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	if err := b.AddIngredient(0, "flour", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero sequence error = %v, want ErrInvalidRequest", err)
	}
	if err := b.AddIngredient(1, "sugar", 1); !errors.Is(err, impl.ErrIngredientNotFound) {
		t.Fatalf("unknown ingredient error = %v, want ErrIngredientNotFound", err)
	}
	if err := b.AddIngredient(2, "flour", 1); err != nil {
		t.Fatalf("valid add failed: %v", err)
	}
}

func TestAddIngredientEnforcesQuantityPolicy(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	for _, qty := range []int{0, -1, 5} {
		if err := b.AddIngredient(int64(qty+10), "flour", qty); !errors.Is(err, impl.ErrInvalidQuantity) {
			t.Fatalf("qty %d error = %v, want ErrInvalidQuantity", qty, err)
		}
	}
	if err := b.AddIngredient(1, "flour", 4); err != nil {
		t.Fatalf("add at max batch failed: %v", err)
	}
}

func TestAddIngredientReplayIsIdempotent(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	mustAdd(t, b, 7, "flour", 2)
	if err := b.AddIngredient(7, "flour", 2); err != nil {
		t.Fatalf("replayed add failed: %v", err)
	}
	contents := b.Contents()
	if len(contents) != 1 || contents[0].IngredientID != "flour" || contents[0].Quantity != 2 {
		t.Fatalf("contents after replay = %+v, want flour x2", contents)
	}
}

func TestAddIngredientRejectsConflictingReplay(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	mustIngredient(t, b, "water", 25)
	mustAdd(t, b, 7, "flour", 1)
	if err := b.AddIngredient(7, "water", 1); !errors.Is(err, impl.ErrDuplicateRequest) {
		t.Fatalf("conflicting replay error = %v, want ErrDuplicateRequest", err)
	}
	if err := b.AddIngredient(7, "flour", 2); !errors.Is(err, impl.ErrDuplicateRequest) {
		t.Fatalf("same ingredient with new amount error = %v, want ErrDuplicateRequest", err)
	}
}

func TestContentsSortedAndAccumulated(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "water", 25)
	mustIngredient(t, b, "flour", 50)
	mustAdd(t, b, 1, "water", 1)
	mustAdd(t, b, 2, "flour", 2)
	mustAdd(t, b, 3, "flour", 1)
	contents := b.Contents()
	if len(contents) != 2 {
		t.Fatalf("contents = %+v, want two stacks", contents)
	}
	if contents[0].IngredientID != "flour" || contents[0].Quantity != 3 {
		t.Fatalf("first stack = %+v, want flour x3", contents[0])
	}
	if contents[1].IngredientID != "water" || contents[1].Quantity != 1 {
		t.Fatalf("second stack = %+v, want water x1", contents[1])
	}
}

func TestAttemptRejectsEmptyBench(t *testing.T) {
	b := newExperimentBench(3, 4)
	if _, err := b.Attempt(); !errors.Is(err, impl.ErrEmptyBench) {
		t.Fatalf("empty bench attempt error = %v, want ErrEmptyBench", err)
	}
}

func TestAttemptHitRegistersAndClearsBench(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	mustIngredient(t, b, "water", 25)
	mustRecipe(t, b, "bread", map[string]int{"flour": 2, "water": 1})
	mustAdd(t, b, 1, "flour", 2)
	mustAdd(t, b, 2, "water", 1)
	result, err := b.Attempt()
	if err != nil {
		t.Fatalf("Attempt failed: %v", err)
	}
	if result.Outcome != impl.OutcomeDiscovered || result.RecipeID != "bread" {
		t.Fatalf("result = %+v, want discovered bread", result)
	}
	if !b.IsDiscovered("bread") {
		t.Fatal("bread should be discovered")
	}
	if contents := b.Contents(); len(contents) != 0 {
		t.Fatalf("contents = %+v, want empty bench", contents)
	}
	if stats := b.Stats(); stats.Discovered != 1 || stats.Contents != 0 || stats.Attempts != 1 {
		t.Fatalf("stats = %+v, want one discovery, empty bench and one attempt", stats)
	}
}

func TestAttemptMissRetainsDeclaredResidue(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	mustIngredient(t, b, "water", 25)
	mustAdd(t, b, 1, "flour", 3)
	mustAdd(t, b, 2, "water", 4)
	result, err := b.Attempt()
	if err != nil {
		t.Fatalf("Attempt failed: %v", err)
	}
	if result.Outcome != impl.OutcomeFailed {
		t.Fatalf("outcome = %q, want failed", result.Outcome)
	}
	if len(result.Residue) != 2 || result.Residue[0].IngredientID != "flour" || result.Residue[0].Quantity != 1 {
		t.Fatalf("residue = %+v, want flour x1 first", result.Residue)
	}
	if result.Residue[1].IngredientID != "water" || result.Residue[1].Quantity != 1 {
		t.Fatalf("residue = %+v, want water x1 second", result.Residue)
	}
	contents := b.Contents()
	if len(contents) != 2 || contents[0].Quantity != 1 || contents[1].Quantity != 1 {
		t.Fatalf("contents = %+v, want the declared residue", contents)
	}
}

func TestAttemptMissDropsZeroResidue(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "sugar", 0)
	mustAdd(t, b, 1, "sugar", 2)
	result, err := b.Attempt()
	if err != nil {
		t.Fatalf("Attempt failed: %v", err)
	}
	if result.Outcome != impl.OutcomeFailed {
		t.Fatalf("outcome = %q, want failed", result.Outcome)
	}
	if len(result.Residue) != 0 {
		t.Fatalf("residue = %+v, want empty", result.Residue)
	}
	if contents := b.Contents(); len(contents) != 0 {
		t.Fatalf("contents = %+v, want empty", contents)
	}
}

func TestDiscoveredReportsDiscoveryOrder(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	mustIngredient(t, b, "water", 25)
	mustRecipe(t, b, "flatbread", map[string]int{"flour": 1})
	mustRecipe(t, b, "broth", map[string]int{"water": 1})
	mustAdd(t, b, 1, "flour", 1)
	if result, err := b.Attempt(); err != nil || result.RecipeID != "flatbread" {
		t.Fatalf("first attempt = %+v/%v, want flatbread", result, err)
	}
	mustAdd(t, b, 2, "water", 1)
	if result, err := b.Attempt(); err != nil || result.RecipeID != "broth" {
		t.Fatalf("second attempt = %+v/%v, want broth", result, err)
	}
	discovered := b.Discovered()
	if len(discovered) != 2 || discovered[0] != "flatbread" || discovered[1] != "broth" {
		t.Fatalf("discovered = %v, want [flatbread broth]", discovered)
	}
}

func TestDiscardClearsBench(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	mustAdd(t, b, 1, "flour", 3)
	if err := b.Discard(); err != nil {
		t.Fatalf("Discard failed: %v", err)
	}
	if contents := b.Contents(); len(contents) != 0 {
		t.Fatalf("contents = %+v, want empty", contents)
	}
	if stats := b.Stats(); stats.Contents != 0 {
		t.Fatalf("stats = %+v, want empty contents", stats)
	}
}

func TestSnapshotRestoreAndMalformedPayload(t *testing.T) {
	b := newExperimentBench(3, 4)
	mustIngredient(t, b, "flour", 50)
	mustRecipe(t, b, "bread", map[string]int{"flour": 2})
	mustAdd(t, b, 1, "flour", 2)
	if _, err := b.Attempt(); err != nil {
		t.Fatalf("Attempt failed: %v", err)
	}
	mustAdd(t, b, 9, "flour", 1)
	payload, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newExperimentBench(3, 4)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	discovered := restored.Discovered()
	if len(discovered) != 1 || discovered[0] != "bread" {
		t.Fatalf("restored discovered = %v, want [bread]", discovered)
	}
	contents := restored.Contents()
	if len(contents) != 1 || contents[0].IngredientID != "flour" || contents[0].Quantity != 1 {
		t.Fatalf("restored contents = %+v, want flour x1", contents)
	}
	if got, want := restored.Stats(), b.Stats(); got != want {
		t.Fatalf("restored stats = %+v, want %+v", got, want)
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil snapshot error = %v, want ErrBadSnapshot", err)
	}
}
