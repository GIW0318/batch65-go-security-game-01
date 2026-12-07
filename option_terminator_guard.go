package task

import (
	"errors"
	"strings"
	"sync"
)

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
	specs   []OptionSpec
	byName  map[string]OptionSpec
	byShort map[byte]OptionSpec
	limits  ParseLimits
	mu      sync.Mutex
}

// NewOptionTerminatorGuard declares the option set and the bounds used by
// later parses.
func NewOptionTerminatorGuard(specs []OptionSpec, limits ParseLimits) (*OptionTerminatorGuard, error) {
	if err := validateSpecs(specs); err != nil {
		return nil, err
	}

	g := &OptionTerminatorGuard{
		specs:   append([]OptionSpec(nil), specs...),
		byName:  make(map[string]OptionSpec, len(specs)),
		byShort: make(map[byte]OptionSpec, len(specs)),
		limits:  limits,
	}
	for _, spec := range specs {
		g.byName[spec.Name] = spec
		if spec.Short != 0 {
			g.byShort[spec.Short] = spec
		}
	}
	return g, nil
}

// Specs returns a copy of the declared option set.
func (g *OptionTerminatorGuard) Specs() []OptionSpec {
	g.mu.Lock()
	defer g.mu.Unlock()

	return append([]OptionSpec(nil), g.specs...)
}

// Limits returns the bounds the guard was built with.
func (g *OptionTerminatorGuard) Limits() ParseLimits {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.limits
}

// Declare adds one option to the declared set.
func (g *OptionTerminatorGuard) Declare(name string, short byte, takesValue bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	spec := OptionSpec{Name: name, Short: short, TakesValue: takesValue}
	if err := validateSpec(spec); err != nil {
		return err
	}
	if _, exists := g.byName[name]; exists {
		return ErrDuplicateOption
	}
	if short != 0 {
		if _, exists := g.byShort[short]; exists {
			return ErrDuplicateOption
		}
	}

	g.specs = append(g.specs, spec)
	g.byName[name] = spec
	if short != 0 {
		g.byShort[short] = spec
	}
	return nil
}

// Parse turns one argument vector into options and positionals.
func (g *OptionTerminatorGuard) Parse(args []string) (ParseResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.limits.MaxArgs > 0 && len(args) > g.limits.MaxArgs {
		return ParseResult{}, ErrArgsLimit
	}

	var result ParseResult
	for i := 0; i < len(args); {
		arg := args[i]

		if arg == "--" {
			result.Terminated = true
			i++
			for ; i < len(args); i++ {
				result.Positionals = append(result.Positionals, args[i])
				if strings.HasPrefix(args[i], "-") {
					result.Marked = append(result.Marked, args[i])
				}
			}
			return result, nil
		}

		if isLongOption(arg) {
			option, err := g.parseLong(args, i)
			if err != nil {
				return ParseResult{}, err
			}
			result.Options = append(result.Options, option)
			i++
			continue
		}

		if isShortCluster(arg) {
			opts, consumes, err := g.parseShort(args, i)
			if err != nil {
				return ParseResult{}, err
			}
			result.Options = append(result.Options, opts...)
			i += consumes
			continue
		}

		result.Positionals = append(result.Positionals, arg)
		if strings.HasPrefix(arg, "-") {
			result.Marked = append(result.Marked, arg)
		}
		i++
	}

	return result, nil
}

// Value returns the last value recorded for one option.
func (g *OptionTerminatorGuard) Value(result ParseResult, name string) (string, bool) {
	var value string
	found := false
	for _, option := range result.Options {
		if option.Name == name {
			value = option.Value
			found = true
		}
	}
	return value, found
}

// Values returns every value recorded for one option in order.
func (g *OptionTerminatorGuard) Values(result ParseResult, name string) []string {
	values := make([]string, 0)
	for _, option := range result.Options {
		if option.Name == name {
			values = append(values, option.Value)
		}
	}
	return values
}

// Count returns how many times one option occurred.
func (g *OptionTerminatorGuard) Count(result ParseResult, name string) int {
	count := 0
	for _, option := range result.Options {
		if option.Name == name {
			count++
		}
	}
	return count
}

// Positionals returns the positional arguments in original order.
func (g *OptionTerminatorGuard) Positionals(result ParseResult) []string {
	return append([]string(nil), result.Positionals...)
}

// Terminated reports whether the standalone terminator was seen.
func (g *OptionTerminatorGuard) Terminated(result ParseResult) bool {
	return result.Terminated
}

// MarkedCount returns the number of option shaped tokens kept as positionals.
func (g *OptionTerminatorGuard) MarkedCount(result ParseResult) int {
	return len(result.Marked)
}

// Validate checks the declared option set for duplicates and malformed specs.
func (g *OptionTerminatorGuard) Validate() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	return validateSpecs(g.specs)
}

func (g *OptionTerminatorGuard) parseLong(args []string, i int) (OptionValue, error) {
	arg := args[i]
	body := arg[2:]

	name := body
	value := ""
	hasEquals := false
	if equals := strings.IndexByte(body, '='); equals >= 0 {
		name = body[:equals]
		value = body[equals+1:]
		hasEquals = true
	}

	spec, ok := g.byName[name]
	if !ok {
		return OptionValue{}, ErrUnknownOption
	}

	if spec.TakesValue {
		if !hasEquals {
			return OptionValue{}, ErrMissingValue
		}
		if g.limits.MaxValueLen > 0 && len(value) > g.limits.MaxValueLen {
			return OptionValue{}, ErrValueLimit
		}
	} else if hasEquals {
		return OptionValue{}, ErrUnexpectedValue
	}

	return OptionValue{
		Name:     spec.Name,
		Short:    spec.Short,
		Value:    value,
		Position: i,
	}, nil
}

func (g *OptionTerminatorGuard) parseShort(args []string, i int) ([]OptionValue, int, error) {
	arg := args[i]
	body := arg[1:]
	options := make([]OptionValue, 0, len(body))
	optionCount := 0

	for offset := 0; offset < len(body); offset++ {
		optionCount++
		if g.limits.MaxCluster > 0 && optionCount > g.limits.MaxCluster {
			return nil, 0, ErrClusterLimit
		}

		spec, ok := g.byShort[body[offset]]
		if !ok {
			return nil, 0, ErrUnknownOption
		}

		value := ""
		consumes := 1
		if spec.TakesValue {
			remainder := body[offset+1:]
			if remainder != "" {
				value = remainder
			} else {
				if i+1 >= len(args) {
					return nil, 0, ErrMissingValue
				}
				value = args[i+1]
				consumes = 2
			}
			if g.limits.MaxValueLen > 0 && len(value) > g.limits.MaxValueLen {
				return nil, 0, ErrValueLimit
			}
		}

		options = append(options, OptionValue{
			Name:     spec.Name,
			Short:    spec.Short,
			Value:    value,
			Position: i,
		})
		if spec.TakesValue {
			return options, consumes, nil
		}
	}

	return options, 1, nil
}

func isLongOption(arg string) bool {
	return len(arg) > 2 && strings.HasPrefix(arg, "--") && !strings.HasPrefix(arg, "---")
}

func isShortCluster(arg string) bool {
	if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
		return false
	}
	return isASCIILetter(arg[1])
}

func isASCIILetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func validateSpecs(specs []OptionSpec) error {
	names := make(map[string]struct{}, len(specs))
	shorts := make(map[byte]struct{}, len(specs))
	for _, spec := range specs {
		if err := validateSpec(spec); err != nil {
			return err
		}
		if _, exists := names[spec.Name]; exists {
			return ErrDuplicateOption
		}
		names[spec.Name] = struct{}{}
		if spec.Short != 0 {
			if _, exists := shorts[spec.Short]; exists {
				return ErrDuplicateOption
			}
			shorts[spec.Short] = struct{}{}
		}
	}
	return nil
}

func validateSpec(spec OptionSpec) error {
	if spec.Name == "" {
		return ErrBadSpec
	}
	if spec.Short != 0 && !isASCIILetter(spec.Short) {
		return ErrBadSpec
	}
	return nil
}
