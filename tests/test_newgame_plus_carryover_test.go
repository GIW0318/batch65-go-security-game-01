package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-14"
)

func newCarryover() *impl.NewGamePlusCarryover {
	return impl.NewNewGamePlusCarryover(impl.CarryoverConfig{NewCurrencyCap: 100, MaxStripRecords: 10})
}

func mustCarryoverItem(t *testing.T, r *impl.NewGamePlusCarryover, spec impl.ItemSpec) {
	t.Helper()
	if err := r.RegisterItem(spec); err != nil {
		t.Fatalf("RegisterItem(%+v) failed: %v", spec, err)
	}
}

func mustLoadCarryoverSave(t *testing.T, r *impl.NewGamePlusCarryover, saveID string, stacks []impl.ItemStack) {
	t.Helper()
	if err := r.LoadSave(saveID, 1, stacks); err != nil {
		t.Fatalf("LoadSave(%q) failed: %v", saveID, err)
	}
}

func mustSettle(t *testing.T, r *impl.NewGamePlusCarryover, saveID string) impl.CarryoverReport {
	t.Helper()
	report, err := r.Settle(saveID)
	if err != nil {
		t.Fatalf("Settle(%q) failed: %v", saveID, err)
	}
	return report
}

func TestRegisterItemValidates(t *testing.T) {
	r := newCarryover()
	if err := r.RegisterItem(impl.ItemSpec{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty item error = %v, want ErrInvalidRequest", err)
	}
	if err := r.RegisterItem(impl.ItemSpec{ID: "x", Kind: 0, Inheritable: true, MaxCarry: 1}); !errors.Is(err, impl.ErrInvalidItem) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidItem", err)
	}
	if err := r.RegisterItem(impl.ItemSpec{ID: "x", Kind: impl.KindItem, Inheritable: true, MaxCarry: -1}); !errors.Is(err, impl.ErrInvalidItem) {
		t.Fatalf("negative carry error = %v, want ErrInvalidItem", err)
	}
	if err := r.RegisterItem(impl.ItemSpec{ID: "x", Kind: impl.KindItem, Inheritable: false, MaxCarry: 0}); !errors.Is(err, impl.ErrInvalidItem) {
		t.Fatalf("missing strip reason error = %v, want ErrInvalidItem", err)
	}
	if err := r.RegisterItem(impl.ItemSpec{ID: "x", Kind: impl.KindCurrency, ConvertRate: 0}); !errors.Is(err, impl.ErrInvalidItem) {
		t.Fatalf("zero convert rate error = %v, want ErrInvalidItem", err)
	}
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "ore", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	if err := r.RegisterItem(impl.ItemSpec{ID: "ore", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5}); !errors.Is(err, impl.ErrItemExists) {
		t.Fatalf("duplicate item error = %v, want ErrItemExists", err)
	}
	item, ok := r.Item("ore")
	if !ok || item.MaxCarry != 5 || !item.Inheritable {
		t.Fatalf("Item(ore) = %+v/%v, want a five-copy inheritable item", item, ok)
	}
	if _, ok := r.Item("ghost"); ok {
		t.Fatal("Item(ghost) reported an unknown item")
	}
	if stats := r.Stats(); stats.Items != 1 {
		t.Fatalf("item count = %d, want 1", stats.Items)
	}
}

func TestRegisterItemOrderAndLookup(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "zeta", Kind: impl.KindItem, Inheritable: true, MaxCarry: 10})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "alpha", Kind: impl.KindCurrency, ConvertRate: 2})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "mid", Kind: impl.KindItem, Inheritable: true, MaxCarry: 3})
	items := r.Items()
	if len(items) != 3 || items[0].ID != "zeta" || items[1].ID != "alpha" || items[2].ID != "mid" {
		t.Fatalf("items = %+v, want registration order zeta/alpha/mid", items)
	}
	alpha, ok := r.Item("alpha")
	if !ok || alpha.Kind != impl.KindCurrency || alpha.ConvertRate != 2 {
		t.Fatalf("Item(alpha) = %+v/%v, want a currency at rate 2", alpha, ok)
	}
	if stats := r.Stats(); stats.Items != 3 {
		t.Fatalf("item count = %d, want 3", stats.Items)
	}
}

func TestLoadSaveValidates(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "ore", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "gem", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	if err := r.LoadSave("", 1, []impl.ItemStack{{ItemID: "ore", Quantity: 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank save error = %v, want ErrInvalidRequest", err)
	}
	if err := r.LoadSave("s1", 0, []impl.ItemStack{{ItemID: "ore", Quantity: 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero cycle error = %v, want ErrInvalidRequest", err)
	}
	if err := r.LoadSave("s1", 1, nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty stacks error = %v, want ErrInvalidRequest", err)
	}
	if err := r.LoadSave("s1", 1, []impl.ItemStack{{ItemID: "ore", Quantity: 0}}); !errors.Is(err, impl.ErrInvalidSave) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidSave", err)
	}
	if err := r.LoadSave("s1", 1, []impl.ItemStack{{ItemID: "ghost", Quantity: 1}}); !errors.Is(err, impl.ErrItemUnknown) {
		t.Fatalf("unknown item error = %v, want ErrItemUnknown", err)
	}
	if err := r.LoadSave("s1", 1, []impl.ItemStack{{ItemID: "ore", Quantity: 1}, {ItemID: "ore", Quantity: 2}}); !errors.Is(err, impl.ErrInvalidSave) {
		t.Fatalf("duplicate stack error = %v, want ErrInvalidSave", err)
	}
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "ore", Quantity: 1}})
	if err := r.LoadSave("s1", 1, []impl.ItemStack{{ItemID: "gem", Quantity: 1}}); !errors.Is(err, impl.ErrSaveExists) {
		t.Fatalf("duplicate save error = %v, want ErrSaveExists", err)
	}
	if stats := r.Stats(); stats.Saves != 1 {
		t.Fatalf("save count = %d, want 1", stats.Saves)
	}
}

func TestLoadSaveStoresStacks(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "ore", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "gem", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "ore", Quantity: 10}, {ItemID: "gem", Quantity: 3}})
	stacks, ok := r.SaveStacks("s1")
	if !ok || len(stacks) != 2 || stacks[0].Quantity != 10 || stacks[1].Quantity != 3 {
		t.Fatalf("SaveStacks = %+v/%v, want ore 10 and gem 3", stacks, ok)
	}
	stacks[0].Quantity = 99
	again, _ := r.SaveStacks("s1")
	if again[0].Quantity != 10 {
		t.Fatalf("stored stack changed through a returned slice: %+v", again)
	}
	if _, ok := r.SaveStacks("ghost"); ok {
		t.Fatal("SaveStacks(ghost) reported an unknown save")
	}
}

func TestSettleTruncatesToMaxCarry(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "ore", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "ore", Quantity: 8}})
	report := mustSettle(t, r, "s1")
	if len(report.Carried) != 1 || report.Carried[0].ItemID != "ore" || report.Carried[0].Quantity != 5 {
		t.Fatalf("carried = %+v, want ore at the five-copy cap", report.Carried)
	}
	if stats := r.Stats(); stats.Carried != 1 || stats.Settled != 1 {
		t.Fatalf("stats = %+v, want one carried stack and one settlement", stats)
	}
}

func TestSettleStripsNonInheritable(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "token", Kind: impl.KindItem, Inheritable: false, StripReason: "bound to the old cycle"})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "token", Quantity: 4}})
	report := mustSettle(t, r, "s1")
	if len(report.Carried) != 0 {
		t.Fatalf("carried = %+v, want none", report.Carried)
	}
	if len(report.Stripped) != 1 || report.Stripped[0].ItemID != "token" || report.Stripped[0].Quantity != 4 {
		t.Fatalf("stripped = %+v, want token with four copies", report.Stripped)
	}
	if stats := r.Stats(); stats.Stripped != 1 || stats.Carried != 0 {
		t.Fatalf("stats = %+v, want one stripped record", stats)
	}
}

func TestSettleConvertsCurrency(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "coin", Kind: impl.KindCurrency, ConvertRate: 3})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "coin", Quantity: 10}})
	report := mustSettle(t, r, "s1")
	if report.Currency != 3 {
		t.Fatalf("currency = %d, want 3", report.Currency)
	}
	if len(report.Carried) != 0 || len(report.Stripped) != 0 {
		t.Fatalf("report = %+v, want no item stacks", report)
	}
	if stats := r.Stats(); stats.Conversions != 1 {
		t.Fatalf("conversion count = %d, want 1", stats.Conversions)
	}
}

func TestSettleCurrencyCap(t *testing.T) {
	r := impl.NewNewGamePlusCarryover(impl.CarryoverConfig{NewCurrencyCap: 7, MaxStripRecords: 10})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "gold", Kind: impl.KindCurrency, ConvertRate: 1})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "shard", Kind: impl.KindCurrency, ConvertRate: 2})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "gold", Quantity: 5}, {ItemID: "shard", Quantity: 10}})
	report := mustSettle(t, r, "s1")
	if report.Currency != 7 {
		t.Fatalf("currency = %d, want the new-cycle cap 7", report.Currency)
	}
	if stats := r.Stats(); stats.Conversions != 2 {
		t.Fatalf("conversion count = %d, want 2", stats.Conversions)
	}
}

func TestSettleIsIdempotent(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "ore", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "ore", Quantity: 8}})
	first := mustSettle(t, r, "s1")
	second := mustSettle(t, r, "s1")
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("second settlement = %+v, want %+v", second, first)
	}
	if stats := r.Stats(); stats.Settled != 1 || stats.Carried != 1 {
		t.Fatalf("stats = %+v, want a single settlement", stats)
	}
	if len(second.Carried) != 1 || second.Carried[0].Quantity != 5 {
		t.Fatalf("second carried = %+v, want ore at 5", second.Carried)
	}
}

func TestSettleUnknownSave(t *testing.T) {
	r := newCarryover()
	if _, err := r.Settle("ghost"); !errors.Is(err, impl.ErrSaveNotFound) {
		t.Fatalf("unknown save settle error = %v, want ErrSaveNotFound", err)
	}
	if stats := r.Stats(); stats.Settled != 0 {
		t.Fatalf("settled count = %d, want 0", stats.Settled)
	}
}

func TestSettleFollowsRegistryOrder(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "z-item", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "a-item", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "m-token", Kind: impl.KindItem, Inheritable: false, StripReason: "old cycle only"})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{
		{ItemID: "a-item", Quantity: 2},
		{ItemID: "m-token", Quantity: 1},
		{ItemID: "z-item", Quantity: 3},
	})
	report := mustSettle(t, r, "s1")
	if len(report.Carried) != 2 || report.Carried[0].ItemID != "z-item" || report.Carried[1].ItemID != "a-item" {
		t.Fatalf("carried = %+v, want registry order z-item then a-item", report.Carried)
	}
	if len(report.Stripped) != 1 || report.Stripped[0].ItemID != "m-token" {
		t.Fatalf("stripped = %+v, want m-token", report.Stripped)
	}
}

func TestReportAndStrippedAccessors(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "ore", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "ore", Quantity: 8}})
	mustLoadCarryoverSave(t, r, "s2", []impl.ItemStack{{ItemID: "ore", Quantity: 2}})
	report := mustSettle(t, r, "s1")
	stored, ok := r.Report("s1")
	if !ok || stored.Currency != report.Currency || len(stored.Carried) != 1 {
		t.Fatalf("Report(s1) = %+v/%v, want the settled report", stored, ok)
	}
	stripped, ok := r.Stripped("s1")
	if !ok || len(stripped) != 0 {
		t.Fatalf("Stripped(s1) = %+v/%v, want an empty present list", stripped, ok)
	}
	if _, ok := r.Report("s2"); ok {
		t.Fatal("Report(s2) reported an unsettled save")
	}
	if _, ok := r.Stripped("s2"); ok {
		t.Fatal("Stripped(s2) reported an unsettled save")
	}
	if _, ok := r.Report("ghost"); ok {
		t.Fatal("Report(ghost) reported an unknown save")
	}
}

func TestSettleRejectsInvalidConfig(t *testing.T) {
	r := impl.NewNewGamePlusCarryover(impl.CarryoverConfig{NewCurrencyCap: -1, MaxStripRecords: 10})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "coin", Kind: impl.KindCurrency, ConvertRate: 1})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "coin", Quantity: 2}})
	if _, err := r.Settle("s1"); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative cap error = %v, want ErrInvalidConfig", err)
	}
	badRecords := impl.NewNewGamePlusCarryover(impl.CarryoverConfig{NewCurrencyCap: 10, MaxStripRecords: -1})
	mustCarryoverItem(t, badRecords, impl.ItemSpec{ID: "token", Kind: impl.KindItem, Inheritable: false, StripReason: "old cycle"})
	mustLoadCarryoverSave(t, badRecords, "s1", []impl.ItemStack{{ItemID: "token", Quantity: 1}})
	if _, err := badRecords.Settle("s1"); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative record bound error = %v, want ErrInvalidConfig", err)
	}
	if stats := r.Stats(); stats.Settled != 0 {
		t.Fatalf("settled count = %d, want 0", stats.Settled)
	}
}

func TestSnapshotRestorePreservesCarryover(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "ore", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "token", Kind: impl.KindItem, Inheritable: false, StripReason: "old cycle"})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "ore", Quantity: 8}, {ItemID: "token", Quantity: 2}})
	mustLoadCarryoverSave(t, r, "s2", []impl.ItemStack{{ItemID: "ore", Quantity: 3}})
	first := mustSettle(t, r, "s1")
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCarryover()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	if _, ok := restored.Item("ore"); !ok {
		t.Fatal("restored registry lost the ore rule")
	}
	stacks, ok := restored.SaveStacks("s2")
	if !ok || len(stacks) != 1 || stacks[0].Quantity != 3 {
		t.Fatalf("restored s2 stacks = %+v/%v, want ore 3", stacks, ok)
	}
	stored, ok := restored.Report("s1")
	if !ok || !reflect.DeepEqual(stored, first) {
		t.Fatalf("restored report = %+v/%v, want %+v", stored, ok, first)
	}
	second := mustSettle(t, restored, "s2")
	if len(second.Carried) != 1 || second.Carried[0].Quantity != 3 {
		t.Fatalf("settlement after restore = %+v, want ore 3", second.Carried)
	}
	again := mustSettle(t, restored, "s1")
	if !reflect.DeepEqual(again, first) {
		t.Fatalf("duplicate settlement after restore = %+v, want %+v", again, first)
	}
}

func TestConcurrentSettleOnce(t *testing.T) {
	r := newCarryover()
	mustCarryoverItem(t, r, impl.ItemSpec{ID: "ore", Kind: impl.KindItem, Inheritable: true, MaxCarry: 5})
	mustLoadCarryoverSave(t, r, "s1", []impl.ItemStack{{ItemID: "ore", Quantity: 8}})
	const workers = 32
	var wg sync.WaitGroup
	reports := make(chan impl.CarryoverReport, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			report, err := r.Settle("s1")
			reports <- report
			errs <- err
		}()
	}
	wg.Wait()
	close(reports)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent settle error = %v, want nil", err)
		}
	}
	var want impl.CarryoverReport
	first := true
	for report := range reports {
		if len(report.Carried) != 1 || report.Carried[0].Quantity != 5 {
			t.Fatalf("report = %+v, want ore at 5", report)
		}
		if first {
			want = report
			first = false
			continue
		}
		if !reflect.DeepEqual(report, want) {
			t.Fatalf("concurrent reports diverged: %+v vs %+v", report, want)
		}
	}
	if stats := r.Stats(); stats.Settled != 1 {
		t.Fatalf("settled count = %d, want 1", stats.Settled)
	}
}
