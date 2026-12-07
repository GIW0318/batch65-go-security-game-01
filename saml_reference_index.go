package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"unicode"
)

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

type documentState uint8

const (
	stateNone documentState = iota
	stateOpen
	stateSealed
)

const (
	stateNameNone   = "none"
	stateNameOpen   = "open"
	stateNameSealed = "sealed"
)

const snapshotVersion = 1

// SamlReferenceIndex owns the element index of one assertion document and the
// consumption records produced from it.
type SamlReferenceIndex struct {
	cfg SamlReferenceConfig
	mu  sync.RWMutex

	state    documentState
	docID    string
	elements []Element
	byID     map[string]Element
	byPath   map[string][]Element

	consumptions []Consumption
	consumedByID map[string]struct{}
	nextSeq      int

	duplicates int
	documents  int
	resolved   int
	consumed   int
	rejected   int
}

type indexSnapshot struct {
	Version      int                 `json:"version"`
	Config       SamlReferenceConfig `json:"config"`
	State        string              `json:"state"`
	DocID        string              `json:"doc_id"`
	Elements     []Element           `json:"elements"`
	Duplicates   int                 `json:"duplicates"`
	Consumptions []Consumption       `json:"consumptions"`
	Documents    int                 `json:"documents"`
	Resolved     int                 `json:"resolved"`
	Consumed     int                 `json:"consumed"`
	Rejected     int                 `json:"rejected"`
}

type restoredState struct {
	cfg          SamlReferenceConfig
	state        documentState
	docID        string
	elements     []Element
	byID         map[string]Element
	byPath       map[string][]Element
	consumptions []Consumption
	consumedByID map[string]struct{}
	nextSeq      int
	duplicates   int
	documents    int
	resolved     int
	consumed     int
	rejected     int
}

// NewSamlReferenceIndex builds an empty index with the given bound.
func NewSamlReferenceIndex(cfg SamlReferenceConfig) *SamlReferenceIndex {
	return &SamlReferenceIndex{
		cfg:          cfg,
		consumedByID: make(map[string]struct{}),
		nextSeq:      1,
	}
}

// Config returns the bound the index was built with.
func (x *SamlReferenceIndex) Config() SamlReferenceConfig {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.cfg
}

// StartDocument accepts a new document identifier and drops any previous
// unsealed or sealed content.
func (x *SamlReferenceIndex) StartDocument(docID string) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	if strings.TrimSpace(docID) == "" {
		return x.rejectLocked(ErrInvalidRequest)
	}
	if x.state == stateOpen {
		return x.rejectLocked(ErrDocumentOpen)
	}

	x.state = stateOpen
	x.docID = docID
	x.elements = nil
	x.byID = nil
	x.byPath = nil
	x.consumptions = nil
	x.consumedByID = make(map[string]struct{})
	x.nextSeq = 1
	x.duplicates = 0
	return nil
}

// AddElement appends one parsed element to the open document.
func (x *SamlReferenceIndex) AddElement(elem Element) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	switch x.state {
	case stateNone:
		return x.rejectLocked(ErrNoDocument)
	case stateSealed:
		return x.rejectLocked(ErrDocumentSealed)
	}

	if !validElement(elem) {
		return x.rejectLocked(ErrInvalidRequest)
	}
	if x.cfg.MaxElements > 0 && len(x.elements) >= x.cfg.MaxElements {
		return x.rejectLocked(ErrElementLimit)
	}

	x.elements = append(x.elements, elem)
	return nil
}

// SealDocument builds the identifier index and reports the document totals.
func (x *SamlReferenceIndex) SealDocument() (RefStats, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	switch x.state {
	case stateNone:
		return x.statsLocked(), x.rejectLocked(ErrNoDocument)
	case stateSealed:
		return x.statsLocked(), x.rejectLocked(ErrDocumentSealed)
	}

	if len(x.elements) == 0 {
		x.discardLocked()
		x.duplicates = 0
		return x.statsLocked(), x.rejectLocked(ErrInvalidRequest)
	}

	counts := make(map[string]int, len(x.elements))
	for _, elem := range x.elements {
		counts[elem.ID]++
	}

	duplicateCount := 0
	for _, count := range counts {
		if count > 1 {
			duplicateCount++
		}
	}
	if duplicateCount > 0 {
		x.discardLocked()
		x.duplicates = duplicateCount
		return x.statsLocked(), x.rejectLocked(ErrDuplicateID)
	}

	byID := make(map[string]Element, len(x.elements))
	byPath := make(map[string][]Element, len(x.elements))
	for _, elem := range x.elements {
		byID[elem.ID] = elem
		byPath[elem.Path] = append(byPath[elem.Path], elem)
	}

	x.byID = byID
	x.byPath = byPath
	x.state = stateSealed
	x.duplicates = 0
	x.documents++
	return x.statsLocked(), nil
}

// ElementByID returns the uniquely indexed element for id.
func (x *SamlReferenceIndex) ElementByID(id string) (Element, bool) {
	x.mu.RLock()
	defer x.mu.RUnlock()

	if x.state != stateSealed {
		return Element{}, false
	}
	elem, ok := x.byID[id]
	return elem, ok
}

// ResolveReference turns a signature reference into the element it covers.
func (x *SamlReferenceIndex) ResolveReference(ref string) (Element, error) {
	id, ok := parseReference(ref)

	x.mu.Lock()
	defer x.mu.Unlock()

	if !ok {
		return Element{}, x.rejectLocked(ErrInvalidReference)
	}
	if err := x.indexedDocumentErrorLocked(); err != nil {
		return Element{}, x.rejectLocked(err)
	}

	elem, ok := x.byID[id]
	if !ok {
		return Element{}, x.rejectLocked(ErrUnknownReference)
	}
	if !elem.Signed {
		return Element{}, x.rejectLocked(ErrReferenceNotSigned)
	}

	x.resolved++
	return elem, nil
}

// ValidateConsumable checks that ref covers the assertion itself and that the
// supplied digest matches the indexed element.
func (x *SamlReferenceIndex) ValidateConsumable(assertionID, ref, digest string) (Element, error) {
	id, ok := parseReference(ref)

	x.mu.Lock()
	defer x.mu.Unlock()

	if !ok {
		return Element{}, x.rejectLocked(ErrInvalidReference)
	}
	if strings.TrimSpace(assertionID) == "" {
		return Element{}, x.rejectLocked(ErrInvalidRequest)
	}
	if err := x.indexedDocumentErrorLocked(); err != nil {
		return Element{}, x.rejectLocked(err)
	}
	if _, consumed := x.consumedByID[assertionID]; consumed {
		return Element{}, x.rejectLocked(ErrAlreadyConsumed)
	}

	elem, err := x.validateLocked(assertionID, id, digest)
	if err != nil {
		return Element{}, x.rejectLocked(err)
	}
	return elem, nil
}

// Consume validates and then records the assertion once.
func (x *SamlReferenceIndex) Consume(assertionID, ref, digest string) (Consumption, error) {
	id, ok := parseReference(ref)

	x.mu.Lock()
	defer x.mu.Unlock()

	if !ok {
		return Consumption{}, x.rejectLocked(ErrInvalidReference)
	}
	if strings.TrimSpace(assertionID) == "" {
		return Consumption{}, x.rejectLocked(ErrInvalidRequest)
	}
	if err := x.indexedDocumentErrorLocked(); err != nil {
		return Consumption{}, x.rejectLocked(err)
	}
	if _, consumed := x.consumedByID[assertionID]; consumed {
		return Consumption{}, x.rejectLocked(ErrAlreadyConsumed)
	}

	elem, err := x.validateLocked(assertionID, id, digest)
	if err != nil {
		return Consumption{}, x.rejectLocked(err)
	}

	record := Consumption{
		AssertionID: assertionID,
		ElementID:   elem.ID,
		Path:        elem.Path,
		Digest:      elem.Digest,
		Seq:         x.nextSeq,
	}
	x.consumptions = append(x.consumptions, record)
	x.consumedByID[assertionID] = struct{}{}
	x.nextSeq++
	x.consumed++
	return record, nil
}

// IsConsumed reports whether the assertion already has a consumption record.
func (x *SamlReferenceIndex) IsConsumed(assertionID string) bool {
	x.mu.RLock()
	defer x.mu.RUnlock()

	_, ok := x.consumedByID[assertionID]
	return ok
}

// Stats reports document, element, duplicate and decision counters.
func (x *SamlReferenceIndex) Stats() RefStats {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.statsLocked()
}

// Snapshot exports the document, the identifier index, consumption records and
// counters.
func (x *SamlReferenceIndex) Snapshot() ([]byte, error) {
	x.mu.RLock()
	defer x.mu.RUnlock()

	snapshot := indexSnapshot{
		Version:      snapshotVersion,
		Config:       x.cfg,
		State:        x.stateNameLocked(),
		DocID:        x.docID,
		Elements:     append([]Element(nil), x.elements...),
		Duplicates:   x.duplicates,
		Consumptions: append([]Consumption(nil), x.consumptions...),
		Documents:    x.documents,
		Resolved:     x.resolved,
		Consumed:     x.consumed,
		Rejected:     x.rejected,
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole index state from a snapshot.
func (x *SamlReferenceIndex) Restore(data []byte) error {
	restored, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	x.mu.Lock()
	defer x.mu.Unlock()

	x.cfg = restored.cfg
	x.state = restored.state
	x.docID = restored.docID
	x.elements = restored.elements
	x.byID = restored.byID
	x.byPath = restored.byPath
	x.consumptions = restored.consumptions
	x.consumedByID = restored.consumedByID
	x.nextSeq = restored.nextSeq
	x.duplicates = restored.duplicates
	x.documents = restored.documents
	x.resolved = restored.resolved
	x.consumed = restored.consumed
	x.rejected = restored.rejected
	return nil
}

func (x *SamlReferenceIndex) rejectLocked(err error) error {
	x.rejected++
	return err
}

func (x *SamlReferenceIndex) statsLocked() RefStats {
	return RefStats{
		Documents:  x.documents,
		Elements:   len(x.elements),
		Duplicates: x.duplicates,
		Resolved:   x.resolved,
		Consumed:   x.consumed,
		Rejected:   x.rejected,
	}
}

func (x *SamlReferenceIndex) stateNameLocked() string {
	switch x.state {
	case stateOpen:
		return stateNameOpen
	case stateSealed:
		return stateNameSealed
	default:
		return stateNameNone
	}
}

func (x *SamlReferenceIndex) indexedDocumentErrorLocked() error {
	switch x.state {
	case stateNone:
		return ErrNoDocument
	case stateOpen:
		return ErrDocumentOpen
	default:
		return nil
	}
}

func (x *SamlReferenceIndex) discardLocked() {
	x.state = stateNone
	x.docID = ""
	x.elements = nil
	x.byID = nil
	x.byPath = nil
	x.consumptions = nil
	x.consumedByID = make(map[string]struct{})
	x.nextSeq = 1
}

func (x *SamlReferenceIndex) validateLocked(assertionID, id, digest string) (Element, error) {
	elem, ok := x.byID[id]
	if !ok {
		return Element{}, ErrUnknownReference
	}
	if !elem.Signed {
		return Element{}, ErrReferenceNotSigned
	}
	if elem.Role != "assertion" {
		return Element{}, ErrReferenceNotAssertion
	}
	if elem.ID != assertionID {
		return Element{}, ErrAssertionMismatch
	}
	if digest == "" {
		return Element{}, ErrDigestMismatch
	}

	indexed, ok := x.elementAtPathLocked(elem.Path, elem.ID)
	if !ok || indexed.Digest != digest {
		return Element{}, ErrDigestMismatch
	}
	return indexed, nil
}

func (x *SamlReferenceIndex) elementAtPathLocked(path, id string) (Element, bool) {
	for _, elem := range x.byPath[path] {
		if elem.ID == id {
			return elem, true
		}
	}
	return Element{}, false
}

func validElement(elem Element) bool {
	if strings.TrimSpace(elem.ID) == "" || strings.TrimSpace(elem.Path) == "" {
		return false
	}
	switch elem.Role {
	case "response", "assertion", "extension":
		return true
	default:
		return false
	}
}

func parseReference(ref string) (string, bool) {
	if ref == "" || strings.TrimSpace(ref) != ref || strings.TrimSpace(ref) == "" {
		return "", false
	}

	id := ref
	if strings.HasPrefix(id, "#") {
		id = id[1:]
	}
	if id == "" || strings.HasPrefix(id, "#") ||
		strings.HasPrefix(id, ".") || strings.HasPrefix(id, "/") ||
		strings.HasPrefix(id, "\\") {
		return "", false
	}
	for _, r := range id {
		if unicode.IsSpace(r) || r == '#' || r == '/' || r == '\\' || r == '?' {
			return "", false
		}
	}
	return id, true
}

func decodeSnapshot(data []byte) (restoredState, error) {
	if len(data) == 0 {
		return restoredState{}, ErrBadSnapshot
	}

	var snapshot indexSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&snapshot); err != nil {
		return restoredState{}, ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return restoredState{}, ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion {
		return restoredState{}, ErrBadSnapshot
	}
	if snapshot.Documents < 0 || snapshot.Duplicates < 0 ||
		snapshot.Resolved < 0 || snapshot.Consumed < 0 ||
		snapshot.Rejected < 0 {
		return restoredState{}, ErrBadSnapshot
	}
	if snapshot.Config.MaxElements > 0 && len(snapshot.Elements) > snapshot.Config.MaxElements {
		return restoredState{}, ErrBadSnapshot
	}

	state, ok := parseStateName(snapshot.State)
	if !ok {
		return restoredState{}, ErrBadSnapshot
	}
	if state == stateNone {
		if snapshot.DocID != "" || len(snapshot.Elements) != 0 || len(snapshot.Consumptions) != 0 {
			return restoredState{}, ErrBadSnapshot
		}
	} else if strings.TrimSpace(snapshot.DocID) == "" {
		return restoredState{}, ErrBadSnapshot
	}
	if state != stateSealed && len(snapshot.Consumptions) != 0 {
		return restoredState{}, ErrBadSnapshot
	}
	if state == stateSealed && len(snapshot.Elements) == 0 {
		return restoredState{}, ErrBadSnapshot
	}

	byID := make(map[string]Element, len(snapshot.Elements))
	byPath := make(map[string][]Element, len(snapshot.Elements))
	for _, elem := range snapshot.Elements {
		if !validElement(elem) {
			return restoredState{}, ErrBadSnapshot
		}
		if state == stateSealed {
			if _, exists := byID[elem.ID]; exists {
				return restoredState{}, ErrBadSnapshot
			}
		}
		byID[elem.ID] = elem
		byPath[elem.Path] = append(byPath[elem.Path], elem)
	}

	consumedByID := make(map[string]struct{}, len(snapshot.Consumptions))
	consumptions := make([]Consumption, len(snapshot.Consumptions))
	copy(consumptions, snapshot.Consumptions)
	for i, record := range consumptions {
		if record.Seq != i+1 ||
			strings.TrimSpace(record.AssertionID) == "" ||
			record.ElementID != record.AssertionID ||
			record.Path == "" || record.Digest == "" {
			return restoredState{}, ErrBadSnapshot
		}
		elem, exists := byID[record.AssertionID]
		if !exists || elem.Role != "assertion" || !elem.Signed ||
			elem.Path != record.Path || elem.Digest != record.Digest {
			return restoredState{}, ErrBadSnapshot
		}
		if _, duplicate := consumedByID[record.AssertionID]; duplicate {
			return restoredState{}, ErrBadSnapshot
		}
		consumedByID[record.AssertionID] = struct{}{}
	}
	if snapshot.Consumed < len(consumptions) {
		return restoredState{}, ErrBadSnapshot
	}

	return restoredState{
		cfg:          snapshot.Config,
		state:        state,
		docID:        snapshot.DocID,
		elements:     append([]Element(nil), snapshot.Elements...),
		byID:         byID,
		byPath:       byPath,
		consumptions: consumptions,
		consumedByID: consumedByID,
		nextSeq:      len(consumptions) + 1,
		duplicates:   snapshot.Duplicates,
		documents:    snapshot.Documents,
		resolved:     snapshot.Resolved,
		consumed:     snapshot.Consumed,
		rejected:     snapshot.Rejected,
	}, nil
}

func parseStateName(name string) (documentState, bool) {
	switch name {
	case stateNameNone:
		return stateNone, true
	case stateNameOpen:
		return stateOpen, true
	case stateNameSealed:
		return stateSealed, true
	default:
		return stateNone, false
	}
}
