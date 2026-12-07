package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while issuing credentials, presenting disclosures and
// verifying a presentation.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrMissingClaim        = errors.New("required claim missing")
	ErrUnknownClaim        = errors.New("claim unknown")
	ErrDuplicateSelection  = errors.New("duplicate disclosure selection")
	ErrDigestArrayMismatch = errors.New("digest array mismatch")
	ErrDigestUnmatched     = errors.New("disclosure digest unmatched")
	ErrPositionConflict    = errors.New("disclosure position conflict")
	ErrBadHolderSignature  = errors.New("holder signature invalid")
	ErrBadSnapshot         = errors.New("malformed disclosure snapshot")
)

// SdConfig carries the holder key used to sign presentations and the claims
// every presentation must disclose.
type SdConfig struct {
	HolderKey string
	Required  []string
}

// Claim is one issued claim: a name, a value and its salt.
type Claim struct {
	Name  string
	Value string
	Salt  string
}

// Disclosure is one claim shown in a presentation.
type Disclosure struct {
	Name  string
	Value string
	Salt  string
}

// Credential is the issued digest array in claim order.
type Credential struct {
	Digests []string
	Claims  int
}

// Presentation carries the digest array, the selected disclosures, the
// required claim names and the holder signature.
type Presentation struct {
	Digests     []string
	Disclosures []Disclosure
	Required    []string
	Signature   string
}

// VerifyResult reports the matched disclosure positions.
type VerifyResult struct {
	Accepted        bool
	Matched         int
	Positions       []int
	MatchedRequired int
}

// SdStats reports issue, presentation and verification counters.
type SdStats struct {
	Issued    int
	Presented int
	Accepted  int
	Rejected  int
}

// SdDisclosureSet owns one issued credential and the disclosure operations
// that can be performed on it.
type SdDisclosureSet struct {
	cfg SdConfig
	mu  sync.Mutex
}

// NewSdDisclosureSet builds an empty disclosure set with the given config.
func NewSdDisclosureSet(cfg SdConfig) *SdDisclosureSet {
	return &SdDisclosureSet{cfg: cfg}
}

// Config returns the holder key and required claims the set was built with.
func (s *SdDisclosureSet) Config() SdConfig {
	return s.cfg
}

// IssueCredential computes the salted digest array for the supplied claims.
func (s *SdDisclosureSet) IssueCredential(claims []Claim) (Credential, error) {
	return Credential{}, errNotImplemented
}

// Present builds a signed presentation for the selected claim names.
func (s *SdDisclosureSet) Present(selected []string) (Presentation, error) {
	return Presentation{}, errNotImplemented
}

// VerifyPresentation checks the digest array, positions, required claims and
// the holder signature.
func (s *SdDisclosureSet) VerifyPresentation(p Presentation) (VerifyResult, error) {
	return VerifyResult{}, errNotImplemented
}

// DigestCount returns the number of digest array positions.
func (s *SdDisclosureSet) DigestCount() int {
	return 0
}

// DigestAt returns the digest at one position.
func (s *SdDisclosureSet) DigestAt(position int) (string, bool) {
	return "", false
}

// FindPosition returns the single position of a digest, or -1.
func (s *SdDisclosureSet) FindPosition(digest string) int {
	return -1
}

// RequiredClaims returns the configured required claim names.
func (s *SdDisclosureSet) RequiredClaims() []string {
	return nil
}

// Stats reports issue, presentation and verification counters.
func (s *SdDisclosureSet) Stats() SdStats {
	return SdStats{}
}

// Snapshot exports the issued claims, digest array, config and counters.
func (s *SdDisclosureSet) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole disclosure set from a snapshot.
func (s *SdDisclosureSet) Restore(data []byte) error {
	return errNotImplemented
}
