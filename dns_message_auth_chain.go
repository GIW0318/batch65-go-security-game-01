package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"strconv"
	"sync"
)

// Errors reported while starting a signed exchange and while linking its
// response segments.
var (
	ErrInvalidChain       = errors.New("invalid message authentication chain")
	ErrChainStarted       = errors.New("request already signed")
	ErrChainNotStarted    = errors.New("request not signed")
	ErrChainComplete      = errors.New("exchange already verified")
	ErrSegmentOutOfOrder  = errors.New("response segment out of order")
	ErrSignatureMissing   = errors.New("signature record missing")
	ErrSignatureNotLast   = errors.New("signature record is not the last record")
	ErrTimeOutOfWindow    = errors.New("signature time outside the allowed window")
	ErrTimeRegressed      = errors.New("signature time went backwards")
	ErrKeyMismatch        = errors.New("key identifier mismatch")
	ErrAlgorithmMismatch  = errors.New("signature algorithm mismatch")
	ErrIncompleteExchange = errors.New("exchange has no verified segment")
	ErrBadSnapshot        = errors.New("malformed authentication chain snapshot")
)

// ChainConfig carries the allowed distance in steps between a signature time
// and the current logical step. A non-positive value is normalized to
// defaultMaxSkewSeconds at construction.
type ChainConfig struct {
	MaxSkewSeconds int64
}

// ChainState is the digest chain accumulated so far.
type ChainState struct {
	KeyID          string
	Algorithm      string
	PreviousDigest string
	LastSignedAt   int64
	Segments       int
	Complete       bool
}

// SegmentSpec is one signed response message. SignatureAt is the index of the
// signature record inside Records.
type SegmentSpec struct {
	KeyID          string
	Algorithm      string
	HeaderDigest   string
	QuestionDigest string
	SignedAt       int64
	Records        []string
	SignatureAt    int
}

// ChainStats reports how many segments were linked, verified and rejected.
type ChainStats struct {
	Segments int
	Verified int
	Rejected int
}

const (
	defaultMaxSkewSeconds int64 = 300

	snapshotMagic   = "gsb-batch65-go-safety-net-04/dns-message-auth-chain"
	snapshotVersion = 1

	digestDomain  = "dns-message-auth-chain/v1"
	domainRequest = "request"
	domainSegment = "segment"
)

// snapshotPayload is the deterministic, versioned on-disk representation of a
// chain. Map keys are sequence numbers encoded as decimal strings so that
// JSON keeps them explicit.
type snapshotPayload struct {
	Magic     string            `json:"magic"`
	Version   int               `json:"version"`
	Skew      int64             `json:"maxSkewSeconds"`
	Now       int64             `json:"now"`
	Started   bool              `json:"started"`
	Complete  bool              `json:"complete"`
	KeyID     string            `json:"keyID"`
	Algorithm string            `json:"algorithm"`
	Previous  string            `json:"previousDigest"`
	Segments  int               `json:"segments"`
	Digests   map[string]string `json:"digests"`
	SignedAt  map[string]int64  `json:"signedAt"`
	Stats     ChainStats        `json:"stats"`
}

// DnsMessageAuthChain owns the signed request and the digest chain of the
// response segments. Every message digest commits to the previous digest, so
// a missing, reordered or replayed segment breaks the link instead of being
// verified as an independent chain.
type DnsMessageAuthChain struct {
	mu      sync.Mutex
	cfg     ChainConfig
	now     int64
	started bool
	state   ChainState
	digests map[int]string
	times   map[int]int64
	stats   ChainStats
}

// NewDnsMessageAuthChain builds an empty chain with a normalized skew.
func NewDnsMessageAuthChain(cfg ChainConfig) *DnsMessageAuthChain {
	cfg.MaxSkewSeconds = normalizeSkew(cfg.MaxSkewSeconds)
	return &DnsMessageAuthChain{
		cfg:     cfg,
		digests: make(map[int]string),
		times:   make(map[int]int64),
	}
}

func normalizeSkew(skew int64) int64 {
	if skew <= 0 {
		return defaultMaxSkewSeconds
	}
	return skew
}

// Config returns the effective allowed skew after construction normalization.
func (c *DnsMessageAuthChain) Config() ChainConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// SetNow sets the logical step used for signature time checks. Negative steps
// are rejected and leave the clock unchanged.
func (c *DnsMessageAuthChain) SetNow(step int64) error {
	if step < 0 {
		return ErrInvalidChain
	}
	c.mu.Lock()
	c.now = step
	c.mu.Unlock()
	return nil
}

// Now returns the current logical step.
func (c *DnsMessageAuthChain) Now() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// withinWindow reports whether signedAt is at most skew steps away from now,
// inclusive. The directional subtraction avoids int64 overflow for the
// comparison domain used here.
func withinWindow(signedAt, now, skew int64) bool {
	if signedAt > now {
		return signedAt-now <= skew
	}
	return now-signedAt <= skew
}

// writeFramedField writes a length-prefixed field into the digest hasher so
// that the canonical encoding is unambiguous even when field contents contain
// separators.
func writeFramedField(h hash.Hash, value string) {
	h.Write([]byte(strconv.Itoa(len(value))))
	h.Write([]byte{':'})
	h.Write([]byte(value))
	h.Write([]byte{0x1f})
}

func newChainHasher() hash.Hash {
	h := sha256.New()
	h.Write([]byte(digestDomain))
	h.Write([]byte{0x1f})
	return h
}

// requestChainDigest is DigestAt(0): it commits to the request identity and
// its signing time and hangs off the genesis (empty) previous digest.
func requestChainDigest(keyID, algorithm, headerDigest, questionDigest string, signedAt int64) string {
	h := newChainHasher()
	writeFramedField(h, domainRequest)
	writeFramedField(h, "")
	writeFramedField(h, keyID)
	writeFramedField(h, algorithm)
	writeFramedField(h, headerDigest)
	writeFramedField(h, questionDigest)
	writeFramedField(h, strconv.FormatInt(signedAt, 10))
	return hex.EncodeToString(h.Sum(nil))
}

// segmentChainDigest is DigestAt(seq). It takes the previous chain digest as
// input and covers the segment identity, digests, signing time and every
// additional record in order.
func segmentChainDigest(previous string, seq int, seg SegmentSpec) string {
	h := newChainHasher()
	writeFramedField(h, domainSegment)
	writeFramedField(h, strconv.Itoa(seq))
	writeFramedField(h, previous)
	writeFramedField(h, seg.KeyID)
	writeFramedField(h, seg.Algorithm)
	writeFramedField(h, seg.HeaderDigest)
	writeFramedField(h, seg.QuestionDigest)
	writeFramedField(h, strconv.FormatInt(seg.SignedAt, 10))
	writeFramedField(h, strconv.Itoa(len(seg.Records)))
	for _, record := range seg.Records {
		writeFramedField(h, record)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// BeginRequest records and signs the request message, establishing digest 0
// as the genesis of the chain.
func (c *DnsMessageAuthChain) BeginRequest(keyID, algorithm, headerDigest, questionDigest string, signedAt int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.started {
		return ErrChainStarted
	}
	if keyID == "" || algorithm == "" || headerDigest == "" || questionDigest == "" {
		return ErrInvalidChain
	}
	if !withinWindow(signedAt, c.now, c.cfg.MaxSkewSeconds) {
		return ErrTimeOutOfWindow
	}

	digest := requestChainDigest(keyID, algorithm, headerDigest, questionDigest, signedAt)
	c.started = true
	c.digests[0] = digest
	c.times[0] = signedAt
	c.state = ChainState{
		KeyID:          keyID,
		Algorithm:      algorithm,
		PreviousDigest: digest,
		LastSignedAt:   signedAt,
		Segments:       0,
		Complete:       false,
	}
	return nil
}

// AppendSegment verifies one response segment and appends its chained digest.
// On any rejection the chain, digest sequence and last signing time are left
// untouched.
func (c *DnsMessageAuthChain) AppendSegment(seq int, seg SegmentSpec) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	reject := func(err error) error {
		c.stats.Rejected++
		return err
	}

	if !c.started {
		return reject(ErrChainNotStarted)
	}
	if c.state.Complete {
		return reject(ErrChainComplete)
	}
	if seg.KeyID == "" || seg.Algorithm == "" || seg.HeaderDigest == "" || seg.QuestionDigest == "" {
		return reject(ErrInvalidChain)
	}
	if seq != c.state.Segments+1 {
		return reject(ErrSegmentOutOfOrder)
	}
	if seg.Algorithm != c.state.Algorithm {
		return reject(ErrAlgorithmMismatch)
	}
	if seg.KeyID != c.state.KeyID {
		return reject(ErrKeyMismatch)
	}
	if !withinWindow(seg.SignedAt, c.now, c.cfg.MaxSkewSeconds) {
		return reject(ErrTimeOutOfWindow)
	}
	if seg.SignedAt < c.state.LastSignedAt {
		return reject(ErrTimeRegressed)
	}
	if seg.SignatureAt < 0 || seg.SignatureAt >= len(seg.Records) {
		return reject(ErrSignatureMissing)
	}
	if seg.SignatureAt != len(seg.Records)-1 {
		return reject(ErrSignatureNotLast)
	}

	digest := segmentChainDigest(c.state.PreviousDigest, seq, seg)

	c.digests[seq] = digest
	c.times[seq] = seg.SignedAt
	c.state.Segments++
	c.state.LastSignedAt = seg.SignedAt
	c.state.PreviousDigest = digest
	c.stats.Segments++
	c.stats.Verified++
	return nil
}

// Complete marks the exchange as verified once at least one response segment
// has been linked. Repeated calls on a completed chain succeed.
func (c *DnsMessageAuthChain) Complete() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.started {
		return ErrChainNotStarted
	}
	if c.state.Complete {
		return nil
	}
	if c.state.Segments == 0 {
		return ErrIncompleteExchange
	}
	c.state.Complete = true
	return nil
}

// State returns a copy of the current chain state.
func (c *DnsMessageAuthChain) State() ChainState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// DigestAt returns the digest recorded for one sequence number. DigestAt(0)
// is the request digest; DigestAt(n) is the n-th response segment digest.
func (c *DnsMessageAuthChain) DigestAt(seq int) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	digest, ok := c.digests[seq]
	return digest, ok
}

// Stats returns the segment counters.
func (c *DnsMessageAuthChain) Stats() ChainStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}

// Snapshot exports the request identity, the digest and signing-time
// sequence, the completion marker and the counters as a versioned payload.
func (c *DnsMessageAuthChain) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	payload := snapshotPayload{
		Magic:     snapshotMagic,
		Version:   snapshotVersion,
		Skew:      c.cfg.MaxSkewSeconds,
		Now:       c.now,
		Started:   c.started,
		Complete:  c.state.Complete,
		KeyID:     c.state.KeyID,
		Algorithm: c.state.Algorithm,
		Previous:  c.state.PreviousDigest,
		Segments:  c.state.Segments,
		Digests:   make(map[string]string, len(c.digests)),
		SignedAt:  make(map[string]int64, len(c.times)),
		Stats:     c.stats,
	}
	for seq, digest := range c.digests {
		payload.Digests[strconv.Itoa(seq)] = digest
	}
	for seq, signedAt := range c.times {
		payload.SignedAt[strconv.Itoa(seq)] = signedAt
	}
	return json.Marshal(payload)
}

// Restore replaces the whole chain from a snapshot. Any empty or
// unrecognized payload is rejected with ErrBadSnapshot and the existing
// chain content is preserved.
func (c *DnsMessageAuthChain) Restore(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%w: empty snapshot payload", ErrBadSnapshot)
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: invalid JSON: %v", ErrBadSnapshot, err)
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return fmt.Errorf("%w: unrecognized snapshot payload", ErrBadSnapshot)
	}
	if payload.Segments < 0 {
		return fmt.Errorf("%w: negative segment count", ErrBadSnapshot)
	}

	digests := make(map[int]string, len(payload.Digests))
	for key, digest := range payload.Digests {
		seq, err := strconv.Atoi(key)
		if err != nil || seq < 0 || digest == "" {
			return fmt.Errorf("%w: bad digest entry %q", ErrBadSnapshot, key)
		}
		digests[seq] = digest
	}
	signedTimes := make(map[int]int64, len(payload.SignedAt))
	for key, signedAt := range payload.SignedAt {
		seq, err := strconv.Atoi(key)
		if err != nil || seq < 0 {
			return fmt.Errorf("%w: bad signed-at entry %q", ErrBadSnapshot, key)
		}
		signedTimes[seq] = signedAt
	}

	if payload.Started {
		expectedEntries := payload.Segments + 1
		if len(digests) != expectedEntries || len(signedTimes) != expectedEntries {
			return fmt.Errorf("%w: digest/signing-time sequence is incomplete", ErrBadSnapshot)
		}
		for seq := 0; seq <= payload.Segments; seq++ {
			if _, ok := digests[seq]; !ok {
				return fmt.Errorf("%w: missing digest for sequence %d", ErrBadSnapshot, seq)
			}
			if _, ok := signedTimes[seq]; !ok {
				return fmt.Errorf("%w: missing signing time for sequence %d", ErrBadSnapshot, seq)
			}
		}
		if payload.Previous != digests[payload.Segments] {
			return fmt.Errorf("%w: previous digest does not match the chain head", ErrBadSnapshot)
		}
		if payload.KeyID == "" || payload.Algorithm == "" || digests[0] == "" {
			return fmt.Errorf("%w: snapshot is missing the request identity", ErrBadSnapshot)
		}
	} else if payload.Segments != 0 || payload.Complete || payload.Previous != "" ||
		len(digests) != 0 || len(signedTimes) != 0 {
		return fmt.Errorf("%w: snapshot has chain data without a started request", ErrBadSnapshot)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.cfg = ChainConfig{MaxSkewSeconds: normalizeSkew(payload.Skew)}
	c.now = payload.Now
	c.started = payload.Started
	c.digests = digests
	c.times = signedTimes
	c.stats = payload.Stats
	c.state = ChainState{
		KeyID:          payload.KeyID,
		Algorithm:      payload.Algorithm,
		PreviousDigest: payload.Previous,
		LastSignedAt:   signedTimes[payload.Segments],
		Segments:       payload.Segments,
		Complete:       payload.Complete,
	}
	return nil
}
