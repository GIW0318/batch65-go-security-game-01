package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-dev-09"
)

func newAppraiser(maxAttempts int) *impl.UnidentifiedItemAppraiser {
	return impl.NewUnidentifiedItemAppraiser(impl.AppraisalConfig{
		MaxGrade:    6,
		MaxAttempts: maxAttempts,
		FakePercent: 40,
	})
}

func mustBench(t *testing.T, a *impl.UnidentifiedItemAppraiser, benchID string, grade int) {
	t.Helper()
	if err := a.AddBench(benchID, grade); err != nil {
		t.Fatalf("AddBench(%q, %d) failed: %v", benchID, grade, err)
	}
}

func mustItem(t *testing.T, a *impl.UnidentifiedItemAppraiser, itemID, category, appearance string, seed int64, gradeRequired int) {
	t.Helper()
	if err := a.RegisterItem(itemID, category, appearance, seed, gradeRequired); err != nil {
		t.Fatalf("RegisterItem(%q) failed: %v", itemID, err)
	}
}

func genuineItem(t *testing.T, a *impl.UnidentifiedItemAppraiser) {
	t.Helper()
	mustBench(t, a, "bench-1", 4)
	mustItem(t, a, "item-1", "blade", "rusted hilt", 2, 3)
}

func TestRegisterItemValidation(t *testing.T) {
	a := newAppraiser(2)
	if err := a.RegisterItem(" ", "blade", "rusted hilt", 1, 3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank item error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterItem("item-1", "", "rusted hilt", 1, 3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank category error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterItem("item-1", "blade", "", 1, 3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank appearance error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterItem("item-1", "blade", "rusted hilt", -1, 3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative seed error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterItem("item-1", "blade", "rusted hilt", 1, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero required grade error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterItem("item-1", "blade", "rusted hilt", 1, 7); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("required grade above max error = %v, want ErrInvalidRequest", err)
	}
	mustItem(t, a, "item-1", "blade", "rusted hilt", 1, 3)
	if err := a.RegisterItem("item-1", "blade", "rusted hilt", 1, 3); !errors.Is(err, impl.ErrItemExists) {
		t.Fatalf("duplicate item error = %v, want ErrItemExists", err)
	}
}

func TestAddBenchValidation(t *testing.T) {
	a := newAppraiser(2)
	if err := a.AddBench(" ", 3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank bench error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddBench("bench-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero grade error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddBench("bench-1", 7); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("grade above max error = %v, want ErrInvalidRequest", err)
	}
	mustBench(t, a, "bench-1", 3)
	if err := a.AddBench("bench-1", 3); !errors.Is(err, impl.ErrBenchExists) {
		t.Fatalf("duplicate bench error = %v, want ErrBenchExists", err)
	}
}

func TestInspectHidesConclusionBeforeAppraisal(t *testing.T) {
	a := newAppraiser(2)
	genuineItem(t, a)
	item, ok := a.Inspect("item-1")
	if !ok {
		t.Fatal("item-1 should be registered")
	}
	if item.Category != "blade" || item.Appearance != "rusted hilt" {
		t.Fatalf("item = %+v, want category and appearance only", item)
	}
	if item.Status != impl.ItemUnappraised || item.RevealedGrade != 0 || item.Genuine {
		t.Fatalf("item = %+v, want unappraised with hidden conclusion", item)
	}
	if item.Tradable || item.AppraiserID != "" || item.Attempts != 0 {
		t.Fatalf("item = %+v, want no trade flag, appraiser or attempts", item)
	}
	if _, err := a.Tradable("item-1"); !errors.Is(err, impl.ErrNotAppraised) {
		t.Fatalf("tradable before appraisal error = %v, want ErrNotAppraised", err)
	}
}

func TestAppraiseValidatesRefs(t *testing.T) {
	a := newAppraiser(2)
	genuineItem(t, a)
	if _, err := a.Appraise(1, "", "item-1", "bench-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank appraiser error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Appraise(0, "appraiser-1", "item-1", "bench-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero sequence error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Appraise(2, "appraiser-1", "item-ghost", "bench-1"); !errors.Is(err, impl.ErrItemNotFound) {
		t.Fatalf("unknown item error = %v, want ErrItemNotFound", err)
	}
	if _, err := a.Appraise(3, "appraiser-1", "item-1", "bench-ghost"); !errors.Is(err, impl.ErrBenchNotFound) {
		t.Fatalf("unknown bench error = %v, want ErrBenchNotFound", err)
	}
}

func TestAppraiseRejectsLowGradeBench(t *testing.T) {
	a := newAppraiser(2)
	mustBench(t, a, "bench-low", 2)
	mustItem(t, a, "item-1", "blade", "rusted hilt", 2, 5)
	if _, err := a.Appraise(1, "appraiser-1", "item-1", "bench-low"); !errors.Is(err, impl.ErrBenchGradeTooLow) {
		t.Fatalf("low grade error = %v, want ErrBenchGradeTooLow", err)
	}
	item, ok := a.Inspect("item-1")
	if !ok || item.Status != impl.ItemUnappraised || item.AppraiserID != "" {
		t.Fatalf("item after rejection = %+v/%v, want unappraised", item, ok)
	}
}

func TestAppraiseWritesConclusionAndTradable(t *testing.T) {
	a := newAppraiser(2)
	genuineItem(t, a)
	result, err := a.Appraise(1, "appraiser-1", "item-1", "bench-1")
	if err != nil {
		t.Fatalf("Appraise failed: %v", err)
	}
	if !result.Genuine || result.RevealedGrade != 5 || result.AppraiserID != "appraiser-1" || result.Attempts != 1 {
		t.Fatalf("result = %+v, want genuine grade 5 bound to appraiser-1", result)
	}
	tradable, err := a.Tradable("item-1")
	if err != nil || !tradable {
		t.Fatalf("Tradable = %v/%v, want true", tradable, err)
	}
	conclusion, ok := a.Conclusion("item-1")
	if !ok || conclusion != result {
		t.Fatalf("Conclusion = %+v/%v, want %+v", conclusion, ok, result)
	}
}

func TestAppraiseFakeMarksNonTradable(t *testing.T) {
	a := newAppraiser(2)
	mustBench(t, a, "bench-low", 1)
	mustItem(t, a, "fake-1", "ring", "worn band", 1, 1)
	result, err := a.Appraise(1, "appraiser-1", "fake-1", "bench-low")
	if err != nil {
		t.Fatalf("Appraise failed: %v", err)
	}
	if result.Genuine || result.RevealedGrade != 1 {
		t.Fatalf("result = %+v, want fake grade 1", result)
	}
	tradable, err := a.Tradable("fake-1")
	if err != nil || tradable {
		t.Fatalf("Tradable = %v/%v, want false", tradable, err)
	}
}

func TestAppraiseBindsFirstAppraiser(t *testing.T) {
	a := newAppraiser(3)
	genuineItem(t, a)
	result, err := a.Appraise(1, "appraiser-7", "item-1", "bench-1")
	if err != nil {
		t.Fatalf("Appraise failed: %v", err)
	}
	if result.AppraiserID != "appraiser-7" {
		t.Fatalf("result appraiser = %q, want appraiser-7", result.AppraiserID)
	}
	item, ok := a.Inspect("item-1")
	if !ok || item.AppraiserID != "appraiser-7" {
		t.Fatalf("item = %+v/%v, want appraiser-7 bound", item, ok)
	}
}

func TestSameAppraiserReappraisalIsNoop(t *testing.T) {
	a := newAppraiser(3)
	genuineItem(t, a)
	first, err := a.Appraise(1, "appraiser-1", "item-1", "bench-1")
	if err != nil {
		t.Fatalf("first Appraise failed: %v", err)
	}
	second, err := a.Appraise(2, "appraiser-1", "item-1", "bench-1")
	if err != nil {
		t.Fatalf("second Appraise failed: %v", err)
	}
	if second != first {
		t.Fatalf("second result = %+v, want %+v", second, first)
	}
	if attempts, ok := a.Attempts("item-1"); !ok || attempts != 1 {
		t.Fatalf("attempts = %d/%v, want 1", attempts, ok)
	}
}

func TestDifferentAppraiserReappraisalConsumesAttempt(t *testing.T) {
	a := newAppraiser(3)
	genuineItem(t, a)
	first, err := a.Appraise(1, "appraiser-1", "item-1", "bench-1")
	if err != nil {
		t.Fatalf("first Appraise failed: %v", err)
	}
	second, err := a.Appraise(2, "appraiser-2", "item-1", "bench-1")
	if err != nil {
		t.Fatalf("second Appraise failed: %v", err)
	}
	if second.RevealedGrade != first.RevealedGrade || second.Genuine != first.Genuine {
		t.Fatalf("second result = %+v, want the same conclusion as %+v", second, first)
	}
	if second.Attempts != 2 {
		t.Fatalf("second attempts = %d, want 2", second.Attempts)
	}
	if attempts, ok := a.Attempts("item-1"); !ok || attempts != 2 {
		t.Fatalf("attempts = %d/%v, want 2", attempts, ok)
	}
}

func TestAppraiseReplayIsIdempotent(t *testing.T) {
	a := newAppraiser(3)
	genuineItem(t, a)
	first, err := a.Appraise(9, "appraiser-1", "item-1", "bench-1")
	if err != nil {
		t.Fatalf("first Appraise failed: %v", err)
	}
	second, err := a.Appraise(9, "appraiser-1", "item-1", "bench-1")
	if err != nil {
		t.Fatalf("replayed Appraise failed: %v", err)
	}
	if second != first {
		t.Fatalf("replayed result = %+v, want %+v", second, first)
	}
	if attempts, ok := a.Attempts("item-1"); !ok || attempts != 1 {
		t.Fatalf("attempts = %d/%v, want 1", attempts, ok)
	}
}

func TestAppraiseRejectsConflictingReplay(t *testing.T) {
	a := newAppraiser(3)
	genuineItem(t, a)
	mustItem(t, a, "item-2", "orb", "clouded glass", 1, 3)
	if _, err := a.Appraise(9, "appraiser-1", "item-1", "bench-1"); err != nil {
		t.Fatalf("first Appraise failed: %v", err)
	}
	if _, err := a.Appraise(9, "appraiser-1", "item-2", "bench-1"); !errors.Is(err, impl.ErrDuplicateRequest) {
		t.Fatalf("conflicting replay error = %v, want ErrDuplicateRequest", err)
	}
}

func TestAppraiseEnforcesAttemptLimit(t *testing.T) {
	a := newAppraiser(2)
	genuineItem(t, a)
	if _, err := a.Appraise(1, "appraiser-1", "item-1", "bench-1"); err != nil {
		t.Fatalf("first Appraise failed: %v", err)
	}
	if _, err := a.Appraise(2, "appraiser-2", "item-1", "bench-1"); err != nil {
		t.Fatalf("second Appraise failed: %v", err)
	}
	if _, err := a.Appraise(3, "appraiser-3", "item-1", "bench-1"); !errors.Is(err, impl.ErrAttemptsExhausted) {
		t.Fatalf("exhausted attempts error = %v, want ErrAttemptsExhausted", err)
	}
	conclusion, ok := a.Conclusion("item-1")
	if !ok || !conclusion.Genuine || conclusion.RevealedGrade != 5 {
		t.Fatalf("conclusion after exhaustion = %+v/%v, want genuine grade 5", conclusion, ok)
	}
	if attempts, _ := a.Attempts("item-1"); attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestSnapshotRestorePreservesConclusionsAndAttempts(t *testing.T) {
	a := newAppraiser(3)
	genuineItem(t, a)
	if _, err := a.Appraise(1, "appraiser-1", "item-1", "bench-1"); err != nil {
		t.Fatalf("first Appraise failed: %v", err)
	}
	if _, err := a.Appraise(2, "appraiser-2", "item-1", "bench-1"); err != nil {
		t.Fatalf("second Appraise failed: %v", err)
	}
	payload, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAppraiser(3)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	conclusion, ok := restored.Conclusion("item-1")
	if !ok || !conclusion.Genuine || conclusion.RevealedGrade != 5 || conclusion.AppraiserID != "appraiser-1" || conclusion.Attempts != 2 {
		t.Fatalf("restored conclusion = %+v/%v, want genuine grade 5 bound to appraiser-1", conclusion, ok)
	}
	if attempts, ok := restored.Attempts("item-1"); !ok || attempts != 2 {
		t.Fatalf("restored attempts = %d/%v, want 2", attempts, ok)
	}
	if got, want := restored.Stats(), a.Stats(); got != want {
		t.Fatalf("restored stats = %+v, want %+v", got, want)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	a := newAppraiser(2)
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil snapshot error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage snapshot error = %v, want ErrBadSnapshot", err)
	}
	if stats := a.Stats(); stats != (impl.AppraiserStats{}) {
		t.Fatalf("stats after failed restore = %+v, want zero", stats)
	}
}
