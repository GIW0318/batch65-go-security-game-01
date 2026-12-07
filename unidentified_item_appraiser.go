package task

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/fnv"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering items and benches, appraising items and
// restoring conclusions.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrItemExists        = errors.New("item already registered")
	ErrItemNotFound      = errors.New("item not found")
	ErrBenchExists       = errors.New("bench already registered")
	ErrBenchNotFound     = errors.New("bench not found")
	ErrBenchGradeTooLow  = errors.New("bench grade below item requirement")
	ErrAttemptsExhausted = errors.New("appraisal attempts exhausted")
	ErrNotAppraised      = errors.New("item has no appraisal conclusion")
	ErrDuplicateRequest  = errors.New("request sequence already used")
	ErrBadSnapshot       = errors.New("malformed appraisal snapshot")
)

// AppraisalConfig carries the reveal range and the appraisal budgets.
type AppraisalConfig struct {
	MaxGrade    int
	MaxAttempts int
	FakePercent int
}

// ItemStatus is the appraisal state of one unidentified item.
type ItemStatus string

// Item appraisal states.
const (
	ItemUnappraised ItemStatus = "unappraised"
	ItemAppraised   ItemStatus = "appraised"
)

// Item is one item registered with the appraisal service.
type Item struct {
	ItemID        string
	Category      string
	Appearance    string
	Seed          int64
	GradeRequired int
	Status        ItemStatus
	RevealedGrade int
	Genuine       bool
	Tradable      bool
	AppraiserID   string
	Attempts      int
}

// AppraisalResult is the conclusion bound to one item.
type AppraisalResult struct {
	ItemID        string
	Genuine       bool
	RevealedGrade int
	AppraiserID   string
	Attempts      int
}

// AppraiserStats reports the registered items, conclusions and benches.
type AppraiserStats struct {
	Items     int
	Appraised int
	Genuine   int
	Fake      int
	Benches   int
	Attempts  int
}

const (
	snapshotFormat  = "gsb/batch65-go-game-dev-09/unidentified-item-appraiser"
	snapshotVersion = 1
	rollModulus     = 100
)

// itemRecord is the persisted state of one registered item. The verdict
// fields (status, revealed grade, genuineness and the original appraiser
// binding) are written exactly once, in the same critical section as the
// first attempt count.
type itemRecord struct {
	ItemID        string
	Category      string
	Appearance    string
	Seed          int64
	GradeRequired int

	Status        ItemStatus
	RevealedGrade int
	Genuine       bool
	Tradable      bool
	AppraiserID   string
	Attempts      int
}

// inspect returns the public projection of the record. Before the first
// conclusion every verdict field stays at its zero value.
func (r *itemRecord) inspect() Item {
	item := Item{
		ItemID:        r.ItemID,
		Category:      r.Category,
		Appearance:    r.Appearance,
		Seed:          r.Seed,
		GradeRequired: r.GradeRequired,
		Status:        r.Status,
		RevealedGrade: r.RevealedGrade,
		Genuine:       r.Genuine,
		Tradable:      r.Tradable,
		AppraiserID:   r.AppraiserID,
		Attempts:      r.Attempts,
	}
	if r.Status != ItemAppraised {
		item.Status = ItemUnappraised
		item.RevealedGrade = 0
		item.Genuine = false
		item.Tradable = false
		item.AppraiserID = ""
		item.Attempts = 0
	}
	return item
}

// conclusion projects the sealed verdict together with the item's current
// cumulative attempt count.
func (r *itemRecord) conclusion() AppraisalResult {
	return AppraisalResult{
		ItemID:        r.ItemID,
		Genuine:       r.Genuine,
		RevealedGrade: r.RevealedGrade,
		AppraiserID:   r.AppraiserID,
		Attempts:      r.Attempts,
	}
}

// requestRecord is the idempotency record of one appraisal request sequence.
type requestRecord struct {
	Seq         int64
	AppraiserID string
	ItemID      string
	BenchID     string
	Result      AppraisalResult
}

// snapshotDoc is the JSON envelope carrying the whole service state.
type snapshotDoc struct {
	Format   string            `json:"format"`
	Version  int               `json:"version"`
	Config   AppraisalConfig   `json:"config"`
	Benches  []benchSnapshot   `json:"benches"`
	Items    []itemSnapshot    `json:"items"`
	Requests []requestSnapshot `json:"requests"`
}

type benchSnapshot struct {
	ID    string `json:"id"`
	Grade int    `json:"grade"`
}

type itemSnapshot struct {
	ItemID        string     `json:"item_id"`
	Category      string     `json:"category"`
	Appearance    string     `json:"appearance"`
	Seed          int64      `json:"seed"`
	GradeRequired int        `json:"grade_required"`
	Status        ItemStatus `json:"status"`
	RevealedGrade int        `json:"revealed_grade"`
	Genuine       bool       `json:"genuine"`
	Tradable      bool       `json:"tradable"`
	AppraiserID   string     `json:"appraiser_id"`
	Attempts      int        `json:"attempts"`
}

type requestSnapshot struct {
	Seq         int64           `json:"seq"`
	AppraiserID string          `json:"appraiser_id"`
	ItemID      string          `json:"item_id"`
	BenchID     string          `json:"bench_id"`
	Result      AppraisalResult `json:"result"`
}

// UnidentifiedItemAppraiser owns items, appraisal benches, conclusions and
// the appraiser binding of every conclusion. All state transitions are
// serialized by mu so the conclusion write and the attempt counter can
// never be observed half-committed.
type UnidentifiedItemAppraiser struct {
	cfg      AppraisalConfig
	mu       sync.Mutex
	benches  map[string]int
	items    map[string]*itemRecord
	requests map[int64]requestRecord
}

// NewUnidentifiedItemAppraiser builds an empty appraisal service.
func NewUnidentifiedItemAppraiser(cfg AppraisalConfig) *UnidentifiedItemAppraiser {
	return &UnidentifiedItemAppraiser{
		cfg:      cfg,
		benches:  make(map[string]int),
		items:    make(map[string]*itemRecord),
		requests: make(map[int64]requestRecord),
	}
}

// Config returns the configuration the service was built with.
func (a *UnidentifiedItemAppraiser) Config() AppraisalConfig {
	return a.cfg
}

// AddBench registers one appraisal bench with its grade.
func (a *UnidentifiedItemAppraiser) AddBench(benchID string, grade int) error {
	if isBlank(benchID) {
		return ErrInvalidRequest
	}
	if grade < 1 || grade > a.cfg.MaxGrade {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.benches[benchID]; exists {
		return ErrBenchExists
	}
	a.benches[benchID] = grade
	return nil
}

// RegisterItem registers one unidentified item with its required grade.
func (a *UnidentifiedItemAppraiser) RegisterItem(itemID, category, appearance string, seed int64, gradeRequired int) error {
	if isBlank(itemID) || isBlank(category) || isBlank(appearance) {
		return ErrInvalidRequest
	}
	if seed < 0 {
		return ErrInvalidRequest
	}
	if gradeRequired < 1 || gradeRequired > a.cfg.MaxGrade {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.items[itemID]; exists {
		return ErrItemExists
	}
	a.items[itemID] = &itemRecord{
		ItemID:        itemID,
		Category:      category,
		Appearance:    appearance,
		Seed:          seed,
		GradeRequired: gradeRequired,
		Status:        ItemUnappraised,
	}
	return nil
}

// Inspect returns one item; before appraisal the conclusion fields stay
// hidden.
func (a *UnidentifiedItemAppraiser) Inspect(itemID string) (Item, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	item, ok := a.items[itemID]
	if !ok {
		return Item{}, false
	}
	return item.inspect(), true
}

// Appraise resolves one appraisal request against a bench.
func (a *UnidentifiedItemAppraiser) Appraise(requestSeq int64, appraiserID, itemID, benchID string) (AppraisalResult, error) {
	if requestSeq <= 0 || isBlank(appraiserID) {
		return AppraisalResult{}, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	// The request sequence is an idempotency key: a repeated sequence with
	// identical parameters replays the stored result; changed parameters
	// are a conflicting request.
	if record, exists := a.requests[requestSeq]; exists {
		if record.AppraiserID == appraiserID && record.ItemID == itemID && record.BenchID == benchID {
			return record.Result, nil
		}
		return AppraisalResult{}, ErrDuplicateRequest
	}

	item, exists := a.items[itemID]
	if !exists {
		return AppraisalResult{}, ErrItemNotFound
	}
	benchGrade, exists := a.benches[benchID]
	if !exists {
		return AppraisalResult{}, ErrBenchNotFound
	}
	if benchGrade < item.GradeRequired {
		// Rejected before any state transition: the item remains
		// unappraised and its attempt counter is not advanced.
		return AppraisalResult{}, ErrBenchGradeTooLow
	}

	if item.Status == ItemAppraised {
		return a.reappraiseLocked(requestSeq, appraiserID, itemID, benchID, item)
	}

	// First appraisal. The verdict, the appraiser binding and the first
	// attempt count are committed together in this critical section.
	revealedGrade, genuine := deriveConclusion(item.Seed, benchGrade, a.cfg)
	item.Status = ItemAppraised
	item.RevealedGrade = revealedGrade
	item.Genuine = genuine
	item.Tradable = genuine
	item.AppraiserID = appraiserID
	item.Attempts = 1

	result := item.conclusion()
	a.requests[requestSeq] = requestRecord{
		Seq:         requestSeq,
		AppraiserID: appraiserID,
		ItemID:      itemID,
		BenchID:     benchID,
		Result:      result,
	}
	return result, nil
}

// reappraiseLocked handles a request against an already sealed conclusion.
// The verdict and the original appraiser binding never change; only a
// different appraiser consumes one additional per-item attempt.
func (a *UnidentifiedItemAppraiser) reappraiseLocked(requestSeq int64, appraiserID, itemID, benchID string, item *itemRecord) (AppraisalResult, error) {
	if item.AppraiserID == appraiserID {
		// The bound appraiser reading the same conclusion again is a
		// no-op and consumes no attempt.
		result := item.conclusion()
		a.requests[requestSeq] = requestRecord{
			Seq:         requestSeq,
			AppraiserID: appraiserID,
			ItemID:      itemID,
			BenchID:     benchID,
			Result:      result,
		}
		return result, nil
	}

	if item.Attempts >= a.cfg.MaxAttempts {
		return AppraisalResult{}, ErrAttemptsExhausted
	}

	item.Attempts++
	result := item.conclusion()
	a.requests[requestSeq] = requestRecord{
		Seq:         requestSeq,
		AppraiserID: appraiserID,
		ItemID:      itemID,
		BenchID:     benchID,
		Result:      result,
	}
	return result, nil
}

// Conclusion returns the conclusion bound to one item.
func (a *UnidentifiedItemAppraiser) Conclusion(itemID string) (AppraisalResult, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	item, ok := a.items[itemID]
	if !ok || item.Status != ItemAppraised {
		return AppraisalResult{}, false
	}
	return item.conclusion(), true
}

// Attempts returns how many appraisal attempts one item has consumed.
func (a *UnidentifiedItemAppraiser) Attempts(itemID string) (int, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	item, ok := a.items[itemID]
	if !ok {
		return 0, false
	}
	return item.Attempts, true
}

// Tradable reports whether one appraised item may be traded.
func (a *UnidentifiedItemAppraiser) Tradable(itemID string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	item, ok := a.items[itemID]
	if !ok {
		return false, ErrItemNotFound
	}
	if item.Status != ItemAppraised {
		return false, ErrNotAppraised
	}
	return item.Tradable, nil
}

// Stats reports items, conclusions, benches and total attempts.
func (a *UnidentifiedItemAppraiser) Stats() AppraiserStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	stats := AppraiserStats{Benches: len(a.benches), Items: len(a.items)}
	for _, item := range a.items {
		stats.Attempts += item.Attempts
		if item.Status == ItemAppraised {
			stats.Appraised++
			if item.Genuine {
				stats.Genuine++
			} else {
				stats.Fake++
			}
		}
	}
	return stats
}

// Snapshot exports items, benches, conclusions, attempts, bindings and the
// request-sequence records.
func (a *UnidentifiedItemAppraiser) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	doc := snapshotDoc{
		Format:  snapshotFormat,
		Version: snapshotVersion,
		Config:  a.cfg,
	}

	for benchID, grade := range a.benches {
		doc.Benches = append(doc.Benches, benchSnapshot{ID: benchID, Grade: grade})
	}
	sort.Slice(doc.Benches, func(i, j int) bool { return doc.Benches[i].ID < doc.Benches[j].ID })

	for _, item := range a.items {
		doc.Items = append(doc.Items, itemSnapshot{
			ItemID:        item.ItemID,
			Category:      item.Category,
			Appearance:    item.Appearance,
			Seed:          item.Seed,
			GradeRequired: item.GradeRequired,
			Status:        item.Status,
			RevealedGrade: item.RevealedGrade,
			Genuine:       item.Genuine,
			Tradable:      item.Tradable,
			AppraiserID:   item.AppraiserID,
			Attempts:      item.Attempts,
		})
	}
	sort.Slice(doc.Items, func(i, j int) bool { return doc.Items[i].ItemID < doc.Items[j].ItemID })

	for _, record := range a.requests {
		doc.Requests = append(doc.Requests, requestSnapshot{
			Seq:         record.Seq,
			AppraiserID: record.AppraiserID,
			ItemID:      record.ItemID,
			BenchID:     record.BenchID,
			Result:      record.Result,
		})
	}
	sort.Slice(doc.Requests, func(i, j int) bool { return doc.Requests[i].Seq < doc.Requests[j].Seq })

	data, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole appraisal state from a snapshot. An empty or
// unrecognizable payload returns ErrBadSnapshot and leaves the current
// content unchanged.
func (a *UnidentifiedItemAppraiser) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var doc snapshotDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrBadSnapshot
	}
	if doc.Format != snapshotFormat || doc.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	benches := make(map[string]int, len(doc.Benches))
	for _, bench := range doc.Benches {
		if isBlank(bench.ID) || bench.Grade < 1 {
			return ErrBadSnapshot
		}
		if _, duplicate := benches[bench.ID]; duplicate {
			return ErrBadSnapshot
		}
		benches[bench.ID] = bench.Grade
	}

	items := make(map[string]*itemRecord, len(doc.Items))
	for _, snapshotItem := range doc.Items {
		if isBlank(snapshotItem.ItemID) || isBlank(snapshotItem.Category) || isBlank(snapshotItem.Appearance) ||
			snapshotItem.Seed < 0 || snapshotItem.GradeRequired < 1 {
			return ErrBadSnapshot
		}
		switch snapshotItem.Status {
		case ItemUnappraised:
			// Normalize so a snapshot can never restore a half-written
			// conclusion.
			snapshotItem.RevealedGrade = 0
			snapshotItem.Genuine = false
			snapshotItem.Tradable = false
			snapshotItem.AppraiserID = ""
			snapshotItem.Attempts = 0
		case ItemAppraised:
			if isBlank(snapshotItem.AppraiserID) || snapshotItem.RevealedGrade < 1 || snapshotItem.Attempts < 1 {
				return ErrBadSnapshot
			}
			// The trade flag is derived from the verdict: a sealed fake
			// can never be restored as tradable.
			snapshotItem.Tradable = snapshotItem.Genuine
		default:
			return ErrBadSnapshot
		}
		if _, duplicate := items[snapshotItem.ItemID]; duplicate {
			return ErrBadSnapshot
		}
		items[snapshotItem.ItemID] = &itemRecord{
			ItemID:        snapshotItem.ItemID,
			Category:      snapshotItem.Category,
			Appearance:    snapshotItem.Appearance,
			Seed:          snapshotItem.Seed,
			GradeRequired: snapshotItem.GradeRequired,
			Status:        snapshotItem.Status,
			RevealedGrade: snapshotItem.RevealedGrade,
			Genuine:       snapshotItem.Genuine,
			Tradable:      snapshotItem.Tradable,
			AppraiserID:   snapshotItem.AppraiserID,
			Attempts:      snapshotItem.Attempts,
		}
	}

	requests := make(map[int64]requestRecord, len(doc.Requests))
	for _, snapshotRequest := range doc.Requests {
		if snapshotRequest.Seq <= 0 ||
			isBlank(snapshotRequest.AppraiserID) || isBlank(snapshotRequest.ItemID) || isBlank(snapshotRequest.BenchID) {
			return ErrBadSnapshot
		}
		if _, duplicate := requests[snapshotRequest.Seq]; duplicate {
			return ErrBadSnapshot
		}
		if _, ok := items[snapshotRequest.ItemID]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := benches[snapshotRequest.BenchID]; !ok {
			return ErrBadSnapshot
		}
		if snapshotRequest.Result.ItemID != snapshotRequest.ItemID {
			return ErrBadSnapshot
		}
		requests[snapshotRequest.Seq] = requestRecord{
			Seq:         snapshotRequest.Seq,
			AppraiserID: snapshotRequest.AppraiserID,
			ItemID:      snapshotRequest.ItemID,
			BenchID:     snapshotRequest.BenchID,
			Result:      snapshotRequest.Result,
		}
	}

	a.mu.Lock()
	a.benches = benches
	a.items = items
	a.requests = requests
	a.mu.Unlock()
	return nil
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

// deriveConclusion settles the revealed attribute grade and authenticity of a
// first appraisal from the item seed and the bench grade. The grade is
// folded into the configured [1, MaxGrade] reveal range; the authenticity
// roll is a stable hash in [0,100) and FakePercent is the fake share.
func deriveConclusion(seed int64, benchGrade int, cfg AppraisalConfig) (int, bool) {
	maxGrade := cfg.MaxGrade
	if maxGrade <= 0 {
		maxGrade = 1
	}

	base := seed + int64(benchGrade) - 1
	revealedGrade := int(((base-1)%int64(maxGrade)+int64(maxGrade))%int64(maxGrade) + 1)

	roll := deterministicRoll(seed, benchGrade)
	switch {
	case cfg.FakePercent <= 0:
		return revealedGrade, true
	case cfg.FakePercent >= rollModulus:
		return revealedGrade, false
	default:
		// roll < FakePercent marks a fake; otherwise the item is genuine.
		return revealedGrade, roll >= cfg.FakePercent
	}
}

// deterministicRoll returns a stable [0,100) value mixing the seed and the
// bench grade through FNV-1a over their fixed-width big-endian encoding.
func deterministicRoll(seed int64, benchGrade int) int {
	var encoded [16]byte
	binary.BigEndian.PutUint64(encoded[0:8], uint64(seed))
	binary.BigEndian.PutUint64(encoded[8:16], uint64(benchGrade))
	hasher := fnv.New64a()
	_, _ = hasher.Write(encoded[:])
	return int(hasher.Sum64() % rollModulus)
}
