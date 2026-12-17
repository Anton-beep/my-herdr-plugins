// Package action defines the interface shared by trigger actions and a
// registry that maps action names to implementations.
package action

import (
	"context"
	"encoding/json"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
)

// Prepared is an action-specific value produced by Prepare and consumed by
// Execute.
type Prepared any

// Request carries the event and the configured route params for an action.
type Request struct {
	Event  event.Event
	Params json.RawMessage
}

// Action validates, prepares, and executes one named action.
type Action interface {
	Name() string
	Validate(params json.RawMessage) error
	Prepare(req Request) (Prepared, error)
	Execute(ctx context.Context, prepared Prepared) error
}

// Registry maps action names to their implementations.
type Registry struct {
	actions map[string]Action
}

// NewRegistry returns a registry containing actions.
func NewRegistry(actions ...Action) *Registry {
	r := &Registry{actions: make(map[string]Action, len(actions))}
	for _, a := range actions {
		if a == nil {
			continue
		}
		r.actions[a.Name()] = a
	}
	return r
}

// Get returns the action registered under name.
func (r *Registry) Get(name string) (Action, bool) {
	if r == nil {
		return nil, false
	}
	a, ok := r.actions[name]
	return a, ok
}
