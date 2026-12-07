package task

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Errors reported while managing pre-sessions, form tokens and rotations.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrPreSessionExists     = errors.New("pre-session already exists")
	ErrPreSessionUnknown    = errors.New("pre-session unknown")
	ErrAlreadyAuthenticated = errors.New("pre-session already authenticated")
	ErrDestinationMismatch  = errors.New("token destination mismatch")
	ErrTokenSuperseded      = errors.New("token superseded")
	ErrTokenUsed            = errors.New("token already used")
	ErrTokenExpired         = errors.New("token expired")
	ErrTokenInvalid         = errors.New("token invalid")
	ErrNoConsumedToken      = errors.New("no consumed token")
	ErrBadSnapshot          = errors.New("malformed login token snapshot")
)

const loginTokenSnapshotVersion = "gsb/batch65-go-safety-auth-16/login-token/v1"

// LoginTokenConfig bounds token lifetime and the number of tokens kept for one
// pre-session. A non-positive TokenTTL means tokens never expire.
type LoginTokenConfig struct {
	TokenTTL               time.Duration
	MaxTokensPerPreSession int
}

// FormToken is one anti-forgery token bound to a pre-session and destination.
type FormToken struct {
	Value        string
	PreSessionID string
	Destination  string
	Generation   int
	IssuedAt     time.Time
	ExpiresAt    time.Time
	Used         bool
}

// SubmitResult reports the outcome of one token submission.
type SubmitResult struct {
	Accepted     bool
	PreSessionID string
	Destination  string
	Generation   int
}

// SessionState is the current view of one pre-session.
type SessionState struct {
	PreSessionID  string
	Generation    int
	Authenticated bool
	Active        bool
	Token         FormToken
}

// TokenStats reports pre-session, token and rotation counters.
type TokenStats struct {
	PreSessions   int
	Authenticated int
	IssuedTokens  int
	UsedTokens    int
	Rotations     int
}

type tokenRecord struct {
	Value       string
	Destination string
	Generation  int
	IssuedAt    time.Time
	ExpiresAt   time.Time
	Used        bool
}

type preSession struct {
	id                      string
	generation              int
	authenticated           bool
	currentToken            string
	sequence                int
	consumed                bool
	lastConsumedDestination string
	tokens                  map[string]*tokenRecord
}

// LoginFormToken owns pre-sessions and the form tokens bound to them.
type LoginFormToken struct {
	cfg LoginTokenConfig
	now time.Time
	mu  sync.Mutex

	sessions     map[string]*preSession
	seenIDs      map[string]struct{}
	issuedTokens int
	usedTokens   int
	rotations    int
}

// NewLoginFormToken builds an empty guard with the given configuration.
func NewLoginFormToken(cfg LoginTokenConfig) *LoginFormToken {
	return &LoginFormToken{
		cfg:      cfg,
		sessions: make(map[string]*preSession),
		seenIDs:  make(map[string]struct{}),
	}
}

// Config returns the configuration the guard was built with.
func (g *LoginFormToken) Config() LoginTokenConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetNow moves the module clock used for issuance and expiry decisions.
func (g *LoginFormToken) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// StartPreSession registers one pre-session identifier.
func (g *LoginFormToken) StartPreSession(preSessionID string) error {
	if strings.TrimSpace(preSessionID) == "" {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureMaps()
	if _, exists := g.seenIDs[preSessionID]; exists {
		return ErrPreSessionExists
	}
	g.seenIDs[preSessionID] = struct{}{}
	g.sessions[preSessionID] = &preSession{
		id:         preSessionID,
		generation: 1,
		tokens:     make(map[string]*tokenRecord),
	}
	return nil
}

// IssueToken issues a fresh form token for a pre-session and destination.
func (g *LoginFormToken) IssueToken(preSessionID, destination string) (FormToken, error) {
	if strings.TrimSpace(destination) == "" {
		return FormToken{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	ps, ok := g.sessions[preSessionID]
	if !ok {
		return FormToken{}, ErrPreSessionUnknown
	}

	ps.sequence++
	value := deriveTokenValue(preSessionID, destination, ps.generation, ps.sequence)
	expiresAt := time.Time{}
	if g.cfg.TokenTTL > 0 {
		expiresAt = g.now.Add(g.cfg.TokenTTL)
	}

	record := &tokenRecord{
		Value:       value,
		Destination: destination,
		Generation:  ps.generation,
		IssuedAt:    g.now,
		ExpiresAt:   expiresAt,
	}
	ps.tokens[value] = record
	ps.currentToken = value
	g.issuedTokens++

	return formTokenFromRecord(ps, record), nil
}

// SubmitToken checks and consumes one form token.
func (g *LoginFormToken) SubmitToken(token FormToken) (SubmitResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	ps, ok := g.sessions[token.PreSessionID]
	if !ok {
		return SubmitResult{}, ErrPreSessionUnknown
	}

	record, ok := ps.tokens[token.Value]
	if !ok {
		return SubmitResult{}, ErrTokenInvalid
	}
	if token.Generation != ps.generation || record.Generation != ps.generation {
		return SubmitResult{}, ErrTokenInvalid
	}
	if token.Destination != record.Destination {
		return SubmitResult{}, ErrDestinationMismatch
	}
	if record.Value != ps.currentToken {
		return SubmitResult{}, ErrTokenSuperseded
	}
	if record.Used {
		return SubmitResult{}, ErrTokenUsed
	}
	if !record.ExpiresAt.IsZero() && g.now.After(record.ExpiresAt) {
		return SubmitResult{}, ErrTokenExpired
	}

	record.Used = true
	ps.consumed = true
	ps.lastConsumedDestination = record.Destination
	g.usedTokens++

	return SubmitResult{
		Accepted:     true,
		PreSessionID: ps.id,
		Destination:  record.Destination,
		Generation:   ps.generation,
	}, nil
}

// Authenticate promotes a pre-session that already consumed a token and
// rotates it into a new generation carrying a fresh token.
func (g *LoginFormToken) Authenticate(preSessionID string) (SessionState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	ps, ok := g.sessions[preSessionID]
	if !ok {
		return SessionState{}, ErrPreSessionUnknown
	}
	if ps.authenticated {
		return SessionState{}, ErrAlreadyAuthenticated
	}
	if !ps.consumed {
		return SessionState{}, ErrNoConsumedToken
	}

	newGeneration := ps.generation + 1
	newID := g.deriveRotatedID(ps.id, newGeneration)
	destination := ps.lastConsumedDestination
	value := deriveTokenValue(newID, destination, newGeneration, 1)
	expiresAt := time.Time{}
	if g.cfg.TokenTTL > 0 {
		expiresAt = g.now.Add(g.cfg.TokenTTL)
	}
	fresh := &tokenRecord{
		Value:       value,
		Destination: destination,
		Generation:  newGeneration,
		IssuedAt:    g.now,
		ExpiresAt:   expiresAt,
	}
	next := &preSession{
		id:            newID,
		generation:    newGeneration,
		authenticated: true,
		currentToken:  value,
		sequence:      1,
		tokens:        map[string]*tokenRecord{value: fresh},
	}

	delete(g.sessions, ps.id)
	g.sessions[newID] = next
	g.seenIDs[newID] = struct{}{}
	g.issuedTokens++
	g.rotations++

	return sessionState(next), nil
}

// Lookup returns the current state of an active pre-session.
func (g *LoginFormToken) Lookup(preSessionID string) (SessionState, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	ps, ok := g.sessions[preSessionID]
	if !ok {
		return SessionState{}, false
	}
	return sessionState(ps), true
}

// RevokePreSession invalidates one active pre-session.
func (g *LoginFormToken) RevokePreSession(preSessionID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.sessions[preSessionID]; !ok {
		return ErrPreSessionUnknown
	}
	delete(g.sessions, preSessionID)
	return nil
}

// Stats reports pre-session, token and rotation counters.
func (g *LoginFormToken) Stats() TokenStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := TokenStats{
		PreSessions:  len(g.sessions),
		IssuedTokens: g.issuedTokens,
		UsedTokens:   g.usedTokens,
		Rotations:    g.rotations,
	}
	for _, ps := range g.sessions {
		if ps.authenticated {
			stats.Authenticated++
		}
	}
	return stats
}

type loginTokenSnapshot struct {
	Version      string               `json:"version"`
	Config       *LoginTokenConfig    `json:"config"`
	Now          *time.Time           `json:"now"`
	SeenIDs      []string             `json:"seen_ids"`
	Sessions     []snapshotPreSession `json:"sessions"`
	IssuedTokens int                  `json:"issued_tokens"`
	UsedTokens   int                  `json:"used_tokens"`
	Rotations    int                  `json:"rotations"`
}

type snapshotPreSession struct {
	PreSessionID            string          `json:"pre_session_id"`
	Generation              int             `json:"generation"`
	Authenticated           bool            `json:"authenticated"`
	CurrentToken            string          `json:"current_token"`
	Sequence                int             `json:"sequence"`
	Consumed                bool            `json:"consumed"`
	LastConsumedDestination string          `json:"last_consumed_destination"`
	Tokens                  []snapshotToken `json:"tokens"`
}

type snapshotToken struct {
	Value       string    `json:"value"`
	Destination string    `json:"destination"`
	Generation  int       `json:"generation"`
	IssuedAt    time.Time `json:"issued_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	Used        bool      `json:"used"`
}

// Snapshot exports pre-sessions, tokens, counters and the module clock.
func (g *LoginFormToken) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	cfg := g.cfg
	now := g.now
	seenIDs := make([]string, 0, len(g.seenIDs))
	for id := range g.seenIDs {
		seenIDs = append(seenIDs, id)
	}
	sort.Strings(seenIDs)

	sessionIDs := make([]string, 0, len(g.sessions))
	for id := range g.sessions {
		sessionIDs = append(sessionIDs, id)
	}
	sort.Strings(sessionIDs)

	payload := loginTokenSnapshot{
		Version:      loginTokenSnapshotVersion,
		Config:       &cfg,
		Now:          &now,
		SeenIDs:      seenIDs,
		Sessions:     make([]snapshotPreSession, 0, len(sessionIDs)),
		IssuedTokens: g.issuedTokens,
		UsedTokens:   g.usedTokens,
		Rotations:    g.rotations,
	}
	for _, id := range sessionIDs {
		ps := g.sessions[id]
		tokenValues := make([]string, 0, len(ps.tokens))
		for value := range ps.tokens {
			tokenValues = append(tokenValues, value)
		}
		sort.Strings(tokenValues)
		tokens := make([]snapshotToken, 0, len(tokenValues))
		for _, value := range tokenValues {
			record := ps.tokens[value]
			tokens = append(tokens, snapshotToken{
				Value:       record.Value,
				Destination: record.Destination,
				Generation:  record.Generation,
				IssuedAt:    record.IssuedAt,
				ExpiresAt:   record.ExpiresAt,
				Used:        record.Used,
			})
		}
		payload.Sessions = append(payload.Sessions, snapshotPreSession{
			PreSessionID:            ps.id,
			Generation:              ps.generation,
			Authenticated:           ps.authenticated,
			CurrentToken:            ps.currentToken,
			Sequence:                ps.sequence,
			Consumed:                ps.consumed,
			LastConsumedDestination: ps.lastConsumedDestination,
			Tokens:                  tokens,
		})
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole guard state from a snapshot.
func (g *LoginFormToken) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload loginTokenSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != loginTokenSnapshotVersion || payload.Config == nil || payload.Now == nil ||
		payload.SeenIDs == nil || payload.Sessions == nil {
		return ErrBadSnapshot
	}
	if payload.IssuedTokens < 0 || payload.UsedTokens < 0 || payload.UsedTokens > payload.IssuedTokens ||
		payload.Rotations < 0 {
		return ErrBadSnapshot
	}

	seen := make(map[string]struct{}, len(payload.SeenIDs))
	for _, id := range payload.SeenIDs {
		if strings.TrimSpace(id) == "" {
			return ErrBadSnapshot
		}
		if _, exists := seen[id]; exists {
			return ErrBadSnapshot
		}
		seen[id] = struct{}{}
	}

	sessions := make(map[string]*preSession, len(payload.Sessions))
	tokenValues := make(map[string]struct{})
	for _, snapshot := range payload.Sessions {
		if strings.TrimSpace(snapshot.PreSessionID) == "" || snapshot.Generation < 1 ||
			snapshot.Sequence < 0 {
			return ErrBadSnapshot
		}
		if _, exists := sessions[snapshot.PreSessionID]; exists {
			return ErrBadSnapshot
		}
		if _, exists := seen[snapshot.PreSessionID]; !exists {
			return ErrBadSnapshot
		}
		if snapshot.Tokens == nil {
			return ErrBadSnapshot
		}

		ps := &preSession{
			id:                      snapshot.PreSessionID,
			generation:              snapshot.Generation,
			authenticated:           snapshot.Authenticated,
			currentToken:            snapshot.CurrentToken,
			sequence:                snapshot.Sequence,
			consumed:                snapshot.Consumed,
			lastConsumedDestination: snapshot.LastConsumedDestination,
			tokens:                  make(map[string]*tokenRecord, len(snapshot.Tokens)),
		}
		usedInSession := 0
		for _, token := range snapshot.Tokens {
			if strings.TrimSpace(token.Value) == "" || strings.TrimSpace(token.Destination) == "" ||
				token.Generation != ps.generation {
				return ErrBadSnapshot
			}
			if _, exists := tokenValues[token.Value]; exists {
				return ErrBadSnapshot
			}
			tokenValues[token.Value] = struct{}{}
			if _, exists := ps.tokens[token.Value]; exists {
				return ErrBadSnapshot
			}
			record := &tokenRecord{
				Value:       token.Value,
				Destination: token.Destination,
				Generation:  token.Generation,
				IssuedAt:    token.IssuedAt,
				ExpiresAt:   token.ExpiresAt,
				Used:        token.Used,
			}
			if record.Used {
				usedInSession++
			}
			ps.tokens[record.Value] = record
		}
		if ps.currentToken != "" {
			if _, exists := ps.tokens[ps.currentToken]; !exists {
				return ErrBadSnapshot
			}
		} else if len(ps.tokens) != 0 {
			return ErrBadSnapshot
		}
		if ps.sequence < len(ps.tokens) {
			return ErrBadSnapshot
		}
		if ps.consumed != (usedInSession > 0) {
			return ErrBadSnapshot
		}
		if ps.consumed {
			destinationFound := false
			for _, record := range ps.tokens {
				if record.Used && record.Destination == ps.lastConsumedDestination {
					destinationFound = true
					break
				}
			}
			if !destinationFound {
				return ErrBadSnapshot
			}
		} else if ps.lastConsumedDestination != "" {
			return ErrBadSnapshot
		}
		sessions[ps.id] = ps
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = *payload.Config
	g.now = *payload.Now
	g.seenIDs = seen
	g.sessions = sessions
	g.issuedTokens = payload.IssuedTokens
	g.usedTokens = payload.UsedTokens
	g.rotations = payload.Rotations
	return nil
}

func (g *LoginFormToken) ensureMaps() {
	if g.sessions == nil {
		g.sessions = make(map[string]*preSession)
	}
	if g.seenIDs == nil {
		g.seenIDs = make(map[string]struct{})
	}
}

func (g *LoginFormToken) deriveRotatedID(oldID string, generation int) string {
	for attempt := 0; ; attempt++ {
		parts := []string{"rotate", oldID, strconv.Itoa(generation), strconv.Itoa(attempt)}
		candidate := "ps-rot-" + digestParts(parts...)[:32]
		if _, exists := g.seenIDs[candidate]; !exists {
			return candidate
		}
	}
}

func deriveTokenValue(preSessionID, destination string, generation, sequence int) string {
	parts := []string{
		"token",
		strconv.Itoa(generation),
		strconv.Itoa(sequence),
		preSessionID,
		destination,
	}
	return "ft_" + digestParts(parts...)
}

func digestParts(parts ...string) string {
	h := sha256.New()
	var size [8]byte
	for _, part := range parts {
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		h.Write(size[:])
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func formTokenFromRecord(ps *preSession, record *tokenRecord) FormToken {
	return FormToken{
		Value:        record.Value,
		PreSessionID: ps.id,
		Destination:  record.Destination,
		Generation:   record.Generation,
		IssuedAt:     record.IssuedAt,
		ExpiresAt:    record.ExpiresAt,
		Used:         record.Used,
	}
}

func sessionState(ps *preSession) SessionState {
	state := SessionState{
		PreSessionID:  ps.id,
		Generation:    ps.generation,
		Authenticated: ps.authenticated,
		Active:        true,
	}
	if record, ok := ps.tokens[ps.currentToken]; ok {
		state.Token = formTokenFromRecord(ps, record)
	}
	return state
}
