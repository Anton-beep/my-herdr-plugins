// Package router maps events to configured actions and their raw parameters.
package router

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
)

// Invocation names the action selected for an event, its raw parameters, and
// the zero-based index of the matched route.
type Invocation struct {
	Action     string
	Params     json.RawMessage
	RouteIndex int
}

// Router evaluates configured routes in order and returns the first match.
type Router struct {
	routes []config.Route
}

// New validates every route's action and params against registry and copies
// the routes while preserving their order.
func New(routes []config.Route, registry *action.Registry) (*Router, error) {
	copied := make([]config.Route, 0, len(routes))
	for i, route := range routes {
		act, ok := registry.Get(route.Action)
		if !ok {
			return nil, fmt.Errorf("router: route %d references unregistered action %q", i, route.Action)
		}
		if err := act.Validate(route.Params); err != nil {
			return nil, fmt.Errorf("router: route %d validate action %q: %w", i, route.Action, err)
		}
		copied = append(copied, copyRoute(route))
	}
	return &Router{routes: copied}, nil
}

// Route returns the first matching action invocation for ev.
func (r *Router) Route(ev event.Event) (Invocation, bool) {
	if r == nil {
		return Invocation{}, false
	}
	for i, route := range r.routes {
		if matchFields(route.Match, ev.Fields) {
			return Invocation{Action: route.Action, Params: route.Params, RouteIndex: i}, true
		}
	}
	return Invocation{}, false
}

func copyRoute(route config.Route) config.Route {
	copied := config.Route{
		Action: route.Action,
		Params: append(json.RawMessage(nil), route.Params...),
	}
	if route.Match != nil {
		copied.Match = make(map[string]string, len(route.Match))
		for key, value := range route.Match {
			copied.Match[key] = value
		}
	}
	return copied
}

func matchFields(match map[string]string, fields map[string]any) bool {
	if len(match) == 0 {
		return true
	}
	for path, want := range match {
		value, ok := lookupField(fields, path)
		if !ok || value == nil {
			return false
		}
		if fmt.Sprint(value) != want {
			return false
		}
	}
	return true
}

func lookupField(fields map[string]any, path string) (any, bool) {
	var current any = fields
	for _, part := range strings.Split(path, ".") {
		switch node := current.(type) {
		case map[string]any:
			value, ok := node[part]
			if !ok {
				return nil, false
			}
			current = value
		case map[string]string:
			value, ok := node[part]
			if !ok {
				return nil, false
			}
			current = value
		default:
			return nil, false
		}
	}
	return current, true
}
