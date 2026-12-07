package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"sync"
)

// Errors reported while validating and installing mix bus graphs.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrGraphCycle     = errors.New("bus graph contains a cycle")
	ErrGraphTooLarge  = errors.New("bus graph exceeds configured budget")
	ErrDuplicateSend  = errors.New("duplicate send between buses")
	ErrBusUnknown     = errors.New("bus not in the current graph")
	ErrBadSnapshot    = errors.New("malformed bus graph snapshot")
)

const snapshotFormat = "gsb/batch65-go-game-av-01/bus-graph-router"

// RouterConfig carries the hard bounds applied to every swap request.
type RouterConfig struct {
	MaxBuses int
	MaxSends int
}

// SendSpec is one directed send between two buses with its linear gain.
type SendSpec struct {
	From int
	To   int
	Gain float64
}

// SwapRequest is one complete target graph offered at an audio block boundary.
type SwapRequest struct {
	RequestID string
	Buses     []int
	Sends     []SendSpec
}

// SwapResult reports whether a swap request was accepted and which mix order
// the graph would expose once the next block begins.
type SwapResult struct {
	RequestID string
	Accepted  bool
	Order     []int
	Version   int
}

// BlockView is the immutable view a single audio block mixes with.
type BlockView struct {
	Block   int64
	Version int
	Order   []int
	Gains   map[int]float64
}

// BusStat reports the outgoing sends of one bus in the effective graph.
type BusStat struct {
	BusID int
	Sends int
	Gain  float64
}

// RouterStats reports the effective graph and the request counters.
type RouterStats struct {
	Block    int64
	Version  int
	Buses    int
	Sends    int
	Accepted int
	Rejected int
	Pending  bool
}

// busGraph is an immutable, fully derived graph. A block view only ever
// points at one whole busGraph, so readers cannot observe a partial swap.
type busGraph struct {
	buses      []int
	sends      []SendSpec
	order      []int
	edges      map[[2]int]float64
	outgoing   map[int][]int
	outSends   map[int]int
	outGain    map[int]float64
	busMembers map[int]struct{}
}

// BusGraphRouter owns the effective bus graph, the staged graph and the
// deterministic topological mix order used at audio block boundaries.
type BusGraphRouter struct {
	cfg RouterConfig
	mu  sync.Mutex

	effective *busGraph
	pending   *busGraph
	pendingID string

	version  int
	block    int64
	accepted int
	rejected int
}

// NewBusGraphRouter builds a router with an empty effective graph.
func NewBusGraphRouter(cfg RouterConfig) *BusGraphRouter {
	return &BusGraphRouter{
		cfg:       cfg,
		effective: emptyGraph(),
	}
}

// Config returns the bus and send bounds the router was built with.
func (r *BusGraphRouter) Config() RouterConfig {
	return r.cfg
}

// PlanOrder validates a candidate graph and returns its deterministic
// topological mix order without staging it.
func (r *BusGraphRouter) PlanOrder(buses []int, sends []SendSpec) ([]int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	graph, err := r.buildGraph(buses, sends)
	if err != nil {
		return nil, err
	}
	return cloneInts(graph.order), nil
}

// RequestSwap validates one complete graph, stages it for the next block
// boundary and reports the order and version it will expose.
func (r *BusGraphRouter) RequestSwap(req SwapRequest) (SwapResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	graph, err := r.buildGraph(req.Buses, req.Sends)
	if err != nil {
		r.rejected++
		return SwapResult{RequestID: req.RequestID, Accepted: false}, err
	}

	r.pending = graph
	r.pendingID = req.RequestID
	r.accepted++
	return SwapResult{
		RequestID: req.RequestID,
		Accepted:  true,
		Order:     cloneInts(graph.order),
		Version:   r.version + 1,
	}, nil
}

// StartBlock enters a new audio block, installing any staged graph. Block
// identifiers must strictly increase.
func (r *BusGraphRouter) StartBlock(block int64) (BlockView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if block <= r.block {
		return BlockView{}, ErrInvalidRequest
	}
	r.block = block
	if r.pending != nil {
		r.effective = r.pending
		r.pending = nil
		r.pendingID = ""
		r.version++
	}
	return r.blockViewLocked(), nil
}

// CurrentOrder returns the mix order of the effective graph.
func (r *BusGraphRouter) CurrentOrder() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneInts(r.effective.order)
}

// CurrentVersion returns the version of the effective graph.
func (r *BusGraphRouter) CurrentVersion() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.version
}

// SendGain returns the effective gain of one send.
func (r *BusGraphRouter) SendGain(fromBus, toBus int) (float64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	gain, ok := r.effective.edges[[2]int{fromBus, toBus}]
	return gain, ok
}

// MixWeight returns the sum of the outgoing send gains of one bus.
func (r *BusGraphRouter) MixWeight(bus int) (float64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.effective.busMembers[bus]; !ok {
		return 0, ErrBusUnknown
	}
	return r.effective.outGain[bus], nil
}

// PendingRequestID returns the identifier of the staged swap request, or an
// empty string when nothing is staged.
func (r *BusGraphRouter) PendingRequestID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending == nil {
		return ""
	}
	return r.pendingID
}

// BusDetail reports one bus of the effective graph.
func (r *BusGraphRouter) BusDetail(bus int) (BusStat, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.effective.busMembers[bus]; !ok {
		return BusStat{}, false
	}
	return BusStat{
		BusID: bus,
		Sends: r.effective.outSends[bus],
		Gain:  r.effective.outGain[bus],
	}, true
}

// Stats reports the effective graph size and the request counters.
func (r *BusGraphRouter) Stats() RouterStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return RouterStats{
		Block:    r.block,
		Version:  r.version,
		Buses:    len(r.effective.buses),
		Sends:    len(r.effective.sends),
		Accepted: r.accepted,
		Rejected: r.rejected,
		Pending:  r.pending != nil,
	}
}

type graphSnapshot struct {
	Buses []int      `json:"buses"`
	Sends []SendSpec `json:"sends"`
}

type pendingSnapshot struct {
	RequestID string        `json:"request_id"`
	Graph     graphSnapshot `json:"graph"`
}

type routerSnapshot struct {
	Format        string           `json:"format"`
	FormatVersion int              `json:"format_version"`
	Version       int              `json:"version"`
	Block         int64            `json:"block"`
	Accepted      int              `json:"accepted"`
	Rejected      int              `json:"rejected"`
	Current       *graphSnapshot   `json:"current"`
	Pending       *pendingSnapshot `json:"pending,omitempty"`
}

// Snapshot exports the effective graph, the staged graph and the counters.
func (r *BusGraphRouter) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	current := snapshotGraph(r.effective)
	snap := routerSnapshot{
		Format:        snapshotFormat,
		FormatVersion: 1,
		Version:       r.version,
		Block:         r.block,
		Accepted:      r.accepted,
		Rejected:      r.rejected,
		Current:       &current,
	}
	if r.pending != nil {
		snap.Pending = &pendingSnapshot{
			RequestID: r.pendingID,
			Graph:     snapshotGraph(r.pending),
		}
	}
	return json.Marshal(snap)
}

// Restore replaces the router state from a snapshot.
func (r *BusGraphRouter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap routerSnapshot
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&snap); err != nil {
		return ErrBadSnapshot
	}
	if err := ensureJSONEOF(dec); err != nil {
		return ErrBadSnapshot
	}
	if snap.Format != snapshotFormat || snap.FormatVersion != 1 || snap.Current == nil {
		return ErrBadSnapshot
	}
	if snap.Version < 0 || snap.Block < 0 || snap.Accepted < 0 || snap.Rejected < 0 {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	effective, err := r.buildGraph(snap.Current.Buses, snap.Current.Sends)
	if err != nil {
		return ErrBadSnapshot
	}
	var pending *busGraph
	var pendingID string
	if snap.Pending != nil {
		pending, err = r.buildGraph(snap.Pending.Graph.Buses, snap.Pending.Graph.Sends)
		if err != nil {
			return ErrBadSnapshot
		}
		pendingID = snap.Pending.RequestID
	}

	r.effective = effective
	r.pending = pending
	r.pendingID = pendingID
	r.version = snap.Version
	r.block = snap.Block
	r.accepted = snap.Accepted
	r.rejected = snap.Rejected
	return nil
}

func ensureJSONEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}

func (r *BusGraphRouter) buildGraph(buses []int, sends []SendSpec) (*busGraph, error) {
	if len(buses) > r.cfg.MaxBuses || len(sends) > r.cfg.MaxSends {
		return nil, ErrGraphTooLarge
	}

	members := make(map[int]struct{}, len(buses))
	canonicalBuses := make([]int, 0, len(buses))
	for _, bus := range buses {
		if bus <= 0 {
			return nil, ErrInvalidRequest
		}
		if _, exists := members[bus]; exists {
			return nil, ErrInvalidRequest
		}
		members[bus] = struct{}{}
		canonicalBuses = append(canonicalBuses, bus)
	}
	sort.Ints(canonicalBuses)

	seenSends := make(map[[2]int]struct{}, len(sends))
	canonicalSends := make([]SendSpec, 0, len(sends))
	for _, send := range sends {
		if _, ok := members[send.From]; !ok {
			return nil, ErrInvalidRequest
		}
		if _, ok := members[send.To]; !ok {
			return nil, ErrInvalidRequest
		}
		if send.Gain < 0 || math.IsNaN(send.Gain) || math.IsInf(send.Gain, 0) {
			return nil, ErrInvalidRequest
		}
		key := [2]int{send.From, send.To}
		if _, exists := seenSends[key]; exists {
			return nil, ErrDuplicateSend
		}
		seenSends[key] = struct{}{}
		canonicalSends = append(canonicalSends, send)
	}
	sort.Slice(canonicalSends, func(i, j int) bool {
		if canonicalSends[i].From != canonicalSends[j].From {
			return canonicalSends[i].From < canonicalSends[j].From
		}
		if canonicalSends[i].To != canonicalSends[j].To {
			return canonicalSends[i].To < canonicalSends[j].To
		}
		return canonicalSends[i].Gain < canonicalSends[j].Gain
	})

	graph := &busGraph{
		buses:      canonicalBuses,
		sends:      canonicalSends,
		edges:      make(map[[2]int]float64, len(canonicalSends)),
		outgoing:   make(map[int][]int, len(canonicalBuses)),
		outSends:   make(map[int]int, len(canonicalBuses)),
		outGain:    make(map[int]float64, len(canonicalBuses)),
		busMembers: members,
	}
	indegree := make(map[int]int, len(canonicalBuses))
	for _, bus := range canonicalBuses {
		indegree[bus] = 0
	}
	for _, send := range canonicalSends {
		key := [2]int{send.From, send.To}
		graph.edges[key] = send.Gain
		graph.outgoing[send.From] = append(graph.outgoing[send.From], send.To)
		graph.outSends[send.From]++
		graph.outGain[send.From] += send.Gain
		indegree[send.To]++
	}

	order := make([]int, 0, len(canonicalBuses))
	layer := make([]int, 0, len(canonicalBuses))
	for _, bus := range canonicalBuses {
		if indegree[bus] == 0 {
			layer = append(layer, bus)
		}
	}
	for len(layer) > 0 {
		order = append(order, layer...)
		next := make([]int, 0, len(canonicalBuses))
		for _, bus := range layer {
			for _, target := range graph.outgoing[bus] {
				indegree[target]--
				if indegree[target] == 0 {
					next = append(next, target)
				}
			}
		}
		sort.Ints(next)
		layer = next
	}
	if len(order) != len(canonicalBuses) {
		return nil, ErrGraphCycle
	}
	graph.order = order
	return graph, nil
}

func emptyGraph() *busGraph {
	return &busGraph{
		buses:      []int{},
		sends:      []SendSpec{},
		order:      []int{},
		edges:      make(map[[2]int]float64),
		outgoing:   make(map[int][]int),
		outSends:   make(map[int]int),
		outGain:    make(map[int]float64),
		busMembers: make(map[int]struct{}),
	}
}

func (r *BusGraphRouter) blockViewLocked() BlockView {
	return BlockView{
		Block:   r.block,
		Version: r.version,
		Order:   cloneInts(r.effective.order),
		Gains:   cloneGains(r.effective.outGain),
	}
}

func cloneInts(src []int) []int {
	dst := make([]int, len(src))
	copy(dst, src)
	return dst
}

func cloneGains(src map[int]float64) map[int]float64 {
	dst := make(map[int]float64, len(src))
	for bus, gain := range src {
		dst[bus] = gain
	}
	return dst
}

func snapshotGraph(graph *busGraph) graphSnapshot {
	return graphSnapshot{
		Buses: cloneInts(graph.buses),
		Sends: append([]SendSpec(nil), graph.sends...),
	}
}
