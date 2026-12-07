package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-safety-auth-01"
)

func newIndex(maxElements int) *impl.SamlReferenceIndex {
	return impl.NewSamlReferenceIndex(impl.SamlReferenceConfig{MaxElements: maxElements})
}

func startDocument(t *testing.T, x *impl.SamlReferenceIndex, docID string) {
	t.Helper()
	if err := x.StartDocument(docID); err != nil {
		t.Fatalf("StartDocument(%q) failed: %v", docID, err)
	}
}

func addElement(t *testing.T, x *impl.SamlReferenceIndex, elem impl.Element) {
	t.Helper()
	if err := x.AddElement(elem); err != nil {
		t.Fatalf("AddElement(%+v) failed: %v", elem, err)
	}
}

func sealDocument(t *testing.T, x *impl.SamlReferenceIndex) impl.RefStats {
	t.Helper()
	stats, err := x.SealDocument()
	if err != nil {
		t.Fatalf("SealDocument failed: %v", err)
	}
	return stats
}

func signedAssertion(id, path, digest string) impl.Element {
	return impl.Element{ID: id, Path: path, Role: "assertion", Signed: true, Digest: digest}
}

func TestStartDocumentLifecycle(t *testing.T) {
	x := newIndex(0)
	if err := x.StartDocument(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank document error = %v, want ErrInvalidRequest", err)
	}
	startDocument(t, x, "doc-1")
	if err := x.StartDocument("doc-2"); !errors.Is(err, impl.ErrDocumentOpen) {
		t.Fatalf("second start error = %v, want ErrDocumentOpen", err)
	}
	addElement(t, x, signedAssertion("a-1", "assertion[0]", "d-1"))
	sealDocument(t, x)
	startDocument(t, x, "doc-2")
	stats := x.Stats()
	if stats.Elements != 0 || stats.Documents != 1 {
		t.Fatalf("stats after new document = %+v, want no element and one sealed document", stats)
	}
}

func TestDocumentLifecycleGuards(t *testing.T) {
	x := newIndex(0)
	elem := signedAssertion("a-1", "assertion[0]", "d-1")
	if err := x.AddElement(elem); !errors.Is(err, impl.ErrNoDocument) {
		t.Fatalf("add before start error = %v, want ErrNoDocument", err)
	}
	if _, err := x.Consume("a-1", "#a-1", "d-1"); !errors.Is(err, impl.ErrNoDocument) {
		t.Fatalf("consume before start error = %v, want ErrNoDocument", err)
	}
	startDocument(t, x, "doc-1")
	addElement(t, x, elem)
	sealDocument(t, x)
	if err := x.AddElement(signedAssertion("a-2", "assertion[1]", "d-2")); !errors.Is(err, impl.ErrDocumentSealed) {
		t.Fatalf("add after seal error = %v, want ErrDocumentSealed", err)
	}
}

func TestAddElementValidatesElement(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	bad := []impl.Element{
		{ID: "", Path: "assertion[0]", Role: "assertion", Signed: true, Digest: "d-1"},
		{ID: "a-1", Path: "", Role: "assertion", Signed: true, Digest: "d-1"},
		{ID: "a-2", Path: "signature[0]", Role: "signature", Signed: true, Digest: "d-2"},
	}
	for _, elem := range bad {
		if err := x.AddElement(elem); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("AddElement(%+v) error = %v, want ErrInvalidRequest", elem, err)
		}
	}
	if stats := x.Stats(); stats.Elements != 0 {
		t.Fatalf("elements after rejected adds = %d, want 0", stats.Elements)
	}
}

func TestElementLimitBoundsDocument(t *testing.T) {
	x := newIndex(2)
	startDocument(t, x, "doc-1")
	addElement(t, x, signedAssertion("a-1", "assertion[0]", "d-1"))
	addElement(t, x, signedAssertion("a-2", "assertion[1]", "d-2"))
	if err := x.AddElement(signedAssertion("a-3", "assertion[2]", "d-3")); !errors.Is(err, impl.ErrElementLimit) {
		t.Fatalf("third element error = %v, want ErrElementLimit", err)
	}
	if stats := x.Stats(); stats.Elements != 2 {
		t.Fatalf("elements = %d, want 2", stats.Elements)
	}
}

func TestSealDocumentReportsIndex(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, impl.Element{ID: "resp-1", Path: "response", Role: "response", Signed: false})
	addElement(t, x, signedAssertion("a-1", "response/assertion[0]", "d-1"))
	addElement(t, x, impl.Element{ID: "ext-1", Path: "response/extension[0]", Role: "extension", Signed: false})
	stats := sealDocument(t, x)
	if stats.Documents != 1 || stats.Elements != 3 || stats.Duplicates != 0 {
		t.Fatalf("seal stats = %+v, want one document with three elements", stats)
	}
	for _, want := range []string{"resp-1", "a-1", "ext-1"} {
		elem, ok := x.ElementByID(want)
		if !ok || elem.ID != want {
			t.Fatalf("ElementByID(%q) = %+v/%v, want the indexed element", want, elem, ok)
		}
	}
	if _, ok := x.ElementByID("missing"); ok {
		t.Fatal("ElementByID returned an element for an unknown identifier")
	}
}

func TestSealDocumentRejectsEmptyDocument(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	if _, err := x.SealDocument(); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty seal error = %v, want ErrInvalidRequest", err)
	}
	startDocument(t, x, "doc-2")
	addElement(t, x, signedAssertion("a-1", "assertion[0]", "d-1"))
	sealDocument(t, x)
}

func TestResolveReferenceAcceptsFragmentAndBareID(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, impl.Element{ID: "resp-1", Path: "response", Role: "response", Signed: false})
	addElement(t, x, signedAssertion("a-1", "response/assertion[0]", "d-1"))
	sealDocument(t, x)

	fragment, err := x.ResolveReference("#a-1")
	if err != nil {
		t.Fatalf("ResolveReference(#a-1) failed: %v", err)
	}
	bare, err := x.ResolveReference("a-1")
	if err != nil {
		t.Fatalf("ResolveReference(a-1) failed: %v", err)
	}
	if fragment.ID != "a-1" || bare.ID != "a-1" || fragment.Path != bare.Path {
		t.Fatalf("resolved elements = %+v and %+v, want the same assertion", fragment, bare)
	}
	if _, err := x.ResolveReference("#missing"); !errors.Is(err, impl.ErrUnknownReference) {
		t.Fatalf("unknown reference error = %v, want ErrUnknownReference", err)
	}
	if stats := x.Stats(); stats.Resolved != 2 || stats.Rejected != 1 {
		t.Fatalf("stats after resolutions = %+v, want two resolutions and one rejection", stats)
	}
}

func TestValidateConsumableAcceptsSignedAssertion(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, impl.Element{ID: "resp-1", Path: "response", Role: "response", Signed: false})
	addElement(t, x, signedAssertion("a-1", "response/assertion[0]", "d-1"))
	sealDocument(t, x)

	elem, err := x.ValidateConsumable("a-1", "#a-1", "d-1")
	if err != nil {
		t.Fatalf("ValidateConsumable failed: %v", err)
	}
	if elem.Role != "assertion" || elem.Path != "response/assertion[0]" {
		t.Fatalf("validated element = %+v, want the signed assertion at its indexed path", elem)
	}
	if x.IsConsumed("a-1") {
		t.Fatal("validation alone created a consumption record")
	}
	cons, err := x.Consume("a-1", "#a-1", "d-1")
	if err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if cons.AssertionID != "a-1" || cons.Path != "response/assertion[0]" || cons.Seq != 1 {
		t.Fatalf("consumption = %+v, want assertion a-1 at seq 1", cons)
	}
	if !x.IsConsumed("a-1") {
		t.Fatal("accepted consumption was not recorded")
	}
}

func TestValidateConsumableRejectsUnsignedElement(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, impl.Element{ID: "a-2", Path: "response/assertion[1]", Role: "assertion", Signed: false, Digest: "d-2"})
	sealDocument(t, x)

	if _, err := x.ValidateConsumable("a-2", "#a-2", "d-2"); !errors.Is(err, impl.ErrReferenceNotSigned) {
		t.Fatalf("unsigned reference error = %v, want ErrReferenceNotSigned", err)
	}
	if x.IsConsumed("a-2") {
		t.Fatal("rejected validation created a consumption record")
	}
}

func TestValidateConsumableRejectsOtherAssertion(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, signedAssertion("a-1", "response/assertion[0]", "d-1"))
	addElement(t, x, signedAssertion("a-2", "response/assertion[1]", "d-2"))
	sealDocument(t, x)

	if _, err := x.ValidateConsumable("a-2", "#a-1", "d-1"); !errors.Is(err, impl.ErrAssertionMismatch) {
		t.Fatalf("mismatched assertion error = %v, want ErrAssertionMismatch", err)
	}
	if x.IsConsumed("a-2") {
		t.Fatal("mismatched validation created a consumption record")
	}
}

func TestConsumeRejectsDigestMismatch(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, signedAssertion("a-1", "response/assertion[0]", "d-1"))
	sealDocument(t, x)

	if _, err := x.ValidateConsumable("a-1", "#a-1", "d-x"); !errors.Is(err, impl.ErrDigestMismatch) {
		t.Fatalf("wrong digest error = %v, want ErrDigestMismatch", err)
	}
	if _, err := x.Consume("a-1", "#a-1", ""); !errors.Is(err, impl.ErrDigestMismatch) {
		t.Fatalf("empty digest error = %v, want ErrDigestMismatch", err)
	}
	if x.IsConsumed("a-1") {
		t.Fatal("digest mismatch created a consumption record")
	}
	if stats := x.Stats(); stats.Consumed != 0 || stats.Rejected < 2 {
		t.Fatalf("stats after digest mismatches = %+v, want no consumption", stats)
	}
}

func TestConsumeRecordsOnce(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, signedAssertion("a-1", "response/assertion[0]", "d-1"))
	sealDocument(t, x)

	if _, err := x.Consume("a-1", "#a-1", "d-1"); err != nil {
		t.Fatalf("first consumption failed: %v", err)
	}
	if _, err := x.Consume("a-1", "#a-1", "d-1"); !errors.Is(err, impl.ErrAlreadyConsumed) {
		t.Fatalf("second consumption error = %v, want ErrAlreadyConsumed", err)
	}
	stats := x.Stats()
	if stats.Consumed != 1 {
		t.Fatalf("consumed = %d, want 1", stats.Consumed)
	}
}

func TestStatsCountsResolutions(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, impl.Element{ID: "resp-1", Path: "response", Role: "response", Signed: false})
	addElement(t, x, signedAssertion("a-1", "response/assertion[0]", "d-1"))
	sealDocument(t, x)

	for i := 0; i < 2; i++ {
		if _, err := x.ResolveReference("#a-1"); err != nil {
			t.Fatalf("resolution %d failed: %v", i, err)
		}
	}
	if _, err := x.ResolveReference("#missing"); !errors.Is(err, impl.ErrUnknownReference) {
		t.Fatalf("unknown reference error = %v, want ErrUnknownReference", err)
	}
	if _, err := x.Consume("a-1", "#a-1", "d-1"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	stats := x.Stats()
	if stats.Documents != 1 || stats.Elements != 2 || stats.Resolved != 2 || stats.Consumed != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one document, two elements, two resolutions and one consumption", stats)
	}
}

func TestSnapshotRestorePreservesIndex(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, impl.Element{ID: "resp-1", Path: "response", Role: "response", Signed: false})
	addElement(t, x, signedAssertion("a-1", "response/assertion[0]", "d-1"))
	sealDocument(t, x)
	if _, err := x.Consume("a-1", "#a-1", "d-1"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	data, err := x.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newIndex(0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != x.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), x.Config())
	}
	elem, ok := restored.ElementByID("a-1")
	if !ok || elem.Digest != "d-1" || elem.Path != "response/assertion[0]" {
		t.Fatalf("restored element = %+v/%v, want a-1 at its indexed path", elem, ok)
	}
	if !restored.IsConsumed("a-1") {
		t.Fatal("restored index lost the consumption record")
	}
	if restored.Stats() != x.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), x.Stats())
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	x := newIndex(0)
	startDocument(t, x, "doc-1")
	addElement(t, x, signedAssertion("a-1", "response/assertion[0]", "d-1"))
	sealDocument(t, x)
	if _, err := x.Consume("a-1", "#a-1", "d-1"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if err := x.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := x.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if !x.IsConsumed("a-1") {
		t.Fatal("malformed restore dropped the consumption record")
	}
	elem, ok := x.ElementByID("a-1")
	if !ok || elem.Digest != "d-1" {
		t.Fatalf("element after malformed restore = %+v/%v, want a-1", elem, ok)
	}
}
