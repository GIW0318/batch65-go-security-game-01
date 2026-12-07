package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-10"
)

const issuerEndpoint = "https://issuer.example/jwks"

func newIssuers(maxIssuers, maxKeys int) *impl.IssuerKeyFirstUse {
	return impl.NewIssuerKeyFirstUse(impl.IssuerConfig{MaxIssuers: maxIssuers, MaxKeysPerIssuer: maxKeys})
}

func mustFirstUse(t *testing.T, r *impl.IssuerKeyFirstUse, issuerID string, fingerprints ...string) impl.PinRecord {
	t.Helper()
	record, err := r.FirstUse(issuerID, issuerEndpoint, fingerprints)
	if err != nil {
		t.Fatalf("FirstUse(%q, %v) failed: %v", issuerID, fingerprints, err)
	}
	return record
}

func mustAnnounce(t *testing.T, r *impl.IssuerKeyFirstUse, issuerID, signedWith string, until int64, fingerprints ...string) impl.RotationRecord {
	t.Helper()
	record, err := r.AnnounceRotation(issuerID, issuerEndpoint, signedWith, fingerprints, until)
	if err != nil {
		t.Fatalf("AnnounceRotation(%q, %q, %v, %d) failed: %v", issuerID, signedWith, fingerprints, until, err)
	}
	return record
}

func mustVerify(t *testing.T, r *impl.IssuerKeyFirstUse, issuerID, fingerprint string) impl.VerifyDecision {
	t.Helper()
	decision, err := r.Verify(issuerID, issuerEndpoint, fingerprint)
	if err != nil {
		t.Fatalf("Verify(%q, %q) failed: %v", issuerID, fingerprint, err)
	}
	if !decision.Allowed {
		t.Fatalf("Verify(%q, %q) denied: %+v", issuerID, fingerprint, decision)
	}
	return decision
}

func TestFirstUsePinsAllPresentedFingerprints(t *testing.T) {
	r := newIssuers(4, 8)
	record := mustFirstUse(t, r, "issuer-a", "fp-2", "fp-1")
	if record.IssuerID != "issuer-a" || record.Generation != 1 || record.PinnedStep != 0 {
		t.Fatalf("pin record = %+v, want issuer-a generation 1 at step 0", record)
	}
	if !reflect.DeepEqual(record.Fingerprints, []string{"fp-1", "fp-2"}) {
		t.Fatalf("pinned fingerprints = %v, want both sorted", record.Fingerprints)
	}
	if len(record.Retired) != 0 {
		t.Fatalf("retired fingerprints = %v, want none", record.Retired)
	}
	info, ok := r.PinInfo("issuer-a")
	if !ok || !reflect.DeepEqual(info.Fingerprints, []string{"fp-1", "fp-2"}) || info.Generation != 1 {
		t.Fatalf("PinInfo = %+v/%v, want the pinned set", info, ok)
	}
	stats := r.Stats()
	if stats.Issuers != 1 || stats.PinnedKeys != 2 || stats.Rotations != 0 || stats.CurrentStep != 0 {
		t.Fatalf("stats = %+v, want one issuer with two keys", stats)
	}
}

func TestFirstUseValidatesInput(t *testing.T) {
	r := newIssuers(4, 8)
	if _, err := r.FirstUse("", issuerEndpoint, []string{"fp-1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank issuer error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.FirstUse("issuer-a", " ", []string{"fp-1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank endpoint error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.FirstUse("issuer-a", issuerEndpoint, nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty fingerprints error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.FirstUse("issuer-a", issuerEndpoint, []string{" "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank fingerprint error = %v, want ErrInvalidRequest", err)
	}
	if stats := r.Stats(); stats.Issuers != 0 || stats.PinnedKeys != 0 {
		t.Fatalf("stats after rejected first use = %+v, want an empty registry", stats)
	}
}

func TestFirstUseRepeatKeepsPinning(t *testing.T) {
	r := newIssuers(4, 8)
	first := mustFirstUse(t, r, "issuer-a", "fp-1", "fp-2")
	if err := r.SetStep(5); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	second := mustFirstUse(t, r, "issuer-a", "fp-1", "fp-2")
	if second.Generation != first.Generation || second.PinnedStep != first.PinnedStep {
		t.Fatalf("second pin = %+v, want generation %d pinned at step %d", second, first.Generation, first.PinnedStep)
	}
	if !reflect.DeepEqual(second.Fingerprints, first.Fingerprints) {
		t.Fatalf("second pin fingerprints = %v, want %v", second.Fingerprints, first.Fingerprints)
	}
	stats := r.Stats()
	if stats.PinnedKeys != 2 || stats.Rotations != 0 || stats.CurrentStep != 5 {
		t.Fatalf("stats after repeat = %+v, want two keys and no rotation", stats)
	}
}

func TestVerifyAcceptsActivePinnedKey(t *testing.T) {
	r := newIssuers(4, 8)
	mustFirstUse(t, r, "issuer-a", "fp-1", "fp-2")
	first := mustVerify(t, r, "issuer-a", "fp-1")
	if !first.Allowed || first.RetiresAtStep != 0 || first.Generation != 1 {
		t.Fatalf("first decision = %+v, want an active key of generation 1", first)
	}
	second := mustVerify(t, r, "issuer-a", "fp-2")
	if !second.Allowed || second.Fingerprint != "fp-2" {
		t.Fatalf("second decision = %+v, want fp-2 allowed", second)
	}
	if stats := r.Stats(); stats.Verifications != 2 || stats.VerifyRejects != 0 {
		t.Fatalf("stats = %+v, want two verifications", stats)
	}
}

func TestVerifyRejectsUnknownIssuerAndKey(t *testing.T) {
	r := newIssuers(4, 8)
	if _, err := r.Verify("issuer-ghost", issuerEndpoint, "fp-1"); !errors.Is(err, impl.ErrIssuerUnknown) {
		t.Fatalf("unknown issuer error = %v, want ErrIssuerUnknown", err)
	}
	mustFirstUse(t, r, "issuer-a", "fp-1")
	if _, err := r.Verify("issuer-a", issuerEndpoint, "fp-ghost"); !errors.Is(err, impl.ErrKeyNotPinned) {
		t.Fatalf("unknown key error = %v, want ErrKeyNotPinned", err)
	}
	stats := r.Stats()
	if stats.VerifyRejects != 2 || stats.Verifications != 0 {
		t.Fatalf("stats = %+v, want two rejections and no verification", stats)
	}
}

func TestAnnounceRotationAddsKeysDuringOverlap(t *testing.T) {
	r := newIssuers(4, 8)
	mustFirstUse(t, r, "issuer-a", "fp-1")
	rotation := mustAnnounce(t, r, "issuer-a", "fp-1", 10, "fp-2")
	if rotation.Sequence != 1 || rotation.IssuerID != "issuer-a" || rotation.SignedWith != "fp-1" {
		t.Fatalf("rotation = %+v, want sequence 1 signed with fp-1", rotation)
	}
	if rotation.OverlapUntilStep != 10 || rotation.AnnouncedStep != 0 {
		t.Fatalf("rotation steps = %+v, want overlap until 10 announced at 0", rotation)
	}
	info, ok := r.PinInfo("issuer-a")
	if !ok || info.Generation != 2 || !reflect.DeepEqual(info.Fingerprints, []string{"fp-1", "fp-2"}) {
		t.Fatalf("PinInfo after rotation = %+v/%v, want generation 2 with both keys", info, ok)
	}
	old := mustVerify(t, r, "issuer-a", "fp-1")
	if old.RetiresAtStep != 11 {
		t.Fatalf("old key retires at = %d, want 11", old.RetiresAtStep)
	}
	fresh := mustVerify(t, r, "issuer-a", "fp-2")
	if fresh.RetiresAtStep != 0 {
		t.Fatalf("new key retires at = %d, want 0", fresh.RetiresAtStep)
	}
	active, err := r.ActiveFingerprints("issuer-a")
	if err != nil || !reflect.DeepEqual(active, []string{"fp-1", "fp-2"}) {
		t.Fatalf("ActiveFingerprints = %v/%v, want both keys", active, err)
	}
}

func TestAnnounceRotationValidation(t *testing.T) {
	r := newIssuers(4, 8)
	if _, err := r.AnnounceRotation("issuer-ghost", issuerEndpoint, "fp-1", []string{"fp-2"}, 10); !errors.Is(err, impl.ErrIssuerUnknown) {
		t.Fatalf("unknown issuer error = %v, want ErrIssuerUnknown", err)
	}
	mustFirstUse(t, r, "issuer-a", "fp-1")
	if _, err := r.AnnounceRotation("issuer-a", issuerEndpoint, "fp-ghost", []string{"fp-2"}, 10); !errors.Is(err, impl.ErrSignatureNotPinned) {
		t.Fatalf("unpinned signer error = %v, want ErrSignatureNotPinned", err)
	}
	if _, err := r.AnnounceRotation("issuer-a", issuerEndpoint, "fp-1", nil, 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty fingerprints error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.AnnounceRotation("issuer-a", issuerEndpoint, "fp-1", []string{"fp-2"}, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("past overlap error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.AnnounceRotation("issuer-a", issuerEndpoint, "fp-1", []string{"fp-1"}, 10); !errors.Is(err, impl.ErrKeyAlreadyPinned) {
		t.Fatalf("already pinned key error = %v, want ErrKeyAlreadyPinned", err)
	}
	if stats := r.Stats(); stats.Rotations != 0 || stats.PinnedKeys != 1 {
		t.Fatalf("stats after rejected announcements = %+v, want no rotation", stats)
	}
}

func TestRetiredKeyRejectedAfterOverlap(t *testing.T) {
	r := newIssuers(4, 8)
	mustFirstUse(t, r, "issuer-a", "fp-1")
	mustAnnounce(t, r, "issuer-a", "fp-1", 10, "fp-2")
	if err := r.SetStep(11); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	if _, err := r.Verify("issuer-a", issuerEndpoint, "fp-1"); !errors.Is(err, impl.ErrKeyRetired) {
		t.Fatalf("retired key error = %v, want ErrKeyRetired", err)
	}
	mustVerify(t, r, "issuer-a", "fp-2")
	active, err := r.ActiveFingerprints("issuer-a")
	if err != nil || !reflect.DeepEqual(active, []string{"fp-2"}) {
		t.Fatalf("ActiveFingerprints = %v/%v, want [fp-2]", active, err)
	}
	info, ok := r.PinInfo("issuer-a")
	if !ok || !reflect.DeepEqual(info.Retired, []string{"fp-1"}) {
		t.Fatalf("PinInfo retired = %v/%v, want [fp-1]", info.Retired, ok)
	}
	if stats := r.Stats(); stats.RetiredKeys != 1 {
		t.Fatalf("retired counter = %d, want 1", stats.RetiredKeys)
	}
}

func TestRetiredKeyCannotBeReannounced(t *testing.T) {
	r := newIssuers(4, 8)
	mustFirstUse(t, r, "issuer-a", "fp-1")
	mustAnnounce(t, r, "issuer-a", "fp-1", 10, "fp-2")
	if err := r.SetStep(11); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	if _, err := r.AnnounceRotation("issuer-a", issuerEndpoint, "fp-2", []string{"fp-1"}, 20); !errors.Is(err, impl.ErrKeyAlreadyPinned) {
		t.Fatalf("re-announce error = %v, want ErrKeyAlreadyPinned", err)
	}
	if _, err := r.Verify("issuer-a", issuerEndpoint, "fp-1"); !errors.Is(err, impl.ErrKeyRetired) {
		t.Fatalf("retired key after re-announce error = %v, want ErrKeyRetired", err)
	}
	if info, ok := r.PinInfo("issuer-a"); !ok || len(info.Retired) != 1 {
		t.Fatalf("PinInfo after re-announce = %+v/%v, want one retired key", info, ok)
	}
}

func TestRotationsListed(t *testing.T) {
	r := newIssuers(4, 8)
	mustFirstUse(t, r, "issuer-a", "fp-1")
	mustAnnounce(t, r, "issuer-a", "fp-1", 10, "fp-2")
	mustAnnounce(t, r, "issuer-a", "fp-2", 20, "fp-3")
	rotations, err := r.Rotations("issuer-a")
	if err != nil || len(rotations) != 2 {
		t.Fatalf("Rotations = %+v/%v, want two records", rotations, err)
	}
	if rotations[0].Sequence != 1 || rotations[1].Sequence != 2 {
		t.Fatalf("rotation order = %+v, want sequences 1 and 2", rotations)
	}
	if !reflect.DeepEqual(rotations[1].NewFingerprints, []string{"fp-3"}) || rotations[1].SignedWith != "fp-2" {
		t.Fatalf("second rotation = %+v, want fp-3 signed with fp-2", rotations[1])
	}
	info, ok := r.PinInfo("issuer-a")
	if !ok || info.Generation != 3 || !reflect.DeepEqual(info.Fingerprints, []string{"fp-1", "fp-2", "fp-3"}) {
		t.Fatalf("PinInfo = %+v/%v, want generation 3 with three keys", info, ok)
	}
	active, err := r.ActiveFingerprints("issuer-a")
	if err != nil || !reflect.DeepEqual(active, []string{"fp-1", "fp-2", "fp-3"}) {
		t.Fatalf("ActiveFingerprints = %v/%v, want all three keys", active, err)
	}
}

func TestActiveFingerprintsUnknownIssuer(t *testing.T) {
	r := newIssuers(4, 8)
	if _, err := r.ActiveFingerprints("issuer-ghost"); !errors.Is(err, impl.ErrIssuerUnknown) {
		t.Fatalf("active fingerprints error = %v, want ErrIssuerUnknown", err)
	}
	if _, ok := r.PinInfo("issuer-ghost"); ok {
		t.Fatal("PinInfo reported an unknown issuer")
	}
	if _, err := r.Rotations("issuer-ghost"); !errors.Is(err, impl.ErrIssuerUnknown) {
		t.Fatalf("rotations error = %v, want ErrIssuerUnknown", err)
	}
}

func TestIssuerAndKeyBudgets(t *testing.T) {
	r := newIssuers(1, 2)
	mustFirstUse(t, r, "issuer-a", "fp-1")
	if _, err := r.FirstUse("issuer-b", issuerEndpoint, []string{"fp-9"}); !errors.Is(err, impl.ErrIssuerBudget) {
		t.Fatalf("issuer over budget error = %v, want ErrIssuerBudget", err)
	}
	mustAnnounce(t, r, "issuer-a", "fp-1", 10, "fp-2")
	if _, err := r.AnnounceRotation("issuer-a", issuerEndpoint, "fp-2", []string{"fp-3"}, 20); !errors.Is(err, impl.ErrKeyBudget) {
		t.Fatalf("key over budget error = %v, want ErrKeyBudget", err)
	}
	if stats := r.Stats(); stats.Issuers != 1 || stats.PinnedKeys != 2 || stats.Rotations != 1 {
		t.Fatalf("stats at budget = %+v, want one issuer with two keys", stats)
	}
}

func TestSnapshotRestorePreservesPinning(t *testing.T) {
	r := newIssuers(4, 8)
	mustFirstUse(t, r, "issuer-a", "fp-1")
	mustAnnounce(t, r, "issuer-a", "fp-1", 10, "fp-2")
	if err := r.SetStep(5); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newIssuers(4, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.CurrentStep() != 5 {
		t.Fatalf("restored step = %d, want 5", restored.CurrentStep())
	}
	old := mustVerify(t, restored, "issuer-a", "fp-1")
	if old.RetiresAtStep != 11 {
		t.Fatalf("restored retire step = %d, want 11", old.RetiresAtStep)
	}
	if err := restored.SetStep(11); err != nil {
		t.Fatalf("SetStep failed: %v", err)
	}
	if _, err := restored.Verify("issuer-a", issuerEndpoint, "fp-1"); !errors.Is(err, impl.ErrKeyRetired) {
		t.Fatalf("retired key after restore error = %v, want ErrKeyRetired", err)
	}
	rotation := mustAnnounce(t, restored, "issuer-a", "fp-2", 20, "fp-3")
	if rotation.Sequence != 2 {
		t.Fatalf("rotation sequence after restore = %d, want 2", rotation.Sequence)
	}
	if info, ok := restored.PinInfo("issuer-a"); !ok || info.Generation != 3 {
		t.Fatalf("generation after restore = %+v/%v, want 3", info, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newIssuers(4, 8)
	mustFirstUse(t, r, "issuer-a", "fp-1")
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("malformed restore error = %v, want ErrSnapshotInvalid", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrSnapshotInvalid) {
		t.Fatalf("nil restore error = %v, want ErrSnapshotInvalid", err)
	}
	mustVerify(t, r, "issuer-a", "fp-1")
	stats := r.Stats()
	if stats.Issuers != 1 || stats.PinnedKeys != 1 {
		t.Fatalf("stats after bad restore = %+v, want the original pin", stats)
	}
	if info, ok := r.PinInfo("issuer-a"); !ok || info.Generation != 1 {
		t.Fatalf("PinInfo after bad restore = %+v/%v, want generation 1", info, ok)
	}
}

func TestConcurrentFirstUsePinsOnce(t *testing.T) {
	r := newIssuers(4, 8)
	const workers = 16
	var wg sync.WaitGroup
	records := make(chan impl.PinRecord, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			record, err := r.FirstUse("issuer-a", issuerEndpoint, []string{"fp-1", "fp-2"})
			if err != nil {
				errs <- err
				return
			}
			records <- record
		}()
	}
	wg.Wait()
	close(errs)
	close(records)
	for err := range errs {
		t.Fatalf("concurrent first use error = %v, want nil", err)
	}
	var want []string
	count := 0
	for record := range records {
		count++
		if record.Generation != 1 || record.PinnedStep != 0 {
			t.Fatalf("concurrent pin = %+v, want generation 1 at step 0", record)
		}
		if want == nil {
			want = record.Fingerprints
		}
		if !reflect.DeepEqual(record.Fingerprints, want) {
			t.Fatalf("pinned sets diverged: %v vs %v", record.Fingerprints, want)
		}
	}
	if count != workers {
		t.Fatalf("pinned records = %d, want %d", count, workers)
	}
	stats := r.Stats()
	if stats.Issuers != 1 || stats.PinnedKeys != 2 || stats.Rotations != 0 {
		t.Fatalf("stats after concurrent first use = %+v, want one issuer with two keys", stats)
	}
}
