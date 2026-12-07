package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Access is a bit set of Landlock access rights. Each bit corresponds to one
// right that a ruleset layer may handle and that a path rule may grant.
type Access uint32

const (
	AccessExecute Access = 1 << iota
	AccessWriteFile
	AccessReadFile
	AccessReadDir
	AccessRemoveFile
	AccessRemoveDir
	AccessMakeReg
	AccessMakeDir
	AccessMakeSym
	AccessRefer
	AccessTruncate
)

// AccessAll is the union of every defined access right.
const AccessAll Access = AccessExecute | AccessWriteFile | AccessReadFile |
	AccessReadDir | AccessRemoveFile | AccessRemoveDir | AccessMakeReg |
	AccessMakeDir | AccessMakeSym | AccessRefer | AccessTruncate

// Errors reported while stacking ruleset layers, resolving path rules and
// moving the stack through snapshots.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrNoNewPrivs     = errors.New("no_new_privs is not set")
	ErrPrivsLocked    = errors.New("no_new_privs cannot be cleared")
	ErrLayerLimit     = errors.New("layer limit reached")
	ErrRuleLimit      = errors.New("path rule limit reached")
	ErrWideningDenied = errors.New("layer or rule widens handled access")
	ErrLayerEffective = errors.New("layer is already effective")
	ErrUnknownLayer   = errors.New("unknown layer")
	ErrDuplicateLayer = errors.New("duplicate layer identifier")
	ErrDuplicateRule  = errors.New("duplicate path rule")
	ErrInvalidPath    = errors.New("invalid path")
	ErrNoPendingLayer = errors.New("no pending layer")
	ErrBadSnapshot    = errors.New("malformed ruleset snapshot")
)

// LandlockConfig bounds the ruleset stack. A non-positive MaxLayers or
// MaxRules means the corresponding dimension is unbounded.
type LandlockConfig struct {
	MaxLayers int
	MaxRules  int
}

// PathRule grants one access set to one absolute path. The grant extends to
// descendants of the path; a deeper rule overrides it for the paths it covers.
type PathRule struct {
	Path   string
	Access Access
}

// Layer is a read-only view of one layer in the stack. Rules keeps the order
// in which the rules were installed.
type Layer struct {
	ID        string
	Handled   Access
	Rules     []PathRule
	Effective bool
}

// LandlockStats reports stack occupancy and cumulative decisions. Layers,
// EffectiveLayers and Rules are derived from the current stack; the remaining
// fields count events since the ruleset was created.
type LandlockStats struct {
	Layers          int
	EffectiveLayers int
	Rules           int
	Installs        int
	Applies         int
	Rejects         int
	Inherits        int
	Execs           int
	Snapshots       int
	Restores        int
}

// LandlockRulesetInheritance owns a stack of Landlock ruleset layers, the
// handled access of each layer, the path rules they carry, the no_new_privs
// marker required for installation, and the cumulative statistics.
type LandlockRulesetInheritance struct {
	cfg LandlockConfig
	mu  sync.Mutex
}

// NewLandlockRulesetInheritance builds an empty ruleset stack with the given
// bounds.
func NewLandlockRulesetInheritance(cfg LandlockConfig) *LandlockRulesetInheritance {
	return &LandlockRulesetInheritance{cfg: cfg}
}

// Config returns the bounds the stack was created with.
func (x *LandlockRulesetInheritance) Config() LandlockConfig {
	return x.cfg
}

// SetNoNewPrivs enables the no_new_privs marker. Once enabled the marker
// cannot be cleared; repeated enabling is idempotent.
func (x *LandlockRulesetInheritance) SetNoNewPrivs(enable bool) error {
	return errNotImplemented
}

// NoNewPrivs reports whether the no_new_privs marker is set.
func (x *LandlockRulesetInheritance) NoNewPrivs() bool {
	return false
}

// InstallLayer appends a pending layer that handles the given access set.
func (x *LandlockRulesetInheritance) InstallLayer(id string, handled Access) (Layer, error) {
	return Layer{}, errNotImplemented
}

// AddPathRule adds one path rule to a pending layer.
func (x *LandlockRulesetInheritance) AddPathRule(layerID, path string, access Access) error {
	return errNotImplemented
}

// Apply makes every pending layer effective in one atomic step.
func (x *LandlockRulesetInheritance) Apply() (LandlockStats, error) {
	return LandlockStats{}, errNotImplemented
}

// EffectiveHandled returns the intersection of the handled access of all
// effective layers.
func (x *LandlockRulesetInheritance) EffectiveHandled() Access {
	return 0
}

// EffectiveAccess returns the access that remains for path after intersecting
// every effective layer.
func (x *LandlockRulesetInheritance) EffectiveAccess(path string) Access {
	return 0
}

// Allowed reports whether every requested access bit is granted to path.
func (x *LandlockRulesetInheritance) Allowed(path string, access Access) bool {
	return false
}

// Layer returns a copy of the named layer and whether it exists.
func (x *LandlockRulesetInheritance) Layer(id string) (Layer, bool) {
	return Layer{}, false
}

// Layers returns a copy of the layer stack in installation order.
func (x *LandlockRulesetInheritance) Layers() []Layer {
	return nil
}

// DeleteLayer removes a pending layer. Effective layers cannot be deleted.
func (x *LandlockRulesetInheritance) DeleteLayer(id string) error {
	return errNotImplemented
}

// ReplaceLayer replaces the handled access and the complete rule set of a
// pending layer.
func (x *LandlockRulesetInheritance) ReplaceLayer(id string, handled Access, rules []PathRule) (Layer, error) {
	return Layer{}, errNotImplemented
}

// Fork returns an independent copy of the ruleset that inherits the stack, the
// marker and the statistics.
func (x *LandlockRulesetInheritance) Fork() *LandlockRulesetInheritance {
	return nil
}

// Exec records an exec boundary. The marker, the stack and the effective
// access survive it.
func (x *LandlockRulesetInheritance) Exec() error {
	return errNotImplemented
}

// Stats reports stack occupancy and cumulative counters.
func (x *LandlockRulesetInheritance) Stats() LandlockStats {
	return LandlockStats{}
}

// Snapshot exports the configuration, the stack, the marker and the counters.
func (x *LandlockRulesetInheritance) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ruleset state from a snapshot.
func (x *LandlockRulesetInheritance) Restore(data []byte) error {
	return errNotImplemented
}
