package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch65-go-safety-net-04"
)

const chainKeyID = "key-1"
const chainAlgorithm = "hmac-sha256"

func newChain(skew int64) *impl.DnsMessageAuthChain {
	return impl.NewDnsMessageAuthChain(impl.ChainConfig{MaxSkewSeconds: skew})
}

func mustSetNow(t *testing.T, chain *impl.DnsMessageAuthChain, step int64) {
	t.Helper()
	if err := chain.SetNow(step); err != nil {
		t.Fatalf("SetNow(%d) failed: %v", step, err)
	}
}

func mustBegin(t *testing.T, chain *impl.DnsMessageAuthChain) {
	t.Helper()
	mustSetNow(t, chain, 1000)
	if err := chain.BeginRequest(chainKeyID, chainAlgorithm, "header-1", "question-1", 1000); err != nil {
		t.Fatalf("BeginRequest failed: %v", err)
	}
}

func segmentAt(signedAt int64) impl.SegmentSpec {
	return impl.SegmentSpec{
		KeyID:          chainKeyID,
		Algorithm:      chainAlgorithm,
		HeaderDigest:   "header-seg",
		QuestionDigest: "question-seg",
		SignedAt:       signedAt,
		Records:        []string{"answer-1", "signature-1"},
		SignatureAt:    1,
	}
}

func mustAppend(t *testing.T, chain *impl.DnsMessageAuthChain, seq int, seg impl.SegmentSpec) {
	t.Helper()
	if err := chain.AppendSegment(seq, seg); err != nil {
		t.Fatalf("AppendSegment(%d) failed: %v", seq, err)
	}
}

func TestBeginRequestValidatesInputs(t *testing.T) {
	chain := newChain(100)
	mustSetNow(t, chain, 1000)
	cases := []struct {
		name                               string
		keyID, algorithm, header, question string
	}{
		{"blank key", "", chainAlgorithm, "header-1", "question-1"},
		{"blank algorithm", chainKeyID, "", "header-1", "question-1"},
		{"blank header", chainKeyID, chainAlgorithm, "", "question-1"},
		{"blank question", chainKeyID, chainAlgorithm, "header-1", ""},
	}
	for _, tc := range cases {
		if err := chain.BeginRequest(tc.keyID, tc.algorithm, tc.header, tc.question, 1000); !errors.Is(err, impl.ErrInvalidChain) {
			t.Fatalf("%s: error = %v, want ErrInvalidChain", tc.name, err)
		}
	}
	if err := chain.SetNow(-1); !errors.Is(err, impl.ErrInvalidChain) {
		t.Fatalf("negative clock error = %v, want ErrInvalidChain", err)
	}
	if state := chain.State(); state.Segments != 0 || state.PreviousDigest != "" {
		t.Fatalf("state after rejected request = %+v, want empty", state)
	}
}

func TestBeginRequestRejectsTimeOutsideWindow(t *testing.T) {
	late := newChain(100)
	mustSetNow(t, late, 1000)
	if err := late.BeginRequest(chainKeyID, chainAlgorithm, "header-1", "question-1", 1101); !errors.Is(err, impl.ErrTimeOutOfWindow) {
		t.Fatalf("future request error = %v, want ErrTimeOutOfWindow", err)
	}
	early := newChain(100)
	mustSetNow(t, early, 1000)
	if err := early.BeginRequest(chainKeyID, chainAlgorithm, "header-1", "question-1", 899); !errors.Is(err, impl.ErrTimeOutOfWindow) {
		t.Fatalf("stale request error = %v, want ErrTimeOutOfWindow", err)
	}
	boundary := newChain(100)
	mustSetNow(t, boundary, 1000)
	if err := boundary.BeginRequest(chainKeyID, chainAlgorithm, "header-1", "question-1", 1100); err != nil {
		t.Fatalf("boundary request failed: %v", err)
	}
	if state := boundary.State(); state.Segments != 0 || state.PreviousDigest == "" || state.LastSignedAt != 1100 {
		t.Fatalf("state = %+v, want a signed request at the window boundary", state)
	}
}

func TestBeginRequestTwiceRejected(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	if err := chain.BeginRequest("key-2", chainAlgorithm, "header-2", "question-2", 1000); !errors.Is(err, impl.ErrChainStarted) {
		t.Fatalf("second request error = %v, want ErrChainStarted", err)
	}
	state := chain.State()
	if state.KeyID != chainKeyID || state.PreviousDigest == "" {
		t.Fatalf("state after second request = %+v, want the original request", state)
	}
}

func TestAppendRequiresBegin(t *testing.T) {
	chain := newChain(100)
	mustSetNow(t, chain, 1000)
	if err := chain.AppendSegment(1, segmentAt(1000)); !errors.Is(err, impl.ErrChainNotStarted) {
		t.Fatalf("append without request error = %v, want ErrChainNotStarted", err)
	}
	if _, ok := chain.DigestAt(1); ok {
		t.Fatal("rejected append recorded a digest")
	}
}

func TestAppendValidatesFields(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	cases := []struct {
		name string
		seg  impl.SegmentSpec
	}{
		{"blank key", impl.SegmentSpec{Algorithm: chainAlgorithm, HeaderDigest: "h", QuestionDigest: "q", Records: []string{"sig"}, SignatureAt: 0}},
		{"blank algorithm", impl.SegmentSpec{KeyID: chainKeyID, HeaderDigest: "h", QuestionDigest: "q", Records: []string{"sig"}, SignatureAt: 0}},
		{"blank header", impl.SegmentSpec{KeyID: chainKeyID, Algorithm: chainAlgorithm, QuestionDigest: "q", Records: []string{"sig"}, SignatureAt: 0}},
		{"blank question", impl.SegmentSpec{KeyID: chainKeyID, Algorithm: chainAlgorithm, HeaderDigest: "h", Records: []string{"sig"}, SignatureAt: 0}},
	}
	for _, tc := range cases {
		if err := chain.AppendSegment(1, tc.seg); !errors.Is(err, impl.ErrInvalidChain) {
			t.Fatalf("%s: error = %v, want ErrInvalidChain", tc.name, err)
		}
	}
	if state := chain.State(); state.Segments != 0 {
		t.Fatalf("segments after rejected appends = %d, want 0", state.Segments)
	}
}

func TestAppendRejectsSignatureNotLast(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	seg := segmentAt(1000)
	seg.SignatureAt = 0
	if err := chain.AppendSegment(1, seg); !errors.Is(err, impl.ErrSignatureNotLast) {
		t.Fatalf("signature position error = %v, want ErrSignatureNotLast", err)
	}
	if stats := chain.Stats(); stats.Rejected != 1 || stats.Verified != 0 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
	if state := chain.State(); state.Segments != 0 {
		t.Fatalf("segments = %d, want 0", state.Segments)
	}
}

func TestAppendRejectsAlgorithmMismatch(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	seg := segmentAt(1000)
	seg.Algorithm = "rsa-sha256"
	if err := chain.AppendSegment(1, seg); !errors.Is(err, impl.ErrAlgorithmMismatch) {
		t.Fatalf("algorithm mismatch error = %v, want ErrAlgorithmMismatch", err)
	}
	if _, ok := chain.DigestAt(1); ok {
		t.Fatal("algorithm mismatch recorded a digest")
	}
}

func TestAppendAdvancesSegments(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	mustAppend(t, chain, 1, segmentAt(1000))
	mustAppend(t, chain, 2, segmentAt(1001))
	mustAppend(t, chain, 3, segmentAt(1002))
	state := chain.State()
	if state.Segments != 3 || state.LastSignedAt != 1002 || state.KeyID != chainKeyID || state.Algorithm != chainAlgorithm {
		t.Fatalf("state = %+v, want three segments ending at 1002", state)
	}
	stats := chain.Stats()
	if stats.Segments != 3 || stats.Verified != 3 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want three verified segments", stats)
	}
}

func TestAppendChainsDigests(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	requestDigest, ok := chain.DigestAt(0)
	if !ok || requestDigest == "" {
		t.Fatal("request digest is missing")
	}
	mustAppend(t, chain, 1, segmentAt(1000))
	first, ok := chain.DigestAt(1)
	if !ok || first == "" || first == requestDigest {
		t.Fatalf("first segment digest = %q, want a new non-empty digest", first)
	}
	mustAppend(t, chain, 2, segmentAt(1001))
	second, ok := chain.DigestAt(2)
	if !ok || second == "" || second == first {
		t.Fatalf("second segment digest = %q, want a new non-empty digest", second)
	}
	if chain.State().PreviousDigest != second {
		t.Fatalf("previous digest = %q, want %q", chain.State().PreviousDigest, second)
	}
	other := newChain(100)
	mustBegin(t, other)
	changed := segmentAt(1000)
	changed.HeaderDigest = "header-other"
	mustAppend(t, other, 1, changed)
	otherFirst, _ := other.DigestAt(1)
	if otherFirst == first {
		t.Fatalf("different message headers produced the same digest %q", first)
	}
}

func TestAppendRejectsOutOfWindow(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	future := segmentAt(1101)
	if err := chain.AppendSegment(1, future); !errors.Is(err, impl.ErrTimeOutOfWindow) {
		t.Fatalf("future segment error = %v, want ErrTimeOutOfWindow", err)
	}
	stale := segmentAt(899)
	if err := chain.AppendSegment(1, stale); !errors.Is(err, impl.ErrTimeOutOfWindow) {
		t.Fatalf("stale segment error = %v, want ErrTimeOutOfWindow", err)
	}
	mustAppend(t, chain, 1, segmentAt(1050))
}

func TestFailedAppendKeepsState(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	mustAppend(t, chain, 1, segmentAt(1000))
	before := chain.State()
	beforeStats := chain.Stats()
	digest, _ := chain.DigestAt(1)
	bad := segmentAt(1001)
	bad.SignatureAt = 0
	if err := chain.AppendSegment(2, bad); !errors.Is(err, impl.ErrSignatureNotLast) {
		t.Fatalf("bad segment error = %v, want ErrSignatureNotLast", err)
	}
	if after := chain.State(); !reflect.DeepEqual(after, before) {
		t.Fatalf("state after failed append = %+v, want %+v", after, before)
	}
	if chain.Stats().Verified != beforeStats.Verified || chain.Stats().Segments != beforeStats.Segments {
		t.Fatalf("stats after failed append = %+v, want %+v", chain.Stats(), beforeStats)
	}
	if _, ok := chain.DigestAt(2); ok {
		t.Fatal("failed append recorded a digest")
	}
	if got, _ := chain.DigestAt(1); got != digest {
		t.Fatalf("digest 1 after failed append = %q, want %q", got, digest)
	}
	mustAppend(t, chain, 2, segmentAt(1001))
	if chain.State().Segments != 2 {
		t.Fatalf("segments after recovery = %d, want 2", chain.State().Segments)
	}
}

func TestCompleteRequiresSegments(t *testing.T) {
	chain := newChain(100)
	if err := chain.Complete(); !errors.Is(err, impl.ErrChainNotStarted) {
		t.Fatalf("complete without request error = %v, want ErrChainNotStarted", err)
	}
	mustBegin(t, chain)
	if err := chain.Complete(); !errors.Is(err, impl.ErrIncompleteExchange) {
		t.Fatalf("complete without segments error = %v, want ErrIncompleteExchange", err)
	}
	if chain.State().Complete {
		t.Fatal("empty exchange was marked complete")
	}
}

func TestCompleteMarksVerified(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	mustAppend(t, chain, 1, segmentAt(1000))
	if err := chain.Complete(); err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if !chain.State().Complete {
		t.Fatal("exchange is not marked complete")
	}
	if err := chain.Complete(); err != nil {
		t.Fatalf("repeated Complete failed: %v", err)
	}
	if err := chain.AppendSegment(2, segmentAt(1001)); !errors.Is(err, impl.ErrChainComplete) {
		t.Fatalf("append after complete error = %v, want ErrChainComplete", err)
	}
}

func TestSnapshotRestorePreservesChain(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	mustAppend(t, chain, 1, segmentAt(1000))
	mustAppend(t, chain, 2, segmentAt(1001))
	data, err := chain.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newChain(100)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(restored.State(), chain.State()) {
		t.Fatalf("restored state = %+v, want %+v", restored.State(), chain.State())
	}
	if restored.Now() != chain.Now() || restored.Stats() != chain.Stats() {
		t.Fatalf("restored clock/stats = %d/%+v, want %d/%+v", restored.Now(), restored.Stats(), chain.Now(), chain.Stats())
	}
	for seq := 0; seq <= 2; seq++ {
		want, ok := chain.DigestAt(seq)
		if !ok {
			t.Fatalf("original chain lost digest %d", seq)
		}
		got, ok := restored.DigestAt(seq)
		if !ok || got != want {
			t.Fatalf("restored digest %d = %q/%v, want %q", seq, got, ok, want)
		}
	}
	mustAppend(t, chain, 3, segmentAt(1002))
	mustAppend(t, restored, 3, segmentAt(1002))
	if !reflect.DeepEqual(restored.State(), chain.State()) {
		t.Fatalf("state after restored append = %+v, want %+v", restored.State(), chain.State())
	}
	if err := restored.Complete(); err != nil {
		t.Fatalf("Complete after restore failed: %v", err)
	}
	if !restored.State().Complete {
		t.Fatal("restored chain did not complete")
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	chain := newChain(100)
	mustBegin(t, chain)
	mustAppend(t, chain, 1, segmentAt(1000))
	before := chain.State()
	digest, _ := chain.DigestAt(1)
	for _, payload := range [][]byte{nil, {}, []byte("not-a-snapshot"), []byte(`{"started":true,"state":{}}`)} {
		if err := chain.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", payload, err)
		}
	}
	if after := chain.State(); !reflect.DeepEqual(after, before) {
		t.Fatalf("state after malformed restore = %+v, want %+v", after, before)
	}
	if got, _ := chain.DigestAt(1); got != digest {
		t.Fatalf("digest after malformed restore = %q, want %q", got, digest)
	}
	mustAppend(t, chain, 2, segmentAt(1001))
	if chain.State().Segments != 2 {
		t.Fatalf("segments after recovery = %d, want 2", chain.State().Segments)
	}
}
