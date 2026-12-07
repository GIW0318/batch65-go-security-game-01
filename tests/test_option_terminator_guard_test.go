package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-safety-vuln-05"
)

func optionSpecs() []impl.OptionSpec {
	return []impl.OptionSpec{
		{Name: "verbose", Short: 'v'},
		{Name: "output", Short: 'o', TakesValue: true},
		{Name: "alpha", Short: 'a'},
		{Name: "beta", Short: 'b'},
		{Name: "count", Short: 'c', TakesValue: true},
		{Name: "long-only"},
	}
}

func optionLimits() impl.ParseLimits {
	return impl.ParseLimits{MaxArgs: 16, MaxCluster: 8, MaxValueLen: 32}
}

func mustOptionGuard(t *testing.T, limits impl.ParseLimits) *impl.OptionTerminatorGuard {
	t.Helper()
	g, err := impl.NewOptionTerminatorGuard(optionSpecs(), limits)
	if err != nil {
		t.Fatalf("NewOptionTerminatorGuard failed: %v", err)
	}
	return g
}

func parseOptionsOK(t *testing.T, g *impl.OptionTerminatorGuard, args []string) impl.ParseResult {
	t.Helper()
	result, err := g.Parse(args)
	if err != nil {
		t.Fatalf("Parse(%q) failed: %v", args, err)
	}
	return result
}

func zeroOptionResult(result impl.ParseResult) bool {
	return len(result.Options) == 0 && len(result.Positionals) == 0 &&
		len(result.Marked) == 0 && !result.Terminated
}

func TestNewOptionTerminatorGuardValidatesSpecs(t *testing.T) {
	g, err := impl.NewOptionTerminatorGuard(optionSpecs(), optionLimits())
	if err != nil {
		t.Fatalf("valid option set rejected: %v", err)
	}
	if len(g.Specs()) != 6 {
		t.Fatalf("spec count = %d, want 6", len(g.Specs()))
	}
	if g.Limits() != optionLimits() {
		t.Fatalf("limits = %+v, want %+v", g.Limits(), optionLimits())
	}
	duplicateShort := []impl.OptionSpec{{Name: "one", Short: 'x'}, {Name: "two", Short: 'x'}}
	if _, err := impl.NewOptionTerminatorGuard(duplicateShort, optionLimits()); !errors.Is(err, impl.ErrDuplicateOption) {
		t.Fatalf("duplicate short error = %v, want ErrDuplicateOption", err)
	}
	duplicateName := []impl.OptionSpec{{Name: "one"}, {Name: "one"}}
	if _, err := impl.NewOptionTerminatorGuard(duplicateName, optionLimits()); !errors.Is(err, impl.ErrDuplicateOption) {
		t.Fatalf("duplicate name error = %v, want ErrDuplicateOption", err)
	}
	badSpec := []impl.OptionSpec{{Name: ""}}
	if _, err := impl.NewOptionTerminatorGuard(badSpec, optionLimits()); !errors.Is(err, impl.ErrBadSpec) {
		t.Fatalf("empty name error = %v, want ErrBadSpec", err)
	}
}

func TestParseConsumesSeparateValueForShortOption(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	result := parseOptionsOK(t, g, []string{"-o", "out.txt", "x", "--verbose"})
	value, ok := g.Value(result, "output")
	if !ok || value != "out.txt" {
		t.Fatalf("output = %q/%v, want out.txt/true", value, ok)
	}
	if count := g.Count(result, "verbose"); count != 1 {
		t.Fatalf("verbose count = %d, want 1", count)
	}
	positionals := g.Positionals(result)
	if len(positionals) != 1 || positionals[0] != "x" {
		t.Fatalf("positionals = %q, want [x]", positionals)
	}
	if len(result.Options) != 2 {
		t.Fatalf("option occurrences = %d, want 2", len(result.Options))
	}
}

func TestParseLongOptionWithEquals(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	result := parseOptionsOK(t, g, []string{"--output=out.txt", "--long-only"})
	if value, ok := g.Value(result, "output"); !ok || value != "out.txt" {
		t.Fatalf("output = %q/%v, want out.txt/true", value, ok)
	}
	if count := g.Count(result, "long-only"); count != 1 {
		t.Fatalf("long-only count = %d, want 1", count)
	}
	if len(result.Options) != 2 || result.Options[0].Name != "output" || result.Options[1].Name != "long-only" {
		t.Fatalf("option order = %+v, want output then long-only", result.Options)
	}
}

func TestParseRejectsLongAbbreviation(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	result, err := g.Parse([]string{"--outp=x"})
	if !errors.Is(err, impl.ErrUnknownOption) {
		t.Fatalf("abbreviated long option error = %v, want ErrUnknownOption", err)
	}
	if !zeroOptionResult(result) {
		t.Fatalf("result = %+v, want the zero result", result)
	}
	if _, err := g.Parse([]string{"--verbose=1"}); !errors.Is(err, impl.ErrUnexpectedValue) {
		t.Fatalf("flag with value error = %v, want ErrUnexpectedValue", err)
	}
}

func TestTerminatorMakesFollowingTokensPositional(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	result := parseOptionsOK(t, g, []string{"-v", "--", "--output", "-x", "tail"})
	if !result.Terminated {
		t.Fatal("Terminated = false, want true")
	}
	positionals := g.Positionals(result)
	want := []string{"--output", "-x", "tail"}
	if len(positionals) != len(want) {
		t.Fatalf("positionals = %q, want %q", positionals, want)
	}
	for i := range want {
		if positionals[i] != want[i] {
			t.Fatalf("positionals = %q, want %q", positionals, want)
		}
	}
	if count := g.Count(result, "verbose"); count != 1 {
		t.Fatalf("verbose count = %d, want 1", count)
	}
	if _, ok := g.Value(result, "output"); ok {
		t.Fatal("output was bound although it followed the terminator")
	}
}

func TestShortClusterExpandsFlags(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	result := parseOptionsOK(t, g, []string{"-ab"})
	if len(result.Options) != 2 {
		t.Fatalf("option occurrences = %d, want 2", len(result.Options))
	}
	if result.Options[0].Name != "alpha" || result.Options[1].Name != "beta" {
		t.Fatalf("cluster order = %+v, want alpha then beta", result.Options)
	}
	if g.Count(result, "alpha") != 1 || g.Count(result, "beta") != 1 {
		t.Fatalf("flag counts = %d/%d, want 1/1", g.Count(result, "alpha"), g.Count(result, "beta"))
	}
}

func TestShortClusterValueTakesRemainder(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	result := parseOptionsOK(t, g, []string{"-oout.txt"})
	if value, ok := g.Value(result, "output"); !ok || value != "out.txt" {
		t.Fatalf("output = %q/%v, want out.txt/true", value, ok)
	}
	mixed := parseOptionsOK(t, g, []string{"-aoout.txt"})
	if g.Count(mixed, "alpha") != 1 {
		t.Fatalf("alpha count = %d, want 1", g.Count(mixed, "alpha"))
	}
	if value, ok := g.Value(mixed, "output"); !ok || value != "out.txt" {
		t.Fatalf("mixed output = %q/%v, want out.txt/true", value, ok)
	}
}

func TestShortOptionAtClusterEndTakesNextToken(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	result := parseOptionsOK(t, g, []string{"-ao", "out.txt", "tail"})
	if g.Count(result, "alpha") != 1 {
		t.Fatalf("alpha count = %d, want 1", g.Count(result, "alpha"))
	}
	if value, ok := g.Value(result, "output"); !ok || value != "out.txt" {
		t.Fatalf("output = %q/%v, want out.txt/true", value, ok)
	}
	positionals := g.Positionals(result)
	if len(positionals) != 1 || positionals[0] != "tail" {
		t.Fatalf("positionals = %q, want [tail]", positionals)
	}
}

func TestMissingValueFailsWithoutPartialResult(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	for _, args := range [][]string{{"-o"}, {"-ao"}, {"--output"}} {
		result, err := g.Parse(args)
		if !errors.Is(err, impl.ErrMissingValue) {
			t.Fatalf("Parse(%q) error = %v, want ErrMissingValue", args, err)
		}
		if !zeroOptionResult(result) {
			t.Fatalf("Parse(%q) result = %+v, want the zero result", args, result)
		}
	}
}

func TestUnknownOptionFailsWithoutPartialResult(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	for _, args := range [][]string{{"-x"}, {"-ax"}, {"--nope"}} {
		result, err := g.Parse(args)
		if !errors.Is(err, impl.ErrUnknownOption) {
			t.Fatalf("Parse(%q) error = %v, want ErrUnknownOption", args, err)
		}
		if !zeroOptionResult(result) {
			t.Fatalf("Parse(%q) result = %+v, want the zero result", args, result)
		}
	}
}

func TestPositionalsPreserveOrderAroundOptions(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	result := parseOptionsOK(t, g, []string{"one", "-v", "two", "-o", "v", "three"})
	positionals := g.Positionals(result)
	want := []string{"one", "two", "three"}
	if len(positionals) != len(want) {
		t.Fatalf("positionals = %q, want %q", positionals, want)
	}
	for i := range want {
		if positionals[i] != want[i] {
			t.Fatalf("positionals = %q, want %q", positionals, want)
		}
	}
	if value, ok := g.Value(result, "output"); !ok || value != "v" {
		t.Fatalf("output = %q/%v, want v/true", value, ok)
	}
	if g.Count(result, "verbose") != 1 {
		t.Fatalf("verbose count = %d, want 1", g.Count(result, "verbose"))
	}
}

func TestArgumentCountLimit(t *testing.T) {
	g := mustOptionGuard(t, impl.ParseLimits{MaxArgs: 3, MaxCluster: 4, MaxValueLen: 8})
	if _, err := g.Parse([]string{"-v", "a", "b", "c"}); !errors.Is(err, impl.ErrArgsLimit) {
		t.Fatalf("over long vector error = %v, want ErrArgsLimit", err)
	}
	if _, err := g.Parse([]string{"-v", "a", "b"}); err != nil {
		t.Fatalf("vector at the limit rejected: %v", err)
	}
}

func TestClusterLengthLimit(t *testing.T) {
	g := mustOptionGuard(t, impl.ParseLimits{MaxArgs: 16, MaxCluster: 2, MaxValueLen: 32})
	result, err := g.Parse([]string{"-abv"})
	if !errors.Is(err, impl.ErrClusterLimit) {
		t.Fatalf("over long cluster error = %v, want ErrClusterLimit", err)
	}
	if !zeroOptionResult(result) {
		t.Fatalf("result = %+v, want the zero result", result)
	}
	if _, err := g.Parse([]string{"-ab"}); err != nil {
		t.Fatalf("cluster at the limit rejected: %v", err)
	}
}

func TestValueLengthLimit(t *testing.T) {
	g := mustOptionGuard(t, impl.ParseLimits{MaxArgs: 16, MaxCluster: 8, MaxValueLen: 3})
	for _, args := range [][]string{{"-o", "abcd"}, {"--output=abcd"}} {
		result, err := g.Parse(args)
		if !errors.Is(err, impl.ErrValueLimit) {
			t.Fatalf("Parse(%q) error = %v, want ErrValueLimit", args, err)
		}
		if !zeroOptionResult(result) {
			t.Fatalf("Parse(%q) result = %+v, want the zero result", args, result)
		}
	}
}

func TestDashTokenKeptAsMarkedPositional(t *testing.T) {
	g := mustOptionGuard(t, optionLimits())
	result := parseOptionsOK(t, g, []string{"-", "---x", "file"})
	positionals := g.Positionals(result)
	want := []string{"-", "---x", "file"}
	if len(positionals) != len(want) {
		t.Fatalf("positionals = %q, want %q", positionals, want)
	}
	for i := range want {
		if positionals[i] != want[i] {
			t.Fatalf("positionals = %q, want %q", positionals, want)
		}
	}
	if marked := g.MarkedCount(result); marked != 2 {
		t.Fatalf("marked count = %d, want 2", marked)
	}
	if result.Terminated {
		t.Fatal("Terminated = true, want false")
	}
}
