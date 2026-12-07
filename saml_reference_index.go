package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while indexing one assertion document and while resolving
// the signature reference that covers it.
var (
	ErrInvalidRequest        = errors.New("invalid request")
	ErrDocumentOpen          = errors.New("document already open")
	ErrDocumentSealed        = errors.New("document already sealed")
	ErrNoDocument            = errors.New("no open document")
	ErrDuplicateID           = errors.New("duplicate element identifier")
	ErrElementLimit          = errors.New("element limit reached")
	ErrUnknownReference      = errors.New("unknown reference")
	ErrInvalidReference      = errors.New("invalid reference")
	ErrReferenceNotSigned    = errors.New("reference target is not signed")
	ErrReferenceNotAssertion = errors.New("reference target is not an assertion")
	ErrAssertionMismatch     = errors.New("signed element is another assertion")
	ErrDigestMismatch        = errors.New("element digest mismatch")
	ErrAlreadyConsumed       = errors.New("assertion already consumed")
	ErrBadSnapshot           = errors.New("malformed reference index snapshot")
)

// SamlReferenceConfig bounds how many elements one document may carry. A
// non-positive value means no bound.
type SamlReferenceConfig struct {
	MaxElements int
}

// Element is one element of an assertion document as produced by the parser.
// Role is one of "response", "assertion" or "extension". Digest is the
// digest recorded for the element content at its path.
type Element struct {
	ID     string
	Path   string
	Role   string
	Signed bool
	Digest string
}

// Consumption is one accepted assertion together with the indexed path the
// digest was re-read from.
type Consumption struct {
	AssertionID string
	ElementID   string
	Path        string
	Digest      string
	Seq         int
}

// RefStats reports index occupancy and cumulative decisions. Documents counts
// documents that were sealed successfully.
type RefStats struct {
	Documents  int
	Elements   int
	Duplicates int
	Resolved   int
	Consumed   int
	Rejected   int
}

// SamlReferenceIndex owns the element index of one assertion document and the
// consumption records produced from it.
type SamlReferenceIndex struct {
	cfg SamlReferenceConfig
	mu  sync.Mutex
}

// NewSamlReferenceIndex builds an empty index with the given bound.
func NewSamlReferenceIndex(cfg SamlReferenceConfig) *SamlReferenceIndex {
	return &SamlReferenceIndex{cfg: cfg}
}

// Config returns the bound the index was built with.
func (x *SamlReferenceIndex) Config() SamlReferenceConfig {
	return x.cfg
}

// StartDocument accepts a new document identifier and drops any previous
// unsealed or sealed content.
func (x *SamlReferenceIndex) StartDocument(docID string) error {
	return errNotImplemented
}

// AddElement appends one parsed element to the open document.
func (x *SamlReferenceIndex) AddElement(elem Element) error {
	return errNotImplemented
}

// SealDocument builds the identifier index and reports the document totals.
func (x *SamlReferenceIndex) SealDocument() (RefStats, error) {
	return RefStats{}, errNotImplemented
}

// ElementByID returns the uniquely indexed element for id.
func (x *SamlReferenceIndex) ElementByID(id string) (Element, bool) {
	return Element{}, false
}

// ResolveReference turns a signature reference into the element it covers.
func (x *SamlReferenceIndex) ResolveReference(ref string) (Element, error) {
	return Element{}, errNotImplemented
}

// ValidateConsumable checks that ref covers the assertion itself and that the
// supplied digest matches the indexed element.
func (x *SamlReferenceIndex) ValidateConsumable(assertionID, ref, digest string) (Element, error) {
	return Element{}, errNotImplemented
}

// Consume validates and then records the assertion once.
func (x *SamlReferenceIndex) Consume(assertionID, ref, digest string) (Consumption, error) {
	return Consumption{}, errNotImplemented
}

// IsConsumed reports whether the assertion already has a consumption record.
func (x *SamlReferenceIndex) IsConsumed(assertionID string) bool {
	return false
}

// Stats reports document, element, duplicate and decision counters.
func (x *SamlReferenceIndex) Stats() RefStats {
	return RefStats{}
}

// Snapshot exports the document, the identifier index, consumption records and
// counters.
func (x *SamlReferenceIndex) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole index state from a snapshot.
func (x *SamlReferenceIndex) Restore(data []byte) error {
	return errNotImplemented
}
