package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-dev-02"
)

func newMeleeSegmenter(cfg impl.MeleeConfig) *impl.MeleeHitboxSegmenter {
	return impl.NewMeleeHitboxSegmenter(cfg)
}

func defaultMeleeConfig() impl.MeleeConfig {
	return impl.MeleeConfig{
		MaxSegments:        4,
		MaxSegmentFrames:   10,
		RecoveryFrames:     2,
		MaxTargetsPerSwing: 0,
	}
}

func mustSwing(t *testing.T, m *impl.MeleeHitboxSegmenter, segments []impl.Segment) int {
	t.Helper()
	id, err := m.StartSwing(segments)
	if err != nil {
		t.Fatalf("StartSwing(%+v) failed: %v", segments, err)
	}
	return id
}

func meleeTargets() []impl.Target {
	return []impl.Target{
		{ID: "b", Distance: 2},
		{ID: "a", Distance: 2},
		{ID: "c", Distance: 9},
	}
}

func TestStartSwingValidatesSegments(t *testing.T) {
	m := newMeleeSegmenter(impl.MeleeConfig{
		MaxSegments:      2,
		MaxSegmentFrames: 5,
		RecoveryFrames:   2,
	})
	cases := []struct {
		name     string
		segments []impl.Segment
		want     error
	}{
		{"empty", nil, impl.ErrInvalidSegments},
		{"zero length", []impl.Segment{{Start: 0, End: 0}}, impl.ErrInvalidSegments},
		{"reversed", []impl.Segment{{Start: 3, End: 2}}, impl.ErrInvalidSegments},
		{"overlap", []impl.Segment{{Start: 0, End: 3}, {Start: 2, End: 4}}, impl.ErrInvalidSegments},
		{"too many", []impl.Segment{{Start: 0, End: 1}, {Start: 2, End: 3}, {Start: 4, End: 5}}, impl.ErrTooManySegments},
		{"too long", []impl.Segment{{Start: 0, End: 6}}, impl.ErrSegmentTooLong},
	}
	for _, tc := range cases {
		if _, err := m.StartSwing(tc.segments); !errors.Is(err, tc.want) {
			t.Fatalf("%s: StartSwing error = %v, want %v", tc.name, err, tc.want)
		}
	}
	if stats := m.Stats(); stats.Swings != 0 || stats.Hits != 0 {
		t.Fatalf("stats after rejected swings = %+v, want empty", stats)
	}
}

func TestStartSwingOpensFirstSegment(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	id := mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	if id != 1 {
		t.Fatalf("first swing id = %d, want 1", id)
	}
	state := m.State()
	if !state.Active || state.SwingID != 1 || state.StartFrame != 0 || state.RecoveryEnd != 9 {
		t.Fatalf("state after start = %+v, want active swing 1 starting at 0 with recovery end 9", state)
	}
	if state.Phase != "active" || state.SegmentIndex != 0 {
		t.Fatalf("phase after start = %q/%d, want active segment 0", state.Phase, state.SegmentIndex)
	}
	if stats := m.Stats(); stats.Swings != 1 {
		t.Fatalf("swings = %d, want 1", stats.Swings)
	}
}

func TestGapQuerySettlesNothing(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	hits, err := m.Query(4, meleeTargets(), 5, 4)
	if err != nil {
		t.Fatalf("gap Query failed: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("gap Query settled %+v, want no hits", hits)
	}
	if state := m.State(); !state.Active || state.Phase != "gap" {
		t.Fatalf("state in gap = %+v, want an active swing in the gap", state)
	}
	if stats := m.Stats(); stats.Hits != 0 || stats.Damage != 0 {
		t.Fatalf("stats in gap = %+v, want no hits and no damage", stats)
	}
}

func TestSegmentHitsFollowDistanceThenID(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	hits, err := m.Query(1, meleeTargets(), 5, 5)
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("Query settled %d hits, want 2 inside the hitbox", len(hits))
	}
	if hits[0].TargetID != "a" || hits[1].TargetID != "b" {
		t.Fatalf("hit order = %q/%q, want a before b at equal distance", hits[0].TargetID, hits[1].TargetID)
	}
	if hits[0].Frame != 1 || hits[0].SegmentIndex != 0 || hits[0].SwingID != 1 || hits[0].Damage != 5 {
		t.Fatalf("first hit = %+v, want frame 1, segment 0, swing 1 and damage 5", hits[0])
	}
	if stats := m.Stats(); stats.Hits != 2 || stats.Damage != 10 {
		t.Fatalf("stats after segment = %+v, want 2 hits and damage 10", stats)
	}
}

func TestSameSegmentRepeatedQuerySettlesOnce(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	if hits, err := m.Query(1, meleeTargets(), 5, 5); err != nil || len(hits) != 2 {
		t.Fatalf("first Query = %+v/%v, want 2 hits", hits, err)
	}
	hits, err := m.Query(1, meleeTargets(), 5, 5)
	if err != nil {
		t.Fatalf("second Query failed: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("repeated Query settled %+v, want no additional hits", hits)
	}
	if stats := m.Stats(); stats.Hits != 2 || stats.Damage != 10 {
		t.Fatalf("stats after repeated query = %+v, want unchanged counters", stats)
	}
}

func TestNextSegmentHitsAgain(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	if hits, err := m.Query(1, meleeTargets(), 5, 5); err != nil || len(hits) != 2 {
		t.Fatalf("segment 0 Query = %+v/%v, want 2 hits", hits, err)
	}
	hits, err := m.Query(6, []impl.Target{{ID: "a", Distance: 1}}, 5, 5)
	if err != nil {
		t.Fatalf("segment 1 Query failed: %v", err)
	}
	if len(hits) != 1 || hits[0].TargetID != "a" || hits[0].SegmentIndex != 1 {
		t.Fatalf("segment 1 hits = %+v, want a single hit of a in segment 1", hits)
	}
	if stats := m.Stats(); stats.Hits != 3 || stats.Damage != 15 {
		t.Fatalf("stats after second segment = %+v, want 3 hits and damage 15", stats)
	}
}

func TestRecoveryBlocksNextSwing(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	if err := m.SetFrame(8); err != nil {
		t.Fatalf("SetFrame(8) failed: %v", err)
	}
	if _, err := m.StartSwing([]impl.Segment{{Start: 0, End: 1}}); !errors.Is(err, impl.ErrSwingBusy) {
		t.Fatalf("swing during recovery error = %v, want ErrSwingBusy", err)
	}
	if err := m.SetFrame(9); err != nil {
		t.Fatalf("SetFrame(9) failed: %v", err)
	}
	id, err := m.StartSwing([]impl.Segment{{Start: 0, End: 1}})
	if err != nil || id != 2 {
		t.Fatalf("swing after recovery = %d/%v, want id 2", id, err)
	}
}

func TestInterruptTerminatesSwingAndKeepsHits(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	if hits, err := m.Query(1, []impl.Target{{ID: "a", Distance: 1}}, 5, 5); err != nil || len(hits) != 1 {
		t.Fatalf("Query before interrupt = %+v/%v, want one hit", hits, err)
	}
	state, err := m.Interrupt()
	if err != nil {
		t.Fatalf("Interrupt failed: %v", err)
	}
	if state.Active || state.Hits != 1 {
		t.Fatalf("interrupted state = %+v, want inactive with one settled hit", state)
	}
	if _, err := m.Query(2, []impl.Target{{ID: "a", Distance: 1}}, 5, 5); !errors.Is(err, impl.ErrNoSwing) {
		t.Fatalf("Query after interrupt error = %v, want ErrNoSwing", err)
	}
	if stats := m.Stats(); stats.Hits != 1 || stats.Interrupts != 1 {
		t.Fatalf("stats after interrupt = %+v, want one hit and one interrupt", stats)
	}
}

func TestMaxTargetsPerSwingSkipsExtraTargets(t *testing.T) {
	cfg := defaultMeleeConfig()
	cfg.MaxTargetsPerSwing = 2
	m := newMeleeSegmenter(cfg)
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	targets := []impl.Target{
		{ID: "d", Distance: 4},
		{ID: "a", Distance: 1},
		{ID: "c", Distance: 3},
		{ID: "b", Distance: 2},
	}
	hits, err := m.Query(1, targets, 9, 3)
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("Query settled %d hits, want the bound of 2", len(hits))
	}
	if hits[0].TargetID != "a" || hits[1].TargetID != "b" {
		t.Fatalf("capped hit order = %q/%q, want a then b", hits[0].TargetID, hits[1].TargetID)
	}
}

func TestStatsAggregateSwingEvents(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	if hits, err := m.Query(1, []impl.Target{
		{ID: "a", Distance: 1},
		{ID: "b", Distance: 2},
	}, 5, 4); err != nil || len(hits) != 2 {
		t.Fatalf("Query = %+v/%v, want two hits", hits, err)
	}
	if _, err := m.Interrupt(); err != nil {
		t.Fatalf("Interrupt failed: %v", err)
	}
	stats := m.Stats()
	if stats.Swings != 1 || stats.Hits != 2 || stats.Damage != 8 || stats.Interrupts != 1 {
		t.Fatalf("stats = %+v, want 1 swing, 2 hits, damage 8 and 1 interrupt", stats)
	}
}

func TestSnapshotRestorePreservesHitRecords(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	if hits, err := m.Query(1, []impl.Target{{ID: "a", Distance: 1}}, 5, 5); err != nil || len(hits) != 1 {
		t.Fatalf("Query before snapshot = %+v/%v, want one hit", hits, err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMeleeSegmenter(defaultMeleeConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	hits, err := restored.Query(2, []impl.Target{
		{ID: "a", Distance: 1},
		{ID: "b", Distance: 2},
	}, 5, 5)
	if err != nil {
		t.Fatalf("Query after restore failed: %v", err)
	}
	if len(hits) != 1 || hits[0].TargetID != "b" {
		t.Fatalf("post-restore hits = %+v, want only b because a was settled before the snapshot", hits)
	}
}

func TestRestoreRejectsMalformedAndKeepsSwing(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	if hits, err := m.Query(1, []impl.Target{{ID: "a", Distance: 1}}, 5, 5); err != nil || len(hits) != 1 {
		t.Fatalf("Query before bad restore = %+v/%v, want one hit", hits, err)
	}
	if err := m.Restore([]byte("not-a-melee-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if state := m.State(); !state.Active || state.Hits != 1 {
		t.Fatalf("state after bad restore = %+v, want the original swing with one hit", state)
	}
}

func TestQueryAndInterruptWithoutSwing(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	if _, err := m.Query(0, meleeTargets(), 5, 5); !errors.Is(err, impl.ErrNoSwing) {
		t.Fatalf("Query without swing error = %v, want ErrNoSwing", err)
	}
	if _, err := m.Interrupt(); !errors.Is(err, impl.ErrNoSwing) {
		t.Fatalf("Interrupt without swing error = %v, want ErrNoSwing", err)
	}
	if err := m.SetFrame(5); err != nil {
		t.Fatalf("SetFrame(5) failed: %v", err)
	}
	if err := m.SetFrame(4); !errors.Is(err, impl.ErrFrameBackwards) {
		t.Fatalf("backwards SetFrame error = %v, want ErrFrameBackwards", err)
	}
}

func TestStateReportsPendingAndRecovery(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 2, End: 4}})
	if state := m.State(); state.Phase != "pending" || !state.Active {
		t.Fatalf("state at start = %+v, want pending and active", state)
	}
	if err := m.SetFrame(2); err != nil {
		t.Fatalf("SetFrame(2) failed: %v", err)
	}
	if state := m.State(); state.Phase != "active" || state.SegmentIndex != 0 {
		t.Fatalf("state in window = %+v, want active segment 0", state)
	}
	if err := m.SetFrame(4); err != nil {
		t.Fatalf("SetFrame(4) failed: %v", err)
	}
	if state := m.State(); state.Phase != "recovery" || !state.Active {
		t.Fatalf("state after window = %+v, want recovery and active", state)
	}
	if err := m.SetFrame(6); err != nil {
		t.Fatalf("SetFrame(6) failed: %v", err)
	}
	if state := m.State(); state.Active || state.Phase != "idle" {
		t.Fatalf("state after recovery = %+v, want idle and inactive", state)
	}
}

func TestConcurrentQuerySettlesEachTargetOnce(t *testing.T) {
	m := newMeleeSegmenter(defaultMeleeConfig())
	mustSwing(t, m, []impl.Segment{{Start: 0, End: 3}, {Start: 5, End: 7}})
	const workers = 32
	var wg sync.WaitGroup
	sizes := make(chan int, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hits, err := m.Query(1, []impl.Target{
				{ID: "a", Distance: 1},
				{ID: "b", Distance: 2},
				{ID: "c", Distance: 3},
			}, 9, 2)
			errs <- err
			sizes <- len(hits)
		}()
	}
	wg.Wait()
	close(sizes)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent query error = %v, want nil", err)
		}
	}
	total := 0
	for size := range sizes {
		total += size
	}
	if total != 3 {
		t.Fatalf("concurrent hits = %d, want each of the three targets settled exactly once", total)
	}
	if stats := m.Stats(); stats.Hits != 3 || stats.Damage != 6 {
		t.Fatalf("stats after concurrent query = %+v, want 3 hits and damage 6", stats)
	}
}
