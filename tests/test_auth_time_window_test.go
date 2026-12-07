package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch65-go-safety-auth-14"
)

var windowMonday = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)

func newTimeWindows(max int) *impl.AuthTimeWindow {
	return impl.NewAuthTimeWindow(impl.TimeWindowConfig{MaxIntervalsPerSubject: max})
}

func mondayInterval(start, end int) impl.WeekInterval {
	return impl.WeekInterval{Weekday: time.Monday, StartMinute: start, EndMinute: end}
}

func mustConfigure(t *testing.T, w *impl.AuthTimeWindow, subjectID, timeZone string, intervals ...impl.WeekInterval) {
	t.Helper()
	if err := w.Configure(subjectID, timeZone, intervals); err != nil {
		t.Fatalf("Configure(%q, %q, %v) failed: %v", subjectID, timeZone, intervals, err)
	}
}

func TestConfigureValidatesSubjectZoneAndBudget(t *testing.T) {
	w := newTimeWindows(1)
	if err := w.Configure("", "UTC", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if err := w.Configure("subject-1", "Not/AZone", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("bad time zone error = %v, want ErrInvalidRequest", err)
	}
	if err := w.Configure("subject-1", "UTC", []impl.WeekInterval{mondayInterval(540, 600), mondayInterval(660, 720)}); !errors.Is(err, impl.ErrIntervalBudget) {
		t.Fatalf("over budget error = %v, want ErrIntervalBudget", err)
	}
	if _, ok := w.SubjectInfo("subject-1"); ok {
		t.Fatal("rejected configuration created a subject")
	}
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 600))
	info, ok := w.SubjectInfo("subject-1")
	if !ok || info.SubjectID != "subject-1" || info.TimeZone != "UTC" || len(info.Intervals) != 1 || info.Exception != nil {
		t.Fatalf("subject info = %+v/%v, want one UTC interval", info, ok)
	}
}

func TestConfigureRejectsBadIntervalsAndReplaces(t *testing.T) {
	w := newTimeWindows(2)
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 600))
	if err := w.Configure("subject-1", "UTC", []impl.WeekInterval{{Weekday: time.Monday, StartMinute: -1, EndMinute: 600}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative start error = %v, want ErrInvalidRequest", err)
	}
	if err := w.Configure("subject-1", "UTC", []impl.WeekInterval{{Weekday: time.Monday, StartMinute: 540, EndMinute: 1441}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("oversized end error = %v, want ErrInvalidRequest", err)
	}
	if err := w.Configure("subject-1", "UTC", []impl.WeekInterval{{Weekday: time.Weekday(7), StartMinute: 540, EndMinute: 600}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("bad weekday error = %v, want ErrInvalidRequest", err)
	}
	info, _ := w.SubjectInfo("subject-1")
	if len(info.Intervals) != 1 {
		t.Fatalf("intervals after rejected configuration = %v, want the original one", info.Intervals)
	}
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 600), mondayInterval(660, 720))
	info, _ = w.SubjectInfo("subject-1")
	if len(info.Intervals) != 2 {
		t.Fatalf("intervals after replacement = %v, want two", info.Intervals)
	}
}

func TestAuthorizeConvertsToSubjectTimeZone(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-1", "Asia/Shanghai", mondayInterval(540, 600))
	at := windowMonday.Add(90 * time.Minute)
	decision, err := w.Authorize("subject-1", at)
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if !decision.Allowed || decision.Reason != impl.ReasonInWindow {
		t.Fatalf("decision = %+v, want an in-window allowance", decision)
	}
	if decision.LocalWeekday != time.Monday || decision.LocalMinute != 570 {
		t.Fatalf("local time = %v/%d, want Monday/570", decision.LocalWeekday, decision.LocalMinute)
	}
	if decision.Generation != 1 {
		t.Fatalf("decision generation = %d, want 1", decision.Generation)
	}
	if stats := w.Stats(); stats.Decisions != 1 || stats.Allowed != 1 || stats.Denied != 0 {
		t.Fatalf("stats = %+v, want one allowance", stats)
	}
}

func TestAuthorizeDeniesOutsideWindow(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-1", "Asia/Shanghai", mondayInterval(540, 600))
	decision, err := w.Authorize("subject-1", windowMonday.Add(150*time.Minute))
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if decision.Allowed || decision.Reason != impl.ReasonOutsideWindow {
		t.Fatalf("decision = %+v, want an outside-window denial", decision)
	}
	if decision.LocalMinute != 630 {
		t.Fatalf("local minute = %d, want 630", decision.LocalMinute)
	}
	if stats := w.Stats(); stats.Denied != 1 || stats.Allowed != 0 {
		t.Fatalf("stats = %+v, want one denial", stats)
	}
}

func TestIntervalBoundsAreLeftClosedRightOpen(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-1", "Asia/Shanghai", mondayInterval(540, 600))
	first, err := w.Authorize("subject-1", windowMonday.Add(60*time.Minute))
	if err != nil {
		t.Fatalf("Authorize at start failed: %v", err)
	}
	if !first.Allowed {
		t.Fatalf("decision at the start minute = %+v, want allowed", first)
	}
	second, err := w.Authorize("subject-1", windowMonday.Add(120*time.Minute))
	if err != nil {
		t.Fatalf("Authorize at end failed: %v", err)
	}
	if second.Allowed || second.Reason != impl.ReasonOutsideWindow {
		t.Fatalf("decision at the end minute = %+v, want denied", second)
	}
	if stats := w.Stats(); stats.Decisions != 2 || stats.Allowed != 1 || stats.Denied != 1 {
		t.Fatalf("stats = %+v, want one allowance and one denial", stats)
	}
}

func TestEmptyIntervalNeverMatches(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 540))
	decision, err := w.Authorize("subject-1", windowMonday.Add(540*time.Minute))
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if decision.Allowed || decision.Reason != impl.ReasonOutsideWindow {
		t.Fatalf("decision = %+v, want an empty interval to deny", decision)
	}
}

func TestAuthorizeRejectsUnknownSubject(t *testing.T) {
	w := newTimeWindows(4)
	if _, err := w.Authorize("subject-ghost", windowMonday); !errors.Is(err, impl.ErrSubjectNotFound) {
		t.Fatalf("unknown subject error = %v, want ErrSubjectNotFound", err)
	}
	if _, err := w.Allow("subject-ghost"); !errors.Is(err, impl.ErrSubjectNotFound) {
		t.Fatalf("unknown subject allowance error = %v, want ErrSubjectNotFound", err)
	}
	if stats := w.Stats(); stats.Decisions != 0 {
		t.Fatalf("decisions = %d, want 0", stats.Decisions)
	}
}

func TestExceptionAllowsOutsideWindow(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 600))
	w.SetNow(windowMonday)
	exception, err := w.GrantException("subject-1", windowMonday.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("GrantException failed: %v", err)
	}
	if exception.ExceptionID == "" || exception.SubjectID != "subject-1" || !exception.GrantedAt.Equal(windowMonday) {
		t.Fatalf("exception = %+v, want one issued at the service clock", exception)
	}
	decision, err := w.Authorize("subject-1", windowMonday.Add(12*time.Hour))
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if !decision.Allowed || decision.Reason != impl.ReasonException || decision.ExceptionID != exception.ExceptionID {
		t.Fatalf("decision = %+v, want an exception allowance %q", decision, exception.ExceptionID)
	}
	if stats := w.Stats(); stats.ActiveExceptions != 1 || stats.Allowed != 1 {
		t.Fatalf("stats = %+v, want one exception and one allowance", stats)
	}
}

func TestRevokeExceptionClosesAllowance(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 600))
	w.SetNow(windowMonday)
	exception, err := w.GrantException("subject-1", windowMonday.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("GrantException failed: %v", err)
	}
	if err := w.RevokeException("subject-1", "exc-unknown"); !errors.Is(err, impl.ErrExceptionNotFound) {
		t.Fatalf("unknown exception error = %v, want ErrExceptionNotFound", err)
	}
	if err := w.RevokeException("subject-1", exception.ExceptionID); err != nil {
		t.Fatalf("RevokeException failed: %v", err)
	}
	decision, err := w.Authorize("subject-1", windowMonday.Add(12*time.Hour))
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if decision.Allowed || decision.Reason != impl.ReasonOutsideWindow {
		t.Fatalf("decision after revocation = %+v, want an outside-window denial", decision)
	}
	if err := w.RevokeException("subject-1", exception.ExceptionID); !errors.Is(err, impl.ErrExceptionNotFound) {
		t.Fatalf("second revocation error = %v, want ErrExceptionNotFound", err)
	}
	if err := w.RevokeException("subject-ghost", "exc-1"); !errors.Is(err, impl.ErrSubjectNotFound) {
		t.Fatalf("revocation for unknown subject error = %v, want ErrSubjectNotFound", err)
	}
}

func TestGrantExceptionValidatesAndReplaces(t *testing.T) {
	w := newTimeWindows(4)
	if _, err := w.GrantException("subject-ghost", windowMonday.Add(time.Hour)); !errors.Is(err, impl.ErrSubjectNotFound) {
		t.Fatalf("unknown subject grant error = %v, want ErrSubjectNotFound", err)
	}
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 600))
	w.SetNow(windowMonday)
	if _, err := w.GrantException("subject-1", windowMonday); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("deadline at the clock error = %v, want ErrInvalidRequest", err)
	}
	if _, err := w.GrantException("subject-1", windowMonday.Add(-time.Hour)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("past deadline error = %v, want ErrInvalidRequest", err)
	}
	first, err := w.GrantException("subject-1", windowMonday.Add(12*time.Hour))
	if err != nil {
		t.Fatalf("first GrantException failed: %v", err)
	}
	second, err := w.GrantException("subject-1", windowMonday.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("second GrantException failed: %v", err)
	}
	if second.ExceptionID == first.ExceptionID {
		t.Fatalf("replacement reused exception id %q", second.ExceptionID)
	}
	info, _ := w.SubjectInfo("subject-1")
	if info.Exception == nil || info.Exception.ExceptionID != second.ExceptionID {
		t.Fatalf("subject exception = %+v, want the replacement %q", info.Exception, second.ExceptionID)
	}
	decision, err := w.Authorize("subject-1", windowMonday.Add(12*time.Hour))
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if !decision.Allowed || decision.ExceptionID != second.ExceptionID {
		t.Fatalf("decision = %+v, want the replacement exception %q", decision, second.ExceptionID)
	}
}

func TestExceptionIsScopedToOneSubject(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-a", "UTC", mondayInterval(540, 600))
	mustConfigure(t, w, "subject-b", "UTC", mondayInterval(540, 600))
	w.SetNow(windowMonday)
	if _, err := w.GrantException("subject-a", windowMonday.Add(24*time.Hour)); err != nil {
		t.Fatalf("GrantException failed: %v", err)
	}
	at := windowMonday.Add(12 * time.Hour)
	decisionB, err := w.Authorize("subject-b", at)
	if err != nil {
		t.Fatalf("Authorize for subject-b failed: %v", err)
	}
	if decisionB.Allowed {
		t.Fatalf("subject-b decision = %+v, want a denial without its own exception", decisionB)
	}
	decisionA, err := w.Authorize("subject-a", at)
	if err != nil {
		t.Fatalf("Authorize for subject-a failed: %v", err)
	}
	if !decisionA.Allowed || decisionA.Reason != impl.ReasonException {
		t.Fatalf("subject-a decision = %+v, want an exception allowance", decisionA)
	}
	if stats := w.Stats(); stats.Allowed != 1 || stats.Denied != 1 {
		t.Fatalf("stats = %+v, want one allowance and one denial", stats)
	}
}

func TestStatsReportWindowsAndDecisions(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-a", "UTC", mondayInterval(540, 600), mondayInterval(660, 720))
	mustConfigure(t, w, "subject-b", "UTC", mondayInterval(540, 600))
	w.SetNow(windowMonday)
	if _, err := w.GrantException("subject-a", windowMonday.Add(24*time.Hour)); err != nil {
		t.Fatalf("GrantException failed: %v", err)
	}
	if _, err := w.Authorize("subject-a", windowMonday.Add(570*time.Minute)); err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if _, err := w.Authorize("subject-b", windowMonday.Add(690*time.Minute)); err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	stats := w.Stats()
	if stats.Subjects != 2 || stats.Intervals != 3 || stats.ActiveExceptions != 1 {
		t.Fatalf("stats = %+v, want two subjects, three intervals and one exception", stats)
	}
	if stats.Decisions != 2 || stats.Allowed != 1 || stats.Denied != 1 {
		t.Fatalf("stats = %+v, want one allowance and one denial", stats)
	}
}

func TestSnapshotRestorePreservesWindows(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 600))
	w.SetNow(windowMonday)
	exception, err := w.GrantException("subject-1", windowMonday.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("GrantException failed: %v", err)
	}
	if _, err := w.Authorize("subject-1", windowMonday.Add(570*time.Minute)); err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newTimeWindows(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != w.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), w.Config())
	}
	if restored.Stats() != w.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), w.Stats())
	}
	info, ok := restored.SubjectInfo("subject-1")
	if !ok || info.TimeZone != "UTC" || len(info.Intervals) != 1 || info.Exception == nil || info.Exception.ExceptionID != exception.ExceptionID {
		t.Fatalf("restored subject = %+v/%v, want the preserved window and exception", info, ok)
	}
	if !restored.Now().Equal(windowMonday) {
		t.Fatalf("restored clock = %v, want %v", restored.Now(), windowMonday)
	}
	decision, err := restored.Authorize("subject-1", windowMonday.Add(12*time.Hour))
	if err != nil {
		t.Fatalf("Authorize after restore failed: %v", err)
	}
	if !decision.Allowed || decision.ExceptionID != exception.ExceptionID {
		t.Fatalf("decision after restore = %+v, want the restored exception", decision)
	}
	allowance, err := restored.Allow("subject-1")
	if err != nil {
		t.Fatalf("Allow after restore failed: %v", err)
	}
	if !allowance.Allowed || allowance.Reason != impl.ReasonException {
		t.Fatalf("allowance at the restored clock = %+v, want an exception allowance", allowance)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 600))
	if err := w.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	info, ok := w.SubjectInfo("subject-1")
	if !ok || len(info.Intervals) != 1 {
		t.Fatalf("subject after bad restore = %+v/%v, want the original window", info, ok)
	}
	if _, err := w.Authorize("subject-1", windowMonday.Add(570*time.Minute)); err != nil {
		t.Fatalf("Authorize after bad restore failed: %v", err)
	}
}

func TestConcurrentAuthorizeIsConsistent(t *testing.T) {
	w := newTimeWindows(4)
	mustConfigure(t, w, "subject-1", "UTC", mondayInterval(540, 600))
	at := windowMonday.Add(570 * time.Minute)
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan impl.WindowDecision, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decision, err := w.Authorize("subject-1", at)
			results <- decision
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent authorization error = %v, want nil", err)
		}
	}
	count := 0
	for decision := range results {
		count++
		if !decision.Allowed || decision.Reason != impl.ReasonInWindow || decision.LocalMinute != 570 {
			t.Fatalf("decision = %+v, want a consistent in-window allowance", decision)
		}
	}
	if count != workers {
		t.Fatalf("decisions = %d, want %d", count, workers)
	}
	stats := w.Stats()
	if stats.Decisions != workers || stats.Allowed != workers || stats.Denied != 0 {
		t.Fatalf("stats = %+v, want %d allowances", stats, workers)
	}
}
