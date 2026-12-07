package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while issuing credentials and applying restore fences.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrCredentialExists   = errors.New("credential already issued")
	ErrCredentialNotFound = errors.New("credential not found")
	ErrEpochRegression    = errors.New("epoch or sequence regression")
	ErrCredentialFenced   = errors.New("credential fenced by restore")
	ErrBadSnapshot        = errors.New("malformed fence snapshot")
)

// CredentialRecord is one issued credential.
type CredentialRecord struct {
	CredentialID string
	Epoch        int64
	IssuedSeq    int64
	Fenced       bool
}

// BackupMark is the watermark captured by one backup.
type BackupMark struct {
	Epoch    int64
	Sequence int64
}

// RestoreReport describes what one backup recovery did.
type RestoreReport struct {
	PreviousEpoch int64
	NewEpoch      int64
	Fenced        int
}

// FenceStats reports the fence occupancy and counters.
type FenceStats struct {
	Credentials    int
	Fenced         int
	Epoch          int64
	IssuedSequence int64
	Backups        int
	Restores       int
}

type credentialEntry struct {
	epoch     int64
	issuedSeq int64
	fenced    bool
}

// RestoreEpochFence keeps the monotonic restore epoch and the issuance index
// that together fence credentials issued after a backup.
type RestoreEpochFence struct {
	epoch     int64
	issued    int64
	backup    BackupMark
	hasBackup bool
	backups   int
	restores  int
	creds     map[string]*credentialEntry
	mu        sync.Mutex
}

// NewRestoreEpochFence builds a fence at epoch 1.
func NewRestoreEpochFence() *RestoreEpochFence {
	return &RestoreEpochFence{epoch: 1}
}

// CurrentEpoch reports the current restore epoch.
func (f *RestoreEpochFence) CurrentEpoch() int64 {
	return f.epoch
}

// LoadEpoch adopts an externally persisted epoch that may only move forward.
func (f *RestoreEpochFence) LoadEpoch(epoch int64) error {
	return errNotImplemented
}

// Issue records a new credential at the current epoch.
func (f *RestoreEpochFence) Issue(credentialID string) (CredentialRecord, error) {
	return CredentialRecord{}, errNotImplemented
}

// Reissue rewrites one credential at the current epoch with a fresh sequence.
func (f *RestoreEpochFence) Reissue(credentialID string) (CredentialRecord, error) {
	return CredentialRecord{}, errNotImplemented
}

// Authenticate checks that a credential is present and not fenced.
func (f *RestoreEpochFence) Authenticate(credentialID string) error {
	return errNotImplemented
}

// MarkBackup captures the current epoch and issuance sequence.
func (f *RestoreEpochFence) MarkBackup() BackupMark {
	return BackupMark{}
}

// LastBackup reports the most recent backup watermark.
func (f *RestoreEpochFence) LastBackup() (BackupMark, bool) {
	return BackupMark{}, false
}

// RestoreFromBackup advances the epoch and fences credentials outside the
// backup watermark.
func (f *RestoreEpochFence) RestoreFromBackup(mark BackupMark) (RestoreReport, error) {
	return RestoreReport{}, errNotImplemented
}

// Credential reports one credential record.
func (f *RestoreEpochFence) Credential(credentialID string) (CredentialRecord, bool) {
	return CredentialRecord{}, false
}

// Stats reports fence occupancy and counters.
func (f *RestoreEpochFence) Stats() FenceStats {
	return FenceStats{}
}

// Snapshot exports epochs, credentials, watermark and counters.
func (f *RestoreEpochFence) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole fence state from a snapshot.
func (f *RestoreEpochFence) Restore(data []byte) error {
	return errNotImplemented
}
