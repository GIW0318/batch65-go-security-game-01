package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"sync"
)

// Reasons recorded on candidate edges that cannot take part in a pairing.
const (
	RejectNormalAngle = "normal_angle"
	RejectUVSeam      = "uv_seam"
	RejectAreaRatio   = "area_ratio"
)

// Errors reported while registering geometry and while planning quads.
var (
	ErrInvalidConfig     = errors.New("invalid pairing configuration")
	ErrInvalidVertex     = errors.New("invalid vertex")
	ErrInvalidTriangle   = errors.New("invalid triangle")
	ErrDuplicateTriangle = errors.New("duplicate triangle")
	ErrNoTriangles       = errors.New("no triangles registered")
	ErrAdjacencyStale    = errors.New("adjacency is stale")
	ErrBadSnapshot       = errors.New("malformed pairing snapshot")
)

const snapshotMagic = "gsb-batch65-quad-pairing-v1"

// Vec3 is a position in scene space.
type Vec3 struct {
	X, Y, Z float64
}

// Vec2 is a texture coordinate.
type Vec2 struct {
	U, V float64
}

// QuadPairingConfig carries the pairing thresholds, the cost weights and the
// per-plan budgets.
type QuadPairingConfig struct {
	CoplanarDegrees float64
	MaxUVDelta      float64
	MaxAreaRatio    float64
	WeightAngle     float64
	WeightUV        float64
	WeightArea      float64
	MaxQuads        int
	MaxEdgeChecks   int
}

// QuadVertex is one corner of a produced quad.
type QuadVertex struct {
	Position Vec3
	UV       Vec2
}

// Quad is one triangle pair merged into a four corner polygon.
type Quad struct {
	Triangles [2]int
	Vertices  []QuadVertex
	Cost      float64
	Concave   bool
}

// QuadEdgeCandidate is one internal edge with its measured components and
// the decision taken for it.
type QuadEdgeCandidate struct {
	Edge        [2]int
	Triangles   [2]int
	NormalAngle float64
	UVDelta     float64
	AreaRatio   float64
	Cost        float64
	Accepted    bool
	Reason      string
}

// QuadPlan is the result of one pairing pass.
type QuadPlan struct {
	Quads      []Quad
	Unpaired   []int
	EdgeChecks int
	BudgetHit  bool
}

// QuadPairingStats reports the current planner occupancy.
type QuadPairingStats struct {
	Vertices  int
	Triangles int
	Edges     int
	Quads     int
	Unpaired  int
	PlanRuns  int
	Restores  int
}

type triangleRecord struct {
	Corners [3]int
	UVs     [3]Vec2
}

// edgeRecord stores the topology and measured quality of one internal edge.
// Key is the sorted pair of vertex indices; Tri is the ascending pair of
// triangle indices sharing the edge. SlotLo/SlotHi give, for each side, the
// corner slot that references Key[0]/Key[1]; OppSlot is the remaining corner.
type edgeRecord struct {
	Key       [2]int
	Tri       [2]int
	SlotLo    [2]int
	SlotHi    [2]int
	OppSlot   [2]int
	Areas     [2]float64
	Angle     float64
	UVDelta   float64
	AreaRatio float64
	Cost      float64
	Accepted  bool
	Reason    string
}

type snapshotTriangleDTO struct {
	Corners [3]int  `json:"corners"`
	UVs     [3]Vec2 `json:"uvs"`
}

type snapshotEdgeDTO struct {
	Key       [2]int     `json:"key"`
	Tri       [2]int     `json:"tri"`
	SlotLo    [2]int     `json:"slot_lo"`
	SlotHi    [2]int     `json:"slot_hi"`
	OppSlot   [2]int     `json:"opp_slot"`
	Areas     [2]float64 `json:"areas"`
	Angle     float64    `json:"angle"`
	UVDelta   float64    `json:"uv_delta"`
	AreaRatio float64    `json:"area_ratio"`
	Cost      float64    `json:"cost"`
	Accepted  bool       `json:"accepted"`
	Reason    string     `json:"reason"`
}

type snapshotDTO struct {
	Magic        string                `json:"magic"`
	Config       QuadPairingConfig     `json:"config"`
	Vertices     []Vec3                `json:"vertices"`
	Triangles    []snapshotTriangleDTO `json:"triangles"`
	Edges        []snapshotEdgeDTO     `json:"edges"`
	AdjBuilt     bool                  `json:"adj_built"`
	CheckedEdges int                   `json:"checked_edges"`
	HasPlan      bool                  `json:"has_plan"`
	Plan         QuadPlan              `json:"plan"`
	TriRev       uint64                `json:"tri_rev"`
	AdjTriRev    uint64                `json:"adj_tri_rev"`
	PlanTriRev   uint64                `json:"plan_tri_rev"`
	PlanRuns     int                   `json:"plan_runs"`
	Restores     int                   `json:"restores"`
}

// QuadPairingPlanner owns the vertex pool, the triangle table and the pairing
// result for one scene.
type QuadPairingPlanner struct {
	cfg QuadPairingConfig
	mu  sync.Mutex

	vertices  []Vec3
	triangles []triangleRecord

	adj       map[[2]int]*edgeRecord
	triRev    uint64
	adjTriRev uint64

	plan       QuadPlan
	hasPlan    bool
	planTriRev uint64
	planCfg    QuadPairingConfig

	planRuns int
	restores int
}

// NewQuadPairingPlanner builds an empty planner with the given configuration.
func NewQuadPairingPlanner(cfg QuadPairingConfig) *QuadPairingPlanner {
	return &QuadPairingPlanner{cfg: cfg}
}

// Config returns the configuration the planner was built with.
func (p *QuadPairingPlanner) Config() QuadPairingConfig {
	return p.cfg
}

// AddVertex appends one position to the pool and returns its index.
func (p *QuadPairingPlanner) AddVertex(pos Vec3) (int, error) {
	if !finiteFloat(pos.X) || !finiteFloat(pos.Y) || !finiteFloat(pos.Z) {
		return 0, ErrInvalidVertex
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	id := len(p.vertices)
	p.vertices = append(p.vertices, pos)
	return id, nil
}

// VertexCount returns the number of registered positions.
func (p *QuadPairingPlanner) VertexCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.vertices)
}

// RegisterTriangle adds one triangle with per corner UVs and returns its index.
func (p *QuadPairingPlanner) RegisterTriangle(a, b, c int, uva, uvb, uvc Vec2) (int, error) {
	if a < 0 || b < 0 || c < 0 {
		return 0, ErrInvalidTriangle
	}
	if a == b || a == c || b == c {
		return 0, ErrInvalidTriangle
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if a >= len(p.vertices) || b >= len(p.vertices) || c >= len(p.vertices) {
		return 0, ErrInvalidTriangle
	}
	canonical := cyclicCycleKey(a, b, c)
	for i := range p.triangles {
		tr := &p.triangles[i]
		if cyclicCycleKey(tr.Corners[0], tr.Corners[1], tr.Corners[2]) == canonical {
			return 0, ErrDuplicateTriangle
		}
	}
	id := len(p.triangles)
	p.triangles = append(p.triangles, triangleRecord{
		Corners: [3]int{a, b, c},
		UVs:     [3]Vec2{uva, uvb, uvc},
	})
	p.triRev++
	return id, nil
}

// TriangleCount returns the number of registered triangles.
func (p *QuadPairingPlanner) TriangleCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.triangles)
}

// BuildAdjacency rebuilds the shared edge table and returns the number of
// edges used by exactly two triangles.
func (p *QuadPairingPlanner) BuildAdjacency() (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.buildAdjacencyLocked(); err != nil {
		return 0, err
	}
	return len(p.adj), nil
}

// Candidates returns the internal edge candidates ordered by cost.
func (p *QuadPairingPlanner) Candidates() ([]QuadEdgeCandidate, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.adj == nil {
		if err := p.buildAdjacencyLocked(); err != nil {
			return nil, err
		}
	} else if p.adjTriRev != p.triRev {
		return nil, ErrAdjacencyStale
	}
	return p.sortedCandidatesLocked(), nil
}

// Plan pairs triangles one to one under the configured budgets.
func (p *QuadPairingPlanner) Plan() (QuadPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hasPlan && p.planTriRev == p.triRev && p.planCfg == p.cfg &&
		p.adj != nil && p.adjTriRev == p.triRev {
		return clonePlan(p.plan), nil
	}

	if p.adj == nil {
		if err := p.buildAdjacencyLocked(); err != nil {
			return QuadPlan{}, err
		}
	} else if p.adjTriRev != p.triRev {
		return QuadPlan{}, ErrAdjacencyStale
	}

	candidates := p.sortedCandidatesLocked()
	plan := p.runGreedyLocked(candidates)

	committed := clonePlan(plan)
	p.plan = committed
	p.hasPlan = true
	p.planTriRev = p.triRev
	p.planCfg = p.cfg
	p.planRuns++
	return clonePlan(committed), nil
}

// LastPlan returns the most recently committed plan.
func (p *QuadPairingPlanner) LastPlan() QuadPlan {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.hasPlan {
		return QuadPlan{}
	}
	return clonePlan(p.plan)
}

// Stats reports the pool and plan counters.
func (p *QuadPairingPlanner) Stats() QuadPairingStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	stats := QuadPairingStats{
		Vertices:  len(p.vertices),
		Triangles: len(p.triangles),
		Edges:     len(p.adj),
		PlanRuns:  p.planRuns,
		Restores:  p.restores,
	}
	if p.hasPlan {
		stats.Quads = len(p.plan.Quads)
		stats.Unpaired = len(p.plan.Unpaired)
	}
	return stats
}

// Snapshot exports the pool, triangles, adjacency and plan.
func (p *QuadPairingPlanner) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	dto := snapshotDTO{
		Magic:        snapshotMagic,
		Config:       p.cfg,
		Vertices:     append([]Vec3(nil), p.vertices...),
		Triangles:    make([]snapshotTriangleDTO, len(p.triangles)),
		Edges:        make([]snapshotEdgeDTO, 0, len(p.adj)),
		AdjBuilt:     p.adj != nil,
		CheckedEdges: p.plan.EdgeChecks,
		HasPlan:      p.hasPlan,
		Plan:         clonePlan(p.plan),
		TriRev:       p.triRev,
		AdjTriRev:    p.adjTriRev,
		PlanTriRev:   p.planTriRev,
		PlanRuns:     p.planRuns,
		Restores:     p.restores,
	}
	for i, tr := range p.triangles {
		dto.Triangles[i] = snapshotTriangleDTO{Corners: tr.Corners, UVs: tr.UVs}
	}
	for _, rec := range p.adj {
		dto.Edges = append(dto.Edges, snapshotEdgeDTO{
			Key:       rec.Key,
			Tri:       rec.Tri,
			SlotLo:    rec.SlotLo,
			SlotHi:    rec.SlotHi,
			OppSlot:   rec.OppSlot,
			Areas:     rec.Areas,
			Angle:     rec.Angle,
			UVDelta:   rec.UVDelta,
			AreaRatio: rec.AreaRatio,
			Cost:      rec.Cost,
			Accepted:  rec.Accepted,
			Reason:    rec.Reason,
		})
	}
	data, err := json.Marshal(dto)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole planner state from a snapshot.
func (p *QuadPairingPlanner) Restore(data []byte) error {
	var dto snapshotDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&dto); err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	vertices := append([]Vec3(nil), dto.Vertices...)
	triangles := make([]triangleRecord, len(dto.Triangles))
	for i, tr := range dto.Triangles {
		triangles[i] = triangleRecord{Corners: tr.Corners, UVs: tr.UVs}
	}
	var adj map[[2]int]*edgeRecord
	if dto.AdjBuilt {
		adj = make(map[[2]int]*edgeRecord, len(dto.Edges))
		for i := range dto.Edges {
			e := dto.Edges[i]
			adj[e.Key] = &edgeRecord{
				Key:       e.Key,
				Tri:       e.Tri,
				SlotLo:    e.SlotLo,
				SlotHi:    e.SlotHi,
				OppSlot:   e.OppSlot,
				Areas:     e.Areas,
				Angle:     e.Angle,
				UVDelta:   e.UVDelta,
				AreaRatio: e.AreaRatio,
				Cost:      e.Cost,
				Accepted:  e.Accepted,
				Reason:    e.Reason,
			}
		}
	}
	plan := clonePlan(dto.Plan)
	if plan.Quads == nil {
		plan.Quads = []Quad{}
	}
	if plan.Unpaired == nil {
		plan.Unpaired = []int{}
	}

	p.vertices = vertices
	p.triangles = triangles
	p.adj = adj
	p.triRev = dto.TriRev
	p.adjTriRev = dto.AdjTriRev
	p.plan = plan
	p.hasPlan = dto.HasPlan
	p.planTriRev = dto.PlanTriRev
	p.planCfg = dto.Config
	p.planRuns = dto.PlanRuns
	p.restores = dto.Restores + 1
	return nil
}

// Reset empties the planner while keeping the configuration.
func (p *QuadPairingPlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.vertices = nil
	p.triangles = nil
	p.adj = nil
	p.triRev = 0
	p.adjTriRev = 0
	p.plan = QuadPlan{}
	p.hasPlan = false
	p.planTriRev = 0
	p.planCfg = QuadPairingConfig{}
	p.planRuns = 0
	p.restores = 0
	return nil
}

func validateSnapshot(dto *snapshotDTO) error {
	if dto.Magic != snapshotMagic {
		return ErrBadSnapshot
	}
	vertexCount := len(dto.Vertices)
	for _, tr := range dto.Triangles {
		for _, id := range tr.Corners {
			if id < 0 || id >= vertexCount {
				return ErrBadSnapshot
			}
		}
		if tr.Corners[0] == tr.Corners[1] || tr.Corners[0] == tr.Corners[2] || tr.Corners[1] == tr.Corners[2] {
			return ErrBadSnapshot
		}
	}
	triangleCount := len(dto.Triangles)
	seenKeys := make(map[[2]int]bool, len(dto.Edges))
	for _, e := range dto.Edges {
		if e.Key[0] < 0 || e.Key[1] < 0 || e.Key[0] >= e.Key[1] {
			return ErrBadSnapshot
		}
		if seenKeys[e.Key] {
			return ErrBadSnapshot
		}
		seenKeys[e.Key] = true
		for _, ti := range e.Tri {
			if ti < 0 || ti >= triangleCount {
				return ErrBadSnapshot
			}
		}
		for _, slot := range e.SlotLo {
			if slot < 0 || slot > 2 {
				return ErrBadSnapshot
			}
		}
		for _, slot := range e.SlotHi {
			if slot < 0 || slot > 2 {
				return ErrBadSnapshot
			}
		}
		for _, slot := range e.OppSlot {
			if slot < 0 || slot > 2 {
				return ErrBadSnapshot
			}
		}
	}
	if dto.HasPlan {
		for _, q := range dto.Plan.Quads {
			for _, ti := range q.Triangles {
				if ti < 0 || ti >= triangleCount {
					return ErrBadSnapshot
				}
			}
		}
		for _, ti := range dto.Plan.Unpaired {
			if ti < 0 || ti >= triangleCount {
				return ErrBadSnapshot
			}
		}
	}
	return nil
}

func (p *QuadPairingPlanner) buildAdjacencyLocked() error {
	if len(p.triangles) == 0 {
		return ErrNoTriangles
	}

	type occurrence struct {
		triangle int
		slot     int
	}
	occurrences := make(map[[2]int][]occurrence)
	for ti := range p.triangles {
		corners := p.triangles[ti].Corners
		for k := 0; k < 3; k++ {
			key := sortedEdgeKey(corners[k], corners[(k+1)%3])
			occurrences[key] = append(occurrences[key], occurrence{triangle: ti, slot: k})
		}
	}

	adj := make(map[[2]int]*edgeRecord)
	for key, list := range occurrences {
		if len(list) != 2 {
			continue
		}
		first, second := list[0], list[1]
		if first.triangle > second.triangle {
			first, second = second, first
		}
		rec := &edgeRecord{Key: key, Tri: [2]int{first.triangle, second.triangle}}

		for side, occ := range [2]occurrence{first, second} {
			tr := &p.triangles[occ.triangle]
			for slot := 0; slot < 3; slot++ {
				switch tr.Corners[slot] {
				case key[0]:
					rec.SlotLo[side] = slot
				case key[1]:
					rec.SlotHi[side] = slot
				}
			}
			rec.OppSlot[side] = 3 - rec.SlotLo[side] - rec.SlotHi[side]
		}

		n0, area0 := triangleNormalArea(p.vertices, p.triangles[rec.Tri[0]])
		n1, area1 := triangleNormalArea(p.vertices, p.triangles[rec.Tri[1]])
		rec.Areas = [2]float64{area0, area1}
		rec.Angle = normalAngleDegrees(n0, n1)
		uvAt := func(side int, endpoint int) Vec2 {
			tr := &p.triangles[rec.Tri[side]]
			slot := rec.SlotLo[side]
			if endpoint == 1 {
				slot = rec.SlotHi[side]
			}
			return tr.UVs[slot]
		}
		deltaLo := uvDistance(uvAt(0, 0), uvAt(1, 0))
		deltaHi := uvDistance(uvAt(0, 1), uvAt(1, 1))
		rec.UVDelta = math.Max(deltaLo, deltaHi)
		rec.AreaRatio = areaRatio(area0, area1)

		switch {
		case rec.Angle > p.cfg.CoplanarDegrees:
			rec.Accepted = false
			rec.Reason = RejectNormalAngle
		case rec.UVDelta > p.cfg.MaxUVDelta:
			rec.Accepted = false
			rec.Reason = RejectUVSeam
		case rec.AreaRatio > p.cfg.MaxAreaRatio:
			rec.Accepted = false
			rec.Reason = RejectAreaRatio
		default:
			rec.Accepted = true
			rec.Reason = ""
		}
		rec.Cost = p.edgeCost(rec)
		adj[key] = rec
	}

	p.adj = adj
	p.adjTriRev = p.triRev
	return nil
}

func (p *QuadPairingPlanner) edgeCost(rec *edgeRecord) float64 {
	angleComponent := normalizedComponent(rec.Angle, p.cfg.CoplanarDegrees)
	uvComponent := normalizedComponent(rec.UVDelta, p.cfg.MaxUVDelta)
	areaComponent := normalizedComponent(rec.AreaRatio-1, p.cfg.MaxAreaRatio-1)
	return p.cfg.WeightAngle*angleComponent +
		p.cfg.WeightUV*uvComponent +
		p.cfg.WeightArea*areaComponent
}

func (p *QuadPairingPlanner) sortedCandidatesLocked() []QuadEdgeCandidate {
	candidates := make([]QuadEdgeCandidate, 0, len(p.adj))
	for _, rec := range p.adj {
		candidates = append(candidates, QuadEdgeCandidate{
			Edge:        rec.Key,
			Triangles:   rec.Tri,
			NormalAngle: rec.Angle,
			UVDelta:     rec.UVDelta,
			AreaRatio:   rec.AreaRatio,
			Cost:        rec.Cost,
			Accepted:    rec.Accepted,
			Reason:      rec.Reason,
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Cost != b.Cost {
			return a.Cost < b.Cost
		}
		if a.Triangles[0] != b.Triangles[0] {
			return a.Triangles[0] < b.Triangles[0]
		}
		if a.Edge[0] != b.Edge[0] {
			return a.Edge[0] < b.Edge[0]
		}
		return a.Edge[1] < b.Edge[1]
	})
	return candidates
}

func (p *QuadPairingPlanner) runGreedyLocked(candidates []QuadEdgeCandidate) QuadPlan {
	occupied := make([]bool, len(p.triangles))
	quads := make([]Quad, 0)
	edgeChecks := 0
	budgetHit := false

	for i := range candidates {
		candidate := candidates[i]
		if edgeChecks >= p.cfg.MaxEdgeChecks {
			budgetHit = true
			break
		}
		if len(quads) >= p.cfg.MaxQuads {
			budgetHit = true
			break
		}
		edgeChecks++

		if !candidate.Accepted {
			continue
		}
		first := candidate.Triangles[0]
		second := candidate.Triangles[1]
		if occupied[first] || occupied[second] {
			continue
		}

		rec := p.adj[candidate.Edge]
		quad := p.buildQuad(rec)
		quads = append(quads, quad)
		occupied[first] = true
		occupied[second] = true

		if len(quads) >= p.cfg.MaxQuads {
			budgetHit = true
			break
		}
	}

	unpaired := make([]int, 0)
	for ti := range p.triangles {
		if !occupied[ti] {
			unpaired = append(unpaired, ti)
		}
	}

	return QuadPlan{
		Quads:      quads,
		Unpaired:   unpaired,
		EdgeChecks: edgeChecks,
		BudgetHit:  budgetHit,
	}
}

// buildQuad assembles the four corners of the merged polygon. The three big
// triangle corners keep the big triangle's cyclic registration order (a cyclic
// rotation only), so the quad winding follows the larger triangle; the small
// side contributes its own opposite corner and that corner's own UV.
func (p *QuadPairingPlanner) buildQuad(rec *edgeRecord) Quad {
	bigSide := 0
	if rec.Areas[1] > rec.Areas[0] {
		bigSide = 1
	}
	smallSide := 1 - bigSide

	bigTriangle := p.triangles[rec.Tri[bigSide]]
	sharedSlot := -1
	for k := 0; k < 3; k++ {
		from := bigTriangle.Corners[k]
		to := bigTriangle.Corners[(k+1)%3]
		if (from == rec.Key[0] && to == rec.Key[1]) ||
			(from == rec.Key[1] && to == rec.Key[0]) {
			sharedSlot = k
			break
		}
	}
	if sharedSlot < 0 {
		sharedSlot = rec.SlotLo[bigSide]
	}
	destinationSlot := (sharedSlot + 1) % 3
	oppositeSlot := (sharedSlot + 2) % 3

	smallTriangle := p.triangles[rec.Tri[smallSide]]
	smallOppositeSlot := rec.OppSlot[smallSide]

	vertices := []QuadVertex{
		{
			Position: p.vertices[bigTriangle.Corners[destinationSlot]],
			UV:       bigTriangle.UVs[destinationSlot],
		},
		{
			Position: p.vertices[bigTriangle.Corners[oppositeSlot]],
			UV:       bigTriangle.UVs[oppositeSlot],
		},
		{
			Position: p.vertices[bigTriangle.Corners[sharedSlot]],
			UV:       bigTriangle.UVs[sharedSlot],
		},
		{
			Position: p.vertices[smallTriangle.Corners[smallOppositeSlot]],
			UV:       smallTriangle.UVs[smallOppositeSlot],
		},
	}

	quad := Quad{
		Triangles: rec.Tri,
		Vertices:  vertices,
		Cost:      rec.Cost,
		Concave:   quadIsConcave(vertices),
	}
	return quad
}

func clonePlan(plan QuadPlan) QuadPlan {
	cloned := plan
	if plan.Quads != nil {
		cloned.Quads = make([]Quad, len(plan.Quads))
		for i, quad := range plan.Quads {
			if quad.Vertices != nil {
				quad.Vertices = append([]QuadVertex(nil), quad.Vertices...)
			}
			cloned.Quads[i] = quad
		}
	}
	if plan.Unpaired != nil {
		cloned.Unpaired = append([]int(nil), plan.Unpaired...)
	}
	return cloned
}

func sortedEdgeKey(a, b int) [2]int {
	if a <= b {
		return [2]int{a, b}
	}
	return [2]int{b, a}
}

// cyclicCycleKey canonicalizes an orientation-preserving triangle cycle by
// rotating it so its smallest vertex index comes first. Reversed cycles keep a
// different key.
func cyclicCycleKey(a, b, c int) [3]int {
	if a <= b && a <= c {
		return [3]int{a, b, c}
	}
	if b <= a && b <= c {
		return [3]int{b, c, a}
	}
	return [3]int{c, a, b}
}

func finiteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func subVec3(a, b Vec3) Vec3 {
	return Vec3{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z}
}

func crossVec3(a, b Vec3) Vec3 {
	return Vec3{
		X: a.Y*b.Z - a.Z*b.Y,
		Y: a.Z*b.X - a.X*b.Z,
		Z: a.X*b.Y - a.Y*b.X,
	}
}

func dotVec3(a, b Vec3) float64 {
	return a.X*b.X + a.Y*b.Y + a.Z*b.Z
}

func lengthVec3(a Vec3) float64 {
	return math.Hypot(math.Hypot(a.X, a.Y), a.Z)
}

func triangleNormalArea(vertices []Vec3, tr triangleRecord) (Vec3, float64) {
	origin := vertices[tr.Corners[0]]
	edgeAB := subVec3(vertices[tr.Corners[1]], origin)
	edgeAC := subVec3(vertices[tr.Corners[2]], origin)
	normal := crossVec3(edgeAB, edgeAC)
	return normal, 0.5 * lengthVec3(normal)
}

func normalAngleDegrees(first, second Vec3) float64 {
	firstLength := lengthVec3(first)
	secondLength := lengthVec3(second)
	if firstLength == 0 || secondLength == 0 {
		return 0
	}
	cosine := dotVec3(first, second) / (firstLength * secondLength)
	if cosine > 1 {
		cosine = 1
	} else if cosine < -1 {
		cosine = -1
	}
	return math.Acos(cosine) * 180 / math.Pi
}

func uvDistance(first, second Vec2) float64 {
	return math.Hypot(first.U-second.U, first.V-second.V)
}

func areaRatio(first, second float64) float64 {
	if first <= 0 && second <= 0 {
		return 1
	}
	larger := math.Max(first, second)
	smaller := math.Min(first, second)
	if smaller <= 0 {
		return math.Inf(1)
	}
	return larger / smaller
}

func normalizedComponent(value, scale float64) float64 {
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return 0
	}
	normalized := value / scale
	if math.IsNaN(normalized) {
		return 0
	}
	return normalized
}

// quadIsConcave reports whether the ordered four corners make a concave
// polygon. Turn signs are measured against the Newell normal of the quad.
func quadIsConcave(vertices []QuadVertex) bool {
	if len(vertices) != 4 {
		return false
	}
	var normal Vec3
	for i := 0; i < 4; i++ {
		current := vertices[i].Position
		next := vertices[(i+1)%4].Position
		normal.X += (current.Y - next.Y) * (current.Z + next.Z)
		normal.Y += (current.Z - next.Z) * (current.X + next.X)
		normal.Z += (current.X - next.X) * (current.Y + next.Y)
	}

	turnSign := 0
	const epsilon = 1e-12
	for i := 0; i < 4; i++ {
		previous := vertices[(i+3)%4].Position
		current := vertices[i].Position
		next := vertices[(i+1)%4].Position
		incoming := subVec3(current, previous)
		outgoing := subVec3(next, current)
		turn := dotVec3(crossVec3(incoming, outgoing), normal)
		if math.Abs(turn) <= epsilon {
			continue
		}
		sign := 1
		if turn < 0 {
			sign = -1
		}
		if turnSign == 0 {
			turnSign = sign
		} else if sign != turnSign {
			return true
		}
	}
	return false
}
