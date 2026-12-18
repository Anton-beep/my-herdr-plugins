package snapshot

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/trigger"
	"github.com/Anton-beep/my-herdr-plugins/shared/atomicfile"
)

// Options configures a Store's clock, logging, and heartbeat cadence.
type Options struct {
	Now               func() time.Time
	Logger            *log.Logger
	HeartbeatInterval time.Duration
}

// Store owns the in-memory runtime snapshot and writes it atomically to path.
type Store struct {
	path              string
	now               func() time.Time
	logger            *log.Logger
	heartbeatInterval time.Duration

	mu       sync.Mutex
	snapshot Snapshot
	started  bool
	stopped  bool
	stopCh   chan struct{}
	doneCh   chan struct{}
}

type triggerIDContextKey struct{}

// Open builds a fresh snapshot for this service run, inherits LastTriggeredAt
// from a previous snapshot by trigger ID, and writes the initial snapshot.
func Open(path string, triggers []Trigger, routes []Route, opts Options) *Store {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = DefaultHeartbeatInterval
	}

	now := opts.Now().UTC()
	snap := Snapshot{
		Version:          Version,
		ServiceStartedAt: now,
		HeartbeatAt:      now,
		Triggers:         cloneTriggers(triggers),
		Routes:           cloneRoutes(routes),
		RecentEvents:     make([]RecentEvent, 0),
	}

	if previous, err := ReadFile(path); err != nil {
		opts.Logger.Printf("load previous runtime snapshot: %v", err)
	} else {
		mergeLastTriggeredAt(snap.Triggers, previous.Triggers)
	}

	store := &Store{
		path:              path,
		now:               opts.Now,
		logger:            opts.Logger,
		heartbeatInterval: opts.HeartbeatInterval,
		snapshot:          snap,
		stopCh:            make(chan struct{}),
		doneCh:            make(chan struct{}),
	}
	if err := store.persistLocked(); err != nil {
		opts.Logger.Printf("write runtime snapshot: %v", err)
	}
	return store
}

func mergeLastTriggeredAt(current, previous []Trigger) {
	lastByID := make(map[string]time.Time, len(previous))
	for _, trigger := range previous {
		if trigger.LastTriggeredAt != nil {
			lastByID[trigger.ID] = *trigger.LastTriggeredAt
		}
	}
	for i := range current {
		if last, ok := lastByID[current[i].ID]; ok {
			lastTriggeredAt := last
			current[i].LastTriggeredAt = &lastTriggeredAt
		}
	}
}

// Start launches the heartbeat goroutine. It is a no-op when already started
// or closed.
func (s *Store) Start() {
	s.mu.Lock()
	if s.started || s.stopped {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()
	go s.heartbeatLoop()
}

// Close stops the heartbeat goroutine and waits for it to exit. It is safe to
// call before Start or more than once.
func (s *Store) Close() {
	s.mu.Lock()
	if s.stopped {
		started := s.started
		done := s.doneCh
		s.mu.Unlock()
		if started {
			<-done
		}
		return
	}
	s.stopped = true
	started := s.started
	done := s.doneCh
	s.mu.Unlock()
	close(s.stopCh)
	if started {
		<-done
	}
}

func (s *Store) heartbeatLoop() {
	defer close(s.doneCh)
	ticker := time.NewTicker(s.heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			select {
			case <-s.stopCh:
				return
			default:
			}
			if err := s.recordHeartbeat(); err != nil {
				s.logger.Printf("write runtime snapshot: %v", err)
			}
		}
	}
}

func (s *Store) recordHeartbeat() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot.HeartbeatAt = s.now().UTC()
	return s.persistLocked()
}

// RecordTriggerActivity sets the trigger's LastTriggeredAt to the current UTC
// time and persists the snapshot, retaining the in-memory update on failure.
func (s *Store) RecordTriggerActivity(triggerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.snapshot.Triggers {
		if s.snapshot.Triggers[i].ID == triggerID {
			now := s.now().UTC()
			s.snapshot.Triggers[i].LastTriggeredAt = &now
			return s.persistLocked()
		}
	}
	return fmt.Errorf("unknown trigger %q", triggerID)
}

// Handler wraps next so non-empty event batches record trigger activity and
// propagate the trigger ID in the context for event observation.
func (s *Store) Handler(triggerID string, next trigger.Handler) trigger.Handler {
	return func(ctx context.Context, events []event.Event) error {
		if len(events) == 0 {
			return next(ctx, events)
		}
		if err := s.RecordTriggerActivity(triggerID); err != nil {
			s.logger.Printf("record trigger activity for %q: %v", triggerID, err)
		}
		if ctx == nil {
			ctx = context.Background()
		}
		ctx = context.WithValue(ctx, triggerIDContextKey{}, triggerID)
		return next(ctx, events)
	}
}

// Snapshot returns a deep copy of the current runtime snapshot.
func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneSnapshot(s.snapshot)
}

func (s *Store) persistLocked() error {
	data, err := json.Marshal(s.snapshot)
	if err != nil {
		return fmt.Errorf("marshal runtime snapshot: %w", err)
	}
	return atomicfile.WriteFile(s.path, data, 0o600)
}
