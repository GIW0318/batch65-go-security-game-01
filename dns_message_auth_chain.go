package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
// and the current logical step. A non-positive value is normalized.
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

// ChainStats reports how many segments were verified and rejected.
type ChainStats struct {
	Segments int
	Verified int
	Rejected int
}

// DnsMessageAuthChain owns the signed request and the digest chain of the
// response segments.
type DnsMessageAuthChain struct {
	mu      sync.Mutex
	cfg     ChainConfig
	now     int64
	started bool
	state   ChainState
	digests map[int]string
	stats   ChainStats
}

// NewDnsMessageAuthChain builds an empty chain with a normalized skew.
func NewDnsMessageAuthChain(cfg ChainConfig) *DnsMessageAuthChain {
	return &DnsMessageAuthChain{cfg: cfg}
}

// Config returns the effective allowed skew.
func (c *DnsMessageAuthChain) Config() ChainConfig {
	return ChainConfig{}
}

// SetNow sets the logical step used for signature time checks.
func (c *DnsMessageAuthChain) SetNow(step int64) error {
	return errNotImplemented
}

// Now returns the current logical step.
func (c *DnsMessageAuthChain) Now() int64 {
	return 0
}

// BeginRequest records and signs the request message.
func (c *DnsMessageAuthChain) BeginRequest(keyID, algorithm, headerDigest, questionDigest string, signedAt int64) error {
	return errNotImplemented
}

// AppendSegment verifies one response segment and appends its digest to the
// chain.
func (c *DnsMessageAuthChain) AppendSegment(seq int, seg SegmentSpec) error {
	return errNotImplemented
}

// Complete marks the exchange as verified.
func (c *DnsMessageAuthChain) Complete() error {
	return errNotImplemented
}

// State returns a copy of the current chain state.
func (c *DnsMessageAuthChain) State() ChainState {
	return ChainState{}
}

// DigestAt returns the digest recorded for one sequence number.
func (c *DnsMessageAuthChain) DigestAt(seq int) (string, bool) {
	return "", false
}

// Stats returns the segment counters.
func (c *DnsMessageAuthChain) Stats() ChainStats {
	return ChainStats{}
}

// Snapshot exports the request, the digest sequence and the counters.
func (c *DnsMessageAuthChain) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole chain from a snapshot.
func (c *DnsMessageAuthChain) Restore(data []byte) error {
	return errNotImplemented
}
