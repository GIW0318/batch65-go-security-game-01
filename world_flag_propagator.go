package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering rules, committing flag groups and
// revoking them.
var (
	ErrInvalidFlag     = errors.New("invalid story flag")
	ErrInvalidRule     = errors.New("invalid implication rule")
	ErrInvalidConflict = errors.New("invalid conflict pair")
	ErrGroupConflict   = errors.New("flag conflict")
	ErrGroupBudget     = errors.New("group flag budget exhausted")
	ErrClosureBudget   = errors.New("closure rounds exhausted")
	ErrDepthBudget     = errors.New("commit depth exhausted")
	ErrGroupNotFound   = errors.New("commit group not found")
	ErrBadSnapshot     = errors.New("malformed flag snapshot")
)

// FlagConfig carries the bounds applied to one commit and to the retained
// group depth. Non-positive values mean the corresponding bound is not
// enforced.
type FlagConfig struct {
	MaxFlagsPerGroup int
	MaxClosureRounds int
	MaxCommitDepth   int
}

// Rule is one implication rule. From implies To.
type Rule struct {
	From string
	To   string
}

// GroupInfo describes one active commit group.
type GroupInfo struct {
	Group   int
	Flags   []string
	Derived []string
	Active  bool
}

// CommitResult describes one accepted commit.
type CommitResult struct {
	Group   int
	Flags   []string
	Derived []string
}

// RevokeResult describes one revoke and the groups that were rolled back with
// it.
type RevokeResult struct {
	Group   int
	Groups  []int
	Removed []string
}

// FlagStats reports the propagator counters.
type FlagStats struct {
	Flags     int
	Groups    int
	Rules     int
	Conflicts int
	Commits   int
	Revokes   int
}

// WorldFlagPropagator owns the story flag set, the implication rules and the
// commit groups.
type WorldFlagPropagator struct {
	cfg FlagConfig
	mu  sync.Mutex
}

// NewWorldFlagPropagator builds an empty propagator with the given bounds.
func NewWorldFlagPropagator(cfg FlagConfig) *WorldFlagPropagator {
	return &WorldFlagPropagator{cfg: cfg}
}

// Config returns the bounds the propagator was built with.
func (p *WorldFlagPropagator) Config() FlagConfig {
	return p.cfg
}

// AddRule registers one implication rule.
func (p *WorldFlagPropagator) AddRule(from, to string) error {
	return errNotImplemented
}

// AddConflict registers one mutually exclusive flag pair.
func (p *WorldFlagPropagator) AddConflict(a, b string) error {
	return errNotImplemented
}

// Commit writes one group of direct flags and its implication closure.
func (p *WorldFlagPropagator) Commit(group int, flags []string) (CommitResult, error) {
	return CommitResult{}, errNotImplemented
}

// Revoke rolls one commit group back together with its derived flags.
func (p *WorldFlagPropagator) Revoke(group int) (RevokeResult, error) {
	return RevokeResult{}, errNotImplemented
}

// Has reports whether one story flag is currently set.
func (p *WorldFlagPropagator) Has(flag string) bool {
	return false
}

// Flags returns every set story flag in ascending order.
func (p *WorldFlagPropagator) Flags() []string {
	return nil
}

// Groups returns the active commit groups ordered by group number.
func (p *WorldFlagPropagator) Groups() []GroupInfo {
	return nil
}

// Stats reports the propagator counters.
func (p *WorldFlagPropagator) Stats() FlagStats {
	return FlagStats{}
}

// Snapshot exports the flag set, reference counts, active groups, rules,
// conflicts and used group numbers.
func (p *WorldFlagPropagator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole propagator state from a snapshot.
func (p *WorldFlagPropagator) Restore(data []byte) error {
	return errNotImplemented
}
