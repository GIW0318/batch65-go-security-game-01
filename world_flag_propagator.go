package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

type conflictPair struct {
	A string
	B string
}

type flagGroup struct {
	group   int
	direct  []string
	flags   []string
	derived []string
	active  bool
	order   int
}

func (g *flagGroup) result() CommitResult {
	return CommitResult{
		Group:   g.group,
		Flags:   append([]string(nil), g.flags...),
		Derived: append([]string(nil), g.derived...),
	}
}

// WorldFlagPropagator owns the story flag set, the implication rules and the
// commit groups.
type WorldFlagPropagator struct {
	cfg FlagConfig
	mu  sync.Mutex

	rules          []Rule
	ruleSeen       map[Rule]struct{}
	conflicts      []conflictPair
	conflictSeen   map[[2]string]struct{}
	flags          map[string]int
	groups         map[int]*flagGroup
	activeGroups   int
	nextGroupOrder int
	commits        int
	revokes        int
}

// NewWorldFlagPropagator builds an empty propagator with the given bounds.
func NewWorldFlagPropagator(cfg FlagConfig) *WorldFlagPropagator {
	p := &WorldFlagPropagator{cfg: cfg}
	p.initialize()
	return p
}

func (p *WorldFlagPropagator) initialize() {
	if p.ruleSeen == nil {
		p.ruleSeen = make(map[Rule]struct{})
	}
	if p.conflictSeen == nil {
		p.conflictSeen = make(map[[2]string]struct{})
	}
	if p.flags == nil {
		p.flags = make(map[string]int)
	}
	if p.groups == nil {
		p.groups = make(map[int]*flagGroup)
	}
}

// Config returns the bounds the propagator was built with.
func (p *WorldFlagPropagator) Config() FlagConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// AddRule registers one implication rule.
func (p *WorldFlagPropagator) AddRule(from, to string) error {
	if blank(from) || blank(to) || from == to {
		return ErrInvalidRule
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initialize()

	rule := Rule{From: from, To: to}
	if _, exists := p.ruleSeen[rule]; exists {
		return nil
	}
	p.ruleSeen[rule] = struct{}{}
	p.rules = append(p.rules, rule)
	return nil
}

// AddConflict registers one mutually exclusive flag pair.
func (p *WorldFlagPropagator) AddConflict(a, b string) error {
	if blank(a) || blank(b) || a == b {
		return ErrInvalidConflict
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initialize()

	key := conflictKey(a, b)
	if _, exists := p.conflictSeen[key]; exists {
		return nil
	}
	p.conflictSeen[key] = struct{}{}
	p.conflicts = append(p.conflicts, conflictPair{A: key[0], B: key[1]})
	return nil
}

// Commit writes one group of direct flags and its implication closure.
func (p *WorldFlagPropagator) Commit(group int, flags []string) (CommitResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initialize()

	if existing, ok := p.groups[group]; ok {
		return existing.result(), nil
	}

	direct, err := normalizeCommitFlags(flags)
	if err != nil {
		return CommitResult{}, err
	}
	if p.cfg.MaxFlagsPerGroup > 0 && len(direct) > p.cfg.MaxFlagsPerGroup {
		return CommitResult{}, ErrGroupBudget
	}
	if p.cfg.MaxCommitDepth > 0 && p.activeGroups >= p.cfg.MaxCommitDepth {
		return CommitResult{}, ErrDepthBudget
	}

	directSet := make(map[string]bool, len(direct))
	local := make(map[string]bool, len(direct))
	for _, flag := range direct {
		directSet[flag] = true
		local[flag] = true
	}

	if p.hasCandidateConflict(local) {
		return CommitResult{}, ErrGroupConflict
	}

	rounds := 0
	for {
		next := make(map[string]bool, len(local))
		for flag := range local {
			next[flag] = true
		}

		changed := false
		for _, rule := range p.rules {
			if local[rule.From] && !local[rule.To] {
				next[rule.To] = true
				changed = true
			}
		}
		if !changed {
			break
		}

		rounds++
		if p.cfg.MaxClosureRounds > 0 && rounds > p.cfg.MaxClosureRounds {
			return CommitResult{}, ErrClosureBudget
		}

		local = next
		if p.hasCandidateConflict(local) || p.hasDerivedConflictEndpoint(local, directSet) {
			return CommitResult{}, ErrGroupConflict
		}
	}

	allFlags := sortedSetKeys(local)
	derived := sortedSetDifference(local, directSet)

	for _, flag := range allFlags {
		p.flags[flag]++
	}

	record := &flagGroup{
		group:   group,
		direct:  direct,
		flags:   allFlags,
		derived: derived,
		active:  true,
		order:   p.nextGroupOrder,
	}
	p.groups[group] = record
	p.nextGroupOrder++
	p.activeGroups++
	p.commits++

	return record.result(), nil
}

// Revoke rolls one commit group back together with its derived flags.
func (p *WorldFlagPropagator) Revoke(group int) (RevokeResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initialize()

	target, ok := p.groups[group]
	if !ok || !target.active {
		return RevokeResult{}, ErrGroupNotFound
	}

	rolledBack := map[int]*flagGroup{group: target}
	referenced := make(map[string]bool, len(target.flags))
	for _, flag := range target.flags {
		referenced[flag] = true
	}

	later := p.activeGroupsAfter(target.order)
	for {
		changed := false
		for _, candidate := range later {
			if _, done := rolledBack[candidate.group]; done {
				continue
			}
			if !intersectsSet(candidate.flags, referenced) {
				continue
			}
			rolledBack[candidate.group] = candidate
			for _, flag := range candidate.flags {
				referenced[flag] = true
			}
			changed = true
		}
		if !changed {
			break
		}
	}

	before := make(map[string]bool, len(p.flags))
	for flag := range p.flags {
		before[flag] = true
	}

	groupIDs := make([]int, 0, len(rolledBack))
	for id := range rolledBack {
		groupIDs = append(groupIDs, id)
	}
	sort.Ints(groupIDs)

	for _, id := range groupIDs {
		record := rolledBack[id]
		for _, flag := range record.flags {
			remaining := p.flags[flag] - 1
			if remaining <= 0 {
				delete(p.flags, flag)
			} else {
				p.flags[flag] = remaining
			}
		}
		record.active = false
		p.activeGroups--
	}

	removed := make([]string, 0, len(before))
	for flag := range before {
		if !p.has(flag) {
			removed = append(removed, flag)
		}
	}
	sort.Strings(removed)

	p.revokes++

	return RevokeResult{
		Group:   group,
		Groups:  groupIDs,
		Removed: removed,
	}, nil
}

// Has reports whether one story flag is currently set.
func (p *WorldFlagPropagator) Has(flag string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.has(flag)
}

func (p *WorldFlagPropagator) has(flag string) bool {
	return p.flags[flag] > 0
}

// Flags returns every set story flag in ascending order.
func (p *WorldFlagPropagator) Flags() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return sortedRefKeys(p.flags)
}

// Groups returns the active commit groups ordered by group number.
func (p *WorldFlagPropagator) Groups() []GroupInfo {
	p.mu.Lock()
	defer p.mu.Unlock()

	groups := make([]GroupInfo, 0, p.activeGroups)
	for _, record := range p.groups {
		if !record.active {
			continue
		}
		groups = append(groups, GroupInfo{
			Group:   record.group,
			Flags:   append([]string(nil), record.direct...),
			Derived: append([]string(nil), record.derived...),
			Active:  true,
		})
	}
	sort.Slice(groups, func(i, j int) bool {
		return groups[i].Group < groups[j].Group
	})
	return groups
}

// Stats reports the propagator counters.
func (p *WorldFlagPropagator) Stats() FlagStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return FlagStats{
		Flags:     len(p.flags),
		Groups:    p.activeGroups,
		Rules:     len(p.rules),
		Conflicts: len(p.conflicts),
		Commits:   p.commits,
		Revokes:   p.revokes,
	}
}

type conflictSnapshot struct {
	A string `json:"a"`
	B string `json:"b"`
}

type groupSnapshot struct {
	Group   int      `json:"group"`
	Direct  []string `json:"direct"`
	Flags   []string `json:"flags"`
	Derived []string `json:"derived"`
	Active  bool     `json:"active"`
	Order   int      `json:"order"`
}

type flagSnapshot struct {
	Version   int                `json:"version"`
	Config    FlagConfig         `json:"config"`
	Rules     []Rule             `json:"rules"`
	Conflicts []conflictSnapshot `json:"conflicts"`
	Flags     map[string]int     `json:"flags"`
	Groups    []groupSnapshot    `json:"groups"`
	NextOrder int                `json:"next_order"`
	Commits   int                `json:"commits"`
	Revokes   int                `json:"revokes"`
}

const flagSnapshotVersion = 1

// Snapshot exports the flag set, reference counts, active groups, rules,
// conflicts and used group numbers.
func (p *WorldFlagPropagator) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initialize()

	snapshot := flagSnapshot{
		Version:   flagSnapshotVersion,
		Config:    p.cfg,
		Rules:     append([]Rule(nil), p.rules...),
		Conflicts: make([]conflictSnapshot, 0, len(p.conflicts)),
		Flags:     make(map[string]int, len(p.flags)),
		Groups:    make([]groupSnapshot, 0, len(p.groups)),
		NextOrder: p.nextGroupOrder,
		Commits:   p.commits,
		Revokes:   p.revokes,
	}
	for _, pair := range p.conflicts {
		snapshot.Conflicts = append(snapshot.Conflicts, conflictSnapshot{A: pair.A, B: pair.B})
	}
	for flag, count := range p.flags {
		snapshot.Flags[flag] = count
	}

	for _, record := range p.groups {
		snapshot.Groups = append(snapshot.Groups, groupSnapshot{
			Group:   record.group,
			Direct:  append([]string(nil), record.direct...),
			Flags:   append([]string(nil), record.flags...),
			Derived: append([]string(nil), record.derived...),
			Active:  record.active,
			Order:   record.order,
		})
	}
	sort.Slice(snapshot.Groups, func(i, j int) bool {
		if snapshot.Groups[i].Order == snapshot.Groups[j].Order {
			return snapshot.Groups[i].Group < snapshot.Groups[j].Group
		}
		return snapshot.Groups[i].Order < snapshot.Groups[j].Order
	})

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole propagator state from a snapshot.
func (p *WorldFlagPropagator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot flagSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != flagSnapshotVersion {
		return ErrBadSnapshot
	}

	restored, err := buildFromSnapshot(snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = restored.cfg
	p.rules = restored.rules
	p.ruleSeen = restored.ruleSeen
	p.conflicts = restored.conflicts
	p.conflictSeen = restored.conflictSeen
	p.flags = restored.flags
	p.groups = restored.groups
	p.activeGroups = restored.activeGroups
	p.nextGroupOrder = restored.nextGroupOrder
	p.commits = restored.commits
	p.revokes = restored.revokes
	return nil
}

func buildFromSnapshot(snapshot flagSnapshot) (*WorldFlagPropagator, error) {
	restored := &WorldFlagPropagator{
		cfg:          snapshot.Config,
		ruleSeen:     make(map[Rule]struct{}),
		conflictSeen: make(map[[2]string]struct{}),
		flags:        make(map[string]int),
		groups:       make(map[int]*flagGroup),
	}

	for _, rule := range snapshot.Rules {
		if blank(rule.From) || blank(rule.To) || rule.From == rule.To {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.ruleSeen[rule]; exists {
			continue
		}
		restored.ruleSeen[rule] = struct{}{}
		restored.rules = append(restored.rules, rule)
	}

	for _, pair := range snapshot.Conflicts {
		if blank(pair.A) || blank(pair.B) || pair.A == pair.B {
			return nil, ErrBadSnapshot
		}
		key := conflictKey(pair.A, pair.B)
		if _, exists := restored.conflictSeen[key]; exists {
			continue
		}
		restored.conflictSeen[key] = struct{}{}
		restored.conflicts = append(restored.conflicts, conflictPair{A: key[0], B: key[1]})
	}

	for flag, count := range snapshot.Flags {
		if blank(flag) || count <= 0 {
			return nil, ErrBadSnapshot
		}
		restored.flags[flag] = count
	}

	orders := make(map[int]bool, len(snapshot.Groups))
	maxOrder := -1
	for _, group := range snapshot.Groups {
		if _, exists := restored.groups[group.Group]; exists {
			return nil, ErrBadSnapshot
		}
		if group.Order < 0 {
			return nil, ErrBadSnapshot
		}
		if orders[group.Order] {
			return nil, ErrBadSnapshot
		}
		orders[group.Order] = true
		if group.Order > maxOrder {
			maxOrder = group.Order
		}

		direct := uniqueSorted(group.Direct)
		if len(direct) == 0 {
			return nil, ErrBadSnapshot
		}
		for _, flag := range direct {
			if blank(flag) {
				return nil, ErrBadSnapshot
			}
		}

		allFlags := uniqueSorted(group.Flags)
		if len(allFlags) == 0 {
			return nil, ErrBadSnapshot
		}
		for _, flag := range allFlags {
			if blank(flag) {
				return nil, ErrBadSnapshot
			}
		}
		directSet := make(map[string]bool, len(direct))
		for _, flag := range direct {
			directSet[flag] = true
			if !containsString(allFlags, flag) {
				return nil, ErrBadSnapshot
			}
		}

		record := &flagGroup{
			group:   group.Group,
			direct:  direct,
			flags:   allFlags,
			derived: sortedSetDifferenceFromSlice(allFlags, directSet),
			active:  group.Active,
			order:   group.Order,
		}
		restored.groups[group.Group] = record
		if record.active {
			restored.activeGroups++
		}
	}

	refs := make(map[string]int, len(restored.flags))
	for _, record := range restored.groups {
		if !record.active {
			continue
		}
		for _, flag := range record.flags {
			refs[flag]++
		}
	}
	if len(refs) != len(restored.flags) {
		return nil, ErrBadSnapshot
	}
	for flag, count := range restored.flags {
		if refs[flag] != count {
			return nil, ErrBadSnapshot
		}
	}

	restored.nextGroupOrder = snapshot.NextOrder
	if minNext := maxOrder + 1; restored.nextGroupOrder < minNext {
		restored.nextGroupOrder = minNext
	}
	if restored.nextGroupOrder < 0 {
		return nil, ErrBadSnapshot
	}
	if snapshot.Commits < 0 || snapshot.Revokes < 0 {
		return nil, ErrBadSnapshot
	}
	restored.commits = snapshot.Commits
	restored.revokes = snapshot.Revokes

	return restored, nil
}

func (p *WorldFlagPropagator) hasCandidateConflict(candidate map[string]bool) bool {
	for _, pair := range p.conflicts {
		aSet := p.flags[pair.A] > 0 || candidate[pair.A]
		bSet := p.flags[pair.B] > 0 || candidate[pair.B]
		if aSet && bSet {
			return true
		}
	}
	return false
}

func (p *WorldFlagPropagator) hasDerivedConflictEndpoint(candidate map[string]bool, direct map[string]bool) bool {
	for _, pair := range p.conflicts {
		aDerived := candidate[pair.A] && !direct[pair.A]
		bDerived := candidate[pair.B] && !direct[pair.B]
		if aDerived && !candidate[pair.B] && p.flags[pair.B] == 0 {
			return true
		}
		if bDerived && !candidate[pair.A] && p.flags[pair.A] == 0 {
			return true
		}
	}
	return false
}

func (p *WorldFlagPropagator) activeGroupsAfter(order int) []*flagGroup {
	groups := make([]*flagGroup, 0, p.activeGroups)
	for _, record := range p.groups {
		if record.active && record.order > order {
			groups = append(groups, record)
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		return groups[i].order < groups[j].order
	})
	return groups
}

func normalizeCommitFlags(flags []string) ([]string, error) {
	if len(flags) == 0 {
		return nil, ErrInvalidFlag
	}

	direct := make([]string, 0, len(flags))
	seen := make(map[string]bool, len(flags))
	for _, flag := range flags {
		if blank(flag) {
			return nil, ErrInvalidFlag
		}
		if seen[flag] {
			continue
		}
		seen[flag] = true
		direct = append(direct, flag)
	}
	sort.Strings(direct)
	return direct, nil
}

func blank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func conflictKey(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}
	return [2]string{a, b}
}

func intersectsSet(flags []string, set map[string]bool) bool {
	for _, flag := range flags {
		if set[flag] {
			return true
		}
	}
	return false
}

func containsString(values []string, target string) bool {
	index := sort.SearchStrings(values, target)
	return index < len(values) && values[index] == target
}

func sortedSetKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedRefKeys(set map[string]int) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedSetDifference(values map[string]bool, exclude map[string]bool) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		if exclude[value] {
			continue
		}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sortedSetDifferenceFromSlice(values []string, exclude map[string]bool) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if !exclude[value] {
			result = append(result, value)
		}
	}
	return result
}

func uniqueSorted(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	set := make(map[string]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	result := make([]string, 0, len(set))
	for value := range set {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
