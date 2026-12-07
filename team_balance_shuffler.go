package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while registering players, splitting the roster and
// swapping players between the two teams.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrPlayerExists     = errors.New("player already registered")
	ErrPlayerNotFound   = errors.New("player not found")
	ErrNotEnoughPlayers = errors.New("not enough players to split")
	ErrTeamGap          = errors.New("team size gap not allowed")
	ErrNoSplit          = errors.New("no split has been made")
	ErrSplitLocked      = errors.New("split already locked")
	ErrSwapSize         = errors.New("swap exceeds the player budget")
	ErrSwapNotImproving = errors.New("swap does not reduce the power gap")
	ErrSwapRepeated     = errors.New("swap already applied")
	ErrBadSnapshot      = errors.New("malformed split snapshot")
)

// Stage is the progress of the opening split.
type Stage int

const (
	// StageEmpty means no split has been made.
	StageEmpty Stage = iota
	// StageSplit means the greedy first split is ready.
	StageSplit
	// StageAdjusting means at least one cross-team swap was accepted.
	StageAdjusting
	// StageLocked means the split was committed.
	StageLocked
)

// String returns the stage name.
func (s Stage) String() string {
	switch s {
	case StageEmpty:
		return "empty"
	case StageSplit:
		return "split"
	case StageAdjusting:
		return "adjusting"
	case StageLocked:
		return "locked"
	default:
		return "unknown"
	}
}

// ShuffleConfig carries the swap and team size bounds. A non-positive
// SwapBudget means no swap is allowed, and a non-positive MaxSwapSide means no
// per-swap player bound.
type ShuffleConfig struct {
	SwapBudget  int
	MaxTeamGap  int
	MaxSwapSide int
}

// Player is one registered participant with a power rating.
type Player struct {
	ID    string
	Power int
}

// SwapRecord is one accepted cross-team exchange.
type SwapRecord struct {
	Seq    int
	TeamA  []string
	TeamB  []string
	Before int
	After  int
}

// Draft is the current two-team roster and its power summary.
type Draft struct {
	TeamA []string
	TeamB []string
	SumA  int
	SumB  int
	Gap   int
	Stage Stage
}

// SwapResult reports the draft after one accepted swap together with the
// record written for it.
type SwapResult struct {
	Draft  Draft
	Record SwapRecord
}

// ShuffleStats reports split activity.
type ShuffleStats struct {
	Players       int
	Shuffles      int
	AcceptedSwaps int
	RejectedSwaps int
	LockedCount   int
}

// TeamBalanceShuffler owns the player roster, the current draft and the swap
// records of one opening split.
type TeamBalanceShuffler struct {
	cfg     ShuffleConfig
	players map[string]Player
	order   []string
	draft   Draft
	used    map[string]bool
	records []SwapRecord
	seq     int
	stats   ShuffleStats
	mu      sync.Mutex
}

// NewTeamBalanceShuffler builds an empty shuffler with the given bounds.
func NewTeamBalanceShuffler(cfg ShuffleConfig) *TeamBalanceShuffler {
	return &TeamBalanceShuffler{
		cfg:     cfg,
		players: make(map[string]Player),
		used:    make(map[string]bool),
	}
}

// Config returns the bounds the shuffler was built with.
func (r *TeamBalanceShuffler) Config() ShuffleConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// RegisterPlayer adds one player to the roster.
func (r *TeamBalanceShuffler) RegisterPlayer(p Player) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if strings.TrimSpace(p.ID) == "" || p.Power < 0 {
		return ErrInvalidRequest
	}
	if r.players == nil {
		r.players = make(map[string]Player)
	}
	if _, exists := r.players[p.ID]; exists {
		return ErrPlayerExists
	}

	r.players[p.ID] = p
	r.order = append(r.order, p.ID)
	return nil
}

// Player returns one registered player.
func (r *TeamBalanceShuffler) Player(id string) (Player, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.players[id]
	return p, ok
}

// RemovePlayer removes one player and clears any unlocked draft.
func (r *TeamBalanceShuffler) RemovePlayer(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.players[id]; !exists {
		return ErrPlayerNotFound
	}

	delete(r.players, id)
	for i, existing := range r.order {
		if existing == id {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	r.invalidateUnlockedSplit()
	return nil
}

// PlayerCount returns the current roster size.
func (r *TeamBalanceShuffler) PlayerCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.players)
}

// Shuffle builds the greedy first split from the current roster.
func (r *TeamBalanceShuffler) Shuffle() (Draft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.draft.Stage == StageLocked {
		return Draft{}, ErrSplitLocked
	}
	if len(r.players) < 2 {
		return Draft{}, ErrNotEnoughPlayers
	}

	draft := r.buildInitialSplit()
	if abs(len(draft.TeamA)-len(draft.TeamB)) > r.cfg.MaxTeamGap {
		return Draft{}, ErrTeamGap
	}

	r.draft = draft
	r.used = make(map[string]bool)
	r.records = nil
	r.seq = 0
	r.stats.Shuffles++
	return cloneDraft(r.draft), nil
}

// Swap exchanges the players of one side with the players of the other side
// when the power gap strictly drops.
func (r *TeamBalanceShuffler) Swap(teamA, teamB []string) (SwapResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	result, err := r.swapLocked(teamA, teamB)
	if err != nil {
		r.stats.RejectedSwaps++
		return SwapResult{}, err
	}
	return result, nil
}

// AutoRebalance applies improving swaps until the budget is spent or no
// improving swap remains, then commits the split.
func (r *TeamBalanceShuffler) AutoRebalance() (Draft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.draft.Stage == StageLocked {
		return Draft{}, ErrSplitLocked
	}
	if r.draft.Stage == StageEmpty {
		return Draft{}, ErrNoSplit
	}

	for r.cfg.SwapBudget > 0 && len(r.records) < r.cfg.SwapBudget {
		teamA, teamB, ok := r.bestImprovingSwap()
		if !ok {
			break
		}
		r.applySwapLocked(teamA, teamB)
	}

	return r.commitLocked()
}

// Commit locks the current split and returns the final draft.
func (r *TeamBalanceShuffler) Commit() (Draft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.commitLocked()
}

// Draft returns the current draft.
func (r *TeamBalanceShuffler) Draft() (Draft, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.draft.Stage == StageEmpty {
		return Draft{}, false
	}
	return cloneDraft(r.draft), true
}

// Swaps returns the accepted swap records in sequence order.
func (r *TeamBalanceShuffler) Swaps() []SwapRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneRecords(r.records)
}

// Stats reports roster and split counters.
func (r *TeamBalanceShuffler) Stats() ShuffleStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	stats := r.stats
	stats.Players = len(r.players)
	return stats
}

// Snapshot exports the roster, draft, swap pairs and counters.
func (r *TeamBalanceShuffler) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	players := make([]Player, 0, len(r.players))
	for _, p := range r.players {
		players = append(players, p)
	}
	sort.Slice(players, func(i, j int) bool {
		return players[i].ID < players[j].ID
	})

	used := make([]string, 0, len(r.used))
	for key := range r.used {
		used = append(used, key)
	}
	sort.Strings(used)
	stats := r.stats
	stats.Players = len(r.players)

	state := snapshotState{
		Version: snapshotVersion,
		Config:  r.cfg,
		Players: players,
		Draft:   cloneDraft(r.draft),
		Used:    used,
		Records: cloneRecords(r.records),
		Seq:     r.seq,
		Stats:   stats,
	}
	return json.Marshal(state)
}

// Restore replaces the whole shuffler state from a snapshot.
func (r *TeamBalanceShuffler) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(state); err != nil {
		return err
	}

	players := make(map[string]Player, len(state.Players))
	order := make([]string, 0, len(state.Players))
	for _, p := range state.Players {
		players[p.ID] = p
		order = append(order, p.ID)
	}
	sort.Strings(order)

	used := make(map[string]bool, len(state.Used))
	for _, key := range state.Used {
		used[key] = true
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = state.Config
	r.players = players
	r.order = order
	r.draft = cloneDraft(state.Draft)
	r.used = used
	r.records = cloneRecords(state.Records)
	r.seq = state.Seq
	r.stats = state.Stats
	r.stats.Players = len(players)
	return nil
}

const snapshotVersion = 1

type snapshotState struct {
	Version int           `json:"version"`
	Config  ShuffleConfig `json:"config"`
	Players []Player      `json:"players"`
	Draft   Draft         `json:"draft"`
	Used    []string      `json:"used"`
	Records []SwapRecord  `json:"records"`
	Seq     int           `json:"seq"`
	Stats   ShuffleStats  `json:"stats"`
}

func (r *TeamBalanceShuffler) buildInitialSplit() Draft {
	ids := make([]string, 0, len(r.players))
	for id := range r.players {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		pi, pj := r.players[ids[i]], r.players[ids[j]]
		if pi.Power != pj.Power {
			return pi.Power > pj.Power
		}
		return pi.ID < pj.ID
	})

	teamA := make([]string, 0, (len(ids)+1)/2)
	teamB := make([]string, 0, len(ids)/2)
	for i, id := range ids {
		if i%2 == 0 {
			teamA = append(teamA, id)
		} else {
			teamB = append(teamB, id)
		}
	}
	sort.Strings(teamA)
	sort.Strings(teamB)

	sumA := r.sumIDs(teamA)
	sumB := r.sumIDs(teamB)
	return Draft{
		TeamA: teamA,
		TeamB: teamB,
		SumA:  sumA,
		SumB:  sumB,
		Gap:   abs(sumA - sumB),
		Stage: StageSplit,
	}
}

func (r *TeamBalanceShuffler) swapLocked(teamA, teamB []string) (SwapResult, error) {
	if r.draft.Stage == StageLocked {
		return SwapResult{}, ErrSplitLocked
	}
	if r.draft.Stage == StageEmpty {
		return SwapResult{}, ErrNoSplit
	}
	if len(teamA) == 0 || len(teamA) != len(teamB) {
		return SwapResult{}, ErrInvalidRequest
	}
	if hasDuplicateIDs(teamA) || hasDuplicateIDs(teamB) || slicesOverlap(teamA, teamB) {
		return SwapResult{}, ErrInvalidRequest
	}
	if r.cfg.MaxSwapSide > 0 && len(teamA) > r.cfg.MaxSwapSide {
		return SwapResult{}, ErrSwapSize
	}

	for _, id := range teamA {
		if _, ok := r.players[id]; !ok {
			return SwapResult{}, ErrPlayerNotFound
		}
	}
	for _, id := range teamB {
		if _, ok := r.players[id]; !ok {
			return SwapResult{}, ErrPlayerNotFound
		}
	}

	key := swapPairKey(teamA, teamB)
	if r.used[key] {
		return SwapResult{}, ErrSwapRepeated
	}

	if !containsAll(r.draft.TeamA, teamA) || !containsAll(r.draft.TeamB, teamB) {
		return SwapResult{}, ErrInvalidRequest
	}
	if r.cfg.SwapBudget <= 0 || len(r.records) >= r.cfg.SwapBudget {
		return SwapResult{}, ErrInvalidRequest
	}

	beforeGap := abs(r.draft.SumA - r.draft.SumB)
	sumA := r.sumIDs(teamA)
	sumB := r.sumIDs(teamB)
	afterDiff := (r.draft.SumA - sumA + sumB) - (r.draft.SumB - sumB + sumA)
	afterGap := abs(afterDiff)
	if afterGap >= beforeGap {
		return SwapResult{}, ErrSwapNotImproving
	}

	record := r.applySwapLocked(teamA, teamB)
	return SwapResult{Draft: cloneDraft(r.draft), Record: record}, nil
}

func (r *TeamBalanceShuffler) applySwapLocked(teamA, teamB []string) SwapRecord {
	before := abs(r.draft.SumA - r.draft.SumB)

	outA := make(map[string]bool, len(teamA))
	for _, id := range teamA {
		outA[id] = true
	}
	outB := make(map[string]bool, len(teamB))
	for _, id := range teamB {
		outB[id] = true
	}

	newA := make([]string, 0, len(r.draft.TeamA)-len(teamA)+len(teamB))
	for _, id := range r.draft.TeamA {
		if !outA[id] {
			newA = append(newA, id)
		}
	}
	newA = append(newA, teamB...)
	sort.Strings(newA)

	newB := make([]string, 0, len(r.draft.TeamB)-len(teamB)+len(teamA))
	for _, id := range r.draft.TeamB {
		if !outB[id] {
			newB = append(newB, id)
		}
	}
	newB = append(newB, teamA...)
	sort.Strings(newB)

	r.draft.TeamA = newA
	r.draft.TeamB = newB
	r.draft.SumA = r.sumIDs(newA)
	r.draft.SumB = r.sumIDs(newB)
	r.draft.Gap = abs(r.draft.SumA - r.draft.SumB)
	r.draft.Stage = StageAdjusting

	r.seq++
	record := SwapRecord{
		Seq:    r.seq,
		TeamA:  sortedCopy(teamA),
		TeamB:  sortedCopy(teamB),
		Before: before,
		After:  r.draft.Gap,
	}
	r.records = append(r.records, record)
	r.used[swapPairKey(teamA, teamB)] = true
	r.stats.AcceptedSwaps++
	return cloneRecord(record)
}

func (r *TeamBalanceShuffler) commitLocked() (Draft, error) {
	if r.draft.Stage == StageLocked {
		return Draft{}, ErrSplitLocked
	}
	if r.draft.Stage == StageEmpty {
		return Draft{}, ErrNoSplit
	}

	r.draft.Stage = StageLocked
	r.stats.LockedCount++
	return cloneDraft(r.draft), nil
}

func (r *TeamBalanceShuffler) bestImprovingSwap() ([]string, []string, bool) {
	maxSide := len(r.draft.TeamA)
	if n := len(r.draft.TeamB); n < maxSide {
		maxSide = n
	}
	if r.cfg.MaxSwapSide > 0 && r.cfg.MaxSwapSide < maxSide {
		maxSide = r.cfg.MaxSwapSide
	}
	if maxSide <= 0 {
		return nil, nil, false
	}

	bestGain := 0
	var bestA, bestB []string
	var bestOrder candidateOrder
	found := false

	for sideSize := 1; sideSize <= maxSide; sideSize++ {
		forEachCombination(r.draft.TeamA, sideSize, func(subA []string) bool {
			forEachCombination(r.draft.TeamB, sideSize, func(subB []string) bool {
				if r.used[swapPairKey(subA, subB)] {
					return true
				}

				sumA := r.sumIDs(subA)
				sumB := r.sumIDs(subB)
				afterDiff := (r.draft.SumA - sumA + sumB) - (r.draft.SumB - sumB + sumA)
				afterGap := abs(afterDiff)
				gain := r.draft.Gap - afterGap
				if gain <= 0 {
					return true
				}

				order := makeCandidateOrder(subA, subB)
				if !found || gain > bestGain ||
					(gain == bestGain && order.less(bestOrder)) {
					found = true
					bestGain = gain
					bestA = sortedCopy(subA)
					bestB = sortedCopy(subB)
					bestOrder = order
				}
				return true
			})
			return true
		})
	}
	return bestA, bestB, found
}

type candidateOrder struct {
	participants []string
	teamA        []string
	teamB        []string
}

func makeCandidateOrder(teamA, teamB []string) candidateOrder {
	participants := append(append([]string(nil), teamA...), teamB...)
	sort.Strings(participants)
	return candidateOrder{
		participants: participants,
		teamA:        sortedCopy(teamA),
		teamB:        sortedCopy(teamB),
	}
}

func (o candidateOrder) less(other candidateOrder) bool {
	if cmp := compareStringSlices(o.participants, other.participants); cmp != 0 {
		return cmp < 0
	}
	if cmp := compareStringSlices(o.teamA, other.teamA); cmp != 0 {
		return cmp < 0
	}
	return compareStringSlices(o.teamB, other.teamB) < 0
}

func compareStringSlices(a, b []string) int {
	limit := len(a)
	if len(b) < limit {
		limit = len(b)
	}
	for i := 0; i < limit; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	default:
		return 0
	}
}

func forEachCombination(ids []string, size int, fn func([]string) bool) bool {
	if size <= 0 || size > len(ids) {
		return true
	}
	chosen := make([]string, size)
	var walk func(start, depth int) bool
	walk = func(start, depth int) bool {
		if depth == size {
			return fn(chosen)
		}
		remaining := size - depth
		for i := start; i <= len(ids)-remaining; i++ {
			chosen[depth] = ids[i]
			if !walk(i+1, depth+1) {
				return false
			}
		}
		return true
	}
	return walk(0, 0)
}

func (r *TeamBalanceShuffler) sumIDs(ids []string) int {
	sum := 0
	for _, id := range ids {
		sum += r.players[id].Power
	}
	return sum
}

func (r *TeamBalanceShuffler) invalidateUnlockedSplit() {
	switch r.draft.Stage {
	case StageSplit, StageAdjusting:
		r.draft = Draft{}
		r.used = make(map[string]bool)
		r.records = nil
		r.seq = 0
	}
}

func swapPairKey(teamA, teamB []string) string {
	participants := append(append([]string(nil), teamA...), teamB...)
	sort.Strings(participants)
	var builder strings.Builder
	for _, id := range participants {
		builder.WriteString(strconv.Itoa(len(id)))
		builder.WriteByte(':')
		builder.WriteString(id)
		builder.WriteByte(';')
	}
	return builder.String()
}

func hasDuplicateIDs(ids []string) bool {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return true
		}
		seen[id] = true
	}
	return false
}

func slicesOverlap(a, b []string) bool {
	seen := make(map[string]bool, len(a))
	for _, id := range a {
		seen[id] = true
	}
	for _, id := range b {
		if seen[id] {
			return true
		}
	}
	return false
}

func containsAll(ids, wanted []string) bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	for _, id := range wanted {
		if !set[id] {
			return false
		}
	}
	return true
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func sortedCopy(ids []string) []string {
	copyIDs := append([]string(nil), ids...)
	sort.Strings(copyIDs)
	return copyIDs
}

func cloneDraft(draft Draft) Draft {
	draft.TeamA = append([]string(nil), draft.TeamA...)
	draft.TeamB = append([]string(nil), draft.TeamB...)
	return draft
}

func cloneRecord(record SwapRecord) SwapRecord {
	record.TeamA = append([]string(nil), record.TeamA...)
	record.TeamB = append([]string(nil), record.TeamB...)
	return record
}

func cloneRecords(records []SwapRecord) []SwapRecord {
	if records == nil {
		return nil
	}
	cloned := make([]SwapRecord, len(records))
	for i, record := range records {
		cloned[i] = cloneRecord(record)
	}
	sort.Slice(cloned, func(i, j int) bool {
		return cloned[i].Seq < cloned[j].Seq
	})
	return cloned
}

func validateSnapshot(state snapshotState) error {
	if state.Version != snapshotVersion ||
		state.Seq < 0 ||
		state.Stats.Players < 0 ||
		state.Stats.Shuffles < 0 ||
		state.Stats.AcceptedSwaps < 0 ||
		state.Stats.RejectedSwaps < 0 ||
		state.Stats.LockedCount < 0 {
		return ErrBadSnapshot
	}
	if state.Draft.Stage < StageEmpty || state.Draft.Stage > StageLocked {
		return ErrBadSnapshot
	}

	players := make(map[string]Player, len(state.Players))
	for _, p := range state.Players {
		if strings.TrimSpace(p.ID) == "" || p.Power < 0 {
			return ErrBadSnapshot
		}
		if _, exists := players[p.ID]; exists {
			return ErrBadSnapshot
		}
		players[p.ID] = p
	}
	if state.Stats.Players != len(state.Players) {
		return ErrBadSnapshot
	}

	switch state.Draft.Stage {
	case StageEmpty:
		if len(state.Draft.TeamA) != 0 || len(state.Draft.TeamB) != 0 ||
			state.Draft.SumA != 0 || state.Draft.SumB != 0 || state.Draft.Gap != 0 {
			return ErrBadSnapshot
		}
	default:
		if len(state.Draft.TeamA) == 0 || len(state.Draft.TeamB) == 0 ||
			hasDuplicateIDs(state.Draft.TeamA) || hasDuplicateIDs(state.Draft.TeamB) ||
			slicesOverlap(state.Draft.TeamA, state.Draft.TeamB) {
			return ErrBadSnapshot
		}
		if !isSortedIDs(state.Draft.TeamA) || !isSortedIDs(state.Draft.TeamB) {
			return ErrBadSnapshot
		}
		if state.Draft.Stage != StageLocked {
			for _, id := range state.Draft.TeamA {
				if _, ok := players[id]; !ok {
					return ErrBadSnapshot
				}
			}
			for _, id := range state.Draft.TeamB {
				if _, ok := players[id]; !ok {
					return ErrBadSnapshot
				}
			}
			sumA := sumPlayerIDs(players, state.Draft.TeamA)
			sumB := sumPlayerIDs(players, state.Draft.TeamB)
			if state.Draft.SumA != sumA || state.Draft.SumB != sumB ||
				state.Draft.Gap != abs(sumA-sumB) {
				return ErrBadSnapshot
			}
		}
	}

	rebuiltUsed := make(map[string]bool, len(state.Records))
	lastSeq := 0
	for _, record := range state.Records {
		if record.Seq <= lastSeq || record.Seq > state.Seq ||
			len(record.TeamA) == 0 || len(record.TeamA) != len(record.TeamB) ||
			hasDuplicateIDs(record.TeamA) || hasDuplicateIDs(record.TeamB) ||
			slicesOverlap(record.TeamA, record.TeamB) ||
			record.Before < 0 || record.After < 0 || record.After >= record.Before ||
			!isSortedIDs(record.TeamA) || !isSortedIDs(record.TeamB) {
			return ErrBadSnapshot
		}
		lastSeq = record.Seq
		rebuiltUsed[swapPairKey(record.TeamA, record.TeamB)] = true
	}
	if state.Seq != len(state.Records) {
		return ErrBadSnapshot
	}

	used := make(map[string]bool, len(state.Used))
	for _, key := range state.Used {
		if used[key] {
			return ErrBadSnapshot
		}
		used[key] = true
	}
	if len(used) != len(rebuiltUsed) {
		return ErrBadSnapshot
	}
	for key := range rebuiltUsed {
		if !used[key] {
			return ErrBadSnapshot
		}
	}

	return nil
}

func sumPlayerIDs(players map[string]Player, ids []string) int {
	sum := 0
	for _, id := range ids {
		sum += players[id].Power
	}
	return sum
}

func isSortedIDs(ids []string) bool {
	for i := 1; i < len(ids); i++ {
		if ids[i] < ids[i-1] {
			return false
		}
	}
	return true
}
