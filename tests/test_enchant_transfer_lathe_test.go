package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-dev-08"
)

func newLathe(slots int) *impl.EnchantTransferLathe {
	return impl.NewEnchantTransferLathe(impl.TransferConfig{
		SlotBudget:       slots,
		MaxRank:          5,
		DecayPerRank:     10,
		DecayPerTransfer: 5,
		MinStrength:      10,
		MaxTransferChain: 2,
	})
}

func mustEquipment(t *testing.T, l *impl.EnchantTransferLathe, itemID, ownerID string) {
	t.Helper()
	if err := l.RegisterEquipment(itemID, ownerID); err != nil {
		t.Fatalf("RegisterEquipment(%q, %q) failed: %v", itemID, ownerID, err)
	}
}

func mustEquip(t *testing.T, l *impl.EnchantTransferLathe, itemID, slot string, enchant impl.Enchantment) {
	t.Helper()
	if err := l.Equip(itemID, slot, enchant); err != nil {
		t.Fatalf("Equip(%q, %q) failed: %v", itemID, slot, err)
	}
}

func fireEnchant() impl.Enchantment {
	return impl.Enchantment{EnchantID: "fire", Rank: 2, Strength: 100}
}

func TestRegisterEquipmentValidation(t *testing.T) {
	l := newLathe(2)
	if err := l.RegisterEquipment(" ", "player-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank item error = %v, want ErrInvalidRequest", err)
	}
	if err := l.RegisterEquipment("item-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank owner error = %v, want ErrInvalidRequest", err)
	}
	mustEquipment(t, l, "item-1", "player-1")
	if err := l.RegisterEquipment("item-1", "player-1"); !errors.Is(err, impl.ErrEquipmentExists) {
		t.Fatalf("duplicate equipment error = %v, want ErrEquipmentExists", err)
	}
}

func TestEquipValidatesInputAndOccupiedSlot(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	if err := l.Equip("item-1", " ", fireEnchant()); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank slot error = %v, want ErrInvalidRequest", err)
	}
	if err := l.Equip("item-1", "slot-a", impl.Enchantment{Rank: 2, Strength: 100}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank enchant error = %v, want ErrInvalidRequest", err)
	}
	if err := l.Equip("item-ghost", "slot-a", fireEnchant()); !errors.Is(err, impl.ErrEquipmentNotFound) {
		t.Fatalf("unknown equipment error = %v, want ErrEquipmentNotFound", err)
	}
	if err := l.Equip("item-1", "slot-a", impl.Enchantment{EnchantID: "fire", Rank: 0, Strength: 100}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero rank error = %v, want ErrInvalidRequest", err)
	}
	if err := l.Equip("item-1", "slot-a", impl.Enchantment{EnchantID: "fire", Rank: 6, Strength: 100}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("rank above max error = %v, want ErrInvalidRequest", err)
	}
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	if err := l.Equip("item-1", "slot-a", impl.Enchantment{EnchantID: "ice", Rank: 1, Strength: 40}); !errors.Is(err, impl.ErrSlotOccupied) {
		t.Fatalf("occupied slot error = %v, want ErrSlotOccupied", err)
	}
}

func TestEquipEnforcesSlotBudget(t *testing.T) {
	l := newLathe(1)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	if err := l.Equip("item-1", "slot-b", impl.Enchantment{EnchantID: "ice", Rank: 1, Strength: 40}); !errors.Is(err, impl.ErrSlotBudget) {
		t.Fatalf("slot budget error = %v, want ErrSlotBudget", err)
	}
	equipment, ok := l.Inspect("item-1")
	if !ok || len(equipment.Enchants) != 1 {
		t.Fatalf("Inspect = %+v/%v, want one enchant", equipment, ok)
	}
}

func TestBeginTransferValidatesRefsAndBinding(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-2")
	mustEquipment(t, l, "item-3", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	if _, err := l.BeginTransfer(1, "", "item-1", "slot-a", "item-3", "slot-b"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	if _, err := l.BeginTransfer(2, "player-1", "item-ghost", "slot-a", "item-3", "slot-b"); !errors.Is(err, impl.ErrEquipmentNotFound) {
		t.Fatalf("unknown source error = %v, want ErrEquipmentNotFound", err)
	}
	if _, err := l.BeginTransfer(3, "player-1", "item-1", "slot-a", "item-ghost", "slot-b"); !errors.Is(err, impl.ErrEquipmentNotFound) {
		t.Fatalf("unknown target error = %v, want ErrEquipmentNotFound", err)
	}
	if _, err := l.BeginTransfer(4, "player-1", "item-1", "slot-a", "item-2", "slot-b"); !errors.Is(err, impl.ErrBindingMismatch) {
		t.Fatalf("foreign target error = %v, want ErrBindingMismatch", err)
	}
	if _, err := l.BeginTransfer(5, "player-1", "item-1", "slot-b", "item-3", "slot-b"); !errors.Is(err, impl.ErrNoEnchant) {
		t.Fatalf("empty source slot error = %v, want ErrNoEnchant", err)
	}
}

func TestBeginTransferComputesRetainedStrength(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	preview, err := l.BeginTransfer(1, "player-1", "item-1", "slot-a", "item-2", "slot-b")
	if err != nil {
		t.Fatalf("BeginTransfer failed: %v", err)
	}
	if preview.Strength != 80 {
		t.Fatalf("retained strength = %d, want 80", preview.Strength)
	}
	if preview.EnchantID != "fire" || preview.Extractions != 0 || preview.TargetSlot != "slot-b" {
		t.Fatalf("preview = %+v, want fire with zero prior transfers", preview)
	}
	source, ok := l.Inspect("item-1")
	if !ok || len(source.Enchants) != 0 || !source.Locked {
		t.Fatalf("source after begin = %+v/%v, want locked and empty", source, ok)
	}
	target, ok := l.Inspect("item-2")
	if !ok || target.Locked {
		t.Fatalf("target after begin = %+v/%v, want unlocked", target, ok)
	}
}

func TestBeginTransferRejectsConflictingSlot(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	mustEquip(t, l, "item-2", "slot-b", impl.Enchantment{EnchantID: "ice", Rank: 1, Strength: 50})
	if _, err := l.BeginTransfer(1, "player-1", "item-1", "slot-a", "item-2", "slot-b"); !errors.Is(err, impl.ErrSlotConflict) {
		t.Fatalf("slot conflict error = %v, want ErrSlotConflict", err)
	}
	source, ok := l.Inspect("item-1")
	if !ok || source.Enchants["slot-a"].EnchantID != "fire" {
		t.Fatalf("source after conflict = %+v/%v, want fire still in slot-a", source, ok)
	}
	target, ok := l.Inspect("item-2")
	if !ok || target.Enchants["slot-b"].EnchantID != "ice" {
		t.Fatalf("target after conflict = %+v/%v, want ice untouched", target, ok)
	}
}

func TestBeginTransferReplayIsIdempotent(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	first, err := l.BeginTransfer(5, "player-1", "item-1", "slot-a", "item-2", "slot-b")
	if err != nil {
		t.Fatalf("first BeginTransfer failed: %v", err)
	}
	second, err := l.BeginTransfer(5, "player-1", "item-1", "slot-a", "item-2", "slot-b")
	if err != nil {
		t.Fatalf("replayed BeginTransfer failed: %v", err)
	}
	if second != first {
		t.Fatalf("replayed preview = %+v, want %+v", second, first)
	}
	if stats := l.Stats(); stats.Pending != 1 {
		t.Fatalf("pending count = %d, want 1", stats.Pending)
	}
}

func TestBeginTransferRejectsConflictingReplay(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-1")
	mustEquipment(t, l, "item-3", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	if _, err := l.BeginTransfer(5, "player-1", "item-1", "slot-a", "item-2", "slot-b"); err != nil {
		t.Fatalf("first BeginTransfer failed: %v", err)
	}
	if _, err := l.BeginTransfer(5, "player-1", "item-1", "slot-a", "item-3", "slot-b"); !errors.Is(err, impl.ErrDuplicateRequest) {
		t.Fatalf("conflicting replay error = %v, want ErrDuplicateRequest", err)
	}
}

func TestBeginTransferEnforcesChainLimit(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-1")
	mustEquip(t, l, "item-1", "slot-a", impl.Enchantment{EnchantID: "fire", Rank: 2, Strength: 100, Extractions: 2})
	if _, err := l.BeginTransfer(1, "player-1", "item-1", "slot-a", "item-2", "slot-b"); !errors.Is(err, impl.ErrTransferLimit) {
		t.Fatalf("chain limit error = %v, want ErrTransferLimit", err)
	}
	source, ok := l.Inspect("item-1")
	if !ok || source.Enchants["slot-a"].EnchantID != "fire" {
		t.Fatalf("source after limit = %+v/%v, want fire untouched", source, ok)
	}
}

func TestCommitWritesEnchantToTarget(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	if _, err := l.BeginTransfer(1, "player-1", "item-1", "slot-a", "item-2", "slot-b"); err != nil {
		t.Fatalf("BeginTransfer failed: %v", err)
	}
	result, err := l.CommitTransfer(1)
	if err != nil {
		t.Fatalf("CommitTransfer failed: %v", err)
	}
	if result.Preview.EnchantID != "fire" {
		t.Fatalf("result = %+v, want fire", result)
	}
	target, ok := l.Inspect("item-2")
	if !ok {
		t.Fatal("target missing")
	}
	written, ok := target.Enchants["slot-b"]
	if !ok || written.EnchantID != "fire" || written.Strength != 80 || written.Extractions != 1 {
		t.Fatalf("target enchant = %+v/%v, want fire at 80 with one extraction", written, ok)
	}
	source, ok := l.Inspect("item-1")
	if !ok || len(source.Enchants) != 0 || source.Locked {
		t.Fatalf("source after commit = %+v/%v, want empty and unlocked", source, ok)
	}
	if stats := l.Stats(); stats.Transfers != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want one transfer and no pending", stats)
	}
}

func TestCommitConflictRollsBackSource(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	if _, err := l.BeginTransfer(6, "player-1", "item-1", "slot-a", "item-2", "slot-b"); err != nil {
		t.Fatalf("BeginTransfer failed: %v", err)
	}
	mustEquip(t, l, "item-2", "slot-b", impl.Enchantment{EnchantID: "ice", Rank: 1, Strength: 50})
	if _, err := l.CommitTransfer(6); !errors.Is(err, impl.ErrSlotConflict) {
		t.Fatalf("commit conflict error = %v, want ErrSlotConflict", err)
	}
	source, ok := l.Inspect("item-1")
	if !ok || source.Enchants["slot-a"].EnchantID != "fire" {
		t.Fatalf("source after rollback = %+v/%v, want fire restored", source, ok)
	}
	target, ok := l.Inspect("item-2")
	if !ok || target.Enchants["slot-b"].EnchantID != "ice" {
		t.Fatalf("target after rollback = %+v/%v, want ice kept", target, ok)
	}
	if _, ok := l.Pending(6); ok {
		t.Fatal("request 6 should be dropped after rollback")
	}
}

func TestCommitRejectsUnknownRequest(t *testing.T) {
	l := newLathe(2)
	if _, err := l.CommitTransfer(99); !errors.Is(err, impl.ErrTransferUnknown) {
		t.Fatalf("unknown commit error = %v, want ErrTransferUnknown", err)
	}
	if err := l.CancelTransfer(99); !errors.Is(err, impl.ErrTransferUnknown) {
		t.Fatalf("unknown cancel error = %v, want ErrTransferUnknown", err)
	}
}

func TestCancelRestoresSourceEnchant(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	if _, err := l.BeginTransfer(3, "player-1", "item-1", "slot-a", "item-2", "slot-b"); err != nil {
		t.Fatalf("BeginTransfer failed: %v", err)
	}
	if err := l.CancelTransfer(3); err != nil {
		t.Fatalf("CancelTransfer failed: %v", err)
	}
	source, ok := l.Inspect("item-1")
	if !ok || source.Locked {
		t.Fatalf("source after cancel = %+v/%v, want unlocked", source, ok)
	}
	restored, ok := source.Enchants["slot-a"]
	if !ok || restored.EnchantID != "fire" || restored.Strength != 100 || restored.Extractions != 0 {
		t.Fatalf("restored enchant = %+v/%v, want fire at 100", restored, ok)
	}
	if _, err := l.CommitTransfer(3); !errors.Is(err, impl.ErrTransferUnknown) {
		t.Fatalf("commit after cancel error = %v, want ErrTransferUnknown", err)
	}
}

func TestSnapshotRestorePreservesPendingTransfer(t *testing.T) {
	l := newLathe(2)
	mustEquipment(t, l, "item-1", "player-1")
	mustEquipment(t, l, "item-2", "player-1")
	mustEquip(t, l, "item-1", "slot-a", fireEnchant())
	if _, err := l.BeginTransfer(4, "player-1", "item-1", "slot-a", "item-2", "slot-b"); err != nil {
		t.Fatalf("BeginTransfer failed: %v", err)
	}
	payload, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLathe(2)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	preview, ok := restored.Pending(4)
	if !ok || preview.Strength != 80 || preview.EnchantID != "fire" {
		t.Fatalf("restored pending = %+v/%v, want fire at 80", preview, ok)
	}
	if _, err := restored.CommitTransfer(4); err != nil {
		t.Fatalf("commit after restore failed: %v", err)
	}
	target, ok := restored.Inspect("item-2")
	if !ok || target.Enchants["slot-b"].Strength != 80 {
		t.Fatalf("target after restored commit = %+v/%v, want fire", target, ok)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	l := newLathe(2)
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil snapshot error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage snapshot error = %v, want ErrBadSnapshot", err)
	}
	if stats := l.Stats(); stats != (impl.LatheStats{}) {
		t.Fatalf("stats after failed restore = %+v, want zero", stats)
	}
}
