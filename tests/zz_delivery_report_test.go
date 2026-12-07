package task

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	impl "gsb/batch65-go-safety-net-04"
)

// zzDigestShort keeps report lines readable while showing that digests differ
// and link to one another.
func zzDigestShort(digest string) string {
	if len(digest) <= 16 {
		return digest
	}
	return digest[:12] + "..." + digest[len(digest)-4:]
}

// TestZZDeliveryReport runs the three attack/handover scenarios from the task
// brief and prints DELIVERY_REPORT lines capturing the conclusions:
//  1. a middle response segment is pulled and later segments still arrive;
//  2. a segment signed earlier than the previous verified message;
//  3. appending the next segment after a snapshot/restore handover.
func TestZZDeliveryReport(t *testing.T) {
	zzReportPulledSegment(t)
	zzReportTimeRegression(t)
	zzReportSnapshotResume(t)
	zzReportSignaturePlacement(t)
}

func zzReportPulledSegment(t *testing.T) {
	t.Helper()

	attack := newChain(300)
	mustSetNow(t, attack, 1000)
	if err := attack.BeginRequest(chainKeyID, chainAlgorithm, "header-query", "question-query", 1000); err != nil {
		t.Fatalf("BeginRequest: %v", err)
	}
	requestDigest, _ := attack.DigestAt(0)
	mustAppend(t, attack, 1, segmentAt(1000))
	segOneDigest, _ := attack.DigestAt(1)

	// Segment 2 is pulled out; segments 3 and 4 are replayed afterwards.
	errFirstGap := attack.AppendSegment(3, segmentAt(1002))
	errLater := attack.AppendSegment(4, segmentAt(1003))

	_, hasDigestTwo := attack.DigestAt(2)
	_, hasDigestThree := attack.DigestAt(3)
	verdict := "REJECTED"
	if !errors.Is(errFirstGap, impl.ErrSegmentOutOfOrder) {
		verdict = "UNEXPECTEDLY_ACCEPTED"
	}

	fmt.Printf("DELIVERY_REPORT [pulled-segment] requestDigest=%s\n", zzDigestShort(requestDigest))
	fmt.Printf("DELIVERY_REPORT [pulled-segment] linked prefix seq=0..1 seg1Digest=%s head=%s segments=%d\n",
		zzDigestShort(segOneDigest), zzDigestShort(attack.State().PreviousDigest), attack.State().Segments)
	fmt.Printf("DELIVERY_REPORT [pulled-segment] append(seq=3, expected=2) err=%v isErrSegmentOutOfOrder=%v\n",
		errFirstGap, errors.Is(errFirstGap, impl.ErrSegmentOutOfOrder))
	fmt.Printf("DELIVERY_REPORT [pulled-segment] append(seq=4) err=%v isErrSegmentOutOfOrder=%v\n",
		errLater, errors.Is(errLater, impl.ErrSegmentOutOfOrder))
	fmt.Printf("DELIVERY_REPORT [pulled-segment] digestAt(2)=%v digestAt(3)=%v rejectedStats=%d\n",
		hasDigestTwo, hasDigestThree, attack.Stats().Rejected)
	fmt.Printf("DELIVERY_REPORT [pulled-segment] EXCHANGE_VERDICT=%s: the missing middle segment breaks sequence continuity; no post-gap segment is linked and the digest chain stops at the contiguous prefix, so the split exchange cannot pass as a complete authenticated chain.\n", verdict)

	// Contrast: the intact three-segment exchange links and completes.
	honest := newChain(300)
	mustBegin(t, honest)
	mustAppend(t, honest, 1, segmentAt(1000))
	mustAppend(t, honest, 2, segmentAt(1001))
	mustAppend(t, honest, 3, segmentAt(1002))
	if err := honest.Complete(); err != nil {
		t.Fatalf("honest Complete: %v", err)
	}
	fmt.Printf("DELIVERY_REPORT [pulled-segment] control intact exchange segments=%d complete=%v head=%s\n",
		honest.State().Segments, honest.State().Complete, zzDigestShort(honest.State().PreviousDigest))

	if !errors.Is(errFirstGap, impl.ErrSegmentOutOfOrder) || !errors.Is(errLater, impl.ErrSegmentOutOfOrder) {
		t.Fatal("pulled segment: the gap was not blocked at the link stage")
	}
	if attack.State().Segments != 1 || hasDigestTwo || hasDigestThree {
		t.Fatalf("pulled segment: chain advanced past the gap (segments=%d d2=%v d3=%v)",
			attack.State().Segments, hasDigestTwo, hasDigestThree)
	}
	if !honest.State().Complete || honest.State().Segments != 3 {
		t.Fatal("control intact exchange should link all three segments and complete")
	}
}

func zzReportTimeRegression(t *testing.T) {
	t.Helper()

	c := newChain(300)
	mustSetNow(t, c, 1000)
	if err := c.BeginRequest(chainKeyID, chainAlgorithm, "header-query", "question-query", 1000); err != nil {
		t.Fatalf("BeginRequest: %v", err)
	}
	mustAppend(t, c, 1, segmentAt(1200)) // within +/-300 and strictly forward
	before := c.State()

	// 1100 is inside the time window around logical step 1000, but it is
	// earlier than the previous verified signature time 1200.
	errRegression := c.AppendSegment(2, segmentAt(1100))
	stateAfterRegression := c.State()

	fmt.Printf("DELIVERY_REPORT [time-regression] prevLastSignedAt=%d attemptedSignedAt=1100 window=[700,1300]\n", before.LastSignedAt)
	fmt.Printf("DELIVERY_REPORT [time-regression] append(seq=2,@1100) err=%v isErrTimeRegressed=%v stateUnchanged=%v lastSignedAt=%d\n",
		errRegression, errors.Is(errRegression, impl.ErrTimeRegressed), reflect.DeepEqual(stateAfterRegression, before), stateAfterRegression.LastSignedAt)

	// The monotonic successor at 1201 is linked normally.
	mustAppend(t, c, 2, segmentAt(1201))
	fmt.Printf("DELIVERY_REPORT [time-regression] control monotonic append(seq=2,@1201) accepted segments=%d lastSignedAt=%d head=%s\n",
		c.State().Segments, c.State().LastSignedAt, zzDigestShort(c.State().PreviousDigest))

	// Out-of-window timestamps are still rejected by the window rule first.
	errWindow := c.AppendSegment(3, segmentAt(2000))
	fmt.Printf("DELIVERY_REPORT [time-regression] append(seq=3,@2000) err=%v isErrTimeOutOfWindow=%v\n",
		errWindow, errors.Is(errWindow, impl.ErrTimeOutOfWindow))

	if !errors.Is(errRegression, impl.ErrTimeRegressed) {
		t.Fatalf("time regression error=%v want ErrTimeRegressed", errRegression)
	}
	if !reflect.DeepEqual(stateAfterRegression, before) {
		t.Fatal("a regressed append must not mutate chain state")
	}
	if !errors.Is(errWindow, impl.ErrTimeOutOfWindow) {
		t.Fatalf("out-of-window error=%v want ErrTimeOutOfWindow", errWindow)
	}
}

func zzReportSnapshotResume(t *testing.T) {
	t.Helper()

	original := newChain(100)
	mustBegin(t, original)
	mustAppend(t, original, 1, segmentAt(1000))
	mustAppend(t, original, 2, segmentAt(1001))

	snapshot, err := original.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := newChain(100)
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	digestTwoOriginal, _ := original.DigestAt(2)
	digestTwoRestored, ok := restored.DigestAt(2)

	next := segmentAt(1002)
	mustAppend(t, original, 3, next)
	mustAppend(t, restored, 3, next)
	digestThreeOriginal, _ := original.DigestAt(3)
	digestThreeRestored, _ := restored.DigestAt(3)

	fmt.Printf("DELIVERY_REPORT [snapshot-resume] digest2 original=%s restored=%s preserved=%v\n",
		zzDigestShort(digestTwoOriginal), zzDigestShort(digestTwoRestored), ok && digestTwoOriginal == digestTwoRestored)
	fmt.Printf("DELIVERY_REPORT [snapshot-resume] resume append seq=3 digest original=%s restored=%s linkDigestEqual=%v\n",
		zzDigestShort(digestThreeOriginal), zzDigestShort(digestThreeRestored), digestThreeOriginal == digestThreeRestored)
	fmt.Printf("DELIVERY_REPORT [snapshot-resume] after-resume stateDeepEqual=%v originalHead=%s restoredHead=%s\n",
		reflect.DeepEqual(original.State(), restored.State()),
		zzDigestShort(original.State().PreviousDigest), zzDigestShort(restored.State().PreviousDigest))
	fmt.Printf("DELIVERY_REPORT [snapshot-resume] CONCLUSION: restored chain resumes from the preserved digest2 head; the seq=3 digest is computed over that previous digest with identical inputs and matches the live chain, so the digest link continues across the snapshot boundary.\n")

	if !ok || digestTwoOriginal != digestTwoRestored {
		t.Fatal("snapshot did not preserve digest 2")
	}
	if digestThreeOriginal != digestThreeRestored {
		t.Fatalf("resumed seq=3 digest mismatch: %q vs %q", digestThreeRestored, digestThreeOriginal)
	}
	if digestThreeOriginal == digestTwoOriginal {
		t.Fatal("seq=3 digest must extend the chain rather than repeat digest 2")
	}
	if !reflect.DeepEqual(original.State(), restored.State()) {
		t.Fatal("restored chain state diverged after the resumed append")
	}
}

func zzReportSignaturePlacement(t *testing.T) {
	t.Helper()

	c := newChain(100)
	mustBegin(t, c)

	middle := segmentAt(1000)
	middle.Records = []string{"answer-1", "signature-in-middle", "answer-2"}
	middle.SignatureAt = 1
	errMiddle := c.AppendSegment(1, middle)

	outOfRange := segmentAt(1000)
	outOfRange.SignatureAt = 9
	errMissing := c.AppendSegment(1, outOfRange)

	fmt.Printf("DELIVERY_REPORT [signature-position] signature at index 1 of 3 err=%v isErrSignatureNotLast=%v\n",
		errMiddle, errors.Is(errMiddle, impl.ErrSignatureNotLast))
	fmt.Printf("DELIVERY_REPORT [signature-position] signature at index 9 of 2 err=%v isErrSignatureMissing=%v\n",
		errMissing, errors.Is(errMissing, impl.ErrSignatureMissing))

	if !errors.Is(errMiddle, impl.ErrSignatureNotLast) {
		t.Fatalf("middle signature error=%v want ErrSignatureNotLast", errMiddle)
	}
	if !errors.Is(errMissing, impl.ErrSignatureMissing) {
		t.Fatalf("out-of-range signature error=%v want ErrSignatureMissing", errMissing)
	}
}
