package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Errors reported while starting, querying and interrupting a melee swing.
var (
	ErrInvalidSegments = errors.New("invalid melee segments")
	ErrTooManySegments = errors.New("segment budget exhausted")
	ErrSegmentTooLong  = errors.New("segment length budget exhausted")
	ErrSwingBusy       = errors.New("swing still busy")
	ErrNoSwing         = errors.New("no active swing")
	ErrFrameBackwards  = errors.New("frame moved backwards")
	ErrBadSnapshot     = errors.New("malformed melee snapshot")
)

const snapshotMagic = "melee-hitbox-segmenter-v1"

// MeleeConfig carries the bounds applied to one swing. Non-positive values
// mean the corresponding bound is not enforced.
type MeleeConfig struct {
	MaxSegments        int
	MaxSegmentFrames   int
	RecoveryFrames     int
	MaxTargetsPerSwing int
}

// Segment is one activation window relative to the swing start frame.
type Segment struct {
	Start int
	End   int
}

// Target is one candidate inside the hitbox query.
type Target struct {
	ID       string
	Distance int
}

// HitEvent records one settled hit.
type HitEvent struct {
	Frame        int
	SwingID      int
	SegmentIndex int
	TargetID     string
	Damage       int
}

// SwingState reports the current swing at the internal frame.
type SwingState struct {
	SwingID      int
	Active       bool
	Phase        string
	SegmentIndex int
	Hits         int
	StartFrame   int
	RecoveryEnd  int
}

// MeleeStats reports the segmenter counters.
type MeleeStats struct {
	Swings     int
	Hits       int
	Damage     int
	Interrupts int
}

// swingInstance holds the windows and per-segment hit records of one swing.
// Segment offsets are relative to StartFrame; every window is half-open:
// [StartFrame+Segment.Start, StartFrame+Segment.End).
type swingInstance struct {
	ID          int
	StartFrame  int
	Segments    []Segment
	HitSets     []map[string]struct{}
	HitTotal    int
	RecoveryEnd int
}

// phaseAt resolves the phase of the swing at an absolute frame.
func (s *swingInstance) phaseAt(frame int) (int, string) {
	relative := frame - s.StartFrame
	if relative < s.Segments[0].Start {
		return -1, "pending"
	}
	for index, segment := range s.Segments {
		if relative >= segment.Start && relative < segment.End {
			return index, "active"
		}
	}
	if relative < s.Segments[len(s.Segments)-1].End {
		return -1, "gap"
	}
	if frame < s.RecoveryEnd {
		return -1, "recovery"
	}
	return -1, "idle"
}

// MeleeHitboxSegmenter owns swing instances, activation windows and the hit
// records per segment.
type MeleeHitboxSegmenter struct {
	cfg    MeleeConfig
	mu     sync.Mutex
	frame  int
	nextID int
	swing  *swingInstance
	stats  MeleeStats
}

// NewMeleeHitboxSegmenter builds an empty segmenter with the given bounds.
func NewMeleeHitboxSegmenter(cfg MeleeConfig) *MeleeHitboxSegmenter {
	return &MeleeHitboxSegmenter{cfg: cfg}
}

// Config returns the bounds the segmenter was built with.
func (m *MeleeHitboxSegmenter) Config() MeleeConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// Frame reports the current segmenter frame.
func (m *MeleeHitboxSegmenter) Frame() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.frame
}

// SetFrame moves the segmenter clock forward.
func (m *MeleeHitboxSegmenter) SetFrame(frame int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if frame < m.frame {
		return ErrFrameBackwards
	}
	m.frame = frame
	return nil
}

// StartSwing opens one swing with the given activation windows at the current
// frame and returns its id.
func (m *MeleeHitboxSegmenter) StartSwing(segments []Segment) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(segments) == 0 {
		return 0, ErrInvalidSegments
	}
	for _, segment := range segments {
		if segment.End <= segment.Start {
			return 0, ErrInvalidSegments
		}
	}
	for index := 1; index < len(segments); index++ {
		if segments[index-1].End > segments[index].Start {
			return 0, ErrInvalidSegments
		}
	}
	if m.cfg.MaxSegments > 0 && len(segments) > m.cfg.MaxSegments {
		return 0, ErrTooManySegments
	}
	if m.cfg.MaxSegmentFrames > 0 {
		for _, segment := range segments {
			if segment.End-segment.Start > m.cfg.MaxSegmentFrames {
				return 0, ErrSegmentTooLong
			}
		}
	}

	if m.swing != nil && m.frame < m.swing.RecoveryEnd {
		return 0, ErrSwingBusy
	}

	windows := append([]Segment(nil), segments...)
	m.nextID++
	swing := &swingInstance{
		ID:          m.nextID,
		StartFrame:  m.frame,
		Segments:    windows,
		HitSets:     make([]map[string]struct{}, len(windows)),
		RecoveryEnd: m.frame + windows[len(windows)-1].End + m.cfg.RecoveryFrames,
	}
	for index := range swing.HitSets {
		swing.HitSets[index] = make(map[string]struct{})
	}
	m.swing = swing
	m.stats.Swings++
	return swing.ID, nil
}

// Query settles every hit of one frame and returns the hit events in
// deterministic target order.
func (m *MeleeHitboxSegmenter) Query(frame int, targets []Target, radius, damage int) ([]HitEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if frame < m.frame {
		return nil, ErrFrameBackwards
	}
	m.frame = frame

	if m.swing == nil || frame >= m.swing.RecoveryEnd {
		return nil, ErrNoSwing
	}
	segmentIndex, phase := m.swing.phaseAt(frame)
	if phase != "active" {
		return []HitEvent{}, nil
	}

	eligible := make([]Target, 0, len(targets))
	hitSet := m.swing.HitSets[segmentIndex]
	for _, target := range targets {
		if target.Distance <= radius {
			if _, settled := hitSet[target.ID]; !settled {
				eligible = append(eligible, target)
			}
		}
	}
	sort.Slice(eligible, func(i, j int) bool {
		if eligible[i].Distance != eligible[j].Distance {
			return eligible[i].Distance < eligible[j].Distance
		}
		return eligible[i].ID < eligible[j].ID
	})

	events := make([]HitEvent, 0, len(eligible))
	for _, target := range eligible {
		if _, settled := hitSet[target.ID]; settled {
			continue
		}
		if m.cfg.MaxTargetsPerSwing > 0 && m.swing.HitTotal >= m.cfg.MaxTargetsPerSwing {
			break
		}
		// The hit record, counters and event are produced in the same
		// critical section, so settlement and bookkeeping are atomic.
		hitSet[target.ID] = struct{}{}
		m.swing.HitTotal++
		m.stats.Hits++
		m.stats.Damage += damage
		events = append(events, HitEvent{
			Frame:        frame,
			SwingID:      m.swing.ID,
			SegmentIndex: segmentIndex,
			TargetID:     target.ID,
			Damage:       damage,
		})
	}
	return events, nil
}

// Interrupt terminates the current swing at the current frame.
func (m *MeleeHitboxSegmenter) Interrupt() (SwingState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.swing == nil || m.frame >= m.swing.RecoveryEnd {
		return SwingState{Phase: "idle", SegmentIndex: -1}, ErrNoSwing
	}
	state := m.stateLocked()
	m.swing = nil
	m.stats.Interrupts++
	state.Active = false
	state.Phase = "idle"
	state.SegmentIndex = -1
	return state, nil
}

// State reports the current swing.
func (m *MeleeHitboxSegmenter) State() SwingState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stateLocked()
}

func (m *MeleeHitboxSegmenter) stateLocked() SwingState {
	if m.swing == nil {
		return SwingState{Phase: "idle", SegmentIndex: -1}
	}
	segmentIndex, phase := m.swing.phaseAt(m.frame)
	state := SwingState{
		SwingID:      m.swing.ID,
		Active:       phase != "idle",
		Phase:        phase,
		SegmentIndex: segmentIndex,
		Hits:         m.swing.HitTotal,
		StartFrame:   m.swing.StartFrame,
		RecoveryEnd:  m.swing.RecoveryEnd,
	}
	if phase == "idle" {
		state.SwingID = 0
	}
	return state
}

// Stats reports the segmenter counters.
func (m *MeleeHitboxSegmenter) Stats() MeleeStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}

// snapshotSwing is the serialized form of one swing instance.
type snapshotSwing struct {
	ID          int        `json:"id"`
	StartFrame  int        `json:"start_frame"`
	Segments    []Segment  `json:"segments"`
	HitSets     [][]string `json:"hit_sets"`
	HitTotal    int        `json:"hit_total"`
	RecoveryEnd int        `json:"recovery_end"`
}

// snapshotFormat is the on-wire representation of the whole segmenter.
type snapshotFormat struct {
	Magic  string         `json:"magic"`
	Frame  int            `json:"frame"`
	NextID int            `json:"next_id"`
	Stats  MeleeStats     `json:"stats"`
	Swing  *snapshotSwing `json:"swing,omitempty"`
}

// Snapshot exports the clock, swing sequence, windows and hit records.
func (m *MeleeHitboxSegmenter) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	payload := snapshotFormat{
		Magic:  snapshotMagic,
		Frame:  m.frame,
		NextID: m.nextID,
		Stats:  m.stats,
	}
	if m.swing != nil {
		swing := snapshotSwing{
			ID:          m.swing.ID,
			StartFrame:  m.swing.StartFrame,
			Segments:    append([]Segment(nil), m.swing.Segments...),
			HitSets:     make([][]string, len(m.swing.HitSets)),
			HitTotal:    m.swing.HitTotal,
			RecoveryEnd: m.swing.RecoveryEnd,
		}
		for index, hitSet := range m.swing.HitSets {
			for targetID := range hitSet {
				swing.HitSets[index] = append(swing.HitSets[index], targetID)
			}
			sort.Strings(swing.HitSets[index])
		}
		payload.Swing = &swing
	}
	return json.Marshal(payload)
}

// Restore replaces the whole segmenter state from a snapshot.
func (m *MeleeHitboxSegmenter) Restore(data []byte) error {
	var payload snapshotFormat
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic {
		return ErrBadSnapshot
	}

	var restored *swingInstance
	if payload.Swing != nil {
		if len(payload.Swing.Segments) == 0 ||
			len(payload.Swing.HitSets) != len(payload.Swing.Segments) {
			return ErrBadSnapshot
		}
		swing := &swingInstance{
			ID:          payload.Swing.ID,
			StartFrame:  payload.Swing.StartFrame,
			Segments:    append([]Segment(nil), payload.Swing.Segments...),
			HitSets:     make([]map[string]struct{}, len(payload.Swing.Segments)),
			HitTotal:    payload.Swing.HitTotal,
			RecoveryEnd: payload.Swing.RecoveryEnd,
		}
		for index, targets := range payload.Swing.HitSets {
			swing.HitSets[index] = make(map[string]struct{}, len(targets))
			for _, targetID := range targets {
				swing.HitSets[index][targetID] = struct{}{}
			}
		}
		restored = swing
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.frame = payload.Frame
	m.nextID = payload.NextID
	m.stats = payload.Stats
	m.swing = restored
	return nil
}
