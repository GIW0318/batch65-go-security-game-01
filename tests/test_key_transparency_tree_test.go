package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-safety-auth-03"
)

func newTree(maxLeaves int) *impl.KeyTransparencyTree {
	return impl.NewKeyTransparencyTree(impl.TransparencyConfig{MaxLeaves: maxLeaves})
}

func sampleBindings() []impl.Binding {
	return []impl.Binding{
		{Identity: "id-0", KeyID: "k-0", PublicKey: "pk-0"},
		{Identity: "id-1", KeyID: "k-1", PublicKey: "pk-1"},
		{Identity: "id-2", KeyID: "k-2", PublicKey: "pk-2"},
	}
}

func appendBindings(t *testing.T, tree *impl.KeyTransparencyTree, bindings []impl.Binding) {
	t.Helper()
	for _, b := range bindings {
		if _, err := tree.AppendBinding(b); err != nil {
			t.Fatalf("AppendBinding(%+v) failed: %v", b, err)
		}
	}
}

func publishRoot(t *testing.T, tree *impl.KeyTransparencyTree) impl.PublishedRoot {
	t.Helper()
	published, err := tree.Publish()
	if err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	return published
}

func TestAppendBindingAssignsIndexes(t *testing.T) {
	tree := newTree(0)
	bindings := sampleBindings()
	for i, b := range bindings {
		index, err := tree.AppendBinding(b)
		if err != nil {
			t.Fatalf("AppendBinding(%+v) failed: %v", b, err)
		}
		if index != i {
			t.Fatalf("leaf index = %d, want %d", index, i)
		}
	}
	if tree.Size() != 3 {
		t.Fatalf("size = %d, want 3", tree.Size())
	}
	got, ok := tree.FindBinding("id-2")
	if !ok || got.KeyID != "k-2" || got.PublicKey != "pk-2" {
		t.Fatalf("FindBinding = %+v/%v, want id-2 with key k-2", got, ok)
	}
	if stats := tree.Stats(); stats.Leaves != 3 {
		t.Fatalf("leaves = %d, want 3", stats.Leaves)
	}
}

func TestAppendBindingValidatesFields(t *testing.T) {
	tree := newTree(0)
	bad := []impl.Binding{
		{Identity: "", KeyID: "k-0", PublicKey: "pk-0"},
		{Identity: "id-1", KeyID: "", PublicKey: "pk-1"},
		{Identity: "id-2", KeyID: "k-2", PublicKey: ""},
	}
	for _, b := range bad {
		if _, err := tree.AppendBinding(b); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("AppendBinding(%+v) error = %v, want ErrInvalidRequest", b, err)
		}
	}
	if tree.Size() != 0 {
		t.Fatalf("size after rejected appends = %d, want 0", tree.Size())
	}
}

func TestAppendBindingRejectsDuplicateIdentity(t *testing.T) {
	tree := newTree(0)
	appendBindings(t, tree, sampleBindings()[:1])
	duplicate := impl.Binding{Identity: "id-0", KeyID: "k-9", PublicKey: "pk-9"}
	if _, err := tree.AppendBinding(duplicate); !errors.Is(err, impl.ErrBindingExists) {
		t.Fatalf("duplicate identity error = %v, want ErrBindingExists", err)
	}
	if tree.Size() != 1 {
		t.Fatalf("size = %d, want 1", tree.Size())
	}
	got, _ := tree.FindBinding("id-0")
	if got.KeyID != "k-0" {
		t.Fatalf("binding after duplicate = %+v, want the original key", got)
	}
}

func TestAppendBindingHonorsLeafLimit(t *testing.T) {
	tree := newTree(2)
	appendBindings(t, tree, sampleBindings()[:2])
	if _, err := tree.AppendBinding(sampleBindings()[2]); !errors.Is(err, impl.ErrLeafLimit) {
		t.Fatalf("third leaf error = %v, want ErrLeafLimit", err)
	}
	if tree.Size() != 2 {
		t.Fatalf("size = %d, want 2", tree.Size())
	}
}

func TestRootAtIsDeterministicAndOrdered(t *testing.T) {
	bindings := sampleBindings()
	first := newTree(0)
	second := newTree(0)
	appendBindings(t, first, bindings)
	appendBindings(t, second, bindings)
	for size := 0; size <= 3; size++ {
		left, err := first.RootAt(size)
		if err != nil {
			t.Fatalf("RootAt(%d) failed: %v", size, err)
		}
		right, err := second.RootAt(size)
		if err != nil {
			t.Fatalf("RootAt(%d) on second tree failed: %v", size, err)
		}
		if left != right {
			t.Fatalf("root at size %d = %q and %q, want identical roots", size, left, right)
		}
	}
	empty, err := first.RootAt(0)
	if err != nil || empty != "" {
		t.Fatalf("empty root = %q/%v, want empty digest", empty, err)
	}
	reversed := newTree(0)
	appendBindings(t, reversed, []impl.Binding{bindings[2], bindings[1], bindings[0]})
	full, _ := first.RootAt(3)
	other, _ := reversed.RootAt(3)
	if full == other {
		t.Fatal("reversing the leaf order did not change the root")
	}
}

func TestRootAtRejectsOutOfRange(t *testing.T) {
	tree := newTree(0)
	appendBindings(t, tree, sampleBindings())
	if _, err := tree.RootAt(-1); !errors.Is(err, impl.ErrBadSize) {
		t.Fatalf("negative size error = %v, want ErrBadSize", err)
	}
	if _, err := tree.RootAt(4); !errors.Is(err, impl.ErrBadSize) {
		t.Fatalf("oversized root error = %v, want ErrBadSize", err)
	}
}

func TestPublishReportsCurrentRoot(t *testing.T) {
	tree := newTree(0)
	appendBindings(t, tree, sampleBindings())
	published := publishRoot(t, tree)
	if published.Size != tree.Size() {
		t.Fatalf("published size = %d, want %d", published.Size, tree.Size())
	}
	root, err := tree.RootAt(3)
	if err != nil {
		t.Fatalf("RootAt failed: %v", err)
	}
	if published.Root != root {
		t.Fatalf("published root = %q, want %q", published.Root, root)
	}
}

func TestInclusionProofVerifies(t *testing.T) {
	tree := newTree(0)
	bindings := sampleBindings()
	appendBindings(t, tree, bindings)
	published := publishRoot(t, tree)
	for i, b := range bindings {
		proof, err := tree.InclusionProof(i)
		if err != nil {
			t.Fatalf("InclusionProof(%d) failed: %v", i, err)
		}
		if proof.Index != i || proof.Size != 3 {
			t.Fatalf("proof = %+v, want index %d at size 3", proof, i)
		}
		if err := tree.VerifyBinding(b, proof, published); err != nil {
			t.Fatalf("VerifyBinding(%d) failed: %v", i, err)
		}
	}
}

func TestInclusionProofRejectsBadIndex(t *testing.T) {
	tree := newTree(0)
	appendBindings(t, tree, sampleBindings())
	if _, err := tree.InclusionProof(-1); !errors.Is(err, impl.ErrOutOfRange) {
		t.Fatalf("negative index error = %v, want ErrOutOfRange", err)
	}
	if _, err := tree.InclusionProof(3); !errors.Is(err, impl.ErrOutOfRange) {
		t.Fatalf("oversized index error = %v, want ErrOutOfRange", err)
	}
}

func TestVerifyBindingRejectsChangedBinding(t *testing.T) {
	tree := newTree(0)
	bindings := sampleBindings()
	appendBindings(t, tree, bindings)
	published := publishRoot(t, tree)
	proof, err := tree.InclusionProof(0)
	if err != nil {
		t.Fatalf("InclusionProof failed: %v", err)
	}
	changed := bindings[0]
	changed.PublicKey = "pk-replaced"
	if err := tree.VerifyBinding(changed, proof, published); !errors.Is(err, impl.ErrBadProof) {
		t.Fatalf("changed binding error = %v, want ErrBadProof", err)
	}
}

func TestVerifyBindingRejectsWrongPublishedRoot(t *testing.T) {
	tree := newTree(0)
	bindings := sampleBindings()
	appendBindings(t, tree, bindings)
	published := publishRoot(t, tree)
	proof, err := tree.InclusionProof(1)
	if err != nil {
		t.Fatalf("InclusionProof failed: %v", err)
	}
	published.Root = "0000"
	if err := tree.VerifyBinding(bindings[1], proof, published); !errors.Is(err, impl.ErrBadProof) {
		t.Fatalf("wrong root error = %v, want ErrBadProof", err)
	}
}

func TestTrustRootBootstrapsAndExtends(t *testing.T) {
	tree := newTree(0)
	bindings := sampleBindings()
	appendBindings(t, tree, bindings[:2])
	first := publishRoot(t, tree)
	if err := tree.TrustRoot(first, impl.ConsistencyProof{}); err != nil {
		t.Fatalf("bootstrap trust failed: %v", err)
	}
	if stats := tree.Stats(); stats.TrustedSize != 2 {
		t.Fatalf("trusted size = %d, want 2", stats.TrustedSize)
	}
	if _, err := tree.AppendBinding(bindings[2]); err != nil {
		t.Fatalf("AppendBinding failed: %v", err)
	}
	second := publishRoot(t, tree)
	proof, err := tree.ConsistencyProof(2, 3)
	if err != nil {
		t.Fatalf("ConsistencyProof failed: %v", err)
	}
	if proof.OldSize != 2 || proof.NewSize != 3 {
		t.Fatalf("consistency proof = %+v, want sizes 2 to 3", proof)
	}
	if err := tree.TrustRoot(second, proof); err != nil {
		t.Fatalf("extending trust failed: %v", err)
	}
	if stats := tree.Stats(); stats.TrustedSize != 3 {
		t.Fatalf("trusted size = %d, want 3", stats.TrustedSize)
	}
	if err := tree.TrustRoot(second, impl.ConsistencyProof{}); err != nil {
		t.Fatalf("repeated confirmation failed: %v", err)
	}
	if stats := tree.Stats(); stats.TrustedSize != 3 {
		t.Fatalf("trusted size after confirmation = %d, want 3", stats.TrustedSize)
	}
}

func TestTrustRootRejectsSizeRollback(t *testing.T) {
	tree := newTree(0)
	appendBindings(t, tree, sampleBindings())
	published := publishRoot(t, tree)
	if err := tree.TrustRoot(published, impl.ConsistencyProof{}); err != nil {
		t.Fatalf("bootstrap trust failed: %v", err)
	}
	rootAtTwo, err := tree.RootAt(2)
	if err != nil {
		t.Fatalf("RootAt failed: %v", err)
	}
	rollback := impl.PublishedRoot{Size: 2, Root: rootAtTwo}
	if err := tree.TrustRoot(rollback, impl.ConsistencyProof{}); !errors.Is(err, impl.ErrSizeRollback) {
		t.Fatalf("rollback error = %v, want ErrSizeRollback", err)
	}
	if !tree.Frozen() {
		t.Fatal("rollback did not freeze the trust state")
	}
	if err := tree.ResetTrust(); err != nil {
		t.Fatalf("ResetTrust failed: %v", err)
	}
	if tree.Frozen() {
		t.Fatal("ResetTrust did not clear the frozen state")
	}
}

func TestSnapshotRestorePreservesTree(t *testing.T) {
	tree := newTree(0)
	bindings := sampleBindings()
	appendBindings(t, tree, bindings)
	published := publishRoot(t, tree)
	if err := tree.TrustRoot(published, impl.ConsistencyProof{}); err != nil {
		t.Fatalf("TrustRoot failed: %v", err)
	}
	data, err := tree.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newTree(0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != tree.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), tree.Config())
	}
	if restored.Size() != 3 {
		t.Fatalf("restored size = %d, want 3", restored.Size())
	}
	root, err := restored.RootAt(3)
	if err != nil || root != published.Root {
		t.Fatalf("restored root = %q/%v, want %q", root, err, published.Root)
	}
	if stats := restored.Stats(); stats.TrustedSize != 3 {
		t.Fatalf("restored trusted size = %d, want 3", stats.TrustedSize)
	}
	proof, err := restored.InclusionProof(1)
	if err != nil {
		t.Fatalf("InclusionProof after restore failed: %v", err)
	}
	if err := restored.VerifyBinding(bindings[1], proof, published); err != nil {
		t.Fatalf("VerifyBinding after restore failed: %v", err)
	}
	got, ok := restored.FindBinding("id-1")
	if !ok || got.KeyID != "k-1" {
		t.Fatalf("restored binding = %+v/%v, want id-1", got, ok)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	tree := newTree(0)
	appendBindings(t, tree, sampleBindings()[:2])
	root, err := tree.RootAt(2)
	if err != nil {
		t.Fatalf("RootAt failed: %v", err)
	}
	if err := tree.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := tree.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if tree.Size() != 2 {
		t.Fatalf("size after malformed restore = %d, want 2", tree.Size())
	}
	after, err := tree.RootAt(2)
	if err != nil || after != root {
		t.Fatalf("root after malformed restore = %q/%v, want %q", after, err, root)
	}
}
