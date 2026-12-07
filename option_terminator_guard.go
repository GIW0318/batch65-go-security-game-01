package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while declaring options and parsing one argument vector.
var (
	ErrBadSpec         = errors.New("bad option spec")
	ErrDuplicateOption = errors.New("duplicate option")
	ErrUnknownOption   = errors.New("unknown option")
	ErrMissingValue    = errors.New("missing option value")
	ErrUnexpectedValue = errors.New("unexpected option value")
	ErrArgsLimit       = errors.New("argument count limit exceeded")
	ErrClusterLimit    = errors.New("option cluster limit exceeded")
	ErrValueLimit      = errors.New("option value limit exceeded")
)

// OptionSpec declares one option. A zero Short means the option only has a
// long name.
type OptionSpec struct {
	Name       string
	Short      byte
	TakesValue bool
}

// ParseLimits bounds one argument vector.
type ParseLimits struct {
	MaxArgs     int
	MaxCluster  int
	MaxValueLen int
}

// OptionValue is one occurrence of an option in the argument vector.
type OptionValue struct {
	Name     string
	Short    byte
	Value    string
	Position int
}

// ParseResult is the outcome of parsing one argument vector.
type ParseResult struct {
	Options     []OptionValue
	Positionals []string
	Marked      []string
	Terminated  bool
}

// OptionTerminatorGuard expands short option clusters, binds values and stops
// interpreting options after the terminator.
type OptionTerminatorGuard struct {
	specs  []OptionSpec
	limits ParseLimits
	mu     sync.Mutex
}

// NewOptionTerminatorGuard declares the option set and the bounds used by
// later parses.
func NewOptionTerminatorGuard(specs []OptionSpec, limits ParseLimits) (*OptionTerminatorGuard, error) {
	return nil, errNotImplemented
}

// Specs returns a copy of the declared option set.
func (g *OptionTerminatorGuard) Specs() []OptionSpec {
	return nil
}

// Limits returns the bounds the guard was built with.
func (g *OptionTerminatorGuard) Limits() ParseLimits {
	return ParseLimits{}
}

// Declare adds one option to the declared set.
func (g *OptionTerminatorGuard) Declare(name string, short byte, takesValue bool) error {
	return errNotImplemented
}

// Parse turns one argument vector into options and positionals.
func (g *OptionTerminatorGuard) Parse(args []string) (ParseResult, error) {
	return ParseResult{}, errNotImplemented
}

// Value returns the last value recorded for one option.
func (g *OptionTerminatorGuard) Value(result ParseResult, name string) (string, bool) {
	return "", false
}

// Values returns every value recorded for one option in order.
func (g *OptionTerminatorGuard) Values(result ParseResult, name string) []string {
	return nil
}

// Count returns how many times one option occurred.
func (g *OptionTerminatorGuard) Count(result ParseResult, name string) int {
	return 0
}

// Positionals returns the positional arguments in original order.
func (g *OptionTerminatorGuard) Positionals(result ParseResult) []string {
	return nil
}

// Terminated reports whether the standalone terminator was seen.
func (g *OptionTerminatorGuard) Terminated(result ParseResult) bool {
	return false
}

// MarkedCount returns the number of option shaped tokens kept as positionals.
func (g *OptionTerminatorGuard) MarkedCount(result ParseResult) int {
	return 0
}

// Validate checks the declared option set for duplicates and malformed specs.
func (g *OptionTerminatorGuard) Validate() error {
	return errNotImplemented
}
