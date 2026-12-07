package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

const (
	swapSnapshotMagic   = "gsb/batch65-go-safety-sys-08/swap-area-admission"
	swapSnapshotVersion = 1
)

// Swap area states.
const (
	SwapStateEnabled   = "enabled"
	SwapStateMigrating = "migrating"
	SwapStateDisabled  = "disabled"
)

// Errors returned by the swap area admission registry.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrAreaExists          = errors.New("swap area already registered")
	ErrBackingExists       = errors.New("backing already registered")
	ErrAreaNotFound        = errors.New("swap area not found")
	ErrPriorityConflict    = errors.New("priority already occupied")
	ErrUnencryptedDenied   = errors.New("unencrypted swap denied")
	ErrBudgetExceeded      = errors.New("swap page budget exceeded")
	ErrInvalidState        = errors.New("invalid swap area state")
	ErrStaleGeneration     = errors.New("stale swap area generation")
	ErrMigrationIncomplete = errors.New("swap migration incomplete")
	ErrBadSnapshot         = errors.New("malformed swap registry snapshot")
)

// SwapConfig carries the global policy and the page budgets.
type SwapConfig struct {
	AllowUnencrypted bool
	MaxAreas         int
	MaxTotalPages    int
	MaxAreaPages     int
}

// SwapArea is one registered backing area.
type SwapArea struct {
	AreaID       string
	BackingID    string
	Priority     int
	Encrypted    bool
	Pages        int
	PendingPages int
	State        string
	Generation   int
}

// DisablePlan reports how many pages still have to move before a disable can
// complete.
type DisablePlan struct {
	AreaID       string
	PendingPages int
	Generation   int
}

// SwapStats aggregates the whole registry.
type SwapStats struct {
	Areas        int
	Enabled      int
	Migrating    int
	Disabled     int
	EnabledPages int
}

// SwapAreaAdmission owns the swap area registrations, priority assignments and
// page migration progress.
type SwapAreaAdmission struct {
	cfg SwapConfig
	mu  sync.Mutex

	allowUnencrypted bool
	areas            map[string]*SwapArea
	backing          map[string]string
	priorities       map[int]string
	generations      map[string]int
}

// NewSwapAreaAdmission builds an empty registry with the given policy and
// budgets.
func NewSwapAreaAdmission(cfg SwapConfig) *SwapAreaAdmission {
	return &SwapAreaAdmission{
		cfg:              cfg,
		allowUnencrypted: cfg.AllowUnencrypted,
		areas:            make(map[string]*SwapArea),
		backing:          make(map[string]string),
		priorities:       make(map[int]string),
		generations:      make(map[string]int),
	}
}

// Config returns the initial policy and budgets.
func (r *SwapAreaAdmission) Config() SwapConfig {
	return r.cfg
}

// SetPolicy updates the global admission policy for future enable and
// migration decisions.
func (r *SwapAreaAdmission) SetPolicy(allowUnencrypted bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.allowUnencrypted = allowUnencrypted
	return nil
}

// Enable registers and enables one swap area.
func (r *SwapAreaAdmission) Enable(areaID, backingID string, priority, pages int, encrypted bool) (SwapArea, error) {
	if areaID == "" || backingID == "" || priority <= 0 || pages <= 0 {
		return SwapArea{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.areas[areaID]; exists {
		return SwapArea{}, ErrAreaExists
	}
	if _, exists := r.backing[backingID]; exists {
		return SwapArea{}, ErrBackingExists
	}
	if !encrypted && !r.allowUnencrypted {
		return SwapArea{}, ErrUnencryptedDenied
	}
	if _, exists := r.priorities[priority]; exists {
		return SwapArea{}, ErrPriorityConflict
	}
	if r.cfg.MaxAreaPages < 0 || pages > r.cfg.MaxAreaPages {
		return SwapArea{}, ErrBudgetExceeded
	}
	if r.cfg.MaxAreas < 0 || len(r.areas) >= r.cfg.MaxAreas {
		return SwapArea{}, ErrBudgetExceeded
	}
	enabledPages := r.enabledPages()
	if r.cfg.MaxTotalPages < 0 || enabledPages > r.cfg.MaxTotalPages ||
		pages > r.cfg.MaxTotalPages-enabledPages {
		return SwapArea{}, ErrBudgetExceeded
	}

	nextGeneration := r.generations[areaID] + 1
	area := &SwapArea{
		AreaID:       areaID,
		BackingID:    backingID,
		Priority:     priority,
		Encrypted:    encrypted,
		Pages:        pages,
		PendingPages: 0,
		State:        SwapStateEnabled,
		Generation:   nextGeneration,
	}

	r.generations[areaID] = nextGeneration
	r.areas[areaID] = area
	r.backing[backingID] = areaID
	r.priorities[priority] = areaID

	return *area, nil
}

// BeginDisable moves an enabled area into migration and returns the pending
// page count.
func (r *SwapAreaAdmission) BeginDisable(areaID string, generation int) (DisablePlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	area, ok := r.areas[areaID]
	if !ok {
		return DisablePlan{}, ErrAreaNotFound
	}
	if area.Generation != generation {
		return DisablePlan{}, ErrStaleGeneration
	}
	if area.State != SwapStateEnabled {
		return DisablePlan{}, ErrInvalidState
	}

	area.State = SwapStateMigrating
	area.PendingPages = area.Pages
	return DisablePlan{
		AreaID:       area.AreaID,
		PendingPages: area.PendingPages,
		Generation:   area.Generation,
	}, nil
}

// MigratePages moves pages from a migrating area to another enabled area or to
// memory when targetAreaID is empty. It returns the remaining pending pages.
func (r *SwapAreaAdmission) MigratePages(areaID string, generation int, targetAreaID string, pages int) (int, error) {
	if pages <= 0 {
		return 0, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	area, ok := r.areas[areaID]
	if !ok {
		return 0, ErrAreaNotFound
	}
	if area.Generation != generation {
		return 0, ErrStaleGeneration
	}
	if area.State != SwapStateMigrating {
		return 0, ErrInvalidState
	}
	if pages > area.PendingPages {
		return 0, ErrInvalidRequest
	}

	if targetAreaID == "" {
		area.PendingPages -= pages
		return area.PendingPages, nil
	}
	if targetAreaID == areaID {
		return 0, ErrInvalidState
	}

	target, ok := r.areas[targetAreaID]
	if !ok {
		return 0, ErrAreaNotFound
	}
	if target.State != SwapStateEnabled {
		return 0, ErrInvalidState
	}
	if !target.Encrypted && !r.allowUnencrypted {
		return 0, ErrUnencryptedDenied
	}
	if r.cfg.MaxAreaPages < 0 || target.Pages > r.cfg.MaxAreaPages ||
		pages > r.cfg.MaxAreaPages-target.Pages {
		return 0, ErrBudgetExceeded
	}

	target.Pages += pages
	area.PendingPages -= pages
	return area.PendingPages, nil
}

// FinishDisable completes a disable once no page is pending.
func (r *SwapAreaAdmission) FinishDisable(areaID string, generation int) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	area, ok := r.areas[areaID]
	if !ok {
		return ErrAreaNotFound
	}
	if area.Generation != generation {
		return ErrStaleGeneration
	}
	if area.State != SwapStateMigrating {
		return ErrInvalidState
	}
	if area.PendingPages != 0 {
		return ErrMigrationIncomplete
	}

	area.State = SwapStateDisabled
	area.Pages = 0
	area.PendingPages = 0
	if holder, exists := r.priorities[area.Priority]; exists && holder == areaID {
		delete(r.priorities, area.Priority)
	}
	return nil
}

// Reclaim releases a disabled area record and its backing identifier.
func (r *SwapAreaAdmission) Reclaim(areaID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	area, ok := r.areas[areaID]
	if !ok {
		return ErrAreaNotFound
	}
	if area.State != SwapStateDisabled {
		return ErrInvalidState
	}

	delete(r.areas, areaID)
	if holder, exists := r.backing[area.BackingID]; exists && holder == areaID {
		delete(r.backing, area.BackingID)
	}
	if holder, exists := r.priorities[area.Priority]; exists && holder == areaID {
		delete(r.priorities, area.Priority)
	}
	return nil
}

// State reports one area.
func (r *SwapAreaAdmission) State(areaID string) (SwapArea, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	area, ok := r.areas[areaID]
	if !ok {
		return SwapArea{}, false
	}
	return *area, true
}

// LookupBacking reports the registered area for one backing identifier.
func (r *SwapAreaAdmission) LookupBacking(backingID string) (SwapArea, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	areaID, ok := r.backing[backingID]
	if !ok {
		return SwapArea{}, false
	}
	area, ok := r.areas[areaID]
	if !ok {
		return SwapArea{}, false
	}
	return *area, true
}

// LookupPriority reports the enabled area holding one priority.
func (r *SwapAreaAdmission) LookupPriority(priority int) (SwapArea, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	areaID, ok := r.priorities[priority]
	if !ok {
		return SwapArea{}, false
	}
	area, ok := r.areas[areaID]
	if !ok {
		return SwapArea{}, false
	}
	return *area, true
}

// Stats aggregates the registry.
func (r *SwapAreaAdmission) Stats() SwapStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	var stats SwapStats
	for _, area := range r.areas {
		stats.Areas++
		switch area.State {
		case SwapStateEnabled:
			stats.Enabled++
			stats.EnabledPages += area.Pages
		case SwapStateMigrating:
			stats.Migrating++
		case SwapStateDisabled:
			stats.Disabled++
		}
	}
	return stats
}

// Snapshot exports registrations, migration progress, policy and generations.
func (r *SwapAreaAdmission) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	areas := make([]SwapArea, 0, len(r.areas))
	for _, area := range r.areas {
		areas = append(areas, *area)
	}
	sort.Slice(areas, func(i, j int) bool {
		return areas[i].AreaID < areas[j].AreaID
	})

	priorities := make([]swapSnapshotPriority, 0, len(r.priorities))
	for priority, areaID := range r.priorities {
		priorities = append(priorities, swapSnapshotPriority{
			Priority: priority,
			AreaID:   areaID,
		})
	}
	sort.Slice(priorities, func(i, j int) bool {
		return priorities[i].Priority < priorities[j].Priority
	})

	generations := make(map[string]int, len(r.generations))
	for areaID, generation := range r.generations {
		generations[areaID] = generation
	}

	payload := swapSnapshotPayload{
		AllowUnencrypted: r.allowUnencrypted,
		Areas:            areas,
		Priorities:       priorities,
		Generations:      generations,
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payloadJSON)
	return json.Marshal(swapSnapshotEnvelope{
		Magic:    swapSnapshotMagic,
		Version:  swapSnapshotVersion,
		Checksum: hex.EncodeToString(sum[:]),
		Payload:  payloadJSON,
	})
}

// Restore replaces the whole registry state from a snapshot.
func (r *SwapAreaAdmission) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope swapSnapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != swapSnapshotMagic || envelope.Version != swapSnapshotVersion {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Payload)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return ErrBadSnapshot
	}

	var payload swapSnapshotPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return ErrBadSnapshot
	}

	areas, backing, priorities, generations, err := r.validateSnapshot(payload)
	if err != nil {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.allowUnencrypted = payload.AllowUnencrypted
	r.areas = areas
	r.backing = backing
	r.priorities = priorities
	r.generations = generations
	return nil
}

type swapSnapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	Payload  json.RawMessage `json:"payload"`
}

type swapSnapshotPayload struct {
	AllowUnencrypted bool                   `json:"allow_unencrypted"`
	Areas            []SwapArea             `json:"areas"`
	Priorities       []swapSnapshotPriority `json:"priorities"`
	Generations      map[string]int         `json:"generations"`
}

type swapSnapshotPriority struct {
	Priority int    `json:"priority"`
	AreaID   string `json:"area_id"`
}

func (r *SwapAreaAdmission) validateSnapshot(payload swapSnapshotPayload) (map[string]*SwapArea, map[string]string, map[int]string, map[string]int, error) {
	areas := make(map[string]*SwapArea, len(payload.Areas))
	backing := make(map[string]string, len(payload.Areas))
	priorities := make(map[int]string, len(payload.Priorities))
	generations := make(map[string]int, len(payload.Generations))
	enabledPages := 0

	for _, area := range payload.Areas {
		if area.AreaID == "" || area.BackingID == "" || area.Priority <= 0 || area.Generation <= 0 {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := areas[area.AreaID]; exists {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := backing[area.BackingID]; exists {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if area.Pages < 0 || area.PendingPages < 0 {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if r.cfg.MaxAreaPages < 0 || area.Pages > r.cfg.MaxAreaPages {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		switch area.State {
		case SwapStateEnabled:
			if area.Pages <= 0 || area.PendingPages != 0 {
				return nil, nil, nil, nil, ErrBadSnapshot
			}
			enabledPages += area.Pages
		case SwapStateMigrating:
			if area.Pages <= 0 || area.PendingPages > area.Pages {
				return nil, nil, nil, nil, ErrBadSnapshot
			}
		case SwapStateDisabled:
			if area.Pages != 0 || area.PendingPages != 0 {
				return nil, nil, nil, nil, ErrBadSnapshot
			}
		default:
			return nil, nil, nil, nil, ErrBadSnapshot
		}

		copy := area
		areas[area.AreaID] = &copy
		backing[area.BackingID] = area.AreaID
	}
	if len(areas) > r.cfg.MaxAreas {
		return nil, nil, nil, nil, ErrBadSnapshot
	}
	if r.cfg.MaxTotalPages < 0 || enabledPages > r.cfg.MaxTotalPages {
		return nil, nil, nil, nil, ErrBadSnapshot
	}

	for areaID, generation := range payload.Generations {
		if areaID == "" || generation <= 0 {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if area, exists := areas[areaID]; exists && area.Generation != generation {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		generations[areaID] = generation
	}
	for areaID, area := range areas {
		if generation, exists := generations[areaID]; !exists || generation != area.Generation {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
	}

	for _, entry := range payload.Priorities {
		if entry.Priority <= 0 || entry.AreaID == "" {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := priorities[entry.Priority]; exists {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		area, exists := areas[entry.AreaID]
		if !exists || area.Priority != entry.Priority {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if area.State != SwapStateEnabled && area.State != SwapStateMigrating {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		priorities[entry.Priority] = entry.AreaID
	}
	for _, area := range areas {
		if area.State == SwapStateEnabled || area.State == SwapStateMigrating {
			if holder, exists := priorities[area.Priority]; !exists || holder != area.AreaID {
				return nil, nil, nil, nil, ErrBadSnapshot
			}
		}
	}

	return areas, backing, priorities, generations, nil
}

func (r *SwapAreaAdmission) enabledPages() int {
	total := 0
	for _, area := range r.areas {
		if area.State == SwapStateEnabled {
			total += area.Pages
		}
	}
	return total
}
