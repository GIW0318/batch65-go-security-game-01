package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Errors reported while pinning issuer keys, announcing rotations and
// verifying signatures.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrIssuerUnknown      = errors.New("issuer unknown")
	ErrIssuerBudget       = errors.New("issuer budget exhausted")
	ErrKeyBudget          = errors.New("key budget exhausted")
	ErrKeyNotPinned       = errors.New("key not pinned")
	ErrKeyAlreadyPinned   = errors.New("key already pinned")
	ErrKeyRetired         = errors.New("key retired")
	ErrSignatureNotPinned = errors.New("signing key not pinned")
	ErrSnapshotInvalid    = errors.New("malformed issuer snapshot")
)

// IssuerConfig carries the bounds on issuers and on keys per issuer. A
// non-positive value means no bound.
type IssuerConfig struct {
	MaxIssuers       int
	MaxKeysPerIssuer int
}

// PinRecord is the first use record kept for one issuer.
type PinRecord struct {
	IssuerID     string
	Fingerprints []string
	Retired      []string
	Generation   int
	PinnedStep   int64
}

// RotationRecord is one announced key rotation.
type RotationRecord struct {
	IssuerID         string
	Sequence         int
	NewFingerprints  []string
	SignedWith       string
	OverlapUntilStep int64
	AnnouncedStep    int64
}

// VerifyDecision is the outcome of one signature verification.
type VerifyDecision struct {
	IssuerID      string
	Fingerprint   string
	Allowed       bool
	RetiresAtStep int64
	Generation    int
}

// IssuerStats reports pinning and verification counters.
type IssuerStats struct {
	Issuers       int
	PinnedKeys    int
	RetiredKeys   int
	Rotations     int
	Verifications int
	VerifyRejects int
	CurrentStep   int64
}

const (
	snapshotFormat  = "gsb/batch65-go-safety-auth-10/issuer-key-first-use"
	snapshotVersion = 1
)

// IssuerKeyFirstUse owns the per issuer key sets, rotation records and the
// logical step used for overlap deadlines.
type IssuerKeyFirstUse struct {
	cfg                     IssuerConfig
	mu                      sync.Mutex
	step                    int64
	issuers                 map[string]*issuerState
	successfulVerifications int
	rejectedVerifications   int
}

type issuerState struct {
	id          string
	endpoint    string
	generation  int
	pinnedStep  int64
	retireSteps map[string]int64
	rotations   []RotationRecord
}

type snapshotData struct {
	Format                  string               `json:"format"`
	Version                 int                  `json:"version"`
	Step                    int64                `json:"step"`
	Config                  IssuerConfig         `json:"config"`
	SuccessfulVerifications int                  `json:"successfulVerifications"`
	RejectedVerifications   int                  `json:"rejectedVerifications"`
	Issuers                 []issuerSnapshotData `json:"issuers"`
}

type issuerSnapshotData struct {
	IssuerID    string           `json:"issuerID"`
	Endpoint    string           `json:"endpoint"`
	Generation  int              `json:"generation"`
	PinnedStep  int64            `json:"pinnedStep"`
	RetireSteps map[string]int64 `json:"retireSteps"`
	Rotations   []RotationRecord `json:"rotations"`
}

// NewIssuerKeyFirstUse builds an empty registry with the given bounds.
func NewIssuerKeyFirstUse(cfg IssuerConfig) *IssuerKeyFirstUse {
	return &IssuerKeyFirstUse{
		cfg:     cfg,
		issuers: make(map[string]*issuerState),
	}
}

// Config returns the configuration the registry was built with.
func (r *IssuerKeyFirstUse) Config() IssuerConfig {
	return r.cfg
}

// SetStep moves the logical step forward. A smaller step is rejected.
func (r *IssuerKeyFirstUse) SetStep(step int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if step < r.step {
		return ErrInvalidRequest
	}
	r.step = step
	return nil
}

// CurrentStep returns the current logical step.
func (r *IssuerKeyFirstUse) CurrentStep() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.step
}

// FirstUse pins every presented fingerprint on the first appearance of an
// issuer and re-observes the fixed set afterwards.
func (r *IssuerKeyFirstUse) FirstUse(issuerID, endpoint string, fingerprints []string) (PinRecord, error) {
	if !nonBlank(issuerID) || !nonBlank(endpoint) {
		return PinRecord{}, ErrInvalidRequest
	}
	pinnedFingerprints, err := normalizePinnedFingerprints(fingerprints)
	if err != nil {
		return PinRecord{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if issuer, exists := r.issuers[issuerID]; exists {
		for _, fingerprint := range pinnedFingerprints {
			if _, pinned := issuer.retireSteps[fingerprint]; !pinned {
				return PinRecord{}, ErrKeyNotPinned
			}
		}
		return r.pinRecord(issuer), nil
	}

	if r.cfg.MaxIssuers > 0 && len(r.issuers) >= r.cfg.MaxIssuers {
		return PinRecord{}, ErrIssuerBudget
	}
	if r.cfg.MaxKeysPerIssuer > 0 && len(pinnedFingerprints) > r.cfg.MaxKeysPerIssuer {
		return PinRecord{}, ErrKeyBudget
	}

	issuer := &issuerState{
		id:          issuerID,
		endpoint:    endpoint,
		generation:  1,
		pinnedStep:  r.step,
		retireSteps: make(map[string]int64, len(pinnedFingerprints)),
	}
	for _, fingerprint := range pinnedFingerprints {
		issuer.retireSteps[fingerprint] = 0
	}
	r.issuers[issuerID] = issuer

	return r.pinRecord(issuer), nil
}

// AnnounceRotation announces new fingerprints signed with an active pinned
// key and schedules the retirement of the current keys.
func (r *IssuerKeyFirstUse) AnnounceRotation(issuerID, endpoint, signedWith string, newFingerprints []string, overlapUntilStep int64) (RotationRecord, error) {
	if !nonBlank(issuerID) || !nonBlank(endpoint) {
		return RotationRecord{}, ErrInvalidRequest
	}
	addedFingerprints, err := normalizeRotationFingerprints(newFingerprints)
	if err != nil {
		return RotationRecord{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	issuer, exists := r.issuers[issuerID]
	if !exists {
		return RotationRecord{}, ErrIssuerUnknown
	}

	retireAt, pinned := issuer.retireSteps[signedWith]
	if !pinned {
		return RotationRecord{}, ErrSignatureNotPinned
	}
	if retireAt != 0 && r.step >= retireAt {
		return RotationRecord{}, ErrKeyRetired
	}
	if overlapUntilStep <= r.step {
		return RotationRecord{}, ErrInvalidRequest
	}
	for _, fingerprint := range addedFingerprints {
		if _, alreadyPinned := issuer.retireSteps[fingerprint]; alreadyPinned {
			return RotationRecord{}, ErrKeyAlreadyPinned
		}
	}
	if r.cfg.MaxKeysPerIssuer > 0 && len(issuer.retireSteps)+len(addedFingerprints) > r.cfg.MaxKeysPerIssuer {
		return RotationRecord{}, ErrKeyBudget
	}

	sequence := len(issuer.rotations) + 1
	record := RotationRecord{
		IssuerID:         issuer.id,
		Sequence:         sequence,
		NewFingerprints:  cloneStrings(addedFingerprints),
		SignedWith:       signedWith,
		OverlapUntilStep: overlapUntilStep,
		AnnouncedStep:    r.step,
	}

	retirementStep := overlapUntilStep + 1
	for fingerprint, currentRetirement := range issuer.retireSteps {
		if currentRetirement == 0 || retirementStep < currentRetirement {
			issuer.retireSteps[fingerprint] = retirementStep
		}
	}
	for _, fingerprint := range addedFingerprints {
		issuer.retireSteps[fingerprint] = 0
	}

	issuer.generation++
	issuer.rotations = append(issuer.rotations, cloneRotationRecord(record))

	return cloneRotationRecord(record), nil
}

// Verify checks one fingerprint against the active key set of an issuer.
func (r *IssuerKeyFirstUse) Verify(issuerID, endpoint, fingerprint string) (VerifyDecision, error) {
	_ = endpoint

	r.mu.Lock()
	defer r.mu.Unlock()

	issuer, exists := r.issuers[issuerID]
	if !exists {
		r.rejectedVerifications++
		return VerifyDecision{IssuerID: issuerID, Fingerprint: fingerprint}, ErrIssuerUnknown
	}

	retireAt, pinned := issuer.retireSteps[fingerprint]
	decision := VerifyDecision{
		IssuerID:      issuer.id,
		Fingerprint:   fingerprint,
		RetiresAtStep: retireAt,
		Generation:    issuer.generation,
	}
	if !pinned {
		r.rejectedVerifications++
		return decision, ErrKeyNotPinned
	}
	if retireAt != 0 && r.step >= retireAt {
		decision.Allowed = false
		r.rejectedVerifications++
		return decision, ErrKeyRetired
	}

	decision.Allowed = true
	r.successfulVerifications++
	return decision, nil
}

// ActiveFingerprints returns the active fingerprints of an issuer in
// lexicographic order.
func (r *IssuerKeyFirstUse) ActiveFingerprints(issuerID string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	issuer, exists := r.issuers[issuerID]
	if !exists {
		return nil, ErrIssuerUnknown
	}

	active := make([]string, 0, len(issuer.retireSteps))
	for fingerprint, retireAt := range issuer.retireSteps {
		if retireAt == 0 || r.step < retireAt {
			active = append(active, fingerprint)
		}
	}
	sort.Strings(active)
	return active, nil
}

// PinInfo returns the first use record of an issuer.
func (r *IssuerKeyFirstUse) PinInfo(issuerID string) (PinRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	issuer, exists := r.issuers[issuerID]
	if !exists {
		return PinRecord{}, false
	}
	return r.pinRecord(issuer), true
}

// Rotations returns the announced rotations of an issuer in announcement
// order.
func (r *IssuerKeyFirstUse) Rotations(issuerID string) ([]RotationRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	issuer, exists := r.issuers[issuerID]
	if !exists {
		return nil, ErrIssuerUnknown
	}
	return cloneRotationRecords(issuer.rotations), nil
}

// Stats reports pinning and verification counters.
func (r *IssuerKeyFirstUse) Stats() IssuerStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := IssuerStats{
		CurrentStep:   r.step,
		Verifications: r.successfulVerifications,
		VerifyRejects: r.rejectedVerifications,
	}
	for _, issuer := range r.issuers {
		stats.Issuers++
		stats.Rotations += len(issuer.rotations)
		for _, retireAt := range issuer.retireSteps {
			stats.PinnedKeys++
			if retireAt != 0 && r.step >= retireAt {
				stats.RetiredKeys++
			}
		}
	}
	return stats
}

// Snapshot exports issuer key sets, retire steps, rotations and counters.
func (r *IssuerKeyFirstUse) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot := snapshotData{
		Format:                  snapshotFormat,
		Version:                 snapshotVersion,
		Step:                    r.step,
		Config:                  r.cfg,
		SuccessfulVerifications: r.successfulVerifications,
		RejectedVerifications:   r.rejectedVerifications,
		Issuers:                 make([]issuerSnapshotData, 0, len(r.issuers)),
	}

	for _, issuer := range r.issuers {
		retireSteps := make(map[string]int64, len(issuer.retireSteps))
		for fingerprint, retireAt := range issuer.retireSteps {
			retireSteps[fingerprint] = retireAt
		}
		snapshot.Issuers = append(snapshot.Issuers, issuerSnapshotData{
			IssuerID:    issuer.id,
			Endpoint:    issuer.endpoint,
			Generation:  issuer.generation,
			PinnedStep:  issuer.pinnedStep,
			RetireSteps: retireSteps,
			Rotations:   cloneRotationRecords(issuer.rotations),
		})
	}
	sort.Slice(snapshot.Issuers, func(i, j int) bool {
		return snapshot.Issuers[i].IssuerID < snapshot.Issuers[j].IssuerID
	})

	payload, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode issuer key snapshot: %w", err)
	}
	return payload, nil
}

// Restore replaces the whole registry state from a snapshot.
func (r *IssuerKeyFirstUse) Restore(payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(bytes.TrimSpace(payload)) == 0 {
		return ErrSnapshotInvalid
	}

	var snapshot snapshotData
	if err := json.Unmarshal(payload, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrSnapshotInvalid, err)
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return ErrSnapshotInvalid
	}
	if snapshot.Step < 0 || snapshot.SuccessfulVerifications < 0 || snapshot.RejectedVerifications < 0 {
		return ErrSnapshotInvalid
	}

	restoredIssuers := make(map[string]*issuerState, len(snapshot.Issuers))
	for _, item := range snapshot.Issuers {
		if !nonBlank(item.IssuerID) || item.Generation < 1 || item.PinnedStep < 0 || item.PinnedStep > snapshot.Step || len(item.RetireSteps) == 0 {
			return ErrSnapshotInvalid
		}
		if _, exists := restoredIssuers[item.IssuerID]; exists {
			return ErrSnapshotInvalid
		}

		retireSteps := make(map[string]int64, len(item.RetireSteps))
		for fingerprint, retireAt := range item.RetireSteps {
			if !nonBlank(fingerprint) || retireAt < 0 {
				return ErrSnapshotInvalid
			}
			retireSteps[fingerprint] = retireAt
		}

		if item.Generation != 1+len(item.Rotations) {
			return ErrSnapshotInvalid
		}

		rotations := make([]RotationRecord, 0, len(item.Rotations))
		for index, record := range item.Rotations {
			if record.Sequence != index+1 ||
				record.IssuerID != item.IssuerID ||
				!nonBlank(record.SignedWith) ||
				len(record.NewFingerprints) == 0 ||
				record.AnnouncedStep < 0 ||
				record.AnnouncedStep > snapshot.Step ||
				record.OverlapUntilStep <= record.AnnouncedStep {
				return ErrSnapshotInvalid
			}

			seenFingerprints := make(map[string]struct{}, len(record.NewFingerprints))
			for _, fingerprint := range record.NewFingerprints {
				if !nonBlank(fingerprint) {
					return ErrSnapshotInvalid
				}
				if _, duplicate := seenFingerprints[fingerprint]; duplicate {
					return ErrSnapshotInvalid
				}
				seenFingerprints[fingerprint] = struct{}{}
				if _, pinned := retireSteps[fingerprint]; !pinned {
					return ErrSnapshotInvalid
				}
			}
			if _, pinned := retireSteps[record.SignedWith]; !pinned {
				return ErrSnapshotInvalid
			}
			rotations = append(rotations, cloneRotationRecord(record))
		}

		restoredIssuers[item.IssuerID] = &issuerState{
			id:          item.IssuerID,
			endpoint:    item.Endpoint,
			generation:  item.Generation,
			pinnedStep:  item.PinnedStep,
			retireSteps: retireSteps,
			rotations:   rotations,
		}
	}

	r.step = snapshot.Step
	r.issuers = restoredIssuers
	r.successfulVerifications = snapshot.SuccessfulVerifications
	r.rejectedVerifications = snapshot.RejectedVerifications
	return nil
}

func (r *IssuerKeyFirstUse) pinRecord(issuer *issuerState) PinRecord {
	fingerprints := make([]string, 0, len(issuer.retireSteps))
	retired := make([]string, 0)

	for fingerprint, retireAt := range issuer.retireSteps {
		fingerprints = append(fingerprints, fingerprint)
		if retireAt != 0 && r.step >= retireAt {
			retired = append(retired, fingerprint)
		}
	}
	sort.Strings(fingerprints)
	sort.Strings(retired)

	return PinRecord{
		IssuerID:     issuer.id,
		Fingerprints: fingerprints,
		Retired:      retired,
		Generation:   issuer.generation,
		PinnedStep:   issuer.pinnedStep,
	}
}

func normalizePinnedFingerprints(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, ErrInvalidRequest
	}

	seen := make(map[string]struct{}, len(values))
	normalized := make([]string, 0, len(values))
	for _, fingerprint := range values {
		if !nonBlank(fingerprint) {
			return nil, ErrInvalidRequest
		}
		if _, exists := seen[fingerprint]; exists {
			continue
		}
		seen[fingerprint] = struct{}{}
		normalized = append(normalized, fingerprint)
	}
	sort.Strings(normalized)
	return normalized, nil
}

func normalizeRotationFingerprints(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, ErrInvalidRequest
	}

	seen := make(map[string]struct{}, len(values))
	normalized := make([]string, 0, len(values))
	for _, fingerprint := range values {
		if !nonBlank(fingerprint) {
			return nil, ErrInvalidRequest
		}
		if _, exists := seen[fingerprint]; exists {
			return nil, ErrInvalidRequest
		}
		seen[fingerprint] = struct{}{}
		normalized = append(normalized, fingerprint)
	}
	sort.Strings(normalized)
	return normalized, nil
}

func nonBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}

func cloneStrings(values []string) []string {
	return append([]string(nil), values...)
}

func cloneRotationRecord(record RotationRecord) RotationRecord {
	record.NewFingerprints = cloneStrings(record.NewFingerprints)
	return record
}

func cloneRotationRecords(records []RotationRecord) []RotationRecord {
	cloned := make([]RotationRecord, len(records))
	for index, record := range records {
		cloned[index] = cloneRotationRecord(record)
	}
	return cloned
}
