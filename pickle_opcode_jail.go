package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while decoding and validating an instruction stream.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrBadStream      = errors.New("malformed instruction stream")
	ErrOpcode         = errors.New("opcode not admitted")
	ErrOpBudget       = errors.New("instruction budget exhausted")
	ErrStreamBudget   = errors.New("stream byte budget exhausted")
	ErrStackUnderflow = errors.New("stack underflow")
	ErrStackBudget    = errors.New("stack depth budget exhausted")
	ErrMemoOrder      = errors.New("memo writes are not sequential")
	ErrMemoBudget     = errors.New("memo budget exhausted")
	ErrMemoUnwritten  = errors.New("memo entry was never written")
	ErrGlobalDenied   = errors.New("global name not admitted")
	ErrObjectBudget   = errors.New("constructed object budget exhausted")
	ErrNoStop         = errors.New("stream does not end with a stop instruction")
	ErrTrailing       = errors.New("instructions follow the stop instruction")
	ErrBadSnapshot    = errors.New("malformed jail snapshot")
)

// Opcodes understood by the decoder.
const (
	OpNone   = "NONE"
	OpInt    = "INT"
	OpStr    = "STR"
	OpTuple  = "TUPLE"
	OpList   = "LIST"
	OpPut    = "PUT"
	OpGet    = "GET"
	OpGlobal = "GLOBAL"
	OpPop    = "POP"
	OpDup    = "DUP"
	OpStop   = "STOP"
)

// PickleConfig carries the admitted opcodes, the admitted dotted global names
// and the stream, stack, memo and object bounds. A non-positive bound means no
// bound.
type PickleConfig struct {
	AllowedOpcodes []string
	AllowedGlobals []string
	MaxOps         int
	MaxStackDepth  int
	MaxMemo        int
	MaxObjects     int
	MaxStreamBytes int
}

// Instruction is one decoded stream line.
type Instruction struct {
	Op   string
	Arg  string
	Line int
}

// StreamResult reports the final shape of an accepted stream.
type StreamResult struct {
	Ops     int
	Stack   int
	Memo    int
	Objects int
	Globals []string
}

// PickleStats reports validation counters.
type PickleStats struct {
	Validations int
	Accepted    int
	Rejected    int
	Ops         int
	Globals     int
}

// PickleOpcodeJail decodes instruction streams and validates them against an
// admitted opcode and global set without executing anything.
type PickleOpcodeJail struct {
	cfg PickleConfig
	mu  sync.Mutex
}

// NewPickleOpcodeJail builds a jail with the admitted sets and bounds from cfg.
func NewPickleOpcodeJail(cfg PickleConfig) *PickleOpcodeJail {
	return &PickleOpcodeJail{cfg: cfg}
}

// Config returns the bounds and admitted sets the jail was built with.
func (j *PickleOpcodeJail) Config() PickleConfig {
	return j.cfg
}

// AllowOpcode admits one opcode name.
func (j *PickleOpcodeJail) AllowOpcode(op string) error {
	return errNotImplemented
}

// AllowGlobal admits one module and name pair, addressed as module.name.
func (j *PickleOpcodeJail) AllowGlobal(module, name string) error {
	return errNotImplemented
}

// AllowedOpcodes returns the admitted opcodes in sorted order.
func (j *PickleOpcodeJail) AllowedOpcodes() []string {
	return nil
}

// AllowedGlobals returns the admitted dotted global names in sorted order.
func (j *PickleOpcodeJail) AllowedGlobals() []string {
	return nil
}

// Decode splits one stream into instructions without applying any policy.
func (j *PickleOpcodeJail) Decode(stream []byte) ([]Instruction, error) {
	return nil, errNotImplemented
}

// Validate checks one stream against a single snapshot of the admitted sets
// and returns its final shape.
func (j *PickleOpcodeJail) Validate(stream []byte) (StreamResult, error) {
	return StreamResult{}, errNotImplemented
}

// Stats reports validation counters.
func (j *PickleOpcodeJail) Stats() PickleStats {
	return PickleStats{}
}

// Snapshot exports the bounds, admitted sets and counters.
func (j *PickleOpcodeJail) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole jail state from a snapshot.
func (j *PickleOpcodeJail) Restore(data []byte) error {
	return errNotImplemented
}
