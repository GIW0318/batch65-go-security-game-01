package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"
	"time"
	_ "time/tzdata"
)

// Errors reported while configuring windows and authorizing requests.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrSubjectNotFound   = errors.New("subject window not found")
	ErrIntervalBudget    = errors.New("interval budget exhausted")
	ErrExceptionNotFound = errors.New("exception not found")
	ErrBadSnapshot       = errors.New("malformed window snapshot")
)

const (
	// ReasonInWindow means the request fell inside a configured interval.
	ReasonInWindow = "in_window"
	// ReasonException means an exception covered the request.
	ReasonException = "exception"
	// ReasonOutsideWindow means neither an interval nor an exception covered it.
	ReasonOutsideWindow = "outside_window"
)

const (
	minutesPerDay   = 24 * 60
	snapshotVersion = 1
)

// TimeWindowConfig carries the per-subject interval bound. A non-positive
// value means no bound.
type TimeWindowConfig struct {
	MaxIntervalsPerSubject int
}

// WeekInterval is a weekly recurring interval in the subject time zone. Minutes
// are measured from midnight. A start greater than the end crosses midnight;
// an end equal to the start is an empty interval.
type WeekInterval struct {
	Weekday     time.Weekday
	StartMinute int
	EndMinute   int
}

// ExceptionRecord is one time-boxed exception for a single subject.
type ExceptionRecord struct {
	ExceptionID string
	SubjectID   string
	GrantedAt   time.Time
	Until       time.Time
}

// WindowDecision is the outcome of one authorization decision.
type WindowDecision struct {
	Allowed      bool
	Reason       string
	SubjectID    string
	LocalWeekday time.Weekday
	LocalMinute  int
	ExceptionID  string
	Generation   int64
}

// SubjectWindow is one configured subject as reported by SubjectInfo.
type SubjectWindow struct {
	SubjectID string
	TimeZone  string
	Intervals []WeekInterval
	Exception *ExceptionRecord
}

// WindowStats reports configured subjects, intervals, exceptions and decisions.
type WindowStats struct {
	Subjects         int
	Intervals        int
	ActiveExceptions int
	Decisions        int
	Allowed          int
	Denied           int
}

type subjectEntry struct {
	timeZone  string
	location  *time.Location
	intervals []WeekInterval
	exception *ExceptionRecord
}

// AuthTimeWindow owns per-subject weekly login windows and exceptions.
type AuthTimeWindow struct {
	cfg           TimeWindowConfig
	now           time.Time
	nextException int64
	decisionSeq   int64
	subjects      map[string]*subjectEntry
	decisions     int
	allowed       int
	denied        int
	mu            sync.Mutex
}

type snapshotInterval struct {
	Weekday     int `json:"weekday"`
	StartMinute int `json:"start_minute"`
	EndMinute   int `json:"end_minute"`
}

type snapshotException struct {
	ExceptionID string    `json:"exception_id"`
	SubjectID   string    `json:"subject_id"`
	GrantedAt   time.Time `json:"granted_at"`
	Until       time.Time `json:"until"`
}

type snapshotSubject struct {
	TimeZone  string             `json:"time_zone"`
	Intervals []snapshotInterval `json:"intervals"`
	Exception *snapshotException `json:"exception,omitempty"`
}

type windowSnapshot struct {
	Version       int                        `json:"version"`
	Config        TimeWindowConfig           `json:"config"`
	Now           time.Time                  `json:"now"`
	NextException int64                      `json:"next_exception"`
	DecisionSeq   int64                      `json:"decision_seq"`
	Subjects      map[string]snapshotSubject `json:"subjects"`
	Decisions     int                        `json:"decisions"`
	Allowed       int                        `json:"allowed"`
	Denied        int                        `json:"denied"`
}

// NewAuthTimeWindow builds an empty window set with the given bounds.
func NewAuthTimeWindow(cfg TimeWindowConfig) *AuthTimeWindow {
	return &AuthTimeWindow{
		cfg:      cfg,
		subjects: make(map[string]*subjectEntry),
	}
}

// Config returns the bounds the window set was built with.
func (w *AuthTimeWindow) Config() TimeWindowConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cfg
}

// SetNow moves the service clock used by Allow and GrantException.
func (w *AuthTimeWindow) SetNow(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = now
}

// Now reports the service clock.
func (w *AuthTimeWindow) Now() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

// Configure replaces the time zone and weekly intervals of one subject.
func (w *AuthTimeWindow) Configure(subjectID, timeZone string, intervals []WeekInterval) error {
	if subjectID == "" {
		return ErrInvalidRequest
	}
	if err := validateIntervals(intervals); err != nil {
		return err
	}

	location, err := time.LoadLocation(timeZone)
	if err != nil {
		return ErrInvalidRequest
	}

	copied := copyIntervals(intervals)
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.cfg.MaxIntervalsPerSubject > 0 && len(copied) > w.cfg.MaxIntervalsPerSubject {
		return ErrIntervalBudget
	}
	if w.subjects == nil {
		w.subjects = make(map[string]*subjectEntry)
	}

	var exception *ExceptionRecord
	if current := w.subjects[subjectID]; current != nil {
		exception = current.exception
	}
	w.subjects[subjectID] = &subjectEntry{
		timeZone:  timeZone,
		location:  location,
		intervals: copied,
		exception: exception,
	}
	return nil
}

// Authorize decides one request at an explicit instant.
func (w *AuthTimeWindow) Authorize(subjectID string, at time.Time) (WindowDecision, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.authorizeLocked(subjectID, at)
}

// Allow decides one request at the current service clock.
func (w *AuthTimeWindow) Allow(subjectID string) (WindowDecision, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.authorizeLocked(subjectID, w.now)
}

// GrantException issues a time-boxed exception for one subject.
func (w *AuthTimeWindow) GrantException(subjectID string, until time.Time) (ExceptionRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	subject := w.subjects[subjectID]
	if subject == nil {
		return ExceptionRecord{}, ErrSubjectNotFound
	}
	if !until.After(w.now) {
		return ExceptionRecord{}, ErrInvalidRequest
	}

	w.nextException++
	record := ExceptionRecord{
		ExceptionID: "exc-" + strconv.FormatInt(w.nextException, 10),
		SubjectID:   subjectID,
		GrantedAt:   w.now,
		Until:       until,
	}
	subject.exception = &record
	return record, nil
}

// RevokeException removes one exception by identifier.
func (w *AuthTimeWindow) RevokeException(subjectID, exceptionID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	subject := w.subjects[subjectID]
	if subject == nil {
		return ErrSubjectNotFound
	}
	if subject.exception == nil || subject.exception.ExceptionID != exceptionID {
		return ErrExceptionNotFound
	}
	subject.exception = nil
	return nil
}

// SubjectInfo reports one configured subject.
func (w *AuthTimeWindow) SubjectInfo(subjectID string) (SubjectWindow, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	subject := w.subjects[subjectID]
	if subject == nil {
		return SubjectWindow{}, false
	}

	info := SubjectWindow{
		SubjectID: subjectID,
		TimeZone:  subject.timeZone,
		Intervals: copyIntervals(subject.intervals),
	}
	if subject.exception != nil {
		exception := *subject.exception
		info.Exception = &exception
	}
	return info, true
}

// Stats reports subjects, intervals, exceptions and decision counters.
func (w *AuthTimeWindow) Stats() WindowStats {
	w.mu.Lock()
	defer w.mu.Unlock()

	stats := WindowStats{
		Subjects:  len(w.subjects),
		Decisions: w.decisions,
		Allowed:   w.allowed,
		Denied:    w.denied,
	}
	for _, subject := range w.subjects {
		stats.Intervals += len(subject.intervals)
		if subject.exception != nil {
			stats.ActiveExceptions++
		}
	}
	return stats
}

// Snapshot exports subjects, windows, exceptions and counters.
func (w *AuthTimeWindow) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	snapshot := windowSnapshot{
		Version:       snapshotVersion,
		Config:        w.cfg,
		Now:           w.now,
		NextException: w.nextException,
		DecisionSeq:   w.decisionSeq,
		Subjects:      make(map[string]snapshotSubject, len(w.subjects)),
		Decisions:     w.decisions,
		Allowed:       w.allowed,
		Denied:        w.denied,
	}
	for subjectID, subject := range w.subjects {
		item := snapshotSubject{
			TimeZone:  subject.timeZone,
			Intervals: make([]snapshotInterval, len(subject.intervals)),
		}
		for i, interval := range subject.intervals {
			item.Intervals[i] = snapshotInterval{
				Weekday:     int(interval.Weekday),
				StartMinute: interval.StartMinute,
				EndMinute:   interval.EndMinute,
			}
		}
		if subject.exception != nil {
			item.Exception = &snapshotException{
				ExceptionID: subject.exception.ExceptionID,
				SubjectID:   subject.exception.SubjectID,
				GrantedAt:   subject.exception.GrantedAt,
				Until:       subject.exception.Until,
			}
		}
		snapshot.Subjects[subjectID] = item
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole window state from a snapshot.
func (w *AuthTimeWindow) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	state, subjects, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.cfg = state.Config
	w.now = state.Now
	w.nextException = state.NextException
	w.decisionSeq = state.DecisionSeq
	w.subjects = subjects
	w.decisions = state.Decisions
	w.allowed = state.Allowed
	w.denied = state.Denied
	return nil
}

func (w *AuthTimeWindow) authorizeLocked(subjectID string, at time.Time) (WindowDecision, error) {
	subject := w.subjects[subjectID]
	if subject == nil {
		return WindowDecision{}, ErrSubjectNotFound
	}

	local := at.In(subject.location)
	localWeekday := local.Weekday()
	localMinute := local.Hour()*60 + local.Minute()

	decision := WindowDecision{
		SubjectID:    subjectID,
		LocalWeekday: localWeekday,
		LocalMinute:  localMinute,
		Generation:   w.decisionSeq + 1,
	}

	switch {
	case intervalHit(subject.intervals, localWeekday, localMinute):
		decision.Allowed = true
		decision.Reason = ReasonInWindow
	case exceptionActive(subject.exception, at):
		decision.Allowed = true
		decision.Reason = ReasonException
		decision.ExceptionID = subject.exception.ExceptionID
	default:
		decision.Allowed = false
		decision.Reason = ReasonOutsideWindow
	}

	w.decisionSeq++
	w.decisions++
	if decision.Allowed {
		w.allowed++
	} else {
		w.denied++
	}
	return decision, nil
}

func validateIntervals(intervals []WeekInterval) error {
	for _, interval := range intervals {
		if interval.Weekday < time.Sunday || interval.Weekday > time.Saturday {
			return ErrInvalidRequest
		}
		if interval.StartMinute < 0 || interval.StartMinute >= minutesPerDay {
			return ErrInvalidRequest
		}
		if interval.EndMinute < 0 || interval.EndMinute > minutesPerDay {
			return ErrInvalidRequest
		}
	}
	return nil
}

func copyIntervals(intervals []WeekInterval) []WeekInterval {
	if intervals == nil {
		return nil
	}
	copied := make([]WeekInterval, len(intervals))
	copy(copied, intervals)
	return copied
}

func intervalHit(intervals []WeekInterval, localWeekday time.Weekday, localMinute int) bool {
	for _, interval := range intervals {
		if interval.StartMinute == interval.EndMinute {
			continue
		}
		if interval.StartMinute < interval.EndMinute {
			if localWeekday == interval.Weekday &&
				localMinute >= interval.StartMinute &&
				localMinute < interval.EndMinute {
				return true
			}
			continue
		}
		if localWeekday == interval.Weekday && localMinute >= interval.StartMinute {
			return true
		}
		nextWeekday := time.Weekday((int(interval.Weekday) + 1) % 7)
		if localWeekday == nextWeekday && localMinute < interval.EndMinute {
			return true
		}
	}
	return false
}

func exceptionActive(exception *ExceptionRecord, at time.Time) bool {
	return exception != nil && !at.Before(exception.GrantedAt) && at.Before(exception.Until)
}

func decodeSnapshot(data []byte) (windowSnapshot, map[string]*subjectEntry, error) {
	if err := validateSnapshotFields(data); err != nil {
		return windowSnapshot{}, nil, err
	}

	var state windowSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return windowSnapshot{}, nil, err
	}
	if err := ensureJSONEnd(decoder); err != nil {
		return windowSnapshot{}, nil, err
	}
	if state.Version != snapshotVersion {
		return windowSnapshot{}, nil, ErrBadSnapshot
	}
	if state.NextException < 0 || state.DecisionSeq < 0 ||
		state.Decisions < 0 || state.Allowed < 0 || state.Denied < 0 {
		return windowSnapshot{}, nil, ErrBadSnapshot
	}
	if state.Decisions != state.Allowed+state.Denied {
		return windowSnapshot{}, nil, ErrBadSnapshot
	}

	subjects := make(map[string]*subjectEntry, len(state.Subjects))
	exceptionIDs := make(map[string]struct{})
	for subjectID, item := range state.Subjects {
		if subjectID == "" {
			return windowSnapshot{}, nil, ErrBadSnapshot
		}
		location, err := time.LoadLocation(item.TimeZone)
		if err != nil {
			return windowSnapshot{}, nil, ErrBadSnapshot
		}

		intervals := make([]WeekInterval, len(item.Intervals))
		for i, interval := range item.Intervals {
			converted := WeekInterval{
				Weekday:     time.Weekday(interval.Weekday),
				StartMinute: interval.StartMinute,
				EndMinute:   interval.EndMinute,
			}
			if validateIntervals([]WeekInterval{converted}) != nil {
				return windowSnapshot{}, nil, ErrBadSnapshot
			}
			intervals[i] = converted
		}
		if state.Config.MaxIntervalsPerSubject > 0 &&
			len(intervals) > state.Config.MaxIntervalsPerSubject {
			return windowSnapshot{}, nil, ErrBadSnapshot
		}

		subject := &subjectEntry{
			timeZone:  item.TimeZone,
			location:  location,
			intervals: intervals,
		}
		if item.Exception != nil {
			if item.Exception.ExceptionID == "" ||
				item.Exception.SubjectID != subjectID ||
				!item.Exception.GrantedAt.Before(item.Exception.Until) {
				return windowSnapshot{}, nil, ErrBadSnapshot
			}
			if _, exists := exceptionIDs[item.Exception.ExceptionID]; exists {
				return windowSnapshot{}, nil, ErrBadSnapshot
			}
			exceptionIDs[item.Exception.ExceptionID] = struct{}{}
			exception := ExceptionRecord{
				ExceptionID: item.Exception.ExceptionID,
				SubjectID:   item.Exception.SubjectID,
				GrantedAt:   item.Exception.GrantedAt,
				Until:       item.Exception.Until,
			}
			subject.exception = &exception
		}
		subjects[subjectID] = subject
	}

	return state, subjects, nil
}

func validateSnapshotFields(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields == nil {
		return ErrBadSnapshot
	}
	for _, name := range []string{
		"version",
		"config",
		"now",
		"next_exception",
		"decision_seq",
		"subjects",
		"decisions",
		"allowed",
		"denied",
	} {
		value, exists := fields[name]
		if !exists || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return ErrBadSnapshot
		}
	}
	return nil
}

func ensureJSONEnd(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return ErrBadSnapshot
	}
	return err
}
