package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch65-go-safety-net-05"
)

func newFragmentSpace(size, hold int) *impl.FragmentIdSpace {
	return impl.NewFragmentIdSpace(impl.FragmentConfig{SpaceSize: size, HoldSteps: hold})
}

func fragmentKey(source, destination string) impl.FragmentKey {
	return impl.FragmentKey{Source: source, Destination: destination, Protocol: 17}
}

func mustAllocate(t *testing.T, space *impl.FragmentIdSpace, key impl.FragmentKey) impl.FragmentLease {
	t.Helper()
	lease, err := space.Allocate(key)
	if err != nil {
		t.Fatalf("Allocate(%+v) failed: %v", key, err)
	}
	return lease
}

func mustAdvance(t *testing.T, space *impl.FragmentIdSpace, steps int) {
	t.Helper()
	if err := space.Advance(steps); err != nil {
		t.Fatalf("Advance(%d) failed: %v", steps, err)
	}
}

func TestAllocateValidatesKey(t *testing.T) {
	space := newFragmentSpace(4, 3)
	if _, err := space.Allocate(impl.FragmentKey{Destination: "10.0.0.2", Protocol: 17}); !errors.Is(err, impl.ErrInvalidFragmentKey) {
		t.Fatalf("blank source error = %v, want ErrInvalidFragmentKey", err)
	}
	if _, err := space.Allocate(impl.FragmentKey{Source: "10.0.0.1", Protocol: 17}); !errors.Is(err, impl.ErrInvalidFragmentKey) {
		t.Fatalf("blank destination error = %v, want ErrInvalidFragmentKey", err)
	}
	if stats := space.Stats(); stats.Keys != 0 || stats.Allocated != 0 {
		t.Fatalf("stats = %+v, want no keys and no allocations", stats)
	}
}

func TestConfigNormalizesLimits(t *testing.T) {
	zero := newFragmentSpace(0, 0)
	if zero.Config().SpaceSize != 65536 || zero.Config().HoldSteps != 30 {
		t.Fatalf("normalized config = %+v, want 65536/30", zero.Config())
	}
	explicit := newFragmentSpace(4, 3)
	if explicit.Config().SpaceSize != 4 || explicit.Config().HoldSteps != 3 {
		t.Fatalf("explicit config = %+v, want 4/3", explicit.Config())
	}
}

func TestAllocateFirstLease(t *testing.T) {
	space := newFragmentSpace(4, 4)
	mustAdvance(t, space, 5)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	lease := mustAllocate(t, space, key)
	if lease.ID != 0 || lease.Key != key {
		t.Fatalf("lease = %+v, want identifier 0 for the key", lease)
	}
	if lease.AllocatedStep != 5 || lease.ExpiresAtStep != 9 {
		t.Fatalf("lease steps = %+v, want allocation at 5 and expiry at 9", lease)
	}
	found, ok := space.Lookup(key, 0)
	if !ok || found != lease {
		t.Fatalf("Lookup = %+v/%v, want %+v", found, ok, lease)
	}
	if space.Occupied(key) != 1 {
		t.Fatalf("occupied = %d, want 1", space.Occupied(key))
	}
	stats := space.Stats()
	if stats.Keys != 1 || stats.Allocated != 1 || stats.InUse != 1 {
		t.Fatalf("stats = %+v, want one key and one allocation", stats)
	}
}

func TestAllocateAdvancesCursor(t *testing.T) {
	space := newFragmentSpace(4, 5)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	ids := make(map[uint32]bool)
	for i := 0; i < 3; i++ {
		lease := mustAllocate(t, space, key)
		if ids[lease.ID] {
			t.Fatalf("identifier %d was allocated twice", lease.ID)
		}
		ids[lease.ID] = true
		if lease.ID != uint32(i) {
			t.Fatalf("allocation %d used identifier %d, want %d", i, lease.ID, i)
		}
	}
	stats, ok := space.KeyStats(key)
	if !ok {
		t.Fatal("KeyStats missed the key")
	}
	if stats.InUse != 3 || stats.Cursor != 3 || stats.Wraps != 0 || stats.Exhausted {
		t.Fatalf("key stats = %+v, want three in use and cursor 3", stats)
	}
}

func TestAllocateExhaustsSpace(t *testing.T) {
	space := newFragmentSpace(2, 5)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	mustAllocate(t, space, key)
	mustAllocate(t, space, key)
	if _, err := space.Allocate(key); !errors.Is(err, impl.ErrIdSpaceExhausted) {
		t.Fatalf("third allocation error = %v, want ErrIdSpaceExhausted", err)
	}
	if space.Occupied(key) != 2 {
		t.Fatalf("occupied = %d, want 2", space.Occupied(key))
	}
	if stats := space.Stats(); stats.Exhausted != 1 || stats.Allocated != 2 {
		t.Fatalf("stats = %+v, want one exhaustion and two allocations", stats)
	}
}

func TestExhaustedAllocationKeepsLeases(t *testing.T) {
	space := newFragmentSpace(2, 5)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	first := mustAllocate(t, space, key)
	second := mustAllocate(t, space, key)
	before, _ := space.KeyStats(key)
	if _, err := space.Allocate(key); !errors.Is(err, impl.ErrIdSpaceExhausted) {
		t.Fatalf("exhausted allocation error = %v, want ErrIdSpaceExhausted", err)
	}
	after, _ := space.KeyStats(key)
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("key stats after exhaustion = %+v, want %+v", after, before)
	}
	if got, ok := space.Lookup(key, first.ID); !ok || got != first {
		t.Fatalf("first lease after exhaustion = %+v/%v, want %+v", got, ok, first)
	}
	if got, ok := space.Lookup(key, second.ID); !ok || got != second {
		t.Fatalf("second lease after exhaustion = %+v/%v, want %+v", got, ok, second)
	}
}

func TestLookupUnknownIdentifier(t *testing.T) {
	space := newFragmentSpace(8, 5)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	lease := mustAllocate(t, space, key)
	if _, ok := space.Lookup(key, 99); ok {
		t.Fatal("Lookup found an identifier that was never allocated")
	}
	if got, ok := space.Lookup(key, lease.ID); !ok || got.ID != lease.ID {
		t.Fatalf("Lookup(%d) = %+v/%v, want the lease", lease.ID, got, ok)
	}
	if space.Occupied(fragmentKey("10.0.0.9", "10.0.0.10")) != 0 {
		t.Fatal("unknown key reported occupied identifiers")
	}
}

func TestExpiryRequiresStep(t *testing.T) {
	space := newFragmentSpace(4, 3)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	lease := mustAllocate(t, space, key)
	mustAdvance(t, space, 2)
	if _, ok := space.Lookup(key, lease.ID); !ok {
		t.Fatal("lease expired before its expiry step")
	}
	mustAdvance(t, space, 1)
	if _, ok := space.Lookup(key, lease.ID); ok {
		t.Fatal("lease survived its expiry step")
	}
	if space.Occupied(key) != 0 {
		t.Fatalf("occupied = %d, want 0", space.Occupied(key))
	}
	if stats := space.Stats(); stats.Expired != 1 || stats.InUse != 0 {
		t.Fatalf("stats = %+v, want one expiry and nothing in use", stats)
	}
}

func TestReuseAfterExpiry(t *testing.T) {
	space := newFragmentSpace(2, 2)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	mustAllocate(t, space, key)
	mustAllocate(t, space, key)
	if _, err := space.Allocate(key); !errors.Is(err, impl.ErrIdSpaceExhausted) {
		t.Fatalf("exhausted allocation error = %v, want ErrIdSpaceExhausted", err)
	}
	mustAdvance(t, space, 2)
	reused := mustAllocate(t, space, key)
	if reused.ID != 0 {
		t.Fatalf("reused identifier = %d, want 0", reused.ID)
	}
	if reused.AllocatedStep != 2 || reused.ExpiresAtStep != 4 {
		t.Fatalf("reused lease = %+v, want allocation at 2 and expiry at 4", reused)
	}
	if _, ok := space.Lookup(key, reused.ID); !ok {
		t.Fatal("reused identifier is not visible")
	}
}

func TestAdvanceRejectsNegativeStep(t *testing.T) {
	space := newFragmentSpace(4, 5)
	mustAdvance(t, space, 1)
	if err := space.Advance(-1); !errors.Is(err, impl.ErrInvalidAdvance) {
		t.Fatalf("negative advance error = %v, want ErrInvalidAdvance", err)
	}
	if space.Step() != 1 {
		t.Fatalf("step = %d, want 1", space.Step())
	}
}

func TestStatsCounts(t *testing.T) {
	space := newFragmentSpace(4, 2)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	mustAllocate(t, space, key)
	mustAllocate(t, space, key)
	mustAdvance(t, space, 2)
	stats := space.Stats()
	if stats.Keys != 1 || stats.Allocated != 2 || stats.Expired != 2 || stats.InUse != 0 || stats.Exhausted != 0 {
		t.Fatalf("stats = %+v, want two allocations and two expiries", stats)
	}
}

func TestKeyStatsReflectsAllocations(t *testing.T) {
	space := newFragmentSpace(3, 5)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	mustAllocate(t, space, key)
	mustAllocate(t, space, key)
	stats, ok := space.KeyStats(key)
	if !ok {
		t.Fatal("KeyStats missed the key")
	}
	if stats.InUse != 2 || stats.Cursor != 2 || stats.Wraps != 0 || stats.Exhausted {
		t.Fatalf("key stats = %+v, want two in use and cursor 2", stats)
	}
	if _, ok := space.KeyStats(fragmentKey("10.0.0.9", "10.0.0.10")); ok {
		t.Fatal("KeyStats reported an unknown key")
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	space := newFragmentSpace(4, 3)
	mustAdvance(t, space, 2)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	first := mustAllocate(t, space, key)
	second := mustAllocate(t, space, key)
	data, err := space.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newFragmentSpace(4, 3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Step() != space.Step() || restored.Stats() != space.Stats() {
		t.Fatalf("restored step/stats = %d/%+v, want %d/%+v", restored.Step(), restored.Stats(), space.Step(), space.Stats())
	}
	for _, lease := range []impl.FragmentLease{first, second} {
		got, ok := restored.Lookup(key, lease.ID)
		if !ok || got != lease {
			t.Fatalf("restored lease %d = %+v/%v, want %+v", lease.ID, got, ok, lease)
		}
	}
	keyStats, ok := restored.KeyStats(key)
	if !ok || keyStats.Cursor != 2 || keyStats.InUse != 2 {
		t.Fatalf("restored key stats = %+v/%v, want cursor 2 and two in use", keyStats, ok)
	}
	next := mustAllocate(t, restored, key)
	if next.ID != 2 {
		t.Fatalf("next identifier after restore = %d, want 2", next.ID)
	}
	if next.ExpiresAtStep != 5 {
		t.Fatalf("next expiry after restore = %d, want 5", next.ExpiresAtStep)
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	space := newFragmentSpace(4, 5)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	lease := mustAllocate(t, space, key)
	for _, payload := range [][]byte{nil, {}, []byte("not-a-snapshot"), []byte(`{"step":-1}`)} {
		if err := space.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", payload, err)
		}
	}
	if got, ok := space.Lookup(key, lease.ID); !ok || got != lease {
		t.Fatalf("lease after malformed restore = %+v/%v, want %+v", got, ok, lease)
	}
	if space.Step() != 0 {
		t.Fatalf("step after malformed restore = %d, want 0", space.Step())
	}
	next := mustAllocate(t, space, key)
	if next.ID != 1 {
		t.Fatalf("next identifier after malformed restore = %d, want 1", next.ID)
	}
}

func TestFullSpaceReuseAfterWrap(t *testing.T) {
	space := newFragmentSpace(3, 2)
	key := fragmentKey("10.0.0.1", "10.0.0.2")
	first := mustAllocate(t, space, key)
	second := mustAllocate(t, space, key)
	third := mustAllocate(t, space, key)
	if first.ID != 0 || second.ID != 1 || third.ID != 2 {
		t.Fatalf("identifiers = %d/%d/%d, want 0/1/2", first.ID, second.ID, third.ID)
	}
	if _, err := space.Allocate(key); !errors.Is(err, impl.ErrIdSpaceExhausted) {
		t.Fatalf("full space error = %v, want ErrIdSpaceExhausted", err)
	}
	mustAdvance(t, space, 2)
	reused := mustAllocate(t, space, key)
	if reused.ID != 0 {
		t.Fatalf("identifier after full wrap = %d, want 0", reused.ID)
	}
	if reused.AllocatedStep != 2 || reused.ExpiresAtStep != 4 {
		t.Fatalf("reused lease = %+v, want allocation at 2 and expiry at 4", reused)
	}
}
