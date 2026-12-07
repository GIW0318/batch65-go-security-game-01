package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// DeviceKeyRotation owns device bindings and their key generations.
type DeviceKeyRotation struct {
	cfg  DeviceKeyConfig
	step int
	mu   sync.Mutex
}

// NewDeviceKeyRotation builds an empty rotation state with the given bounds.
func NewDeviceKeyRotation(cfg DeviceKeyConfig) *DeviceKeyRotation {
	return &DeviceKeyRotation{cfg: cfg}
}

// Config returns the bounds the rotation state was built with.
func (r *DeviceKeyRotation) Config() DeviceKeyConfig {
	return r.cfg
}

// SetStep moves the module step forward.
func (r *DeviceKeyRotation) SetStep(step int) error {
	return errNotImplemented
}

// BindDevice binds one device to its first public key.
func (r *DeviceKeyRotation) BindDevice(deviceID, publicKey string) (KeyGeneration, error) {
	return KeyGeneration{}, errNotImplemented
}

// RotationProof produces the registration proof that the current signing key
// must supply when a rotation is started.
func (r *DeviceKeyRotation) RotationProof(deviceID, newPublicKey string) (string, error) {
	return "", errNotImplemented
}

// BeginRotation registers a new public key as pending after checking its
// registration proof.
func (r *DeviceKeyRotation) BeginRotation(deviceID, newPublicKey, proof string) (KeyGeneration, error) {
	return KeyGeneration{}, errNotImplemented
}

// ConfirmationProof produces the proof that only the pending key can give.
func (r *DeviceKeyRotation) ConfirmationProof(deviceID, challenge string) (string, error) {
	return "", errNotImplemented
}

// ConfirmGeneration activates the pending generation and retires the previous
// one in one state transition.
func (r *DeviceKeyRotation) ConfirmGeneration(deviceID, challenge, proof string) (KeyGeneration, error) {
	return KeyGeneration{}, errNotImplemented
}

// SignWithActiveKey signs a message with the only signing generation.
func (r *DeviceKeyRotation) SignWithActiveKey(deviceID, message string) (string, error) {
	return "", errNotImplemented
}

// VerifySignature verifies a message against one generation.
func (r *DeviceKeyRotation) VerifySignature(deviceID string, generation int, message, signature string) (bool, error) {
	return false, errNotImplemented
}

// ActiveKey returns the generation that may currently sign.
func (r *DeviceKeyRotation) ActiveKey(deviceID string) (KeyGeneration, error) {
	return KeyGeneration{}, errNotImplemented
}

// LookupGeneration returns one generation of one device.
func (r *DeviceKeyRotation) LookupGeneration(deviceID string, generation int) (KeyGeneration, bool) {
	return KeyGeneration{}, false
}

// Generations returns every generation of one device ordered by generation
// number.
func (r *DeviceKeyRotation) Generations(deviceID string) ([]KeyGeneration, error) {
	return nil, errNotImplemented
}

// ResetDevice retires every generation of one device as read-only history and
// leaves the device unbound.
func (r *DeviceKeyRotation) ResetDevice(deviceID string) error {
	return errNotImplemented
}

// Stats reports device and generation counters.
func (r *DeviceKeyRotation) Stats() DeviceKeyStats {
	return DeviceKeyStats{}
}

// Snapshot exports devices, generations, flags and the current step.
func (r *DeviceKeyRotation) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole rotation state from a snapshot.
func (r *DeviceKeyRotation) Restore(data []byte) error {
	return errNotImplemented
}
