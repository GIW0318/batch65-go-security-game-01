package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Errors reported while applying damage over time instances and while
// advancing the frame clock.
var (
	ErrInvalidSpec    = errors.New("invalid dot spec")
	ErrTargetBudget   = errors.New("target instance budget exhausted")
	ErrFrameBackwards = errors.New("frame moved backwards")
	ErrBadSnapshot    = errors.New("malformed dot snapshot")
)

// DotConfig carries the bounds applied to one target and to one instance.
// Non-positive values mean the corresponding bound is not enforced.
type DotConfig struct {
	MaxInstancesPerTarget int
	MaxTicksPerInstance   int
}

// DotSpec describes one damage over time application.
type DotSpec struct {
	SourceKey string
	TargetID  string
	Damage    int
	Interval  int
	Duration  int
}

// DotInstance is one active damage over time instance.
type DotInstance struct {
	InstanceID  int
	SourceKey   string
	TargetID    string
	Phase       int
	ApplyFrame  int
	ExpireFrame int
	TicksDone   int
}

// DotTick records one settled tick.
type DotTick struct {
	Frame      int
	InstanceID int
	SourceKey  string
	TargetID   string
	Amount     int
	TickIndex  int
}

// DotStats reports the scheduler counters.
type DotStats struct {
	Active    int
	Applied   int
	Refreshes int
	Ticks     int
	Damage    int
	Dispelled int
}

type dotInstance struct {
	instanceID  int
	sourceKey   string
	targetID    string
	damage      int
	interval    int
	phase       int
	applyFrame  int
	expireFrame int
	ticksDone   int
}

func (d *dotInstance) public() DotInstance {
	return DotInstance{
		InstanceID:  d.instanceID,
		SourceKey:   d.sourceKey,
		TargetID:    d.targetID,
		Phase:       d.phase,
		ApplyFrame:  d.applyFrame,
		ExpireFrame: d.expireFrame,
		TicksDone:   d.ticksDone,
	}
}

// DotTickScheduler owns damage over time instances, their tick phases and the
// per source key registration.
type DotTickScheduler struct {
	cfg DotConfig
	mu  sync.Mutex

	frame          int
	nextInstanceID int
	instances      []*dotInstance
	stats          DotStats
}

// NewDotTickScheduler builds an empty scheduler with the given bounds.
func NewDotTickScheduler(cfg DotConfig) *DotTickScheduler {
	return &DotTickScheduler{cfg: cfg, nextInstanceID: 1}
}

// Config returns the bounds the scheduler was built with.
func (s *DotTickScheduler) Config() DotConfig {
	return s.cfg
}

// Frame reports the current scheduler frame.
func (s *DotTickScheduler) Frame() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frame
}

// SetFrame moves the scheduler clock forward.
func (s *DotTickScheduler) SetFrame(frame int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if frame < s.frame {
		return ErrFrameBackwards
	}
	s.frame = frame
	return nil
}

// Apply registers one damage over time application or refreshes the active
// instance of the same source key and target.
func (s *DotTickScheduler) Apply(spec DotSpec) (DotInstance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if spec.SourceKey == "" || spec.TargetID == "" || spec.Damage <= 0 || spec.Interval <= 0 || spec.Duration <= 0 {
		return DotInstance{}, ErrInvalidSpec
	}

	for _, instance := range s.instances {
		if instance.sourceKey != spec.SourceKey || instance.targetID != spec.TargetID {
			continue
		}
		if expire := s.frame + spec.Duration; expire > instance.expireFrame {
			instance.expireFrame = expire
		}
		s.stats.Refreshes++
		return instance.public(), nil
	}

	if s.cfg.MaxInstancesPerTarget > 0 {
		active := 0
		for _, instance := range s.instances {
			if instance.targetID == spec.TargetID {
				active++
			}
		}
		if active >= s.cfg.MaxInstancesPerTarget {
			return DotInstance{}, ErrTargetBudget
		}
	}

	instance := &dotInstance{
		instanceID:  s.nextInstanceID,
		sourceKey:   spec.SourceKey,
		targetID:    spec.TargetID,
		damage:      spec.Damage,
		interval:    spec.Interval,
		phase:       s.frame % spec.Interval,
		applyFrame:  s.frame,
		expireFrame: s.frame + spec.Duration,
		ticksDone:   0,
	}
	s.nextInstanceID++
	s.instances = append(s.instances, instance)
	s.stats.Applied++
	return instance.public(), nil
}

// Advance settles every tick due in (current frame, toFrame].
func (s *DotTickScheduler) Advance(toFrame int) ([]DotTick, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if toFrame < s.frame {
		return nil, ErrFrameBackwards
	}

	ticks := make([]DotTick, 0)
	for frame := s.frame + 1; frame <= toFrame; frame++ {
		for _, instance := range s.instances {
			if frame <= instance.applyFrame || frame > instance.expireFrame {
				continue
			}
			if frame%instance.interval != instance.phase {
				continue
			}
			if s.cfg.MaxTicksPerInstance > 0 && instance.ticksDone >= s.cfg.MaxTicksPerInstance {
				continue
			}

			instance.ticksDone++
			s.stats.Ticks++
			s.stats.Damage += instance.damage
			ticks = append(ticks, DotTick{
				Frame:      frame,
				InstanceID: instance.instanceID,
				SourceKey:  instance.sourceKey,
				TargetID:   instance.targetID,
				Amount:     instance.damage,
				TickIndex:  instance.ticksDone,
			})
		}

		kept := s.instances[:0]
		for _, instance := range s.instances {
			expired := instance.expireFrame <= frame
			tickBound := s.cfg.MaxTicksPerInstance > 0 && instance.ticksDone >= s.cfg.MaxTicksPerInstance
			if expired || tickBound {
				continue
			}
			kept = append(kept, instance)
		}
		s.instances = kept
	}

	s.frame = toFrame
	return ticks, nil
}

// Dispel removes every active instance of one target.
func (s *DotTickScheduler) Dispel(targetID string) ([]DotInstance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	removed := make([]DotInstance, 0)
	kept := s.instances[:0]
	for _, instance := range s.instances {
		if instance.targetID != targetID {
			kept = append(kept, instance)
			continue
		}
		removed = append(removed, instance.public())
	}
	s.instances = kept
	s.stats.Dispelled += len(removed)
	return removed, nil
}

// Active returns the active instances of one target ordered by instance id.
func (s *DotTickScheduler) Active(targetID string) []DotInstance {
	s.mu.Lock()
	defer s.mu.Unlock()

	active := make([]DotInstance, 0)
	for _, instance := range s.instances {
		if instance.targetID == targetID {
			active = append(active, instance.public())
		}
	}
	return active
}

// Stats reports the scheduler counters.
func (s *DotTickScheduler) Stats() DotStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := s.stats
	stats.Active = len(s.instances)
	return stats
}

type dotSnapshot struct {
	Version        int                   `json:"version"`
	Frame          int                   `json:"frame"`
	NextInstanceID int                   `json:"next_instance_id"`
	Instances      []dotSnapshotInstance `json:"instances"`
	Stats          DotStats              `json:"stats"`
}

type dotSnapshotInstance struct {
	InstanceID  int    `json:"instance_id"`
	SourceKey   string `json:"source_key"`
	TargetID    string `json:"target_id"`
	Damage      int    `json:"damage"`
	Interval    int    `json:"interval"`
	Phase       int    `json:"phase"`
	ApplyFrame  int    `json:"apply_frame"`
	ExpireFrame int    `json:"expire_frame"`
	TicksDone   int    `json:"ticks_done"`
}

// Snapshot exports the clock, instance sequence and every instance.
func (s *DotTickScheduler) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := dotSnapshot{
		Version:        1,
		Frame:          s.frame,
		NextInstanceID: s.nextInstanceID,
		Instances:      make([]dotSnapshotInstance, 0, len(s.instances)),
		Stats:          s.stats,
	}
	snapshot.Stats.Active = len(s.instances)
	for _, instance := range s.instances {
		snapshot.Instances = append(snapshot.Instances, dotSnapshotInstance{
			InstanceID:  instance.instanceID,
			SourceKey:   instance.sourceKey,
			TargetID:    instance.targetID,
			Damage:      instance.damage,
			Interval:    instance.interval,
			Phase:       instance.phase,
			ApplyFrame:  instance.applyFrame,
			ExpireFrame: instance.expireFrame,
			TicksDone:   instance.ticksDone,
		})
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole scheduler state from a snapshot.
func (s *DotTickScheduler) Restore(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	instances := make([]*dotInstance, 0, len(snapshot.Instances))
	for _, item := range snapshot.Instances {
		instances = append(instances, &dotInstance{
			instanceID:  item.InstanceID,
			sourceKey:   item.SourceKey,
			targetID:    item.TargetID,
			damage:      item.Damage,
			interval:    item.Interval,
			phase:       item.Phase,
			applyFrame:  item.ApplyFrame,
			expireFrame: item.ExpireFrame,
			ticksDone:   item.TicksDone,
		})
	}
	sort.Slice(instances, func(i, j int) bool {
		return instances[i].instanceID < instances[j].instanceID
	})

	s.frame = snapshot.Frame
	s.nextInstanceID = snapshot.NextInstanceID
	s.instances = instances
	s.stats = snapshot.Stats
	s.stats.Active = 0
	return nil
}

func decodeSnapshot(data []byte) (dotSnapshot, error) {
	var snapshot dotSnapshot
	if len(data) == 0 {
		return snapshot, ErrBadSnapshot
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return dotSnapshot{}, ErrBadSnapshot
	}
	if snapshot.Version != 1 || snapshot.Frame < 0 || snapshot.NextInstanceID <= 0 {
		return dotSnapshot{}, ErrBadSnapshot
	}
	if snapshot.Stats.Active < 0 || snapshot.Stats.Applied < 0 || snapshot.Stats.Refreshes < 0 ||
		snapshot.Stats.Ticks < 0 || snapshot.Stats.Damage < 0 || snapshot.Stats.Dispelled < 0 {
		return dotSnapshot{}, ErrBadSnapshot
	}

	ids := make(map[int]struct{}, len(snapshot.Instances))
	pairs := make(map[string]struct{}, len(snapshot.Instances))
	for _, item := range snapshot.Instances {
		if item.InstanceID <= 0 || item.InstanceID >= snapshot.NextInstanceID {
			return dotSnapshot{}, ErrBadSnapshot
		}
		if item.SourceKey == "" || item.TargetID == "" || item.Damage <= 0 || item.Interval <= 0 {
			return dotSnapshot{}, ErrBadSnapshot
		}
		if item.Phase < 0 || item.Phase >= item.Interval {
			return dotSnapshot{}, ErrBadSnapshot
		}
		if item.ApplyFrame < 0 || item.ExpireFrame < item.ApplyFrame || item.TicksDone < 0 {
			return dotSnapshot{}, ErrBadSnapshot
		}
		if _, exists := ids[item.InstanceID]; exists {
			return dotSnapshot{}, ErrBadSnapshot
		}
		ids[item.InstanceID] = struct{}{}
		pair := item.SourceKey + "\x00" + item.TargetID
		if _, exists := pairs[pair]; exists {
			return dotSnapshot{}, ErrBadSnapshot
		}
		pairs[pair] = struct{}{}
	}
	return snapshot, nil
}
