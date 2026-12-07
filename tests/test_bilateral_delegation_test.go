package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-19"
)

func newDelegations(scopes, records int) *impl.BilateralDelegation {
	return impl.NewBilateralDelegation(impl.DelegationConfig{
		MaxScopesPerDelegation: scopes,
		MaxRecordsPerPair:      records,
	})
}

func mustPropose(t *testing.T, d *impl.BilateralDelegation, delegator, delegatee string, scopes []string, deadline int) impl.Delegation {
	t.Helper()
	delegation, err := d.Propose(delegator, delegatee, scopes, deadline)
	if err != nil {
		t.Fatalf("Propose(%q, %q) failed: %v", delegator, delegatee, err)
	}
	return delegation
}

func mustAccept(t *testing.T, d *impl.BilateralDelegation, id, by string) impl.Delegation {
	t.Helper()
	delegation, err := d.Accept(id, by)
	if err != nil {
		t.Fatalf("Accept(%q) failed: %v", id, err)
	}
	return delegation
}

func TestSetStepOnlyMovesForward(t *testing.T) {
	d := newDelegations(0, 0)
	if err := d.SetStep(-1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative step error = %v, want ErrInvalidRequest", err)
	}
	if err := d.SetStep(5); err != nil {
		t.Fatalf("SetStep(5) failed: %v", err)
	}
	if err := d.SetStep(4); !errors.Is(err, impl.ErrStepRegression) {
		t.Fatalf("step regression error = %v, want ErrStepRegression", err)
	}
	if err := d.SetStep(5); err != nil {
		t.Fatalf("same step error = %v, want nil", err)
	}
	if err := d.SetStep(6); err != nil {
		t.Fatalf("SetStep(6) failed: %v", err)
	}
}

func TestProposeValidatesPartiesScopesAndDeadline(t *testing.T) {
	d := newDelegations(0, 0)
	if _, err := d.Propose("   ", "bob", []string{"read"}, 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank delegator error = %v, want ErrInvalidRequest", err)
	}
	if _, err := d.Propose("alice", "alice", []string{"read"}, 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self delegation error = %v, want ErrInvalidRequest", err)
	}
	if _, err := d.Propose("alice", "bob", nil, 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty scopes error = %v, want ErrInvalidRequest", err)
	}
	if _, err := d.Propose("alice", "bob", []string{"read", "   "}, 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank scope error = %v, want ErrInvalidRequest", err)
	}
	if err := d.SetStep(2); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	if _, err := d.Propose("alice", "bob", []string{"read"}, 2); !errors.Is(err, impl.ErrInvalidDeadline) {
		t.Fatalf("past deadline error = %v, want ErrInvalidDeadline", err)
	}
	if stats := d.Stats(); stats.Records != 0 {
		t.Fatalf("records = %d, want 0", stats.Records)
	}
}

func TestProposeConvergesOnSameScopeSet(t *testing.T) {
	d := newDelegations(0, 0)
	first := mustPropose(t, d, "alice", "bob", []string{"read", "write"}, 10)
	second := mustPropose(t, d, "alice", "bob", []string{"write", "read"}, 10)
	if first.ID != second.ID {
		t.Fatalf("ids = %q/%q, want the same identifier for the same scope set", first.ID, second.ID)
	}
	if stats := d.Stats(); stats.Records != 1 {
		t.Fatalf("records = %d, want 1", stats.Records)
	}
}

func TestProposeDistinctScopeSetsStaySeparate(t *testing.T) {
	d := newDelegations(0, 0)
	first := mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	second := mustPropose(t, d, "alice", "bob", []string{"read", "write"}, 10)
	if first.ID == second.ID {
		t.Fatalf("both scope sets produced %q, want distinct records", first.ID)
	}
	if stats := d.Stats(); stats.Records != 2 {
		t.Fatalf("records = %d, want 2", stats.Records)
	}
}

func TestProposeRejectsClosedRecord(t *testing.T) {
	d := newDelegations(0, 0)
	delegation := mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	mustAccept(t, d, delegation.ID, "bob")
	if _, err := d.Revoke(delegation.ID, "alice"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, err := d.Propose("alice", "bob", []string{"read"}, 10); !errors.Is(err, impl.ErrDelegationClosed) {
		t.Fatalf("propose after revoke error = %v, want ErrDelegationClosed", err)
	}
}

func TestAcceptRequiresDelegatee(t *testing.T) {
	d := newDelegations(0, 0)
	delegation := mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	if _, err := d.Accept(delegation.ID, "alice"); !errors.Is(err, impl.ErrNotDelegatee) {
		t.Fatalf("delegator accept error = %v, want ErrNotDelegatee", err)
	}
	if _, err := d.Accept("delegation-ghost", "bob"); !errors.Is(err, impl.ErrDelegationUnknown) {
		t.Fatalf("unknown delegation error = %v, want ErrDelegationUnknown", err)
	}
	stored, ok := d.Lookup(delegation.ID)
	if !ok || stored.State != impl.DelegationPending {
		t.Fatalf("stored = %+v/%v, want a pending record", stored, ok)
	}
}

func TestAcceptActivatesDelegation(t *testing.T) {
	d := newDelegations(0, 0)
	if err := d.SetStep(1); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	delegation := mustPropose(t, d, "alice", "bob", []string{"read"}, 5)
	if err := d.SetStep(3); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	accepted := mustAccept(t, d, delegation.ID, "bob")
	if accepted.State != impl.DelegationActive || accepted.AcceptedStep != 3 {
		t.Fatalf("accepted = %+v, want active at step 3", accepted)
	}
	decision, err := d.Check("alice", "bob", "read")
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !decision.Effective || decision.DelegationID != delegation.ID || decision.State != impl.DelegationActive {
		t.Fatalf("decision = %+v, want effective on the accepted delegation", decision)
	}
}

func TestPendingDelegationHasNoEffect(t *testing.T) {
	d := newDelegations(0, 0)
	mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	decision, err := d.Check("alice", "bob", "read")
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if decision.Effective {
		t.Fatalf("decision = %+v, want no effect before acceptance", decision)
	}
}

func TestCheckKeepsScopesSeparate(t *testing.T) {
	d := newDelegations(0, 0)
	delegation := mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	mustAccept(t, d, delegation.ID, "bob")
	readDecision, err := d.Check("alice", "bob", "read")
	if err != nil || !readDecision.Effective {
		t.Fatalf("read decision = %+v/%v, want effective", readDecision, err)
	}
	writeDecision, err := d.Check("alice", "bob", "write")
	if err != nil {
		t.Fatalf("write check failed: %v", err)
	}
	if writeDecision.Effective {
		t.Fatalf("write decision = %+v, want no effect outside the granted scope", writeDecision)
	}
}

func TestRejectClosesPendingProposal(t *testing.T) {
	d := newDelegations(0, 0)
	delegation := mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	rejected, err := d.Reject(delegation.ID, "bob")
	if err != nil {
		t.Fatalf("Reject failed: %v", err)
	}
	if rejected.State != impl.DelegationRejected {
		t.Fatalf("rejected = %+v, want the rejected state", rejected)
	}
	decision, err := d.Check("alice", "bob", "read")
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if decision.Effective {
		t.Fatalf("decision = %+v, want no effect after rejection", decision)
	}
	if _, err := d.Accept(delegation.ID, "bob"); !errors.Is(err, impl.ErrNotPending) {
		t.Fatalf("accept after reject error = %v, want ErrNotPending", err)
	}
}

func TestRevokeByEitherPartyTerminates(t *testing.T) {
	d := newDelegations(0, 0)
	delegation := mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	mustAccept(t, d, delegation.ID, "bob")
	revoked, err := d.Revoke(delegation.ID, "alice")
	if err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if revoked.State != impl.DelegationRevoked || revoked.RevokedBy != "alice" {
		t.Fatalf("revoked = %+v, want revoked by alice", revoked)
	}
	decision, err := d.Check("alice", "bob", "read")
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if decision.Effective {
		t.Fatalf("decision = %+v, want no effect after revocation", decision)
	}
	if _, err := d.Revoke(delegation.ID, "bob"); !errors.Is(err, impl.ErrDelegationClosed) {
		t.Fatalf("second revoke error = %v, want ErrDelegationClosed", err)
	}
	other := mustPropose(t, d, "carol", "dave", []string{"read"}, 10)
	if _, err := d.Revoke(other.ID, "alice"); !errors.Is(err, impl.ErrNotParty) {
		t.Fatalf("stranger revoke error = %v, want ErrNotParty", err)
	}
}

func TestLookupAndStatsTrackStates(t *testing.T) {
	d := newDelegations(0, 0)
	pending := mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	accepted := mustPropose(t, d, "carol", "dave", []string{"read"}, 10)
	mustAccept(t, d, accepted.ID, "dave")
	rejected := mustPropose(t, d, "erin", "frank", []string{"read"}, 10)
	if _, err := d.Reject(rejected.ID, "frank"); err != nil {
		t.Fatalf("Reject failed: %v", err)
	}
	stored, ok := d.Lookup(pending.ID)
	if !ok || stored.State != impl.DelegationPending {
		t.Fatalf("pending lookup = %+v/%v, want pending", stored, ok)
	}
	stored, ok = d.Lookup(accepted.ID)
	if !ok || stored.State != impl.DelegationActive {
		t.Fatalf("accepted lookup = %+v/%v, want active", stored, ok)
	}
	want := impl.DelegationStats{Records: 3, Pending: 1, Active: 1, Rejected: 1}
	if stats := d.Stats(); stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestSnapshotRestorePreservesDelegations(t *testing.T) {
	d := newDelegations(0, 0)
	if err := d.SetStep(5); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	pending := mustPropose(t, d, "alice", "bob", []string{"read"}, 9)
	accepted := mustPropose(t, d, "carol", "dave", []string{"read"}, 9)
	mustAccept(t, d, accepted.ID, "dave")
	data, err := d.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDelegations(2, 2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != d.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), d.Stats())
	}
	if err := restored.SetStep(4); !errors.Is(err, impl.ErrStepRegression) {
		t.Fatalf("step after restore error = %v, want ErrStepRegression", err)
	}
	stored, ok := restored.Lookup(pending.ID)
	if !ok || stored.State != impl.DelegationPending {
		t.Fatalf("restored pending = %+v/%v, want pending", stored, ok)
	}
	decision, err := restored.Check("carol", "dave", "read")
	if err != nil || !decision.Effective {
		t.Fatalf("restored decision = %+v/%v, want effective", decision, err)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	d := newDelegations(0, 0)
	delegation := mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	if err := d.Restore([]byte("not-a-delegation-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := d.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	stored, ok := d.Lookup(delegation.ID)
	if !ok || stored.State != impl.DelegationPending {
		t.Fatalf("stored = %+v/%v, want the pending record untouched", stored, ok)
	}
}

func TestConcurrentAcceptActivatesOnce(t *testing.T) {
	const workers = 16
	d := newDelegations(0, 0)
	delegation := mustPropose(t, d, "alice", "bob", []string{"read"}, 10)
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := d.Accept(delegation.ID, "bob")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrNotPending):
		default:
			t.Fatalf("concurrent accept error = %v, want ErrNotPending", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful acceptances = %d, want 1", successes)
	}
	if stats := d.Stats(); stats.Active != 1 {
		t.Fatalf("active records = %d, want 1", stats.Active)
	}
}
