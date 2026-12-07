package task

import (
	"errors"
	"sync"
)

// errNotImplemented marks every operation whose behaviour still has to be
// supplied.
var errNotImplemented = errors.New("not implemented")

// Errors reported while registering intercepted connections and resolving
// their original destinations.
var (
	ErrInvalidArgument = errors.New("invalid origin argument")
	ErrMappingBudget   = errors.New("origin mapping budget exceeded")
	ErrBypassBudget    = errors.New("bypass set budget exceeded")
	ErrNoMapping       = errors.New("origin mapping not found")
	ErrMappingClosed   = errors.New("origin mapping already closed")
	ErrLoopback        = errors.New("loopback destination rejected")
	ErrBadSnapshot     = errors.New("malformed origin snapshot")
)

// OriginConfig bounds the number of live mappings and the combined size of
// both bypass sets. A non-positive bound means unlimited.
type OriginConfig struct {
	MaxMappings int
	MaxBypass   int
}

// FourTuple identifies one intercepted connection.
type FourTuple struct {
	SourceAddr string
	SourcePort int
	DestAddr   string
	DestPort   int
	Protocol   string
}

// OriginRecord is one intercepted connection and the destination recovered at
// interception time.
type OriginRecord struct {
	Tuple      FourTuple
	OriginAddr string
	OriginPort int
	Proxied    bool
	Closed     bool
}

// LookupState describes what a lookup found for one four-tuple.
type LookupState string

// Lookup outcomes.
const (
	LookupActive LookupState = "active"
	LookupClosed LookupState = "closed"
	LookupAbsent LookupState = "absent"
)

// OriginVerdict is the decision for one proxied connection.
type OriginVerdict struct {
	Allowed      bool
	Bypass       bool
	UpstreamAddr string
	UpstreamPort int
	Reason       string
}

// OriginStats reports mapping, bypass and decision counters.
type OriginStats struct {
	Mappings       int
	ClosedMappings int
	BypassAddrs    int
	BypassPorts    int
	Bypassed       int
	Forwarded      int
	Rejected       int
}

// TransparentProxyOriginGuard maps intercepted four-tuples to their original
// destinations and decides whether a connection may reach an upstream.
type TransparentProxyOriginGuard struct {
	cfg OriginConfig

	mu          sync.Mutex
	listenAddr  string
	listenPort  int
	mappings    map[string]OriginRecord
	closed      map[string]OriginRecord
	bypassAddrs map[string]bool
	bypassPorts map[int]bool
	stats       OriginStats
}

// NewTransparentProxyOriginGuard builds a guard for one listening address.
func NewTransparentProxyOriginGuard(cfg OriginConfig, listenAddr string, listenPort int) *TransparentProxyOriginGuard {
	return &TransparentProxyOriginGuard{
		cfg:         cfg,
		listenAddr:  listenAddr,
		listenPort:  listenPort,
		mappings:    make(map[string]OriginRecord),
		closed:      make(map[string]OriginRecord),
		bypassAddrs: make(map[string]bool),
		bypassPorts: make(map[int]bool),
	}
}

// Config returns the bounds the guard was built with.
func (g *TransparentProxyOriginGuard) Config() OriginConfig {
	return g.cfg
}

// ListenAddress returns the proxy listening address and port.
func (g *TransparentProxyOriginGuard) ListenAddress() (string, int) {
	return g.listenAddr, g.listenPort
}

// AddBypassAddress adds one destination address to the bypass set.
func (g *TransparentProxyOriginGuard) AddBypassAddress(addr string) error {
	return errNotImplemented
}

// AddBypassPort adds one destination port to the bypass set.
func (g *TransparentProxyOriginGuard) AddBypassPort(port int) error {
	return errNotImplemented
}

// BypassSize returns the number of bypass addresses and bypass ports.
func (g *TransparentProxyOriginGuard) BypassSize() (int, int) {
	return 0, 0
}

// Register records the original destination of one intercepted four-tuple.
func (g *TransparentProxyOriginGuard) Register(t FourTuple, originAddr string, originPort int) (OriginRecord, error) {
	return OriginRecord{}, errNotImplemented
}

// Resolve returns the upstream a proxied connection must use. The destination
// claimed by the caller is only a cross-check, never a source of truth.
func (g *TransparentProxyOriginGuard) Resolve(t FourTuple, claimedAddr string, claimedPort int) (OriginVerdict, error) {
	return OriginVerdict{}, errNotImplemented
}

// Close retires the mapping of one connection.
func (g *TransparentProxyOriginGuard) Close(t FourTuple) error {
	return errNotImplemented
}

// Lookup reports what the guard still knows about one four-tuple.
func (g *TransparentProxyOriginGuard) Lookup(t FourTuple) (OriginRecord, LookupState) {
	return OriginRecord{}, LookupAbsent
}

// Stats reports mapping, bypass and decision counters.
func (g *TransparentProxyOriginGuard) Stats() OriginStats {
	return OriginStats{}
}

// Snapshot exports mappings, closed mappings and both bypass sets.
func (g *TransparentProxyOriginGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole state with a snapshot.
func (g *TransparentProxyOriginGuard) Restore(data []byte) error {
	return errNotImplemented
}
