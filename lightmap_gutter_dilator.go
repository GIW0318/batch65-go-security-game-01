package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// LightmapGutterDilator owns the atlas texels, chart registrations and ring
// accounting.
type LightmapGutterDilator struct {
	cfg GutterConfig
	mu  sync.Mutex
}

// NewLightmapGutterDilator builds an empty atlas with the given limits.
func NewLightmapGutterDilator(cfg GutterConfig) *LightmapGutterDilator {
	return &LightmapGutterDilator{cfg: cfg}
}

// Config returns the atlas size and ring budget the dilator was built with.
func (d *LightmapGutterDilator) Config() GutterConfig {
	return d.cfg
}

// AtlasSize returns the atlas width and height.
func (d *LightmapGutterDilator) AtlasSize() (int, int) {
	return 0, 0
}

// RegisterChart validates one chart and reserves its content and gutter.
func (d *LightmapGutterDilator) RegisterChart(spec ChartSpec) error {
	return errNotImplemented
}

// ChartInfo returns the registered geometry of one chart.
func (d *LightmapGutterDilator) ChartInfo(chartID int) (ChartInfo, bool) {
	return ChartInfo{}, false
}

// ChartCount returns the number of registered charts.
func (d *LightmapGutterDilator) ChartCount() int {
	return 0
}

// DilateChart expands one chart by the requested number of rings.
func (d *LightmapGutterDilator) DilateChart(chartID, rings int) (int, error) {
	return 0, errNotImplemented
}

// DilateAll expands every chart ring by ring with cross-chart arbitration.
func (d *LightmapGutterDilator) DilateAll() (DilateReport, error) {
	return DilateReport{}, errNotImplemented
}

// RingsWritten returns the completed ring count of one chart.
func (d *LightmapGutterDilator) RingsWritten(chartID int) (int, bool) {
	return 0, false
}

// TexelAt returns one atlas texel value.
func (d *LightmapGutterDilator) TexelAt(x, y int) (float64, error) {
	return 0, errNotImplemented
}

// SetTexel writes one atlas texel that no chart has reserved.
func (d *LightmapGutterDilator) SetTexel(x, y int, value float64) error {
	return errNotImplemented
}

// OwnerAt returns the chart that owns a content or filled gutter texel.
func (d *LightmapGutterDilator) OwnerAt(x, y int) (int, bool) {
	return 0, false
}

// Stats reports chart, boundary, gutter, shared and write counts.
func (d *LightmapGutterDilator) Stats() DilateStats {
	return DilateStats{}
}

// Snapshot exports atlas texels, ownership, charts, rings and stats.
func (d *LightmapGutterDilator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole dilator state from a snapshot.
func (d *LightmapGutterDilator) Restore(data []byte) error {
	return errNotImplemented
}

// Reset drops charts, texels and stats but keeps the config.
func (d *LightmapGutterDilator) Reset() {}
