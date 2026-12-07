package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
type OriginalDestinationBinding struct {
	cfg BindingConfig
	now time.Time
	mu  sync.Mutex
}

// NewOriginalDestinationBinding builds an empty binding table with the given
// record bound.
func NewOriginalDestinationBinding(cfg BindingConfig) *OriginalDestinationBinding {
	return &OriginalDestinationBinding{cfg: cfg}
}

// Config returns the limits the table was built with.
func (b *OriginalDestinationBinding) Config() BindingConfig {
	return b.cfg
}

// SetNow moves the module clock used for binding creation records.
func (b *OriginalDestinationBinding) SetNow(now time.Time) {
	b.now = now
}

// RegisterRecord adds one redirect record with the given connection mark and
// original destination.
func (b *OriginalDestinationBinding) RegisterRecord(recordID, mark, address string, port int) (DestinationRecord, error) {
	return DestinationRecord{}, errNotImplemented
}

// LookupRecord returns the record with the given identifier.
func (b *OriginalDestinationBinding) LookupRecord(recordID string) (DestinationRecord, bool) {
	return DestinationRecord{}, false
}

// Takeover verifies the connection mark against the record and binds the
// recorded destination to the connection.
func (b *OriginalDestinationBinding) Takeover(req TakeoverRequest) (Binding, error) {
	return Binding{}, errNotImplemented
}

// Binding returns the active binding of one connection.
func (b *OriginalDestinationBinding) Binding(connID string) (Binding, bool) {
	return Binding{}, false
}

// ForwardTarget returns the destination a bound connection may forward to.
func (b *OriginalDestinationBinding) ForwardTarget(connID string) (Target, error) {
	return Target{}, errNotImplemented
}

// CloseConnection drops the active binding of one connection. The record stays
// attached to that connection and is not reusable.
func (b *OriginalDestinationBinding) CloseConnection(connID string) error {
	return errNotImplemented
}

// ConsumeRecord marks a record as consumed. A consumed record can never be
// bound again, and an active binding on it becomes stale.
func (b *OriginalDestinationBinding) ConsumeRecord(recordID string) error {
	return errNotImplemented
}

// RetireRecord marks a record as retired. A retired record can never be bound
// and an active binding on it becomes stale.
func (b *OriginalDestinationBinding) RetireRecord(recordID string) error {
	return errNotImplemented
}

// Stats reports records, active bindings, consumed and retired records and
// rejected takeover attempts.
func (b *OriginalDestinationBinding) Stats() BindingStats {
	return BindingStats{}
}

// Snapshot exports records, bindings and counters.
func (b *OriginalDestinationBinding) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole table state from a snapshot.
func (b *OriginalDestinationBinding) Restore(data []byte) error {
	return errNotImplemented
}
