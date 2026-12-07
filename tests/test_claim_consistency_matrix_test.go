package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-17"
)

func newClaimMatrix(budget int) *impl.ClaimConsistencyMatrix {
	return impl.NewClaimConsistencyMatrix(impl.ClaimMatrixConfig{MaxClaimsPerSubject: budget})
}

func mustSource(t *testing.T, m *impl.ClaimConsistencyMatrix, id string) {
	t.Helper()
	if err := m.RegisterSource(id); err != nil {
		t.Fatalf("RegisterSource(%q) failed: %v", id, err)
	}
}

func mustClaim(t *testing.T, m *impl.ClaimConsistencyMatrix, name string, kind impl.ClaimKind, authority string) {
	t.Helper()
	if err := m.RegisterClaim(name, kind, authority); err != nil {
		t.Fatalf("RegisterClaim(%q) failed: %v", name, err)
	}
}

func mustSubject(t *testing.T, m *impl.ClaimConsistencyMatrix, id string) {
	t.Helper()
	if err := m.RegisterSubject(id); err != nil {
		t.Fatalf("RegisterSubject(%q) failed: %v", id, err)
	}
}

func mustSubmit(t *testing.T, m *impl.ClaimConsistencyMatrix, subjectID, sourceID string, claims map[string]string) {
	t.Helper()
	if err := m.Submit(subjectID, sourceID, claims); err != nil {
		t.Fatalf("Submit(%q, %q) failed: %v", subjectID, sourceID, err)
	}
}

func findClaim(report impl.ClaimReport, name string) (impl.NormalizedClaim, bool) {
	for _, claim := range report.Claims {
		if claim.Name == name {
			return claim, true
		}
	}
	return impl.NormalizedClaim{}, false
}

func TestRegisterSourceValidatesAndRejectsDuplicates(t *testing.T) {
	m := newClaimMatrix(8)
	if err := m.RegisterSource("   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source error = %v, want ErrInvalidRequest", err)
	}
	mustSource(t, m, "source-a")
	if err := m.RegisterSource("source-a"); !errors.Is(err, impl.ErrSourceExists) {
		t.Fatalf("duplicate source error = %v, want ErrSourceExists", err)
	}
	if stats := m.Stats(); stats.Sources != 1 {
		t.Fatalf("sources = %d, want 1", stats.Sources)
	}
}

func TestRegisterClaimValidatesKindAndAuthority(t *testing.T) {
	m := newClaimMatrix(8)
	mustSource(t, m, "source-a")
	if err := m.RegisterClaim("   ", impl.ClaimKindString, "source-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank claim error = %v, want ErrInvalidRequest", err)
	}
	if err := m.RegisterClaim("nickname", impl.ClaimKind("uuid"), "source-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidRequest", err)
	}
	mustClaim(t, m, "nickname", impl.ClaimKindString, "source-a")
	if err := m.RegisterClaim("nickname", impl.ClaimKindString, "source-a"); !errors.Is(err, impl.ErrClaimExists) {
		t.Fatalf("duplicate claim error = %v, want ErrClaimExists", err)
	}
	if err := m.RegisterClaim("role", impl.ClaimKindString, "source-ghost"); !errors.Is(err, impl.ErrSourceUnknown) {
		t.Fatalf("unknown authority error = %v, want ErrSourceUnknown", err)
	}
	if stats := m.Stats(); stats.Claims != 1 {
		t.Fatalf("claims = %d, want 1", stats.Claims)
	}
}

func TestRegisterSubjectValidatesAndRejectsDuplicates(t *testing.T) {
	m := newClaimMatrix(8)
	if err := m.RegisterSubject(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	mustSubject(t, m, "subject-1")
	if err := m.RegisterSubject("subject-1"); !errors.Is(err, impl.ErrSubjectExists) {
		t.Fatalf("duplicate subject error = %v, want ErrSubjectExists", err)
	}
	if stats := m.Stats(); stats.Subjects != 1 {
		t.Fatalf("subjects = %d, want 1", stats.Subjects)
	}
}

func TestSubmitRequiresRegisteredSubjectAndSource(t *testing.T) {
	m := newClaimMatrix(8)
	mustSource(t, m, "source-a")
	mustClaim(t, m, "nickname", impl.ClaimKindString, "source-a")
	if err := m.Submit("subject-ghost", "source-a", map[string]string{"nickname": "alice"}); !errors.Is(err, impl.ErrSubjectUnknown) {
		t.Fatalf("unknown subject error = %v, want ErrSubjectUnknown", err)
	}
	mustSubject(t, m, "subject-1")
	if err := m.Submit("subject-1", "source-ghost", map[string]string{"nickname": "alice"}); !errors.Is(err, impl.ErrSourceUnknown) {
		t.Fatalf("unknown source error = %v, want ErrSourceUnknown", err)
	}
	if err := m.Submit("subject-1", "source-a", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty submission error = %v, want ErrInvalidRequest", err)
	}
	if stats := m.Stats(); stats.Submissions != 0 {
		t.Fatalf("submissions = %d, want 0", stats.Submissions)
	}
}

func TestSubmitRejectsUnknownClaimAndMalformedValue(t *testing.T) {
	m := newClaimMatrix(8)
	mustSource(t, m, "source-a")
	mustClaim(t, m, "score", impl.ClaimKindInt, "source-a")
	mustClaim(t, m, "flag", impl.ClaimKindBool, "source-a")
	mustSubject(t, m, "subject-1")
	if err := m.Submit("subject-1", "source-a", map[string]string{"score": "abc"}); !errors.Is(err, impl.ErrClaimMalformed) {
		t.Fatalf("malformed int error = %v, want ErrClaimMalformed", err)
	}
	if err := m.Submit("subject-1", "source-a", map[string]string{"flag": "maybe"}); !errors.Is(err, impl.ErrClaimMalformed) {
		t.Fatalf("malformed bool error = %v, want ErrClaimMalformed", err)
	}
	if err := m.Submit("subject-1", "source-a", map[string]string{"nickname": "alice"}); !errors.Is(err, impl.ErrClaimUnknown) {
		t.Fatalf("unknown claim error = %v, want ErrClaimUnknown", err)
	}
	if stats := m.Stats(); stats.Submissions != 0 {
		t.Fatalf("submissions = %d, want 0", stats.Submissions)
	}
}

func TestEvaluateAcceptsNormalizedConsistentClaims(t *testing.T) {
	m := newClaimMatrix(8)
	mustSource(t, m, "source-a")
	mustSource(t, m, "source-b")
	mustClaim(t, m, "nickname", impl.ClaimKindString, "source-a")
	mustClaim(t, m, "score", impl.ClaimKindInt, "source-b")
	mustSubject(t, m, "subject-1")
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"nickname": " Alice "})
	mustSubmit(t, m, "subject-1", "source-b", map[string]string{"nickname": "alice", "score": "007"})
	report, err := m.Evaluate("subject-1")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !report.Accepted || len(report.Conflicts) != 0 {
		t.Fatalf("report = %+v, want accepted without conflicts", report)
	}
	if len(report.Claims) != 2 {
		t.Fatalf("claims = %d, want 2", len(report.Claims))
	}
	nickname, ok := findClaim(report, "nickname")
	if !ok || nickname.Value != "alice" || nickname.Authority != "source-a" {
		t.Fatalf("nickname = %+v/%v, want normalized alice with authority source-a", nickname, ok)
	}
	score, ok := findClaim(report, "score")
	if !ok || score.Value != "7" || score.Kind != impl.ClaimKindInt {
		t.Fatalf("score = %+v/%v, want normalized integer 7", score, ok)
	}
	stored, ok := m.Lookup("subject-1")
	if !ok || !stored.Accepted || len(stored.Claims) != 2 {
		t.Fatalf("stored report = %+v/%v, want the accepted report", stored, ok)
	}
}

func TestEvaluateRejectsNonAuthorityConflict(t *testing.T) {
	m := newClaimMatrix(8)
	mustSource(t, m, "source-a")
	mustSource(t, m, "source-b")
	mustClaim(t, m, "nickname", impl.ClaimKindString, "source-a")
	mustSubject(t, m, "subject-1")
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"nickname": "alice"})
	mustSubmit(t, m, "subject-1", "source-b", map[string]string{"nickname": "bob"})
	report, err := m.Evaluate("subject-1")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if report.Accepted {
		t.Fatalf("report = %+v, want rejected on conflict", report)
	}
	if len(report.Conflicts) != 1 {
		t.Fatalf("conflicts = %d, want 1", len(report.Conflicts))
	}
	conflict := report.Conflicts[0]
	if conflict.Source != "source-b" || conflict.SourceValue != "bob" {
		t.Fatalf("conflict = %+v, want source-b with value bob", conflict)
	}
	if conflict.Authority != "source-a" || conflict.AuthorityValue != "alice" {
		t.Fatalf("authority side = %+v, want source-a with value alice", conflict)
	}
}

func TestEvaluateRejectsUnknownSubject(t *testing.T) {
	m := newClaimMatrix(8)
	if _, err := m.Evaluate("subject-ghost"); !errors.Is(err, impl.ErrSubjectUnknown) {
		t.Fatalf("unknown subject evaluate error = %v, want ErrSubjectUnknown", err)
	}
	if _, ok := m.Lookup("subject-ghost"); ok {
		t.Fatal("Lookup reported a report for an unknown subject")
	}
}

func TestAuthorityRequiredAndSettable(t *testing.T) {
	m := newClaimMatrix(8)
	mustSource(t, m, "source-a")
	mustClaim(t, m, "team", impl.ClaimKindString, "")
	mustSubject(t, m, "subject-1")
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"team": "core"})
	if _, err := m.Evaluate("subject-1"); !errors.Is(err, impl.ErrAuthorityMissing) {
		t.Fatalf("missing authority error = %v, want ErrAuthorityMissing", err)
	}
	if err := m.SetAuthority("team", "source-a"); err != nil {
		t.Fatalf("SetAuthority failed: %v", err)
	}
	report, err := m.Evaluate("subject-1")
	if err != nil {
		t.Fatalf("Evaluate after SetAuthority failed: %v", err)
	}
	if !report.Accepted || len(report.Claims) != 1 {
		t.Fatalf("report = %+v, want one accepted claim", report)
	}
	if err := m.SetAuthority("role-ghost", "source-a"); !errors.Is(err, impl.ErrClaimUnknown) {
		t.Fatalf("unknown claim authority error = %v, want ErrClaimUnknown", err)
	}
	if err := m.SetAuthority("team", "source-ghost"); !errors.Is(err, impl.ErrSourceUnknown) {
		t.Fatalf("unknown source authority error = %v, want ErrSourceUnknown", err)
	}
}

func TestSubmitOverwriteReplacesSourceValue(t *testing.T) {
	m := newClaimMatrix(8)
	mustSource(t, m, "source-a")
	mustSource(t, m, "source-b")
	mustClaim(t, m, "nickname", impl.ClaimKindString, "source-a")
	mustSubject(t, m, "subject-1")
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"nickname": "alice"})
	mustSubmit(t, m, "subject-1", "source-b", map[string]string{"nickname": "alice"})
	report, err := m.Evaluate("subject-1")
	if err != nil || !report.Accepted {
		t.Fatalf("first evaluate = %+v/%v, want accepted", report, err)
	}
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"nickname": "carol"})
	report, err = m.Evaluate("subject-1")
	if err != nil {
		t.Fatalf("second Evaluate failed: %v", err)
	}
	if report.Accepted || len(report.Conflicts) != 1 {
		t.Fatalf("report after overwrite = %+v, want one conflict", report)
	}
	if report.Conflicts[0].Source != "source-a" || report.Conflicts[0].SourceValue != "carol" {
		t.Fatalf("conflict after overwrite = %+v, want source-a with carol", report.Conflicts[0])
	}
}

func TestClaimBudgetRejectsAtomically(t *testing.T) {
	m := newClaimMatrix(2)
	mustSource(t, m, "source-a")
	mustClaim(t, m, "claim-1", impl.ClaimKindString, "source-a")
	mustClaim(t, m, "claim-2", impl.ClaimKindString, "source-a")
	mustClaim(t, m, "claim-3", impl.ClaimKindString, "source-a")
	mustSubject(t, m, "subject-1")
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"claim-1": "a", "claim-2": "b"})
	if err := m.Submit("subject-1", "source-a", map[string]string{"claim-1": "zzz", "claim-3": "c"}); !errors.Is(err, impl.ErrClaimBudget) {
		t.Fatalf("budget error = %v, want ErrClaimBudget", err)
	}
	report, err := m.Evaluate("subject-1")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if len(report.Claims) != 2 {
		t.Fatalf("claims = %d, want 2 after the rejected submission", len(report.Claims))
	}
	first, ok := findClaim(report, "claim-1")
	if !ok || first.Value != "a" {
		t.Fatalf("claim-1 = %+v/%v, want untouched value a", first, ok)
	}
	if _, ok := findClaim(report, "claim-3"); ok {
		t.Fatal("rejected submission wrote claim-3")
	}
}

func TestStatsTracksMatrixActivity(t *testing.T) {
	m := newClaimMatrix(8)
	mustSource(t, m, "source-a")
	mustClaim(t, m, "claim-1", impl.ClaimKindString, "source-a")
	mustClaim(t, m, "claim-2", impl.ClaimKindString, "source-a")
	mustSubject(t, m, "subject-1")
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"claim-1": "a"})
	if _, err := m.Evaluate("subject-1"); err != nil {
		t.Fatalf("first Evaluate failed: %v", err)
	}
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"claim-1": "b"})
	if _, err := m.Evaluate("subject-1"); err != nil {
		t.Fatalf("second Evaluate failed: %v", err)
	}
	want := impl.ClaimStats{Sources: 1, Subjects: 1, Claims: 2, Submissions: 2, ConflictsSeen: 0, Evaluations: 2}
	if stats := m.Stats(); stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestSnapshotRestorePreservesMatrix(t *testing.T) {
	m := newClaimMatrix(2)
	mustSource(t, m, "source-a")
	mustSource(t, m, "source-b")
	mustClaim(t, m, "nickname", impl.ClaimKindString, "source-a")
	mustClaim(t, m, "score", impl.ClaimKindInt, "source-b")
	mustSubject(t, m, "subject-1")
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"nickname": "alice"})
	mustSubmit(t, m, "subject-1", "source-b", map[string]string{"nickname": "alice", "score": "12"})
	report, err := m.Evaluate("subject-1")
	if err != nil || !report.Accepted {
		t.Fatalf("Evaluate = %+v/%v, want accepted", report, err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newClaimMatrix(99)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxClaimsPerSubject != 2 {
		t.Fatalf("restored bound = %d, want 2", restored.Config().MaxClaimsPerSubject)
	}
	if restored.Stats() != m.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), m.Stats())
	}
	stored, ok := restored.Lookup("subject-1")
	if !ok || !stored.Accepted || len(stored.Claims) != 2 {
		t.Fatalf("restored report = %+v/%v, want two accepted claims", stored, ok)
	}
	again, err := restored.Evaluate("subject-1")
	if err != nil || !again.Accepted || len(again.Conflicts) != 0 {
		t.Fatalf("Evaluate after restore = %+v/%v, want accepted", again, err)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	m := newClaimMatrix(8)
	mustSource(t, m, "source-a")
	mustClaim(t, m, "nickname", impl.ClaimKindString, "source-a")
	mustSubject(t, m, "subject-1")
	mustSubmit(t, m, "subject-1", "source-a", map[string]string{"nickname": "alice"})
	if err := m.Restore([]byte("not-a-claim-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	report, err := m.Evaluate("subject-1")
	if err != nil || !report.Accepted {
		t.Fatalf("Evaluate after rejected restore = %+v/%v, want accepted", report, err)
	}
}

func TestConcurrentSubmitDistinctClaims(t *testing.T) {
	const workers = 24
	m := newClaimMatrix(0)
	mustSource(t, m, "source-a")
	mustSubject(t, m, "subject-1")
	for i := 0; i < workers; i++ {
		mustClaim(t, m, fmt.Sprintf("claim-%02d", i), impl.ClaimKindString, "source-a")
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		name := fmt.Sprintf("claim-%02d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- m.Submit("subject-1", "source-a", map[string]string{name: "value-" + name})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Submit error = %v, want nil", err)
		}
	}
	report, err := m.Evaluate("subject-1")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !report.Accepted || len(report.Claims) != workers {
		t.Fatalf("report = %+v, want %d accepted claims", report, workers)
	}
	if stats := m.Stats(); stats.Submissions != workers {
		t.Fatalf("submissions = %d, want %d", stats.Submissions, workers)
	}
}
