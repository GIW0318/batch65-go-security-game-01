package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch65-go-game-render-01"
)

const pairingEpsilon = 1e-9

func pairingConfig() impl.QuadPairingConfig {
	return impl.QuadPairingConfig{
		CoplanarDegrees: 5,
		MaxUVDelta:      0.05,
		MaxAreaRatio:    1.5,
		WeightAngle:     1,
		WeightUV:        1,
		WeightArea:      1,
		MaxQuads:        8,
		MaxEdgeChecks:   16,
	}
}

func newPairingPlanner(t *testing.T) *impl.QuadPairingPlanner {
	t.Helper()
	return impl.NewQuadPairingPlanner(pairingConfig())
}

func mustPairingVertex(t *testing.T, p *impl.QuadPairingPlanner, x, y, z float64) int {
	t.Helper()
	id, err := p.AddVertex(impl.Vec3{X: x, Y: y, Z: z})
	if err != nil {
		t.Fatalf("AddVertex(%.2f, %.2f, %.2f) failed: %v", x, y, z, err)
	}
	return id
}

func mustPairingTriangle(t *testing.T, p *impl.QuadPairingPlanner, a, b, c int, uvs [3]impl.Vec2) int {
	t.Helper()
	id, err := p.RegisterTriangle(a, b, c, uvs[0], uvs[1], uvs[2])
	if err != nil {
		t.Fatalf("RegisterTriangle(%d, %d, %d) failed: %v", a, b, c, err)
	}
	return id
}

func mustAdjacency(t *testing.T, p *impl.QuadPairingPlanner) int {
	t.Helper()
	edges, err := p.BuildAdjacency()
	if err != nil {
		t.Fatalf("BuildAdjacency failed: %v", err)
	}
	return edges
}

func mustCandidates(t *testing.T, p *impl.QuadPairingPlanner) []impl.QuadEdgeCandidate {
	t.Helper()
	cands, err := p.Candidates()
	if err != nil {
		t.Fatalf("Candidates failed: %v", err)
	}
	return cands
}

func mustPairingPlan(t *testing.T, p *impl.QuadPairingPlanner) impl.QuadPlan {
	t.Helper()
	plan, err := p.Plan()
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	return plan
}

func addCoplanarCell(t *testing.T, p *impl.QuadPairingPlanner, baseX, baseY float64) [2]int {
	t.Helper()
	v0 := mustPairingVertex(t, p, baseX, baseY, 0)
	v1 := mustPairingVertex(t, p, baseX+1, baseY, 0)
	v2 := mustPairingVertex(t, p, baseX+1, baseY+1, 0)
	v3 := mustPairingVertex(t, p, baseX, baseY+1, 0)
	t0 := mustPairingTriangle(t, p, v0, v1, v2, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 1, V: 1}})
	t1 := mustPairingTriangle(t, p, v0, v2, v3, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 1}, {U: 0, V: 1}})
	return [2]int{t0, t1}
}

func TestConfigAndVertexValidation(t *testing.T) {
	p := newPairingPlanner(t)
	if got := p.Config(); got.CoplanarDegrees != 5 || got.MaxEdgeChecks != 16 {
		t.Fatalf("Config = %+v, want the configured thresholds", got)
	}
	if _, err := p.AddVertex(impl.Vec3{X: math.NaN()}); !errors.Is(err, impl.ErrInvalidVertex) {
		t.Fatalf("NaN vertex error = %v, want ErrInvalidVertex", err)
	}
	if _, err := p.AddVertex(impl.Vec3{Z: math.Inf(1)}); !errors.Is(err, impl.ErrInvalidVertex) {
		t.Fatalf("Inf vertex error = %v, want ErrInvalidVertex", err)
	}
	if p.VertexCount() != 0 {
		t.Fatalf("VertexCount = %d, want 0 after rejected vertices", p.VertexCount())
	}
}

func TestAddVertexReturnsSequentialIndices(t *testing.T) {
	p := newPairingPlanner(t)
	for i := 0; i < 4; i++ {
		if id := mustPairingVertex(t, p, float64(i), 0, 0); id != i {
			t.Fatalf("vertex id = %d, want %d", id, i)
		}
	}
	if p.VertexCount() != 4 {
		t.Fatalf("VertexCount = %d, want 4", p.VertexCount())
	}
}

func TestRegisterTriangleValidates(t *testing.T) {
	p := newPairingPlanner(t)
	mustPairingVertex(t, p, 0, 0, 0)
	mustPairingVertex(t, p, 1, 0, 0)
	mustPairingVertex(t, p, 0, 1, 0)
	uv := [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 0, V: 1}}
	if _, err := p.RegisterTriangle(0, 1, 9, uv[0], uv[1], uv[2]); !errors.Is(err, impl.ErrInvalidTriangle) {
		t.Fatalf("out of range triangle error = %v, want ErrInvalidTriangle", err)
	}
	if _, err := p.RegisterTriangle(0, 0, 1, uv[0], uv[1], uv[2]); !errors.Is(err, impl.ErrInvalidTriangle) {
		t.Fatalf("repeated corner error = %v, want ErrInvalidTriangle", err)
	}
	if _, err := p.RegisterTriangle(-1, 1, 2, uv[0], uv[1], uv[2]); !errors.Is(err, impl.ErrInvalidTriangle) {
		t.Fatalf("negative corner error = %v, want ErrInvalidTriangle", err)
	}
	if id := mustPairingTriangle(t, p, 0, 1, 2, uv); id != 0 {
		t.Fatalf("triangle id = %d, want 0", id)
	}
	if p.TriangleCount() != 1 {
		t.Fatalf("TriangleCount = %d, want 1", p.TriangleCount())
	}
}

func TestRegisterTriangleRejectsDuplicates(t *testing.T) {
	p := newPairingPlanner(t)
	mustPairingVertex(t, p, 0, 0, 0)
	mustPairingVertex(t, p, 1, 0, 0)
	mustPairingVertex(t, p, 0, 1, 0)
	uv := [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 0, V: 1}}
	mustPairingTriangle(t, p, 0, 1, 2, uv)
	if _, err := p.RegisterTriangle(1, 2, 0, uv[1], uv[2], uv[0]); !errors.Is(err, impl.ErrDuplicateTriangle) {
		t.Fatalf("cyclic duplicate error = %v, want ErrDuplicateTriangle", err)
	}
	if _, err := p.RegisterTriangle(2, 0, 1, uv[2], uv[0], uv[1]); !errors.Is(err, impl.ErrDuplicateTriangle) {
		t.Fatalf("second cyclic duplicate error = %v, want ErrDuplicateTriangle", err)
	}
	if p.TriangleCount() != 1 {
		t.Fatalf("TriangleCount = %d, want 1 after duplicates", p.TriangleCount())
	}
}

func TestBuildAdjacencyCountsSharedEdges(t *testing.T) {
	p := newPairingPlanner(t)
	addCoplanarCell(t, p, 0, 0)
	v4 := mustPairingVertex(t, p, 4, 0, 0)
	v5 := mustPairingVertex(t, p, 5, 0, 0)
	v6 := mustPairingVertex(t, p, 4, 1, 0)
	mustPairingTriangle(t, p, v4, v5, v6, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 0, V: 1}})
	if edges := mustAdjacency(t, p); edges != 1 {
		t.Fatalf("BuildAdjacency = %d, want 1 shared edge", edges)
	}
	if p.TriangleCount() != 3 {
		t.Fatalf("TriangleCount = %d, want 3", p.TriangleCount())
	}
	if cands := mustCandidates(t, p); len(cands) != 1 || !cands[0].Accepted {
		t.Fatalf("candidates = %+v, want one accepted internal edge", cands)
	}
}

func TestCandidatesRejectsNormalAngle(t *testing.T) {
	p := newPairingPlanner(t)
	v0 := mustPairingVertex(t, p, 0, 0, 0)
	v1 := mustPairingVertex(t, p, 1, 0, 0)
	v2 := mustPairingVertex(t, p, 0, 1, 0)
	v3 := mustPairingVertex(t, p, 0, 0, 1)
	mustPairingTriangle(t, p, v0, v1, v2, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 0, V: 1}})
	mustPairingTriangle(t, p, v0, v1, v3, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 0, V: 1}})
	mustAdjacency(t, p)
	cands := mustCandidates(t, p)
	if len(cands) != 1 {
		t.Fatalf("candidate count = %d, want 1", len(cands))
	}
	cand := cands[0]
	if cand.Accepted || cand.Reason != impl.RejectNormalAngle {
		t.Fatalf("candidate = %+v, want rejected for normal angle", cand)
	}
	if math.Abs(cand.NormalAngle-90) > 1e-6 {
		t.Fatalf("normal angle = %.6f, want 90 degrees", cand.NormalAngle)
	}
}

func TestCandidatesRejectsUVSeam(t *testing.T) {
	p := newPairingPlanner(t)
	v0 := mustPairingVertex(t, p, 0, 0, 0)
	v1 := mustPairingVertex(t, p, 1, 0, 0)
	v2 := mustPairingVertex(t, p, 1, 1, 0)
	v3 := mustPairingVertex(t, p, 0, 1, 0)
	mustPairingTriangle(t, p, v0, v1, v2, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 1, V: 1}})
	mustPairingTriangle(t, p, v0, v2, v3, [3]impl.Vec2{{U: 0.5, V: 0.5}, {U: 1.5, V: 1.5}, {U: 0, V: 1}})
	mustAdjacency(t, p)
	cands := mustCandidates(t, p)
	if len(cands) != 1 {
		t.Fatalf("candidate count = %d, want 1", len(cands))
	}
	cand := cands[0]
	if cand.Accepted || cand.Reason != impl.RejectUVSeam {
		t.Fatalf("candidate = %+v, want rejected for a UV seam", cand)
	}
	if cand.UVDelta <= 0.05 {
		t.Fatalf("UV delta = %.6f, want a value above the configured limit", cand.UVDelta)
	}
}

func TestCandidatesRejectsAreaRatio(t *testing.T) {
	p := newPairingPlanner(t)
	v0 := mustPairingVertex(t, p, 0, 0, 0)
	v1 := mustPairingVertex(t, p, 1, 0, 0)
	v2 := mustPairingVertex(t, p, 1, 1, 0)
	v3 := mustPairingVertex(t, p, 0.51, 0.49, 0)
	mustPairingTriangle(t, p, v0, v1, v2, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 1, V: 1}})
	mustPairingTriangle(t, p, v0, v3, v2, [3]impl.Vec2{{U: 0.02, V: 0}, {U: 0.53, V: 0.49}, {U: 1.02, V: 1}})
	mustAdjacency(t, p)
	cands := mustCandidates(t, p)
	if len(cands) != 1 {
		t.Fatalf("candidate count = %d, want 1", len(cands))
	}
	cand := cands[0]
	if cand.Accepted || cand.Reason != impl.RejectAreaRatio {
		t.Fatalf("candidate = %+v, want rejected for the area ratio", cand)
	}
	if cand.AreaRatio < 1.5 {
		t.Fatalf("area ratio = %.3f, want a value above the configured limit", cand.AreaRatio)
	}
}

func TestCandidatesOrderedByCostThenTriangle(t *testing.T) {
	p := newPairingPlanner(t)
	first := addCoplanarCell(t, p, 0, 0)
	second := addCoplanarCell(t, p, 3, 0)
	if edges := mustAdjacency(t, p); edges != 2 {
		t.Fatalf("BuildAdjacency = %d, want 2 shared edges", edges)
	}
	cands := mustCandidates(t, p)
	if len(cands) != 2 {
		t.Fatalf("candidate count = %d, want 2", len(cands))
	}
	for i := 1; i < len(cands); i++ {
		if cands[i-1].Cost > cands[i].Cost+pairingEpsilon {
			t.Fatalf("candidates are not ordered by cost: %+v", cands)
		}
	}
	wantPairs := [][2]int{{first[0], first[1]}, {second[0], second[1]}}
	for i, want := range wantPairs {
		if cands[i].Triangles != want {
			t.Fatalf("candidate %d = %+v, want triangles %v after the tie break", i, cands[i], want)
		}
	}
}

func TestPlanPairsCoplanarTriangles(t *testing.T) {
	p := newPairingPlanner(t)
	cell := addCoplanarCell(t, p, 0, 0)
	mustAdjacency(t, p)
	plan := mustPairingPlan(t, p)
	if len(plan.Quads) != 1 {
		t.Fatalf("quads = %d, want 1", len(plan.Quads))
	}
	quad := plan.Quads[0]
	if quad.Triangles != [2]int{cell[0], cell[1]} {
		t.Fatalf("quad triangles = %v, want %v", quad.Triangles, cell)
	}
	if len(quad.Vertices) != 4 {
		t.Fatalf("quad vertex count = %d, want 4", len(quad.Vertices))
	}
	if len(plan.Unpaired) != 0 {
		t.Fatalf("unpaired = %v, want none", plan.Unpaired)
	}
	if plan.EdgeChecks != 1 || plan.BudgetHit {
		t.Fatalf("plan = %+v, want one checked edge and no budget hit", plan)
	}
	if again := p.LastPlan(); len(again.Quads) != 1 || again.Quads[0].Triangles != quad.Triangles {
		t.Fatalf("LastPlan = %+v, want the committed quad", again)
	}
}

func TestPlanChainPairsOnlyOnce(t *testing.T) {
	p := newPairingPlanner(t)
	v0 := mustPairingVertex(t, p, 0, 0, 0)
	v1 := mustPairingVertex(t, p, 1, 0, 0)
	v2 := mustPairingVertex(t, p, 1, 1, 0)
	v3 := mustPairingVertex(t, p, 0, 1, 0)
	v4 := mustPairingVertex(t, p, 0, 2, 0)
	mustPairingTriangle(t, p, v0, v1, v2, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 1, V: 1}})
	mustPairingTriangle(t, p, v0, v2, v3, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 1}, {U: 0, V: 1}})
	mustPairingTriangle(t, p, v2, v4, v3, [3]impl.Vec2{{U: 1, V: 1}, {U: 1, V: 2}, {U: 0, V: 1}})
	if edges := mustAdjacency(t, p); edges != 2 {
		t.Fatalf("BuildAdjacency = %d, want 2 shared edges", edges)
	}
	plan := mustPairingPlan(t, p)
	if len(plan.Quads) != 1 {
		t.Fatalf("quads = %d, want exactly 1 for a three triangle chain", len(plan.Quads))
	}
	if plan.Quads[0].Triangles != [2]int{0, 1} {
		t.Fatalf("quad triangles = %v, want the lowest triangle pair", plan.Quads[0].Triangles)
	}
	if len(plan.Unpaired) != 1 || plan.Unpaired[0] != 2 {
		t.Fatalf("unpaired = %v, want [2]", plan.Unpaired)
	}
	if plan.EdgeChecks != 2 {
		t.Fatalf("edge checks = %d, want 2", plan.EdgeChecks)
	}
}

func TestPlanQuadBudget(t *testing.T) {
	cfg := pairingConfig()
	cfg.MaxQuads = 1
	p := impl.NewQuadPairingPlanner(cfg)
	addCoplanarCell(t, p, 0, 0)
	addCoplanarCell(t, p, 3, 0)
	mustAdjacency(t, p)
	plan := mustPairingPlan(t, p)
	if len(plan.Quads) != 1 {
		t.Fatalf("quads = %d, want 1 under the quad budget", len(plan.Quads))
	}
	if plan.Quads[0].Triangles != [2]int{0, 1} {
		t.Fatalf("quad triangles = %v, want the lowest triangle pair", plan.Quads[0].Triangles)
	}
	if len(plan.Unpaired) != 2 || plan.Unpaired[0] != 2 || plan.Unpaired[1] != 3 {
		t.Fatalf("unpaired = %v, want [2 3]", plan.Unpaired)
	}
	if !plan.BudgetHit {
		t.Fatal("BudgetHit = false, want true when the quad budget stops the pass")
	}
}

func TestPlanEdgeCheckBudget(t *testing.T) {
	cfg := pairingConfig()
	cfg.MaxEdgeChecks = 1
	p := impl.NewQuadPairingPlanner(cfg)
	addCoplanarCell(t, p, 0, 0)
	addCoplanarCell(t, p, 3, 0)
	mustAdjacency(t, p)
	plan := mustPairingPlan(t, p)
	if plan.EdgeChecks != 1 {
		t.Fatalf("edge checks = %d, want 1", plan.EdgeChecks)
	}
	if len(plan.Quads) != 1 || len(plan.Unpaired) != 2 {
		t.Fatalf("plan = %+v, want one quad and two unpaired triangles", plan)
	}
	if !plan.BudgetHit {
		t.Fatal("BudgetHit = false, want true when the edge check budget is reached")
	}
}

func TestPlanIsAtomicOnStaleAdjacency(t *testing.T) {
	p := newPairingPlanner(t)
	addCoplanarCell(t, p, 0, 0)
	mustAdjacency(t, p)
	first := mustPairingPlan(t, p)
	if len(first.Quads) != 1 {
		t.Fatalf("first plan quads = %d, want 1", len(first.Quads))
	}
	v4 := mustPairingVertex(t, p, 6, 0, 0)
	v5 := mustPairingVertex(t, p, 7, 0, 0)
	v6 := mustPairingVertex(t, p, 6, 1, 0)
	mustPairingTriangle(t, p, v4, v5, v6, [3]impl.Vec2{{U: 0, V: 0}, {U: 1, V: 0}, {U: 0, V: 1}})
	if _, err := p.Plan(); !errors.Is(err, impl.ErrAdjacencyStale) {
		t.Fatalf("plan after new triangle error = %v, want ErrAdjacencyStale", err)
	}
	last := p.LastPlan()
	if len(last.Quads) != 1 || last.Quads[0].Triangles != first.Quads[0].Triangles {
		t.Fatalf("LastPlan = %+v, want the previously committed plan", last)
	}
	stats := p.Stats()
	if stats.Quads != 1 || stats.PlanRuns != 1 {
		t.Fatalf("stats = %+v, want one quad and one plan run", stats)
	}
}

func TestSnapshotRestoreKeepsPlan(t *testing.T) {
	p := newPairingPlanner(t)
	addCoplanarCell(t, p, 0, 0)
	mustAdjacency(t, p)
	mustPairingPlan(t, p)
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPairingPlanner(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.Quads != 1 || stats.PlanRuns != 1 || stats.Triangles != 2 {
		t.Fatalf("restored stats = %+v, want the committed plan and triangles", stats)
	}
	if last := restored.LastPlan(); len(last.Quads) != 1 || last.Quads[0].Triangles != [2]int{0, 1} {
		t.Fatalf("restored LastPlan = %+v, want the committed quad", last)
	}
	again := mustPairingPlan(t, restored)
	if len(again.Quads) != 1 {
		t.Fatalf("plan after restore quads = %d, want 1", len(again.Quads))
	}
	if stats := restored.Stats(); stats.PlanRuns != 1 {
		t.Fatalf("plan runs after restore = %d, want no recomputation", stats.PlanRuns)
	}
	if err := restored.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if stats := restored.Stats(); stats.Quads != 1 {
		t.Fatalf("stats after bad restore = %+v, want the committed plan", stats)
	}
}
