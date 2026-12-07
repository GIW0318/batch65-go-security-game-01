package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	return r.cfg
}

// RegisterRole adds one role and its slot count.
func (r *RolePreferenceBroker) RegisterRole(roleID string, slots int) error {
	return errNotImplemented
}

// Role returns one registered role together with its current usage.
func (r *RolePreferenceBroker) Role(roleID string) (Role, bool) {
	return Role{}, false
}

// RegisterPlayer adds one player with the frame it joined.
func (r *RolePreferenceBroker) RegisterPlayer(p Player) error {
	return errNotImplemented
}

// Declare replaces the ordered role preferences of one player.
func (r *RolePreferenceBroker) Declare(playerID string, roles []string) error {
	return errNotImplemented
}

// Resolve adjudicates every declared preference by round and fills remaining
// slots from the overflow pool.
func (r *RolePreferenceBroker) Resolve() (Resolution, error) {
	return Resolution{}, errNotImplemented
}

// Assignments returns the adjudicated seat table.
func (r *RolePreferenceBroker) Assignments() []Assignment {
	return nil
}

// AssignmentOf returns the seat of one player.
func (r *RolePreferenceBroker) AssignmentOf(playerID string) (Assignment, bool) {
	return Assignment{}, false
}

// OverflowPool returns the players that missed every declared role.
func (r *RolePreferenceBroker) OverflowPool() []string {
	return nil
}

// RemainingSlots reports the free slots per role.
func (r *RolePreferenceBroker) RemainingSlots() map[string]int {
	return nil
}

// ChangeRole moves one seated player to another role with a free slot.
func (r *RolePreferenceBroker) ChangeRole(playerID, roleID string) error {
	return errNotImplemented
}

// Lock freezes the adjudicated seat table for the start of the match.
func (r *RolePreferenceBroker) Lock() error {
	return errNotImplemented
}

// Snapshot exports roles, players, declarations and the seat table.
func (r *RolePreferenceBroker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole broker state from a snapshot.
func (r *RolePreferenceBroker) Restore(data []byte) error {
	return errNotImplemented
}

// Stats reports role, player, adjudication and move counters.
func (r *RolePreferenceBroker) Stats() BrokerStats {
	return BrokerStats{}
}
