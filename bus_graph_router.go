package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while validating and installing mix bus graphs.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrGraphCycle     = errors.New("bus graph contains a cycle")
	ErrGraphTooLarge  = errors.New("bus graph exceeds configured budget")
	ErrDuplicateSend  = errors.New("duplicate send between buses")
	ErrBusUnknown     = errors.New("bus not in the current graph")
	ErrBadSnapshot    = errors.New("malformed bus graph snapshot")
)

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

// BusGraphRouter owns the effective bus graph, the staged graph and the
// deterministic topological mix order used at audio block boundaries.
type BusGraphRouter struct {
	cfg RouterConfig
	mu  sync.Mutex
}

// NewBusGraphRouter builds a router with an empty effective graph.
func NewBusGraphRouter(cfg RouterConfig) *BusGraphRouter {
	return &BusGraphRouter{cfg: cfg}
}

// Config returns the bus and send bounds the router was built with.
func (r *BusGraphRouter) Config() RouterConfig {
	return r.cfg
}

// PlanOrder validates a candidate graph and returns its deterministic
// topological mix order without staging it.
func (r *BusGraphRouter) PlanOrder(buses []int, sends []SendSpec) ([]int, error) {
	return nil, errNotImplemented
}

// RequestSwap validates one complete graph, stages it for the next block
// boundary and reports the order and version it will expose.
func (r *BusGraphRouter) RequestSwap(req SwapRequest) (SwapResult, error) {
	return SwapResult{}, errNotImplemented
}

// StartBlock enters a new audio block, installing any staged graph. Block
// identifiers must strictly increase.
func (r *BusGraphRouter) StartBlock(block int64) (BlockView, error) {
	return BlockView{}, errNotImplemented
}

// CurrentOrder returns the mix order of the effective graph.
func (r *BusGraphRouter) CurrentOrder() []int {
	return nil
}

// CurrentVersion returns the version of the effective graph.
func (r *BusGraphRouter) CurrentVersion() int {
	return 0
}

// SendGain returns the effective gain of one send.
func (r *BusGraphRouter) SendGain(fromBus, toBus int) (float64, bool) {
	return 0, false
}

// MixWeight returns the sum of the outgoing send gains of one bus.
func (r *BusGraphRouter) MixWeight(bus int) (float64, error) {
	return 0, errNotImplemented
}

// PendingRequestID returns the identifier of the staged swap request, or an
// empty string when nothing is staged.
func (r *BusGraphRouter) PendingRequestID() string {
	return ""
}

// BusDetail reports one bus of the effective graph.
func (r *BusGraphRouter) BusDetail(bus int) (BusStat, bool) {
	return BusStat{}, false
}

// Stats reports the effective graph size and the request counters.
func (r *BusGraphRouter) Stats() RouterStats {
	return RouterStats{}
}

// Snapshot exports the effective graph, the staged graph and the counters.
func (r *BusGraphRouter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the router state from a snapshot.
func (r *BusGraphRouter) Restore(data []byte) error {
	return errNotImplemented
}
