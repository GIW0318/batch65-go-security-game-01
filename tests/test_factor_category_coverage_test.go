package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-safety-auth-02"
)

func newCoverage(minCategories int) *impl.FactorCategoryCoverage {
	return impl.NewFactorCategoryCoverage(impl.FactorCoverageConfig{MinCategories: minCategories})
}

func registerFactor(t *testing.T, f *impl.FactorCategoryCoverage, id, category, material string, enabled bool) {
	t.Helper()
	err := f.RegisterFactor(impl.Factor{
		FactorID: id,
		Category: category,
		Material: material,
		Enabled:  enabled,
	})
	if err != nil {
		t.Fatalf("RegisterFactor(%q) failed: %v", id, err)
	}
}

func sameReport(a, b impl.CoverageReport) bool {
	if a.DistinctCategories != b.DistinctCategories || a.CountedFactors != b.CountedFactors ||
		a.IgnoredDuplicates != b.IgnoredDuplicates || a.Satisfied != b.Satisfied ||
		a.Status != b.Status || len(a.Categories) != len(b.Categories) {
		return false
	}
	for i := range a.Categories {
		if a.Categories[i] != b.Categories[i] {
			return false
		}
	}
	return true
}

func TestRegisterValidatesFactor(t *testing.T) {
	f := newCoverage(2)
	if err := f.RegisterFactor(impl.Factor{FactorID: "", Category: impl.CategoryKnowledge, Material: "m-1", Enabled: true}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank factor error = %v, want ErrInvalidRequest", err)
	}
	if err := f.RegisterFactor(impl.Factor{FactorID: "f-1", Category: impl.CategoryKnowledge, Material: ""}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank material error = %v, want ErrInvalidRequest", err)
	}
	if err := f.RegisterFactor(impl.Factor{FactorID: "f-2", Category: "biometric", Material: "m-2"}); !errors.Is(err, impl.ErrUnknownCategory) {
		t.Fatalf("unknown category error = %v, want ErrUnknownCategory", err)
	}
	if stats := f.Stats(); stats.Registered != 0 {
		t.Fatalf("registered = %d, want 0", stats.Registered)
	}
}

func TestRegisterRejectsDuplicateID(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "f-1", impl.CategoryKnowledge, "m-1", true)
	err := f.RegisterFactor(impl.Factor{FactorID: "f-1", Category: impl.CategoryPossession, Material: "m-2", Enabled: true})
	if !errors.Is(err, impl.ErrFactorExists) {
		t.Fatalf("duplicate factor error = %v, want ErrFactorExists", err)
	}
	got, ok := f.Factor("f-1")
	if !ok || got.Category != impl.CategoryKnowledge || got.Material != "m-1" {
		t.Fatalf("factor after duplicate = %+v/%v, want the original knowledge factor", got, ok)
	}
}

func TestRegisterRecordsDisabledState(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "f-1", impl.CategoryKnowledge, "m-1", true)
	registerFactor(t, f, "f-2", impl.CategoryPossession, "m-2", false)
	got, ok := f.Factor("f-2")
	if !ok || got.Enabled || got.Category != impl.CategoryPossession {
		t.Fatalf("registered factor = %+v/%v, want a disabled possession factor", got, ok)
	}
	stats := f.Stats()
	if stats.Enabled != 1 || stats.Disabled != 1 {
		t.Fatalf("stats = %+v, want one enabled and one disabled factor", stats)
	}
}

func TestEnableDisableToggles(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "f-1", impl.CategoryKnowledge, "m-1", true)
	if err := f.DisableFactor("f-1"); err != nil {
		t.Fatalf("DisableFactor failed: %v", err)
	}
	if got, _ := f.Factor("f-1"); got.Enabled {
		t.Fatal("disabled factor still reports enabled")
	}
	if err := f.DisableFactor("f-1"); err != nil {
		t.Fatalf("repeated disable failed: %v", err)
	}
	if err := f.EnableFactor("f-1"); err != nil {
		t.Fatalf("EnableFactor failed: %v", err)
	}
	if got, _ := f.Factor("f-1"); !got.Enabled {
		t.Fatal("enabled factor still reports disabled")
	}
	if err := f.EnableFactor("f-1"); err != nil {
		t.Fatalf("repeated enable failed: %v", err)
	}
	if err := f.DisableFactor("f-missing"); !errors.Is(err, impl.ErrFactorNotFound) {
		t.Fatalf("unknown disable error = %v, want ErrFactorNotFound", err)
	}
}

func TestFactorLookupAndCategoryListing(t *testing.T) {
	f := newCoverage(3)
	registerFactor(t, f, "f-2", impl.CategoryPossession, "m-2", true)
	registerFactor(t, f, "f-1", impl.CategoryKnowledge, "m-1", true)
	registerFactor(t, f, "f-3", impl.CategoryPossession, "m-3", true)

	possession := f.FactorsInCategory(impl.CategoryPossession)
	if len(possession) != 2 || possession[0].FactorID != "f-2" || possession[1].FactorID != "f-3" {
		t.Fatalf("possession factors = %+v, want f-2 then f-3", possession)
	}
	if none := f.FactorsInCategory("biometric"); len(none) != 0 {
		t.Fatalf("unknown category factors = %+v, want empty", none)
	}
	if _, ok := f.Factor("f-missing"); ok {
		t.Fatal("Factor returned an unknown identifier")
	}
}

func TestCoverageMeetsRequirement(t *testing.T) {
	f := newCoverage(3)
	registerFactor(t, f, "k-1", impl.CategoryKnowledge, "m-1", true)
	registerFactor(t, f, "p-1", impl.CategoryPossession, "m-2", true)
	registerFactor(t, f, "i-1", impl.CategoryInherence, "m-3", true)

	report := f.Coverage()
	if report.DistinctCategories != 3 || report.CountedFactors != 3 || report.IgnoredDuplicates != 0 {
		t.Fatalf("coverage counts = %+v, want three counted factors", report)
	}
	if !report.Satisfied || report.Status != impl.CoverageSatisfied {
		t.Fatalf("coverage conclusion = %+v, want satisfied", report)
	}
	want := []string{impl.CategoryKnowledge, impl.CategoryPossession, impl.CategoryInherence}
	if len(report.Categories) != len(want) {
		t.Fatalf("categories = %v, want %v", report.Categories, want)
	}
	for i := range want {
		if report.Categories[i] != want[i] {
			t.Fatalf("categories = %v, want %v", report.Categories, want)
		}
	}
	if again := f.Coverage(); !sameReport(report, again) {
		t.Fatalf("repeated coverage = %+v, want %+v", again, report)
	}
}

func TestCoverageShortOfRequirement(t *testing.T) {
	f := newCoverage(3)
	registerFactor(t, f, "k-1", impl.CategoryKnowledge, "m-1", true)
	registerFactor(t, f, "p-1", impl.CategoryPossession, "m-2", true)

	report := f.Coverage()
	if report.DistinctCategories != 2 || report.Satisfied || report.Status != impl.CoverageNeedsMore {
		t.Fatalf("coverage = %+v, want two categories and needs_more", report)
	}
	if f.Status() != impl.CoverageNeedsMore {
		t.Fatalf("Status = %q, want %q", f.Status(), impl.CoverageNeedsMore)
	}
}

func TestRequirementBoundary(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "k-1", impl.CategoryKnowledge, "m-1", true)
	registerFactor(t, f, "i-1", impl.CategoryInherence, "m-2", true)

	report := f.Coverage()
	if report.DistinctCategories != 2 || !report.Satisfied {
		t.Fatalf("coverage = %+v, want the two-category boundary to be satisfied", report)
	}
	if f.Status() != impl.CoverageSatisfied {
		t.Fatalf("Status = %q, want %q", f.Status(), impl.CoverageSatisfied)
	}
}

func TestNonPositiveRequirementActsAsOne(t *testing.T) {
	zero := newCoverage(0)
	registerFactor(t, zero, "k-1", impl.CategoryKnowledge, "m-1", true)
	if report := zero.Coverage(); !report.Satisfied || report.Status != impl.CoverageSatisfied {
		t.Fatalf("zero requirement coverage = %+v, want satisfied by one category", report)
	}
	negative := newCoverage(-2)
	registerFactor(t, negative, "i-1", impl.CategoryInherence, "m-2", true)
	if report := negative.Coverage(); !report.Satisfied {
		t.Fatalf("negative requirement coverage = %+v, want satisfied by one category", report)
	}
}

func TestSameCategoryFactorsDoNotAddCoverage(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "k-1", impl.CategoryKnowledge, "m-1", true)
	registerFactor(t, f, "k-2", impl.CategoryKnowledge, "m-2", true)
	registerFactor(t, f, "k-3", impl.CategoryKnowledge, "m-3", true)

	report := f.Coverage()
	if report.DistinctCategories != 1 || report.CountedFactors != 3 {
		t.Fatalf("coverage = %+v, want one category counting three factors", report)
	}
	if report.Satisfied || report.Status != impl.CoverageNeedsMore {
		t.Fatalf("coverage conclusion = %+v, want needs_more", report)
	}
	if len(report.Categories) != 1 || report.Categories[0] != impl.CategoryKnowledge {
		t.Fatalf("categories = %v, want only knowledge", report.Categories)
	}
}

func TestRemoveFactorRecomputesStatus(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "k-1", impl.CategoryKnowledge, "m-1", true)
	registerFactor(t, f, "p-1", impl.CategoryPossession, "m-2", true)
	if report := f.Coverage(); !report.Satisfied {
		t.Fatalf("initial coverage = %+v, want satisfied", report)
	}
	if err := f.RemoveFactor("p-1"); err != nil {
		t.Fatalf("RemoveFactor failed: %v", err)
	}
	report := f.Coverage()
	if report.DistinctCategories != 1 || report.CountedFactors != 1 || report.Satisfied {
		t.Fatalf("coverage after removal = %+v, want one category and needs_more", report)
	}
	if report.Status != impl.CoverageNeedsMore {
		t.Fatalf("status after removal = %q, want %q", report.Status, impl.CoverageNeedsMore)
	}
	if stats := f.Stats(); stats.Recomputations < 1 {
		t.Fatalf("recomputations = %d, want at least one", stats.Recomputations)
	}
}

func TestRemoveUnknownAndDoubleRemove(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "k-1", impl.CategoryKnowledge, "m-1", true)
	if err := f.RemoveFactor("f-missing"); !errors.Is(err, impl.ErrFactorNotFound) {
		t.Fatalf("unknown removal error = %v, want ErrFactorNotFound", err)
	}
	if err := f.RemoveFactor("k-1"); err != nil {
		t.Fatalf("RemoveFactor failed: %v", err)
	}
	if err := f.RemoveFactor("k-1"); !errors.Is(err, impl.ErrFactorNotFound) {
		t.Fatalf("second removal error = %v, want ErrFactorNotFound", err)
	}
	if _, ok := f.Factor("k-1"); ok {
		t.Fatal("removed factor is still returned")
	}
}

func TestStatsCountsFactors(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "k-1", impl.CategoryKnowledge, "m-1", true)
	registerFactor(t, f, "p-1", impl.CategoryPossession, "m-2", true)
	registerFactor(t, f, "i-1", impl.CategoryInherence, "m-3", false)
	if err := f.DisableFactor("p-1"); err != nil {
		t.Fatalf("DisableFactor failed: %v", err)
	}
	stats := f.Stats()
	if stats.Registered != 3 || stats.Enabled != 1 || stats.Disabled != 2 || stats.Materials != 3 {
		t.Fatalf("stats = %+v, want three registered, one enabled and three materials", stats)
	}
}

func TestSnapshotRestorePreservesCoverage(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "k-1", impl.CategoryKnowledge, "m-1", true)
	registerFactor(t, f, "p-1", impl.CategoryPossession, "m-2", true)
	registerFactor(t, f, "i-1", impl.CategoryInherence, "m-3", true)
	before := f.Coverage()
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCoverage(3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != f.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), f.Config())
	}
	after := restored.Coverage()
	if !sameReport(before, after) {
		t.Fatalf("restored coverage = %+v, want %+v", after, before)
	}
	if restored.Stats().Registered != f.Stats().Registered ||
		restored.Stats().Enabled != f.Stats().Enabled ||
		restored.Stats().Disabled != f.Stats().Disabled ||
		restored.Stats().Materials != f.Stats().Materials {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), f.Stats())
	}
	if got, ok := restored.Factor("p-1"); !ok || got.Material != "m-2" || !got.Enabled {
		t.Fatalf("restored factor = %+v/%v, want p-1 with material m-2", got, ok)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	f := newCoverage(2)
	registerFactor(t, f, "k-1", impl.CategoryKnowledge, "m-1", true)
	before := f.Coverage()
	if err := f.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := f.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := f.Coverage(); !sameReport(before, after) {
		t.Fatalf("coverage after malformed restore = %+v, want %+v", after, before)
	}
	if _, ok := f.Factor("k-1"); !ok {
		t.Fatal("malformed restore dropped the registered factor")
	}
}
