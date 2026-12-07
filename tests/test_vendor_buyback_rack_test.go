package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-15"
)

func newRack(slots int) *impl.VendorBuybackRack {
	return impl.NewVendorBuybackRack(impl.RackConfig{Slots: slots, FloorPrice: 10, MaxHoldFrames: 5})
}

func mustSell(t *testing.T, r *impl.VendorBuybackRack, requestID, itemID string, price, frame int) impl.RackEntry {
	t.Helper()
	entry, err := r.Sell(impl.SaleRequest{RequestID: requestID, ItemID: itemID, Price: price, Frame: frame})
	if err != nil {
		t.Fatalf("Sell(%q, %q, %d, %d) failed: %v", requestID, itemID, price, frame, err)
	}
	return entry
}

func TestSellValidatesConfigAndRequest(t *testing.T) {
	bad := impl.NewVendorBuybackRack(impl.RackConfig{})
	if _, err := bad.Sell(impl.SaleRequest{RequestID: "r1", ItemID: "sword", Price: 100, Frame: 10}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero slot config error = %v, want ErrInvalidConfig", err)
	}
	r := newRack(3)
	if _, err := r.Sell(impl.SaleRequest{RequestID: "", ItemID: "sword", Price: 100, Frame: 10}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Sell(impl.SaleRequest{RequestID: "r1", ItemID: "", Price: 100, Frame: 10}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank item error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Sell(impl.SaleRequest{RequestID: "r1", ItemID: "sword", Price: 0, Frame: 10}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero price error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Sell(impl.SaleRequest{RequestID: "r1", ItemID: "sword", Price: 100, Frame: -1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative frame error = %v, want ErrInvalidRequest", err)
	}
	entry := mustSell(t, r, "r1", "sword", 100, 10)
	if entry.Status != impl.EntryOnRack || entry.Slot != 0 || entry.ExpireFrame != 15 {
		t.Fatalf("entry = %+v, want on rack in slot 0 expiring at 15", entry)
	}
	if stats := r.Stats(); stats.Sold != 1 {
		t.Fatalf("sold count = %d, want 1", stats.Sold)
	}
}

func TestSellPlacesEntryInSlot(t *testing.T) {
	r := newRack(3)
	first := mustSell(t, r, "r1", "sword", 100, 1)
	second := mustSell(t, r, "r2", "shield", 50, 2)
	if first.Slot != 0 || second.Slot != 1 {
		t.Fatalf("slots = %d/%d, want 0/1", first.Slot, second.Slot)
	}
	status := r.Occupancy(2)
	if status.Slots != 3 || status.Occupied != 2 || status.Records != 2 {
		t.Fatalf("occupancy = %+v, want 3 slots with 2 occupied", status)
	}
}

func TestSellDuplicateRequestIdempotent(t *testing.T) {
	r := newRack(3)
	first := mustSell(t, r, "r1", "sword", 100, 10)
	again, err := r.Sell(impl.SaleRequest{RequestID: "r1", ItemID: "shield", Price: 50, Frame: 12})
	if err != nil {
		t.Fatalf("duplicate sale failed: %v", err)
	}
	if again.ItemID != first.ItemID || again.Price != first.Price || again.SaleFrame != 10 || again.ExpireFrame != 15 {
		t.Fatalf("duplicate entry = %+v, want the first entry %+v", again, first)
	}
	status := r.Occupancy(12)
	if status.Occupied != 1 {
		t.Fatalf("occupied = %d, want 1", status.Occupied)
	}
	if stats := r.Stats(); stats.Sold != 1 {
		t.Fatalf("sold count = %d, want 1", stats.Sold)
	}
}

func TestQuoteFallsWithFrames(t *testing.T) {
	r := newRack(3)
	mustSell(t, r, "r1", "sword", 100, 10)
	if price, err := r.Quote("r1", 10); err != nil || price != 100 {
		t.Fatalf("quote at sale frame = %d/%v, want 100", price, err)
	}
	if price, err := r.Quote("r1", 15); err != nil || price != 95 {
		t.Fatalf("quote at expire frame = %d/%v, want 95", price, err)
	}
	if _, err := r.Quote("r1", 9); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("quote before sale error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Quote("r1", 16); !errors.Is(err, impl.ErrEntryExpired) {
		t.Fatalf("quote after expiry error = %v, want ErrEntryExpired", err)
	}
	if stats := r.Stats(); stats.Expired != 1 {
		t.Fatalf("expired count = %d, want 1", stats.Expired)
	}
}

func TestBuybackPaysAndFreesSlot(t *testing.T) {
	r := newRack(3)
	mustSell(t, r, "r1", "sword", 100, 10)
	receipt, err := r.Buyback("r1", 14)
	if err != nil {
		t.Fatalf("Buyback failed: %v", err)
	}
	if receipt.RequestID != "r1" || receipt.ItemID != "sword" || receipt.Paid != 96 || receipt.Frame != 14 {
		t.Fatalf("receipt = %+v, want 96 paid at frame 14", receipt)
	}
	if status := r.Occupancy(14); status.Occupied != 0 {
		t.Fatalf("occupied after buyback = %d, want 0", status.Occupied)
	}
	entry, ok := r.Lookup("r1")
	if !ok || entry.Status != impl.EntryBought {
		t.Fatalf("entry after buyback = %+v/%v, want bought", entry, ok)
	}
	if stats := r.Stats(); stats.Bought != 1 {
		t.Fatalf("bought count = %d, want 1", stats.Bought)
	}
}

func TestBuybackTwiceRejected(t *testing.T) {
	r := newRack(3)
	mustSell(t, r, "r1", "sword", 100, 10)
	if _, err := r.Buyback("r1", 11); err != nil {
		t.Fatalf("first buyback failed: %v", err)
	}
	if _, err := r.Buyback("r1", 12); !errors.Is(err, impl.ErrEntryBought) {
		t.Fatalf("second buyback error = %v, want ErrEntryBought", err)
	}
	if _, err := r.Query("r1", 12); !errors.Is(err, impl.ErrEntryBought) {
		t.Fatalf("query after buyback error = %v, want ErrEntryBought", err)
	}
	if _, err := r.Quote("r1", 12); !errors.Is(err, impl.ErrEntryBought) {
		t.Fatalf("quote after buyback error = %v, want ErrEntryBought", err)
	}
}

func TestQueryPurgesExpiredEntry(t *testing.T) {
	r := newRack(3)
	mustSell(t, r, "r1", "sword", 100, 10)
	if _, err := r.Query("r1", 16); !errors.Is(err, impl.ErrEntryExpired) {
		t.Fatalf("expired query error = %v, want ErrEntryExpired", err)
	}
	if status := r.Occupancy(16); status.Occupied != 0 {
		t.Fatalf("occupied after purge = %d, want 0", status.Occupied)
	}
	entry, ok := r.Lookup("r1")
	if !ok || entry.Status != impl.EntryExpired {
		t.Fatalf("entry after expiry = %+v/%v, want expired", entry, ok)
	}
	if stats := r.Stats(); stats.Expired != 1 {
		t.Fatalf("expired count = %d, want 1", stats.Expired)
	}
}

func TestEntriesExcludesExpired(t *testing.T) {
	r := newRack(3)
	mustSell(t, r, "r1", "sword", 100, 1)
	mustSell(t, r, "r2", "shield", 50, 5)
	entries := r.Entries(7)
	if len(entries) != 1 || entries[0].RequestID != "r2" {
		t.Fatalf("entries = %+v, want only r2", entries)
	}
	if stats := r.Stats(); stats.Expired != 1 {
		t.Fatalf("expired count = %d, want 1", stats.Expired)
	}
}

func TestEvictsOldestWhenFull(t *testing.T) {
	r := newRack(2)
	mustSell(t, r, "r1", "sword", 100, 1)
	mustSell(t, r, "r2", "shield", 50, 2)
	third := mustSell(t, r, "r3", "helm", 40, 3)
	if third.Slot != 0 {
		t.Fatalf("new entry slot = %d, want the released slot 0", third.Slot)
	}
	if _, err := r.Query("r1", 3); !errors.Is(err, impl.ErrEntryEvicted) {
		t.Fatalf("evicted query error = %v, want ErrEntryEvicted", err)
	}
	entries := r.Entries(3)
	if len(entries) != 2 || entries[0].RequestID != "r2" || entries[1].RequestID != "r3" {
		t.Fatalf("entries = %+v, want r2 then r3", entries)
	}
	if stats := r.Stats(); stats.Evicted != 1 {
		t.Fatalf("evicted count = %d, want 1", stats.Evicted)
	}
}

func TestEvictionTieByRequestID(t *testing.T) {
	r := newRack(2)
	mustSell(t, r, "r-b", "sword", 100, 1)
	mustSell(t, r, "r-a", "shield", 50, 1)
	mustSell(t, r, "r-c", "helm", 40, 2)
	if _, err := r.Query("r-a", 2); !errors.Is(err, impl.ErrEntryEvicted) {
		t.Fatalf("tie eviction error = %v, want ErrEntryEvicted for r-a", err)
	}
	if _, err := r.Query("r-b", 2); err != nil {
		t.Fatalf("r-b query failed: %v", err)
	}
}

func TestResellSameItemAfterBuyback(t *testing.T) {
	r := newRack(2)
	mustSell(t, r, "r1", "sword", 100, 10)
	if _, err := r.Buyback("r1", 11); err != nil {
		t.Fatalf("Buyback failed: %v", err)
	}
	second := mustSell(t, r, "r2", "sword", 100, 12)
	if second.Status != impl.EntryOnRack {
		t.Fatalf("resold entry = %+v, want on rack", second)
	}
	if _, err := r.Query("r1", 12); !errors.Is(err, impl.ErrEntryBought) {
		t.Fatalf("old request after resale error = %v, want ErrEntryBought", err)
	}
	entry, err := r.Query("r2", 12)
	if err != nil || entry.ItemID != "sword" {
		t.Fatalf("new request query = %+v/%v, want the resold sword", entry, err)
	}
}

func TestUnknownRequestRejected(t *testing.T) {
	r := newRack(2)
	if _, err := r.Query("ghost", 10); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown query error = %v, want ErrEntryNotFound", err)
	}
	if _, err := r.Quote("ghost", 10); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown quote error = %v, want ErrEntryNotFound", err)
	}
	if _, err := r.Buyback("ghost", 10); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown buyback error = %v, want ErrEntryNotFound", err)
	}
	if _, ok := r.Lookup("ghost"); ok {
		t.Fatal("Lookup(ghost) reported an unknown entry")
	}
}

func TestOccupancyAndStats(t *testing.T) {
	r := impl.NewVendorBuybackRack(impl.RackConfig{Slots: 2, FloorPrice: 1, MaxHoldFrames: 10})
	mustSell(t, r, "r1", "sword", 100, 1)
	mustSell(t, r, "r2", "shield", 50, 2)
	if _, err := r.Buyback("r2", 3); err != nil {
		t.Fatalf("Buyback failed: %v", err)
	}
	mustSell(t, r, "r3", "helm", 40, 4)
	mustSell(t, r, "r4", "boots", 30, 5)
	status := r.Occupancy(5)
	if status.Occupied != 2 {
		t.Fatalf("occupied = %d, want 2", status.Occupied)
	}
	if stats := r.Stats(); stats.Sold != 4 || stats.Bought != 1 || stats.Evicted != 1 {
		t.Fatalf("stats = %+v, want four sold, one bought and one evicted", stats)
	}
	if entries := r.Entries(100); len(entries) != 0 {
		t.Fatalf("entries at frame 100 = %+v, want none", entries)
	}
	final := r.Occupancy(100)
	if final.Occupied != 0 || final.Records != 4 {
		t.Fatalf("final occupancy = %+v, want no occupied slots and four retained records", final)
	}
	if stats := r.Stats(); stats.Expired != 2 {
		t.Fatalf("expired count = %d, want 2", stats.Expired)
	}
}

func TestConcurrentSellUniqueSlots(t *testing.T) {
	r := impl.NewVendorBuybackRack(impl.RackConfig{Slots: 5, FloorPrice: 1, MaxHoldFrames: 100})
	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		requestID := fmt.Sprintf("r%02d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.Sell(impl.SaleRequest{RequestID: requestID, ItemID: "item", Price: 100, Frame: 10})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent sale error = %v, want nil", err)
		}
	}
	if stats := r.Stats(); stats.Sold != workers || stats.Evicted != workers-5 {
		t.Fatalf("stats = %+v, want %d sold and %d evicted", stats, workers, workers-5)
	}
	entries := r.Entries(10)
	if len(entries) != 5 {
		t.Fatalf("entries = %d, want 5", len(entries))
	}
	slots := make(map[int]bool)
	for i, entry := range entries {
		if slots[entry.Slot] {
			t.Fatalf("slot %d used twice", entry.Slot)
		}
		slots[entry.Slot] = true
		wantID := fmt.Sprintf("r%02d", workers-5+i)
		if entry.RequestID != wantID {
			t.Fatalf("entry %d = %q, want %q", i, entry.RequestID, wantID)
		}
	}
	for slot := 0; slot < 5; slot++ {
		if !slots[slot] {
			t.Fatalf("slot %d is not occupied: %v", slot, slots)
		}
	}
}

func TestSnapshotRestorePreservesRack(t *testing.T) {
	r := newRack(2)
	mustSell(t, r, "r1", "sword", 100, 10)
	mustSell(t, r, "r2", "shield", 50, 12)
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRack(2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	if status := restored.Occupancy(12); status.Occupied != 2 {
		t.Fatalf("restored occupancy = %+v, want 2 occupied", status)
	}
	if price, err := restored.Quote("r1", 15); err != nil || price != 95 {
		t.Fatalf("quote after restore = %d/%v, want 95", price, err)
	}
	receipt, err := restored.Buyback("r2", 14)
	if err != nil || receipt.Paid != 48 {
		t.Fatalf("buyback after restore = %+v/%v, want 48", receipt, err)
	}
	if status := restored.Occupancy(14); status.Occupied != 1 {
		t.Fatalf("occupancy after restored buyback = %d, want 1", status.Occupied)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if status := restored.Occupancy(14); status.Occupied != 1 {
		t.Fatalf("occupancy after bad restore = %d, want the previous state", status.Occupied)
	}
}
