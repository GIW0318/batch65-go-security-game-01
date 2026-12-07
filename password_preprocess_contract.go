package task

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode"
)

// Errors reported while registering passwords, verifying them and advancing
// the preprocessing contract.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrPrincipalExists   = errors.New("principal already registered")
	ErrPrincipalUnknown  = errors.New("principal unknown")
	ErrPasswordExists    = errors.New("password already registered")
	ErrPasswordMissing   = errors.New("password record missing")
	ErrPasswordMismatch  = errors.New("password mismatch")
	ErrPasswordTooLong   = errors.New("password exceeds byte limit")
	ErrControlCharacter  = errors.New("password contains a control character")
	ErrVersionRegression = errors.New("contract version regression")
	ErrBadSnapshot       = errors.New("malformed password contract snapshot")
)

// PasswordContractConfig fixes the preprocessing contract. A non-positive
// MaxBytes means no byte limit and a ContractVersion below one means version 1.
type PasswordContractConfig struct {
	MaxBytes        int
	ContractVersion int
	RejectControl   bool
}

// NormalizedPassword is the byte sequence that enters the digest.
type NormalizedPassword struct {
	Value   string
	Bytes   int
	Version int
}

// PasswordRecord is one stored digest together with the contract version used
// to produce it.
type PasswordRecord struct {
	PrincipalID string
	Digest      string
	Version     int
	Sequence    int
}

// VerifyResult reports the outcome of one verification.
type VerifyResult struct {
	Accepted  bool
	Version   int
	Rewritten bool
	Sequence  int
}

// PasswordStats reports principal, record and rejection counters.
type PasswordStats struct {
	Principals int
	Records    int
	Rejections int
	Rewrites   int
	Version    int
}

// PasswordPreprocessContract owns the preprocessing contract and the stored
// password records.
type PasswordPreprocessContract struct {
	cfg        PasswordContractConfig
	mu         sync.Mutex
	principals map[string]struct{}
	records    map[string]PasswordRecord
	rejections int
	rewrites   int
}

// NewPasswordPreprocessContract builds an empty contract with the configuration
// normalized to a usable version.
func NewPasswordPreprocessContract(cfg PasswordContractConfig) *PasswordPreprocessContract {
	if cfg.ContractVersion < 1 {
		cfg.ContractVersion = 1
	}
	return &PasswordPreprocessContract{
		cfg:        cfg,
		principals: make(map[string]struct{}),
		records:    make(map[string]PasswordRecord),
	}
}

// Config returns the effective contract configuration.
func (p *PasswordPreprocessContract) Config() PasswordContractConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// SetContractVersion advances the contract version. Versions only move forward.
func (p *PasswordPreprocessContract) SetContractVersion(version int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if version < p.cfg.ContractVersion {
		return ErrVersionRegression
	}
	p.cfg.ContractVersion = version
	return nil
}

// RegisterPrincipal registers one principal.
func (p *PasswordPreprocessContract) RegisterPrincipal(principalID string) error {
	if strings.TrimSpace(principalID) == "" {
		return ErrInvalidRequest
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.principals[principalID]; ok {
		return ErrPrincipalExists
	}
	p.principals[principalID] = struct{}{}
	return nil
}

// RegisterPassword normalizes the raw input and stores the digest under the
// current contract version.
func (p *PasswordPreprocessContract) RegisterPassword(principalID, raw string) (PasswordRecord, error) {
	normalized, err := p.Normalize(raw)
	if err != nil {
		return PasswordRecord{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.principals[principalID]; !ok {
		return PasswordRecord{}, ErrPrincipalUnknown
	}
	if _, ok := p.records[principalID]; ok {
		return PasswordRecord{}, ErrPasswordExists
	}
	record := PasswordRecord{
		PrincipalID: principalID,
		Digest:      digestFor(p.cfg.ContractVersion, normalized.Value),
		Version:     p.cfg.ContractVersion,
		Sequence:    1,
	}
	p.records[principalID] = record
	return record, nil
}

// VerifyPassword replays preprocessing according to the version stored with the
// record and reports whether the digest matches.
func (p *PasswordPreprocessContract) VerifyPassword(principalID, raw string) (VerifyResult, error) {
	normalized, err := p.Normalize(raw)
	if err != nil {
		return VerifyResult{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.principals[principalID]; !ok {
		return VerifyResult{}, ErrPrincipalUnknown
	}
	record, ok := p.records[principalID]
	if !ok {
		return VerifyResult{}, ErrPasswordMissing
	}
	candidate := digestFor(record.Version, normalized.Value)
	if subtle.ConstantTimeCompare([]byte(candidate), []byte(record.Digest)) != 1 {
		p.rejections++
		return VerifyResult{Version: record.Version, Sequence: record.Sequence}, ErrPasswordMismatch
	}
	result := VerifyResult{
		Accepted: true,
		Version:  record.Version,
		Sequence: record.Sequence,
	}
	if record.Version < p.cfg.ContractVersion {
		record.Digest = digestFor(p.cfg.ContractVersion, normalized.Value)
		record.Version = p.cfg.ContractVersion
		p.records[principalID] = record
		p.rewrites++
		result.Version = record.Version
		result.Rewritten = true
	}
	return result, nil
}

// Normalize applies the single preprocessing form and returns the normalized
// bytes together with the contract version.
func (p *PasswordPreprocessContract) Normalize(raw string) (NormalizedPassword, error) {
	p.mu.Lock()
	version := p.cfg.ContractVersion
	maxBytes := p.cfg.MaxBytes
	p.mu.Unlock()
	normalized, err := normalizeForm(raw, maxBytes)
	if err != nil {
		return NormalizedPassword{}, err
	}
	return NormalizedPassword{
		Value:   normalized,
		Bytes:   len(normalized),
		Version: version,
	}, nil
}

// ChangePassword replaces the stored digest after verifying the old password.
func (p *PasswordPreprocessContract) ChangePassword(principalID, oldRaw, newRaw string) (PasswordRecord, error) {
	oldNormalized, err := p.Normalize(oldRaw)
	if err != nil {
		return PasswordRecord{}, err
	}
	newNormalized, err := p.Normalize(newRaw)
	if err != nil {
		return PasswordRecord{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.principals[principalID]; !ok {
		return PasswordRecord{}, ErrPrincipalUnknown
	}
	record, ok := p.records[principalID]
	if !ok {
		return PasswordRecord{}, ErrPasswordMissing
	}
	candidate := digestFor(record.Version, oldNormalized.Value)
	if subtle.ConstantTimeCompare([]byte(candidate), []byte(record.Digest)) != 1 {
		p.rejections++
		return PasswordRecord{}, ErrPasswordMismatch
	}
	record.Digest = digestFor(p.cfg.ContractVersion, newNormalized.Value)
	record.Version = p.cfg.ContractVersion
	record.Sequence++
	p.records[principalID] = record
	return record, nil
}

// RevokePassword removes the password record of one principal.
func (p *PasswordPreprocessContract) RevokePassword(principalID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.principals[principalID]; !ok {
		return ErrPrincipalUnknown
	}
	if _, ok := p.records[principalID]; !ok {
		return ErrPasswordMissing
	}
	delete(p.records, principalID)
	return nil
}

// Stats reports principal, record, rejection and rewrite counters.
func (p *PasswordPreprocessContract) Stats() PasswordStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PasswordStats{
		Principals: len(p.principals),
		Records:    len(p.records),
		Rejections: p.rejections,
		Rewrites:   p.rewrites,
		Version:    p.cfg.ContractVersion,
	}
}

const snapshotMagic = "gsb/password-preprocess-contract/v1"

type contractSnapshot struct {
	Magic      string                 `json:"magic"`
	Config     PasswordContractConfig `json:"config"`
	Principals []string               `json:"principals"`
	Records    []PasswordRecord       `json:"records"`
	Rejections int                    `json:"rejections"`
	Rewrites   int                    `json:"rewrites"`
}

// Snapshot exports principals, records, per-record versions and counters.
func (p *PasswordPreprocessContract) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	snap := contractSnapshot{
		Magic:      snapshotMagic,
		Config:     p.cfg,
		Principals: make([]string, 0, len(p.principals)),
		Records:    make([]PasswordRecord, 0, len(p.records)),
		Rejections: p.rejections,
		Rewrites:   p.rewrites,
	}
	for id := range p.principals {
		snap.Principals = append(snap.Principals, id)
	}
	for _, record := range p.records {
		snap.Records = append(snap.Records, record)
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole contract state from a snapshot.
func (p *PasswordPreprocessContract) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap contractSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic {
		return ErrBadSnapshot
	}
	cfg := snap.Config
	if cfg.ContractVersion < 1 {
		return ErrBadSnapshot
	}
	principals := make(map[string]struct{}, len(snap.Principals))
	for _, id := range snap.Principals {
		if strings.TrimSpace(id) == "" {
			return ErrBadSnapshot
		}
		if _, ok := principals[id]; ok {
			return ErrBadSnapshot
		}
		principals[id] = struct{}{}
	}
	records := make(map[string]PasswordRecord, len(snap.Records))
	for _, record := range snap.Records {
		if record.PrincipalID == "" || record.Digest == "" || record.Version < 1 || record.Sequence < 1 {
			return ErrBadSnapshot
		}
		if _, ok := principals[record.PrincipalID]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := records[record.PrincipalID]; ok {
			return ErrBadSnapshot
		}
		records[record.PrincipalID] = record
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = cfg
	p.principals = principals
	p.records = records
	p.rejections = snap.Rejections
	p.rewrites = snap.Rewrites
	return nil
}

// normalizeForm applies the single preprocessing form: control characters are
// rejected outright, fullwidth runes fold to halfwidth, letters fold to lower
// case and surrounding whitespace is trimmed. The byte limit is enforced on
// the normalized result and any over-limit input is rejected as a whole.
func normalizeForm(raw string, maxBytes int) (string, error) {
	for _, r := range raw {
		if unicode.IsControl(r) {
			return "", ErrControlCharacter
		}
	}
	folded := strings.Map(func(r rune) rune {
		if r == '　' {
			r = ' '
		} else if r >= '！' && r <= '～' {
			r -= 0xFEE0
		}
		return unicode.ToLower(r)
	}, raw)
	normalized := strings.TrimSpace(folded)
	if normalized == "" {
		return "", ErrInvalidRequest
	}
	if maxBytes > 0 && len(normalized) > maxBytes {
		return "", ErrPasswordTooLong
	}
	return normalized, nil
}

// digestFor computes the digest of the normalized form under one contract
// version. The version is mixed into the digest so records written under
// different versions never collide.
func digestFor(version int, normalized string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("password-contract/v%d\x00", version) + normalized))
	return hex.EncodeToString(sum[:])
}
