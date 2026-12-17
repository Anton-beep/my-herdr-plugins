// Package trigger defines the interface for event sources that feed the engine.
package trigger

import (
	"context"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
)

// Handler processes a batch of events received from a trigger.
type Handler func(ctx context.Context, events []event.Event) error

// Trigger is a long-running event source that invokes handle for each batch.
type Trigger interface {
	Name() string
	Run(ctx context.Context, handle Handler) error
}
