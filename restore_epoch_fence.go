package task

import (
	"encoding/json"
	"errors"
	"sync"
)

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

const snapshotFormat = "gsb/batch65-go-safety-auth-15/restore-epoch-fence/v1"

type snapshotPayload struct {
	Format      string             `json:"format"`
	Epoch       int64              `json:"epoch"`
	IssuedSeq   int64              `json:"issued_seq"`
	Backup      BackupMark         `json:"backup"`
	HasBackup   bool               `json:"has_backup"`
	Backups     int                `json:"backups"`
	Restores    int                `json:"restores"`
	Credentials []CredentialRecord `json:"credentials"`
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
	return &RestoreEpochFence{
		epoch: 1,
		creds: make(map[string]*credentialEntry),
	}
}

// CurrentEpoch reports the current restore epoch.
func (f *RestoreEpochFence) CurrentEpoch() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.epoch
}

// LoadEpoch adopts an externally persisted epoch that may only move forward.
func (f *RestoreEpochFence) LoadEpoch(epoch int64) error {
	if epoch <= 0 {
		return ErrInvalidRequest
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if epoch < f.epoch {
		return ErrEpochRegression
	}
	f.epoch = epoch
	return nil
}

// Issue records a new credential at the current epoch.
func (f *RestoreEpochFence) Issue(credentialID string) (CredentialRecord, error) {
	if credentialID == "" {
		return CredentialRecord{}, ErrInvalidRequest
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.creds[credentialID]; exists {
		return CredentialRecord{}, ErrCredentialExists
	}
	f.issued++
	entry := &credentialEntry{
		epoch:     f.epoch,
		issuedSeq: f.issued,
	}
	f.creds[credentialID] = entry
	return credentialRecord(credentialID, entry), nil
}

// Reissue rewrites one credential at the current epoch with a fresh sequence.
func (f *RestoreEpochFence) Reissue(credentialID string) (CredentialRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.creds[credentialID]
	if !ok {
		return CredentialRecord{}, ErrCredentialNotFound
	}
	f.issued++
	entry.epoch = f.epoch
	entry.issuedSeq = f.issued
	entry.fenced = false
	return credentialRecord(credentialID, entry), nil
}

// Authenticate checks that a credential is present and not fenced.
func (f *RestoreEpochFence) Authenticate(credentialID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.creds[credentialID]
	if !ok {
		return ErrCredentialNotFound
	}
	if entry.fenced {
		return ErrCredentialFenced
	}
	return nil
}

// MarkBackup captures the current epoch and issuance sequence.
func (f *RestoreEpochFence) MarkBackup() BackupMark {
	f.mu.Lock()
	defer f.mu.Unlock()
	mark := BackupMark{Epoch: f.epoch, Sequence: f.issued}
	f.backup = mark
	f.hasBackup = true
	f.backups++
	return mark
}

// LastBackup reports the most recent backup watermark.
func (f *RestoreEpochFence) LastBackup() (BackupMark, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.backup, f.hasBackup
}

// RestoreFromBackup advances the epoch and fences credentials outside the
// backup watermark.
func (f *RestoreEpochFence) RestoreFromBackup(mark BackupMark) (RestoreReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if mark.Epoch <= 0 || mark.Sequence < 0 || mark.Sequence > f.issued {
		return RestoreReport{}, ErrInvalidRequest
	}
	previousEpoch := f.epoch
	newEpoch := previousEpoch + 1
	fenced := 0
	for _, entry := range f.creds {
		if entry.fenced {
			continue
		}
		if entry.epoch > mark.Epoch || entry.issuedSeq > mark.Sequence {
			entry.fenced = true
			fenced++
		}
	}
	f.epoch = newEpoch
	f.restores++
	return RestoreReport{
		PreviousEpoch: previousEpoch,
		NewEpoch:      newEpoch,
		Fenced:        fenced,
	}, nil
}

// Credential reports one credential record.
func (f *RestoreEpochFence) Credential(credentialID string) (CredentialRecord, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.creds[credentialID]
	if !ok {
		return CredentialRecord{}, false
	}
	return credentialRecord(credentialID, entry), true
}

// Stats reports fence occupancy and counters.
func (f *RestoreEpochFence) Stats() FenceStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	stats := FenceStats{
		Credentials:    len(f.creds),
		Epoch:          f.epoch,
		IssuedSequence: f.issued,
		Backups:        f.backups,
		Restores:       f.restores,
	}
	for _, entry := range f.creds {
		if entry.fenced {
			stats.Fenced++
		}
	}
	return stats
}

// Snapshot exports epochs, credentials, watermark and counters.
func (f *RestoreEpochFence) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	payload := snapshotPayload{
		Format:      snapshotFormat,
		Epoch:       f.epoch,
		IssuedSeq:   f.issued,
		Backup:      f.backup,
		HasBackup:   f.hasBackup,
		Backups:     f.backups,
		Restores:    f.restores,
		Credentials: make([]CredentialRecord, 0, len(f.creds)),
	}
	for credentialID, entry := range f.creds {
		payload.Credentials = append(payload.Credentials, credentialRecord(credentialID, entry))
	}
	return json.Marshal(payload)
}

// Restore replaces the whole fence state from a snapshot.
func (f *RestoreEpochFence) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	payload, err := decodeSnapshot(data)
	if err != nil {
		return err
	}
	credentials := make(map[string]*credentialEntry, len(payload.Credentials))
	for _, record := range payload.Credentials {
		credentials[record.CredentialID] = &credentialEntry{
			epoch:     record.Epoch,
			issuedSeq: record.IssuedSeq,
			fenced:    record.Fenced,
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if payload.Epoch < f.epoch || payload.IssuedSeq < f.issued {
		return ErrEpochRegression
	}
	f.epoch = payload.Epoch
	f.issued = payload.IssuedSeq
	f.backup = payload.Backup
	f.hasBackup = payload.HasBackup
	f.backups = payload.Backups
	f.restores = payload.Restores
	f.creds = credentials
	return nil
}

func credentialRecord(credentialID string, entry *credentialEntry) CredentialRecord {
	return CredentialRecord{
		CredentialID: credentialID,
		Epoch:        entry.epoch,
		IssuedSeq:    entry.issuedSeq,
		Fenced:       entry.fenced,
	}
}

func decodeSnapshot(data []byte) (snapshotPayload, error) {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return snapshotPayload{}, ErrBadSnapshot
	}
	if payload.Format != snapshotFormat {
		return snapshotPayload{}, ErrBadSnapshot
	}
	if payload.Epoch < 1 || payload.IssuedSeq < 0 || payload.Backups < 0 || payload.Restores < 0 {
		return snapshotPayload{}, ErrBadSnapshot
	}
	if payload.HasBackup {
		if payload.Backup.Epoch <= 0 || payload.Backup.Sequence < 0 || payload.Backup.Sequence > payload.IssuedSeq {
			return snapshotPayload{}, ErrBadSnapshot
		}
	}
	seen := make(map[string]struct{}, len(payload.Credentials))
	for _, record := range payload.Credentials {
		if record.CredentialID == "" || record.Epoch < 1 || record.IssuedSeq < 1 {
			return snapshotPayload{}, ErrBadSnapshot
		}
		if _, duplicate := seen[record.CredentialID]; duplicate {
			return snapshotPayload{}, ErrBadSnapshot
		}
		seen[record.CredentialID] = struct{}{}
	}
	return payload, nil
}
