package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-dev-10"
)

func newArbiter() *impl.PotionCompositionArbiter {
	return impl.NewPotionCompositionArbiter(impl.PotionConfig{
		MaxMaterials:      2,
		ConflictThreshold: 5,
		StrengthCap:       10,
	})
}

func mustComponent(t *testing.T, a *impl.PotionCompositionArbiter, id string, weight int) {
	t.Helper()
	if err := a.RegisterComponent(id, weight); err != nil {
		t.Fatalf("RegisterComponent(%q, %d) failed: %v", id, weight, err)
	}
}

func mustMaterial(t *testing.T, a *impl.PotionCompositionArbiter, id string, amounts map[string]int) {
	t.Helper()
	if err := a.RegisterMaterial(id, amounts); err != nil {
		t.Fatalf("RegisterMaterial(%q) failed: %v", id, err)
	}
}

func mustAdd(t *testing.T, a *impl.PotionCompositionArbiter, seq int64, id string) {
	t.Helper()
	if err := a.AddMaterial(seq, id); err != nil {
		t.Fatalf("AddMaterial(%d, %q) failed: %v", seq, id, err)
	}
}

func TestRegisterComponentValidation(t *testing.T) {
	a := newArbiter()
	if err := a.RegisterComponent(" ", 2); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank component error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterComponent("ember", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero weight error = %v, want ErrInvalidRequest", err)
	}
	mustComponent(t, a, "ember", 2)
	if err := a.RegisterComponent("ember", 3); !errors.Is(err, impl.ErrComponentExists) {
		t.Fatalf("duplicate component error = %v, want ErrComponentExists", err)
	}
}

func TestRegisterMaterialValidation(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	if err := a.RegisterMaterial(" ", map[string]int{"ember": 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank material error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterMaterial("ash", map[string]int{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty vector error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterMaterial("ash", map[string]int{"frost": 1}); !errors.Is(err, impl.ErrComponentNotFound) {
		t.Fatalf("unknown component error = %v, want ErrComponentNotFound", err)
	}
	if err := a.RegisterMaterial("ash", map[string]int{"ember": 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero amount error = %v, want ErrInvalidRequest", err)
	}
	mustMaterial(t, a, "ash", map[string]int{"ember": 2})
	if err := a.RegisterMaterial("ash", map[string]int{"ember": 1}); !errors.Is(err, impl.ErrMaterialExists) {
		t.Fatalf("duplicate material error = %v, want ErrMaterialExists", err)
	}
}

func TestRegisterConflictPairValidation(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustComponent(t, a, "frost", 3)
	mustComponent(t, a, "salt", 1)
	if err := a.RegisterConflictPair("ember", "ember"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self pair error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterConflictPair("ember", "ghost"); !errors.Is(err, impl.ErrComponentNotFound) {
		t.Fatalf("unknown pair side error = %v, want ErrComponentNotFound", err)
	}
	if err := a.RegisterConflictPair("ember", "frost"); err != nil {
		t.Fatalf("valid pair failed: %v", err)
	}
	if err := a.RegisterConflictPair("ember", "frost"); !errors.Is(err, impl.ErrConflictExists) {
		t.Fatalf("duplicate pair error = %v, want ErrConflictExists", err)
	}
	if err := a.RegisterConflictPair("frost", "ember"); !errors.Is(err, impl.ErrConflictExists) {
		t.Fatalf("reversed duplicate pair error = %v, want ErrConflictExists", err)
	}
}

func TestAddMaterialAccumulatesVector(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustComponent(t, a, "frost", 3)
	mustMaterial(t, a, "ash", map[string]int{"ember": 2})
	mustMaterial(t, a, "shard", map[string]int{"frost": 1})
	mustAdd(t, a, 1, "ash")
	mustAdd(t, a, 2, "shard")
	cauldron := a.Cauldron()
	if len(cauldron) != 2 {
		t.Fatalf("cauldron = %+v, want two components", cauldron)
	}
	if cauldron[0].ComponentID != "ember" || cauldron[0].Amount != 2 {
		t.Fatalf("first component = %+v, want ember x2", cauldron[0])
	}
	if cauldron[1].ComponentID != "frost" || cauldron[1].Amount != 1 {
		t.Fatalf("second component = %+v, want frost x1", cauldron[1])
	}
	if stats := a.Stats(); stats.Components != 2 || stats.Materials != 2 || stats.CauldronComponents != 2 {
		t.Fatalf("stats = %+v, want two components, two materials and two in the cauldron", stats)
	}
}

func TestAddMaterialRequiresRegisteredMaterial(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustMaterial(t, a, "ash", map[string]int{"ember": 1})
	if err := a.AddMaterial(0, "ash"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero sequence error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddMaterial(1, "ghost"); !errors.Is(err, impl.ErrMaterialNotFound) {
		t.Fatalf("unknown material error = %v, want ErrMaterialNotFound", err)
	}
	if err := a.AddMaterial(2, "ash"); err != nil {
		t.Fatalf("valid add failed: %v", err)
	}
}

func TestAddMaterialReplayAndConflictReplay(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustComponent(t, a, "frost", 3)
	mustMaterial(t, a, "ash", map[string]int{"ember": 1})
	mustMaterial(t, a, "shard", map[string]int{"frost": 1})
	mustAdd(t, a, 7, "ash")
	if err := a.AddMaterial(7, "ash"); err != nil {
		t.Fatalf("replayed add failed: %v", err)
	}
	cauldron := a.Cauldron()
	if len(cauldron) != 1 || cauldron[0].Amount != 1 {
		t.Fatalf("cauldron after replay = %+v, want a single ember", cauldron)
	}
	if err := a.AddMaterial(7, "shard"); !errors.Is(err, impl.ErrDuplicateRequest) {
		t.Fatalf("conflicting replay error = %v, want ErrDuplicateRequest", err)
	}
}

func TestAddMaterialEnforcesCauldronBudget(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustComponent(t, a, "frost", 3)
	mustComponent(t, a, "salt", 1)
	mustMaterial(t, a, "ash", map[string]int{"ember": 1})
	mustMaterial(t, a, "shard", map[string]int{"frost": 1})
	mustMaterial(t, a, "grain", map[string]int{"salt": 1})
	mustAdd(t, a, 1, "ash")
	mustAdd(t, a, 2, "shard")
	if err := a.AddMaterial(3, "grain"); !errors.Is(err, impl.ErrCauldronFull) {
		t.Fatalf("cauldron budget error = %v, want ErrCauldronFull", err)
	}
	if spent, err := a.Spent("grain"); err != nil || spent {
		t.Fatalf("Spent(grain) = %v/%v, want false", spent, err)
	}
	if cauldron := a.Cauldron(); len(cauldron) != 2 {
		t.Fatalf("cauldron = %+v, want unchanged after rejection", cauldron)
	}
}

func TestAddMaterialRejectsSpentMaterial(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustMaterial(t, a, "ash", map[string]int{"ember": 1})
	mustAdd(t, a, 1, "ash")
	if _, err := a.Brew(1); err != nil {
		t.Fatalf("Brew failed: %v", err)
	}
	if err := a.AddMaterial(2, "ash"); !errors.Is(err, impl.ErrMaterialSpent) {
		t.Fatalf("spent material error = %v, want ErrMaterialSpent", err)
	}
}

func TestBrewRejectsEmptyCauldron(t *testing.T) {
	a := newArbiter()
	if _, err := a.Brew(1); !errors.Is(err, impl.ErrEmptyCauldron) {
		t.Fatalf("empty cauldron error = %v, want ErrEmptyCauldron", err)
	}
}

func TestBrewProducesStrengthUnderCap(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustComponent(t, a, "frost", 3)
	mustMaterial(t, a, "ash", map[string]int{"ember": 2})
	mustMaterial(t, a, "shard", map[string]int{"frost": 1})
	mustAdd(t, a, 1, "ash")
	mustAdd(t, a, 2, "shard")
	result, err := a.Brew(1)
	if err != nil {
		t.Fatalf("Brew failed: %v", err)
	}
	if result.Outcome != impl.BrewPotion || result.Strength != 7 {
		t.Fatalf("result = %+v, want potion with strength 7", result)
	}
	if cauldron := a.Cauldron(); len(cauldron) != 0 {
		t.Fatalf("cauldron = %+v, want empty after brew", cauldron)
	}
	if stats := a.Stats(); stats.Brews != 1 || stats.Waste != 0 {
		t.Fatalf("stats = %+v, want one brew and no waste", stats)
	}
}

func TestBrewConflictPairProducesWaste(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustComponent(t, a, "frost", 3)
	if err := a.RegisterConflictPair("ember", "frost"); err != nil {
		t.Fatalf("RegisterConflictPair failed: %v", err)
	}
	mustMaterial(t, a, "ash", map[string]int{"ember": 6})
	mustMaterial(t, a, "shard", map[string]int{"frost": 5})
	mustAdd(t, a, 1, "ash")
	mustAdd(t, a, 2, "shard")
	result, err := a.Brew(1)
	if err != nil {
		t.Fatalf("Brew failed: %v", err)
	}
	if result.Outcome != impl.BrewWaste || result.Strength != 0 {
		t.Fatalf("result = %+v, want waste with no strength", result)
	}
	if cauldron := a.Cauldron(); len(cauldron) != 0 {
		t.Fatalf("cauldron = %+v, want empty after waste", cauldron)
	}
	if stats := a.Stats(); stats.Waste != 1 {
		t.Fatalf("stats = %+v, want one waste", stats)
	}
}

func TestBrewClearsCauldronAndConsumesMaterials(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustMaterial(t, a, "ash", map[string]int{"ember": 1})
	mustAdd(t, a, 1, "ash")
	if _, err := a.Brew(1); err != nil {
		t.Fatalf("Brew failed: %v", err)
	}
	if spent, err := a.Spent("ash"); err != nil || !spent {
		t.Fatalf("Spent(ash) = %v/%v, want true", spent, err)
	}
	if stats := a.Stats(); stats.CauldronComponents != 0 || stats.Brews != 1 {
		t.Fatalf("stats = %+v, want empty cauldron and one brew", stats)
	}
}

func TestBrewReplayIsIdempotent(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustMaterial(t, a, "ash", map[string]int{"ember": 1})
	mustAdd(t, a, 1, "ash")
	first, err := a.Brew(9)
	if err != nil {
		t.Fatalf("first Brew failed: %v", err)
	}
	second, err := a.Brew(9)
	if err != nil {
		t.Fatalf("replayed Brew failed: %v", err)
	}
	if second.Outcome != first.Outcome || second.Strength != first.Strength {
		t.Fatalf("replayed result = %+v, want %+v", second, first)
	}
	if stats := a.Stats(); stats.Brews != 1 {
		t.Fatalf("stats = %+v, want one brew", stats)
	}
}

func TestSnapshotRestorePreservesCauldronAndSpent(t *testing.T) {
	a := newArbiter()
	mustComponent(t, a, "ember", 2)
	mustComponent(t, a, "frost", 3)
	mustMaterial(t, a, "ash", map[string]int{"ember": 2})
	mustMaterial(t, a, "shard", map[string]int{"frost": 1})
	mustAdd(t, a, 1, "ash")
	payload, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	cauldron := restored.Cauldron()
	if len(cauldron) != 1 || cauldron[0].ComponentID != "ember" || cauldron[0].Amount != 2 {
		t.Fatalf("restored cauldron = %+v, want ember x2", cauldron)
	}
	if spent, err := restored.Spent("ash"); err != nil || spent {
		t.Fatalf("restored Spent(ash) = %v/%v, want false", spent, err)
	}
	mustAdd(t, restored, 2, "shard")
	result, err := restored.Brew(2)
	if err != nil {
		t.Fatalf("Brew after restore failed: %v", err)
	}
	if result.Strength != 7 {
		t.Fatalf("strength after restore = %d, want 7", result.Strength)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	a := newArbiter()
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil snapshot error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage snapshot error = %v, want ErrBadSnapshot", err)
	}
	if stats := a.Stats(); stats != (impl.PotionStats{}) {
		t.Fatalf("stats after failed restore = %+v, want zero", stats)
	}
}
