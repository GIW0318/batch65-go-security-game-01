package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
)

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

// snapshotMagic and snapshotVersion identify the serialized form of a
// handshake snapshot produced by this package.
const (
	snapshotMagic   = "gsb/batch65-go-safety-net-01/tls-hello-reselection"
	snapshotVersion = 1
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

// isBlank reports whether value is empty or only whitespace.
func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

// validFirstHello enforces the non-empty commitment contract of the first
// greeting, including every entry of the protocol list.
func validFirstHello(hello HelloCommitment) bool {
	if isBlank(hello.ServerName) || len(hello.Protocols) == 0 ||
		isBlank(hello.Group) || isBlank(hello.Random) || isBlank(hello.Credential) {
		return false
	}
	for _, protocol := range hello.Protocols {
		if isBlank(protocol) {
			return false
		}
	}
	return true
}

// cloneStrings returns an independent copy of a string slice so later mutation
// of the caller's backing array cannot touch recorded state.
func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

// cloneCommitment returns a copy of the commitment with its protocol list
// detached from the caller's slice.
func cloneCommitment(commitment HelloCommitment) HelloCommitment {
	commitment.Protocols = cloneStrings(commitment.Protocols)
	return commitment
}

// transcriptDigestInput is the canonical hashed input for one transcript
// step. The previous digest chains the reselection step onto the hello
// transcript.
type transcriptDigestInput struct {
	Prefix     string   `json:"prefix"`
	PrevDigest string   `json:"prev_digest,omitempty"`
	ServerName string   `json:"server_name"`
	Protocols  []string `json:"protocols"`
	Group      string   `json:"group"`
	Random     string   `json:"random"`
	Credential string   `json:"credential"`
}

// computeTranscriptDigest derives the deterministic SHA-256 digest for a
// transcript step. Every committed promise is part of the input, so dropping
// or changing a protocol name changes the digest.
func computeTranscriptDigest(prefix, previousDigest, serverName string, protocols []string, group, random, credential string) string {
	payload := transcriptDigestInput{
		Prefix:     prefix,
		PrevDigest: previousDigest,
		ServerName: serverName,
		Protocols:  protocols,
		Group:      group,
		Random:     random,
		Credential: credential,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		// The input only contains strings and string slices, which JSON never
		// fails to encode.
		panic(err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// latestDigest returns the most recent transcript digest, or "" when no
// greeting has been accepted yet.
func (t *TlsHelloReselection) latestDigest() string {
	if len(t.digests) == 0 {
		return ""
	}
	return t.digests[len(t.digests)-1]
}

// failClosed marks the handshake as terminated and accounts for the
// termination. The caller must hold t.mu. Termination is monotonic: once set,
// every later entry point rejects with ErrHandshakeClosed.
func (t *TlsHelloReselection) failClosed() {
	t.terminated = true
	t.stats.Terminated++
}

// AcceptFirstHello validates and records the commitment of the first hello.
func (t *TlsHelloReselection) AcceptFirstHello(hello HelloCommitment) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.terminated {
		return ErrHandshakeClosed
	}
	if t.hasCommitment {
		return ErrDuplicateHello
	}
	if !validFirstHello(hello) {
		return ErrInvalidHello
	}

	t.commitment = cloneCommitment(hello)
	t.hasCommitment = true
	t.selectedGroup = ""
	t.requested = false
	t.reselected = false
	t.prefix = TranscriptPrefixHello
	t.digests = []string{
		computeTranscriptDigest(TranscriptPrefixHello, "",
			hello.ServerName, hello.Protocols, hello.Group, hello.Random, hello.Credential),
	}
	t.stats.FirstHellos++
	return nil
}

// RequestSecondHello records the key share group the server asks the peer to
// reselect. Only one such request is allowed per handshake.
func (t *TlsHelloReselection) RequestSecondHello(group string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.terminated {
		return ErrHandshakeClosed
	}
	if !t.hasCommitment {
		return ErrNoFirstHello
	}
	if t.requested {
		t.failClosed()
		return ErrSecondHelloNotAllowed
	}
	if isBlank(group) || group == t.commitment.Group {
		return ErrInvalidHello
	}

	t.selectedGroup = group
	t.requested = true
	t.stats.Requests++
	return nil
}

// AcceptSecondHello checks the second greeting against the recorded
// commitment and, when it matches, moves the transcript to the reselection
// prefix. All commitment checks finish before any state or counter advances,
// so a rejection leaves the handshake with no partial update.
func (t *TlsHelloReselection) AcceptSecondHello(hello SecondHello) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.terminated {
		return ErrHandshakeClosed
	}
	if !t.hasCommitment || !t.requested {
		t.failClosed()
		return ErrSecondHelloNotAllowed
	}
	if t.reselected {
		t.failClosed()
		return ErrSecondHelloNotAllowed
	}

	committed := t.commitment

	// Promise comparison: only the key share group may move to the requested
	// value. Server name, the full ordered protocol list and random must be
	// identical, with no missing field.
	if hello.ServerName != committed.ServerName ||
		hello.Random != committed.Random ||
		!reflect.DeepEqual(hello.Protocols, committed.Protocols) {
		t.failClosed()
		return ErrCommitmentChanged
	}

	// The credential must be echoed verbatim.
	if hello.Credential != committed.Credential {
		t.failClosed()
		return ErrCredentialMismatch
	}

	// The selected group must be exactly the group the server requested.
	if hello.SelectedGroup != t.selectedGroup {
		t.failClosed()
		return ErrCommitmentChanged
	}

	// Every check passed: advance the transcript sequence and counters in
	// one step.
	digest := computeTranscriptDigest(
		TranscriptPrefixReselection, t.latestDigest(),
		hello.ServerName, hello.Protocols, hello.SelectedGroup,
		hello.Random, hello.Credential,
	)
	t.prefix = TranscriptPrefixReselection
	t.digests = append(t.digests, digest)
	t.reselected = true
	t.stats.SecondHellos++
	return nil
}

// Commitment returns a copy of the recorded first hello commitment.
func (t *TlsHelloReselection) Commitment() (HelloCommitment, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.hasCommitment {
		return HelloCommitment{}, false
	}
	return cloneCommitment(t.commitment), true
}

// SelectedGroup returns the group requested for the second hello.
func (t *TlsHelloReselection) SelectedGroup() (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.selectedGroup, t.requested
}

// Transcript returns the transcript currently in effect.
func (t *TlsHelloReselection) Transcript() TranscriptState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return TranscriptState{
		Prefix:     t.prefix,
		Digest:     t.latestDigest(),
		Messages:   len(t.digests),
		Reselected: t.reselected,
	}
}

// Reselected reports whether a second hello was accepted.
func (t *TlsHelloReselection) Reselected() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.reselected
}

// Terminated reports whether the handshake was closed because of a violation.
func (t *TlsHelloReselection) Terminated() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.terminated
}

// Stats returns the greeting counters.
func (t *TlsHelloReselection) Stats() ReselectionStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stats
}

// snapshotEnvelope is the versioned, self-describing serialized form of the
// handshake state.
type snapshotEnvelope struct {
	Magic         string           `json:"magic"`
	Version       int              `json:"version"`
	Commitment    HelloCommitment  `json:"commitment"`
	HasCommitment bool             `json:"has_commitment"`
	SelectedGroup string           `json:"selected_group"`
	Requested     bool             `json:"requested"`
	Reselected    bool             `json:"reselected"`
	Terminated    bool             `json:"terminated"`
	Prefix        string           `json:"prefix"`
	Digests       []string         `json:"digests"`
	Stats         ReselectionStats `json:"stats"`
}

// Snapshot exports the commitment, selected group, transcript prefix and
// digest sequence, termination flag and counters.
func (t *TlsHelloReselection) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	envelope := snapshotEnvelope{
		Magic:         snapshotMagic,
		Version:       snapshotVersion,
		Commitment:    cloneCommitment(t.commitment),
		HasCommitment: t.hasCommitment,
		SelectedGroup: t.selectedGroup,
		Requested:     t.requested,
		Reselected:    t.reselected,
		Terminated:    t.terminated,
		Prefix:        t.prefix,
		Digests:       cloneStrings(t.digests),
		Stats:         t.stats,
	}
	data, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole handshake context from a snapshot. An empty or
// unrecognized payload is rejected with ErrBadSnapshot and the current context
// is left unchanged.
func (t *TlsHelloReselection) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if envelope.HasCommitment {
		if !validFirstHello(envelope.Commitment) {
			return ErrBadSnapshot
		}
		if envelope.Prefix != TranscriptPrefixHello && envelope.Prefix != TranscriptPrefixReselection {
			return ErrBadSnapshot
		}
		if len(envelope.Digests) == 0 {
			return ErrBadSnapshot
		}
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.commitment = cloneCommitment(envelope.Commitment)
	t.hasCommitment = envelope.HasCommitment
	t.selectedGroup = envelope.SelectedGroup
	t.requested = envelope.Requested
	t.reselected = envelope.Reselected
	t.terminated = envelope.Terminated
	t.prefix = envelope.Prefix
	t.digests = cloneStrings(envelope.Digests)
	t.stats = envelope.Stats
	return nil
}
