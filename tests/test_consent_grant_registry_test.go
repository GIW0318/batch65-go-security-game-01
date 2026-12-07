package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-other-01"
)

func consentConfig() impl.ConsentConfig {
	return impl.ConsentConfig{MaxGrantsPerSubject: 4, MaxPurposesPerGrant: 4, MaxLinkDepth: 4}
}

func mustGrant(t *testing.T, r *impl.ConsentGrantRegistry, subject string, purposes ...string) impl.ConsentGrant {
	t.Helper()
	grant, err := r.Grant(subject, purposes, "issuer-1")
	if err != nil {
		t.Fatalf("Grant(%q, %v) error = %v, want nil", subject, purposes, err)
	}
	return grant
}

func mustConsume(t *testing.T, r *impl.ConsentGrantRegistry, grantID, purpose, useID string) impl.PurposeUse {
	t.Helper()
	use, err := r.Consume(grantID, purpose, useID)
	if err != nil {
		t.Fatalf("Consume(%q, %q, %q) error = %v, want nil", grantID, purpose, useID, err)
	}
	return use
}

func TestGrantBindsSubjectPurposesAndVersion(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	grant, err := r.Grant("subject-1", []string{"export", "audit"}, "issuer-1")
	if err != nil {
		t.Fatalf("Grant error = %v, want nil", err)
	}
	if grant.GrantID == "" || grant.Subject != "subject-1" || grant.Issuer != "issuer-1" {
		t.Fatalf("grant = %+v, want a bound identifier, subject and issuer", grant)
	}
	if grant.Version != 1 || grant.State != "active" || grant.Consumed != 0 {
		t.Fatalf("grant = %+v, want version 1, active and zero consumption", grant)
	}
	if !reflect.DeepEqual(grant.Purposes, []string{"audit", "export"}) {
		t.Fatalf("purposes = %v, want dictionary order", grant.Purposes)
	}
	second := mustGrant(t, r, "subject-1", "audit")
	if second.Version != 2 || second.GrantID == grant.GrantID {
		t.Fatalf("second grant = %+v, want version 2 with a new identifier", second)
	}
	other := mustGrant(t, r, "subject-2", "audit")
	if other.Version != 1 {
		t.Fatalf("other subject grant version = %d, want 1", other.Version)
	}
	stats := r.Stats()
	if stats.Subjects != 2 || stats.Grants != 3 || stats.Active != 3 {
		t.Fatalf("stats = %+v, want two subjects and three active grants", stats)
	}
}

func TestGrantRejectsBadInput(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	if _, err := r.Grant("", []string{"audit"}, "issuer-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Grant("subject-1", []string{"audit"}, ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank issuer error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Grant("subject-1", []string{"audit", ""}, "issuer-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank purpose error = %v, want ErrInvalidRequest", err)
	}
	deduped, err := r.Grant("subject-1", []string{"audit", "audit", "export"}, "issuer-1")
	if err != nil {
		t.Fatalf("dedup Grant error = %v, want nil", err)
	}
	if !reflect.DeepEqual(deduped.Purposes, []string{"audit", "export"}) {
		t.Fatalf("deduped purposes = %v, want audit and export once", deduped.Purposes)
	}
}

func TestGrantBudgetPerSubject(t *testing.T) {
	cfg := consentConfig()
	cfg.MaxGrantsPerSubject = 2
	r := impl.NewConsentGrantRegistry(cfg)
	mustGrant(t, r, "subject-1", "audit")
	mustGrant(t, r, "subject-1", "export")
	if _, err := r.Grant("subject-1", []string{"billing"}, "issuer-1"); !errors.Is(err, impl.ErrGrantBudget) {
		t.Fatalf("grant over budget error = %v, want ErrGrantBudget", err)
	}
	if got := len(r.GrantsOf("subject-1")); got != 2 {
		t.Fatalf("GrantsOf length = %d, want 2", got)
	}
}

func TestPurposeBudget(t *testing.T) {
	cfg := consentConfig()
	cfg.MaxPurposesPerGrant = 2
	r := impl.NewConsentGrantRegistry(cfg)
	if _, err := r.Grant("subject-1", []string{"audit", "export", "billing"}, "issuer-1"); !errors.Is(err, impl.ErrPurposeBudget) {
		t.Fatalf("purpose over budget error = %v, want ErrPurposeBudget", err)
	}
	if stats := r.Stats(); stats.Grants != 0 {
		t.Fatalf("stats after rejected grant = %+v, want no grant", stats)
	}
}

func TestConsumeWithinPurposes(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	grant := mustGrant(t, r, "subject-1", "audit", "export")
	use := mustConsume(t, r, grant.GrantID, "audit", "use-1")
	if use.UseID != "use-1" || use.GrantID != grant.GrantID || use.Purpose != "audit" {
		t.Fatalf("use = %+v, want use-1 bound to the grant and audit", use)
	}
	if use.State != "active" || use.Depth != 0 {
		t.Fatalf("use = %+v, want an active root use", use)
	}
	again := mustConsume(t, r, grant.GrantID, "audit", "use-1")
	if again != use {
		t.Fatalf("repeated consume = %+v, want the first use %+v", again, use)
	}
	stored, ok := r.GrantByID(grant.GrantID)
	if !ok || stored.Consumed != 1 {
		t.Fatalf("stored grant = %+v/%v, want one consumption", stored, ok)
	}
	if stats := r.Stats(); stats.Uses != 1 {
		t.Fatalf("stats = %+v, want one use", stats)
	}
}

func TestConsumeOutsidePurposesRejected(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	grant := mustGrant(t, r, "subject-1", "audit")
	if _, err := r.Consume(grant.GrantID, "billing", "use-9"); !errors.Is(err, impl.ErrPurposeNotGranted) {
		t.Fatalf("outside purpose error = %v, want ErrPurposeNotGranted", err)
	}
	stored, _ := r.GrantByID(grant.GrantID)
	if stored.Consumed != 0 {
		t.Fatalf("consumption after rejected purpose = %d, want 0", stored.Consumed)
	}
	if _, ok := r.UseByID("use-9"); ok {
		t.Fatal("rejected purpose produced a downstream use")
	}
	mustConsume(t, r, grant.GrantID, "audit", "use-1")
}

func TestConsumeUnknownOrRevoked(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	if _, err := r.Consume("grant-ghost", "audit", "use-1"); !errors.Is(err, impl.ErrGrantNotFound) {
		t.Fatalf("unknown grant error = %v, want ErrGrantNotFound", err)
	}
	grant := mustGrant(t, r, "subject-1", "audit")
	if count, err := r.Revoke("subject-1", []string{"audit"}); err != nil || count != 1 {
		t.Fatalf("Revoke = %d/%v, want one revoked grant", count, err)
	}
	if _, err := r.Consume(grant.GrantID, "audit", "use-2"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("revoked grant error = %v, want ErrGrantRevoked", err)
	}
}

func TestRegrantAfterRevokeUsesHigherVersion(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	first := mustGrant(t, r, "subject-1", "audit")
	if count, err := r.Revoke("subject-1", []string{"audit"}); err != nil || count != 1 {
		t.Fatalf("Revoke = %d/%v, want one revoked grant", count, err)
	}
	second := mustGrant(t, r, "subject-1", "audit")
	if second.Version != 2 || second.GrantID == first.GrantID {
		t.Fatalf("regrant = %+v, want version 2 with a new identifier", second)
	}
	stored, ok := r.GrantByID(first.GrantID)
	if !ok || stored.State != "revoked" {
		t.Fatalf("old grant = %+v/%v, want it revoked", stored, ok)
	}
	if _, err := r.Consume(first.GrantID, "audit", "use-1"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("consume old grant error = %v, want ErrGrantRevoked", err)
	}
	use := mustConsume(t, r, second.GrantID, "audit", "use-2")
	if use.State != "active" {
		t.Fatalf("new grant use = %+v, want an active use", use)
	}
}

func TestRevokeCascadesDownstream(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	first := mustGrant(t, r, "subject-1", "audit")
	mustConsume(t, r, first.GrantID, "audit", "use-1")
	second := mustGrant(t, r, "subject-1", "export")
	mustConsume(t, r, second.GrantID, "export", "use-2")
	if err := r.Link("use-2", "use-1"); err != nil {
		t.Fatalf("Link error = %v, want nil", err)
	}
	supported, ok := r.UseByID("use-2")
	if !ok || supported.Depth != 1 {
		t.Fatalf("supported use = %+v/%v, want depth 1", supported, ok)
	}
	count, err := r.Revoke("subject-1", []string{"audit"})
	if err != nil || count != 1 {
		t.Fatalf("Revoke = %d/%v, want one revoked grant", count, err)
	}
	firstUse, _ := r.UseByID("use-1")
	secondUse, _ := r.UseByID("use-2")
	if firstUse.State != "invalid" || secondUse.State != "invalid" {
		t.Fatalf("use states = %q/%q, want both invalid", firstUse.State, secondUse.State)
	}
	if grant, _ := r.GrantByID(second.GrantID); grant.State != "active" {
		t.Fatalf("second grant state = %q, want active", grant.State)
	}
	stats := r.Stats()
	if stats.InvalidUses != 2 || stats.Revocations != 1 {
		t.Fatalf("stats = %+v, want two invalid uses and one revocation", stats)
	}
}

func TestRevokeIdempotent(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	mustGrant(t, r, "subject-1", "audit")
	second := mustGrant(t, r, "subject-1", "export")
	if count, err := r.Revoke("subject-1", []string{"audit"}); err != nil || count != 1 {
		t.Fatalf("first Revoke = %d/%v, want one revoked grant", count, err)
	}
	if count, err := r.Revoke("subject-1", []string{"audit"}); err != nil || count != 0 {
		t.Fatalf("repeated Revoke = %d/%v, want zero", count, err)
	}
	if grant, _ := r.GrantByID(second.GrantID); grant.State != "active" {
		t.Fatalf("second grant state = %q, want active", grant.State)
	}
	if count, err := r.Revoke("subject-1", []string{"export"}); err != nil || count != 1 {
		t.Fatalf("second purpose Revoke = %d/%v, want one revoked grant", count, err)
	}
	if stats := r.Stats(); stats.Revocations != 2 {
		t.Fatalf("stats = %+v, want two revocation records", stats)
	}
}

func TestLinkDepthBudget(t *testing.T) {
	cfg := consentConfig()
	cfg.MaxLinkDepth = 1
	r := impl.NewConsentGrantRegistry(cfg)
	for index, purpose := range []string{"audit", "export", "billing"} {
		grant := mustGrant(t, r, "subject-1", purpose)
		mustConsume(t, r, grant.GrantID, purpose, fmt.Sprintf("use-%d", index+1))
	}
	if err := r.Link("use-2", "use-1"); err != nil {
		t.Fatalf("Link depth 1 error = %v, want nil", err)
	}
	if err := r.Link("use-3", "use-2"); !errors.Is(err, impl.ErrLinkDepth) {
		t.Fatalf("Link depth 2 error = %v, want ErrLinkDepth", err)
	}
}

func TestLinkRejectsUnknownAndCycle(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	grant := mustGrant(t, r, "subject-1", "audit")
	mustConsume(t, r, grant.GrantID, "audit", "use-1")
	if err := r.Link("use-ghost", "use-1"); !errors.Is(err, impl.ErrUseNotFound) {
		t.Fatalf("unknown child error = %v, want ErrUseNotFound", err)
	}
	if err := r.Link("use-1", "use-ghost"); !errors.Is(err, impl.ErrUseNotFound) {
		t.Fatalf("unknown parent error = %v, want ErrUseNotFound", err)
	}
	if err := r.Link("use-1", "use-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self support error = %v, want ErrInvalidRequest", err)
	}
}

func TestConcurrentConsumeSameUse(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	grant := mustGrant(t, r, "subject-1", "audit")
	const workers = 16
	var wg sync.WaitGroup
	uses := make(chan impl.PurposeUse, workers)
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			use, err := r.Consume(grant.GrantID, "audit", "use-1")
			if err != nil {
				failures <- err
				return
			}
			uses <- use
		}()
	}
	wg.Wait()
	close(failures)
	close(uses)
	for err := range failures {
		t.Fatalf("concurrent Consume error = %v, want nil", err)
	}
	count := 0
	for use := range uses {
		count++
		if use.UseID != "use-1" || use.State != "active" {
			t.Fatalf("concurrent use = %+v, want use-1 active", use)
		}
	}
	if count != workers {
		t.Fatalf("successful consumes = %d, want %d", count, workers)
	}
	if stats := r.Stats(); stats.Uses != 1 {
		t.Fatalf("stats = %+v, want exactly one use", stats)
	}
	if stored, _ := r.GrantByID(grant.GrantID); stored.Consumed != 1 {
		t.Fatalf("grant consumption = %d, want 1", stored.Consumed)
	}
}

func TestSnapshotRestorePreservesRevocations(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	grant := mustGrant(t, r, "subject-1", "audit")
	mustConsume(t, r, grant.GrantID, "audit", "use-1")
	if count, err := r.Revoke("subject-1", []string{"audit"}); err != nil || count != 1 {
		t.Fatalf("Revoke = %d/%v, want one revoked grant", count, err)
	}
	before := r.Stats()
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	restored := impl.NewConsentGrantRegistry(consentConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}
	if stored, ok := restored.GrantByID(grant.GrantID); !ok || stored.State != "revoked" {
		t.Fatalf("restored grant = %+v/%v, want it revoked", stored, ok)
	}
	if _, err := restored.Consume(grant.GrantID, "audit", "use-2"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("consume after restore error = %v, want ErrGrantRevoked", err)
	}
	next := mustGrant(t, restored, "subject-1", "audit")
	if next.Version != 2 {
		t.Fatalf("regrant after restore version = %d, want 2", next.Version)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	r := impl.NewConsentGrantRegistry(consentConfig())
	grant := mustGrant(t, r, "subject-1", "audit")
	mustConsume(t, r, grant.GrantID, "audit", "use-1")
	before := r.Stats()
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(nil) error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore([]byte("junk-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(junk) error = %v, want ErrBadSnapshot", err)
	}
	if r.Stats() != before {
		t.Fatalf("stats after failed restore = %+v, want %+v", r.Stats(), before)
	}
	mustConsume(t, r, grant.GrantID, "audit", "use-2")
}
