package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering roles and players, while declaring
// preferences, while adjudicating seats and while changing roles.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrRoleExists      = errors.New("role already registered")
	ErrRoleNotFound    = errors.New("role not found")
	ErrPlayerExists    = errors.New("player already registered")
	ErrPlayerNotFound  = errors.New("player not found")
	ErrPreferenceLimit = errors.New("too many role preferences")
	ErrNoDeclaration   = errors.New("player has no declared preferences")
	ErrNoPlayers       = errors.New("no players registered")
	ErrResolved        = errors.New("seats already adjudicated")
	ErrNotResolved     = errors.New("seats not adjudicated yet")
	ErrRoleFull        = errors.New("role has no free slot")
	ErrNotAssigned     = errors.New("player has no seat")
	ErrLocked          = errors.New("seats already locked")
	ErrBadSnapshot     = errors.New("malformed preference snapshot")
)

const snapshotVersion = 1

// BrokerConfig carries the preference count bound and the overflow pool
// bound. A non-positive MaxPreferences means no preference bound, and a
// non-positive OverflowCap means no pool bound.
type BrokerConfig struct {
	MaxPreferences int
	OverflowCap    int
}

// Role is one position with a fixed number of slots.
type Role struct {
	ID    string
	Slots int
	Used  int
}

// Player is one participant with the frame it joined the lobby.
type Player struct {
	ID        string
	JoinFrame int
}

// Assignment is one player placed into one role.
type Assignment struct {
	PlayerID  string
	RoleID    string
	Choice    int
	JoinFrame int
	Overflow  bool
}

// Resolution is the seat table produced by one adjudication.
type Resolution struct {
	Assignments []Assignment
	Overflow    []string
	Unplaced    []string
	Locked      bool
}

// BrokerStats reports adjudication activity.
type BrokerStats struct {
	Roles      int
	Players    int
	Declared   int
	Resolved   int
	Locked     int
	Overflowed int
	Rejected   int
	Moves      int
}

type brokerSnapshot struct {
	Version      int                 `json:"version"`
	Config       BrokerConfig        `json:"config"`
	Roles        []Role              `json:"roles"`
	Players      []Player            `json:"players"`
	Declarations map[string][]string `json:"declarations"`
	Resolution   Resolution          `json:"resolution"`
	Resolved     bool                `json:"resolved"`
	Locked       bool                `json:"locked"`
	Stats        BrokerStats         `json:"stats"`
}

// RolePreferenceBroker owns role capacity, player declarations and the
// adjudicated seat table.
type RolePreferenceBroker struct {
	cfg      BrokerConfig
	roles    map[string]*Role
	players  map[string]*Player
	decls    map[string][]string
	order    []string
	result   Resolution
	slots    map[string]int
	resolved bool
	locked   bool
	stats    BrokerStats
	mu       sync.Mutex
}

// NewRolePreferenceBroker builds an empty broker with the given bounds.
func NewRolePreferenceBroker(cfg BrokerConfig) *RolePreferenceBroker {
	return &RolePreferenceBroker{
		cfg:     cfg,
		roles:   make(map[string]*Role),
		players: make(map[string]*Player),
		decls:   make(map[string][]string),
		slots:   make(map[string]int),
	}
}

// Config returns the bounds the broker was built with.
func (r *RolePreferenceBroker) Config() BrokerConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// RegisterRole adds one role and its slot count.
func (r *RolePreferenceBroker) RegisterRole(roleID string, slots int) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if strings.TrimSpace(roleID) == "" || slots <= 0 {
		return ErrInvalidRequest
	}
	if _, exists := r.roles[roleID]; exists {
		return ErrRoleExists
	}

	r.roles[roleID] = &Role{ID: roleID, Slots: slots}
	r.slots[roleID] = slots
	r.order = append(r.order, roleID)
	r.stats.Roles = len(r.roles)
	return nil
}

// Role returns one registered role together with its current usage.
func (r *RolePreferenceBroker) Role(roleID string) (Role, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	role, ok := r.roles[roleID]
	if !ok {
		return Role{}, false
	}
	return *role, true
}

// RegisterPlayer adds one player with the frame it joined.
func (r *RolePreferenceBroker) RegisterPlayer(p Player) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if strings.TrimSpace(p.ID) == "" || p.JoinFrame < 0 {
		return ErrInvalidRequest
	}
	if _, exists := r.players[p.ID]; exists {
		return ErrPlayerExists
	}

	player := p
	r.players[p.ID] = &player
	r.stats.Players = len(r.players)
	return nil
}

// Declare replaces the ordered role preferences of one player.
func (r *RolePreferenceBroker) Declare(playerID string, roles []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.locked {
		return ErrLocked
	}
	if r.resolved {
		return ErrResolved
	}
	if _, ok := r.players[playerID]; !ok {
		return ErrPlayerNotFound
	}

	seen := make(map[string]struct{}, len(roles))
	for _, roleID := range roles {
		if _, ok := r.roles[roleID]; !ok {
			return ErrRoleNotFound
		}
		if _, duplicate := seen[roleID]; duplicate {
			return ErrInvalidRequest
		}
		seen[roleID] = struct{}{}
	}
	if r.cfg.MaxPreferences > 0 && len(roles) > r.cfg.MaxPreferences {
		return ErrPreferenceLimit
	}

	preferences := make([]string, len(roles))
	copy(preferences, roles)
	r.decls[playerID] = preferences
	r.stats.Declared = len(r.decls)
	return nil
}

// Resolve adjudicates every declared preference by round and fills remaining
// slots from the overflow pool.
func (r *RolePreferenceBroker) Resolve() (Resolution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.resolved {
		return cloneResolution(r.result), nil
	}
	if len(r.players) == 0 {
		return Resolution{}, ErrNoPlayers
	}

	players := sortedPlayers(r.players)
	for _, player := range players {
		if _, declared := r.decls[player.ID]; !declared {
			return Resolution{}, ErrNoDeclaration
		}
	}

	assignments := make([]Assignment, 0, len(players))
	assigned := make(map[string]bool, len(players))

	maxPreferenceRound := 0
	for _, player := range players {
		if length := len(r.decls[player.ID]); length > maxPreferenceRound {
			maxPreferenceRound = length
		}
	}

	for round := 0; round < maxPreferenceRound; round++ {
		for _, player := range players {
			if assigned[player.ID] {
				continue
			}
			preferences := r.decls[player.ID]
			if round >= len(preferences) {
				continue
			}

			roleID := preferences[round]
			role := r.roles[roleID]
			if role == nil || role.Used >= role.Slots || r.slots[roleID] <= 0 {
				continue
			}

			role.Used++
			r.slots[roleID]--
			assignments = append(assignments, Assignment{
				PlayerID:  player.ID,
				RoleID:    roleID,
				Choice:    round,
				JoinFrame: player.JoinFrame,
			})
			assigned[player.ID] = true
		}
	}

	candidates := make([]string, 0)
	for _, player := range players {
		if !assigned[player.ID] {
			candidates = append(candidates, player.ID)
		}
	}
	r.stats.Overflowed += len(candidates)

	pool := candidates
	if r.cfg.OverflowCap > 0 && len(pool) > r.cfg.OverflowCap {
		r.stats.Rejected += len(pool) - r.cfg.OverflowCap
		pool = pool[:r.cfg.OverflowCap]
	}
	overflowPool := cloneStrings(pool)

	for _, roleID := range sortedRoleIDs(r.roles) {
		role := r.roles[roleID]
		for role.Used < role.Slots && len(pool) > 0 {
			playerID := pool[0]
			pool = pool[1:]
			player := r.players[playerID]

			role.Used++
			r.slots[roleID]--
			assignments = append(assignments, Assignment{
				PlayerID:  playerID,
				RoleID:    roleID,
				Choice:    -1,
				JoinFrame: player.JoinFrame,
				Overflow:  true,
			})
			assigned[playerID] = true
		}
	}

	unplaced := make([]string, 0)
	for _, player := range players {
		if !assigned[player.ID] {
			unplaced = append(unplaced, player.ID)
		}
	}

	sortAssignments(assignments)
	r.result = Resolution{
		Assignments: assignments,
		Overflow:    overflowPool,
		Unplaced:    unplaced,
		Locked:      false,
	}
	r.resolved = true
	r.stats.Resolved++
	return cloneResolution(r.result), nil
}

// Assignments returns the adjudicated seat table.
func (r *RolePreferenceBroker) Assignments() []Assignment {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneAssignments(r.result.Assignments)
}

// AssignmentOf returns the seat of one player.
func (r *RolePreferenceBroker) AssignmentOf(playerID string) (Assignment, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, assignment := range r.result.Assignments {
		if assignment.PlayerID == playerID {
			return assignment, true
		}
	}
	return Assignment{}, false
}

// OverflowPool returns the players that missed every declared role.
func (r *RolePreferenceBroker) OverflowPool() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneStrings(r.result.Overflow)
}

// RemainingSlots reports the free slots per role.
func (r *RolePreferenceBroker) RemainingSlots() map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make(map[string]int, len(r.slots))
	for roleID, remaining := range r.slots {
		result[roleID] = remaining
	}
	return result
}

// ChangeRole moves one seated player to another role with a free slot.
func (r *RolePreferenceBroker) ChangeRole(playerID, roleID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.locked {
		return ErrLocked
	}
	if !r.resolved {
		return ErrNotResolved
	}
	player, ok := r.players[playerID]
	if !ok {
		return ErrPlayerNotFound
	}

	assignmentIndex := -1
	for index := range r.result.Assignments {
		if r.result.Assignments[index].PlayerID == playerID {
			assignmentIndex = index
			break
		}
	}
	if assignmentIndex < 0 {
		return ErrNotAssigned
	}
	current := r.result.Assignments[assignmentIndex]
	target, ok := r.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	if current.RoleID == roleID {
		return nil
	}
	if target.Used >= target.Slots || r.slots[roleID] <= 0 {
		return ErrRoleFull
	}

	oldRole := r.roles[current.RoleID]
	if oldRole == nil || oldRole.Used <= 0 || r.slots[current.RoleID] >= oldRole.Slots {
		return ErrInvalidRequest
	}

	oldRole.Used--
	r.slots[current.RoleID]++
	target.Used++
	r.slots[roleID]--

	choice := -1
	for preferenceIndex, preferenceRoleID := range r.decls[playerID] {
		if preferenceRoleID == roleID {
			choice = preferenceIndex
			break
		}
	}

	current.RoleID = roleID
	current.Choice = choice
	current.JoinFrame = player.JoinFrame
	current.Overflow = choice < 0
	r.result.Assignments[assignmentIndex] = current
	r.stats.Moves++
	return nil
}

// Lock freezes the adjudicated seat table for the start of the match.
func (r *RolePreferenceBroker) Lock() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.resolved {
		return ErrNotResolved
	}
	if r.locked {
		return ErrLocked
	}

	r.locked = true
	r.stats.Locked++
	return nil
}

// Snapshot exports roles, players, declarations and the seat table.
func (r *RolePreferenceBroker) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := r.stats
	stats.Roles = len(r.roles)
	stats.Players = len(r.players)
	stats.Declared = len(r.decls)

	snapshot := brokerSnapshot{
		Version:      snapshotVersion,
		Config:       r.cfg,
		Roles:        make([]Role, 0, len(r.roles)),
		Players:      make([]Player, 0, len(r.players)),
		Declarations: make(map[string][]string, len(r.decls)),
		Resolution:   cloneResolution(r.result),
		Resolved:     r.resolved,
		Locked:       r.locked,
		Stats:        stats,
	}
	for _, role := range r.roles {
		snapshot.Roles = append(snapshot.Roles, *role)
	}
	sort.Slice(snapshot.Roles, func(i, j int) bool {
		return snapshot.Roles[i].ID < snapshot.Roles[j].ID
	})
	for _, player := range r.players {
		snapshot.Players = append(snapshot.Players, *player)
	}
	sort.Slice(snapshot.Players, func(i, j int) bool {
		return playerLess(snapshot.Players[i], snapshot.Players[j])
	})
	for playerID, preferences := range r.decls {
		snapshot.Declarations[playerID] = cloneStrings(preferences)
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the whole broker state from a snapshot.
func (r *RolePreferenceBroker) Restore(data []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	var snapshot brokerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	roles := make(map[string]*Role, len(snapshot.Roles))
	remaining := make(map[string]int, len(snapshot.Roles))
	for _, role := range snapshot.Roles {
		if strings.TrimSpace(role.ID) == "" || role.Slots <= 0 ||
			role.Used < 0 || role.Used > role.Slots {
			return ErrBadSnapshot
		}
		if _, exists := roles[role.ID]; exists {
			return ErrBadSnapshot
		}
		roleCopy := role
		roles[role.ID] = &roleCopy
		remaining[role.ID] = role.Slots - role.Used
	}

	players := make(map[string]*Player, len(snapshot.Players))
	for _, player := range snapshot.Players {
		if strings.TrimSpace(player.ID) == "" || player.JoinFrame < 0 {
			return ErrBadSnapshot
		}
		if _, exists := players[player.ID]; exists {
			return ErrBadSnapshot
		}
		playerCopy := player
		players[player.ID] = &playerCopy
	}

	declarations := make(map[string][]string, len(snapshot.Declarations))
	for playerID, preferences := range snapshot.Declarations {
		if _, ok := players[playerID]; !ok {
			return ErrBadSnapshot
		}
		declared := make([]string, len(preferences))
		seen := make(map[string]struct{}, len(preferences))
		for index, roleID := range preferences {
			if _, ok := roles[roleID]; !ok {
				return ErrBadSnapshot
			}
			if _, duplicate := seen[roleID]; duplicate {
				return ErrBadSnapshot
			}
			seen[roleID] = struct{}{}
			declared[index] = roleID
		}
		if snapshot.Config.MaxPreferences > 0 && len(declared) > snapshot.Config.MaxPreferences {
			return ErrBadSnapshot
		}
		declarations[playerID] = declared
	}

	seats := make(map[string]Assignment, len(snapshot.Resolution.Assignments))
	usedByRole := make(map[string]int, len(roles))
	for _, assignment := range snapshot.Resolution.Assignments {
		player, ok := players[assignment.PlayerID]
		if !ok {
			return ErrBadSnapshot
		}
		if _, ok := roles[assignment.RoleID]; !ok {
			return ErrBadSnapshot
		}
		if assignment.JoinFrame != player.JoinFrame {
			return ErrBadSnapshot
		}
		if _, exists := seats[assignment.PlayerID]; exists {
			return ErrBadSnapshot
		}
		if assignment.Overflow {
			if assignment.Choice != -1 {
				return ErrBadSnapshot
			}
		} else {
			preferences := declarations[assignment.PlayerID]
			if assignment.Choice < 0 || assignment.Choice >= len(preferences) ||
				preferences[assignment.Choice] != assignment.RoleID {
				return ErrBadSnapshot
			}
		}
		seats[assignment.PlayerID] = assignment
		usedByRole[assignment.RoleID]++
	}
	for roleID, role := range roles {
		if usedByRole[roleID] != role.Used {
			return ErrBadSnapshot
		}
	}
	for _, playerID := range snapshot.Resolution.Overflow {
		if _, ok := players[playerID]; !ok {
			return ErrBadSnapshot
		}
	}
	for _, playerID := range snapshot.Resolution.Unplaced {
		if _, ok := players[playerID]; !ok {
			return ErrBadSnapshot
		}
		if _, seated := seats[playerID]; seated {
			return ErrBadSnapshot
		}
	}
	if snapshot.Resolved {
		for playerID := range players {
			_, seated := seats[playerID]
			unplaced := containsString(snapshot.Resolution.Unplaced, playerID)
			if seated == unplaced {
				return ErrBadSnapshot
			}
		}
	}
	if snapshot.Locked && !snapshot.Resolved {
		return ErrBadSnapshot
	}

	assignments := cloneAssignments(snapshot.Resolution.Assignments)
	sortAssignments(assignments)
	r.cfg = snapshot.Config
	r.roles = roles
	r.players = players
	r.decls = declarations
	r.slots = remaining
	r.order = sortedRoleIDs(roles)
	r.result = Resolution{
		Assignments: assignments,
		Overflow:    cloneStrings(snapshot.Resolution.Overflow),
		Unplaced:    cloneStrings(snapshot.Resolution.Unplaced),
		Locked:      snapshot.Resolution.Locked,
	}
	r.resolved = snapshot.Resolved
	r.locked = snapshot.Locked
	r.stats = snapshot.Stats
	return nil
}

// Stats reports role, player, adjudication and move counters.
func (r *RolePreferenceBroker) Stats() BrokerStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := r.stats
	stats.Roles = len(r.roles)
	stats.Players = len(r.players)
	stats.Declared = len(r.decls)
	return stats
}

func cloneResolution(resolution Resolution) Resolution {
	cloned := resolution
	cloned.Assignments = cloneAssignments(resolution.Assignments)
	cloned.Overflow = cloneStrings(resolution.Overflow)
	cloned.Unplaced = cloneStrings(resolution.Unplaced)
	return cloned
}

func cloneAssignments(assignments []Assignment) []Assignment {
	if assignments == nil {
		return nil
	}
	cloned := make([]Assignment, len(assignments))
	copy(cloned, assignments)
	return cloned
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func sortedPlayers(players map[string]*Player) []*Player {
	result := make([]*Player, 0, len(players))
	for _, player := range players {
		result = append(result, player)
	}
	sort.Slice(result, func(i, j int) bool {
		return playerLess(*result[i], *result[j])
	})
	return result
}

func sortedRoleIDs(roles map[string]*Role) []string {
	result := make([]string, 0, len(roles))
	for roleID := range roles {
		result = append(result, roleID)
	}
	sort.Strings(result)
	return result
}

func sortAssignments(assignments []Assignment) {
	sort.SliceStable(assignments, func(i, j int) bool {
		return playerLess(
			Player{ID: assignments[i].PlayerID, JoinFrame: assignments[i].JoinFrame},
			Player{ID: assignments[j].PlayerID, JoinFrame: assignments[j].JoinFrame},
		)
	})
}

func playerLess(left, right Player) bool {
	if left.JoinFrame != right.JoinFrame {
		return left.JoinFrame < right.JoinFrame
	}
	return left.ID < right.ID
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
