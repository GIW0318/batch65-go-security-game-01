package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch65-go-game-render-04"
)

func froxelConfig() impl.FroxelConfig {
	return impl.FroxelConfig{
		Width:                 1,
		Height:                1,
		Depth:                 2,
		Extinction:            1,
		PhaseG:                0,
		MaxInjectionsPerFrame: 8,
		MaxStepsPerRay:        2,
		Ambient:               impl.RGB{},
	}
}

func newFroxelIntegrator(t *testing.T, cfg impl.FroxelConfig) *impl.FroxelScatteringIntegrator {
	t.Helper()
	return impl.NewFroxelScatteringIntegrator(cfg)
}

func mustBeginFrame(t *testing.T, f *impl.FroxelScatteringIntegrator) {
	t.Helper()
	if err := f.BeginFrame(); err != nil {
		t.Fatalf("BeginFrame failed: %v", err)
	}
}

func mustInjectDensity(t *testing.T, f *impl.FroxelScatteringIntegrator, x, y, z int, density float64) {
	t.Helper()
	if err := f.InjectDensity(x, y, z, density); err != nil {
		t.Fatalf("InjectDensity(%d, %d, %d, %v) failed: %v", x, y, z, density, err)
	}
}

func mustInjectLight(t *testing.T, f *impl.FroxelScatteringIntegrator, x, y, z int, dir impl.Vec3, irradiance impl.RGB) {
	t.Helper()
	if err := f.InjectLight(x, y, z, dir, irradiance); err != nil {
		t.Fatalf("InjectLight(%d, %d, %d) failed: %v", x, y, z, err)
	}
}

func mustCommitFrame(t *testing.T, f *impl.FroxelScatteringIntegrator) {
	t.Helper()
	if err := f.CommitFrame(); err != nil {
		t.Fatalf("CommitFrame failed: %v", err)
	}
}

func mustRay(t *testing.T, f *impl.FroxelScatteringIntegrator, x, y int) impl.RayResult {
	t.Helper()
	ray, err := f.Ray(x, y)
	if err != nil {
		t.Fatalf("Ray(%d, %d) failed: %v", x, y, err)
	}
	return ray
}

func forwardLight() impl.Vec3 {
	return impl.Vec3{Z: -1}
}

func froxelWithin(got, want, tolerance float64) bool {
	return math.Abs(got-want) <= tolerance
}

func TestFroxelConfigValidation(t *testing.T) {
	bad := make([]impl.FroxelConfig, 0, 8)
	noWidth := froxelConfig()
	noWidth.Width = 0
	bad = append(bad, noWidth)
	noHeight := froxelConfig()
	noHeight.Height = 0
	bad = append(bad, noHeight)
	noDepth := froxelConfig()
	noDepth.Depth = 0
	bad = append(bad, noDepth)
	noExtinction := froxelConfig()
	noExtinction.Extinction = 0
	bad = append(bad, noExtinction)
	badPhase := froxelConfig()
	badPhase.PhaseG = 1.5
	bad = append(bad, badPhase)
	noInjections := froxelConfig()
	noInjections.MaxInjectionsPerFrame = 0
	bad = append(bad, noInjections)
	noSteps := froxelConfig()
	noSteps.MaxStepsPerRay = 0
	bad = append(bad, noSteps)
	badAmbient := froxelConfig()
	badAmbient.Ambient = impl.RGB{R: 2}
	bad = append(bad, badAmbient)
	for i, cfg := range bad {
		f := impl.NewFroxelScatteringIntegrator(cfg)
		if err := f.BeginFrame(); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("configuration %d: error = %v, want ErrInvalidConfig", i, err)
		}
	}
	good := newFroxelIntegrator(t, froxelConfig())
	if err := good.BeginFrame(); err != nil {
		t.Fatalf("valid configuration failed: %v", err)
	}
}

func TestBeginFrameAndInjectionValidation(t *testing.T) {
	f := newFroxelIntegrator(t, froxelConfig())
	if err := f.InjectDensity(0, 0, 0, 1); !errors.Is(err, impl.ErrFrameNotOpen) {
		t.Fatalf("injection without a frame error = %v, want ErrFrameNotOpen", err)
	}
	mustBeginFrame(t, f)
	if err := f.BeginFrame(); !errors.Is(err, impl.ErrFrameOpen) {
		t.Fatalf("second BeginFrame error = %v, want ErrFrameOpen", err)
	}
	if err := f.InjectDensity(-1, 0, 0, 1); !errors.Is(err, impl.ErrInvalidFroxel) {
		t.Fatalf("negative x error = %v, want ErrInvalidFroxel", err)
	}
	if err := f.InjectDensity(0, 0, 2, 1); !errors.Is(err, impl.ErrInvalidFroxel) {
		t.Fatalf("z beyond depth error = %v, want ErrInvalidFroxel", err)
	}
	if err := f.InjectDensity(0, 0, 0, -0.5); !errors.Is(err, impl.ErrInvalidValue) {
		t.Fatalf("negative density error = %v, want ErrInvalidValue", err)
	}
	if err := f.InjectDensity(0, 0, 0, math.NaN()); !errors.Is(err, impl.ErrInvalidValue) {
		t.Fatalf("NaN density error = %v, want ErrInvalidValue", err)
	}
	if err := f.InjectLight(0, 0, 0, impl.Vec3{}, impl.RGB{R: 1}); !errors.Is(err, impl.ErrInvalidValue) {
		t.Fatalf("zero light direction error = %v, want ErrInvalidValue", err)
	}
	if err := f.InjectLight(0, 0, 0, forwardLight(), impl.RGB{R: -1}); !errors.Is(err, impl.ErrInvalidValue) {
		t.Fatalf("negative irradiance error = %v, want ErrInvalidValue", err)
	}
	if ext, err := f.ExtinctionAt(0, 0, 0); err != nil || ext != 0 {
		t.Fatalf("extinction before commit = %v/%v, want 0/nil", ext, err)
	}
	mustInjectDensity(t, f, 0, 0, 0, 2)
	mustCommitFrame(t, f)
	if ext, err := f.ExtinctionAt(0, 0, 0); err != nil || !froxelWithin(ext, 2, 1e-12) {
		t.Fatalf("extinction after commit = %v/%v, want 2/nil", ext, err)
	}
	if _, err := f.ExtinctionAt(2, 0, 0); !errors.Is(err, impl.ErrInvalidFroxel) {
		t.Fatalf("out of range extinction error = %v, want ErrInvalidFroxel", err)
	}
}

func TestInjectionBudget(t *testing.T) {
	cfg := froxelConfig()
	cfg.MaxInjectionsPerFrame = 2
	f := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 1)
	mustInjectLight(t, f, 0, 0, 0, forwardLight(), impl.RGB{R: 1})
	if err := f.InjectDensity(0, 0, 1, 1); !errors.Is(err, impl.ErrInjectionBudget) {
		t.Fatalf("third injection error = %v, want ErrInjectionBudget", err)
	}
	if stats := f.Stats(); stats.Injections != 2 {
		t.Fatalf("injections = %d, want 2", stats.Injections)
	}
}

func TestEmptyGridReturnsAmbient(t *testing.T) {
	cfg := froxelConfig()
	cfg.Ambient = impl.RGB{R: 0.25, G: 0.5, B: 0.75}
	f := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, f)
	mustCommitFrame(t, f)
	ray := mustRay(t, f, 0, 0)
	if ray.Radiance != cfg.Ambient {
		t.Fatalf("radiance = %+v, want the ambient term %+v", ray.Radiance, cfg.Ambient)
	}
	if ray.Transmittance != 1 {
		t.Fatalf("transmittance = %v, want 1", ray.Transmittance)
	}
	if ray.Steps != 2 || ray.Frame != 1 || ray.X != 0 || ray.Y != 0 {
		t.Fatalf("ray = %+v, want frame 1 with two steps", ray)
	}
}

func TestCommitSwapsBuffers(t *testing.T) {
	f := newFroxelIntegrator(t, froxelConfig())
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 2)
	mustInjectLight(t, f, 0, 0, 0, forwardLight(), impl.RGB{R: 1, G: 0.5, B: 0.25})
	if ext, err := f.ExtinctionAt(0, 0, 0); err != nil || ext != 0 {
		t.Fatalf("extinction before commit = %v/%v, want 0/nil", ext, err)
	}
	if scattering, err := f.ScatteringAt(0, 0, 0); err != nil || scattering != (impl.RGB{}) {
		t.Fatalf("scattering before commit = %+v/%v, want zero/nil", scattering, err)
	}
	mustCommitFrame(t, f)
	if ext, err := f.ExtinctionAt(0, 0, 0); err != nil || !froxelWithin(ext, 2, 1e-12) {
		t.Fatalf("extinction after commit = %v/%v, want 2/nil", ext, err)
	}
	scattering, err := f.ScatteringAt(0, 0, 0)
	if err != nil {
		t.Fatalf("ScatteringAt failed: %v", err)
	}
	if scattering.R <= 0 {
		t.Fatalf("scattering = %+v, want a positive red channel", scattering)
	}
	if !froxelWithin(scattering.G, 0.5*scattering.R, 1e-9) || !froxelWithin(scattering.B, 0.25*scattering.R, 1e-9) {
		t.Fatalf("scattering = %+v, want channels in the injected 1/0.5/0.25 ratio", scattering)
	}
}

func TestRayAttenuatesFarFroxel(t *testing.T) {
	cfg := froxelConfig()
	cfg.Ambient = impl.RGB{}
	far := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, far)
	mustInjectDensity(t, far, 0, 0, 1, 1)
	mustInjectLight(t, far, 0, 0, 1, forwardLight(), impl.RGB{R: 1})
	mustCommitFrame(t, far)
	farOnly := mustRay(t, far, 0, 0)
	near := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, near)
	mustInjectDensity(t, near, 0, 0, 0, 1)
	mustInjectLight(t, near, 0, 0, 0, forwardLight(), impl.RGB{R: 1})
	mustCommitFrame(t, near)
	nearOnly := mustRay(t, near, 0, 0)
	both := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, both)
	mustInjectDensity(t, both, 0, 0, 0, 1)
	mustInjectLight(t, both, 0, 0, 0, forwardLight(), impl.RGB{R: 1})
	mustInjectDensity(t, both, 0, 0, 1, 1)
	mustInjectLight(t, both, 0, 0, 1, forwardLight(), impl.RGB{R: 1})
	mustCommitFrame(t, both)
	together := mustRay(t, both, 0, 0)
	if !froxelWithin(nearOnly.Radiance.R, farOnly.Radiance.R, 1e-12) {
		t.Fatalf("near and far single froxels = %v vs %v, want equal values", nearOnly.Radiance.R, farOnly.Radiance.R)
	}
	if together.Radiance.R <= farOnly.Radiance.R {
		t.Fatalf("two froxels = %v, want more than one froxel %v", together.Radiance.R, farOnly.Radiance.R)
	}
	farContribution := together.Radiance.R - nearOnly.Radiance.R
	if farContribution <= 0 || farContribution >= farOnly.Radiance.R {
		t.Fatalf("far contribution = %v, want less than its unattenuated value %v", farContribution, farOnly.Radiance.R)
	}
}

func TestAmbientIsAttenuated(t *testing.T) {
	cfg := froxelConfig()
	cfg.Ambient = impl.RGB{R: 1, G: 1, B: 1}
	f := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 1)
	mustCommitFrame(t, f)
	ray := mustRay(t, f, 0, 0)
	if !froxelWithin(ray.Radiance.R, math.Exp(-1), 1e-9) {
		t.Fatalf("radiance = %v, want exp(-1) after one unit of extinction", ray.Radiance.R)
	}
	if !froxelWithin(ray.Transmittance, math.Exp(-1), 1e-9) {
		t.Fatalf("transmittance = %v, want exp(-1)", ray.Transmittance)
	}
}

func TestStepBudgetLimitsDepth(t *testing.T) {
	cfg := froxelConfig()
	cfg.Depth = 4
	cfg.MaxStepsPerRay = 2
	cfg.Ambient = impl.RGB{R: 1, G: 1, B: 1}
	near := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, near)
	mustInjectDensity(t, near, 0, 0, 0, 1)
	mustInjectDensity(t, near, 0, 0, 1, 0.5)
	mustCommitFrame(t, near)
	withFar := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, withFar)
	mustInjectDensity(t, withFar, 0, 0, 0, 1)
	mustInjectDensity(t, withFar, 0, 0, 1, 0.5)
	mustInjectDensity(t, withFar, 0, 0, 3, 1)
	mustCommitFrame(t, withFar)
	nearRay := mustRay(t, near, 0, 0)
	farRay := mustRay(t, withFar, 0, 0)
	if nearRay != farRay {
		t.Fatalf("rays = %+v vs %+v, want the far froxel outside the step budget ignored", nearRay, farRay)
	}
	if nearRay.Steps != 2 {
		t.Fatalf("steps = %d, want 2", nearRay.Steps)
	}
}

func TestDeterminismAndPhaseOrder(t *testing.T) {
	cfg := froxelConfig()
	cfg.PhaseG = 0.3
	cfg.Depth = 2
	cfg.Ambient = impl.RGB{R: 0.1, G: 0.1, B: 0.1}
	first := newFroxelIntegrator(t, cfg)
	second := newFroxelIntegrator(t, cfg)
	for _, f := range []*impl.FroxelScatteringIntegrator{first, second} {
		mustBeginFrame(t, f)
		mustInjectDensity(t, f, 0, 0, 0, 0.75)
		mustInjectLight(t, f, 0, 0, 0, forwardLight(), impl.RGB{R: 0.4, G: 0.3, B: 0.2})
		mustInjectDensity(t, f, 0, 0, 1, 0.25)
		mustInjectLight(t, f, 0, 0, 1, forwardLight(), impl.RGB{R: 0.2, G: 0.1, B: 0.05})
		mustCommitFrame(t, f)
	}
	if a, b := mustRay(t, first, 0, 0), mustRay(t, second, 0, 0); a != b {
		t.Fatalf("rays = %+v vs %+v, want identical values", a, b)
	}
	straight := first.Phase(-1)
	oblique := first.Phase(-0.5)
	if straight <= oblique {
		t.Fatalf("phase(-1) = %v, want more than phase(-0.5) = %v", straight, oblique)
	}
	if oblique <= 0 {
		t.Fatalf("forward phase = %v, want a positive weight", oblique)
	}
}

func TestRayRejectsInvalidColumn(t *testing.T) {
	cfg := froxelConfig()
	cfg.Width = 2
	cfg.Height = 1
	f := newFroxelIntegrator(t, cfg)
	for _, col := range [][2]int{{-1, 0}, {2, 0}, {0, -1}, {0, 1}} {
		if _, err := f.Ray(col[0], col[1]); !errors.Is(err, impl.ErrInvalidRay) {
			t.Fatalf("Ray(%d, %d) error = %v, want ErrInvalidRay", col[0], col[1], err)
		}
	}
}

func TestRayReadsOnlyCommittedBuffer(t *testing.T) {
	cfg := froxelConfig()
	cfg.Ambient = impl.RGB{R: 0.5, G: 0.5, B: 0.5}
	f := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 1)
	mustCommitFrame(t, f)
	before := mustRay(t, f, 0, 0)
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 0.2)
	mustInjectDensity(t, f, 0, 0, 1, 5)
	during := mustRay(t, f, 0, 0)
	if during != before {
		t.Fatalf("ray during injection = %+v, want the committed %+v", during, before)
	}
	mustCommitFrame(t, f)
	after := mustRay(t, f, 0, 0)
	if after == before {
		t.Fatalf("ray after commit = %+v, want a different result", after)
	}
}

func TestSnapshotRestorePreservesGrid(t *testing.T) {
	cfg := froxelConfig()
	cfg.Ambient = impl.RGB{R: 0.2, G: 0.2, B: 0.2}
	f := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 0.5)
	mustInjectLight(t, f, 0, 0, 0, forwardLight(), impl.RGB{R: 0.6, G: 0.4, B: 0.2})
	mustCommitFrame(t, f)
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 0.25)
	mustInjectDensity(t, f, 0, 0, 1, 0.5)
	mustCommitFrame(t, f)
	before := mustRay(t, f, 0, 0)
	extBefore, err := f.ExtinctionAt(0, 0, 1)
	if err != nil {
		t.Fatalf("ExtinctionAt failed: %v", err)
	}
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newFroxelIntegrator(t, cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Frame() != f.Frame() {
		t.Fatalf("restored frame = %d, want %d", restored.Frame(), f.Frame())
	}
	if ext, err := restored.ExtinctionAt(0, 0, 1); err != nil || !froxelWithin(ext, extBefore, 1e-12) {
		t.Fatalf("restored extinction = %v/%v, want %v", ext, err, extBefore)
	}
	if after := mustRay(t, restored, 0, 0); after != before {
		t.Fatalf("restored ray = %+v, want %+v", after, before)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	f := newFroxelIntegrator(t, froxelConfig())
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 1)
	mustCommitFrame(t, f)
	before := mustRay(t, f, 0, 0)
	if err := f.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := f.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if f.Frame() != 1 {
		t.Fatalf("frame after bad restore = %d, want 1", f.Frame())
	}
	if after := mustRay(t, f, 0, 0); after != before {
		t.Fatalf("ray after bad restore = %+v, want %+v", after, before)
	}
}

func TestResetClearsGrid(t *testing.T) {
	cfg := froxelConfig()
	cfg.Ambient = impl.RGB{R: 0.5, G: 0.5, B: 0.5}
	f := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 1)
	mustCommitFrame(t, f)
	if err := f.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if f.Frame() != 0 {
		t.Fatalf("Frame = %d, want 0", f.Frame())
	}
	if ext, err := f.ExtinctionAt(0, 0, 0); err != nil || ext != 0 {
		t.Fatalf("extinction after reset = %v/%v, want 0/nil", ext, err)
	}
	if stats := f.Stats(); stats.Injections != 0 || stats.Rays != 0 || stats.Commits != 0 {
		t.Fatalf("stats after reset = %+v, want zero", stats)
	}
	ray := mustRay(t, f, 0, 0)
	if ray.Radiance != cfg.Ambient || ray.Transmittance != 1 {
		t.Fatalf("ray after reset = %+v, want the ambient term", ray)
	}
}

func TestStatsAndRayAll(t *testing.T) {
	cfg := froxelConfig()
	cfg.Width = 2
	cfg.Height = 1
	cfg.Ambient = impl.RGB{R: 0.1, G: 0.1, B: 0.1}
	f := newFroxelIntegrator(t, cfg)
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 1)
	mustInjectDensity(t, f, 1, 0, 0, 1)
	mustCommitFrame(t, f)
	mustBeginFrame(t, f)
	mustInjectDensity(t, f, 0, 0, 0, 1)
	mustCommitFrame(t, f)
	stats := f.Stats()
	if stats.Frame != 2 || stats.Injections != 1 || stats.Commits != 2 {
		t.Fatalf("stats = %+v, want frame 2 with one injection in the last frame", stats)
	}
	rays, err := f.RayAll()
	if err != nil {
		t.Fatalf("RayAll failed: %v", err)
	}
	if len(rays) != 2 || rays[0].X != 0 || rays[1].X != 1 {
		t.Fatalf("rays = %+v, want two columns in row major order", rays)
	}
	if rays[0].Radiance.R >= rays[1].Radiance.R {
		t.Fatalf("radiance = %v vs %v, want the shadowed column darker than the clear one", rays[0].Radiance.R, rays[1].Radiance.R)
	}
	if stats := f.Stats(); stats.Rays != 2 {
		t.Fatalf("ray count = %d, want 2", stats.Rays)
	}
	mustRay(t, f, 0, 0)
	if stats := f.Stats(); stats.Rays != 3 {
		t.Fatalf("ray count = %d, want 3 after one more ray", stats.Rays)
	}
}
