package ignore

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
)

func TestName(t *testing.T) {
	if got := New().Name(); got != "ignore" {
		t.Errorf("Name() = %q, want %q", got, "ignore")
	}
}

func TestValidateAcceptsNoParams(t *testing.T) {
	cases := []struct {
		name   string
		params json.RawMessage
	}{
		{name: "omitted", params: nil},
		{name: "empty", params: json.RawMessage("")},
		{name: "whitespace", params: json.RawMessage("  \n\t")},
		{name: "null", params: json.RawMessage("null")},
		{name: "empty object", params: json.RawMessage("{}")},
		{name: "empty object with whitespace", params: json.RawMessage(" { } ")},
	}
	act := New()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := act.Validate(tc.params); err != nil {
				t.Errorf("Validate(%q) error = %v, want nil", tc.params, err)
			}
		})
	}
}

func TestValidateRejectsParams(t *testing.T) {
	cases := []struct {
		name   string
		params json.RawMessage
	}{
		{name: "field", params: json.RawMessage(`{"reason":"test"}`)},
		{name: "array", params: json.RawMessage(`[]`)},
		{name: "string", params: json.RawMessage(`"value"`)},
		{name: "number", params: json.RawMessage(`1`)},
		{name: "malformed", params: json.RawMessage(`{`)},
		{name: "trailing data", params: json.RawMessage(`{} {}`)},
	}
	act := New()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := act.Validate(tc.params); err == nil {
				t.Errorf("Validate(%q) error = nil, want error", tc.params)
			}
		})
	}
}

func TestPrepareAndExecuteDoNothing(t *testing.T) {
	act := New()
	prepared, err := act.Prepare(action.Request{
		Event: event.Event{
			Source: "grafana",
			Kind:   "alert.firing",
			ID:     "fp:starts",
			Fields: map[string]any{"labels": map[string]string{"alertname": "scan"}},
		},
	})
	if err != nil {
		t.Fatalf("Prepare() error = %v, want nil", err)
	}
	if prepared != nil {
		t.Errorf("Prepare() prepared = %#v, want nil", prepared)
	}
	if err := act.Execute(context.Background(), prepared); err != nil {
		t.Errorf("Execute() error = %v, want nil", err)
	}
}
