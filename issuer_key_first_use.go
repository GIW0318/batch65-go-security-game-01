package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// IssuerKeyFirstUse owns the per issuer key sets, rotation records and the
// logical step used for overlap deadlines.
type IssuerKeyFirstUse struct {
	cfg IssuerConfig
	mu  sync.Mutex
}

// NewIssuerKeyFirstUse builds an empty registry with the given bounds.
func NewIssuerKeyFirstUse(cfg IssuerConfig) *IssuerKeyFirstUse {
	return &IssuerKeyFirstUse{cfg: cfg}
}

// Config returns the configuration the registry was built with.
func (r *IssuerKeyFirstUse) Config() IssuerConfig {
	return r.cfg
}

// SetStep moves the logical step forward. A smaller step is rejected.
func (r *IssuerKeyFirstUse) SetStep(step int64) error {
	return errNotImplemented
}

// CurrentStep returns the current logical step.
func (r *IssuerKeyFirstUse) CurrentStep() int64 {
	return 0
}

// FirstUse pins every presented fingerprint on the first appearance of an
// issuer and re-observes the fixed set afterwards.
func (r *IssuerKeyFirstUse) FirstUse(issuerID, endpoint string, fingerprints []string) (PinRecord, error) {
	return PinRecord{}, errNotImplemented
}

// AnnounceRotation announces new fingerprints signed with an active pinned
// key and schedules the retirement of the current keys.
func (r *IssuerKeyFirstUse) AnnounceRotation(issuerID, endpoint, signedWith string, newFingerprints []string, overlapUntilStep int64) (RotationRecord, error) {
	return RotationRecord{}, errNotImplemented
}

// Verify checks one fingerprint against the active key set of an issuer.
func (r *IssuerKeyFirstUse) Verify(issuerID, endpoint, fingerprint string) (VerifyDecision, error) {
	return VerifyDecision{}, errNotImplemented
}

// ActiveFingerprints returns the active fingerprints of an issuer in
// lexicographic order.
func (r *IssuerKeyFirstUse) ActiveFingerprints(issuerID string) ([]string, error) {
	return nil, errNotImplemented
}

// PinInfo returns the first use record of an issuer.
func (r *IssuerKeyFirstUse) PinInfo(issuerID string) (PinRecord, bool) {
	return PinRecord{}, false
}

// Rotations returns the announced rotations of an issuer in announcement
// order.
func (r *IssuerKeyFirstUse) Rotations(issuerID string) ([]RotationRecord, error) {
	return nil, errNotImplemented
}

// Stats reports pinning and verification counters.
func (r *IssuerKeyFirstUse) Stats() IssuerStats {
	return IssuerStats{}
}

// Snapshot exports issuer key sets, retire steps, rotations and counters.
func (r *IssuerKeyFirstUse) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole registry state from a snapshot.
func (r *IssuerKeyFirstUse) Restore(data []byte) error {
	return errNotImplemented
}
