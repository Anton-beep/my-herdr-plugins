package engine

import (
	"context"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
)

// Outcome classifies the result of handling one event.
type Outcome string

const (
	OutcomeDuplicate Outcome = "duplicate"
	OutcomeUnmatched Outcome = "unmatched"
	OutcomeSucceeded Outcome = "succeeded"
	OutcomeFailed    Outcome = "failed"
)

// Observation reports the outcome for one event. RouteIndex and Action are set
// only when the event reached a route-selected outcome.
type Observation struct {
	Event      event.Event
	RouteIndex *int
	Action     string
	Outcome    Outcome
	Err        error
}

// Observer receives engine event outcomes. Implementations must not change
// engine control flow or results.
type Observer interface {
	ObserveEvent(ctx context.Context, obs Observation) error
}

func routeIndexPtr(index int) *int {
	return &index
}
