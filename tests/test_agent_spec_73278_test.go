package task

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch65-go-safety-auth-08"
)

func TestAgentUID73278_MinRuleBeatsRegistrationOrder(t *testing.T) {
	d := newDag(8, 8)
	mustAttr(t, d, "a1", "secret-v1")
	mustAttr(t, d, "a2", "secret-v2")
	mustAttr(t, d, "a3", "secret-v3")
	mustPred(t, d, "pred-p")
	mustRule(t, d, "pred-p", "a1", "a2")
	mustRule(t, d, "pred-p", "a3")

	coverage, err := d.Coverage([]string{"pred-p"})
	if err != nil {
		t.Fatalf("Coverage failed: %v", err)
	}
	if !reflect.DeepEqual(coverage.Attributes, []string{"a3"}) {
		t.Fatalf("coverage = %v, want [a3]", coverage.Attributes)
	}

	proof, err := d.Issue([]string{"pred-p"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if len(proof.Claims) != 1 {
		t.Fatalf("claims = %+v, want 1", proof.Claims)
	}
	claim := proof.Claims[0]
	if !reflect.DeepEqual(claim.Sources, []string{"a3"}) {
		t.Fatalf("claim sources = %v, want [a3]", claim.Sources)
	}
	if !reflect.DeepEqual(claim.Attributes, []string{"a3"}) {
		t.Fatalf("claim attributes = %v, want [a3]", claim.Attributes)
	}
	if len(proof.Commitments) != 1 || proof.Commitments[0].Attribute != "a3" {
		t.Fatalf("commitments = %+v, want only a3", proof.Commitments)
	}
}

func TestAgentUID73278_TieUsesEarliestRule(t *testing.T) {
	d := newDag(8, 8)
	mustAttr(t, d, "a1", "v1")
	mustAttr(t, d, "a2", "v2")
	mustPred(t, d, "pred-p")
	mustRule(t, d, "pred-p", "a1")
	mustRule(t, d, "pred-p", "a2")

	proof, err := d.Issue([]string{"pred-p"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"a1"}) {
		t.Fatalf("coverage = %v, want earliest-rule attr [a1]", proof.Coverage)
	}
	if !reflect.DeepEqual(proof.Claims[0].Sources, []string{"a1"}) {
		t.Fatalf("claim sources = %v, want earliest rule [a1]", proof.Claims[0].Sources)
	}
}

func TestAgentUID73278_DirectShortPathExcludesLongPathAttrs(t *testing.T) {
	d := newDag(8, 8)
	mustAttr(t, d, "attr-age", "41")
	mustAttr(t, d, "attr-doc", "DOC-SECRET-73278")
	mustAttr(t, d, "attr-consent", "granted")
	mustAttr(t, d, "attr-region", "CN")
	mustPred(t, d, "pred-adult")
	mustPred(t, d, "pred-keeper")
	// Long indirect path registered first: adult <- keeper, region;
	// keeper <- doc, consent expands to {doc, consent, region} (3 attrs).
	mustRule(t, d, "pred-keeper", "attr-doc", "attr-consent")
	mustRule(t, d, "pred-adult", "pred-keeper", "attr-region")
	// Short direct path registered last: adult <- age (1 attr).
	mustRule(t, d, "pred-adult", "attr-age")

	proof, err := d.Issue([]string{"pred-adult"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"attr-age"}) {
		t.Fatalf("coverage = %v, want only [attr-age]", proof.Coverage)
	}
	if !reflect.DeepEqual(proof.Claims[0].Attributes, []string{"attr-age"}) {
		t.Fatalf("claim attributes = %v, want [attr-age]", proof.Claims[0].Attributes)
	}
	raw, _ := json.Marshal(proof)
	if strings.Contains(string(raw), "DOC-SECRET-73278") || strings.Contains(string(raw), "granted") {
		t.Fatalf("proof leaks raw values: %s", raw)
	}
	for _, c := range proof.Commitments {
		if c.Digest == "" || c.Digest == "41" {
			t.Fatalf("bad digest %+v", c)
		}
		if len(c.Digest) != 64 {
			t.Fatalf("digest = %q, want 64 hex chars", c.Digest)
		}
	}
}

func TestAgentUID73278_RecursiveChoiceOptimizesSubPredicate(t *testing.T) {
	d := newDag(8, 8)
	mustAttr(t, d, "a", "va")
	mustAttr(t, d, "b", "vb")
	mustAttr(t, d, "c", "vc")
	mustPred(t, d, "sub")
	mustPred(t, d, "top")
	mustRule(t, d, "sub", "a", "b") // sub long rule first (2)
	mustRule(t, d, "sub", "c")      // sub short rule second (1)
	mustRule(t, d, "top", "sub")
	proof, err := d.Issue([]string{"top"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"c"}) {
		t.Fatalf("coverage = %v, want [c] via optimized sub", proof.Coverage)
	}
	if !reflect.DeepEqual(proof.Claims[0].Attributes, []string{"c"}) {
		t.Fatalf("claim attrs = %v, want [c]", proof.Claims[0].Attributes)
	}
}

func TestAgentUID73278_DuplicateRequestDedupAndClaimOrder(t *testing.T) {
	d := newDag(8, 8)
	mustAttr(t, d, "a", "va")
	mustAttr(t, d, "b", "vb")
	mustAttr(t, d, "c", "vc")
	mustPred(t, d, "p1")
	mustPred(t, d, "p2")
	mustPred(t, d, "p3")
	mustRule(t, d, "p1", "a")
	mustRule(t, d, "p2", "b")
	mustRule(t, d, "p3", "c")

	request := []string{"p3", "p1", "p3", "p2", "p1"}
	cov, err := d.Coverage(request)
	if err != nil {
		t.Fatalf("Coverage failed: %v", err)
	}
	if !reflect.DeepEqual(cov.Predicates, []string{"p3", "p1", "p2"}) {
		t.Fatalf("coverage predicates = %v, want first-appearance dedup", cov.Predicates)
	}
	if !reflect.DeepEqual(cov.Attributes, []string{"a", "b", "c"}) {
		t.Fatalf("coverage attrs = %v, want [a b c]", cov.Attributes)
	}

	proof, err := d.Issue(request)
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Requested, request) {
		t.Fatalf("Requested = %v, want verbatim request %v", proof.Requested, request)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"a", "b", "c"}) {
		t.Fatalf("proof coverage = %v", proof.Coverage)
	}
	if len(proof.Commitments) != 3 {
		t.Fatalf("commitments = %d, want 3", len(proof.Commitments))
	}
	if got := []string{proof.Commitments[0].Attribute, proof.Commitments[1].Attribute, proof.Commitments[2].Attribute}; !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("commitment order = %v, want [a b c]", got)
	}
	if len(proof.Claims) != 3 {
		t.Fatalf("claims = %d, want 3 unique claims", len(proof.Claims))
	}
	gotPreds := []string{proof.Claims[0].Predicate, proof.Claims[1].Predicate, proof.Claims[2].Predicate}
	if !reflect.DeepEqual(gotPreds, []string{"p3", "p1", "p2"}) {
		t.Fatalf("claim order = %v, want first-appearance [p3 p1 p2]", gotPreds)
	}
	if stats := d.Stats(); stats.Proofs != 1 {
		t.Fatalf("proofs = %d, want 1 for one deduped request", stats.Proofs)
	}
}

func TestAgentUID73278_CommitmentDeterministicAndValueSafe(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-age", "41")
	mustPred(t, d, "pred-adult")
	mustRule(t, d, "pred-adult", "attr-age")

	first, err := d.Issue([]string{"pred-adult"})
	if err != nil {
		t.Fatalf("first Issue: %v", err)
	}
	second, err := d.Issue([]string{"pred-adult"})
	if err != nil {
		t.Fatalf("second Issue: %v", err)
	}
	if !reflect.DeepEqual(first.Commitments, second.Commitments) {
		t.Fatalf("commitments diverged: %+v vs %+v", first.Commitments, second.Commitments)
	}
	digest := first.Commitments[0].Digest
	if len(digest) != 64 || strings.Trim(digest, "0123456789abcdef") != "" {
		t.Fatalf("digest %q is not lowercase sha256 hex", digest)
	}
	if digest == "41" {
		t.Fatal("digest must not equal raw value")
	}

	other := newDag(4, 4)
	mustAttr(t, other, "attr-age", "42")
	mustPred(t, other, "pred-adult")
	mustRule(t, other, "pred-adult", "attr-age")
	otherProof, err := other.Issue([]string{"pred-adult"})
	if err != nil {
		t.Fatalf("other Issue: %v", err)
	}
	if otherProof.Commitments[0].Digest == digest {
		t.Fatal("digests for different values must differ")
	}
}

func TestAgentUID73278_SnapshotRoundTripOrderAndDigest(t *testing.T) {
	d := newDag(0, 0)
	mustAttr(t, d, "a1", "value-one-73278")
	mustAttr(t, d, "a2", "value-two-73278")
	mustAttr(t, d, "a3", "value-three-73278")
	mustPred(t, d, "pred-p")
	mustPred(t, d, "pred-q")
	// Tie on pred-p: earliest rule (a1) must win and stay winning.
	mustRule(t, d, "pred-p", "a1")
	mustRule(t, d, "pred-p", "a2")
	// Multi-source rule keeps registered source order in claims.
	mustRule(t, d, "pred-q", "pred-p", "a3")

	before, err := d.Issue([]string{"pred-q"})
	if err != nil {
		t.Fatalf("Issue before snapshot: %v", err)
	}
	if !reflect.DeepEqual(before.Coverage, []string{"a1", "a3"}) {
		t.Fatalf("before coverage = %v", before.Coverage)
	}
	if !reflect.DeepEqual(before.Claims[0].Sources, []string{"pred-p", "a3"}) {
		t.Fatalf("claim sources order = %v", before.Claims[0].Sources)
	}
	if !reflect.DeepEqual(before.Claims[0].Attributes, []string{"a1", "a3"}) {
		t.Fatalf("claim attrs = %v", before.Claims[0].Attributes)
	}
	if _, err := d.Issue([]string{"pred-ghost"}); !errors.Is(err, impl.ErrPredicateNotFound) {
		t.Fatalf("failed Issue setup: %v", err)
	}
	beforeStats := d.Stats()
	if beforeStats.Proofs != 1 || beforeStats.Rejected != 1 {
		t.Fatalf("pre-snapshot counters = %+v, want Proofs=1 Rejected=1", beforeStats)
	}

	data, err := d.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	restored := newDag(0, 0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	dataAgain, err := restored.Snapshot()
	if err != nil {
		t.Fatalf("re-Snapshot: %v", err)
	}
	if !reflect.DeepEqual(data, dataAgain) {
		t.Fatal("snapshot bytes are not stable across restore")
	}
	if got := restored.Stats(); got != beforeStats {
		t.Fatalf("restored stats = %+v, want %+v", got, beforeStats)
	}
	if err := restored.Validate(); err != nil {
		t.Fatalf("Validate after restore: %v", err)
	}

	after, err := restored.Issue([]string{"pred-q"})
	if err != nil {
		t.Fatalf("Issue after restore: %v", err)
	}
	if !reflect.DeepEqual(after.Coverage, before.Coverage) {
		t.Fatalf("coverage after restore = %v, want %v", after.Coverage, before.Coverage)
	}
	if !reflect.DeepEqual(after.Commitments, before.Commitments) {
		t.Fatalf("commitments after restore = %+v, want %+v", after.Commitments, before.Commitments)
	}
	if !reflect.DeepEqual(after.Claims, before.Claims) {
		t.Fatalf("claims after restore = %+v, want %+v", after.Claims, before.Claims)
	}

	gen := restored.GraphGeneration()
	mustAttr(t, restored, "a4", "value-four-73278")
	if got := restored.GraphGeneration(); got != gen+1 {
		t.Fatalf("generation after new registration = %d, want %d", got, gen+1)
	}
	if err := restored.AddRule("pred-p", []string{"a1"}); err != nil {
		t.Fatalf("duplicate rule after restore failed: %v", err)
	}
	if got := restored.GraphGeneration(); got != gen+1 {
		t.Fatalf("duplicate rule bumped generation to %d, want %d", got, gen+1)
	}
}

func TestAgentUID73278_RestoreInvalidPayloadsKeepState(t *testing.T) {
	good := newDag(4, 4)
	mustAttr(t, good, "a", "va")
	mustPred(t, good, "p")
	mustRule(t, good, "p", "a")
	goodSnap, err := good.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot good: %v", err)
	}

	invalid := [][]byte{
		nil,
		{},
		[]byte("not-a-snapshot"),
		[]byte(`{}`),
		[]byte(`{"format":"wrong","version":1}`),
		[]byte(`{"format":"gsb/batch65-go-safety-auth-08/attribute-predicate-dag","version":99}`),
		[]byte(`{"format":"gsb/batch65-go-safety-auth-08/attribute-predicate-dag","version":1,"attributes":[{"name":"a","value":"v"}],"predicates":[{"name":"p"}],"rules":[{"target":"ghost","sources":["a"]}]}`),
		[]byte(`{"format":"gsb/batch65-go-safety-auth-08/attribute-predicate-dag","version":1,"attributes":[{"name":"a","value":"v"}],"predicates":[{"name":"p"}],"rules":[{"target":"p","sources":["ghost"]}]}`),
		[]byte(`{"format":"gsb/batch65-go-safety-auth-08/attribute-predicate-dag","version":1,"attributes":[{"name":"a","value":"v"},{"name":"a","value":"v2"}],"predicates":[],"rules":[]}`),
		append(append([]byte{}, goodSnap...), []byte(` extra`)...),
	}
	for i, payload := range invalid {
		d := newDag(4, 4)
		mustAttr(t, d, "a", "va")
		mustPred(t, d, "p")
		mustRule(t, d, "p", "a")
		before := d.Stats()
		if err := d.Restore(payload); !errors.Is(err, impl.ErrSnapshotInvalid) {
			t.Fatalf("case %d: Restore error = %v, want ErrSnapshotInvalid", i, err)
		}
		if got := d.Stats(); got != before {
			t.Fatalf("case %d: stats changed after bad restore: %+v vs %+v", i, got, before)
		}
		proof, err := d.Issue([]string{"p"})
		if err != nil {
			t.Fatalf("case %d: Issue after bad restore failed: %v", i, err)
		}
		if !reflect.DeepEqual(proof.Coverage, []string{"a"}) {
			t.Fatalf("case %d: coverage after bad restore = %v", i, proof.Coverage)
		}
	}
}

func TestAgentUID73278_RestoreEmptyReplacesState(t *testing.T) {
	empty := newDag(2, 2)
	emptySnap, err := empty.Snapshot()
	if err != nil {
		t.Fatalf("empty snapshot: %v", err)
	}
	d := newDag(4, 4)
	mustAttr(t, d, "a", "va")
	mustPred(t, d, "p")
	mustRule(t, d, "p", "a")
	if err := d.Restore(emptySnap); err != nil {
		t.Fatalf("Restore empty: %v", err)
	}
	if stats := d.Stats(); stats.Attributes != 0 || stats.Predicates != 0 || stats.Rules != 0 || stats.Generation != 0 {
		t.Fatalf("stats after empty restore = %+v", stats)
	}
	if _, err := d.Issue([]string{"p"}); !errors.Is(err, impl.ErrPredicateNotFound) {
		t.Fatalf("Issue after empty restore error = %v, want ErrPredicateNotFound", err)
	}
}

func TestAgentUID73278_RestoreIntoSameDagReplacesLaterMutations(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "a", "va")
	mustPred(t, d, "p")
	mustRule(t, d, "p", "a")
	snap, err := d.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	mustAttr(t, d, "b", "vb")
	mustPred(t, d, "q")
	if stats := d.Stats(); stats.Attributes != 2 || stats.Predicates != 2 || stats.Generation != 5 {
		t.Fatalf("mutated setup stats = %+v", stats)
	}

	if err := d.Restore(snap); err != nil {
		t.Fatalf("Restore into same DAG: %v", err)
	}
	if stats := d.Stats(); stats.Attributes != 1 || stats.Predicates != 1 || stats.Rules != 1 || stats.Generation != 3 {
		t.Fatalf("same-DAG restore stats = %+v, want 1/1/1/gen3", stats)
	}
	proof, err := d.Issue([]string{"p"})
	if err != nil {
		t.Fatalf("Issue after same-DAG restore: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"a"}) {
		t.Fatalf("coverage = %v, want [a]", proof.Coverage)
	}
	if _, err := d.Issue([]string{"q"}); !errors.Is(err, impl.ErrPredicateNotFound) {
		t.Fatalf("later predicate q must be gone after restore, got %v", err)
	}
}

func TestAgentUID73278_ConcurrentMixedSuccessAndFailure(t *testing.T) {
	d := newDag(8, 8)
	mustAttr(t, d, "a", "va")
	mustPred(t, d, "ok")
	mustPred(t, d, "orphan")
	mustRule(t, d, "ok", "a")

	const okWorkers, badWorkers = 32, 16
	var okCount, badCount int64
	var wg sync.WaitGroup
	var covMu sync.Mutex
	var wantCov []string

	for i := 0; i < okWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			proof, err := d.Issue([]string{"ok", "ok"})
			if err != nil {
				t.Errorf("successful worker Issue: %v", err)
				return
			}
			atomic.AddInt64(&okCount, 1)
			covMu.Lock()
			if wantCov == nil {
				wantCov = proof.Coverage
			} else if !reflect.DeepEqual(wantCov, proof.Coverage) {
				t.Errorf("coverage diverged: %v vs %v", wantCov, proof.Coverage)
			}
			covMu.Unlock()
		}()
	}
	for i := 0; i < badWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := d.Issue([]string{"orphan"}); !errors.Is(err, impl.ErrNoDerivation) {
				t.Errorf("bad worker error = %v, want ErrNoDerivation", err)
				return
			}
			atomic.AddInt64(&badCount, 1)
		}()
	}
	wg.Wait()

	if okCount != okWorkers || badCount != badWorkers {
		t.Fatalf("counts ok=%d bad=%d, want %d/%d", okCount, badCount, okWorkers, badWorkers)
	}
	stats := d.Stats()
	if stats.Proofs != okWorkers {
		t.Fatalf("Proofs = %d, want %d", stats.Proofs, okWorkers)
	}
	if stats.Rejected != badWorkers {
		t.Fatalf("Rejected = %d, want %d", stats.Rejected, badWorkers)
	}
}

func TestAgentUID73278_GlobalCycleRejectsWholeRequest(t *testing.T) {
	d := newDag(8, 8)
	mustAttr(t, d, "a", "va")
	mustPred(t, d, "good")
	mustPred(t, d, "c1")
	mustPred(t, d, "c2")
	mustRule(t, d, "good", "a")
	mustRule(t, d, "c1", "c2")
	mustRule(t, d, "c2", "c1")

	if err := d.Validate(); !errors.Is(err, impl.ErrDerivationCycle) {
		t.Fatalf("Validate = %v, want ErrDerivationCycle", err)
	}
	if _, err := d.Coverage([]string{"good"}); !errors.Is(err, impl.ErrDerivationCycle) {
		t.Fatalf("Coverage unrelated request = %v, want ErrDerivationCycle", err)
	}
	if _, err := d.Issue([]string{"good"}); !errors.Is(err, impl.ErrDerivationCycle) {
		t.Fatalf("Issue unrelated request = %v, want ErrDerivationCycle", err)
	}
	if stats := d.Stats(); stats.Proofs != 0 {
		t.Fatalf("Proofs = %d, want 0", stats.Proofs)
	}
}

func TestAgentUID73278_CallOrderDoesNotChangeConclusion(t *testing.T) {
	build := func() *impl.AttributePredicateDag {
		d := newDag(8, 8)
		mustAttr(t, d, "a", "va")
		mustAttr(t, d, "b", "vb")
		mustPred(t, d, "p")
		mustPred(t, d, "q")
		mustRule(t, d, "p", "a", "b")
		mustRule(t, d, "p", "a")
		mustRule(t, d, "q", "p")
		return d
	}

	d1 := build()
	if err := d1.Validate(); err != nil {
		t.Fatalf("d1 Validate: %v", err)
	}
	cov1, err := d1.Coverage([]string{"q", "p"})
	if err != nil {
		t.Fatalf("d1 Coverage: %v", err)
	}
	proof1, err := d1.Issue([]string{"q", "p"})
	if err != nil {
		t.Fatalf("d1 Issue: %v", err)
	}

	d2 := build()
	proof2, err := d2.Issue([]string{"q", "p"})
	if err != nil {
		t.Fatalf("d2 Issue: %v", err)
	}
	cov2, err := d2.Coverage([]string{"q", "p"})
	if err != nil {
		t.Fatalf("d2 Coverage: %v", err)
	}
	if err := d2.Validate(); err != nil {
		t.Fatalf("d2 Validate: %v", err)
	}

	if !reflect.DeepEqual(cov1.Attributes, cov2.Attributes) {
		t.Fatalf("coverage order dependence: %v vs %v", cov1.Attributes, cov2.Attributes)
	}
	if !reflect.DeepEqual(proof1.Coverage, proof2.Coverage) ||
		!reflect.DeepEqual(proof1.Commitments, proof2.Commitments) ||
		!reflect.DeepEqual(proof1.Claims, proof2.Claims) {
		t.Fatalf("proof order dependence:\n%+v\nvs\n%+v", proof1, proof2)
	}
}

func TestAgentUID73278_BlankPredicateNameRejected(t *testing.T) {
	d := newDag(2, 2)
	if err := d.AddPredicate("   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank predicate = %v, want ErrInvalidRequest", err)
	}
	if stats := d.Stats(); stats.Predicates != 0 || stats.Generation != 0 {
		t.Fatalf("state changed after blank predicate: %+v", stats)
	}
}
