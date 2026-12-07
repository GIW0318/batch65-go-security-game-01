package task

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
)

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

const (
	snapshotFormat  = "gsb/batch65-go-safety-auth-04/sd-disclosure-set"
	snapshotVersion = 1

	digestDomain = "sd-disclosure-digest\x00v1"
	signDomain   = "sd-holder-signature\x00v1"
)

// SdDisclosureSet owns one issued credential and the disclosure operations
// that can be performed on it.
type SdDisclosureSet struct {
	cfg SdConfig
	mu  sync.Mutex

	// claims holds the issued claims in issuance order.
	claims []Claim
	// digests[i] is the salted digest of claims[i]. Duplicates are kept so
	// that every issuance position stays addressable.
	digests []string
	stats   SdStats
}

// NewSdDisclosureSet builds an empty disclosure set with the given config.
func NewSdDisclosureSet(cfg SdConfig) *SdDisclosureSet {
	return &SdDisclosureSet{cfg: cloneConfig(cfg)}
}

// Config returns the holder key and required claims the set was built with.
func (s *SdDisclosureSet) Config() SdConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneConfig(s.cfg)
}

func cloneConfig(cfg SdConfig) SdConfig {
	cfg.Required = cloneStrings(cfg.Required)
	return cfg
}

func cloneStrings(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneClaims(in []Claim) []Claim {
	if in == nil {
		return nil
	}
	out := make([]Claim, len(in))
	copy(out, in)
	return out
}

// writeFrame appends an 8-byte big-endian length prefix followed by payload.
// Length framing keeps the fixed-order salt/name/value encoding unambiguous.
func writeFrame(h interface{ Write([]byte) (int, error) }, payload string) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(payload)))
	_, _ = h.Write(length[:])
	_, _ = h.Write([]byte(payload))
}

// deriveDigest returns the 64-character lowercase hex SHA-256 digest committed
// over salt, name and value in that fixed order.
func deriveDigest(salt, name, value string) string {
	h := sha256.New()
	writeFrame(h, digestDomain)
	writeFrame(h, salt)
	writeFrame(h, name)
	writeFrame(h, value)
	return hex.EncodeToString(h.Sum(nil))
}

// signDisclosures computes the holder MAC over the complete disclosure
// sequence in slice order, covering every field and the sequence itself.
func signDisclosures(holderKey string, disclosures []Disclosure) string {
	mac := hmac.New(sha256.New, []byte(holderKey))
	writeFrame(mac, signDomain)
	for _, disclosure := range disclosures {
		writeFrame(mac, disclosure.Name)
		writeFrame(mac, disclosure.Value)
		writeFrame(mac, disclosure.Salt)
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func equalStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func uniqueNames(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

// IssueCredential computes the salted digest array for the supplied claims.
func (s *SdDisclosureSet) IssueCredential(claims []Claim) (Credential, error) {
	if len(claims) == 0 {
		return Credential{}, ErrInvalidRequest
	}
	for _, claim := range claims {
		if claim.Name == "" || claim.Value == "" || claim.Salt == "" {
			return Credential{}, ErrInvalidRequest
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, required := range s.cfg.Required {
		found := false
		for _, claim := range claims {
			if claim.Name == required {
				found = true
				break
			}
		}
		if !found {
			return Credential{}, ErrMissingClaim
		}
	}

	digests := make([]string, len(claims))
	for i, claim := range claims {
		digests[i] = deriveDigest(claim.Salt, claim.Name, claim.Value)
	}

	s.claims = cloneClaims(claims)
	s.digests = digests
	s.stats.Issued++

	return Credential{Digests: cloneStrings(digests), Claims: len(claims)}, nil
}

// Present builds a signed presentation for the selected claim names, keeping
// the selected order for the disclosure sequence.
func (s *SdDisclosureSet) Present(selected []string) (Presentation, error) {
	if len(selected) == 0 {
		return Presentation{}, ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	disclosures := make([]Disclosure, 0, len(selected))
	seen := make(map[string]struct{}, len(selected))
	for _, name := range selected {
		if _, duplicate := seen[name]; duplicate {
			return Presentation{}, ErrDuplicateSelection
		}
		seen[name] = struct{}{}

		position := -1
		for i := range s.claims {
			if s.claims[i].Name == name {
				position = i
				break
			}
		}
		if position < 0 {
			return Presentation{}, ErrUnknownClaim
		}

		claim := s.claims[position]
		disclosures = append(disclosures, Disclosure{
			Name:  claim.Name,
			Value: claim.Value,
			Salt:  claim.Salt,
		})
	}

	for _, required := range s.cfg.Required {
		if _, ok := seen[required]; !ok {
			return Presentation{}, ErrMissingClaim
		}
	}

	presentation := Presentation{
		Digests:     cloneStrings(s.digests),
		Disclosures: disclosures,
		Required:    cloneStrings(s.cfg.Required),
	}
	presentation.Signature = signDisclosures(s.cfg.HolderKey, presentation.Disclosures)
	s.stats.Presented++

	return presentation, nil
}

// VerifyPresentation checks the digest array, per-disclosure positions,
// required claims and the holder signature in the fixed order.
func (s *SdDisclosureSet) VerifyPresentation(p Presentation) (VerifyResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	reject := func(err error) (VerifyResult, error) {
		s.stats.Rejected++
		return VerifyResult{}, err
	}

	// Stage 1: the presented digest array must match the issued array exactly.
	if !equalStringSlices(p.Digests, s.digests) {
		return reject(ErrDigestArrayMismatch)
	}

	// Stage 2: each disclosure must recompute to exactly one position that no
	// other disclosure has occupied in this presentation.
	occupied := make(map[int]struct{}, len(p.Disclosures))
	positions := make([]int, 0, len(p.Disclosures))
	for _, disclosure := range p.Disclosures {
		digest := deriveDigest(disclosure.Salt, disclosure.Name, disclosure.Value)
		hits := s.positionsForDigestLocked(digest)
		if len(hits) == 0 {
			return reject(ErrDigestUnmatched)
		}
		if len(hits) > 1 {
			return reject(ErrPositionConflict)
		}
		position := hits[0]
		if _, taken := occupied[position]; taken {
			return reject(ErrPositionConflict)
		}
		occupied[position] = struct{}{}
		positions = append(positions, position)
	}

	// Stage 3: every configured required claim must be present in the
	// disclosed sequence; missing claims are never defaulted.
	disclosedNames := make(map[string]struct{}, len(p.Disclosures))
	for _, disclosure := range p.Disclosures {
		disclosedNames[disclosure.Name] = struct{}{}
	}
	required := uniqueNames(s.cfg.Required)
	for _, name := range required {
		if _, ok := disclosedNames[name]; !ok {
			return reject(ErrMissingClaim)
		}
	}

	// Stage 4: the holder signature must cover the exact disclosure sequence.
	expectedSignature := signDisclosures(s.cfg.HolderKey, p.Disclosures)
	if !hmac.Equal([]byte(p.Signature), []byte(expectedSignature)) {
		return reject(ErrBadHolderSignature)
	}

	s.stats.Accepted++
	return VerifyResult{
		Accepted:        true,
		Matched:         len(p.Disclosures),
		Positions:       positions,
		MatchedRequired: len(required),
	}, nil
}

// positionsForDigestLocked returns every array position carrying digest.
// The caller must hold s.mu.
func (s *SdDisclosureSet) positionsForDigestLocked(digest string) []int {
	hits := make([]int, 0, 1)
	for position, candidate := range s.digests {
		if candidate == digest {
			hits = append(hits, position)
		}
	}
	return hits
}

// DigestCount returns the number of digest array positions.
func (s *SdDisclosureSet) DigestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.digests)
}

// DigestAt returns the digest at one position.
func (s *SdDisclosureSet) DigestAt(position int) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if position < 0 || position >= len(s.digests) {
		return "", false
	}
	return s.digests[position], true
}

// FindPosition returns the single position of a digest, or -1 when the
// digest is absent or hits several positions.
func (s *SdDisclosureSet) FindPosition(digest string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	hits := s.positionsForDigestLocked(digest)
	if len(hits) != 1 {
		return -1
	}
	return hits[0]
}

// RequiredClaims returns the configured required claim names.
func (s *SdDisclosureSet) RequiredClaims() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneStrings(s.cfg.Required)
}

// Stats reports issue, presentation and verification counters.
func (s *SdDisclosureSet) Stats() SdStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// snapshotDocument is the on-disk representation of the whole set.
type snapshotDocument struct {
	Format    string   `json:"format"`
	Version   int      `json:"version"`
	HolderKey string   `json:"holder_key"`
	Required  []string `json:"required"`
	Claims    []Claim  `json:"claims"`
	Digests   []string `json:"digests"`
	Stats     SdStats  `json:"stats"`
}

// Snapshot exports claim order, the digest array, required claims, the
// holder key and the counters.
func (s *SdDisclosureSet) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	document := snapshotDocument{
		Format:    snapshotFormat,
		Version:   snapshotVersion,
		HolderKey: s.cfg.HolderKey,
		Required:  cloneStrings(s.cfg.Required),
		Claims:    cloneClaims(s.claims),
		Digests:   cloneStrings(s.digests),
		Stats:     s.stats,
	}
	data, err := json.Marshal(document)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole disclosure set from a snapshot. Empty or
// unrecognized payloads are rejected with ErrBadSnapshot and leave the
// current credential and counters untouched.
func (s *SdDisclosureSet) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var document snapshotDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return ErrBadSnapshot
	}
	if document.Format != snapshotFormat || document.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if len(document.Digests) != len(document.Claims) {
		return ErrBadSnapshot
	}
	for i, claim := range document.Claims {
		if claim.Name == "" || claim.Value == "" || claim.Salt == "" {
			return ErrBadSnapshot
		}
		digest := document.Digests[i]
		if len(digest) != 64 || deriveDigest(claim.Salt, claim.Name, claim.Value) != digest {
			return ErrBadSnapshot
		}
	}
	if document.Stats.Issued < 0 || document.Stats.Presented < 0 ||
		document.Stats.Accepted < 0 || document.Stats.Rejected < 0 {
		return ErrBadSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = SdConfig{HolderKey: document.HolderKey, Required: cloneStrings(document.Required)}
	s.claims = cloneClaims(document.Claims)
	s.digests = cloneStrings(document.Digests)
	s.stats = document.Stats
	return nil
}
