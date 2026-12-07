package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-08"
)

func newDag(maxAttrs, maxPreds int) *impl.AttributePredicateDag {
	return impl.NewAttributePredicateDag(impl.PredicateConfig{MaxAttributes: maxAttrs, MaxPredicates: maxPreds})
}

func mustAttr(t *testing.T, d *impl.AttributePredicateDag, name, value string) {
	t.Helper()
	if err := d.AddAttribute(name, value); err != nil {
		t.Fatalf("AddAttribute(%q) failed: %v", name, err)
	}
}

func mustPred(t *testing.T, d *impl.AttributePredicateDag, name string) {
	t.Helper()
	if err := d.AddPredicate(name); err != nil {
		t.Fatalf("AddPredicate(%q) failed: %v", name, err)
	}
}

func mustRule(t *testing.T, d *impl.AttributePredicateDag, predicate string, sources ...string) {
	t.Helper()
	if err := d.AddRule(predicate, sources); err != nil {
		t.Fatalf("AddRule(%q, %v) failed: %v", predicate, sources, err)
	}
}

func TestAddAttributeValidatesAndDeduplicates(t *testing.T) {
	d := newDag(4, 4)
	if err := d.AddAttribute(" ", "value-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank name error = %v, want ErrInvalidRequest", err)
	}
	if err := d.AddAttribute("attr-a", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank value error = %v, want ErrInvalidRequest", err)
	}
	mustAttr(t, d, "attr-a", "value-a")
	if err := d.AddAttribute("attr-a", "value-b"); !errors.Is(err, impl.ErrNodeExists) {
		t.Fatalf("duplicate attribute error = %v, want ErrNodeExists", err)
	}
	if err := d.AddPredicate("attr-a"); !errors.Is(err, impl.ErrNodeExists) {
		t.Fatalf("cross kind registration error = %v, want ErrNodeExists", err)
	}
	stats := d.Stats()
	if stats.Attributes != 1 || stats.Predicates != 0 || stats.Generation != 1 {
		t.Fatalf("stats = %+v, want one attribute and generation 1", stats)
	}
}

func TestAddPredicateEnforcesBudget(t *testing.T) {
	d := newDag(2, 1)
	mustAttr(t, d, "attr-a", "value-a")
	mustAttr(t, d, "attr-b", "value-b")
	if err := d.AddAttribute("attr-c", "value-c"); !errors.Is(err, impl.ErrAttributeBudget) {
		t.Fatalf("attribute over budget error = %v, want ErrAttributeBudget", err)
	}
	mustPred(t, d, "pred-p")
	if err := d.AddPredicate("pred-q"); !errors.Is(err, impl.ErrPredicateBudget) {
		t.Fatalf("predicate over budget error = %v, want ErrPredicateBudget", err)
	}
	if err := d.AddPredicate("pred-p"); !errors.Is(err, impl.ErrNodeExists) {
		t.Fatalf("duplicate predicate error = %v, want ErrNodeExists", err)
	}
	if stats := d.Stats(); stats.Attributes != 2 || stats.Predicates != 1 {
		t.Fatalf("stats at budget = %+v, want two attributes and one predicate", stats)
	}
}

func TestAddRuleValidatesAndDeduplicates(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	mustPred(t, d, "pred-p")
	if err := d.AddRule("pred-ghost", []string{"attr-a"}); !errors.Is(err, impl.ErrPredicateNotFound) {
		t.Fatalf("unknown predicate error = %v, want ErrPredicateNotFound", err)
	}
	if err := d.AddRule("pred-p", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty sources error = %v, want ErrInvalidRequest", err)
	}
	if err := d.AddRule("pred-p", []string{"attr-ghost"}); !errors.Is(err, impl.ErrNodeNotFound) {
		t.Fatalf("unknown source error = %v, want ErrNodeNotFound", err)
	}
	mustRule(t, d, "pred-p", "attr-a")
	generation := d.GraphGeneration()
	if err := d.AddRule("pred-p", []string{"attr-a"}); err != nil {
		t.Fatalf("duplicate rule failed: %v", err)
	}
	if gen := d.GraphGeneration(); gen != generation {
		t.Fatalf("duplicate rule bumped generation to %d, want %d", gen, generation)
	}
	if stats := d.Stats(); stats.Rules != 1 {
		t.Fatalf("rule count = %d, want 1", stats.Rules)
	}
}

func TestIssueSingleAttributePredicate(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-age", "41")
	mustPred(t, d, "pred-adult")
	mustRule(t, d, "pred-adult", "attr-age")
	proof, err := d.Issue([]string{"pred-adult"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Requested, []string{"pred-adult"}) {
		t.Fatalf("requested = %v, want [pred-adult]", proof.Requested)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"attr-age"}) {
		t.Fatalf("coverage = %v, want [attr-age]", proof.Coverage)
	}
	if len(proof.Commitments) != 1 || proof.Commitments[0].Attribute != "attr-age" {
		t.Fatalf("commitments = %+v, want one attr-age commitment", proof.Commitments)
	}
	if proof.Commitments[0].Digest == "" || proof.Commitments[0].Digest == "41" {
		t.Fatalf("commitment digest = %q, want a digest that does not echo the value", proof.Commitments[0].Digest)
	}
	if len(proof.Claims) != 1 || !reflect.DeepEqual(proof.Claims[0].Sources, []string{"attr-age"}) {
		t.Fatalf("claims = %+v, want one claim from attr-age", proof.Claims)
	}
	if proof.Generation != d.GraphGeneration() {
		t.Fatalf("proof generation = %d, want %d", proof.Generation, d.GraphGeneration())
	}
	if stats := d.Stats(); stats.Proofs != 1 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want one proof", stats)
	}
}

func TestIssueChainThroughPredicates(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-age", "41")
	mustPred(t, d, "pred-adult")
	mustPred(t, d, "pred-voter")
	mustRule(t, d, "pred-adult", "attr-age")
	mustRule(t, d, "pred-voter", "pred-adult")
	proof, err := d.Issue([]string{"pred-voter"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"attr-age"}) {
		t.Fatalf("coverage = %v, want [attr-age]", proof.Coverage)
	}
	if len(proof.Claims) != 1 || proof.Claims[0].Predicate != "pred-voter" {
		t.Fatalf("claims = %+v, want one voter claim", proof.Claims)
	}
	if !reflect.DeepEqual(proof.Claims[0].Sources, []string{"pred-adult"}) {
		t.Fatalf("claim sources = %v, want [pred-adult]", proof.Claims[0].Sources)
	}
	if !reflect.DeepEqual(proof.Claims[0].Attributes, []string{"attr-age"}) {
		t.Fatalf("claim attributes = %v, want [attr-age]", proof.Claims[0].Attributes)
	}
}

func TestIssueCombinesCoverage(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	mustAttr(t, d, "attr-b", "value-b")
	mustPred(t, d, "pred-p1")
	mustPred(t, d, "pred-p2")
	mustRule(t, d, "pred-p1", "attr-a")
	mustRule(t, d, "pred-p2", "attr-b")
	proof, err := d.Issue([]string{"pred-p1", "pred-p2"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"attr-a", "attr-b"}) {
		t.Fatalf("coverage = %v, want [attr-a attr-b]", proof.Coverage)
	}
	if len(proof.Commitments) != 2 || len(proof.Claims) != 2 {
		t.Fatalf("proof = %+v, want two commitments and two claims", proof)
	}
}

func TestIssueSharesAttributeAcrossPredicates(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	mustPred(t, d, "pred-p1")
	mustPred(t, d, "pred-p2")
	mustRule(t, d, "pred-p1", "attr-a")
	mustRule(t, d, "pred-p2", "attr-a")
	proof, err := d.Issue([]string{"pred-p1", "pred-p2"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"attr-a"}) {
		t.Fatalf("coverage = %v, want [attr-a]", proof.Coverage)
	}
	if len(proof.Commitments) != 1 || len(proof.Claims) != 2 {
		t.Fatalf("proof = %+v, want one commitment and two claims", proof)
	}
}

func TestIssueRejectsUnderivablePredicate(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	mustPred(t, d, "pred-p1")
	mustPred(t, d, "pred-p2")
	mustRule(t, d, "pred-p1", "attr-a")
	if _, err := d.Issue([]string{"pred-p1", "pred-p2"}); !errors.Is(err, impl.ErrNoDerivation) {
		t.Fatalf("underivable request error = %v, want ErrNoDerivation", err)
	}
	stats := d.Stats()
	if stats.Proofs != 0 || stats.Rejected != 1 {
		t.Fatalf("stats after rejection = %+v, want no proof and one rejection", stats)
	}
	if _, err := d.Coverage([]string{"pred-p1", "pred-p2"}); !errors.Is(err, impl.ErrNoDerivation) {
		t.Fatalf("underivable coverage error = %v, want ErrNoDerivation", err)
	}
	if stats := d.Stats(); stats.Proofs != 0 || stats.Rejected != 1 {
		t.Fatalf("coverage changed counters to %+v, want them unchanged", stats)
	}
}

func TestIssueRejectsUnknownPredicate(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	if _, err := d.Issue(nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := d.Issue([]string{"pred-ghost"}); !errors.Is(err, impl.ErrPredicateNotFound) {
		t.Fatalf("unknown predicate request error = %v, want ErrPredicateNotFound", err)
	}
	if _, err := d.Coverage([]string{"pred-ghost"}); !errors.Is(err, impl.ErrPredicateNotFound) {
		t.Fatalf("unknown predicate coverage error = %v, want ErrPredicateNotFound", err)
	}
	if stats := d.Stats(); stats.Proofs != 0 {
		t.Fatalf("proof count = %d, want 0", stats.Proofs)
	}
}

func TestIssueRejectsCycle(t *testing.T) {
	d := newDag(4, 4)
	mustPred(t, d, "pred-p")
	mustPred(t, d, "pred-q")
	mustRule(t, d, "pred-p", "pred-q")
	mustRule(t, d, "pred-q", "pred-p")
	if err := d.Validate(); !errors.Is(err, impl.ErrDerivationCycle) {
		t.Fatalf("Validate error = %v, want ErrDerivationCycle", err)
	}
	if _, err := d.Issue([]string{"pred-p"}); !errors.Is(err, impl.ErrDerivationCycle) {
		t.Fatalf("cyclic request error = %v, want ErrDerivationCycle", err)
	}
	if stats := d.Stats(); stats.Proofs != 0 {
		t.Fatalf("cyclic request issued %d proofs, want 0", stats.Proofs)
	}
}

func TestValidateAcceptsAcyclicGraph(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	mustPred(t, d, "pred-p")
	mustPred(t, d, "pred-q")
	mustRule(t, d, "pred-p", "attr-a")
	mustRule(t, d, "pred-q", "pred-p")
	generation := d.GraphGeneration()
	if err := d.Validate(); err != nil {
		t.Fatalf("Validate failed on an acyclic graph: %v", err)
	}
	if gen := d.GraphGeneration(); gen != generation {
		t.Fatalf("Validate bumped generation to %d, want %d", gen, generation)
	}
	if stats := d.Stats(); stats.Proofs != 0 || stats.Rejected != 0 {
		t.Fatalf("Validate changed counters to %+v", stats)
	}
}

func TestCoverageDoesNotIssueProof(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	mustPred(t, d, "pred-p")
	mustRule(t, d, "pred-p", "attr-a")
	coverage, err := d.Coverage([]string{"pred-p"})
	if err != nil {
		t.Fatalf("Coverage failed: %v", err)
	}
	if !reflect.DeepEqual(coverage.Attributes, []string{"attr-a"}) {
		t.Fatalf("coverage = %v, want [attr-a]", coverage.Attributes)
	}
	if stats := d.Stats(); stats.Proofs != 0 {
		t.Fatalf("Coverage issued %d proofs, want 0", stats.Proofs)
	}
	proof, err := d.Issue([]string{"pred-p"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, coverage.Attributes) {
		t.Fatalf("proof coverage = %v, want %v", proof.Coverage, coverage.Attributes)
	}
	if stats := d.Stats(); stats.Proofs != 1 {
		t.Fatalf("proof count = %d, want 1", stats.Proofs)
	}
}

func TestSnapshotRestorePreservesDerivation(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	mustAttr(t, d, "attr-b", "value-b")
	mustPred(t, d, "pred-p")
	mustPred(t, d, "pred-q")
	mustRule(t, d, "pred-p", "attr-a")
	mustRule(t, d, "pred-q", "pred-p", "attr-b")
	before := d.Stats()
	data, err := d.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDag(4, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.GraphGeneration() != d.GraphGeneration() {
		t.Fatalf("restored generation = %d, want %d", restored.GraphGeneration(), d.GraphGeneration())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	proof, err := restored.Issue([]string{"pred-q"})
	if err != nil {
		t.Fatalf("Issue after restore failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"attr-a", "attr-b"}) {
		t.Fatalf("restored coverage = %v, want [attr-a attr-b]", proof.Coverage)
	}
	generation := restored.GraphGeneration()
	mustAttr(t, restored, "attr-c", "value-c")
	if gen := restored.GraphGeneration(); gen != generation+1 {
		t.Fatalf("generation after restore = %d, want %d", gen, generation+1)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	mustPred(t, d, "pred-p")
	mustRule(t, d, "pred-p", "attr-a")
	if err := d.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("malformed restore error = %v, want ErrSnapshotInvalid", err)
	}
	if err := d.Restore(nil); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("nil restore error = %v, want ErrSnapshotInvalid", err)
	}
	proof, err := d.Issue([]string{"pred-p"})
	if err != nil {
		t.Fatalf("Issue after bad restore failed: %v", err)
	}
	if !reflect.DeepEqual(proof.Coverage, []string{"attr-a"}) {
		t.Fatalf("coverage after bad restore = %v, want [attr-a]", proof.Coverage)
	}
	if stats := d.Stats(); stats.Attributes != 1 || stats.Predicates != 1 || stats.Rules != 1 {
		t.Fatalf("stats after bad restore = %+v, want the original graph", stats)
	}
}

func TestConcurrentIssueIsConsistent(t *testing.T) {
	d := newDag(4, 4)
	mustAttr(t, d, "attr-a", "value-a")
	mustAttr(t, d, "attr-b", "value-b")
	mustPred(t, d, "pred-p")
	mustPred(t, d, "pred-q")
	mustRule(t, d, "pred-p", "attr-a")
	mustRule(t, d, "pred-q", "pred-p", "attr-b")
	generation := d.GraphGeneration()
	const workers = 16
	var wg sync.WaitGroup
	proofs := make(chan impl.PredicateProof, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			proof, err := d.Issue([]string{"pred-p", "pred-q"})
			if err != nil {
				errs <- err
				return
			}
			proofs <- proof
		}()
	}
	wg.Wait()
	close(errs)
	close(proofs)
	for err := range errs {
		t.Fatalf("concurrent issue error = %v, want nil", err)
	}
	var want []string
	count := 0
	for proof := range proofs {
		count++
		if want == nil {
			want = proof.Coverage
		}
		if !reflect.DeepEqual(proof.Coverage, want) {
			t.Fatalf("coverage diverged: %v vs %v", proof.Coverage, want)
		}
	}
	if count != workers {
		t.Fatalf("issued proofs = %d, want %d", count, workers)
	}
	if stats := d.Stats(); stats.Proofs != workers {
		t.Fatalf("proof count = %d, want %d", stats.Proofs, workers)
	}
	if gen := d.GraphGeneration(); gen != generation {
		t.Fatalf("generation changed to %d, want %d", gen, generation)
	}
}
