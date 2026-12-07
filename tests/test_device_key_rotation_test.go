package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-auth-20"
)

func newDeviceKeys(overlap, budget int) *impl.DeviceKeyRotation {
	return impl.NewDeviceKeyRotation(impl.DeviceKeyConfig{
		OverlapSteps:            overlap,
		MaxGenerationsPerDevice: budget,
	})
}

func mustBind(t *testing.T, r *impl.DeviceKeyRotation, deviceID, publicKey string) impl.KeyGeneration {
	t.Helper()
	generation, err := r.BindDevice(deviceID, publicKey)
	if err != nil {
		t.Fatalf("BindDevice(%q) failed: %v", deviceID, err)
	}
	return generation
}

func mustRotate(t *testing.T, r *impl.DeviceKeyRotation, deviceID, newPublicKey string) impl.KeyGeneration {
	t.Helper()
	proof, err := r.RotationProof(deviceID, newPublicKey)
	if err != nil {
		t.Fatalf("RotationProof(%q) failed: %v", deviceID, err)
	}
	generation, err := r.BeginRotation(deviceID, newPublicKey, proof)
	if err != nil {
		t.Fatalf("BeginRotation(%q) failed: %v", deviceID, err)
	}
	return generation
}

func mustConfirm(t *testing.T, r *impl.DeviceKeyRotation, deviceID, challenge string) impl.KeyGeneration {
	t.Helper()
	proof, err := r.ConfirmationProof(deviceID, challenge)
	if err != nil {
		t.Fatalf("ConfirmationProof(%q) failed: %v", deviceID, err)
	}
	generation, err := r.ConfirmGeneration(deviceID, challenge, proof)
	if err != nil {
		t.Fatalf("ConfirmGeneration(%q) failed: %v", deviceID, err)
	}
	return generation
}

func TestBindDeviceValidatesAndRejectsDuplicates(t *testing.T) {
	r := newDeviceKeys(4, 0)
	if _, err := r.BindDevice("   ", "key-one"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank device error = %v, want ErrInvalidRequest", err)
	}
	generation := mustBind(t, r, "device-1", "key-one")
	if generation.Generation != 1 || generation.PublicKey != "key-one" {
		t.Fatalf("generation = %+v, want generation 1 with key-one", generation)
	}
	if generation.Fingerprint == "" || !generation.CanSign || generation.Pending || generation.Retired {
		t.Fatalf("generation flags = %+v, want a signing first generation with a fingerprint", generation)
	}
	if _, err := r.BindDevice("device-1", "key-two"); !errors.Is(err, impl.ErrDeviceExists) {
		t.Fatalf("duplicate bind error = %v, want ErrDeviceExists", err)
	}
	if stats := r.Stats(); stats.Devices != 1 || stats.Generations != 1 {
		t.Fatalf("stats = %+v, want one device with one generation", stats)
	}
}

func TestRotationProofRequiresBoundDevice(t *testing.T) {
	r := newDeviceKeys(4, 0)
	if _, err := r.RotationProof("device-ghost", "key-two"); !errors.Is(err, impl.ErrDeviceUnknown) {
		t.Fatalf("unknown device proof error = %v, want ErrDeviceUnknown", err)
	}
	mustBind(t, r, "device-1", "key-one")
	if _, err := r.RotationProof("device-1", "   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank key proof error = %v, want ErrInvalidRequest", err)
	}
	proof, err := r.RotationProof("device-1", "key-two")
	if err != nil {
		t.Fatalf("RotationProof failed: %v", err)
	}
	if proof == "" {
		t.Fatal("RotationProof returned an empty proof")
	}
}

func TestBeginRotationRejectsInvalidProof(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	if _, err := r.BeginRotation("device-1", "key-two", "not-a-proof"); !errors.Is(err, impl.ErrProofInvalid) {
		t.Fatalf("invalid proof error = %v, want ErrProofInvalid", err)
	}
	active, err := r.ActiveKey("device-1")
	if err != nil || active.Generation != 1 || !active.CanSign {
		t.Fatalf("active key = %+v/%v, want the untouched first generation", active, err)
	}
	if stats := r.Stats(); stats.Generations != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want a single generation without pending state", stats)
	}
}

func TestBeginRotationRejectsUnchangedKey(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	proof, err := r.RotationProof("device-1", "key-one")
	if err != nil {
		t.Fatalf("RotationProof failed: %v", err)
	}
	if _, err := r.BeginRotation("device-1", "key-one", proof); !errors.Is(err, impl.ErrKeyUnchanged) {
		t.Fatalf("unchanged key error = %v, want ErrKeyUnchanged", err)
	}
}

func TestBeginRotationCreatesPendingGeneration(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	generation := mustRotate(t, r, "device-1", "key-two")
	if generation.Generation != 2 || !generation.Pending || generation.CanSign {
		t.Fatalf("pending generation = %+v, want generation 2 pending and not signing", generation)
	}
	if generation.OverlapDeadline != 4 {
		t.Fatalf("overlap deadline = %d, want 4", generation.OverlapDeadline)
	}
	previous, ok := r.LookupGeneration("device-1", 1)
	if !ok || !previous.VerifyOnly || previous.CanSign || previous.Retired {
		t.Fatalf("previous generation = %+v/%v, want verify-only and not retired", previous, ok)
	}
	if stats := r.Stats(); stats.Pending != 1 || stats.ActiveKeys != 0 {
		t.Fatalf("stats = %+v, want one pending generation and no signing key", stats)
	}
}

func TestBeginRotationRejectsSecondPending(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	proofTwo, err := r.RotationProof("device-1", "key-two")
	if err != nil {
		t.Fatalf("RotationProof failed: %v", err)
	}
	proofThree, err := r.RotationProof("device-1", "key-three")
	if err != nil {
		t.Fatalf("RotationProof failed: %v", err)
	}
	if _, err := r.BeginRotation("device-1", "key-two", proofTwo); err != nil {
		t.Fatalf("first BeginRotation failed: %v", err)
	}
	if _, err := r.BeginRotation("device-1", "key-three", proofThree); !errors.Is(err, impl.ErrRotationPending) {
		t.Fatalf("second BeginRotation error = %v, want ErrRotationPending", err)
	}
	if stats := r.Stats(); stats.Generations != 2 {
		t.Fatalf("generations = %d, want 2", stats.Generations)
	}
}

func TestConfirmationProofRequiresPendingRotation(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	if _, err := r.ConfirmationProof("device-1", "nonce-1"); !errors.Is(err, impl.ErrNoPendingRotation) {
		t.Fatalf("confirmation proof without pending error = %v, want ErrNoPendingRotation", err)
	}
	mustRotate(t, r, "device-1", "key-two")
	if _, err := r.ConfirmationProof("device-1", "   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank challenge error = %v, want ErrInvalidRequest", err)
	}
}

func TestConfirmGenerationActivatesNewKey(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	mustRotate(t, r, "device-1", "key-two")
	confirmed := mustConfirm(t, r, "device-1", "nonce-1")
	if confirmed.Generation != 2 || confirmed.Pending || !confirmed.CanSign || confirmed.VerifyOnly {
		t.Fatalf("confirmed generation = %+v, want generation 2 signing", confirmed)
	}
	previous, ok := r.LookupGeneration("device-1", 1)
	if !ok || !previous.Retired || previous.CanSign {
		t.Fatalf("previous generation = %+v/%v, want retired and not signing", previous, ok)
	}
	active, err := r.ActiveKey("device-1")
	if err != nil || active.Generation != 2 {
		t.Fatalf("active key = %+v/%v, want generation 2", active, err)
	}
	want := impl.DeviceKeyStats{Devices: 1, Generations: 2, Pending: 0, Retired: 1, ActiveKeys: 1}
	if stats := r.Stats(); stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestConfirmGenerationRejectsInvalidProof(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	mustRotate(t, r, "device-1", "key-two")
	if _, err := r.ConfirmGeneration("device-1", "nonce-1", "not-a-proof"); !errors.Is(err, impl.ErrProofInvalid) {
		t.Fatalf("invalid confirmation error = %v, want ErrProofInvalid", err)
	}
	pending, ok := r.LookupGeneration("device-1", 2)
	if !ok || !pending.Pending || pending.CanSign {
		t.Fatalf("pending generation = %+v/%v, want it kept pending", pending, ok)
	}
	if _, err := r.ConfirmGeneration("device-ghost", "nonce-1", "proof"); !errors.Is(err, impl.ErrDeviceUnknown) {
		t.Fatalf("unknown device confirmation error = %v, want ErrDeviceUnknown", err)
	}
}

func TestSignAndVerifyAcrossGenerations(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	firstSignature, err := r.SignWithActiveKey("device-1", "hello")
	if err != nil || firstSignature == "" {
		t.Fatalf("first signature = %q/%v, want a non-empty signature", firstSignature, err)
	}
	if ok, err := r.VerifySignature("device-1", 1, "hello", firstSignature); err != nil || !ok {
		t.Fatalf("first verification = %v/%v, want true", ok, err)
	}
	if ok, err := r.VerifySignature("device-1", 1, "hell0", firstSignature); err != nil || ok {
		t.Fatalf("tampered verification = %v/%v, want false", ok, err)
	}
	if _, err := r.VerifySignature("device-1", 9, "hello", firstSignature); !errors.Is(err, impl.ErrGenerationUnknown) {
		t.Fatalf("unknown generation error = %v, want ErrGenerationUnknown", err)
	}
	mustRotate(t, r, "device-1", "key-two")
	mustConfirm(t, r, "device-1", "nonce-1")
	secondSignature, err := r.SignWithActiveKey("device-1", "next")
	if err != nil || secondSignature == "" {
		t.Fatalf("second signature = %q/%v, want a non-empty signature", secondSignature, err)
	}
	if ok, err := r.VerifySignature("device-1", 2, "next", secondSignature); err != nil || !ok {
		t.Fatalf("second verification = %v/%v, want true", ok, err)
	}
	if ok, err := r.VerifySignature("device-1", 1, "hello", firstSignature); err != nil || !ok {
		t.Fatalf("retired generation verification = %v/%v, want true", ok, err)
	}
}

func TestActiveKeyAndGenerationsAfterRotation(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	mustRotate(t, r, "device-1", "key-two")
	mustConfirm(t, r, "device-1", "nonce-1")
	active, err := r.ActiveKey("device-1")
	if err != nil || active.Generation != 2 || !active.CanSign {
		t.Fatalf("active key = %+v/%v, want generation 2 signing", active, err)
	}
	generations, err := r.Generations("device-1")
	if err != nil {
		t.Fatalf("Generations failed: %v", err)
	}
	if len(generations) != 2 || generations[0].Generation != 1 || generations[1].Generation != 2 {
		t.Fatalf("generations = %+v, want generations 1 and 2 in order", generations)
	}
	if !generations[0].Retired || generations[0].CanSign || !generations[1].CanSign {
		t.Fatalf("generation flags = %+v, want the first retired and the second signing", generations)
	}
}

func TestStatsDuringOverlap(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	mustRotate(t, r, "device-1", "key-two")
	want := impl.DeviceKeyStats{Devices: 1, Generations: 2, Pending: 1, Retired: 0, ActiveKeys: 0}
	if stats := r.Stats(); stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestSnapshotRestorePreservesPendingRotation(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	mustRotate(t, r, "device-1", "key-two")
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDeviceKeys(1, 0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().OverlapSteps != 4 {
		t.Fatalf("restored overlap = %d, want 4", restored.Config().OverlapSteps)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	pending, ok := restored.LookupGeneration("device-1", 2)
	if !ok || !pending.Pending || pending.CanSign {
		t.Fatalf("restored pending = %+v/%v, want generation 2 pending", pending, ok)
	}
	confirmed := mustConfirm(t, restored, "device-1", "nonce-2")
	if confirmed.Generation != 2 || !confirmed.CanSign || confirmed.Pending {
		t.Fatalf("confirmed after restore = %+v, want generation 2 signing", confirmed)
	}
	previous, ok := restored.LookupGeneration("device-1", 1)
	if !ok || !previous.Retired {
		t.Fatalf("previous generation after restore = %+v/%v, want retired", previous, ok)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	if err := r.Restore([]byte("not-a-device-key-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	active, err := r.ActiveKey("device-1")
	if err != nil || active.Generation != 1 || !active.CanSign {
		t.Fatalf("active key after rejected restore = %+v/%v, want generation 1 signing", active, err)
	}
}

func TestConcurrentBeginRotationCreatesOneGeneration(t *testing.T) {
	const workers = 16
	r := newDeviceKeys(4, 0)
	mustBind(t, r, "device-1", "key-one")
	proof, err := r.RotationProof("device-1", "key-two")
	if err != nil {
		t.Fatalf("RotationProof failed: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.BeginRotation("device-1", "key-two", proof)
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
		case errors.Is(err, impl.ErrRotationPending):
		default:
			t.Fatalf("concurrent rotation error = %v, want ErrRotationPending", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful rotations = %d, want 1", successes)
	}
	stats := r.Stats()
	if stats.Generations != 2 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want two generations with one pending", stats)
	}
}
