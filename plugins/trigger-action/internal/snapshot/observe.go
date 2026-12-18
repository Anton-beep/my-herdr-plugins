package snapshot

import (
	"context"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
)

var _ engine.Observer = (*Store)(nil)

// ObserveEvent appends the event outcome to the bounded recent history and
// persists the snapshot, retaining the in-memory event on write failure.
func (s *Store) ObserveEvent(ctx context.Context, obs engine.Observation) error {
	triggerID := ""
	if ctx != nil {
		if id, ok := ctx.Value(triggerIDContextKey{}).(string); ok {
			triggerID = id
		}
	}
	if triggerID == "" {
		triggerID = obs.Event.Source
	}

	var route *int
	if obs.RouteIndex != nil {
		index := *obs.RouteIndex
		route = &index
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	recent := RecentEvent{
		At:        s.now().UTC(),
		TriggerID: triggerID,
		Source:    obs.Event.Source,
		Kind:      obs.Event.Kind,
		EventID:   obs.Event.ID,
		Route:     route,
		Action:    obs.Action,
		Outcome:   obs.Outcome,
		Error:     sanitizeError(obs.Err),
	}
	s.snapshot.RecentEvents = append(s.snapshot.RecentEvents, recent)
	if len(s.snapshot.RecentEvents) > MaxRecentEvents {
		s.snapshot.RecentEvents = s.snapshot.RecentEvents[len(s.snapshot.RecentEvents)-MaxRecentEvents:]
	}
	return s.persistLocked()
}
