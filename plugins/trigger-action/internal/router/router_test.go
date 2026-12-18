package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
)

type stubAction struct {
	name        string
	validateErr error
	validated   []json.RawMessage
}

func (s *stubAction) Name() string {
	return s.name
}

func (s *stubAction) Validate(params json.RawMessage) error {
	s.validated = append(s.validated, append(json.RawMessage(nil), params...))
	return s.validateErr
}

func (s *stubAction) Prepare(action.Request) (action.Prepared, error) {
	return nil, nil
}

func (s *stubAction) Execute(context.Context, action.Prepared) error {
	return nil
}

func TestNewValidatesActionExistsAndParams(t *testing.T) {
	t.Run("unknown action", func(t *testing.T) {
		registry := action.NewRegistry(&stubAction{name: "known"})
		_, err := New([]config.Route{{
			Action: "missing",
			Params: json.RawMessage(`{"workspace":"infra"}`),
		}}, registry)
		if err == nil {
			t.Fatal("New() error = nil, want error for unknown action")
		}
		if !strings.Contains(err.Error(), "missing") {
			t.Errorf("New() error = %q, want action name", err)
		}
	})

	t.Run("validate error", func(t *testing.T) {
		invalid := errors.New("invalid params")
		stub := &stubAction{name: "spawn_agent", validateErr: invalid}
		params := json.RawMessage(`{"workspace":""}`)
		registry := action.NewRegistry(stub)

		_, err := New([]config.Route{{
			Action: "spawn_agent",
			Params: params,
		}}, registry)
		if !errors.Is(err, invalid) {
			t.Fatalf("New() error = %v, want %v", err, invalid)
		}
		if !strings.Contains(err.Error(), "spawn_agent") {
			t.Errorf("New() error = %q, want action name", err)
		}
		if len(stub.validated) != 1 {
			t.Fatalf("Validate() calls = %d, want 1", len(stub.validated))
		}
		if !bytes.Equal(stub.validated[0], params) {
			t.Errorf("Validate() params = %s, want %s", stub.validated[0], params)
		}
	})

	t.Run("valid routes pass raw params", func(t *testing.T) {
		stub := &stubAction{name: "spawn_agent"}
		params := json.RawMessage(`{"workspace":"infra"}`)
		registry := action.NewRegistry(stub)

		_, err := New([]config.Route{{
			Action: "spawn_agent",
			Params: params,
		}}, registry)
		if err != nil {
			t.Fatalf("New() error = %v, want nil", err)
		}
		if len(stub.validated) != 1 || !bytes.Equal(stub.validated[0], params) {
			t.Errorf("Validate() params = %s, want %s", stub.validated, params)
		}
	})
}

func TestRouteMatchesOrderedSpecificThenCatchAll(t *testing.T) {
	stub := &stubAction{name: "spawn_agent"}
	registry := action.NewRegistry(stub)
	r, err := New([]config.Route{
		{
			Match:  map[string]string{"labels.alertname": "High CPU"},
			Action: "spawn_agent",
			Params: json.RawMessage(`{"route":"specific"}`),
		},
		{
			Match:  map[string]string{},
			Action: "spawn_agent",
			Params: json.RawMessage(`{"route":"fallback"}`),
		},
	}, registry)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	t.Run("matching first route returns first", func(t *testing.T) {
		inv, ok := r.Route(event.Event{Fields: map[string]any{
			"labels": map[string]string{"alertname": "High CPU"},
		}})
		if !ok {
			t.Fatal("Route() ok = false, want true")
		}
		if inv.Action != "spawn_agent" {
			t.Errorf("Route() action = %q, want %q", inv.Action, "spawn_agent")
		}
		if string(inv.Params) != `{"route":"specific"}` {
			t.Errorf("Route() params = %s, want specific route params", inv.Params)
		}
	})

	t.Run("non-matching specific route returns catch-all", func(t *testing.T) {
		inv, ok := r.Route(event.Event{Fields: map[string]any{
			"labels": map[string]string{"alertname": "Disk Full"},
		}})
		if !ok {
			t.Fatal("Route() ok = false, want true")
		}
		if string(inv.Params) != `{"route":"fallback"}` {
			t.Errorf("Route() params = %s, want fallback route params", inv.Params)
		}
	})

	t.Run("omitted match is catch-all", func(t *testing.T) {
		fallbackRouter, err := New([]config.Route{{
			Action: "spawn_agent",
			Params: json.RawMessage(`{"route":"implicit-fallback"}`),
		}}, registry)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		inv, ok := fallbackRouter.Route(event.Event{Fields: map[string]any{"status": "firing"}})
		if !ok {
			t.Fatal("Route() ok = false, want true")
		}
		if string(inv.Params) != `{"route":"implicit-fallback"}` {
			t.Errorf("Route() params = %s, want implicit fallback params", inv.Params)
		}
	})
}

func TestRouteReportsZeroBasedRouteIndex(t *testing.T) {
	stub := &stubAction{name: "spawn_agent"}
	registry := action.NewRegistry(stub)
	r, err := New([]config.Route{
		{
			Match:  map[string]string{"labels.alertname": "High CPU"},
			Action: "spawn_agent",
			Params: json.RawMessage(`{"route":"first"}`),
		},
		{
			Match:  map[string]string{"labels.alertname": "Disk Full"},
			Action: "spawn_agent",
			Params: json.RawMessage(`{"route":"second"}`),
		},
	}, registry)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	t.Run("first route match reports index 0", func(t *testing.T) {
		inv, ok := r.Route(event.Event{Fields: map[string]any{
			"labels": map[string]string{"alertname": "High CPU"},
		}})
		if !ok {
			t.Fatal("Route() ok = false, want true")
		}
		if inv.RouteIndex != 0 {
			t.Errorf("Route() route index = %d, want 0", inv.RouteIndex)
		}
	})

	t.Run("second route match reports index 1", func(t *testing.T) {
		inv, ok := r.Route(event.Event{Fields: map[string]any{
			"labels": map[string]string{"alertname": "Disk Full"},
		}})
		if !ok {
			t.Fatal("Route() ok = false, want true")
		}
		if inv.RouteIndex != 1 {
			t.Errorf("Route() route index = %d, want 1", inv.RouteIndex)
		}
	})

	t.Run("no match keeps zero invocation", func(t *testing.T) {
		inv, ok := r.Route(event.Event{Fields: map[string]any{
			"labels": map[string]string{"alertname": "Memory Pressure"},
		}})
		if ok {
			t.Fatalf("Route() = (%#v, true), want false", inv)
		}
		if !reflect.DeepEqual(inv, Invocation{}) {
			t.Errorf("Route() = %#v, want zero Invocation", inv)
		}
	})
}

func TestRouteNoMatchReturnsFalse(t *testing.T) {
	registry := action.NewRegistry(&stubAction{name: "spawn_agent"})
	r, err := New([]config.Route{{
		Match:  map[string]string{"labels.alertname": "High CPU"},
		Action: "spawn_agent",
		Params: json.RawMessage(`{"route":"specific"}`),
	}}, registry)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	inv, ok := r.Route(event.Event{Fields: map[string]any{
		"labels": map[string]string{"alertname": "Disk Full"},
	}})
	if ok {
		t.Fatalf("Route() = (%#v, true), want false", inv)
	}
	if inv.Action != "" || len(inv.Params) != 0 {
		t.Errorf("Route() = %#v, want zero Invocation", inv)
	}

	if _, ok := r.Route(event.Event{Fields: map[string]any{}}); ok {
		t.Error("Route() ok = true for event without labels, want false")
	}
}

func TestRouteMatchesAnnotationsAndScalarFields(t *testing.T) {
	stub := &stubAction{name: "spawn_agent"}
	registry := action.NewRegistry(stub)
	r, err := New([]config.Route{
		{
			Match: map[string]string{
				"annotations.team": "infra",
				"orgId":            "7",
				"status":           "firing",
			},
			Action: "spawn_agent",
			Params: json.RawMessage(`{"route":"annotations"}`),
		},
		{
			Match: map[string]string{
				"details.owner": "alice",
				"orgID":         "42",
			},
			Action: "spawn_agent",
			Params: json.RawMessage(`{"route":"nested-any"}`),
		},
	}, registry)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	t.Run("annotations and scalar fields", func(t *testing.T) {
		inv, ok := r.Route(event.Event{Fields: map[string]any{
			"annotations": map[string]string{"team": "infra"},
			"orgId":       7,
			"status":      "firing",
		}})
		if !ok {
			t.Fatal("Route() ok = false, want true")
		}
		if string(inv.Params) != `{"route":"annotations"}` {
			t.Errorf("Route() params = %s, want annotations route params", inv.Params)
		}
	})

	t.Run("nested map any and scalar field", func(t *testing.T) {
		inv, ok := r.Route(event.Event{Fields: map[string]any{
			"details": map[string]any{"owner": "alice"},
			"orgID":   42,
		}})
		if !ok {
			t.Fatal("Route() ok = false, want true")
		}
		if string(inv.Params) != `{"route":"nested-any"}` {
			t.Errorf("Route() params = %s, want nested-any route params", inv.Params)
		}
	})

	t.Run("missing path does not match", func(t *testing.T) {
		if _, ok := r.Route(event.Event{Fields: map[string]any{
			"annotations": map[string]string{},
			"orgId":       7,
			"status":      "firing",
		}}); ok {
			t.Error("Route() ok = true for missing annotation path, want false")
		}
		if _, ok := r.Route(event.Event{Fields: map[string]any{
			"details": map[string]any{},
			"orgID":   42,
		}}); ok {
			t.Error("Route() ok = true for missing nested map path, want false")
		}
	})

	t.Run("scalar mismatch does not match", func(t *testing.T) {
		if _, ok := r.Route(event.Event{Fields: map[string]any{
			"annotations": map[string]string{"team": "infra"},
			"orgId":       8,
			"status":      "firing",
		}}); ok {
			t.Error("Route() ok = true for mismatched scalar, want false")
		}
	})
}
