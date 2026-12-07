package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"sync"
)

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

const (
	snapshotFormat  = "gsb/batch65-go-safety-auth-09/redirect-address-registry"
	snapshotVersion = 1
	codePrefix      = "redirect-code-"
	digestDomain    = "gsb/batch65-go-safety-auth-09#address-digest/v1"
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

type addressIdentity struct {
	normalized string
	matchKey   string
}

type addressEntry struct {
	raw      string
	identity addressIdentity
}

type clientState struct {
	id         string
	generation int
	addresses  []*addressEntry
}

type clientSnapshot struct {
	ClientID   string          `json:"client_id"`
	Generation int             `json:"generation"`
	Addresses  []AddressRecord `json:"addresses"`
}

type registrySnapshot struct {
	Format       string           `json:"format"`
	Version      int              `json:"version"`
	Step         int64            `json:"step"`
	CodeSequence int64            `json:"code_sequence"`
	Redeemed     int              `json:"redeemed"`
	Rejected     int              `json:"rejected"`
	Expired      int              `json:"expired"`
	Clients      []clientSnapshot `json:"clients"`
	Codes        []CodeRecord     `json:"codes"`
}

type restoredRegistry struct {
	step         int64
	codeSequence int64
	clients      map[string]*clientState
	codes        map[string]*CodeRecord
	redeemed     int
	rejected     int
	expired      int
}

// RedirectAddressRegistry owns registered addresses, issued codes and the
// logical step used for code lifetimes.
type RedirectAddressRegistry struct {
	cfg RedirectConfig
	mu  sync.Mutex

	step         int64
	codeSequence int64
	clients      map[string]*clientState
	codes        map[string]*CodeRecord

	redeemed int
	rejected int
	expired  int
}

// NewRedirectAddressRegistry builds an empty registry.
func NewRedirectAddressRegistry(cfg RedirectConfig) *RedirectAddressRegistry {
	return &RedirectAddressRegistry{
		cfg:     cfg,
		clients: make(map[string]*clientState),
		codes:   make(map[string]*CodeRecord),
	}
}

// Config returns the configuration the registry was built with.
func (r *RedirectAddressRegistry) Config() RedirectConfig {
	return r.cfg
}

// SetStep moves the logical step forward. A smaller step is rejected.
func (r *RedirectAddressRegistry) SetStep(step int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if step < r.step {
		return ErrInvalidRequest
	}
	r.step = step
	return nil
}

// CurrentStep returns the current logical step.
func (r *RedirectAddressRegistry) CurrentStep() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.step
}

// RegisterClient registers one calling client.
func (r *RedirectAddressRegistry) RegisterClient(clientID string) error {
	if !validClientID(clientID) {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.clients[clientID]; exists {
		return ErrClientExists
	}
	r.clients[clientID] = &clientState{id: clientID}
	return nil
}

// RegisterAddress registers one redirect address for a client.
func (r *RedirectAddressRegistry) RegisterAddress(clientID, rawURL string) (AddressRecord, error) {
	if !validClientID(clientID) {
		return AddressRecord{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	client, ok := r.clients[clientID]
	if !ok {
		return AddressRecord{}, ErrClientNotFound
	}
	parsed, err := parseRedirect(rawURL)
	if err != nil {
		return AddressRecord{}, err
	}

	for _, entry := range client.addresses {
		if entry.identity.normalized == parsed.normalized {
			return r.addressRecordLocked(client, entry), nil
		}
	}

	if r.cfg.MaxAddressesPerClient > 0 && len(client.addresses) >= r.cfg.MaxAddressesPerClient {
		return AddressRecord{}, ErrAddressBudget
	}

	client.generation++
	entry := &addressEntry{raw: rawURL, identity: parsed}
	client.addresses = append(client.addresses, entry)
	return r.addressRecordLocked(client, entry), nil
}

// ReplaceAddresses replaces the whole address set of a client.
func (r *RedirectAddressRegistry) ReplaceAddresses(clientID string, rawURLs []string) (int, error) {
	if !validClientID(clientID) {
		return 0, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	client, ok := r.clients[clientID]
	if !ok {
		return 0, ErrClientNotFound
	}

	parsedAddresses := make([]addressIdentity, 0, len(rawURLs))
	for _, rawURL := range rawURLs {
		parsed, err := parseRedirect(rawURL)
		if err != nil {
			return 0, err
		}
		parsedAddresses = append(parsedAddresses, parsed)
	}

	if r.cfg.MaxAddressesPerClient > 0 && len(rawURLs) > r.cfg.MaxAddressesPerClient {
		return 0, ErrAddressBudget
	}

	entries := make([]*addressEntry, 0, len(rawURLs))
	for index, rawURL := range rawURLs {
		entries = append(entries, &addressEntry{raw: rawURL, identity: parsedAddresses[index]})
	}

	client.generation++
	client.addresses = entries
	return len(rawURLs), nil
}

// Addresses returns the registered addresses of a client in registration
// order.
func (r *RedirectAddressRegistry) Addresses(clientID string) ([]AddressRecord, error) {
	if !validClientID(clientID) {
		return nil, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	client, ok := r.clients[clientID]
	if !ok {
		return nil, ErrClientNotFound
	}

	addresses := make([]AddressRecord, 0, len(client.addresses))
	for _, entry := range client.addresses {
		addresses = append(addresses, r.addressRecordLocked(client, entry))
	}
	return addresses, nil
}

// ClientGeneration returns the address generation of a client.
func (r *RedirectAddressRegistry) ClientGeneration(clientID string) (int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	client, ok := r.clients[clientID]
	if !ok {
		return 0, false
	}
	return client.generation, true
}

// Authorize issues an authorization code for a registered redirect address.
func (r *RedirectAddressRegistry) Authorize(clientID, redirectURL string) (AuthorizationCode, error) {
	if !validClientID(clientID) {
		return AuthorizationCode{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	client, ok := r.clients[clientID]
	if !ok {
		return AuthorizationCode{}, ErrClientNotFound
	}

	requested, err := parseRedirect(redirectURL)
	if err != nil {
		r.rejected++
		return AuthorizationCode{}, err
	}

	matched := findMatchingAddress(client, requested)
	if matched == nil {
		r.rejected++
		return AuthorizationCode{}, ErrAddressNotRegistered
	}

	r.codeSequence++
	code := fmt.Sprintf("%s%d", codePrefix, r.codeSequence)
	digest := digestAddress(matched.identity.matchKey)
	record := &CodeRecord{
		Code:              code,
		ClientID:          clientID,
		AddressDigest:     digest,
		AddressGeneration: client.generation,
		IssuedStep:        r.step,
	}
	r.codes[code] = record

	return AuthorizationCode{
		Code:              code,
		ClientID:          clientID,
		Address:           matched.identity.normalized,
		AddressDigest:     digest,
		AddressGeneration: client.generation,
		IssuedStep:        r.step,
	}, nil
}

// Redeem exchanges one code for a grant at the address the code was bound to.
func (r *RedirectAddressRegistry) Redeem(clientID, code, redirectURL string) (Grant, error) {
	if !validClientID(clientID) {
		return Grant{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	client, ok := r.clients[clientID]
	if !ok {
		return Grant{}, ErrClientNotFound
	}

	requested, err := parseRedirect(redirectURL)
	if err != nil {
		r.rejected++
		return Grant{}, err
	}

	record, ok := r.codes[code]
	if !ok {
		r.rejected++
		return Grant{}, ErrCodeNotFound
	}
	if record.ClientID != clientID {
		r.rejected++
		return Grant{}, ErrClientMismatch
	}
	if record.Used {
		r.rejected++
		return Grant{}, ErrCodeConsumed
	}

	if r.cfg.CodeTTLSteps > 0 && r.step-record.IssuedStep > r.cfg.CodeTTLSteps {
		record.Used = true
		record.ConsumedStep = r.step
		r.expired++
		r.rejected++
		return Grant{}, ErrCodeExpired
	}

	if client.generation != record.AddressGeneration {
		record.Used = true
		record.ConsumedStep = r.step
		r.rejected++
		return Grant{}, ErrStaleGeneration
	}

	if digestAddress(requested.matchKey) != record.AddressDigest {
		record.Used = true
		record.ConsumedStep = r.step
		r.rejected++
		return Grant{}, ErrAddressMismatch
	}

	address := requested.normalized
	if matched := findMatchingAddress(client, requested); matched != nil {
		address = matched.identity.normalized
	}

	record.Used = true
	record.ConsumedStep = r.step
	r.redeemed++

	return Grant{
		Code:              record.Code,
		ClientID:          record.ClientID,
		Address:           address,
		AddressGeneration: record.AddressGeneration,
		RedeemedStep:      r.step,
	}, nil
}

// Inspect returns the record of one code.
func (r *RedirectAddressRegistry) Inspect(code string) (CodeRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.codes[code]
	if !ok {
		return CodeRecord{}, false
	}
	return *record, true
}

// Stats reports registration and redemption counters.
func (r *RedirectAddressRegistry) Stats() RedirectStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	addressCount := 0
	for _, client := range r.clients {
		addressCount += len(client.addresses)
	}

	return RedirectStats{
		Clients:     len(r.clients),
		Addresses:   addressCount,
		Codes:       len(r.codes),
		Redeemed:    r.redeemed,
		Rejected:    r.rejected,
		Expired:     r.expired,
		CurrentStep: r.step,
	}
}

// Snapshot exports clients, addresses, codes and counters.
func (r *RedirectAddressRegistry) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot := registrySnapshot{
		Format:       snapshotFormat,
		Version:      snapshotVersion,
		Step:         r.step,
		CodeSequence: r.codeSequence,
		Redeemed:     r.redeemed,
		Rejected:     r.rejected,
		Expired:      r.expired,
	}

	clientIDs := make([]string, 0, len(r.clients))
	for clientID := range r.clients {
		clientIDs = append(clientIDs, clientID)
	}
	sort.Strings(clientIDs)

	for _, clientID := range clientIDs {
		client := r.clients[clientID]
		clientSnapshot := clientSnapshot{
			ClientID:   clientID,
			Generation: client.generation,
			Addresses:  make([]AddressRecord, 0, len(client.addresses)),
		}
		for _, entry := range client.addresses {
			clientSnapshot.Addresses = append(clientSnapshot.Addresses, r.addressRecordLocked(client, entry))
		}
		snapshot.Clients = append(snapshot.Clients, clientSnapshot)
	}

	codeIDs := make([]string, 0, len(r.codes))
	for code := range r.codes {
		codeIDs = append(codeIDs, code)
	}
	sort.Strings(codeIDs)

	for _, code := range codeIDs {
		snapshot.Codes = append(snapshot.Codes, *r.codes[code])
	}

	return json.Marshal(snapshot)
}

// Restore replaces the whole registry state from a snapshot.
func (r *RedirectAddressRegistry) Restore(data []byte) error {
	restored, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.step = restored.step
	r.codeSequence = restored.codeSequence
	r.clients = restored.clients
	r.codes = restored.codes
	r.redeemed = restored.redeemed
	r.rejected = restored.rejected
	r.expired = restored.expired
	return nil
}

func (r *RedirectAddressRegistry) addressRecordLocked(client *clientState, entry *addressEntry) AddressRecord {
	return AddressRecord{
		ClientID:   client.id,
		Raw:        entry.raw,
		Normalized: entry.identity.normalized,
		Generation: client.generation,
	}
}

func findMatchingAddress(client *clientState, requested addressIdentity) *addressEntry {
	for _, entry := range client.addresses {
		if entry.identity.matchKey == requested.matchKey {
			return entry
		}
	}
	return nil
}

func validClientID(clientID string) bool {
	return strings.TrimSpace(clientID) != ""
}

func parseRedirect(rawURL string) (addressIdentity, error) {
	if strings.TrimSpace(rawURL) == "" {
		return addressIdentity{}, ErrInvalidRequest
	}

	parsedURL, err := url.Parse(rawURL)
	if err != nil || parsedURL == nil {
		return addressIdentity{}, ErrInvalidRequest
	}

	scheme := strings.ToLower(parsedURL.Scheme)
	if scheme != "http" && scheme != "https" {
		return addressIdentity{}, ErrInvalidRequest
	}
	if !parsedURL.IsAbs() || parsedURL.Host == "" || parsedURL.Hostname() == "" || parsedURL.User != nil {
		return addressIdentity{}, ErrInvalidRequest
	}

	schemeEnd := strings.IndexByte(rawURL, ':')
	if schemeEnd <= 0 || !strings.HasPrefix(rawURL[schemeEnd+1:], "//") {
		return addressIdentity{}, ErrInvalidRequest
	}

	authorityStart := schemeEnd + 3
	authorityEnd := authorityStart
	for authorityEnd < len(rawURL) {
		switch rawURL[authorityEnd] {
		case '/', '?', '#':
		default:
			authorityEnd++
			continue
		}
		break
	}

	host := strings.ToLower(parsedURL.Hostname())
	port := parsedURL.Port()
	if isDefaultPort(scheme, port) {
		port = ""
	}

	authority := host
	if strings.Contains(host, ":") {
		authority = "[" + host + "]"
	}
	if port != "" {
		authority = net.JoinHostPort(host, port)
	}

	suffix := rawURL[authorityEnd:]
	normalized := scheme + "://" + authority + suffix

	matchAuthority := authority
	if isLoopbackHost(host) {
		matchAuthority = host
		if strings.Contains(host, ":") {
			matchAuthority = "[" + host + "]"
		}
	}
	matchKey := scheme + "://" + matchAuthority + suffix

	return addressIdentity{normalized: normalized, matchKey: matchKey}, nil
}

func isDefaultPort(scheme, port string) bool {
	return (scheme == "http" && port == "80") || (scheme == "https" && port == "443")
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func digestAddress(key string) string {
	sum := sha256.Sum256([]byte(digestDomain + "\x00" + key))
	return hex.EncodeToString(sum[:])
}

func decodeSnapshot(data []byte) (*restoredRegistry, error) {
	if len(data) == 0 {
		return nil, ErrSnapshotInvalid
	}

	var snapshot registrySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, ErrSnapshotInvalid
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return nil, ErrSnapshotInvalid
	}
	if snapshot.Step < 0 || snapshot.CodeSequence < 0 ||
		snapshot.Redeemed < 0 || snapshot.Rejected < 0 || snapshot.Expired < 0 {
		return nil, ErrSnapshotInvalid
	}

	clients := make(map[string]*clientState, len(snapshot.Clients))
	for _, clientSnapshot := range snapshot.Clients {
		if !validClientID(clientSnapshot.ClientID) || clientSnapshot.Generation < 0 {
			return nil, ErrSnapshotInvalid
		}
		if _, exists := clients[clientSnapshot.ClientID]; exists {
			return nil, ErrSnapshotInvalid
		}

		client := &clientState{
			id:         clientSnapshot.ClientID,
			generation: clientSnapshot.Generation,
			addresses:  make([]*addressEntry, 0, len(clientSnapshot.Addresses)),
		}
		for _, record := range clientSnapshot.Addresses {
			if record.ClientID != clientSnapshot.ClientID || record.Raw == "" {
				return nil, ErrSnapshotInvalid
			}
			identity, err := parseRedirect(record.Raw)
			if err != nil || record.Normalized != identity.normalized {
				return nil, ErrSnapshotInvalid
			}
			client.addresses = append(client.addresses, &addressEntry{
				raw:      record.Raw,
				identity: identity,
			})
		}
		clients[clientSnapshot.ClientID] = client
	}

	codes := make(map[string]*CodeRecord, len(snapshot.Codes))
	for index := range snapshot.Codes {
		record := snapshot.Codes[index]
		if record.Code == "" || !validClientID(record.ClientID) {
			return nil, ErrSnapshotInvalid
		}
		client, ok := clients[record.ClientID]
		if !ok {
			return nil, ErrSnapshotInvalid
		}
		if _, exists := codes[record.Code]; exists {
			return nil, ErrSnapshotInvalid
		}
		if record.AddressDigest == "" || record.AddressGeneration < 0 ||
			record.IssuedStep < 0 || record.IssuedStep > snapshot.Step ||
			record.AddressGeneration > client.generation {
			return nil, ErrSnapshotInvalid
		}
		if !record.Used && record.ConsumedStep != 0 {
			return nil, ErrSnapshotInvalid
		}
		if record.Used && record.ConsumedStep < 0 {
			return nil, ErrSnapshotInvalid
		}

		codeRecord := record
		codes[record.Code] = &codeRecord
	}

	if snapshot.CodeSequence != int64(len(codes)) || snapshot.Redeemed > len(codes) {
		return nil, ErrSnapshotInvalid
	}

	return &restoredRegistry{
		step:         snapshot.Step,
		codeSequence: snapshot.CodeSequence,
		clients:      clients,
		codes:        codes,
		redeemed:     snapshot.Redeemed,
		rejected:     snapshot.Rejected,
		expired:      snapshot.Expired,
	}, nil
}
