package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"sync"
)

// Errors reported while maintaining the multisample zone table.
var (
	ErrInvalidZone   = errors.New("invalid zone")
	ErrZoneExists    = errors.New("zone already registered")
	ErrZoneTableFull = errors.New("zone table exceeds its budget")
	ErrInvalidNote   = errors.New("invalid note request")
	ErrBadSnapshot   = errors.New("malformed zone table snapshot")
)

// ZoneSpec describes one sample zone and its round-robin membership.
type ZoneSpec struct {
	ZoneID       int
	LowPitch     int
	HighPitch    int
	LowVelocity  int
	HighVelocity int
	RootPitch    int
	TuneCents    float64
	RRGroup      string
}

// NoteRequest is one note-on request that needs a zone selection.
type NoteRequest struct {
	RequestID string
	Pitch     int
	Velocity  int
	MaxLayers int
}

// ZoneLayer is one participating zone and its normalized layer weight.
type ZoneLayer struct {
	ZoneID    int
	Weight    float64
	RootPitch int
	TuneCents float64
}

// NoteSelection is the immutable selection produced for one note request.
type NoteSelection struct {
	RequestID   string
	Generation  int
	Layers      []ZoneLayer
	PrimaryZone int
	RRGroup     string
}

// ResolverConfig carries the layer and zone table bounds.
type ResolverConfig struct {
	MaxLayersPerNote int
	MaxZones         int
}

// ResolverStats reports the zone table and selection counters.
type ResolverStats struct {
	Zones           int
	Generation      int
	Requests        int
	EmptySelections int
	RRCursors       int
	Replays         int
}

// MultisampleZoneResolver owns the zone table, the layer weighting and the
// per-group round-robin cursors.
type MultisampleZoneResolver struct {
	cfg ResolverConfig
	mu  sync.Mutex

	zones           map[int]ZoneSpec
	generation      int
	cursors         map[string]int
	sounded         map[string]NoteSelection
	requests        int
	emptySelections int
	replays         int
}

// NewMultisampleZoneResolver builds an empty resolver.
func NewMultisampleZoneResolver(cfg ResolverConfig) *MultisampleZoneResolver {
	return &MultisampleZoneResolver{
		cfg:     cfg,
		zones:   make(map[int]ZoneSpec),
		cursors: make(map[string]int),
		sounded: make(map[string]NoteSelection),
	}
}

// Config returns the bounds the resolver was built with.
func (r *MultisampleZoneResolver) Config() ResolverConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// RegisterZone adds one zone to the table and returns the new generation.
func (r *MultisampleZoneResolver) RegisterZone(spec ZoneSpec) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !validZone(spec) {
		return 0, ErrInvalidZone
	}
	if _, ok := r.zones[spec.ZoneID]; ok {
		return 0, ErrZoneExists
	}
	if r.maxZones() > 0 && len(r.zones) >= r.maxZones() {
		return 0, ErrZoneTableFull
	}
	r.zones[spec.ZoneID] = spec
	r.generation++
	return r.generation, nil
}

// ReplaceZones atomically replaces the whole zone table.
func (r *MultisampleZoneResolver) ReplaceZones(zones []ZoneSpec) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	replacement := make(map[int]ZoneSpec, len(zones))
	for _, spec := range zones {
		if !validZone(spec) {
			return 0, ErrInvalidZone
		}
		if _, ok := replacement[spec.ZoneID]; ok {
			return 0, ErrZoneExists
		}
		replacement[spec.ZoneID] = spec
	}
	if r.maxZones() > 0 && len(replacement) > r.maxZones() {
		return 0, ErrZoneTableFull
	}
	r.zones = replacement
	r.generation++
	return r.generation, nil
}

// LookupZone returns one registered zone.
func (r *MultisampleZoneResolver) LookupZone(zoneID int) (ZoneSpec, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	spec, ok := r.zones[zoneID]
	return spec, ok
}

// Select resolves one note request into a deterministically weighted layer
// set and advances the round-robin cursor of the involved group.
func (r *MultisampleZoneResolver) Select(req NoteRequest) (NoteSelection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if prior, ok := r.sounded[req.RequestID]; ok {
		r.replays++
		return cloneSelection(prior), nil
	}
	if !validNote(req) {
		return NoteSelection{}, ErrInvalidNote
	}

	covering := r.coveringZones(req.Pitch, req.Velocity)

	var nonRR []ZoneSpec
	groups := make(map[string][]ZoneSpec)
	for _, spec := range covering {
		if spec.RRGroup == "" {
			nonRR = append(nonRR, spec)
			continue
		}
		groups[spec.RRGroup] = append(groups[spec.RRGroup], spec)
	}

	groupNames := make([]string, 0, len(groups))
	for group := range groups {
		groupNames = append(groupNames, group)
	}
	sort.Strings(groupNames)

	participants := make([]ZoneSpec, 0, len(nonRR)+len(groupNames))
	participants = append(participants, nonRR...)
	for _, group := range groupNames {
		variants := groups[group]
		selected := chooseVariant(variants, r.cursors[group])
		r.cursors[group] = selected.ZoneID
		participants = append(participants, selected)
	}

	weighted := make([]weightedZone, 0, len(participants))
	for _, spec := range participants {
		weighted = append(weighted, weightedZone{
			spec: spec,
			raw:  zoneRawWeight(spec, req.Pitch),
		})
	}
	sort.SliceStable(weighted, func(i, j int) bool {
		if weighted[i].raw != weighted[j].raw {
			return weighted[i].raw > weighted[j].raw
		}
		return weighted[i].spec.ZoneID < weighted[j].spec.ZoneID
	})

	if limit := r.layerLimit(req.MaxLayers); limit > 0 && len(weighted) > limit {
		weighted = weighted[:limit]
	}

	layers := make([]ZoneLayer, 0, len(weighted))
	if len(weighted) > 0 {
		sum := 0.0
		for _, item := range weighted {
			sum += item.raw
		}
		if !finitePositive(sum) {
			equal := 1.0 / float64(len(weighted))
			for _, item := range weighted {
				layers = append(layers, ZoneLayer{
					ZoneID:    item.spec.ZoneID,
					Weight:    equal,
					RootPitch: item.spec.RootPitch,
					TuneCents: item.spec.TuneCents,
				})
			}
		} else {
			for _, item := range weighted {
				layers = append(layers, ZoneLayer{
					ZoneID:    item.spec.ZoneID,
					Weight:    item.raw / sum,
					RootPitch: item.spec.RootPitch,
					TuneCents: item.spec.TuneCents,
				})
			}
		}
	}

	selection := NoteSelection{
		RequestID:  req.RequestID,
		Generation: r.generation,
		Layers:     layers,
	}
	if len(layers) > 0 {
		selection.PrimaryZone = layers[0].ZoneID
		for _, layer := range layers {
			spec, ok := findSpec(covering, layer.ZoneID)
			if !ok || spec.RRGroup == "" {
				continue
			}
			selection.RRGroup = spec.RRGroup
			break
		}
	}

	r.sounded[req.RequestID] = cloneSelection(selection)
	r.requests++
	if len(layers) == 0 {
		r.emptySelections++
	}
	return cloneSelection(selection), nil
}

// Sounded returns the stored selection of an earlier request.
func (r *MultisampleZoneResolver) Sounded(requestID string) (NoteSelection, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	selection, ok := r.sounded[requestID]
	if !ok {
		return NoteSelection{}, false
	}
	return cloneSelection(selection), true
}

// RRPosition returns the last zone selected in one round-robin group.
func (r *MultisampleZoneResolver) RRPosition(group string) (int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	position, ok := r.cursors[group]
	return position, ok
}

// ExplainCoverage returns the sorted zone identifiers covering one point.
func (r *MultisampleZoneResolver) ExplainCoverage(pitch, velocity int) ([]int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if pitch < 0 || pitch > 127 || velocity < 0 || velocity > 127 {
		return nil, ErrInvalidNote
	}
	covering := r.coveringZones(pitch, velocity)
	ids := make([]int, 0, len(covering))
	for _, spec := range covering {
		ids = append(ids, spec.ZoneID)
	}
	return ids, nil
}

// Generation returns the current zone table generation.
func (r *MultisampleZoneResolver) Generation() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.generation
}

// Stats reports the zone table and selection counters.
func (r *MultisampleZoneResolver) Stats() ResolverStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return ResolverStats{
		Zones:           len(r.zones),
		Generation:      r.generation,
		Requests:        r.requests,
		EmptySelections: r.emptySelections,
		RRCursors:       len(r.cursors),
		Replays:         r.replays,
	}
}

const (
	snapshotMagic   = "gsb/multisample-zone-resolver"
	snapshotVersion = 1
)

type snapshotData struct {
	Zones           []ZoneSpec      `json:"zones"`
	Generation      int             `json:"generation"`
	Cursors         map[string]int  `json:"cursors"`
	Sounded         []NoteSelection `json:"sounded"`
	Requests        int             `json:"requests"`
	EmptySelections int             `json:"empty_selections"`
	Replays         int             `json:"replays"`
}

type snapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	Data     json.RawMessage `json:"data"`
}

// Snapshot exports the zone table, the cursors and the stored selections.
func (r *MultisampleZoneResolver) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	data := snapshotData{
		Zones:           make([]ZoneSpec, 0, len(r.zones)),
		Generation:      r.generation,
		Cursors:         make(map[string]int, len(r.cursors)),
		Sounded:         make([]NoteSelection, 0, len(r.sounded)),
		Requests:        r.requests,
		EmptySelections: r.emptySelections,
		Replays:         r.replays,
	}
	ids := make([]int, 0, len(r.zones))
	for id := range r.zones {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		data.Zones = append(data.Zones, r.zones[id])
	}
	for group, position := range r.cursors {
		data.Cursors[group] = position
	}
	requestIDs := make([]string, 0, len(r.sounded))
	for id := range r.sounded {
		requestIDs = append(requestIDs, id)
	}
	sort.Strings(requestIDs)
	for _, id := range requestIDs {
		data.Sounded = append(data.Sounded, cloneSelection(r.sounded[id]))
	}

	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	envelope := snapshotEnvelope{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Checksum: hex.EncodeToString(sum[:]),
		Data:     raw,
	}
	return json.Marshal(envelope)
}

// Restore replaces the resolver state from a snapshot.
func (r *MultisampleZoneResolver) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if len(envelope.Data) == 0 {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Data)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return ErrBadSnapshot
	}

	var state snapshotData
	if err := json.Unmarshal(envelope.Data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Generation < 0 || state.Requests < 0 || state.EmptySelections < 0 || state.Replays < 0 {
		return ErrBadSnapshot
	}
	if state.Requests != len(state.Sounded) || state.EmptySelections > state.Requests {
		return ErrBadSnapshot
	}
	zones := make(map[int]ZoneSpec, len(state.Zones))
	for _, spec := range state.Zones {
		if !validZone(spec) {
			return ErrBadSnapshot
		}
		if _, ok := zones[spec.ZoneID]; ok {
			return ErrBadSnapshot
		}
		zones[spec.ZoneID] = spec
	}
	if r.maxZones() > 0 && len(zones) > r.maxZones() {
		return ErrBadSnapshot
	}
	cursors := make(map[string]int, len(state.Cursors))
	for group, position := range state.Cursors {
		if group == "" || position <= 0 {
			return ErrBadSnapshot
		}
		cursors[group] = position
	}
	sounded := make(map[string]NoteSelection, len(state.Sounded))
	for _, selection := range state.Sounded {
		if selection.Generation < 0 || selection.Generation > state.Generation {
			return ErrBadSnapshot
		}
		if _, ok := sounded[selection.RequestID]; ok {
			return ErrBadSnapshot
		}
		if !validSelection(selection) {
			return ErrBadSnapshot
		}
		clone := cloneSelection(selection)
		if clone.Layers == nil {
			clone.Layers = []ZoneLayer{}
		}
		sounded[selection.RequestID] = clone
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.zones = zones
	r.generation = state.Generation
	r.cursors = cursors
	r.sounded = sounded
	r.requests = state.Requests
	r.emptySelections = state.EmptySelections
	r.replays = state.Replays
	return nil
}

type weightedZone struct {
	spec ZoneSpec
	raw  float64
}

func validZone(spec ZoneSpec) bool {
	if spec.ZoneID <= 0 {
		return false
	}
	if spec.LowPitch < 0 || spec.HighPitch < 0 || spec.LowPitch > spec.HighPitch {
		return false
	}
	if spec.LowVelocity < 0 || spec.HighVelocity < 0 || spec.LowVelocity > spec.HighVelocity {
		return false
	}
	if spec.RootPitch < 0 || spec.RootPitch > 127 {
		return false
	}
	if math.IsNaN(spec.TuneCents) || math.IsInf(spec.TuneCents, 0) {
		return false
	}
	return true
}

func validNote(req NoteRequest) bool {
	if req.Pitch < 0 || req.Pitch > 127 {
		return false
	}
	if req.Velocity < 0 || req.Velocity > 127 {
		return false
	}
	return true
}

func validSelection(selection NoteSelection) bool {
	if selection.PrimaryZone < 0 {
		return false
	}
	if len(selection.Layers) == 0 {
		return selection.PrimaryZone == 0
	}
	if selection.PrimaryZone != selection.Layers[0].ZoneID {
		return false
	}
	for _, layer := range selection.Layers {
		if layer.ZoneID <= 0 {
			return false
		}
		if math.IsNaN(layer.Weight) || math.IsInf(layer.Weight, 0) || layer.Weight < 0 {
			return false
		}
		if math.IsNaN(layer.TuneCents) || math.IsInf(layer.TuneCents, 0) {
			return false
		}
	}
	return true
}

func (r *MultisampleZoneResolver) maxZones() int {
	if r.cfg.MaxZones <= 0 {
		return 0
	}
	return r.cfg.MaxZones
}

func (r *MultisampleZoneResolver) layerLimit(requestMax int) int {
	limit := 0
	if r.cfg.MaxLayersPerNote > 0 {
		limit = r.cfg.MaxLayersPerNote
	}
	if requestMax > 0 && (limit == 0 || requestMax < limit) {
		limit = requestMax
	}
	return limit
}

func (r *MultisampleZoneResolver) coveringZones(pitch, velocity int) []ZoneSpec {
	ids := make([]int, 0, len(r.zones))
	for id, spec := range r.zones {
		if pitch < spec.LowPitch || pitch > spec.HighPitch {
			continue
		}
		if velocity < spec.LowVelocity || velocity > spec.HighVelocity {
			continue
		}
		ids = append(ids, id)
	}
	sort.Ints(ids)
	covering := make([]ZoneSpec, 0, len(ids))
	for _, id := range ids {
		covering = append(covering, r.zones[id])
	}
	return covering
}

func chooseVariant(variants []ZoneSpec, cursor int) ZoneSpec {
	for _, spec := range variants {
		if spec.ZoneID > cursor {
			return spec
		}
	}
	return variants[0]
}

func zoneRawWeight(spec ZoneSpec, pitch int) float64 {
	center := (float64(spec.LowPitch) + float64(spec.HighPitch)) / 2.0
	distance := math.Abs(center - float64(pitch))
	detune := math.Abs(spec.TuneCents) / 100.0
	return 1.0 / (1.0 + distance + detune)
}

func finitePositive(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func findSpec(specs []ZoneSpec, zoneID int) (ZoneSpec, bool) {
	for _, spec := range specs {
		if spec.ZoneID == zoneID {
			return spec, true
		}
	}
	return ZoneSpec{}, false
}

func cloneSelection(selection NoteSelection) NoteSelection {
	clone := selection
	if selection.Layers != nil {
		clone.Layers = make([]ZoneLayer, len(selection.Layers))
		copy(clone.Layers, selection.Layers)
	}
	return clone
}
