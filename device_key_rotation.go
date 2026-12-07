package task

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while binding devices, rotating keys and confirming
// generations.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrDeviceExists      = errors.New("device already bound")
	ErrDeviceUnknown     = errors.New("device unknown")
	ErrProofInvalid      = errors.New("proof invalid")
	ErrKeyUnchanged      = errors.New("public key unchanged")
	ErrRotationPending   = errors.New("rotation already pending")
	ErrGenerationBudget  = errors.New("generation budget exhausted")
	ErrNoPendingRotation = errors.New("no pending rotation")
	ErrKeyVerifyOnly     = errors.New("key is verify-only")
	ErrGenerationUnknown = errors.New("generation unknown")
	ErrNoActiveKey       = errors.New("no active signing key")
	ErrStepRegression    = errors.New("step regression")
	ErrBadSnapshot       = errors.New("malformed device key snapshot")
)

// DeviceKeyConfig bounds the number of generations kept for one device. A
// non-positive value means no bound. OverlapSteps is recorded on every rotation
// as the overlap window.
type DeviceKeyConfig struct {
	OverlapSteps            int
	MaxGenerationsPerDevice int
}

// KeyGeneration is one bound public key together with its lifecycle flags.
type KeyGeneration struct {
	DeviceID        string
	Generation      int
	PublicKey       string
	Fingerprint     string
	Pending         bool
	CanSign         bool
	VerifyOnly      bool
	Retired         bool
	ActivatedStep   int
	RetiredStep     int
	OverlapDeadline int
}

// DeviceKeyStats reports device and generation counters.
type DeviceKeyStats struct {
	Devices     int
	Generations int
	Pending     int
	Retired     int
	ActiveKeys  int
}

type deviceState struct {
	ID             string
	Bound          bool
	NextGeneration int
	Generations    []KeyGeneration
}

const (
	snapshotFormat  = "gsb/device-key-rotation"
	snapshotVersion = 1
)

type snapshotEnvelope struct {
	Format  string           `json:"format"`
	Version int              `json:"version"`
	Config  DeviceKeyConfig  `json:"config"`
	Step    int              `json:"step"`
	Devices []snapshotDevice `json:"devices"`
}

type snapshotDevice struct {
	DeviceID       string          `json:"device_id"`
	Bound          bool            `json:"bound"`
	NextGeneration int             `json:"next_generation"`
	Generations    []KeyGeneration `json:"generations"`
}

// DeviceKeyRotation owns device bindings and their key generations.
type DeviceKeyRotation struct {
	cfg     DeviceKeyConfig
	step    int
	devices map[string]*deviceState
	mu      sync.Mutex
}

// NewDeviceKeyRotation builds an empty rotation state with the given bounds.
func NewDeviceKeyRotation(cfg DeviceKeyConfig) *DeviceKeyRotation {
	return &DeviceKeyRotation{
		cfg:     cfg,
		devices: make(map[string]*deviceState),
	}
}

// Config returns the bounds the rotation state was built with.
func (r *DeviceKeyRotation) Config() DeviceKeyConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// SetStep moves the module step forward.
func (r *DeviceKeyRotation) SetStep(step int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if step < r.step {
		return ErrStepRegression
	}
	r.step = step
	return nil
}

// BindDevice binds one device to its first public key.
func (r *DeviceKeyRotation) BindDevice(deviceID, publicKey string) (KeyGeneration, error) {
	if isBlank(deviceID) || isBlank(publicKey) {
		return KeyGeneration{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, exists := r.devices[deviceID]
	if exists && device.Bound {
		return KeyGeneration{}, ErrDeviceExists
	}
	if !exists {
		if r.devices == nil {
			r.devices = make(map[string]*deviceState)
		}
		device = &deviceState{ID: deviceID, NextGeneration: 1}
		r.devices[deviceID] = device
	}
	if r.cfg.MaxGenerationsPerDevice > 0 && len(device.Generations) >= r.cfg.MaxGenerationsPerDevice {
		return KeyGeneration{}, ErrGenerationBudget
	}

	generation := KeyGeneration{
		DeviceID:      deviceID,
		Generation:    device.NextGeneration,
		PublicKey:     publicKey,
		Fingerprint:   fingerprint(publicKey),
		CanSign:       true,
		ActivatedStep: r.step,
	}
	device.NextGeneration++
	device.Bound = true
	device.Generations = append(device.Generations, generation)
	return generation, nil
}

// RotationProof produces the registration proof that the current signing key
// must supply when a rotation is started.
func (r *DeviceKeyRotation) RotationProof(deviceID, newPublicKey string) (string, error) {
	if isBlank(deviceID) || isBlank(newPublicKey) {
		return "", ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return "", ErrDeviceUnknown
	}
	active, ok := activeGeneration(device)
	if !ok {
		if hasVerifyOnlyGeneration(device) {
			return "", ErrKeyVerifyOnly
		}
		return "", ErrNoActiveKey
	}
	return makeRotationProof(active, newPublicKey), nil
}

// BeginRotation registers a new public key as pending after checking its
// registration proof.
func (r *DeviceKeyRotation) BeginRotation(deviceID, newPublicKey, proof string) (KeyGeneration, error) {
	if isBlank(deviceID) || isBlank(newPublicKey) {
		return KeyGeneration{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return KeyGeneration{}, ErrDeviceUnknown
	}
	if _, ok := pendingGeneration(device); ok {
		return KeyGeneration{}, ErrRotationPending
	}
	active, ok := activeGeneration(device)
	if !ok {
		if hasVerifyOnlyGeneration(device) {
			return KeyGeneration{}, ErrKeyVerifyOnly
		}
		return KeyGeneration{}, ErrNoActiveKey
	}
	if active.PublicKey == newPublicKey {
		return KeyGeneration{}, ErrKeyUnchanged
	}
	if r.cfg.MaxGenerationsPerDevice > 0 && len(device.Generations) >= r.cfg.MaxGenerationsPerDevice {
		return KeyGeneration{}, ErrGenerationBudget
	}
	if proof == "" || !secureEqual(makeRotationProof(active, newPublicKey), proof) {
		return KeyGeneration{}, ErrProofInvalid
	}

	deadline := r.step + r.cfg.OverlapSteps
	for i := range device.Generations {
		generation := &device.Generations[i]
		if generation.CanSign {
			generation.CanSign = false
			generation.VerifyOnly = true
			generation.OverlapDeadline = deadline
		}
	}

	generation := KeyGeneration{
		DeviceID:        deviceID,
		Generation:      device.NextGeneration,
		PublicKey:       newPublicKey,
		Fingerprint:     fingerprint(newPublicKey),
		Pending:         true,
		OverlapDeadline: deadline,
	}
	device.NextGeneration++
	device.Generations = append(device.Generations, generation)
	return generation, nil
}

// ConfirmationProof produces the proof that only the pending key can give.
func (r *DeviceKeyRotation) ConfirmationProof(deviceID, challenge string) (string, error) {
	if isBlank(deviceID) || isBlank(challenge) {
		return "", ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return "", ErrDeviceUnknown
	}
	pending, ok := pendingGeneration(device)
	if !ok {
		return "", ErrNoPendingRotation
	}
	return makeConfirmationProof(pending, challenge), nil
}

// ConfirmGeneration activates the pending generation and retires the previous
// one in one state transition.
func (r *DeviceKeyRotation) ConfirmGeneration(deviceID, challenge, proof string) (KeyGeneration, error) {
	if isBlank(deviceID) || isBlank(challenge) {
		return KeyGeneration{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return KeyGeneration{}, ErrDeviceUnknown
	}
	pendingIndex, ok := pendingGenerationIndex(device)
	if !ok {
		return KeyGeneration{}, ErrNoPendingRotation
	}
	pending := device.Generations[pendingIndex]
	if proof == "" || !secureEqual(makeConfirmationProof(&pending, challenge), proof) {
		return KeyGeneration{}, ErrProofInvalid
	}

	for i := range device.Generations {
		generation := &device.Generations[i]
		if i == pendingIndex {
			generation.Pending = false
			generation.CanSign = true
			generation.VerifyOnly = false
			generation.Retired = false
			generation.ActivatedStep = r.step
			continue
		}
		if !generation.Retired {
			generation.CanSign = false
			generation.Pending = false
			generation.VerifyOnly = false
			generation.Retired = true
			generation.RetiredStep = r.step
		}
	}
	device.Bound = true
	return device.Generations[pendingIndex], nil
}

// SignWithActiveKey signs a message with the only signing generation.
func (r *DeviceKeyRotation) SignWithActiveKey(deviceID, message string) (string, error) {
	if isBlank(deviceID) {
		return "", ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return "", ErrDeviceUnknown
	}
	active, ok := activeGeneration(device)
	if !ok {
		if hasVerifyOnlyGeneration(device) {
			return "", ErrKeyVerifyOnly
		}
		return "", ErrNoActiveKey
	}
	return makeSignature(active, message), nil
}

// VerifySignature verifies a message against one generation.
func (r *DeviceKeyRotation) VerifySignature(deviceID string, generation int, message, signature string) (bool, error) {
	if isBlank(deviceID) {
		return false, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return false, ErrDeviceUnknown
	}
	key, ok := lookupGenerationUnlocked(device, generation)
	if !ok {
		return false, ErrGenerationUnknown
	}
	return secureEqual(makeSignature(&key, message), signature), nil
}

// ActiveKey returns the generation that may currently sign.
func (r *DeviceKeyRotation) ActiveKey(deviceID string) (KeyGeneration, error) {
	if isBlank(deviceID) {
		return KeyGeneration{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return KeyGeneration{}, ErrDeviceUnknown
	}
	active, ok := activeGeneration(device)
	if !ok {
		return KeyGeneration{}, ErrNoActiveKey
	}
	return *active, nil
}

// LookupGeneration returns one generation of one device.
func (r *DeviceKeyRotation) LookupGeneration(deviceID string, generation int) (KeyGeneration, bool) {
	if isBlank(deviceID) {
		return KeyGeneration{}, false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return KeyGeneration{}, false
	}
	return lookupGenerationUnlocked(device, generation)
}

// Generations returns every generation of one device ordered by generation
// number.
func (r *DeviceKeyRotation) Generations(deviceID string) ([]KeyGeneration, error) {
	if isBlank(deviceID) {
		return nil, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return nil, ErrDeviceUnknown
	}
	generations := append([]KeyGeneration(nil), device.Generations...)
	sort.Slice(generations, func(i, j int) bool {
		return generations[i].Generation < generations[j].Generation
	})
	return generations, nil
}

// ResetDevice retires every generation of one device as read-only history and
// leaves the device unbound.
func (r *DeviceKeyRotation) ResetDevice(deviceID string) error {
	if isBlank(deviceID) {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return ErrDeviceUnknown
	}
	for i := range device.Generations {
		generation := &device.Generations[i]
		if !generation.Retired {
			generation.Retired = true
			generation.RetiredStep = r.step
		}
		generation.Pending = false
		generation.CanSign = false
		generation.VerifyOnly = false
	}
	device.Bound = false
	return nil
}

// Stats reports device and generation counters.
func (r *DeviceKeyRotation) Stats() DeviceKeyStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := DeviceKeyStats{Devices: len(r.devices)}
	for _, device := range r.devices {
		for _, generation := range device.Generations {
			stats.Generations++
			if generation.Pending {
				stats.Pending++
			}
			if generation.Retired {
				stats.Retired++
			}
			if generation.CanSign {
				stats.ActiveKeys++
			}
		}
	}
	return stats
}

// Snapshot exports devices, generations, flags and the current step.
func (r *DeviceKeyRotation) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	envelope := snapshotEnvelope{
		Format:  snapshotFormat,
		Version: snapshotVersion,
		Config:  r.cfg,
		Step:    r.step,
		Devices: make([]snapshotDevice, 0, len(r.devices)),
	}

	deviceIDs := make([]string, 0, len(r.devices))
	for deviceID := range r.devices {
		deviceIDs = append(deviceIDs, deviceID)
	}
	sort.Strings(deviceIDs)
	for _, deviceID := range deviceIDs {
		device := r.devices[deviceID]
		generations := append([]KeyGeneration(nil), device.Generations...)
		sort.Slice(generations, func(i, j int) bool {
			return generations[i].Generation < generations[j].Generation
		})
		envelope.Devices = append(envelope.Devices, snapshotDevice{
			DeviceID:       device.ID,
			Bound:          device.Bound,
			NextGeneration: device.NextGeneration,
			Generations:    generations,
		})
	}

	return json.Marshal(envelope)
}

// Restore replaces the whole rotation state from a snapshot.
func (r *DeviceKeyRotation) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Format != snapshotFormat || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	devices := make(map[string]*deviceState, len(envelope.Devices))
	for _, snapshot := range envelope.Devices {
		if isBlank(snapshot.DeviceID) || snapshot.NextGeneration <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := devices[snapshot.DeviceID]; exists {
			return ErrBadSnapshot
		}
		if len(snapshot.Generations) == 0 {
			return ErrBadSnapshot
		}

		generations := append([]KeyGeneration(nil), snapshot.Generations...)
		sort.Slice(generations, func(i, j int) bool {
			return generations[i].Generation < generations[j].Generation
		})

		lastGeneration := 0
		pendingCount := 0
		activeCount := 0
		verifyOnlyCount := 0
		for _, generation := range generations {
			if generation.Generation <= lastGeneration || generation.DeviceID != snapshot.DeviceID {
				return ErrBadSnapshot
			}
			lastGeneration = generation.Generation
			if isBlank(generation.PublicKey) || generation.Fingerprint != fingerprint(generation.PublicKey) {
				return ErrBadSnapshot
			}
			if lifecycleFlagCount(generation) != 1 {
				return ErrBadSnapshot
			}
			switch {
			case generation.Pending:
				pendingCount++
			case generation.CanSign:
				activeCount++
			case generation.VerifyOnly:
				verifyOnlyCount++
			}
		}
		if snapshot.NextGeneration <= lastGeneration || snapshot.NextGeneration != lastGeneration+1 {
			return ErrBadSnapshot
		}
		if snapshot.Bound {
			switch {
			case pendingCount > 1 || activeCount > 1:
				return ErrBadSnapshot
			case pendingCount == 1 && activeCount != 0:
				return ErrBadSnapshot
			case pendingCount == 0 && activeCount != 1:
				return ErrBadSnapshot
			case activeCount == 1 && verifyOnlyCount != 0:
				return ErrBadSnapshot
			}
			if pendingCount == 1 && verifyOnlyCount == 0 {
				return ErrBadSnapshot
			}
		} else if pendingCount != 0 || activeCount != 0 || verifyOnlyCount != 0 {
			return ErrBadSnapshot
		}

		devices[snapshot.DeviceID] = &deviceState{
			ID:             snapshot.DeviceID,
			Bound:          snapshot.Bound,
			NextGeneration: snapshot.NextGeneration,
			Generations:    generations,
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = envelope.Config
	r.step = envelope.Step
	r.devices = devices
	return nil
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func fingerprint(publicKey string) string {
	sum := sha256.Sum256([]byte(publicKey))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func secureEqual(expected, actual string) bool {
	return hmac.Equal([]byte(expected), []byte(actual))
}

func proofMAC(key, domain, deviceID string, generation int, payload string) string {
	mac := hmac.New(sha256.New, []byte(key))
	parts := []string{domain, deviceID, strconv.Itoa(generation), payload}
	for _, part := range parts {
		mac.Write([]byte(strconv.Itoa(len(part))))
		mac.Write([]byte(":"))
		mac.Write([]byte(part))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func makeRotationProof(active *KeyGeneration, newPublicKey string) string {
	return proofMAC(active.PublicKey, "device-rotation-registration", active.DeviceID, active.Generation, newPublicKey)
}

func makeConfirmationProof(pending *KeyGeneration, challenge string) string {
	return proofMAC(pending.PublicKey, "device-rotation-confirmation", pending.DeviceID, pending.Generation, challenge)
}

func makeSignature(generation *KeyGeneration, message string) string {
	return proofMAC(generation.PublicKey, "device-credential-signature", generation.DeviceID, generation.Generation, message)
}

func activeGeneration(device *deviceState) (*KeyGeneration, bool) {
	for i := range device.Generations {
		if device.Generations[i].CanSign {
			return &device.Generations[i], true
		}
	}
	return nil, false
}

func pendingGeneration(device *deviceState) (*KeyGeneration, bool) {
	index, ok := pendingGenerationIndex(device)
	if !ok {
		return nil, false
	}
	return &device.Generations[index], true
}

func pendingGenerationIndex(device *deviceState) (int, bool) {
	for i := range device.Generations {
		if device.Generations[i].Pending {
			return i, true
		}
	}
	return 0, false
}

func hasVerifyOnlyGeneration(device *deviceState) bool {
	for i := range device.Generations {
		if device.Generations[i].VerifyOnly {
			return true
		}
	}
	return false
}

func lookupGenerationUnlocked(device *deviceState, generation int) (KeyGeneration, bool) {
	for i := range device.Generations {
		if device.Generations[i].Generation == generation {
			return device.Generations[i], true
		}
	}
	return KeyGeneration{}, false
}

func lifecycleFlagCount(generation KeyGeneration) int {
	count := 0
	if generation.Pending {
		count++
	}
	if generation.CanSign {
		count++
	}
	if generation.VerifyOnly {
		count++
	}
	if generation.Retired {
		count++
	}
	return count
}
