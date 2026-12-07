package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Errors reported while registering redirect records and binding them to
// intercepted connections.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrRecordExists   = errors.New("redirect record already exists")
	ErrRecordNotFound = errors.New("redirect record not found")
	ErrRecordBudget   = errors.New("redirect record budget exhausted")
	ErrRecordMissing  = errors.New("redirect record missing")
	ErrRecordRetired  = errors.New("redirect record retired")
	ErrRecordConsumed = errors.New("redirect record consumed")
	ErrRecordBound    = errors.New("redirect record already bound")
	ErrAlreadyBound   = errors.New("connection already bound")
	ErrMarkMismatch   = errors.New("connection mark mismatch")
	ErrNoBinding      = errors.New("connection has no binding")
	ErrStaleBinding   = errors.New("binding no longer matches redirect record")
	ErrBadSnapshot    = errors.New("malformed binding snapshot")
)

// BindingConfig carries the bound on registered redirect records. A
// non-positive value means no bound.
type BindingConfig struct {
	MaxRecords int
}

// DestinationRecord is one local redirect entry: the connection mark observed
// by the interceptor and the original destination the connection asked for.
type DestinationRecord struct {
	RecordID   string
	Mark       string
	Address    string
	Port       int
	Generation int
	BoundConn  string
	Consumed   bool
	Retired    bool
}

// TakeoverRequest is what the proxy knows when it takes over a connection. The
// header fields are recorded for diagnostics only and never select a target.
type TakeoverRequest struct {
	ConnID     string
	RecordID   string
	Mark       string
	HeaderHost string
	HeaderPort int
}

// Binding is one redirect record attached to one connection.
type Binding struct {
	ConnID     string
	RecordID   string
	Address    string
	Port       int
	Generation int
	BoundAt    time.Time
}

// Target is the forwarding destination handed to the connection handler.
type Target struct {
	Address    string
	Port       int
	Generation int
}

// BindingStats reports record and binding occupancy plus rejection counts.
type BindingStats struct {
	Records           int
	ActiveBindings    int
	ConsumedRecords   int
	RetiredRecords    int
	RejectedTakeovers int
}

// OriginalDestinationBinding owns redirect records, connection marks and the
// bindings that let a connection forward to its recorded original destination.
//
// Every mutation runs under mu. A takeover claims the record ownership and
// installs the connection binding inside one critical section, so a record can
// never be taken by two connections and an established target can never be
// silently replaced at runtime.
type OriginalDestinationBinding struct {
	cfg               BindingConfig
	now               time.Time
	mu                sync.Mutex
	records           map[string]*DestinationRecord
	bindings          map[string]Binding
	rejectedTakeovers int
}

// odbSnapshotMagic identifies snapshots written by this implementation.
const odbSnapshotMagic = "gsb/batch65-go-safety-net-06/original-destination-binding"

// odbSnapshotVersion is the snapshot schema version accepted by Restore.
const odbSnapshotVersion = 1

// odbSnapshot is the self-describing JSON representation of the whole table.
type odbSnapshot struct {
	Magic             string                        `json:"magic"`
	Version           int                           `json:"version"`
	Config            BindingConfig                 `json:"config"`
	RejectedTakeovers int                           `json:"rejected_takeovers"`
	Records           map[string]*DestinationRecord `json:"records"`
	Bindings          map[string]Binding            `json:"bindings"`
}

// NewOriginalDestinationBinding builds an empty binding table with the given
// record bound.
func NewOriginalDestinationBinding(cfg BindingConfig) *OriginalDestinationBinding {
	return &OriginalDestinationBinding{
		cfg:      cfg,
		records:  make(map[string]*DestinationRecord),
		bindings: make(map[string]Binding),
	}
}

// Config returns the limits the table was built with.
func (b *OriginalDestinationBinding) Config() BindingConfig {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// SetNow moves the module clock used for binding creation records.
func (b *OriginalDestinationBinding) SetNow(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.now = now
}

// odbNonBlank reports whether value contains at least one non-whitespace rune.
func odbNonBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}

// odbClock returns the injected clock, falling back to the wall clock when no
// fixed time has been configured.
func (b *OriginalDestinationBinding) odbClock() time.Time {
	if !b.now.IsZero() {
		return b.now
	}
	return time.Now()
}

// RegisterRecord adds one redirect record with the given connection mark and
// original destination. Invalid input is rejected without touching the table.
func (b *OriginalDestinationBinding) RegisterRecord(recordID, mark, address string, port int) (DestinationRecord, error) {
	if !odbNonBlank(recordID) || !odbNonBlank(mark) || !odbNonBlank(address) || port < 1 || port > 65535 {
		return DestinationRecord{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if _, exists := b.records[recordID]; exists {
		return DestinationRecord{}, ErrRecordExists
	}
	if b.cfg.MaxRecords > 0 && len(b.records) >= b.cfg.MaxRecords {
		return DestinationRecord{}, ErrRecordBudget
	}

	record := DestinationRecord{
		RecordID:   recordID,
		Mark:       mark,
		Address:    address,
		Port:       port,
		Generation: 1,
	}
	b.records[recordID] = &record
	return record, nil
}

// LookupRecord returns a copy of the record with the given identifier.
func (b *OriginalDestinationBinding) LookupRecord(recordID string) (DestinationRecord, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.records[recordID]
	if !ok {
		return DestinationRecord{}, false
	}
	return *record, true
}

// Takeover verifies the connection mark against the record and binds the
// recorded destination to the connection. The request header host and port are
// accepted on the request but never participate in target selection.
func (b *OriginalDestinationBinding) Takeover(req TakeoverRequest) (Binding, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !odbNonBlank(req.ConnID) || !odbNonBlank(req.RecordID) || !odbNonBlank(req.Mark) {
		b.rejectedTakeovers++
		return Binding{}, ErrInvalidRequest
	}

	if _, active := b.bindings[req.ConnID]; active {
		b.rejectedTakeovers++
		return Binding{}, ErrAlreadyBound
	}

	record, ok := b.records[req.RecordID]
	if !ok {
		b.rejectedTakeovers++
		return Binding{}, ErrRecordMissing
	}
	if record.Retired {
		b.rejectedTakeovers++
		return Binding{}, ErrRecordRetired
	}
	if record.Consumed {
		b.rejectedTakeovers++
		return Binding{}, ErrRecordConsumed
	}
	if req.Mark != record.Mark {
		b.rejectedTakeovers++
		return Binding{}, ErrMarkMismatch
	}
	if record.BoundConn != "" {
		b.rejectedTakeovers++
		return Binding{}, ErrRecordBound
	}

	// The target is copied exclusively from the verified record; the header
	// fields in req are deliberately ignored.
	binding := Binding{
		ConnID:     req.ConnID,
		RecordID:   req.RecordID,
		Address:    record.Address,
		Port:       record.Port,
		Generation: record.Generation,
		BoundAt:    b.odbClock(),
	}

	// Claim ownership and install the binding atomically. Contending takeovers
	// serialize here, so exactly one connection wins a record.
	record.BoundConn = req.ConnID
	b.bindings[req.ConnID] = binding
	return binding, nil
}

// Binding returns a copy of the active binding of one connection.
func (b *OriginalDestinationBinding) Binding(connID string) (Binding, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	binding, ok := b.bindings[connID]
	if !ok {
		return Binding{}, false
	}
	return binding, true
}

// ForwardTarget returns the recorded original destination a bound connection
// may forward to. It fails closed when the binding is absent or its record has
// been consumed, retired, reassigned or gone through a generation change.
func (b *OriginalDestinationBinding) ForwardTarget(connID string) (Target, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	binding, ok := b.bindings[connID]
	if !ok {
		return Target{}, ErrNoBinding
	}

	record, ok := b.records[binding.RecordID]
	if !ok {
		return Target{}, ErrStaleBinding
	}
	if record.Consumed || record.Retired {
		return Target{}, ErrStaleBinding
	}
	if record.BoundConn != binding.ConnID {
		return Target{}, ErrStaleBinding
	}
	if record.Generation != binding.Generation {
		return Target{}, ErrStaleBinding
	}
	if record.Address != binding.Address || record.Port != binding.Port {
		return Target{}, ErrStaleBinding
	}

	return Target{
		Address:    record.Address,
		Port:       record.Port,
		Generation: record.Generation,
	}, nil
}

// CloseConnection drops the active binding of one connection. The record is
// not deleted and stays attached to the connection; it is not reusable.
func (b *OriginalDestinationBinding) CloseConnection(connID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if _, ok := b.bindings[connID]; !ok {
		return ErrNoBinding
	}
	delete(b.bindings, connID)
	return nil
}

// ConsumeRecord marks a record as consumed. A consumed record can never be
// bound again and any active binding on it becomes stale.
func (b *OriginalDestinationBinding) ConsumeRecord(recordID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.records[recordID]
	if !ok {
		return ErrRecordNotFound
	}
	if record.Consumed {
		return ErrRecordConsumed
	}
	record.Consumed = true
	return nil
}

// RetireRecord marks a record as retired. Retiring is idempotent; a retired
// record can never be bound and any active binding on it becomes stale.
func (b *OriginalDestinationBinding) RetireRecord(recordID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.records[recordID]
	if !ok {
		return ErrRecordNotFound
	}
	record.Retired = true
	return nil
}

// Stats reports records, active bindings, consumed and retired records and
// rejected takeover attempts.
func (b *OriginalDestinationBinding) Stats() BindingStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	stats := BindingStats{
		Records:           len(b.records),
		ActiveBindings:    len(b.bindings),
		RejectedTakeovers: b.rejectedTakeovers,
	}
	for _, record := range b.records {
		if record.Consumed {
			stats.ConsumedRecords++
		}
		if record.Retired {
			stats.RetiredRecords++
		}
	}
	return stats
}

// Snapshot exports records, active bindings, lifecycle flags, takeover
// generations, configuration and the rejection counter as a self-describing
// JSON document.
func (b *OriginalDestinationBinding) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	snapshot := odbSnapshot{
		Magic:             odbSnapshotMagic,
		Version:           odbSnapshotVersion,
		Config:            b.cfg,
		RejectedTakeovers: b.rejectedTakeovers,
		Records:           make(map[string]*DestinationRecord, len(b.records)),
		Bindings:          make(map[string]Binding, len(b.bindings)),
	}
	for recordID, record := range b.records {
		copyRecord := *record
		snapshot.Records[recordID] = &copyRecord
	}
	for connID, binding := range b.bindings {
		snapshot.Bindings[connID] = binding
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole table state from a snapshot. An empty,
// unrecognized or internally inconsistent payload returns ErrBadSnapshot
// and leaves the current state unchanged.
func (b *OriginalDestinationBinding) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot odbSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != odbSnapshotMagic || snapshot.Version != odbSnapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Records == nil {
		snapshot.Records = make(map[string]*DestinationRecord)
	}
	if snapshot.Bindings == nil {
		snapshot.Bindings = make(map[string]Binding)
	}

	// Validate ownership/generation invariants before installing the snapshot so
	// a corrupt payload can never weaken the fail-closed binding checks.
	for connID, binding := range snapshot.Bindings {
		if binding.ConnID != connID {
			return ErrBadSnapshot
		}
		record, ok := snapshot.Records[binding.RecordID]
		if !ok || record == nil {
			return ErrBadSnapshot
		}
		if record.RecordID != binding.RecordID || record.BoundConn != connID {
			return ErrBadSnapshot
		}
		if record.Generation != binding.Generation {
			return ErrBadSnapshot
		}
		if record.Address != binding.Address || record.Port != binding.Port {
			return ErrBadSnapshot
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.cfg = snapshot.Config
	b.rejectedTakeovers = snapshot.RejectedTakeovers
	b.records = snapshot.Records
	b.bindings = snapshot.Bindings
	return nil
}
