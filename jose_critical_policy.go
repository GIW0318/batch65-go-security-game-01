package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

// Errors reported while parsing and evaluating a protected header.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrBadHeader           = errors.New("malformed protected header")
	ErrDuplicateParam      = errors.New("duplicate header parameter")
	ErrBadCritical         = errors.New("malformed critical list")
	ErrHeaderBudget        = errors.New("header exceeds budget")
	ErrCriticalUnsupported = errors.New("critical extension not implemented")
	ErrCriticalUnused      = errors.New("critical extension not applied")
	ErrBadSnapshot         = errors.New("malformed policy snapshot")
)

const snapshotVersion = 1

// JoseConfig carries the protected header size budget. A non-positive value
// means no budget.
type JoseConfig struct {
	MaxHeaderBytes int
}

// ProtectedHeader is a parsed protected header.
type ProtectedHeader struct {
	Params   map[string]json.RawMessage
	Critical []string
	Raw      []byte
}

// PolicyDecision is the outcome of evaluating one protected header.
type PolicyDecision struct {
	Accepted bool
	Critical []string
	Ignored  []string
}

// PolicyStats reports parse, accept, reject and usage counters.
type PolicyStats struct {
	Parsed   int
	Accepted int
	Rejected int
	Unused   int
	Pending  int
}

// snapshotFormat is the on-disk representation of a policy snapshot. Pending
// confirmation marks are deliberately not part of the snapshot.
type snapshotFormat struct {
	Version     int         `json:"version"`
	Config      JoseConfig  `json:"config"`
	Implemented []string    `json:"implemented"`
	Stats       PolicyStats `json:"stats"`
}

// JoseCriticalPolicy owns the implemented extension set and the pending
// confirmation marks of evaluated headers.
type JoseCriticalPolicy struct {
	cfg         JoseConfig
	implemented map[string]bool
	pending     map[string]PolicyDecision
	parsed      int
	accepted    int
	rejected    int
	unused      int
	mu          sync.Mutex
}

// NewJoseCriticalPolicy builds an empty policy with the given budget.
func NewJoseCriticalPolicy(cfg JoseConfig) *JoseCriticalPolicy {
	return &JoseCriticalPolicy{
		cfg:         cfg,
		implemented: map[string]bool{},
		pending:     map[string]PolicyDecision{},
	}
}

// Config returns the budget the policy was built with.
func (p *JoseCriticalPolicy) Config() JoseConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// SetImplemented replaces the extension names this end understands.
func (p *JoseCriticalPolicy) SetImplemented(exts []string) error {
	next := make(map[string]bool, len(exts))
	for _, ext := range exts {
		if strings.TrimSpace(ext) == "" {
			return ErrInvalidRequest
		}
		if next[ext] {
			return ErrInvalidRequest
		}
		next[ext] = true
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.implemented = next
	return nil
}

// Implemented returns the understood extension names in ascending order.
func (p *JoseCriticalPolicy) Implemented() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	names := make([]string, 0, len(p.implemented))
	for name := range p.implemented {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ParseHeader parses one protected header object.
func (p *JoseCriticalPolicy) ParseHeader(raw []byte) (ProtectedHeader, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cfg.MaxHeaderBytes > 0 && len(raw) > p.cfg.MaxHeaderBytes {
		p.rejected++
		return ProtectedHeader{}, ErrHeaderBudget
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		p.rejected++
		return ProtectedHeader{}, ErrBadHeader
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	first, err := dec.Token()
	if err != nil {
		p.rejected++
		return ProtectedHeader{}, ErrBadHeader
	}
	delim, ok := first.(json.Delim)
	if !ok || delim != '{' {
		p.rejected++
		return ProtectedHeader{}, ErrBadHeader
	}

	params := make(map[string]json.RawMessage)
	var critRaw json.RawMessage
	haveCrit := false
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			p.rejected++
			return ProtectedHeader{}, ErrBadHeader
		}
		key, ok := keyToken.(string)
		if !ok {
			p.rejected++
			return ProtectedHeader{}, ErrBadHeader
		}
		if _, exists := params[key]; exists {
			p.rejected++
			return ProtectedHeader{}, ErrDuplicateParam
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			p.rejected++
			return ProtectedHeader{}, ErrBadHeader
		}
		params[key] = value
		if key == "crit" {
			haveCrit = true
			critRaw = value
		}
	}

	closeToken, err := dec.Token()
	if err != nil || closeToken != json.Delim('}') {
		p.rejected++
		return ProtectedHeader{}, ErrBadHeader
	}
	if token, err := dec.Token(); err != io.EOF {
		_ = token
		p.rejected++
		return ProtectedHeader{}, ErrBadHeader
	}

	var critical []string
	if haveCrit {
		trimmed := bytes.TrimSpace(critRaw)
		if string(trimmed) == "null" {
			p.rejected++
			return ProtectedHeader{}, ErrBadCritical
		}
		if err := json.Unmarshal(trimmed, &critical); err != nil {
			p.rejected++
			return ProtectedHeader{}, ErrBadCritical
		}
		seen := make(map[string]bool, len(critical))
		for _, item := range critical {
			if item == "" || seen[item] {
				p.rejected++
				return ProtectedHeader{}, ErrBadCritical
			}
			seen[item] = true
		}
		if len(critical) == 0 {
			critical = nil
		}
	}

	header := ProtectedHeader{
		Params:   params,
		Critical: critical,
		Raw:      append([]byte(nil), raw...),
	}
	p.parsed++
	return header, nil
}

// Evaluate checks the critical list against the implemented set.
func (p *JoseCriticalPolicy) Evaluate(h ProtectedHeader) (PolicyDecision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	criticalSet := make(map[string]bool, len(h.Critical))
	for _, name := range h.Critical {
		if !p.implemented[name] {
			p.rejected++
			return PolicyDecision{}, ErrCriticalUnsupported
		}
		if _, exists := h.Params[name]; !exists {
			p.rejected++
			return PolicyDecision{}, ErrCriticalUnsupported
		}
		criticalSet[name] = true
	}

	if raw, exists := h.Params["b64"]; exists && string(bytes.TrimSpace(raw)) == "false" && !criticalSet["b64"] {
		p.rejected++
		return PolicyDecision{}, ErrCriticalUnsupported
	}

	ignored := make([]string, 0)
	for name := range h.Params {
		if name == "crit" || criticalSet[name] || p.implemented[name] {
			continue
		}
		ignored = append(ignored, name)
	}
	sort.Strings(ignored)

	decision := PolicyDecision{
		Accepted: true,
		Critical: append([]string(nil), h.Critical...),
		Ignored:  ignored,
	}
	p.pending[string(h.Raw)] = decision
	return decision, nil
}

// ConfirmApplied records which critical extensions really took part in
// processing.
func (p *JoseCriticalPolicy) ConfirmApplied(h ProtectedHeader, applied []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	key := string(h.Raw)
	decision, pending := p.pending[key]
	if !pending {
		p.rejected++
		p.unused++
		return ErrCriticalUnused
	}

	appliedSet := make(map[string]bool, len(applied))
	for _, name := range applied {
		appliedSet[name] = true
	}
	for _, name := range decision.Critical {
		if !appliedSet[name] {
			delete(p.pending, key)
			p.rejected++
			p.unused++
			return ErrCriticalUnused
		}
	}

	delete(p.pending, key)
	p.accepted++
	return nil
}

// Validate runs parsing, evaluation and confirmation in one call.
func (p *JoseCriticalPolicy) Validate(raw []byte, applied []string) (PolicyDecision, error) {
	header, err := p.ParseHeader(raw)
	if err != nil {
		return PolicyDecision{}, err
	}
	decision, err := p.Evaluate(header)
	if err != nil {
		return PolicyDecision{}, err
	}
	if err := p.ConfirmApplied(header, applied); err != nil {
		return PolicyDecision{}, err
	}
	return decision, nil
}

// Stats reports policy counters.
func (p *JoseCriticalPolicy) Stats() PolicyStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PolicyStats{
		Parsed:   p.parsed,
		Accepted: p.accepted,
		Rejected: p.rejected,
		Unused:   p.unused,
		Pending:  len(p.pending),
	}
}

// Snapshot exports the implemented set, config and counters.
func (p *JoseCriticalPolicy) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	implemented := make([]string, 0, len(p.implemented))
	for name := range p.implemented {
		implemented = append(implemented, name)
	}
	sort.Strings(implemented)

	snap := snapshotFormat{
		Version:     snapshotVersion,
		Config:      p.cfg,
		Implemented: implemented,
		Stats: PolicyStats{
			Parsed:   p.parsed,
			Accepted: p.accepted,
			Rejected: p.rejected,
			Unused:   p.unused,
		},
	}
	return json.Marshal(snap)
}

// Restore replaces the implemented set, config and counters.
func (p *JoseCriticalPolicy) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotFormat
	if err := json.Unmarshal(data, &snap); err != nil || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	implemented := make(map[string]bool, len(snap.Implemented))
	for _, name := range snap.Implemented {
		implemented[name] = true
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = snap.Config
	p.implemented = implemented
	p.parsed = snap.Stats.Parsed
	p.accepted = snap.Stats.Accepted
	p.rejected = snap.Stats.Rejected
	p.unused = snap.Stats.Unused
	p.pending = map[string]PolicyDecision{}
	return nil
}
