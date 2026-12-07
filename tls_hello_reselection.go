package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while committing the first hello, asking for a second
// greeting and checking the commitment echoed by that second greeting.
var (
	ErrInvalidHello          = errors.New("invalid hello")
	ErrDuplicateHello        = errors.New("first hello already accepted")
	ErrNoFirstHello          = errors.New("first hello not accepted")
	ErrSecondHelloNotAllowed = errors.New("second hello not allowed")
	ErrCommitmentChanged     = errors.New("committed hello field changed")
	ErrCredentialMismatch    = errors.New("credential not echoed")
	ErrHandshakeClosed       = errors.New("handshake terminated")
	ErrBadSnapshot           = errors.New("malformed handshake snapshot")
)

// Transcript prefixes used by the two transcript states of one handshake.
const (
	TranscriptPrefixHello       = "hello-transcript"
	TranscriptPrefixReselection = "reselect-transcript"
)

// HelloCommitment is the immutable commitment extracted from the first hello.
type HelloCommitment struct {
	ServerName string
	Protocols  []string
	Group      string
	Random     string
	Credential string
}

// SecondHello is the greeting that follows a request for key share
// reselection. Only SelectedGroup may differ from the first commitment.
type SecondHello struct {
	ServerName    string
	Protocols     []string
	SelectedGroup string
	Random        string
	Credential    string
}

// TranscriptState reports which transcript is in effect after the latest
// accepted greeting.
type TranscriptState struct {
	Prefix     string
	Digest     string
	Messages   int
	Reselected bool
}

// ReselectionStats reports how many greetings of each kind were processed.
type ReselectionStats struct {
	FirstHellos  int
	Requests     int
	SecondHellos int
	Terminated   int
}

// TlsHelloReselection owns the commitment of one handshake and the transcript
// digests produced while that handshake advances.
type TlsHelloReselection struct {
	mu            sync.Mutex
	commitment    HelloCommitment
	hasCommitment bool
	selectedGroup string
	requested     bool
	reselected    bool
	terminated    bool
	prefix        string
	digests       []string
	stats         ReselectionStats
}

// NewTlsHelloReselection builds an empty handshake context.
func NewTlsHelloReselection() *TlsHelloReselection {
	return &TlsHelloReselection{}
}

// AcceptFirstHello validates and records the commitment of the first hello.
func (t *TlsHelloReselection) AcceptFirstHello(hello HelloCommitment) error {
	return errNotImplemented
}

// RequestSecondHello records the key share group the server asks the peer to
// reselect. Only one such request is allowed per handshake.
func (t *TlsHelloReselection) RequestSecondHello(group string) error {
	return errNotImplemented
}

// AcceptSecondHello checks the second greeting against the recorded
// commitment and, when it matches, moves the transcript to the reselection
// prefix.
func (t *TlsHelloReselection) AcceptSecondHello(hello SecondHello) error {
	return errNotImplemented
}

// Commitment returns a copy of the recorded first hello commitment.
func (t *TlsHelloReselection) Commitment() (HelloCommitment, bool) {
	return HelloCommitment{}, false
}

// SelectedGroup returns the group requested for the second hello.
func (t *TlsHelloReselection) SelectedGroup() (string, bool) {
	return "", false
}

// Transcript returns the transcript currently in effect.
func (t *TlsHelloReselection) Transcript() TranscriptState {
	return TranscriptState{}
}

// Reselected reports whether a second hello was accepted.
func (t *TlsHelloReselection) Reselected() bool {
	return false
}

// Terminated reports whether the handshake was closed because of a violation.
func (t *TlsHelloReselection) Terminated() bool {
	return false
}

// Stats returns the greeting counters.
func (t *TlsHelloReselection) Stats() ReselectionStats {
	return ReselectionStats{}
}

// Snapshot exports the commitment, transcript and counters.
func (t *TlsHelloReselection) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole handshake context from a snapshot.
func (t *TlsHelloReselection) Restore(data []byte) error {
	return errNotImplemented
}
