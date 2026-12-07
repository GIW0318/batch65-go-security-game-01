package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// NewAuthTimeWindow builds an empty window set with the given bounds.
func NewAuthTimeWindow(cfg TimeWindowConfig) *AuthTimeWindow {
	return &AuthTimeWindow{cfg: cfg}
}

// Config returns the bounds the window set was built with.
func (w *AuthTimeWindow) Config() TimeWindowConfig {
	return w.cfg
}

// SetNow moves the service clock used by Allow and GrantException.
func (w *AuthTimeWindow) SetNow(now time.Time) {
	w.now = now
}

// Now reports the service clock.
func (w *AuthTimeWindow) Now() time.Time {
	return w.now
}

// Configure replaces the time zone and weekly intervals of one subject.
func (w *AuthTimeWindow) Configure(subjectID, timeZone string, intervals []WeekInterval) error {
	return errNotImplemented
}

// Authorize decides one request at an explicit instant.
func (w *AuthTimeWindow) Authorize(subjectID string, at time.Time) (WindowDecision, error) {
	return WindowDecision{}, errNotImplemented
}

// Allow decides one request at the current service clock.
func (w *AuthTimeWindow) Allow(subjectID string) (WindowDecision, error) {
	return WindowDecision{}, errNotImplemented
}

// GrantException issues a time-boxed exception for one subject.
func (w *AuthTimeWindow) GrantException(subjectID string, until time.Time) (ExceptionRecord, error) {
	return ExceptionRecord{}, errNotImplemented
}

// RevokeException removes one exception by identifier.
func (w *AuthTimeWindow) RevokeException(subjectID, exceptionID string) error {
	return errNotImplemented
}

// SubjectInfo reports one configured subject.
func (w *AuthTimeWindow) SubjectInfo(subjectID string) (SubjectWindow, bool) {
	return SubjectWindow{}, false
}

// Stats reports subjects, intervals, exceptions and decision counters.
func (w *AuthTimeWindow) Stats() WindowStats {
	return WindowStats{}
}

// Snapshot exports subjects, windows, exceptions and counters.
func (w *AuthTimeWindow) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole window state from a snapshot.
func (w *AuthTimeWindow) Restore(data []byte) error {
	return errNotImplemented
}
