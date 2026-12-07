package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch65-go-game-render-02"
)

func shakeConfig() impl.ShakeConfig {
	return impl.ShakeConfig{
		DecayRate:       0.5,
		MaxDisplacement: 1,
		MaxAngle:        10,
		MaxLayers:       3,
		BaseFrequency:   0.1,
		FrequencyStep:   0.05,
		ZeroThreshold:   1e-6,
	}
}

func newShakeMixer(t *testing.T, cfg impl.ShakeConfig) *impl.CameraShakeMixer {
	t.Helper()
	m := impl.NewCameraShakeMixer(cfg)
	m.SetSeed(20260914)
	return m
}

func mustAddTrauma(t *testing.T, m *impl.CameraShakeMixer, amount float64) {
	t.Helper()
	if err := m.AddTrauma(amount); err != nil {
		t.Fatalf("AddTrauma(%v) failed: %v", amount, err)
	}
}

func mustAdvance(t *testing.T, m *impl.CameraShakeMixer) impl.ShakeOffset {
	t.Helper()
	off, err := m.AdvanceFrame()
	if err != nil {
		t.Fatalf("AdvanceFrame failed: %v", err)
	}
	return off
}

func near(got, want, tol float64) bool {
	return math.Abs(got-want) <= tol
}

func TestConfigValidation(t *testing.T) {
	bad := make([]impl.ShakeConfig, 0, 6)
	zeroDecay := shakeConfig()
	zeroDecay.DecayRate = 0
	bad = append(bad, zeroDecay)
	fullDecay := shakeConfig()
	fullDecay.DecayRate = 1
	bad = append(bad, fullDecay)
	negativeLimit := shakeConfig()
	negativeLimit.MaxDisplacement = -1
	bad = append(bad, negativeLimit)
	noLayers := shakeConfig()
	noLayers.MaxLayers = 0
	bad = append(bad, noLayers)
	tooManyLayers := shakeConfig()
	tooManyLayers.MaxLayers = impl.MaxShakeLayers + 1
	bad = append(bad, tooManyLayers)
	zeroThreshold := shakeConfig()
	zeroThreshold.ZeroThreshold = 0
	bad = append(bad, zeroThreshold)
	for i, cfg := range bad {
		m := impl.NewCameraShakeMixer(cfg)
		if _, err := m.AdvanceFrame(); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("configuration %d: error = %v, want ErrInvalidConfig", i, err)
		}
	}
	good := impl.NewCameraShakeMixer(shakeConfig())
	if _, err := good.AdvanceFrame(); err != nil {
		t.Fatalf("valid configuration failed: %v", err)
	}
}

func TestSetSeedRestartsFrameSequence(t *testing.T) {
	m := impl.NewCameraShakeMixer(shakeConfig())
	m.SetSeed(7)
	if m.Seed() != 7 {
		t.Fatalf("Seed = %d, want 7", m.Seed())
	}
	mustAddTrauma(t, m, 0.6)
	if off := mustAdvance(t, m); off.Frame != 1 {
		t.Fatalf("frame after first advance = %d, want 1", off.Frame)
	}
	m.SetSeed(9)
	if m.Seed() != 9 || m.Frame() != 0 {
		t.Fatalf("seed/frame = %d/%d, want 9/0", m.Seed(), m.Frame())
	}
	if off := m.CurrentOffset(); off.Frame != 0 || off.Amplitude != 0 {
		t.Fatalf("offset after reseed = %+v, want an idle offset", off)
	}
	if !near(m.Trauma(), 0.6, 1e-12) {
		t.Fatalf("trauma after reseed = %v, want 0.6", m.Trauma())
	}
}

func TestAddTraumaValidation(t *testing.T) {
	m := newShakeMixer(t, shakeConfig())
	for _, amount := range []float64{-0.1, math.NaN(), math.Inf(1)} {
		if err := m.AddTrauma(amount); !errors.Is(err, impl.ErrInvalidTrauma) {
			t.Fatalf("AddTrauma(%v) error = %v, want ErrInvalidTrauma", amount, err)
		}
	}
	if m.Trauma() != 0 {
		t.Fatalf("Trauma = %v, want 0 after rejected amounts", m.Trauma())
	}
	mustAddTrauma(t, m, 0.3)
	mustAddTrauma(t, m, 0.4)
	if !near(m.Trauma(), 0.7, 1e-12) {
		t.Fatalf("Trauma = %v, want 0.7", m.Trauma())
	}
}

func TestAmplitudeUsesSquaredTrauma(t *testing.T) {
	cfg := shakeConfig()
	cfg.MaxDisplacement = 2
	cfg.MaxAngle = 10
	m := newShakeMixer(t, cfg)
	mustAddTrauma(t, m, 0.5)
	if !near(m.Amplitude(), 0.5, 1e-12) {
		t.Fatalf("Amplitude = %v, want 0.5", m.Amplitude())
	}
	if !near(m.AngleAmplitude(), 2.5, 1e-12) {
		t.Fatalf("AngleAmplitude = %v, want 2.5", m.AngleAmplitude())
	}
	mustAddTrauma(t, m, 0.5)
	if !near(m.Amplitude(), 2, 1e-12) {
		t.Fatalf("Amplitude at trauma 1 = %v, want 2", m.Amplitude())
	}
	if !near(m.AngleAmplitude(), 10, 1e-12) {
		t.Fatalf("AngleAmplitude at trauma 1 = %v, want 10", m.AngleAmplitude())
	}
}

func TestZeroTraumaStaysStatic(t *testing.T) {
	m := newShakeMixer(t, shakeConfig())
	for i := 0; i < 3; i++ {
		off := mustAdvance(t, m)
		if off.Frame != i+1 {
			t.Fatalf("frame = %d, want %d", off.Frame, i+1)
		}
		if off.X != 0 || off.Y != 0 || off.Z != 0 || off.Pitch != 0 || off.Yaw != 0 || off.Roll != 0 {
			t.Fatalf("offset at zero trauma = %+v, want no motion", off)
		}
		if off.Trauma != 0 || off.Amplitude != 0 {
			t.Fatalf("offset trauma/amplitude = %v/%v, want zero", off.Trauma, off.Amplitude)
		}
	}
	if m.Frame() != 3 {
		t.Fatalf("Frame = %d, want 3", m.Frame())
	}
}

func TestTraumaDecaysEachFrame(t *testing.T) {
	m := newShakeMixer(t, shakeConfig())
	mustAddTrauma(t, m, 0.8)
	first := mustAdvance(t, m)
	if !near(first.Trauma, 0.8, 1e-12) {
		t.Fatalf("first offset trauma = %v, want 0.8", first.Trauma)
	}
	if !near(m.Trauma(), 0.4, 1e-12) {
		t.Fatalf("trauma after one frame = %v, want 0.4", m.Trauma())
	}
	second := mustAdvance(t, m)
	if !near(second.Trauma, 0.4, 1e-12) {
		t.Fatalf("second offset trauma = %v, want 0.4", second.Trauma)
	}
	if !near(m.Trauma(), 0.2, 1e-12) {
		t.Fatalf("trauma after two frames = %v, want 0.2", m.Trauma())
	}
}

func TestDecayClampsAtZero(t *testing.T) {
	m := newShakeMixer(t, shakeConfig())
	mustAddTrauma(t, m, 0.1)
	for i := 0; i < 25; i++ {
		mustAdvance(t, m)
	}
	if m.Trauma() != 0 {
		t.Fatalf("Trauma = %v, want an exact zero after the decay bound", m.Trauma())
	}
	off := mustAdvance(t, m)
	if off.Amplitude != 0 || off.X != 0 || off.Y != 0 || off.Z != 0 {
		t.Fatalf("offset after zero trauma = %+v, want no motion", off)
	}
}

func TestOffsetsStayWithinLimits(t *testing.T) {
	cfg := shakeConfig()
	cfg.MaxDisplacement = 1
	cfg.MaxAngle = 5
	cfg.MaxLayers = 4
	cfg.BaseFrequency = 0.37
	cfg.FrequencyStep = 0.11
	m := newShakeMixer(t, cfg)
	mustAddTrauma(t, m, 1)
	moved := false
	for i := 0; i < 6; i++ {
		off := mustAdvance(t, m)
		displacement := math.Hypot(math.Hypot(off.X, off.Y), off.Z)
		angle := math.Hypot(math.Hypot(off.Pitch, off.Yaw), off.Roll)
		if displacement > cfg.MaxDisplacement+1e-9 {
			t.Fatalf("frame %d displacement = %v, above the %v limit", i, displacement, cfg.MaxDisplacement)
		}
		if angle > cfg.MaxAngle+1e-9 {
			t.Fatalf("frame %d angle = %v, above the %v limit", i, angle, cfg.MaxAngle)
		}
		if displacement > 1e-12 {
			moved = true
		}
	}
	if !moved {
		t.Fatal("six frames with trauma 1 produced no displacement at all")
	}
}

func TestDeterministicAcrossMixers(t *testing.T) {
	cfg := shakeConfig()
	cfg.MaxDisplacement = 10
	cfg.MaxAngle = 20
	first := impl.NewCameraShakeMixer(cfg)
	first.SetSeed(4242)
	mustAddTrauma(t, first, 0.9)
	second := impl.NewCameraShakeMixer(cfg)
	second.SetSeed(4242)
	mustAddTrauma(t, second, 0.9)
	other := impl.NewCameraShakeMixer(cfg)
	other.SetSeed(4243)
	mustAddTrauma(t, other, 0.9)
	diverged := false
	for i := 0; i < 6; i++ {
		a := mustAdvance(t, first)
		b := mustAdvance(t, second)
		c := mustAdvance(t, other)
		if a != b {
			t.Fatalf("frame %d offsets differ for the same seed: %+v vs %+v", i, a, b)
		}
		if a.X != c.X || a.Y != c.Y || a.Z != c.Z || a.Pitch != c.Pitch || a.Yaw != c.Yaw || a.Roll != c.Roll {
			diverged = true
		}
	}
	if !diverged {
		t.Fatal("two different seeds produced identical offsets over six frames")
	}
}

func TestCurrentOffsetMatchesLastAdvance(t *testing.T) {
	m := newShakeMixer(t, shakeConfig())
	mustAddTrauma(t, m, 0.75)
	mustAdvance(t, m)
	last := mustAdvance(t, m)
	if last.Frame != 2 {
		t.Fatalf("last frame = %d, want 2", last.Frame)
	}
	if got := m.CurrentOffset(); got != last {
		t.Fatalf("CurrentOffset = %+v, want %+v", got, last)
	}
	if m.Frame() != last.Frame {
		t.Fatalf("Frame = %d, want %d", m.Frame(), last.Frame)
	}
}

func TestSnapshotRestoreKeepsFrameState(t *testing.T) {
	cfg := shakeConfig()
	cfg.MaxDisplacement = 2
	cfg.MaxAngle = 8
	m := newShakeMixer(t, cfg)
	mustAddTrauma(t, m, 0.7)
	for i := 0; i < 4; i++ {
		mustAdvance(t, m)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewCameraShakeMixer(cfg)
	restored.SetSeed(1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Seed() != m.Seed() || restored.Frame() != m.Frame() {
		t.Fatalf("restored seed/frame = %d/%d, want %d/%d", restored.Seed(), restored.Frame(), m.Seed(), m.Frame())
	}
	if !near(restored.Trauma(), m.Trauma(), 1e-12) {
		t.Fatalf("restored trauma = %v, want %v", restored.Trauma(), m.Trauma())
	}
	if restored.CurrentOffset() != m.CurrentOffset() {
		t.Fatalf("restored offset = %+v, want %+v", restored.CurrentOffset(), m.CurrentOffset())
	}
	nextOriginal := mustAdvance(t, m)
	nextRestored := mustAdvance(t, restored)
	if nextOriginal != nextRestored {
		t.Fatalf("offsets after restore = %+v and %+v, want identical values", nextRestored, nextOriginal)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	m := newShakeMixer(t, shakeConfig())
	mustAddTrauma(t, m, 0.6)
	mustAdvance(t, m)
	before := m.CurrentOffset()
	if err := m.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if m.CurrentOffset() != before || m.Frame() != before.Frame {
		t.Fatalf("state after bad restore = %+v, want %+v", m.CurrentOffset(), before)
	}
	if !near(m.Trauma(), before.Trauma, 1e-12) {
		t.Fatalf("trauma after bad restore = %v, want %v", m.Trauma(), before.Trauma)
	}
}

func TestResetClearsMotion(t *testing.T) {
	m := newShakeMixer(t, shakeConfig())
	seed := m.Seed()
	mustAddTrauma(t, m, 0.8)
	for i := 0; i < 3; i++ {
		mustAdvance(t, m)
	}
	if err := m.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if m.Frame() != 0 || m.Trauma() != 0 || m.Amplitude() != 0 {
		t.Fatalf("frame/trauma/amplitude = %d/%v/%v, want zero", m.Frame(), m.Trauma(), m.Amplitude())
	}
	if off := m.CurrentOffset(); off.Frame != 0 || off.X != 0 || off.Pitch != 0 || off.Amplitude != 0 {
		t.Fatalf("offset after reset = %+v, want idle", off)
	}
	if m.Seed() != seed {
		t.Fatalf("Seed = %d, want %d preserved", m.Seed(), seed)
	}
}

func TestStatsReportsFrameAndLayers(t *testing.T) {
	cfg := shakeConfig()
	cfg.MaxLayers = 3
	m := newShakeMixer(t, cfg)
	mustAddTrauma(t, m, 1)
	for i := 0; i < 3; i++ {
		mustAdvance(t, m)
	}
	stats := m.Stats()
	if stats.Frame != 3 || stats.Layers != 3 || stats.Advances != 3 {
		t.Fatalf("stats = %+v, want frame 3 and three layers", stats)
	}
	if !near(stats.Trauma, 0.125, 1e-12) {
		t.Fatalf("stats trauma = %v, want 0.125", stats.Trauma)
	}
	if !near(stats.Amplitude, 0.015625, 1e-12) {
		t.Fatalf("stats amplitude = %v, want 0.015625", stats.Amplitude)
	}
	if phases := m.Layers(); len(phases) != 3 {
		t.Fatalf("Layers = %d, want 3", len(phases))
	}
}

func TestAmplitudeScalesOffsetLinearly(t *testing.T) {
	cfg := shakeConfig()
	cfg.MaxDisplacement = 100
	cfg.MaxAngle = 100
	full := impl.NewCameraShakeMixer(cfg)
	full.SetSeed(99)
	mustAddTrauma(t, full, 1)
	half := impl.NewCameraShakeMixer(cfg)
	half.SetSeed(99)
	mustAddTrauma(t, half, 0.5)
	fullOffset := mustAdvance(t, full)
	halfOffset := mustAdvance(t, half)
	if !near(fullOffset.Amplitude, 4*halfOffset.Amplitude, 1e-9) {
		t.Fatalf("full amplitude = %v, want four times %v", fullOffset.Amplitude, halfOffset.Amplitude)
	}
	pairs := [][2]float64{
		{fullOffset.X, 4 * halfOffset.X},
		{fullOffset.Y, 4 * halfOffset.Y},
		{fullOffset.Z, 4 * halfOffset.Z},
		{fullOffset.Pitch, 4 * halfOffset.Pitch},
		{fullOffset.Yaw, 4 * halfOffset.Yaw},
		{fullOffset.Roll, 4 * halfOffset.Roll},
	}
	nonzero := false
	for i, pair := range pairs {
		tolerance := 1e-9 * math.Max(1, math.Abs(pair[1]))
		if math.Abs(pair[0]-pair[1]) > tolerance {
			t.Fatalf("component %d = %v, want four times %v", i, pair[0], pair[1])
		}
		if math.Abs(pair[0]) > 1e-12 {
			nonzero = true
		}
	}
	if !nonzero {
		t.Fatal("all offset components were zero, the scaling check is inconclusive")
	}
}
