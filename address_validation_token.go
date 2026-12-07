package task

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Errors reported while issuing and redeeming address validation tokens.
var (
	ErrInvalidAddress     = errors.New("invalid initiator address")
	ErrInvalidConnection  = errors.New("invalid original connection identifier")
	ErrTokenMalformed     = errors.New("malformed address validation token")
	ErrAddressMismatch    = errors.New("token bound to another address")
	ErrConnectionMismatch = errors.New("token bound to another connection")
	ErrGenerationMismatch = errors.New("token generation is not current")
	ErrTokenExpired       = errors.New("address validation token expired")
	ErrTokenReused        = errors.New("address validation token already redeemed")
	ErrBadSnapshot        = errors.New("malformed validation snapshot")
	ErrInvalidSteps       = errors.New("advance steps must be non-negative")
)

const (
	tokenPrefix          = "avt1."
	tokenWireMagic       = "AVT1"
	defaultLifetimeSteps = 5
	snapshotMagic        = "avt1-validation-snapshot"
	snapshotVersion      = 1
	maxTokenPayloadBytes = 1 << 20
	hmacTagSize          = sha256.Size
)

// tokenIntegrityKey authenticates the opaque token envelope. The state machine
// (address/connection binding, generation, expiry, one-time used set) is the real
// safety boundary; the tag makes truncation or mutation of the blob fail as
// malformed instead of being accepted by prefix matching. A fixed domain key
// keeps blobs verifiable after snapshot/restore and across service instances.
var tokenIntegrityKey = []byte("gsb/batch65-go-safety-net-03:avt1-token-envelope-v1")

// ValidationConfig carries how many logical steps an issued token stays
// usable. A non-positive value is normalized to 5 steps.
type ValidationConfig struct {
	LifetimeSteps int
}

// AddressToken is one issued address validation token. Blob is the opaque
// representation handed to the peer.
type AddressToken struct {
	Address       string
	ConnectionID  string
	Generation    int
	IssuedAtStep  int
	ExpiresAtStep int
	Blob          string
	tokenID       string
}

// ValidationGrant is returned when a token is redeemed successfully.
type ValidationGrant struct {
	Address        string
	ConnectionID   string
	Generation     int
	VerifiedAtStep int
}

// ValidationStats reports the counters kept by the module.
type ValidationStats struct {
	Issued   int
	Redeemed int
	Rejected int
	Expired  int
	Reused   int
	Verified int
}

// AddressValidationToken owns the per-address generation counters, the latest
// token and the set of already redeemed tokens. All exported methods are safe
// for concurrent use; the single mutex makes check-and-commit atomic.
type AddressValidationToken struct {
	mu          sync.Mutex
	cfg         ValidationConfig
	step        int
	generations map[string]int
	current     map[string]AddressToken
	used        map[string]bool
	verified    map[string]bool
	stats       ValidationStats
}

// NewAddressValidationToken builds an empty service with normalized lifetime.
func NewAddressValidationToken(cfg ValidationConfig) *AddressValidationToken {
	if cfg.LifetimeSteps <= 0 {
		cfg.LifetimeSteps = defaultLifetimeSteps
	}
	return &AddressValidationToken{
		cfg:         cfg,
		generations: make(map[string]int),
		current:     make(map[string]AddressToken),
		used:        make(map[string]bool),
		verified:    make(map[string]bool),
	}
}

// Config returns the effective token lifetime.
func (t *AddressValidationToken) Config() ValidationConfig {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cfg
}

// Advance moves the logical step forward by steps. Negative values are rejected.
func (t *AddressValidationToken) Advance(steps int) error {
	if steps < 0 {
		return ErrInvalidSteps
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.step += steps
	return nil
}

// Step returns the current logical step.
func (t *AddressValidationToken) Step() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.step
}

// Issue creates a new token generation for the initiator address and binds it
// to the original connection identifier. A failed validation produces no
// token and does not advance the generation. Every successful issue advances
// the address generation and clears its verified state.
func (t *AddressValidationToken) Issue(address, connectionID string) (AddressToken, error) {
	if isBlank(address) {
		return AddressToken{}, ErrInvalidAddress
	}
	if isBlank(connectionID) {
		return AddressToken{}, ErrInvalidConnection
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	generation := t.generations[address] + 1
	token := AddressToken{
		Address:       address,
		ConnectionID:  connectionID,
		Generation:    generation,
		IssuedAtStep:  t.step,
		ExpiresAtStep: t.step + t.cfg.LifetimeSteps,
	}
	blob, tokenID, err := encodeTokenBlob(token)
	if err != nil {
		return AddressToken{}, err
	}
	token.Blob = blob
	token.tokenID = tokenID

	t.generations[address] = generation
	t.current[address] = token
	delete(t.verified, address)
	t.stats.Issued++
	return token, nil
}

// Redeem checks a token echo against the initiator address and the original
// connection identifier, then verifies generation, expiry and one-time use
// before committing the grant. Every failure closes the address back to
// unverified (fail closed) and is counted as a rejection.
func (t *AddressValidationToken) Redeem(blob, address, connectionID string) (ValidationGrant, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if isBlank(address) {
		t.stats.Rejected++
		return ValidationGrant{}, ErrInvalidAddress
	}
	if isBlank(connectionID) {
		t.stats.Rejected++
		return ValidationGrant{}, ErrInvalidConnection
	}

	reject := func(err error) (ValidationGrant, error) {
		t.stats.Rejected++
		delete(t.verified, address)
		return ValidationGrant{}, err
	}

	token, err := decodeTokenBlob(blob)
	if err != nil {
		return reject(ErrTokenMalformed)
	}
	if token.Address != address {
		return reject(ErrAddressMismatch)
	}
	if token.ConnectionID != connectionID {
		return reject(ErrConnectionMismatch)
	}
	if token.Generation != t.generations[address] {
		return reject(ErrGenerationMismatch)
	}
	if t.step >= token.ExpiresAtStep {
		t.stats.Expired++
		return reject(ErrTokenExpired)
	}
	if t.used[token.tokenID] {
		t.stats.Reused++
		return reject(ErrTokenReused)
	}

	t.used[token.tokenID] = true
	t.verified[address] = true
	t.stats.Redeemed++
	return ValidationGrant{
		Address:        address,
		ConnectionID:   connectionID,
		Generation:     token.Generation,
		VerifiedAtStep: t.step,
	}, nil
}

// Current returns the latest token issued for one address.
func (t *AddressValidationToken) Current(address string) (AddressToken, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	token, ok := t.current[address]
	return token, ok
}

// Verified reports whether the address currently passed validation.
func (t *AddressValidationToken) Verified(address string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.verified[address]
}

// Generation returns the current token generation of one address.
func (t *AddressValidationToken) Generation(address string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.generations[address]
}

// Stats returns the issuing, redeeming and rejection counters. The verified
// count is derived from the current verified set so it cannot drift.
func (t *AddressValidationToken) Stats() ValidationStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return ValidationStats{
		Issued:   t.stats.Issued,
		Redeemed: t.stats.Redeemed,
		Rejected: t.stats.Rejected,
		Expired:  t.stats.Expired,
		Reused:   t.stats.Reused,
		Verified: len(t.verified),
	}
}

// validationSnapshot is the versioned, self-describing persistence envelope.
type validationSnapshot struct {
	Magic       string                  `json:"magic"`
	Version     int                     `json:"version"`
	Step        int                     `json:"step"`
	Config      ValidationConfig        `json:"config"`
	Generations map[string]int          `json:"generations"`
	Current     map[string]AddressToken `json:"current"`
	Used        map[string]bool         `json:"used"`
	Verified    map[string]bool         `json:"verified"`
	Stats       ValidationStats         `json:"stats"`
}

// Snapshot exports generations, current tokens, the used set, verification
// state, logical step, effective config and counters.
func (t *AddressValidationToken) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	snap := validationSnapshot{
		Magic:       snapshotMagic,
		Version:     snapshotVersion,
		Step:        t.step,
		Config:      t.cfg,
		Generations: t.generations,
		Current:     t.current,
		Used:        t.used,
		Verified:    t.verified,
		Stats:       t.stats,
	}
	snap.Stats.Verified = len(t.verified)
	data, err := json.Marshal(&snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole service state from a snapshot. An empty or
// unrecognized payload returns ErrBadSnapshot and leaves the live state
// untouched.
func (t *AddressValidationToken) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap validationSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snap.Step < 0 || snap.Config.LifetimeSteps <= 0 {
		return ErrBadSnapshot
	}
	if snap.Stats.Issued < 0 || snap.Stats.Redeemed < 0 || snap.Stats.Rejected < 0 ||
		snap.Stats.Expired < 0 || snap.Stats.Reused < 0 {
		return ErrBadSnapshot
	}
	for address, generation := range snap.Generations {
		if isBlank(address) || generation <= 0 {
			return ErrBadSnapshot
		}
	}
	for address, token := range snap.Current {
		if token.Address != address || token.Generation != snap.Generations[address] || token.Blob == "" {
			return ErrBadSnapshot
		}
	}

	if snap.Generations == nil {
		snap.Generations = make(map[string]int)
	}
	if snap.Current == nil {
		snap.Current = make(map[string]AddressToken)
	}
	if snap.Used == nil {
		snap.Used = make(map[string]bool)
	}
	if snap.Verified == nil {
		snap.Verified = make(map[string]bool)
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.cfg = snap.Config
	t.step = snap.Step
	t.generations = snap.Generations
	t.current = snap.Current
	t.used = snap.Used
	t.verified = snap.Verified
	t.stats = snap.Stats
	return nil
}

// tokenPayload is the signed content sealed inside the opaque blob. Short JSON
// keys keep the envelope compact; the blob itself is base64 of a binary frame.
type tokenPayload struct {
	ID            string `json:"id"`
	Address       string `json:"a"`
	ConnectionID  string `json:"c"`
	Generation    int    `json:"g"`
	IssuedAtStep  int    `json:"i"`
	ExpiresAtStep int    `json:"e"`
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

// encodeTokenBlob seals the token fields into an opaque avt1 envelope:
//
//	"avt1." + base64.RawURL( magic(4) | payloadLen(4, BE) | JSON payload | HMAC-SHA256 )
//
// The exact framing length and the tag ensure truncation, length mismatch or
// tampering are rejected wholesale during decoding.
func encodeTokenBlob(token AddressToken) (string, string, error) {
	var randomID [16]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		return "", "", err
	}

	tokenID := hex.EncodeToString(randomID[:])
	payload, err := json.Marshal(tokenPayload{
		ID:            tokenID,
		Address:       token.Address,
		ConnectionID:  token.ConnectionID,
		Generation:    token.Generation,
		IssuedAtStep:  token.IssuedAtStep,
		ExpiresAtStep: token.ExpiresAtStep,
	})
	if err != nil {
		return "", "", err
	}
	if len(payload) > maxTokenPayloadBytes {
		return "", "", ErrTokenMalformed
	}

	wire := make([]byte, 0, len(tokenWireMagic)+4+len(payload)+hmacTagSize)
	wire = append(wire, tokenWireMagic...)
	var lengthBytes [4]byte
	binary.BigEndian.PutUint32(lengthBytes[:], uint32(len(payload)))
	wire = append(wire, lengthBytes[:]...)
	wire = append(wire, payload...)

	mac := hmac.New(sha256.New, tokenIntegrityKey)
	mac.Write(wire)
	wire = mac.Sum(wire)

	return tokenPrefix + base64.RawURLEncoding.EncodeToString(wire), tokenID, nil
}

// decodeTokenBlob strictly parses and verifies an avt1 envelope. It rejects
// prefix mismatches, bad encodings, framing/length mismatches (truncation and
// trailing bytes), bad integrity tags and unrecognizable content.
func decodeTokenBlob(blob string) (AddressToken, error) {
	if !strings.HasPrefix(blob, tokenPrefix) {
		return AddressToken{}, ErrTokenMalformed
	}
	encoded := blob[len(tokenPrefix):]
	if encoded == "" {
		return AddressToken{}, ErrTokenMalformed
	}

	wire, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return AddressToken{}, ErrTokenMalformed
	}
	if len(wire) < len(tokenWireMagic)+4+hmacTagSize {
		return AddressToken{}, ErrTokenMalformed
	}
	if string(wire[:len(tokenWireMagic)]) != tokenWireMagic {
		return AddressToken{}, ErrTokenMalformed
	}

	payloadLength := int(binary.BigEndian.Uint32(wire[len(tokenWireMagic) : len(tokenWireMagic)+4]))
	if payloadLength <= 0 || payloadLength > maxTokenPayloadBytes {
		return AddressToken{}, ErrTokenMalformed
	}
	expectedLength := len(tokenWireMagic) + 4 + payloadLength + hmacTagSize
	if len(wire) != expectedLength {
		return AddressToken{}, ErrTokenMalformed
	}

	payloadStart := len(tokenWireMagic) + 4
	payload := wire[payloadStart : payloadStart+payloadLength]
	tag := wire[payloadStart+payloadLength:]

	mac := hmac.New(sha256.New, tokenIntegrityKey)
	mac.Write(wire[:payloadStart+payloadLength])
	expectedTag := mac.Sum(nil)
	if !hmac.Equal(tag, expectedTag) {
		return AddressToken{}, ErrTokenMalformed
	}

	var payloadData tokenPayload
	if err := json.Unmarshal(payload, &payloadData); err != nil {
		return AddressToken{}, ErrTokenMalformed
	}
	if payloadData.ID == "" || payloadData.Address == "" || payloadData.ConnectionID == "" ||
		payloadData.Generation <= 0 || payloadData.ExpiresAtStep < payloadData.IssuedAtStep {
		return AddressToken{}, ErrTokenMalformed
	}

	return AddressToken{
		Address:       payloadData.Address,
		ConnectionID:  payloadData.ConnectionID,
		Generation:    payloadData.Generation,
		IssuedAtStep:  payloadData.IssuedAtStep,
		ExpiresAtStep: payloadData.ExpiresAtStep,
		Blob:          blob,
		tokenID:       payloadData.ID,
	}, nil
}
