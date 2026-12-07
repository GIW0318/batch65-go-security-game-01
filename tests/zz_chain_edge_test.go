package task

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch65-go-safety-net-04"
)

func TestZZConfigNormalization(t *testing.T) {
	cases := []struct {
		name string
		skew int64
		want int64
	}{
		{"zero normalized to 300", 0, 300},
		{"negative normalized to 300", -1, 300},
		{"large negative normalized to 300", -9999, 300},
		{"positive kept", 100, 100},
		{"one kept", 1, 1},
	}
	for _, tc := range cases {
		got := impl.NewDnsMessageAuthChain(impl.ChainConfig{MaxSkewSeconds: tc.skew}).Config().MaxSkewSeconds
		if got != tc.want {
			t.Errorf("%s: Config().MaxSkewSeconds=%d want %d", tc.name, got, tc.want)
		}
	}
}

func TestZZSetNowRejectsNegativeAndKeepsClock(t *testing.T) {
	c := newChain(100)
	if err := c.SetNow(42); err != nil {
		t.Fatalf("SetNow(42) failed: %v", err)
	}
	if c.Now() != 42 {
		t.Fatalf("Now()=%d want 42", c.Now())
	}
	if err := c.SetNow(-1); !errors.Is(err, impl.ErrInvalidChain) {
		t.Fatalf("SetNow(-1) error=%v want ErrInvalidChain", err)
	}
	if c.Now() != 42 {
		t.Fatalf("Now() after rejected SetNow=%d want 42", c.Now())
	}
}

func TestZZSegmentOrderingGapDuplicateReverse(t *testing.T) {
	c := newChain(300)
	mustBegin(t, c)
	mustAppend(t, c, 1, segmentAt(1000))

	if err := c.AppendSegment(3, segmentAt(1001)); !errors.Is(err, impl.ErrSegmentOutOfOrder) {
		t.Fatalf("gap append seq=3 error=%v want ErrSegmentOutOfOrder", err)
	}
	if err := c.AppendSegment(4, segmentAt(1002)); !errors.Is(err, impl.ErrSegmentOutOfOrder) {
		t.Fatalf("post-gap append seq=4 error=%v want ErrSegmentOutOfOrder", err)
	}
	if err := c.AppendSegment(1, segmentAt(1001)); !errors.Is(err, impl.ErrSegmentOutOfOrder) {
		t.Fatalf("duplicate seq=1 error=%v want ErrSegmentOutOfOrder", err)
	}
	if err := c.AppendSegment(0, segmentAt(1001)); !errors.Is(err, impl.ErrSegmentOutOfOrder) {
		t.Fatalf("reverse seq=0 error=%v want ErrSegmentOutOfOrder", err)
	}
	if err := c.AppendSegment(-2, segmentAt(1001)); !errors.Is(err, impl.ErrSegmentOutOfOrder) {
		t.Fatalf("negative seq=-2 error=%v want ErrSegmentOutOfOrder", err)
	}

	if got := c.State().Segments; got != 1 {
		t.Fatalf("Segments=%d want 1 after disorder attempts", got)
	}
	for _, seq := range []int{2, 3, 4} {
		if _, ok := c.DigestAt(seq); ok {
			t.Fatalf("DigestAt(%d) was recorded despite an order failure", seq)
		}
	}
	if stats := c.Stats(); stats.Segments != 1 || stats.Verified != 1 || stats.Rejected != 5 {
		t.Fatalf("stats=%+v want Segments=1 Verified=1 Rejected=5", stats)
	}

	// The missing segment arriving later resumes the contiguous chain; the
	// gap never became a new chain start.
	mustAppend(t, c, 2, segmentAt(1001))
	if c.State().Segments != 2 {
		t.Fatalf("Segments=%d want 2 after the gap is filled", c.State().Segments)
	}
	if _, ok := c.DigestAt(2); !ok {
		t.Fatal("DigestAt(2) missing after the gap was filled")
	}
}

func TestZZTimeRegressionBlocksBackwardSignature(t *testing.T) {
	c := newChain(300)
	mustBegin(t, c)
	mustAppend(t, c, 1, segmentAt(1200))
	before := c.State()

	// 1100 is inside the window around logical step 1000 but earlier than
	// the previous verified message's signing time (1200).
	err := c.AppendSegment(2, segmentAt(1100))
	if !errors.Is(err, impl.ErrTimeRegressed) {
		t.Fatalf("backward segment error=%v want ErrTimeRegressed", err)
	}
	if !reflect.DeepEqual(c.State(), before) {
		t.Fatalf("state changed after regression: before=%+v after=%+v", before, c.State())
	}
	if c.State().LastSignedAt != 1200 {
		t.Fatalf("LastSignedAt=%d want 1200", c.State().LastSignedAt)
	}
	if stats := c.Stats(); stats.Verified != 1 || stats.Rejected != 1 {
		t.Fatalf("stats=%+v want Verified=1 Rejected=1", stats)
	}

	// A segment signed before the request is also a regression even when it
	// stays inside the skew window; equal timestamps remain allowed.
	c2 := newChain(300)
	mustBegin(t, c2)
	if err := c2.AppendSegment(1, segmentAt(950)); !errors.Is(err, impl.ErrTimeRegressed) {
		t.Fatalf("segment before request error=%v want ErrTimeRegressed", err)
	}
	mustAppend(t, c2, 1, segmentAt(1000))
	if c2.State().LastSignedAt != 1000 {
		t.Fatalf("equal-time segment not accepted; LastSignedAt=%d", c2.State().LastSignedAt)
	}
}

func TestZZSignaturePositionRules(t *testing.T) {
	c := newChain(100)
	mustBegin(t, c)

	for _, at := range []int{2, 3, -1} {
		seg := segmentAt(1000)
		seg.SignatureAt = at
		if err := c.AppendSegment(1, seg); !errors.Is(err, impl.ErrSignatureMissing) {
			t.Fatalf("SignatureAt=%d error=%v want ErrSignatureMissing", at, err)
		}
	}

	emptyRecords := impl.SegmentSpec{
		KeyID: chainKeyID, Algorithm: chainAlgorithm,
		HeaderDigest: "h", QuestionDigest: "q", SignedAt: 1000,
		Records: nil, SignatureAt: 0,
	}
	if err := c.AppendSegment(1, emptyRecords); !errors.Is(err, impl.ErrSignatureMissing) {
		t.Fatalf("empty records error=%v want ErrSignatureMissing", err)
	}

	middle := segmentAt(1000)
	middle.Records = []string{"answer-a", "signature-in-middle", "answer-b"}
	middle.SignatureAt = 1
	if err := c.AppendSegment(1, middle); !errors.Is(err, impl.ErrSignatureNotLast) {
		t.Fatalf("signature in middle error=%v want ErrSignatureNotLast", err)
	}

	last := segmentAt(1000)
	last.Records = []string{"answer-a", "answer-b", "signature-last"}
	last.SignatureAt = 2
	mustAppend(t, c, 1, last)
	if c.State().Segments != 1 {
		t.Fatalf("Segments=%d want 1 for a signature on the final record", c.State().Segments)
	}
}

func TestZZKeyMismatchRejectedWithoutAdvance(t *testing.T) {
	c := newChain(100)
	mustBegin(t, c)
	seg := segmentAt(1000)
	seg.KeyID = "key-attacker"
	if err := c.AppendSegment(1, seg); !errors.Is(err, impl.ErrKeyMismatch) {
		t.Fatalf("key mismatch error=%v want ErrKeyMismatch", err)
	}
	if state := c.State(); state.KeyID != chainKeyID || state.Segments != 0 {
		t.Fatalf("state mutated by key mismatch: %+v", state)
	}
}

func TestZZSnapshotPreservesCompletionStatsClockAndConfig(t *testing.T) {
	c := newChain(100)
	mustBegin(t, c)
	mustAppend(t, c, 1, segmentAt(1000))
	rejected := segmentAt(1001)
	rejected.SignatureAt = 0
	if err := c.AppendSegment(2, rejected); !errors.Is(err, impl.ErrSignatureNotLast) {
		t.Fatalf("setup rejection error=%v want ErrSignatureNotLast", err)
	}
	mustAppend(t, c, 2, segmentAt(1001))
	if err := c.Complete(); err != nil {
		t.Fatalf("Complete failed: %v", err)
	}

	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newChain(100)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(restored.State(), c.State()) {
		t.Fatalf("restored state=%+v want %+v", restored.State(), c.State())
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats=%+v want %+v", restored.Stats(), c.Stats())
	}
	if restored.Now() != c.Now() {
		t.Fatalf("restored Now=%d want %d", restored.Now(), c.Now())
	}
	if restored.Config().MaxSkewSeconds != c.Config().MaxSkewSeconds {
		t.Fatalf("restored skew=%d want %d", restored.Config().MaxSkewSeconds, c.Config().MaxSkewSeconds)
	}
	for seq := 0; seq <= 2; seq++ {
		want, _ := c.DigestAt(seq)
		got, ok := restored.DigestAt(seq)
		if !ok || got != want {
			t.Fatalf("restored digest %d = %q ok=%v want %q", seq, got, ok, want)
		}
	}
	if err := restored.AppendSegment(3, segmentAt(1002)); !errors.Is(err, impl.ErrChainComplete) {
		t.Fatalf("append after restored completion error=%v want ErrChainComplete", err)
	}

	// A snapshot of a never-started chain round-trips as an empty chain.
	empty := newChain(300)
	emptyData, err := empty.Snapshot()
	if err != nil {
		t.Fatalf("empty Snapshot failed: %v", err)
	}
	emptyRestored := newChain(100)
	if err := emptyRestored.Restore(emptyData); err != nil {
		t.Fatalf("Restore of empty snapshot failed: %v", err)
	}
	if emptyRestored.State() != (impl.ChainState{}) {
		t.Fatalf("empty restored state=%+v want zero ChainState", emptyRestored.State())
	}
	if emptyRestored.Config().MaxSkewSeconds != 300 {
		t.Fatalf("empty snapshot skew=%d want 300", emptyRestored.Config().MaxSkewSeconds)
	}
}

func TestZZRestoreTamperedSnapshotKeepsState(t *testing.T) {
	c := newChain(100)
	mustBegin(t, c)
	mustAppend(t, c, 1, segmentAt(1000))
	before := c.State()
	digestOne, _ := c.DigestAt(1)

	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	payload["previousDigest"] = "tampered-head"
	tampered, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal tampered snapshot: %v", err)
	}
	if err := c.Restore(tampered); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("tampered Restore error=%v want ErrBadSnapshot", err)
	}
	if !reflect.DeepEqual(c.State(), before) {
		t.Fatalf("state changed after tampered restore: %+v", c.State())
	}
	if got, _ := c.DigestAt(1); got != digestOne {
		t.Fatalf("digest 1 changed after tampered restore: %q want %q", got, digestOne)
	}
	mustAppend(t, c, 2, segmentAt(1001))
}
