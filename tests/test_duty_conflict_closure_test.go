package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-07"
)

func newDutyClosure(max int) *impl.DutyConflictClosure {
	return impl.NewDutyConflictClosure(impl.DutyClosureConfig{MaxDutiesPerSubject: max})
}

func mustDuty(t *testing.T, c *impl.DutyConflictClosure, dutyID string) {
	t.Helper()
	if err := c.AddDuty(dutyID); err != nil {
		t.Fatalf("AddDuty(%q) failed: %v", dutyID, err)
	}
}

func mustGrant(t *testing.T, c *impl.DutyConflictClosure, subjectID, dutyID string) impl.GrantResult {
	t.Helper()
	result, err := c.Grant(subjectID, dutyID)
	if err != nil {
		t.Fatalf("Grant(%q, %q) failed: %v", subjectID, dutyID, err)
	}
	return result
}

func TestAddDutyValidatesAndRejectsDuplicates(t *testing.T) {
	c := newDutyClosure(4)
	if err := c.AddDuty(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank duty error = %v, want ErrInvalidRequest", err)
	}
	mustDuty(t, c, "duty-a")
	if err := c.AddDuty("duty-a"); !errors.Is(err, impl.ErrDutyExists) {
		t.Fatalf("duplicate duty error = %v, want ErrDutyExists", err)
	}
	if gen := c.GraphGeneration(); gen != 1 {
		t.Fatalf("graph generation = %d, want 1", gen)
	}
	stats := c.Stats()
	if stats.Duties != 1 || stats.Conflicts != 0 {
		t.Fatalf("stats = %+v, want one duty and no conflict", stats)
	}
}

func TestDeclareConflictBumpsGraphGeneration(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	mustDuty(t, c, "duty-c")
	before := c.GraphGeneration()
	if err := c.DeclareConflict("duty-a", "duty-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self conflict error = %v, want ErrInvalidRequest", err)
	}
	if err := c.DeclareConflict("duty-a", "duty-ghost"); !errors.Is(err, impl.ErrDutyNotFound) {
		t.Fatalf("unknown endpoint error = %v, want ErrDutyNotFound", err)
	}
	if err := c.DeclareConflict("duty-a", "duty-b"); err != nil {
		t.Fatalf("DeclareConflict failed: %v", err)
	}
	if gen := c.GraphGeneration(); gen != before+1 {
		t.Fatalf("graph generation = %d, want %d", gen, before+1)
	}
	if err := c.DeclareConflict("duty-b", "duty-a"); err != nil {
		t.Fatalf("mirrored conflict failed: %v", err)
	}
	if gen := c.GraphGeneration(); gen != before+1 {
		t.Fatalf("mirrored conflict bumped generation to %d, want %d", gen, before+1)
	}
	if stats := c.Stats(); stats.Conflicts != 1 {
		t.Fatalf("conflict count = %d, want 1", stats.Conflicts)
	}
}

func TestGrantRecordsDutyAndReportsResult(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	result := mustGrant(t, c, "subject-1", "duty-a")
	if !result.Granted || result.SubjectID != "subject-1" || result.DutyID != "duty-a" {
		t.Fatalf("grant result = %+v, want a granted duty-a", result)
	}
	if result.Generation != c.GraphGeneration() {
		t.Fatalf("grant generation = %d, want %d", result.Generation, c.GraphGeneration())
	}
	duties, err := c.Duties("subject-1")
	if err != nil || !reflect.DeepEqual(duties, []string{"duty-a"}) {
		t.Fatalf("Duties = %v/%v, want [duty-a]", duties, err)
	}
	stats := c.Stats()
	if stats.Grants != 1 || stats.Subjects != 1 || stats.RejectedGrants != 0 {
		t.Fatalf("stats = %+v, want one grant for one subject", stats)
	}
	if _, err := c.Duties("subject-ghost"); !errors.Is(err, impl.ErrSubjectUnknown) {
		t.Fatalf("unknown subject duties error = %v, want ErrSubjectUnknown", err)
	}
	if _, err := c.Conflicts("subject-ghost"); !errors.Is(err, impl.ErrSubjectUnknown) {
		t.Fatalf("unknown subject report error = %v, want ErrSubjectUnknown", err)
	}
}

func TestGrantRejectsDirectConflict(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	if err := c.DeclareConflict("duty-a", "duty-b"); err != nil {
		t.Fatalf("DeclareConflict failed: %v", err)
	}
	mustGrant(t, c, "subject-1", "duty-a")
	if _, err := c.Grant("subject-1", "duty-b"); !errors.Is(err, impl.ErrDutyConflict) {
		t.Fatalf("conflicting grant error = %v, want ErrDutyConflict", err)
	}
	duties, err := c.Duties("subject-1")
	if err != nil || !reflect.DeepEqual(duties, []string{"duty-a"}) {
		t.Fatalf("Duties after rejection = %v/%v, want [duty-a]", duties, err)
	}
	stats := c.Stats()
	if stats.Grants != 1 || stats.RejectedGrants != 1 {
		t.Fatalf("stats = %+v, want one grant and one rejection", stats)
	}
}

func TestGrantAllowsNonConflictingSet(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	mustDuty(t, c, "duty-c")
	if err := c.DeclareConflict("duty-a", "duty-b"); err != nil {
		t.Fatalf("DeclareConflict failed: %v", err)
	}
	mustGrant(t, c, "subject-1", "duty-a")
	mustGrant(t, c, "subject-1", "duty-c")
	duties, err := c.Duties("subject-1")
	if err != nil || !reflect.DeepEqual(duties, []string{"duty-a", "duty-c"}) {
		t.Fatalf("Duties = %v/%v, want [duty-a duty-c]", duties, err)
	}
}

func TestExemptionSuppressesDirectConflict(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	if err := c.DeclareConflict("duty-a", "duty-b"); err != nil {
		t.Fatalf("DeclareConflict failed: %v", err)
	}
	mustGrant(t, c, "subject-1", "duty-a")
	exemption, err := c.Exempt("subject-1", "duty-b", "duty-a", 10)
	if err != nil {
		t.Fatalf("Exempt failed: %v", err)
	}
	if exemption.SubjectID != "subject-1" || exemption.DutyA != "duty-a" || exemption.DutyB != "duty-b" {
		t.Fatalf("exemption = %+v, want the pair normalized to duty-a/duty-b", exemption)
	}
	if exemption.UntilStep != 10 || exemption.CreatedStep != 0 {
		t.Fatalf("exemption steps = %+v, want until 10 from step 0", exemption)
	}
	result := mustGrant(t, c, "subject-1", "duty-b")
	if len(result.Suppressed) != 1 || result.Suppressed[0] != (impl.DutyPair{Left: "duty-a", Right: "duty-b"}) {
		t.Fatalf("suppressed pairs = %+v, want the exempted pair", result.Suppressed)
	}
	report, err := c.Conflicts("subject-1")
	if err != nil {
		t.Fatalf("Conflicts failed: %v", err)
	}
	if len(report.Unresolved) != 0 {
		t.Fatalf("unresolved pairs = %+v, want none", report.Unresolved)
	}
	if len(report.Suppressed) != 1 || report.Suppressed[0] != (impl.DutyPair{Left: "duty-a", Right: "duty-b"}) {
		t.Fatalf("suppressed report = %+v, want the exempted pair", report.Suppressed)
	}
	if stats := c.Stats(); stats.Exemptions != 1 || stats.ExpiredExemptions != 0 {
		t.Fatalf("exemption counters = %+v, want one active exemption", stats)
	}
}

func TestExemptionIsPairSpecific(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	mustDuty(t, c, "duty-c")
	if err := c.DeclareConflict("duty-a", "duty-b"); err != nil {
		t.Fatalf("DeclareConflict failed: %v", err)
	}
	if err := c.DeclareConflict("duty-a", "duty-c"); err != nil {
		t.Fatalf("second DeclareConflict failed: %v", err)
	}
	mustGrant(t, c, "subject-1", "duty-a")
	if _, err := c.Exempt("subject-1", "duty-a", "duty-b", 10); err != nil {
		t.Fatalf("Exempt failed: %v", err)
	}
	if _, err := c.Grant("subject-1", "duty-c"); !errors.Is(err, impl.ErrDutyConflict) {
		t.Fatalf("grant outside the exemption error = %v, want ErrDutyConflict", err)
	}
	report, err := c.Conflicts("subject-1")
	if err != nil {
		t.Fatalf("Conflicts failed: %v", err)
	}
	if len(report.Unresolved) != 1 || report.Unresolved[0] != (impl.DutyPair{Left: "duty-a", Right: "duty-c"}) {
		t.Fatalf("unresolved pairs = %+v, want duty-a/duty-c", report.Unresolved)
	}
	if len(report.Suppressed) != 1 || report.Suppressed[0] != (impl.DutyPair{Left: "duty-a", Right: "duty-b"}) {
		t.Fatalf("suppressed pairs = %+v, want duty-a/duty-b", report.Suppressed)
	}
}

func TestExemptionRequiresFutureDeadline(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	mustGrant(t, c, "subject-1", "duty-a")
	if _, err := c.Exempt("subject-ghost", "duty-a", "duty-b", 5); !errors.Is(err, impl.ErrSubjectUnknown) {
		t.Fatalf("unknown subject exemption error = %v, want ErrSubjectUnknown", err)
	}
	if _, err := c.Exempt("subject-1", "duty-a", "duty-ghost", 5); !errors.Is(err, impl.ErrDutyNotFound) {
		t.Fatalf("unknown duty exemption error = %v, want ErrDutyNotFound", err)
	}
	if _, err := c.Exempt("subject-1", "duty-a", "duty-b", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("past deadline error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Exempt("subject-1", "duty-a", "duty-a", 5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self pair exemption error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Exempt("subject-1", "duty-a", "duty-b", 5); err != nil {
		t.Fatalf("valid exemption failed: %v", err)
	}
}

func TestRevokeReleasesConflict(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	if err := c.DeclareConflict("duty-a", "duty-b"); err != nil {
		t.Fatalf("DeclareConflict failed: %v", err)
	}
	mustGrant(t, c, "subject-1", "duty-a")
	if err := c.Revoke("subject-ghost", "duty-a"); !errors.Is(err, impl.ErrSubjectUnknown) {
		t.Fatalf("unknown subject revoke error = %v, want ErrSubjectUnknown", err)
	}
	if err := c.Revoke("subject-1", "duty-b"); !errors.Is(err, impl.ErrDutyNotGranted) {
		t.Fatalf("ungranted revoke error = %v, want ErrDutyNotGranted", err)
	}
	if err := c.Revoke("subject-1", "duty-a"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	duties, err := c.Duties("subject-1")
	if err != nil || len(duties) != 0 {
		t.Fatalf("Duties after revoke = %v/%v, want an empty set", duties, err)
	}
	mustGrant(t, c, "subject-1", "duty-b")
	if err := c.Revoke("subject-1", "duty-a"); !errors.Is(err, impl.ErrDutyNotGranted) {
		t.Fatalf("repeat revoke error = %v, want ErrDutyNotGranted", err)
	}
	if stats := c.Stats(); stats.Grants != 2 || stats.RejectedGrants != 0 {
		t.Fatalf("stats after revoke = %+v, want two grants", stats)
	}
}

func TestDutyBudgetLimitsGrants(t *testing.T) {
	c := newDutyClosure(2)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	mustDuty(t, c, "duty-c")
	mustGrant(t, c, "subject-1", "duty-a")
	mustGrant(t, c, "subject-1", "duty-b")
	if _, err := c.Grant("subject-1", "duty-c"); !errors.Is(err, impl.ErrDutyBudget) {
		t.Fatalf("over budget error = %v, want ErrDutyBudget", err)
	}
	duties, err := c.Duties("subject-1")
	if err != nil || len(duties) != 2 {
		t.Fatalf("Duties at budget = %v/%v, want two duties", duties, err)
	}
	if stats := c.Stats(); stats.Grants != 2 || stats.RejectedGrants != 1 {
		t.Fatalf("stats at budget = %+v, want two grants and one rejection", stats)
	}
}

func TestDutiesSortedAndStats(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	mustDuty(t, c, "duty-c")
	mustGrant(t, c, "subject-1", "duty-c")
	mustGrant(t, c, "subject-1", "duty-a")
	duties, err := c.Duties("subject-1")
	if err != nil || !reflect.DeepEqual(duties, []string{"duty-a", "duty-c"}) {
		t.Fatalf("Duties = %v/%v, want [duty-a duty-c]", duties, err)
	}
	stats := c.Stats()
	if stats.Duties != 3 || stats.Conflicts != 0 || stats.Subjects != 1 || stats.Grants != 2 || stats.Generation != 3 {
		t.Fatalf("stats = %+v, want three duties, one subject and two grants", stats)
	}
	if c.Config().MaxDutiesPerSubject != 4 {
		t.Fatalf("Config = %+v, want bound 4", c.Config())
	}
}

func TestSnapshotRestorePreservesGraphAndGrants(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	mustDuty(t, c, "duty-c")
	if err := c.DeclareConflict("duty-a", "duty-b"); err != nil {
		t.Fatalf("DeclareConflict failed: %v", err)
	}
	mustGrant(t, c, "subject-1", "duty-a")
	if _, err := c.Exempt("subject-1", "duty-a", "duty-b", 10); err != nil {
		t.Fatalf("Exempt failed: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDutyClosure(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.CurrentStep() != 0 || restored.GraphGeneration() != c.GraphGeneration() {
		t.Fatalf("restored step/generation = %d/%d, want 0/%d", restored.CurrentStep(), restored.GraphGeneration(), c.GraphGeneration())
	}
	duties, err := restored.Duties("subject-1")
	if err != nil || !reflect.DeepEqual(duties, []string{"duty-a"}) {
		t.Fatalf("restored Duties = %v/%v, want [duty-a]", duties, err)
	}
	report, err := restored.Conflicts("subject-1")
	if err != nil || len(report.Suppressed) != 1 {
		t.Fatalf("restored report = %+v/%v, want one suppressed pair", report, err)
	}
	mustGrant(t, restored, "subject-1", "duty-b")
	if err := restored.DeclareConflict("duty-b", "duty-c"); err != nil {
		t.Fatalf("DeclareConflict after restore failed: %v", err)
	}
	if _, err := restored.Grant("subject-1", "duty-c"); !errors.Is(err, impl.ErrDutyConflict) {
		t.Fatalf("grant after restored graph change error = %v, want ErrDutyConflict", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustGrant(t, c, "subject-1", "duty-a")
	if err := c.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("malformed restore error = %v, want ErrSnapshotInvalid", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("nil restore error = %v, want ErrSnapshotInvalid", err)
	}
	duties, err := c.Duties("subject-1")
	if err != nil || !reflect.DeepEqual(duties, []string{"duty-a"}) {
		t.Fatalf("Duties after bad restore = %v/%v, want [duty-a]", duties, err)
	}
	mustDuty(t, c, "duty-b")
	mustGrant(t, c, "subject-1", "duty-b")
}

func TestConflictReportSurfacesLateConflict(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	mustDuty(t, c, "duty-c")
	mustGrant(t, c, "subject-1", "duty-a")
	mustGrant(t, c, "subject-1", "duty-b")
	if err := c.DeclareConflict("duty-a", "duty-b"); err != nil {
		t.Fatalf("DeclareConflict failed: %v", err)
	}
	report, err := c.Conflicts("subject-1")
	if err != nil {
		t.Fatalf("Conflicts failed: %v", err)
	}
	if len(report.Unresolved) != 1 || report.Unresolved[0] != (impl.DutyPair{Left: "duty-a", Right: "duty-b"}) {
		t.Fatalf("unresolved pairs = %+v, want duty-a/duty-b", report.Unresolved)
	}
	if err := c.DeclareConflict("duty-a", "duty-c"); err != nil {
		t.Fatalf("second DeclareConflict failed: %v", err)
	}
	if _, err := c.Grant("subject-1", "duty-c"); !errors.Is(err, impl.ErrDutyConflict) {
		t.Fatalf("grant after late conflict error = %v, want ErrDutyConflict", err)
	}
}

func TestConcurrentConflictingGrantsAllowOne(t *testing.T) {
	c := newDutyClosure(4)
	mustDuty(t, c, "duty-a")
	mustDuty(t, c, "duty-b")
	if err := c.DeclareConflict("duty-a", "duty-b"); err != nil {
		t.Fatalf("DeclareConflict failed: %v", err)
	}
	const rounds = 20
	for round := 0; round < rounds; round++ {
		subject := fmt.Sprintf("subject-%02d", round)
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := c.Grant(subject, "duty-a")
			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := c.Grant(subject, "duty-b")
			errs <- err
		}()
		wg.Wait()
		close(errs)
		success := 0
		conflicts := 0
		for err := range errs {
			switch {
			case err == nil:
				success++
			case errors.Is(err, impl.ErrDutyConflict):
				conflicts++
			default:
				t.Fatalf("concurrent grant error = %v, want nil or ErrDutyConflict", err)
			}
		}
		if success != 1 || conflicts != 1 {
			t.Fatalf("round %d finished with %d successes and %d conflicts, want 1/1", round, success, conflicts)
		}
		duties, err := c.Duties(subject)
		if err != nil || len(duties) != 1 {
			t.Fatalf("round %d duties = %v/%v, want exactly one granted duty", round, duties, err)
		}
	}
	stats := c.Stats()
	if stats.Grants != rounds || stats.RejectedGrants != rounds {
		t.Fatalf("stats after concurrent rounds = %+v, want %d grants and %d rejections", stats, rounds, rounds)
	}
}
