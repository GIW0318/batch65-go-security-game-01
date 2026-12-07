package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while granting, consuming and revoking consent credentials.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrGrantNotFound     = errors.New("consent grant not found")
	ErrGrantRevoked      = errors.New("consent grant revoked")
	ErrPurposeNotGranted = errors.New("purpose not granted")
	ErrGrantBudget       = errors.New("consent grant budget exhausted")
	ErrPurposeBudget     = errors.New("purpose budget exhausted")
	ErrLinkDepth         = errors.New("link depth budget exhausted")
	ErrUseNotFound       = errors.New("downstream use not found")
	ErrBadSnapshot       = errors.New("malformed consent snapshot")
)

// ConsentConfig bounds the credentials and support chains one registry keeps.
// A non-positive bound means that dimension is not capped.
type ConsentConfig struct {
	MaxGrantsPerSubject int
	MaxPurposesPerGrant int
	MaxLinkDepth        int
}

// ConsentGrant is one consent credential bound to a subject, a purpose set, an
// issuer and a version.
type ConsentGrant struct {
	GrantID  string
	Subject  string
	Issuer   string
	Purposes []string
	Version  int
	State    string
	Consumed int
}

// PurposeUse is one downstream use backed by a consent credential. Depth is
// the length of the support chain above the use.
type PurposeUse struct {
	UseID   string
	GrantID string
	Purpose string
	State   string
	Depth   int
}

// ConsentStats reports the current registry occupancy.
type ConsentStats struct {
	Subjects    int
	Grants      int
	Active      int
	Revoked     int
	Uses        int
	InvalidUses int
	Revocations int
}

// ConsentGrantRegistry owns consent credentials, downstream uses, support
// edges and revocation records.
type ConsentGrantRegistry struct {
	cfg ConsentConfig
	mu  sync.Mutex
}

// NewConsentGrantRegistry builds an empty registry with the given bounds.
func NewConsentGrantRegistry(cfg ConsentConfig) *ConsentGrantRegistry {
	return &ConsentGrantRegistry{cfg: cfg}
}

// Config returns the bounds the registry was built with.
func (r *ConsentGrantRegistry) Config() ConsentConfig {
	return r.cfg
}

// Grant issues one consent credential for a subject and a purpose set.
func (r *ConsentGrantRegistry) Grant(subject string, purposes []string, issuer string) (ConsentGrant, error) {
	return ConsentGrant{}, errNotImplemented
}

// Consume records one downstream use of a credential for one purpose.
func (r *ConsentGrantRegistry) Consume(grantID, purpose, useID string) (PurposeUse, error) {
	return PurposeUse{}, errNotImplemented
}

// Link registers one support edge from a downstream use to its supporting
// use.
func (r *ConsentGrantRegistry) Link(childUseID, parentUseID string) error {
	return errNotImplemented
}

// Revoke withdraws consent for a subject and a set of purposes, returning the
// number of newly invalidated credentials.
func (r *ConsentGrantRegistry) Revoke(subject string, purposes []string) (int, error) {
	return 0, errNotImplemented
}

// GrantByID returns one credential by its identifier.
func (r *ConsentGrantRegistry) GrantByID(grantID string) (ConsentGrant, bool) {
	return ConsentGrant{}, false
}

// UseByID returns one downstream use by its identifier.
func (r *ConsentGrantRegistry) UseByID(useID string) (PurposeUse, bool) {
	return PurposeUse{}, false
}

// GrantsOf returns the credentials of one subject ordered by version.
func (r *ConsentGrantRegistry) GrantsOf(subject string) []ConsentGrant {
	return nil
}

// Stats reports the current registry occupancy.
func (r *ConsentGrantRegistry) Stats() ConsentStats {
	return ConsentStats{}
}

// Snapshot exports grants, uses, support edges and revocation records.
func (r *ConsentGrantRegistry) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole registry state from a snapshot.
func (r *ConsentGrantRegistry) Restore(data []byte) error {
	return errNotImplemented
}
