package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering redirect addresses and redeeming codes.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrClientExists         = errors.New("client already registered")
	ErrClientNotFound       = errors.New("client not registered")
	ErrAddressNotRegistered = errors.New("redirect address not registered")
	ErrAddressBudget        = errors.New("address budget exhausted")
	ErrCodeNotFound         = errors.New("authorization code not found")
	ErrCodeConsumed         = errors.New("authorization code already used")
	ErrStaleGeneration      = errors.New("stale address generation")
	ErrAddressMismatch      = errors.New("redirect address mismatch")
	ErrCodeExpired          = errors.New("authorization code expired")
	ErrClientMismatch       = errors.New("authorization code belongs to another client")
	ErrSnapshotInvalid      = errors.New("malformed redirect snapshot")
)

// RedirectConfig carries the bound on registered addresses and the code
// lifetime in steps. A non-positive bound or lifetime means no limit.
type RedirectConfig struct {
	MaxAddressesPerClient int
	CodeTTLSteps          int64
}

// AddressRecord is one registered redirect address.
type AddressRecord struct {
	ClientID   string
	Raw        string
	Normalized string
	Generation int
}

// AuthorizationCode is the code returned by one successful authorization.
type AuthorizationCode struct {
	Code              string
	ClientID          string
	Address           string
	AddressDigest     string
	AddressGeneration int
	IssuedStep        int64
}

// Grant is the result of one successful redemption.
type Grant struct {
	Code              string
	ClientID          string
	Address           string
	AddressGeneration int
	RedeemedStep      int64
}

// CodeRecord is the record kept for one issued code.
type CodeRecord struct {
	Code              string
	ClientID          string
	AddressDigest     string
	AddressGeneration int
	IssuedStep        int64
	Used              bool
	ConsumedStep      int64
}

// RedirectStats reports registration and redemption counters.
type RedirectStats struct {
	Clients     int
	Addresses   int
	Codes       int
	Redeemed    int
	Rejected    int
	Expired     int
	CurrentStep int64
}

// RedirectAddressRegistry owns registered addresses, issued codes and the
// logical step used for code lifetimes.
type RedirectAddressRegistry struct {
	cfg RedirectConfig
	mu  sync.Mutex
}

// NewRedirectAddressRegistry builds an empty registry.
func NewRedirectAddressRegistry(cfg RedirectConfig) *RedirectAddressRegistry {
	return &RedirectAddressRegistry{cfg: cfg}
}

// Config returns the configuration the registry was built with.
func (r *RedirectAddressRegistry) Config() RedirectConfig {
	return r.cfg
}

// SetStep moves the logical step forward. A smaller step is rejected.
func (r *RedirectAddressRegistry) SetStep(step int64) error {
	return errNotImplemented
}

// CurrentStep returns the current logical step.
func (r *RedirectAddressRegistry) CurrentStep() int64 {
	return 0
}

// RegisterClient registers one calling client.
func (r *RedirectAddressRegistry) RegisterClient(clientID string) error {
	return errNotImplemented
}

// RegisterAddress registers one redirect address for a client.
func (r *RedirectAddressRegistry) RegisterAddress(clientID, rawURL string) (AddressRecord, error) {
	return AddressRecord{}, errNotImplemented
}

// ReplaceAddresses replaces the whole address set of a client.
func (r *RedirectAddressRegistry) ReplaceAddresses(clientID string, rawURLs []string) (int, error) {
	return 0, errNotImplemented
}

// Addresses returns the registered addresses of a client in registration
// order.
func (r *RedirectAddressRegistry) Addresses(clientID string) ([]AddressRecord, error) {
	return nil, errNotImplemented
}

// ClientGeneration returns the address generation of a client.
func (r *RedirectAddressRegistry) ClientGeneration(clientID string) (int, bool) {
	return 0, false
}

// Authorize issues an authorization code for a registered redirect address.
func (r *RedirectAddressRegistry) Authorize(clientID, redirectURL string) (AuthorizationCode, error) {
	return AuthorizationCode{}, errNotImplemented
}

// Redeem exchanges one code for a grant at the address the code was bound to.
func (r *RedirectAddressRegistry) Redeem(clientID, code, redirectURL string) (Grant, error) {
	return Grant{}, errNotImplemented
}

// Inspect returns the record of one code.
func (r *RedirectAddressRegistry) Inspect(code string) (CodeRecord, bool) {
	return CodeRecord{}, false
}

// Stats reports registration and redemption counters.
func (r *RedirectAddressRegistry) Stats() RedirectStats {
	return RedirectStats{}
}

// Snapshot exports clients, addresses, codes and counters.
func (r *RedirectAddressRegistry) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole registry state from a snapshot.
func (r *RedirectAddressRegistry) Restore(data []byte) error {
	return errNotImplemented
}
