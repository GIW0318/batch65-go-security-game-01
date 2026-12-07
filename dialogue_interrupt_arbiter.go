package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Interrupt priority levels. Only these two levels are accepted.
const (
	PrioritySuspend = 1
	PriorityEnd     = 2
)

// Dialogue session states reported through Status and StepResult.
const (
	StateRunning   = "running"
	StateSuspended = "suspended"
	StateEnded     = "ended"
	StateAbandoned = "abandoned"
)

// Arbitration outcome kinds recorded on StepResult.Events.
const (
	EventSuspended = "suspended"
	EventEnded     = "ended"
	EventDiscarded = "discarded"
	EventAbandoned = "abandoned"
)

const snapshotMagic = "dialogue-interrupt-arbiter-v1"
const snapshotVersion = 1

// Errors reported while beginning, advancing, interrupting and resuming a
// dialogue session.
var (
	ErrInvalidLine        = errors.New("invalid dialogue line")
	ErrNoSession          = errors.New("no dialogue session")
	ErrSessionActive      = errors.New("dialogue session already active")
	ErrInvalidInterrupt   = errors.New("invalid interrupt")
	ErrDuplicateInterrupt = errors.New("duplicate interrupt id")
	ErrNotSuspended       = errors.New("dialogue is not suspended")
	ErrSuspendExpired     = errors.New("suspension expired")
	ErrFrameBackwards     = errors.New("frame moved backwards")
	ErrBadSnapshot        = errors.New("malformed dialogue snapshot")
)

// DialogueConfig carries the bounds applied to one session. Non-positive
// values mean the corresponding bound is not enforced.
type DialogueConfig struct {
	MaxSuspensions   int
	SuspendRetention int
}

// Line is one dialogue line.
type Line struct {
	Text          string
	Interruptible bool
}

// Event records one arbitration outcome.
type Event struct {
	Kind        string
	Frame       int
	LineIndex   int
	Cursor      int
	InterruptID string
}

// StepResult reports the session position and arbitration events after one
// frame.
type StepResult struct {
	Frame     int
	LineIndex int
	Cursor    int
	State     string
	Events    []Event
}

// DialogueStatus reports the session position and suspension bookkeeping.
type DialogueStatus struct {
	State        string
	LineIndex    int
	Cursor       int
	Suspensions  int
	SavedLine    int
	SavedCursor  int
	SuspendUntil int
}

// DialogueStats reports the arbiter counters.
type DialogueStats struct {
	Begun     int
	Steps     int
	Ended     int
	Suspended int
	Resumed   int
	Abandoned int
	Discarded int
}

// interruptRequest is one validated interrupt waiting for the next step.
type interruptRequest struct {
	ID       string `json:"id"`
	Priority int    `json:"priority"`
	Seq      int    `json:"seq"`
}

// dialogueSession owns one dialogue run: the lines, the live read position,
// the suspension save record, the seen interrupt ids and the pending batch.
type dialogueSession struct {
	lines       []Line
	state       string
	lineIndex   int
	cursor      int
	suspensions int

	hasSave      bool
	savedLine    int
	savedCursor  int
	suspendUntil int

	seen    map[string]struct{}
	pending []interruptRequest
	nextSeq int
}

func (s *dialogueSession) terminal() bool {
	return s.state == StateEnded || s.state == StateAbandoned
}

// DialogueInterruptArbiter owns the dialogue session, the in line cursor and
// the pending interrupt registration.
type DialogueInterruptArbiter struct {
	cfg   DialogueConfig
	mu    sync.Mutex
	frame int
	sess  *dialogueSession
	stats DialogueStats
}

// NewDialogueInterruptArbiter builds an empty arbiter with the given bounds.
func NewDialogueInterruptArbiter(cfg DialogueConfig) *DialogueInterruptArbiter {
	return &DialogueInterruptArbiter{cfg: cfg}
}

// Config returns the bounds the arbiter was built with.
func (a *DialogueInterruptArbiter) Config() DialogueConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// Frame reports the current arbiter frame.
func (a *DialogueInterruptArbiter) Frame() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.frame
}

// SetFrame moves the arbiter clock forward. A frame smaller than the current
// one is rejected with ErrFrameBackwards and leaves the clock unchanged.
func (a *DialogueInterruptArbiter) SetFrame(frame int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if frame < a.frame {
		return ErrFrameBackwards
	}
	a.frame = frame
	return nil
}

// Begin starts a dialogue session over the given lines. A running or
// suspended session is still in progress and blocks a new begin; a terminal
// session may be replaced by a fresh run.
func (a *DialogueInterruptArbiter) Begin(lines []Line) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(lines) == 0 {
		return ErrInvalidLine
	}
	for _, line := range lines {
		if line.Text == "" {
			return ErrInvalidLine
		}
	}
	if a.sess != nil && !a.sess.terminal() {
		return ErrSessionActive
	}

	copied := make([]Line, len(lines))
	copy(copied, lines)
	a.sess = &dialogueSession{
		lines: copied,
		state: StateRunning,
		seen:  make(map[string]struct{}),
	}
	a.stats.Begun++
	return nil
}

// Post registers one interrupt for the current frame batch. Validation and
// the duplicate check happen before any state change, so a rejected post
// never affects the session.
func (a *DialogueInterruptArbiter) Post(id string, priority int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if id == "" {
		return ErrInvalidInterrupt
	}
	if priority != PrioritySuspend && priority != PriorityEnd {
		return ErrInvalidInterrupt
	}
	if a.sess == nil {
		return ErrNoSession
	}
	s := a.sess
	if _, duplicated := s.seen[id]; duplicated {
		return ErrDuplicateInterrupt
	}

	s.seen[id] = struct{}{}
	s.pending = append(s.pending, interruptRequest{
		ID:       id,
		Priority: priority,
		Seq:      s.nextSeq,
	})
	s.nextSeq++
	return nil
}

// Step advances the cursor by one unit and then arbitrates the interrupts
// posted since the previous step. Interrupts are ordered by descending
// priority and, within one priority, by submission order.
func (a *DialogueInterruptArbiter) Step() (StepResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.sess == nil {
		return StepResult{}, ErrNoSession
	}
	s := a.sess

	if s.terminal() {
		return a.resultLocked(s, nil), nil
	}
	if s.state == StateSuspended {
		// The read position is frozen at the saved point until Resume.
		return a.resultLocked(s, nil), nil
	}

	a.stats.Steps++
	a.advanceCursorLocked(s)

	result := a.resultLocked(s, make([]Event, 0))

	batch := s.pending
	s.pending = nil
	sort.SliceStable(batch, func(i, j int) bool {
		if batch[i].Priority != batch[j].Priority {
			return batch[i].Priority > batch[j].Priority
		}
		return batch[i].Seq < batch[j].Seq
	})

	for _, req := range batch {
		// Once the frame has moved the session out of running, later events
		// in the same total order are consumed but cannot reopen it.
		if s.state != StateRunning {
			continue
		}
		result.Events = append(result.Events, a.arbitrateLocked(s, req))
	}

	result.State = s.state
	result.LineIndex = s.lineIndex
	result.Cursor = s.cursor
	return result, nil
}

// advanceCursorLocked moves the in-line cursor by one unit. When the current
// line is fully read the position switches to the next line with the cursor
// reset to zero inside the same step; finishing the last line ends the
// dialogue normally.
func (a *DialogueInterruptArbiter) advanceCursorLocked(s *dialogueSession) {
	s.cursor++
	line := s.lines[s.lineIndex]
	if s.cursor >= len(line.Text) {
		s.cursor = 0
		s.lineIndex++
		if s.lineIndex >= len(s.lines) {
			s.state = StateEnded
			a.stats.Ended++
		}
	}
}

// arbitrateLocked applies one already-ordered interrupt to the running
// session. The suspend record (line and cursor together), the suspension
// counter and the session state are written in this single critical section
// so the save is all-or-nothing and the event is consumed atomically.
func (a *DialogueInterruptArbiter) arbitrateLocked(s *dialogueSession, req interruptRequest) Event {
	event := Event{
		Kind:        EventDiscarded,
		Frame:       a.frame,
		LineIndex:   s.lineIndex,
		Cursor:      s.cursor,
		InterruptID: req.ID,
	}

	switch req.Priority {
	case PriorityEnd:
		s.state = StateEnded
		a.stats.Ended++
		event.Kind = EventEnded
		return event

	case PrioritySuspend:
		line := s.lines[s.lineIndex]
		if !line.Interruptible {
			// Non-interruptible lines drop suspend requests outright: no save,
			// no pending residue, and the drop is counted.
			a.stats.Discarded++
			event.Kind = EventDiscarded
			return event
		}
		if a.cfg.MaxSuspensions > 0 && s.suspensions >= a.cfg.MaxSuspensions {
			// Budget exhausted: fail closed into the distinct abandoned terminal.
			s.state = StateAbandoned
			s.hasSave = false
			s.savedLine = 0
			s.savedCursor = 0
			s.suspendUntil = 0
			a.stats.Abandoned++
			event.Kind = EventAbandoned
			return event
		}

		// Save line and cursor as one paired record. The cursor is the
		// post-advance position reached by this step, so resume continues
		// without replaying already read units.
		s.savedLine = s.lineIndex
		s.savedCursor = s.cursor
		s.suspendUntil = a.frame + a.cfg.SuspendRetention
		s.hasSave = true
		s.suspensions++
		s.state = StateSuspended
		a.stats.Suspended++

		event.Kind = EventSuspended
		event.LineIndex = s.savedLine
		event.Cursor = s.savedCursor
		return event
	}

	// Validation guarantees the priority is one of the two levels; keep the
	// fail-closed default as a discard for any unexpected value.
	a.stats.Discarded++
	return event
}

// Resume leaves the suspended state and continues from the paired save
// position. It never advances the cursor itself. A suspension whose retention
// frame window has passed is treated as an abandonment.
func (a *DialogueInterruptArbiter) Resume() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.sess == nil {
		return ErrNoSession
	}
	s := a.sess
	if s.state != StateSuspended {
		return ErrNotSuspended
	}

	if a.cfg.SuspendRetention > 0 && a.frame > s.suspendUntil {
		s.state = StateAbandoned
		s.hasSave = false
		s.savedLine = 0
		s.savedCursor = 0
		s.suspendUntil = 0
		a.stats.Abandoned++
		return ErrSuspendExpired
	}

	s.lineIndex = s.savedLine
	s.cursor = s.savedCursor
	s.state = StateRunning

	s.hasSave = false
	s.savedLine = 0
	s.savedCursor = 0
	s.suspendUntil = 0
	a.stats.Resumed++
	return nil
}

// Status reports the current session.
func (a *DialogueInterruptArbiter) Status() DialogueStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sess == nil {
		return DialogueStatus{}
	}
	s := a.sess
	status := DialogueStatus{
		State:       s.state,
		LineIndex:   s.lineIndex,
		Cursor:      s.cursor,
		Suspensions: s.suspensions,
	}
	if s.hasSave {
		status.SavedLine = s.savedLine
		status.SavedCursor = s.savedCursor
		status.SuspendUntil = s.suspendUntil
	}
	return status
}

// Stats reports the arbiter counters.
func (a *DialogueInterruptArbiter) Stats() DialogueStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stats
}

func (a *DialogueInterruptArbiter) resultLocked(s *dialogueSession, events []Event) StepResult {
	if events == nil {
		events = []Event{}
	}
	return StepResult{
		Frame:     a.frame,
		LineIndex: s.lineIndex,
		Cursor:    s.cursor,
		State:     s.state,
		Events:    events,
	}
}

// snapshotPayload is the on-disk JSON form of the whole arbiter.
type snapshotPayload struct {
	Magic   string           `json:"magic"`
	Version int              `json:"version"`
	Frame   int              `json:"frame"`
	Cfg     DialogueConfig   `json:"cfg"`
	Stats   DialogueStats    `json:"stats"`
	Session *sessionSnapshot `json:"session"`
}

type sessionSnapshot struct {
	State        string             `json:"state"`
	Lines        []Line             `json:"lines"`
	LineIndex    int                `json:"line_index"`
	Cursor       int                `json:"cursor"`
	Suspensions  int                `json:"suspensions"`
	HasSave      bool               `json:"has_save"`
	SavedLine    int                `json:"saved_line"`
	SavedCursor  int                `json:"saved_cursor"`
	SuspendUntil int                `json:"suspend_until"`
	Seen         []string           `json:"seen"`
	Pending      []interruptRequest `json:"pending"`
	NextSeq      int                `json:"next_seq"`
}

// Snapshot exports the clock, session position, suspension state, counters and
// every seen interrupt id.
func (a *DialogueInterruptArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	payload := snapshotPayload{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Frame:   a.frame,
		Cfg:     a.cfg,
		Stats:   a.stats,
	}
	if a.sess != nil {
		s := a.sess
		snap := &sessionSnapshot{
			State:        s.state,
			Lines:        append([]Line(nil), s.lines...),
			LineIndex:    s.lineIndex,
			Cursor:       s.cursor,
			Suspensions:  s.suspensions,
			HasSave:      s.hasSave,
			SavedLine:    s.savedLine,
			SavedCursor:  s.savedCursor,
			SuspendUntil: s.suspendUntil,
			Seen:         make([]string, 0, len(s.seen)),
			Pending:      append([]interruptRequest(nil), s.pending...),
			NextSeq:      s.nextSeq,
		}
		for id := range s.seen {
			snap.Seen = append(snap.Seen, id)
		}
		sort.Strings(snap.Seen)
		payload.Session = snap
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole arbiter state from a snapshot. The payload is
// decoded and validated before any live state is touched, so a malformed
// snapshot leaves the current session unchanged. A snapshot of a terminal
// session is restored as terminal and can never be resumed into running.
func (a *DialogueInterruptArbiter) Restore(data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if payload.Frame < 0 {
		return ErrBadSnapshot
	}
	if payload.Stats.Begun < 0 || payload.Stats.Steps < 0 || payload.Stats.Ended < 0 ||
		payload.Stats.Suspended < 0 || payload.Stats.Resumed < 0 ||
		payload.Stats.Abandoned < 0 || payload.Stats.Discarded < 0 {
		return ErrBadSnapshot
	}

	var restored *dialogueSession
	if payload.Session != nil {
		snap := payload.Session
		session, err := decodeSessionSnapshot(snap, payload.Cfg)
		if err != nil {
			return ErrBadSnapshot
		}
		restored = session
	}

	// Commit only after the full payload has validated.
	a.frame = payload.Frame
	a.cfg = payload.Cfg
	a.stats = payload.Stats
	a.sess = restored
	return nil
}

func decodeSessionSnapshot(snap *sessionSnapshot, cfg DialogueConfig) (*dialogueSession, error) {
	switch snap.State {
	case StateRunning, StateSuspended, StateEnded, StateAbandoned:
	default:
		return nil, errors.New("bad state")
	}
	if len(snap.Lines) == 0 {
		return nil, errors.New("no lines")
	}
	for _, line := range snap.Lines {
		if line.Text == "" {
			return nil, errors.New("empty line")
		}
	}
	if snap.LineIndex < 0 || snap.LineIndex > len(snap.Lines) {
		return nil, errors.New("line index out of range")
	}
	if snap.Cursor < 0 {
		return nil, errors.New("negative cursor")
	}
	if snap.Suspensions < 0 {
		return nil, errors.New("negative suspensions")
	}
	if cfg.MaxSuspensions > 0 && snap.Suspensions > cfg.MaxSuspensions {
		return nil, errors.New("suspensions over budget")
	}
	if snap.NextSeq < 0 {
		return nil, errors.New("bad seq")
	}

	seen := make(map[string]struct{}, len(snap.Seen))
	for _, id := range snap.Seen {
		if id == "" {
			return nil, errors.New("empty seen id")
		}
		if _, exists := seen[id]; exists {
			return nil, errors.New("duplicate seen id")
		}
		seen[id] = struct{}{}
	}

	pending := make([]interruptRequest, 0, len(snap.Pending))
	usedSeq := make(map[int]struct{}, len(snap.Pending))
	for _, req := range snap.Pending {
		if req.ID == "" {
			return nil, errors.New("empty pending id")
		}
		if req.Priority != PrioritySuspend && req.Priority != PriorityEnd {
			return nil, errors.New("bad pending priority")
		}
		if _, ok := seen[req.ID]; !ok {
			return nil, errors.New("pending id not seen")
		}
		if req.Seq < 0 || req.Seq >= snap.NextSeq {
			return nil, errors.New("bad pending seq")
		}
		if _, dup := usedSeq[req.Seq]; dup {
			return nil, errors.New("duplicate pending seq")
		}
		usedSeq[req.Seq] = struct{}{}
		pending = append(pending, req)
	}

	if snap.State == StateSuspended {
		if !snap.HasSave {
			return nil, errors.New("suspended without save")
		}
		if snap.SavedLine < 0 || snap.SavedLine >= len(snap.Lines) {
			return nil, errors.New("saved line out of range")
		}
		if snap.SavedCursor < 0 || snap.SavedCursor > len(snap.Lines[snap.SavedLine].Text) {
			return nil, errors.New("saved cursor out of range")
		}
		if snap.SuspendUntil < 0 {
			return nil, errors.New("bad suspend until")
		}
		if snap.Suspensions < 1 {
			return nil, errors.New("suspended without suspension count")
		}
	} else if snap.HasSave {
		return nil, errors.New("non-suspended with save")
	}

	// For live states the live position must sit on an existing line.
	if snap.State == StateRunning || snap.State == StateSuspended {
		if snap.LineIndex >= len(snap.Lines) {
			return nil, errors.New("live position past last line")
		}
		if snap.Cursor > len(snap.Lines[snap.LineIndex].Text) {
			return nil, errors.New("cursor past line")
		}
	}

	return &dialogueSession{
		lines:        append([]Line(nil), snap.Lines...),
		state:        snap.State,
		lineIndex:    snap.LineIndex,
		cursor:       snap.Cursor,
		suspensions:  snap.Suspensions,
		hasSave:      snap.HasSave,
		savedLine:    snap.SavedLine,
		savedCursor:  snap.SavedCursor,
		suspendUntil: snap.SuspendUntil,
		seen:         seen,
		pending:      pending,
		nextSeq:      snap.NextSeq,
	}, nil
}
