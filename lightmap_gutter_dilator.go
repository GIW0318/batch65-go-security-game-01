package task

import (
	"bytes"
	"encoding/gob"
	"errors"
	"math"
	"sort"
	"sync"
)

// Errors reported while registering charts, dilating gutters and exchanging
// snapshots.
var (
	ErrInvalidAtlas  = errors.New("invalid lightmap atlas")
	ErrInvalidChart  = errors.New("invalid lightmap chart")
	ErrChartExists   = errors.New("lightmap chart already exists")
	ErrChartNotFound = errors.New("lightmap chart not found")
	ErrChartOverlap  = errors.New("lightmap chart content overlap")
	ErrRingBudget    = errors.New("lightmap ring budget exhausted")
	ErrOutOfAtlas    = errors.New("lightmap texel outside atlas")
	ErrOccupiedTexel = errors.New("lightmap texel already occupied")
	ErrBadSnapshot   = errors.New("malformed lightmap snapshot")
)

const (
	gutterSnapshotMagic   = "gsb/batch65-go-game-render-08/lightmap-gutter-snapshot\n"
	gutterSnapshotVersion = 1
)

// GutterConfig carries the atlas size and the per-chart ring budget.
type GutterConfig struct {
	AtlasWidth       int
	AtlasHeight      int
	MaxRingsPerChart int
}

// ChartSpec describes one chart, its content texels and its gutter width.
type ChartSpec struct {
	ChartID int
	X       int
	Y       int
	Width   int
	Height  int
	Gutter  int
	Values  []float64
	Mask    []bool
}

// ChartInfo reports the registered geometry of one chart.
type ChartInfo struct {
	ChartID        int
	X              int
	Y              int
	Width          int
	Height         int
	Gutter         int
	ValidTexels    int
	BoundaryTexels int
	GutterTexels   int
}

// ChartRings reports how many rings one chart wrote in one dilation call.
type ChartRings struct {
	ChartID int
	Rings   int
	Writes  int
}

// DilateReport summarises one dilation call across charts.
type DilateReport struct {
	Charts []ChartRings
	Writes int
	Shared int
}

// DilateStats reports chart, boundary, gutter, shared and write counts.
type DilateStats struct {
	Charts             int
	BoundaryTexels     int
	GutterTexels       int
	SharedGutterTexels int
	RingWrites         int
}

type gutterRect struct {
	minX int
	minY int
	maxX int
	maxY int
}

func rectsOverlap(a, b gutterRect) bool {
	return a.minX <= b.maxX && a.maxX >= b.minX &&
		a.minY <= b.maxY && a.maxY >= b.minY
}

func safeTexelCount(width, height int) (int, bool) {
	if width <= 0 || height <= 0 {
		return 0, false
	}
	const maxInt = int(^uint(0) >> 1)
	if width > maxInt/height {
		return 0, false
	}
	return width * height, true
}

func cloneFloat64Slice(values []float64) []float64 {
	if values == nil {
		return nil
	}
	cloned := make([]float64, len(values))
	copy(cloned, values)
	return cloned
}

func cloneBoolSlice(values []bool) []bool {
	if values == nil {
		return nil
	}
	cloned := make([]bool, len(values))
	copy(cloned, values)
	return cloned
}

func cloneChartSpec(spec ChartSpec) ChartSpec {
	cloned := spec
	cloned.Values = cloneFloat64Slice(spec.Values)
	cloned.Mask = cloneBoolSlice(spec.Mask)
	return cloned
}

func contentRectangle(spec ChartSpec) gutterRect {
	return gutterRect{
		minX: spec.X,
		minY: spec.Y,
		maxX: spec.X + spec.Width - 1,
		maxY: spec.Y + spec.Height - 1,
	}
}

func clippedReserveRectangle(cfg GutterConfig, spec ChartSpec) gutterRect {
	minX := 0
	if spec.Gutter < spec.X {
		minX = spec.X - spec.Gutter
	}
	contentMaxX := spec.X + spec.Width - 1
	maxX := cfg.AtlasWidth - 1
	if spec.Gutter < cfg.AtlasWidth-1-contentMaxX {
		maxX = contentMaxX + spec.Gutter
	}

	minY := 0
	if spec.Gutter < spec.Y {
		minY = spec.Y - spec.Gutter
	}
	contentMaxY := spec.Y + spec.Height - 1
	maxY := cfg.AtlasHeight - 1
	if spec.Gutter < cfg.AtlasHeight-1-contentMaxY {
		maxY = contentMaxY + spec.Gutter
	}

	return gutterRect{minX: minX, minY: minY, maxX: maxX, maxY: maxY}
}

func validateChartSpec(cfg GutterConfig, spec ChartSpec) ([]bool, int, error) {
	if spec.Width <= 0 || spec.Height <= 0 || spec.X < 0 || spec.Y < 0 || spec.Gutter < 0 {
		return nil, 0, ErrInvalidChart
	}
	count, ok := safeTexelCount(spec.Width, spec.Height)
	if !ok {
		return nil, 0, ErrInvalidChart
	}
	if spec.Width > cfg.AtlasWidth || spec.Height > cfg.AtlasHeight {
		return nil, 0, ErrInvalidChart
	}
	if spec.X > cfg.AtlasWidth-spec.Width || spec.Y > cfg.AtlasHeight-spec.Height {
		return nil, 0, ErrInvalidChart
	}
	if len(spec.Values) != count {
		return nil, 0, ErrInvalidChart
	}
	for _, value := range spec.Values {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, 0, ErrInvalidChart
		}
	}
	if len(spec.Mask) != 0 && len(spec.Mask) != count {
		return nil, 0, ErrInvalidChart
	}

	valid := make([]bool, count)
	validCount := 0
	for index := 0; index < count; index++ {
		if len(spec.Mask) == 0 || spec.Mask[index] {
			valid[index] = true
			validCount++
		}
	}
	if validCount == 0 {
		return nil, 0, ErrInvalidChart
	}
	return valid, validCount, nil
}

func boundaryIndices(cfg GutterConfig, spec ChartSpec, valid []bool) []int {
	boundary := make([]int, 0)
	for localY := 0; localY < spec.Height; localY++ {
		for localX := 0; localX < spec.Width; localX++ {
			localIndex := localY*spec.Width + localX
			if !valid[localIndex] {
				continue
			}
			if localX == 0 || localX == spec.Width-1 || localY == 0 || localY == spec.Height-1 {
				atlasIndex := (spec.Y+localY)*cfg.AtlasWidth + spec.X + localX
				boundary = append(boundary, atlasIndex)
			}
		}
	}
	return boundary
}

type chartRecord struct {
	spec         ChartSpec
	content      gutterRect
	area         gutterRect
	valid        []bool
	boundary     []int
	ringsWritten int
	validTexels  int
	gutterTexels int
}

type plannedGutterWrite struct {
	index  int
	value  float64
	shared bool
}

type snapshotChart struct {
	Spec     ChartSpec
	Rings    int
	Boundary []int
}

type gutterSnapshot struct {
	Magic   string
	Version int
	Config  GutterConfig
	Texels  []float64
	Owners  []int
	Filled  []bool
	Charts  []snapshotChart
}

// LightmapGutterDilator owns the atlas texels, chart registrations and ring
// accounting.
type LightmapGutterDilator struct {
	cfg          GutterConfig
	mu           sync.Mutex
	texels       []float64
	owner        []int
	filled       []bool
	contentMask  []bool
	reserveCount []int
	claim        []int
	charts       map[int]*chartRecord
	sharedCount  int
}

// NewLightmapGutterDilator builds an empty atlas with the given limits.
func NewLightmapGutterDilator(cfg GutterConfig) *LightmapGutterDilator {
	dilator := &LightmapGutterDilator{
		cfg:    cfg,
		charts: make(map[int]*chartRecord),
	}
	dilator.initAtlasState()
	return dilator
}

func (d *LightmapGutterDilator) initAtlasState() {
	count, ok := safeTexelCount(d.cfg.AtlasWidth, d.cfg.AtlasHeight)
	if !ok {
		d.texels = nil
		d.owner = nil
		d.filled = nil
		d.contentMask = nil
		d.reserveCount = nil
		d.claim = nil
		return
	}
	d.texels = make([]float64, count)
	d.owner = make([]int, count)
	d.filled = make([]bool, count)
	d.contentMask = make([]bool, count)
	d.reserveCount = make([]int, count)
	d.claim = make([]int, count)
	if d.charts == nil {
		d.charts = make(map[int]*chartRecord)
	}
}

// Config returns the atlas size and ring budget the dilator was built with.
func (d *LightmapGutterDilator) Config() GutterConfig {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg
}

// AtlasSize returns the atlas width and height.
func (d *LightmapGutterDilator) AtlasSize() (int, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg.AtlasWidth, d.cfg.AtlasHeight
}

func (d *LightmapGutterDilator) sortedChartIDsLocked() []int {
	ids := make([]int, 0, len(d.charts))
	for chartID := range d.charts {
		ids = append(ids, chartID)
	}
	sort.Ints(ids)
	return ids
}

func (d *LightmapGutterDilator) rebuildReservationsLocked() {
	count, ok := safeTexelCount(d.cfg.AtlasWidth, d.cfg.AtlasHeight)
	if !ok {
		d.reserveCount = nil
		d.claim = nil
		d.sharedCount = 0
		return
	}
	d.reserveCount = make([]int, count)
	d.claim = make([]int, count)
	d.sharedCount = 0

	for _, chartID := range d.sortedChartIDsLocked() {
		chart := d.charts[chartID]
		for y := chart.area.minY; y <= chart.area.maxY; y++ {
			row := y * d.cfg.AtlasWidth
			for x := chart.area.minX; x <= chart.area.maxX; x++ {
				index := row + x
				d.reserveCount[index]++
				if d.contentMask[index] {
					continue
				}
				if d.claim[index] == 0 || chartID < d.claim[index] {
					d.claim[index] = chartID
				}
			}
		}
	}

	for index, countReserves := range d.reserveCount {
		if countReserves >= 2 && !d.contentMask[index] && d.claim[index] != 0 {
			d.sharedCount++
		}
	}
}

// RegisterChart validates one chart and reserves its content and gutter.
func (d *LightmapGutterDilator) RegisterChart(spec ChartSpec) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.cfg.AtlasWidth <= 0 || d.cfg.AtlasHeight <= 0 {
		return ErrInvalidAtlas
	}
	if _, ok := safeTexelCount(d.cfg.AtlasWidth, d.cfg.AtlasHeight); !ok {
		return ErrInvalidAtlas
	}
	if spec.ChartID <= 0 {
		return ErrInvalidChart
	}
	if _, exists := d.charts[spec.ChartID]; exists {
		return ErrChartExists
	}

	valid, validCount, err := validateChartSpec(d.cfg, spec)
	if err != nil {
		return err
	}

	content := contentRectangle(spec)
	for _, chart := range d.charts {
		if rectsOverlap(content, chart.content) {
			return ErrChartOverlap
		}
	}

	if d.texels == nil {
		d.initAtlasState()
	}

	specCopy := cloneChartSpec(spec)
	area := clippedReserveRectangle(d.cfg, spec)
	boundary := boundaryIndices(d.cfg, spec, valid)
	areaTexelCount := (area.maxX - area.minX + 1) * (area.maxY - area.minY + 1)

	chart := &chartRecord{
		spec:         specCopy,
		content:      content,
		area:         area,
		valid:        valid,
		boundary:     boundary,
		validTexels:  validCount,
		gutterTexels: areaTexelCount - spec.Width*spec.Height,
	}

	for localY := 0; localY < spec.Height; localY++ {
		for localX := 0; localX < spec.Width; localX++ {
			localIndex := localY*spec.Width + localX
			atlasIndex := (spec.Y+localY)*d.cfg.AtlasWidth + spec.X + localX
			d.texels[atlasIndex] = spec.Values[localIndex]
			d.owner[atlasIndex] = spec.ChartID
			d.contentMask[atlasIndex] = true
			if valid[localIndex] {
				d.filled[atlasIndex] = true
			}
		}
	}

	d.charts[spec.ChartID] = chart
	d.rebuildReservationsLocked()
	return nil
}

// ChartInfo returns the registered geometry of one chart.
func (d *LightmapGutterDilator) ChartInfo(chartID int) (ChartInfo, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	chart, ok := d.charts[chartID]
	if !ok {
		return ChartInfo{}, false
	}
	return ChartInfo{
		ChartID:        chart.spec.ChartID,
		X:              chart.spec.X,
		Y:              chart.spec.Y,
		Width:          chart.spec.Width,
		Height:         chart.spec.Height,
		Gutter:         chart.spec.Gutter,
		ValidTexels:    chart.validTexels,
		BoundaryTexels: len(chart.boundary),
		GutterTexels:   chart.gutterTexels,
	}, true
}

// ChartCount returns the number of registered charts.
func (d *LightmapGutterDilator) ChartCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.charts)
}

func (d *LightmapGutterDilator) budgetLimitLocked() int {
	if d.cfg.MaxRingsPerChart < 0 {
		return 0
	}
	return d.cfg.MaxRingsPerChart
}

func (d *LightmapGutterDilator) planChartDilationLocked(chart *chartRecord, requestedRings int) ([]plannedGutterWrite, int) {
	plannedWrites := make([]plannedGutterWrite, 0)
	plannedFilled := make(map[int]struct{})
	plannedValues := make(map[int]float64)
	completedRings := 0
	atlasWidth := d.cfg.AtlasWidth
	chartID := chart.spec.ChartID

	for ring := 0; ring < requestedRings; ring++ {
		currentRing := make([]plannedGutterWrite, 0)

		for y := chart.area.minY; y <= chart.area.maxY; y++ {
			for x := chart.area.minX; x <= chart.area.maxX; x++ {
				index := y*atlasWidth + x
				if d.claim[index] != chartID {
					continue
				}
				if d.filled[index] {
					continue
				}
				if _, alreadyPlanned := plannedFilled[index]; alreadyPlanned {
					continue
				}
				if d.owner[index] != 0 {
					continue
				}

				sum := 0.0
				neighbourCount := 0
				for deltaY := -1; deltaY <= 1; deltaY++ {
					for deltaX := -1; deltaX <= 1; deltaX++ {
						if deltaX == 0 && deltaY == 0 {
							continue
						}
						neighbourX := x + deltaX
						neighbourY := y + deltaY
						if neighbourX < 0 || neighbourY < 0 || neighbourX >= d.cfg.AtlasWidth || neighbourY >= d.cfg.AtlasHeight {
							continue
						}
						neighbourIndex := neighbourY*atlasWidth + neighbourX
						if _, planned := plannedFilled[neighbourIndex]; planned {
							sum += plannedValues[neighbourIndex]
							neighbourCount++
							continue
						}
						if d.filled[neighbourIndex] && d.owner[neighbourIndex] == chartID {
							sum += d.texels[neighbourIndex]
							neighbourCount++
						}
					}
				}

				if neighbourCount == 0 {
					continue
				}
				currentRing = append(currentRing, plannedGutterWrite{
					index:  index,
					value:  sum / float64(neighbourCount),
					shared: d.reserveCount[index] >= 2,
				})
			}
		}

		if len(currentRing) == 0 {
			break
		}
		for _, write := range currentRing {
			plannedWrites = append(plannedWrites, write)
			plannedFilled[write.index] = struct{}{}
			plannedValues[write.index] = write.value
		}
		completedRings++
	}

	return plannedWrites, completedRings
}

func (d *LightmapGutterDilator) commitPlannedWritesLocked(chart *chartRecord, writes []plannedGutterWrite) {
	for _, write := range writes {
		d.texels[write.index] = write.value
		d.owner[write.index] = chart.spec.ChartID
		d.filled[write.index] = true
	}
}

// DilateChart expands one chart by the requested number of rings.
func (d *LightmapGutterDilator) DilateChart(chartID, rings int) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	chart, ok := d.charts[chartID]
	if !ok {
		return 0, ErrChartNotFound
	}
	limit := d.budgetLimitLocked()
	if rings < 0 || rings > limit {
		return 0, ErrRingBudget
	}
	if rings == 0 || chart.spec.Gutter == 0 {
		return 0, nil
	}
	availableRings := limit - chart.ringsWritten
	if availableRings < 0 {
		availableRings = 0
	}
	if rings > availableRings {
		rings = availableRings
	}
	if rings == 0 {
		return 0, nil
	}

	writes, completedRings := d.planChartDilationLocked(chart, rings)
	d.commitPlannedWritesLocked(chart, writes)
	chart.ringsWritten += completedRings
	return len(writes), nil
}

// DilateAll expands every chart ring by ring with cross-chart arbitration.
func (d *LightmapGutterDilator) DilateAll() (DilateReport, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	report := DilateReport{Charts: make([]ChartRings, 0, len(d.charts))}
	limit := d.budgetLimitLocked()

	for _, chartID := range d.sortedChartIDsLocked() {
		chart := d.charts[chartID]
		requestedRings := limit - chart.ringsWritten
		if requestedRings < 0 {
			requestedRings = 0
		}

		writes, completedRings := d.planChartDilationLocked(chart, requestedRings)
		d.commitPlannedWritesLocked(chart, writes)
		chart.ringsWritten += completedRings

		sharedWrites := 0
		for _, write := range writes {
			if write.shared {
				sharedWrites++
			}
		}
		report.Charts = append(report.Charts, ChartRings{
			ChartID: chartID,
			Rings:   completedRings,
			Writes:  len(writes),
		})
		report.Writes += len(writes)
		report.Shared += sharedWrites
	}

	return report, nil
}

// RingsWritten returns the completed ring count of one chart.
func (d *LightmapGutterDilator) RingsWritten(chartID int) (int, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	chart, ok := d.charts[chartID]
	if !ok {
		return 0, false
	}
	return chart.ringsWritten, true
}

// TexelAt returns one atlas texel value.
func (d *LightmapGutterDilator) TexelAt(x, y int) (float64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if x < 0 || y < 0 || x >= d.cfg.AtlasWidth || y >= d.cfg.AtlasHeight {
		return 0, ErrOutOfAtlas
	}
	return d.texels[y*d.cfg.AtlasWidth+x], nil
}

// SetTexel writes one atlas texel that no chart has reserved.
func (d *LightmapGutterDilator) SetTexel(x, y int, value float64) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if x < 0 || y < 0 || x >= d.cfg.AtlasWidth || y >= d.cfg.AtlasHeight {
		return ErrOutOfAtlas
	}
	index := y*d.cfg.AtlasWidth + x
	if d.reserveCount != nil && d.reserveCount[index] > 0 {
		return ErrOccupiedTexel
	}
	if d.filled != nil && d.filled[index] {
		return ErrOccupiedTexel
	}
	if d.texels == nil {
		d.initAtlasState()
	}
	d.texels[index] = value
	d.filled[index] = true
	return nil
}

// OwnerAt returns the chart that owns a content or filled gutter texel.
func (d *LightmapGutterDilator) OwnerAt(x, y int) (int, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if x < 0 || y < 0 || x >= d.cfg.AtlasWidth || y >= d.cfg.AtlasHeight {
		return 0, false
	}
	if len(d.owner) == 0 {
		return 0, false
	}
	ownerID := d.owner[y*d.cfg.AtlasWidth+x]
	return ownerID, ownerID != 0
}

// Stats reports chart, boundary, gutter, shared and write counts.
func (d *LightmapGutterDilator) Stats() DilateStats {
	d.mu.Lock()
	defer d.mu.Unlock()

	stats := DilateStats{
		Charts:             len(d.charts),
		SharedGutterTexels: d.sharedCount,
	}
	for _, chart := range d.charts {
		stats.BoundaryTexels += len(chart.boundary)
	}
	for index, ownerID := range d.owner {
		if ownerID == 0 || d.contentMask[index] {
			continue
		}
		stats.GutterTexels++
	}
	stats.RingWrites = stats.GutterTexels
	return stats
}

func validateGutterSnapshot(snapshot gutterSnapshot) error {
	if snapshot.Magic != gutterSnapshotMagic || snapshot.Version != gutterSnapshotVersion {
		return ErrBadSnapshot
	}
	cfg := snapshot.Config
	count, ok := safeTexelCount(cfg.AtlasWidth, cfg.AtlasHeight)
	if !ok || len(snapshot.Texels) != count || len(snapshot.Owners) != count || len(snapshot.Filled) != count {
		return ErrBadSnapshot
	}

	chartIDs := make(map[int]struct{}, len(snapshot.Charts))
	contentMask := make([]bool, count)
	for _, chartSnapshot := range snapshot.Charts {
		spec := chartSnapshot.Spec
		if spec.ChartID <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := chartIDs[spec.ChartID]; exists {
			return ErrBadSnapshot
		}
		chartIDs[spec.ChartID] = struct{}{}

		valid, _, err := validateChartSpec(cfg, spec)
		if err != nil {
			return ErrBadSnapshot
		}
		if chartSnapshot.Rings < 0 || (cfg.MaxRingsPerChart >= 0 && chartSnapshot.Rings > cfg.MaxRingsPerChart) {
			return ErrBadSnapshot
		}

		for localY := 0; localY < spec.Height; localY++ {
			for localX := 0; localX < spec.Width; localX++ {
				localIndex := localY*spec.Width + localX
				atlasIndex := (spec.Y+localY)*cfg.AtlasWidth + spec.X + localX
				contentMask[atlasIndex] = true
				if snapshot.Owners[atlasIndex] != spec.ChartID || snapshot.Filled[atlasIndex] != valid[localIndex] {
					return ErrBadSnapshot
				}
			}
		}
	}

	for i := 0; i < len(snapshot.Charts); i++ {
		first := contentRectangle(snapshot.Charts[i].Spec)
		for j := i + 1; j < len(snapshot.Charts); j++ {
			second := contentRectangle(snapshot.Charts[j].Spec)
			if rectsOverlap(first, second) {
				return ErrBadSnapshot
			}
		}
	}

	for index, ownerID := range snapshot.Owners {
		if contentMask[index] {
			continue
		}
		if ownerID == 0 {
			continue
		}
		if _, known := chartIDs[ownerID]; !known || !snapshot.Filled[index] {
			return ErrBadSnapshot
		}
	}

	return nil
}

func (d *LightmapGutterDilator) loadSnapshotLocked(snapshot gutterSnapshot) {
	d.cfg = snapshot.Config
	d.texels = cloneFloat64Slice(snapshot.Texels)
	d.owner = cloneIntSlice(snapshot.Owners)
	d.filled = cloneBoolSlice(snapshot.Filled)
	d.contentMask = make([]bool, len(d.texels))
	d.charts = make(map[int]*chartRecord, len(snapshot.Charts))
	d.sharedCount = 0

	for _, chartSnapshot := range snapshot.Charts {
		spec := cloneChartSpec(chartSnapshot.Spec)
		valid, validCount, _ := validateChartSpec(d.cfg, spec)
		area := clippedReserveRectangle(d.cfg, spec)
		boundary := boundaryIndices(d.cfg, spec, valid)
		areaTexelCount := (area.maxX - area.minX + 1) * (area.maxY - area.minY + 1)
		chart := &chartRecord{
			spec:         spec,
			content:      contentRectangle(spec),
			area:         area,
			valid:        valid,
			boundary:     boundary,
			ringsWritten: chartSnapshot.Rings,
			validTexels:  validCount,
			gutterTexels: areaTexelCount - spec.Width*spec.Height,
		}
		d.charts[spec.ChartID] = chart

		for localY := 0; localY < spec.Height; localY++ {
			for localX := 0; localX < spec.Width; localX++ {
				atlasIndex := (spec.Y+localY)*d.cfg.AtlasWidth + spec.X + localX
				d.contentMask[atlasIndex] = true
			}
		}
	}

	d.rebuildReservationsLocked()
}

func cloneIntSlice(values []int) []int {
	if values == nil {
		return nil
	}
	cloned := make([]int, len(values))
	copy(cloned, values)
	return cloned
}

// Snapshot exports atlas texels, ownership, charts, rings and stats.
func (d *LightmapGutterDilator) Snapshot() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	snapshot := gutterSnapshot{
		Magic:   gutterSnapshotMagic,
		Version: gutterSnapshotVersion,
		Config:  d.cfg,
		Texels:  cloneFloat64Slice(d.texels),
		Owners:  cloneIntSlice(d.owner),
		Filled:  cloneBoolSlice(d.filled),
		Charts:  make([]snapshotChart, 0, len(d.charts)),
	}
	for _, chartID := range d.sortedChartIDsLocked() {
		chart := d.charts[chartID]
		snapshot.Charts = append(snapshot.Charts, snapshotChart{
			Spec:     cloneChartSpec(chart.spec),
			Rings:    chart.ringsWritten,
			Boundary: cloneIntSlice(chart.boundary),
		})
	}

	var encoded bytes.Buffer
	if err := gob.NewEncoder(&encoded).Encode(snapshot); err != nil {
		return nil, ErrBadSnapshot
	}
	payload := make([]byte, 0, len(gutterSnapshotMagic)+encoded.Len())
	payload = append(payload, gutterSnapshotMagic...)
	payload = append(payload, encoded.Bytes()...)
	return payload, nil
}

// Restore replaces the whole dilator state from a snapshot.
func (d *LightmapGutterDilator) Restore(data []byte) error {
	if len(data) == 0 || !bytes.HasPrefix(data, []byte(gutterSnapshotMagic)) {
		return ErrBadSnapshot
	}

	var snapshot gutterSnapshot
	decoder := gob.NewDecoder(bytes.NewReader(data[len(gutterSnapshotMagic):]))
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateGutterSnapshot(snapshot); err != nil {
		return ErrBadSnapshot
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.loadSnapshotLocked(snapshot)
	return nil
}

// Reset drops charts, texels and stats but keeps the config.
func (d *LightmapGutterDilator) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.charts = make(map[int]*chartRecord)
	d.sharedCount = 0
	d.initAtlasState()
}
