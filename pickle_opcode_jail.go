package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
)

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

const (
	streamMagic     = "PJ1\n"
	snapshotVersion = 1
)

type opcodeSpec struct {
	hasArg bool
}

var knownOpcodes = map[string]opcodeSpec{
	OpNone:   {},
	OpInt:    {hasArg: true},
	OpStr:    {hasArg: true},
	OpTuple:  {hasArg: true},
	OpList:   {hasArg: true},
	OpPut:    {hasArg: true},
	OpGet:    {hasArg: true},
	OpGlobal: {hasArg: true},
	OpPop:    {},
	OpDup:    {},
	OpStop:   {},
}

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

// InstructionError identifies the instruction at which a stream was rejected.
// Unwrap exposes the sentinel error that caused the rejection.
type InstructionError struct {
	Line int
	Op   string
	Err  error
}

func (e *InstructionError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Op == "" {
		return fmt.Sprintf("line %d: %v", e.Line, e.Err)
	}
	return fmt.Sprintf("line %d (%s): %v", e.Line, e.Op, e.Err)
}

func (e *InstructionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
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

	allowedOps     map[string]struct{}
	allowedGlobals map[string]struct{}
	stats          PickleStats

	mu sync.Mutex
}

// NewPickleOpcodeJail builds a jail with the admitted sets and bounds from cfg.
func NewPickleOpcodeJail(cfg PickleConfig) *PickleOpcodeJail {
	j := &PickleOpcodeJail{
		allowedOps:     make(map[string]struct{}),
		allowedGlobals: make(map[string]struct{}),
	}
	for _, op := range cfg.AllowedOpcodes {
		if isKnownOpcode(op) {
			j.allowedOps[op] = struct{}{}
		}
	}
	for _, name := range cfg.AllowedGlobals {
		if isDottedGlobalPath(name) {
			j.allowedGlobals[name] = struct{}{}
		}
	}
	j.cfg = cfg
	j.refreshConfig()
	return j
}

// Config returns the bounds and admitted sets the jail was built with.
func (j *PickleOpcodeJail) Config() PickleConfig {
	j.mu.Lock()
	defer j.mu.Unlock()
	return cloneConfig(j.cfg)
}

// AllowOpcode admits one opcode name.
func (j *PickleOpcodeJail) AllowOpcode(op string) error {
	if !isKnownOpcode(op) {
		return ErrInvalidRequest
	}

	j.mu.Lock()
	defer j.mu.Unlock()
	j.allowedOps[op] = struct{}{}
	j.refreshConfig()
	return nil
}

// AllowGlobal admits one module and name pair, addressed as module.name.
func (j *PickleOpcodeJail) AllowGlobal(module, name string) error {
	if !isIdentifier(module) || !isIdentifier(name) {
		return ErrInvalidRequest
	}

	j.mu.Lock()
	defer j.mu.Unlock()
	j.allowedGlobals[module+"."+name] = struct{}{}
	j.refreshConfig()
	return nil
}

// AllowedOpcodes returns the admitted opcodes in sorted order.
func (j *PickleOpcodeJail) AllowedOpcodes() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return sortedKeys(j.allowedOps)
}

// AllowedGlobals returns the admitted dotted global names in sorted order.
func (j *PickleOpcodeJail) AllowedGlobals() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return sortedKeys(j.allowedGlobals)
}

// Decode splits one stream into instructions without applying any policy.
func (j *PickleOpcodeJail) Decode(stream []byte) ([]Instruction, error) {
	instructions := make([]Instruction, 0)
	_, err := walkStream(stream, false, func(inst Instruction) error {
		instructions = append(instructions, inst)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return instructions, nil
}

// Validate checks one stream against a single snapshot of the admitted sets
// and returns its final shape.
func (j *PickleOpcodeJail) Validate(stream []byte) (StreamResult, error) {
	cfg, allowedOps, allowedGlobals := j.validationSnapshot()

	result, err := validateWithRules(cfg, allowedOps, allowedGlobals, stream)

	j.mu.Lock()
	if err != nil {
		j.stats.Rejected++
	} else {
		j.stats.Accepted++
		j.stats.Ops += result.Ops
		j.stats.Globals += len(result.Globals)
	}
	j.mu.Unlock()
	return result, err
}

// Stats reports validation counters.
func (j *PickleOpcodeJail) Stats() PickleStats {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.stats
}

type snapshotDocument struct {
	Version int          `json:"version"`
	Config  PickleConfig `json:"config"`
	Stats   PickleStats  `json:"stats"`
}

// Snapshot exports the bounds, admitted sets and counters.
func (j *PickleOpcodeJail) Snapshot() ([]byte, error) {
	j.mu.Lock()
	doc := snapshotDocument{
		Version: snapshotVersion,
		Config:  cloneConfig(j.cfg),
		Stats:   j.stats,
	}
	j.mu.Unlock()

	data, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole jail state from a snapshot.
func (j *PickleOpcodeJail) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var doc snapshotDocument
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return ErrBadSnapshot
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return ErrBadSnapshot
	}
	if doc.Version != snapshotVersion || !validStats(doc.Stats) {
		return ErrBadSnapshot
	}

	ops := make(map[string]struct{}, len(doc.Config.AllowedOpcodes))
	for _, op := range doc.Config.AllowedOpcodes {
		if !isKnownOpcode(op) {
			return ErrBadSnapshot
		}
		if _, exists := ops[op]; exists {
			return ErrBadSnapshot
		}
		ops[op] = struct{}{}
	}
	globals := make(map[string]struct{}, len(doc.Config.AllowedGlobals))
	for _, name := range doc.Config.AllowedGlobals {
		if !isDottedGlobalPath(name) {
			return ErrBadSnapshot
		}
		if _, exists := globals[name]; exists {
			return ErrBadSnapshot
		}
		globals[name] = struct{}{}
	}

	cfg := doc.Config
	cfg.AllowedOpcodes = sortedKeys(ops)
	cfg.AllowedGlobals = sortedKeys(globals)

	j.mu.Lock()
	j.cfg = cfg
	j.allowedOps = ops
	j.allowedGlobals = globals
	j.stats = doc.Stats
	j.mu.Unlock()
	return nil
}

func (j *PickleOpcodeJail) refreshConfig() {
	j.cfg.AllowedOpcodes = sortedKeys(j.allowedOps)
	j.cfg.AllowedGlobals = sortedKeys(j.allowedGlobals)
}

func (j *PickleOpcodeJail) validationSnapshot() (PickleConfig, map[string]struct{}, map[string]struct{}) {
	j.mu.Lock()
	defer j.mu.Unlock()

	j.stats.Validations++
	cfg := cloneConfig(j.cfg)
	ops := make(map[string]struct{}, len(j.allowedOps))
	for op := range j.allowedOps {
		ops[op] = struct{}{}
	}
	globals := make(map[string]struct{}, len(j.allowedGlobals))
	for name := range j.allowedGlobals {
		globals[name] = struct{}{}
	}
	return cfg, ops, globals
}

func validateWithRules(cfg PickleConfig, allowedOps, allowedGlobals map[string]struct{}, stream []byte) (StreamResult, error) {
	if cfg.MaxStreamBytes > 0 && len(stream) > cfg.MaxStreamBytes {
		return StreamResult{}, ErrStreamBudget
	}

	ops := 0
	stackDepth := 0
	memoEntries := 0
	objects := 0
	globals := make([]string, 0)
	stopped := false

	_, err := walkStream(stream, true, func(inst Instruction) error {
		if _, ok := allowedOps[inst.Op]; !ok {
			return ErrOpcode
		}

		if inst.Op != OpStop {
			if cfg.MaxOps > 0 && ops+1 > cfg.MaxOps {
				return ErrOpBudget
			}
			ops++
		}

		switch inst.Op {
		case OpNone, OpInt, OpStr:
			return pushStack(&stackDepth, cfg.MaxStackDepth)
		case OpGlobal:
			if !strings.Contains(inst.Arg, ".") {
				return ErrBadStream
			}
			if _, ok := allowedGlobals[inst.Arg]; !ok {
				return ErrGlobalDenied
			}
			if err := pushStack(&stackDepth, cfg.MaxStackDepth); err != nil {
				return err
			}
			globals = append(globals, inst.Arg)
			return nil
		case OpPop:
			if stackDepth == 0 {
				return ErrStackUnderflow
			}
			stackDepth--
			return nil
		case OpDup:
			if stackDepth == 0 {
				return ErrStackUnderflow
			}
			return pushStack(&stackDepth, cfg.MaxStackDepth)
		case OpTuple, OpList:
			count, ok := parseNonNegativeInt(inst.Arg)
			if !ok {
				return ErrBadStream
			}
			if count > stackDepth {
				return ErrStackUnderflow
			}
			if cfg.MaxObjects > 0 && objects+1 > cfg.MaxObjects {
				return ErrObjectBudget
			}
			newDepth := stackDepth - count + 1
			if cfg.MaxStackDepth > 0 && newDepth > cfg.MaxStackDepth {
				return ErrStackBudget
			}
			stackDepth = newDepth
			objects++
			return nil
		case OpPut:
			index, ok := parseNonNegativeInt(inst.Arg)
			if !ok {
				return ErrBadStream
			}
			if stackDepth == 0 {
				return ErrStackUnderflow
			}
			if cfg.MaxMemo > 0 && index >= cfg.MaxMemo {
				return ErrMemoBudget
			}
			if index != memoEntries {
				return ErrMemoOrder
			}
			memoEntries++
			return nil
		case OpGet:
			index, ok := parseNonNegativeInt(inst.Arg)
			if !ok {
				return ErrBadStream
			}
			if index >= memoEntries {
				return ErrMemoUnwritten
			}
			return pushStack(&stackDepth, cfg.MaxStackDepth)
		case OpStop:
			stopped = true
			return nil
		default:
			return ErrOpcode
		}
	})
	if err != nil {
		return StreamResult{}, err
	}
	if !stopped {
		return StreamResult{}, ErrNoStop
	}

	return StreamResult{
		Ops:     ops,
		Stack:   stackDepth,
		Memo:    memoEntries,
		Objects: objects,
		Globals: globals,
	}, nil
}

func walkStream(stream []byte, stopAtStop bool, visit func(Instruction) error) (bool, error) {
	if len(stream) == 0 || !bytes.HasPrefix(stream, []byte(streamMagic)) {
		return false, ErrBadStream
	}
	body := stream[len(streamMagic):]
	if len(body) == 0 {
		return false, ErrBadStream
	}

	pos := 0
	line := 0
	for pos < len(body) {
		next := bytes.IndexByte(body[pos:], '\n')
		if next < 0 {
			return false, &InstructionError{Line: line + 1, Err: ErrBadStream}
		}
		line++
		raw := string(body[pos : pos+next])
		inst, err := parseInstruction(raw, line)
		if err != nil {
			return false, err
		}
		if err := visit(inst); err != nil {
			if _, ok := err.(*InstructionError); ok {
				return false, err
			}
			return false, &InstructionError{Line: inst.Line, Op: inst.Op, Err: err}
		}
		pos += next + 1

		if stopAtStop && inst.Op == OpStop {
			if pos < len(body) {
				return true, &InstructionError{Line: inst.Line, Op: inst.Op, Err: ErrTrailing}
			}
			return true, nil
		}
	}

	if line == 0 {
		return false, ErrBadStream
	}
	return false, nil
}

func parseInstruction(raw string, line int) (Instruction, error) {
	if raw == "" {
		return Instruction{}, &InstructionError{Line: line, Err: ErrBadStream}
	}
	if raw[0] == ' ' || raw[0] == '\t' || hasControl(raw) {
		return Instruction{}, &InstructionError{Line: line, Err: ErrBadStream}
	}

	op := raw
	arg := ""
	if sep := strings.IndexByte(raw, ' '); sep >= 0 {
		op = raw[:sep]
		arg = raw[sep+1:]
		if arg == "" || arg[0] == ' ' || arg[0] == '\t' || arg[len(arg)-1] == ' ' || arg[len(arg)-1] == '\t' {
			return Instruction{}, &InstructionError{Line: line, Op: op, Err: ErrBadStream}
		}
	}

	if !isUppercaseOpcode(op) {
		return Instruction{}, &InstructionError{Line: line, Op: op, Err: ErrBadStream}
	}
	if spec, ok := knownOpcodes[op]; ok {
		if spec.hasArg && arg == "" {
			return Instruction{}, &InstructionError{Line: line, Op: op, Err: ErrBadStream}
		}
		if !spec.hasArg && arg != "" {
			return Instruction{}, &InstructionError{Line: line, Op: op, Err: ErrBadStream}
		}
	}

	return Instruction{Op: op, Arg: arg, Line: line}, nil
}

func hasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func isUppercaseOpcode(op string) bool {
	if op == "" {
		return false
	}
	for i := 0; i < len(op); i++ {
		if op[i] < 'A' || op[i] > 'Z' {
			return false
		}
	}
	return true
}

func isKnownOpcode(op string) bool {
	_, ok := knownOpcodes[op]
	return ok
}

func isIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			continue
		}
		return false
	}
	return true
}

func isDottedGlobalPath(path string) bool {
	parts := strings.Split(path, ".")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		if !isIdentifier(part) {
			return false
		}
	}
	return true
}

func parseNonNegativeInt(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func pushStack(depth *int, maxDepth int) error {
	if maxDepth > 0 && *depth+1 > maxDepth {
		return ErrStackBudget
	}
	*depth++
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func cloneConfig(cfg PickleConfig) PickleConfig {
	cfg.AllowedOpcodes = append([]string(nil), cfg.AllowedOpcodes...)
	cfg.AllowedGlobals = append([]string(nil), cfg.AllowedGlobals...)
	return cfg
}

func validStats(stats PickleStats) bool {
	return stats.Validations >= 0 && stats.Accepted >= 0 && stats.Rejected >= 0 &&
		stats.Ops >= 0 && stats.Globals >= 0
}
