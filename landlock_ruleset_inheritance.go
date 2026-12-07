package task

import (
	"encoding/json"
	"errors"
	"path"
	"strings"
	"sync"
)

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

// snapshotFormatVersion is the only snapshot envelope version accepted.
const snapshotFormatVersion = 1

// layerState is the mutable internal representation of one stack layer.
type layerState struct {
	id        string
	handled   Access
	rules     []PathRule
	effective bool
}

type snapshotRule struct {
	Path   string `json:"path"`
	Access Access `json:"access"`
}

type snapshotLayer struct {
	ID        string         `json:"id"`
	Handled   Access         `json:"handled"`
	Effective bool           `json:"effective"`
	Rules     []snapshotRule `json:"rules"`
}

type snapshotDoc struct {
	Version    int             `json:"version"`
	Config     LandlockConfig  `json:"config"`
	NoNewPrivs bool            `json:"no_new_privs"`
	Stats      LandlockStats   `json:"stats"`
	Layers     []snapshotLayer `json:"layers"`
}

// LandlockRulesetInheritance owns a stack of Landlock ruleset layers, the
// handled access of each layer, the path rules they carry, the no_new_privs
// marker required for installation, and the cumulative statistics.
type LandlockRulesetInheritance struct {
	cfg    LandlockConfig
	mu     sync.Mutex
	nnp    bool
	layers []*layerState
	stats  LandlockStats
}

// NewLandlockRulesetInheritance builds an empty ruleset stack with the given
// bounds.
func NewLandlockRulesetInheritance(cfg LandlockConfig) *LandlockRulesetInheritance {
	return &LandlockRulesetInheritance{cfg: cfg}
}

// Config returns the bounds the stack was created with.
func (x *LandlockRulesetInheritance) Config() LandlockConfig {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.cfg
}

// SetNoNewPrivs enables the no_new_privs marker. Once enabled the marker
// cannot be cleared; repeated enabling is idempotent.
func (x *LandlockRulesetInheritance) SetNoNewPrivs(enable bool) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if enable {
		x.nnp = true
		return nil
	}
	if x.nnp {
		x.stats.Rejects++
		return ErrPrivsLocked
	}
	return nil
}

// NoNewPrivs reports whether the no_new_privs marker is set.
func (x *LandlockRulesetInheritance) NoNewPrivs() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.nnp
}

// canonicalAbsPath reports whether p is a non-empty absolute path in canonical
// slash form: no "." or ".." segments, no repeated or trailing separators
// (the root "/" is canonical).
func canonicalAbsPath(p string) bool {
	if p == "" || !strings.HasPrefix(p, "/") {
		return false
	}
	return path.Clean(p) == p
}

// pathMatches reports whether a rule attached at rulePath covers target.
// Matching is boundary aware: "/data" covers "/data" and "/data/sub" but not
// the prefix-only sibling "/datax"; the root "/" covers every absolute path.
func pathMatches(rulePath, target string) bool {
	if rulePath == "/" {
		return true
	}
	if target == rulePath {
		return true
	}
	return strings.HasPrefix(target, rulePath+"/")
}

// layerDecision resolves the longest matching rule inside one layer. Each rule
// path is a directory prefix for its descendants; the deepest matching rule
// wins regardless of declaration order. A layer without a matching rule grants
// zero.
func layerDecision(l *layerState, target string) Access {
	best := -1
	bestLength := 0
	for i := range l.rules {
		rulePath := l.rules[i].Path
		if pathMatches(rulePath, target) && len(rulePath) > bestLength {
			best = i
			bestLength = len(rulePath)
		}
	}
	if best < 0 {
		return 0
	}
	return l.rules[best].Access
}

// intersectionHandled returns the bitwise intersection of the handled sets of
// the given layers. An empty stack intersects to zero (fail closed).
func intersectionHandled(layers []*layerState) Access {
	if len(layers) == 0 {
		return 0
	}
	handled := layers[0].handled
	for _, layer := range layers[1:] {
		handled &= layer.handled
	}
	return handled
}

// statsViewLocked derives the occupancy fields and returns a copy of the
// statistics. The caller must hold x.mu.
func (x *LandlockRulesetInheritance) statsViewLocked() LandlockStats {
	stats := x.stats
	stats.Layers = len(x.layers)
	effectiveLayers := 0
	totalRules := 0
	for _, layer := range x.layers {
		if layer.effective {
			effectiveLayers++
		}
		totalRules += len(layer.rules)
	}
	stats.EffectiveLayers = effectiveLayers
	stats.Rules = totalRules
	return stats
}

// layerView builds an independent read-only copy of a layer and its rules.
func layerView(layer *layerState) Layer {
	rules := make([]PathRule, len(layer.rules))
	copy(rules, layer.rules)
	return Layer{
		ID:        layer.id,
		Handled:   layer.handled,
		Rules:     rules,
		Effective: layer.effective,
	}
}

// findLayerLocked returns the layer with the given id or nil. The caller must
// hold x.mu.
func (x *LandlockRulesetInheritance) findLayerLocked(id string) *layerState {
	for _, layer := range x.layers {
		if layer.id == id {
			return layer
		}
	}
	return nil
}

// totalRulesLocked counts every path rule across the stack.
func (x *LandlockRulesetInheritance) totalRulesLocked() int {
	total := 0
	for _, layer := range x.layers {
		total += len(layer.rules)
	}
	return total
}

// InstallLayer appends a pending layer that handles the given access set. The
// handled set must narrow the intersection of every layer already on the
// stack; widening is rejected without touching the stack.
func (x *LandlockRulesetInheritance) InstallLayer(id string, handled Access) (Layer, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	if !x.nnp {
		x.stats.Rejects++
		return Layer{}, ErrNoNewPrivs
	}
	if id == "" {
		x.stats.Rejects++
		return Layer{}, ErrInvalidRequest
	}
	if handled == 0 {
		x.stats.Rejects++
		return Layer{}, ErrInvalidRequest
	}
	if x.findLayerLocked(id) != nil {
		x.stats.Rejects++
		return Layer{}, ErrDuplicateLayer
	}
	if x.cfg.MaxLayers > 0 && len(x.layers) >= x.cfg.MaxLayers {
		x.stats.Rejects++
		return Layer{}, ErrLayerLimit
	}
	if len(x.layers) > 0 && handled&^intersectionHandled(x.layers) != 0 {
		x.stats.Rejects++
		return Layer{}, ErrWideningDenied
	}

	layer := &layerState{id: id, handled: handled, rules: []PathRule{}}
	x.layers = append(x.layers, layer)
	x.stats.Installs++
	return layerView(layer), nil
}

// AddPathRule adds one path rule to a pending layer. The path must be absolute
// and canonical, the access must be non-zero and within the layer's handled
// set, and the path must not already exist in that layer.
func (x *LandlockRulesetInheritance) AddPathRule(layerID, path string, access Access) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	if !x.nnp {
		x.stats.Rejects++
		return ErrNoNewPrivs
	}
	layer := x.findLayerLocked(layerID)
	if layer == nil {
		x.stats.Rejects++
		return ErrUnknownLayer
	}
	if !canonicalAbsPath(path) {
		x.stats.Rejects++
		return ErrInvalidPath
	}
	if access == 0 || access&^layer.handled != 0 {
		x.stats.Rejects++
		return ErrInvalidRequest
	}
	for _, rule := range layer.rules {
		if rule.Path == path {
			x.stats.Rejects++
			return ErrDuplicateRule
		}
	}
	if x.cfg.MaxRules > 0 && x.totalRulesLocked() >= x.cfg.MaxRules {
		x.stats.Rejects++
		return ErrRuleLimit
	}

	layer.rules = append(layer.rules, PathRule{Path: path, Access: access})
	return nil
}

// Apply makes every pending layer effective in one atomic step and returns
// the resulting statistics.
func (x *LandlockRulesetInheritance) Apply() (LandlockStats, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	if !x.nnp {
		x.stats.Rejects++
		return LandlockStats{}, ErrNoNewPrivs
	}
	pending := 0
	for _, layer := range x.layers {
		if !layer.effective {
			pending++
		}
	}
	if pending == 0 {
		x.stats.Rejects++
		return LandlockStats{}, ErrNoPendingLayer
	}

	for _, layer := range x.layers {
		layer.effective = true
	}
	x.stats.Applies++
	return x.statsViewLocked(), nil
}

// EffectiveHandled returns the intersection of the handled access of all
// effective layers.
func (x *LandlockRulesetInheritance) EffectiveHandled() Access {
	x.mu.Lock()
	defer x.mu.Unlock()

	effective := make([]*layerState, 0, len(x.layers))
	for _, layer := range x.layers {
		if layer.effective {
			effective = append(effective, layer)
		}
	}
	return intersectionHandled(effective)
}

// EffectiveAccess returns the access that remains for path after resolving the
// longest matching rule inside every effective layer and intersecting the
// per-layer decisions. Illegal paths and paths with no matching rule in any
// layer resolve to zero.
func (x *LandlockRulesetInheritance) EffectiveAccess(path string) Access {
	x.mu.Lock()
	defer x.mu.Unlock()

	if !canonicalAbsPath(path) {
		return 0
	}

	granted := Access(0)
	haveDecision := false
	for _, layer := range x.layers {
		if !layer.effective {
			continue
		}
		decision := layerDecision(layer, path)
		if !haveDecision {
			granted = decision
			haveDecision = true
		} else {
			granted &= decision
		}
		if granted == 0 {
			return 0
		}
	}
	if !haveDecision {
		return 0
	}
	return granted
}

// Allowed reports whether every requested access bit is granted to path.
func (x *LandlockRulesetInheritance) Allowed(path string, access Access) bool {
	return x.EffectiveAccess(path)&access == access
}

// Layer returns a copy of the named layer and whether it exists.
func (x *LandlockRulesetInheritance) Layer(id string) (Layer, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()

	layer := x.findLayerLocked(id)
	if layer == nil {
		return Layer{}, false
	}
	return layerView(layer), true
}

// Layers returns a copy of the layer stack in installation order.
func (x *LandlockRulesetInheritance) Layers() []Layer {
	x.mu.Lock()
	defer x.mu.Unlock()

	views := make([]Layer, 0, len(x.layers))
	for _, layer := range x.layers {
		views = append(views, layerView(layer))
	}
	return views
}

// DeleteLayer removes a pending layer. Effective layers cannot be deleted.
func (x *LandlockRulesetInheritance) DeleteLayer(id string) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	index := -1
	for i, layer := range x.layers {
		if layer.id == id {
			index = i
			break
		}
	}
	if index < 0 {
		x.stats.Rejects++
		return ErrUnknownLayer
	}
	if x.layers[index].effective {
		x.stats.Rejects++
		return ErrLayerEffective
	}

	copy(x.layers[index:], x.layers[index+1:])
	last := len(x.layers) - 1
	x.layers[last] = nil
	x.layers = x.layers[:last]
	return nil
}

// ReplaceLayer replaces the handled access and the complete rule set of a
// pending layer. The new handled set must narrow the intersection of the
// layers below; every replacement rule is re-validated and the total rule
// budget is enforced before the old state is touched.
func (x *LandlockRulesetInheritance) ReplaceLayer(id string, handled Access, rules []PathRule) (Layer, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	index := -1
	for i, layer := range x.layers {
		if layer.id == id {
			index = i
			break
		}
	}
	if index < 0 {
		x.stats.Rejects++
		return Layer{}, ErrUnknownLayer
	}
	current := x.layers[index]
	if current.effective {
		x.stats.Rejects++
		return Layer{}, ErrLayerEffective
	}
	if handled == 0 {
		x.stats.Rejects++
		return Layer{}, ErrInvalidRequest
	}

	newRules := make([]PathRule, 0, len(rules))
	seenPaths := make(map[string]struct{}, len(rules))
	for _, rule := range rules {
		if !canonicalAbsPath(rule.Path) {
			x.stats.Rejects++
			return Layer{}, ErrInvalidPath
		}
		if rule.Access == 0 || rule.Access&^handled != 0 {
			x.stats.Rejects++
			return Layer{}, ErrInvalidRequest
		}
		if _, duplicate := seenPaths[rule.Path]; duplicate {
			x.stats.Rejects++
			return Layer{}, ErrDuplicateRule
		}
		seenPaths[rule.Path] = struct{}{}
		newRules = append(newRules, PathRule{Path: rule.Path, Access: rule.Access})
	}

	if index > 0 && handled&^intersectionHandled(x.layers[:index]) != 0 {
		x.stats.Rejects++
		return Layer{}, ErrWideningDenied
	}

	replacementRules := len(newRules)
	totalRules := 0
	for i, layer := range x.layers {
		if i == index {
			totalRules += replacementRules
		} else {
			totalRules += len(layer.rules)
		}
	}
	if x.cfg.MaxRules > 0 && totalRules > x.cfg.MaxRules {
		x.stats.Rejects++
		return Layer{}, ErrRuleLimit
	}

	current.handled = handled
	current.rules = newRules
	return layerView(current), nil
}

// Fork returns an independent copy of the ruleset that inherits the stack, the
// marker and the statistics. The parent's inheritance counter records the
// fork; the two copies never share layer or rule storage.
func (x *LandlockRulesetInheritance) Fork() *LandlockRulesetInheritance {
	x.mu.Lock()
	defer x.mu.Unlock()

	child := &LandlockRulesetInheritance{
		cfg:    x.cfg,
		nnp:    x.nnp,
		stats:  x.stats,
		layers: make([]*layerState, 0, len(x.layers)),
	}
	for _, layer := range x.layers {
		copied := &layerState{
			id:        layer.id,
			handled:   layer.handled,
			effective: layer.effective,
			rules:     make([]PathRule, len(layer.rules)),
		}
		copy(copied.rules, layer.rules)
		child.layers = append(child.layers, copied)
	}

	x.stats.Inherits++
	return child
}

// Exec records an exec boundary. The marker, the stack and the effective
// access survive it; the exec counter is accumulated.
func (x *LandlockRulesetInheritance) Exec() error {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.stats.Execs++
	return nil
}

// Stats reports stack occupancy and cumulative counters.
func (x *LandlockRulesetInheritance) Stats() LandlockStats {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.statsViewLocked()
}

// Snapshot exports the configuration, the ordered stack with every layer's
// handled set, rules and effective flag, the marker and the counters as a
// versioned JSON payload.
func (x *LandlockRulesetInheritance) Snapshot() ([]byte, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	x.stats.Snapshots++
	doc := snapshotDoc{
		Version:    snapshotFormatVersion,
		Config:     x.cfg,
		NoNewPrivs: x.nnp,
		Stats:      x.statsViewLocked(),
		Layers:     make([]snapshotLayer, 0, len(x.layers)),
	}
	for _, layer := range x.layers {
		rules := make([]snapshotRule, 0, len(layer.rules))
		for _, rule := range layer.rules {
			rules = append(rules, snapshotRule{Path: rule.Path, Access: rule.Access})
		}
		doc.Layers = append(doc.Layers, snapshotLayer{
			ID:        layer.id,
			Handled:   layer.handled,
			Effective: layer.effective,
			Rules:     rules,
		})
	}

	return json.Marshal(doc)
}

// validateSnapshotDoc checks every invariant a snapshot must satisfy before
// the live state is replaced. It returns ErrBadSnapshot for any empty,
// unparseable, version-mismatched or chain-breaking payload.
func validateSnapshotDoc(doc *snapshotDoc) error {
	if doc.Version != snapshotFormatVersion {
		return ErrBadSnapshot
	}

	seenIDs := make(map[string]struct{}, len(doc.Layers))
	totalRules := 0
	chainIntersection := Access(0)

	for i, layer := range doc.Layers {
		if layer.ID == "" {
			return ErrBadSnapshot
		}
		if _, exists := seenIDs[layer.ID]; exists {
			return ErrBadSnapshot
		}
		seenIDs[layer.ID] = struct{}{}

		if layer.Handled == 0 {
			return ErrBadSnapshot
		}
		if i == 0 {
			chainIntersection = layer.Handled
		} else {
			if layer.Handled&^chainIntersection != 0 {
				return ErrBadSnapshot
			}
			chainIntersection &= layer.Handled
		}

		seenPaths := make(map[string]struct{}, len(layer.Rules))
		for _, rule := range layer.Rules {
			if !canonicalAbsPath(rule.Path) {
				return ErrBadSnapshot
			}
			if rule.Access == 0 || rule.Access&^layer.Handled != 0 {
				return ErrBadSnapshot
			}
			if _, duplicate := seenPaths[rule.Path]; duplicate {
				return ErrBadSnapshot
			}
			seenPaths[rule.Path] = struct{}{}
			totalRules++
		}
	}

	if doc.Config.MaxLayers > 0 && len(doc.Layers) > doc.Config.MaxLayers {
		return ErrBadSnapshot
	}
	if doc.Config.MaxRules > 0 && totalRules > doc.Config.MaxRules {
		return ErrBadSnapshot
	}
	return nil
}

// Restore replaces the whole ruleset state from a snapshot. Validation runs on
// a decoded copy; any failure returns ErrBadSnapshot and leaves the current
// stack, marker, configuration and statistics untouched.
func (x *LandlockRulesetInheritance) Restore(data []byte) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var doc snapshotDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshotDoc(&doc); err != nil {
		return err
	}

	layers := make([]*layerState, 0, len(doc.Layers))
	for _, snapshotLayer := range doc.Layers {
		rules := make([]PathRule, 0, len(snapshotLayer.Rules))
		for _, rule := range snapshotLayer.Rules {
			rules = append(rules, PathRule{Path: rule.Path, Access: rule.Access})
		}
		layers = append(layers, &layerState{
			id:        snapshotLayer.ID,
			handled:   snapshotLayer.Handled,
			rules:     rules,
			effective: snapshotLayer.Effective,
		})
	}

	x.cfg = doc.Config
	x.nnp = doc.NoNewPrivs
	x.layers = layers
	x.stats = doc.Stats
	x.stats.Restores++
	return nil
}
