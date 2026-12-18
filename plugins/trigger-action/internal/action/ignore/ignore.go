// Package ignore implements a no-op action that accepts a firing alert without
// spawning an agent or changing Herdr state.
package ignore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action"
)

const actionName = "ignore"

// Action matches alerts and does nothing.
type Action struct{}

// New returns an ignore action.
func New() *Action {
	return &Action{}
}

// Name returns the registry name of the action.
func (a *Action) Name() string {
	return actionName
}

// Validate rejects any params, accepting omitted, null, or empty object values.
func (a *Action) Validate(params json.RawMessage) error {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return fmt.Errorf("validate %s params: %w", actionName, err)
	}
	if len(obj) != 0 {
		return fmt.Errorf("validate %s params: %s takes no params", actionName, actionName)
	}
	return nil
}

// Prepare performs no rendering or validation.
func (a *Action) Prepare(action.Request) (action.Prepared, error) {
	return nil, nil
}

// Execute performs no Herdr side effects.
func (a *Action) Execute(context.Context, action.Prepared) error {
	return nil
}
