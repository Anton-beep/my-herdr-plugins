package snapshot

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
)

func TestReadFileValidMissingCorruptAndUnsupportedVersion(t *testing.T) {
	t.Run("valid v1", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		const raw = `{
			"version": 1,
			"service_started_at": "2026-12-17T12:00:00Z",
			"heartbeat_at": "2026-12-17T12:00:05Z",
			"triggers": [
				{
					"id": "grafana",
					"name": "Grafana webhook",
					"kind": "webhook",
					"endpoint": "http://127.0.0.1:8787/webhooks/grafana",
					"schedule": "",
					"next_check": null,
					"last_triggered_at": "2026-12-17T11:59:00Z"
				}
			],
			"routes": [
				{
					"match": {"labels.alertname": "High CPU"},
					"action": "spawn_agent",
					"params": {"workspace": "infra"}
				},
				{
					"match": {},
					"action": "spawn_agent",
					"params": {"route": "fallback"}
				}
			],
			"recent_events": [
				{
					"at": "2026-12-17T12:00:04Z",
					"trigger_id": "grafana",
					"source": "grafana",
					"kind": "alert.firing",
					"event_id": "abc123",
					"route": 0,
					"action": "spawn_agent",
					"outcome": "succeeded",
					"error": ""
				}
			]
		}`
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", path, err)
		}

		snap, err := ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if snap.Version != Version {
			t.Errorf("Version = %d, want %d", snap.Version, Version)
		}
		if want := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC); !snap.ServiceStartedAt.Equal(want) {
			t.Errorf("ServiceStartedAt = %v, want %v", snap.ServiceStartedAt, want)
		}
		if want := time.Date(2026, 12, 17, 12, 0, 5, 0, time.UTC); !snap.HeartbeatAt.Equal(want) {
			t.Errorf("HeartbeatAt = %v, want %v", snap.HeartbeatAt, want)
		}

		if len(snap.Triggers) != 1 {
			t.Fatalf("Triggers len = %d, want 1", len(snap.Triggers))
		}
		trigger := snap.Triggers[0]
		if trigger.ID != "grafana" || trigger.Name != "Grafana webhook" || trigger.Kind != "webhook" {
			t.Errorf("Trigger = %#v, want grafana webhook fields", trigger)
		}
		if trigger.Endpoint != "http://127.0.0.1:8787/webhooks/grafana" || trigger.Schedule != "" {
			t.Errorf("Trigger endpoint/schedule = %q/%q", trigger.Endpoint, trigger.Schedule)
		}
		if trigger.NextCheck != nil {
			t.Errorf("NextCheck = %v, want nil", trigger.NextCheck)
		}
		if want := time.Date(2026, 12, 17, 11, 59, 0, 0, time.UTC); trigger.LastTriggeredAt == nil || !trigger.LastTriggeredAt.Equal(want) {
			t.Errorf("LastTriggeredAt = %v, want %v", trigger.LastTriggeredAt, want)
		}

		if len(snap.Routes) != 2 {
			t.Fatalf("Routes len = %d, want 2", len(snap.Routes))
		}
		if want := map[string]string{"labels.alertname": "High CPU"}; !reflect.DeepEqual(snap.Routes[0].Match, want) {
			t.Errorf("Routes[0].Match = %#v, want %#v", snap.Routes[0].Match, want)
		}
		if snap.Routes[0].Action != "spawn_agent" || string(snap.Routes[0].Params) != `{"workspace": "infra"}` {
			t.Errorf("Routes[0] = action %q params %s", snap.Routes[0].Action, snap.Routes[0].Params)
		}
		if snap.Routes[1].Match == nil || len(snap.Routes[1].Match) != 0 {
			t.Errorf("Routes[1].Match = %#v, want non-nil empty map", snap.Routes[1].Match)
		}
		if snap.Routes[1].Action != "spawn_agent" || string(snap.Routes[1].Params) != `{"route": "fallback"}` {
			t.Errorf("Routes[1] = action %q params %s", snap.Routes[1].Action, snap.Routes[1].Params)
		}

		if len(snap.RecentEvents) != 1 {
			t.Fatalf("RecentEvents len = %d, want 1", len(snap.RecentEvents))
		}
		ev := snap.RecentEvents[0]
		if want := time.Date(2026, 12, 17, 12, 0, 4, 0, time.UTC); !ev.At.Equal(want) {
			t.Errorf("RecentEvents[0].At = %v, want %v", ev.At, want)
		}
		if ev.TriggerID != "grafana" || ev.Source != "grafana" || ev.Kind != "alert.firing" || ev.EventID != "abc123" {
			t.Errorf("RecentEvents[0] = %#v, want grafana alert.firing abc123", ev)
		}
		if ev.Route == nil || *ev.Route != 0 {
			t.Errorf("RecentEvents[0].Route = %v, want 0", ev.Route)
		}
		if ev.Action != "spawn_agent" || ev.Outcome != engine.OutcomeSucceeded || ev.Error != "" {
			t.Errorf("RecentEvents[0] action/outcome/error = %q/%q/%q", ev.Action, ev.Outcome, ev.Error)
		}
	})

	t.Run("missing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state", "runtime_state.json")
		_, err := ReadFile(path)
		if !errors.Is(err, ErrNoSnapshot) {
			t.Fatalf("ReadFile() error = %v, want ErrNoSnapshot", err)
		}
		if !strings.Contains(err.Error(), path) {
			t.Errorf("ReadFile() error = %q, want path %q", err, path)
		}
	})

	t.Run("corrupt", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		if err := os.WriteFile(path, []byte(`{"version":1,"triggers":[`), 0o600); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", path, err)
		}
		_, err := ReadFile(path)
		if err == nil {
			t.Fatal("ReadFile() error = nil, want parse error")
		}
		if errors.Is(err, ErrNoSnapshot) || errors.Is(err, ErrUnsupportedVersion) {
			t.Fatalf("ReadFile() error = %v, want parse error only", err)
		}
		msg := err.Error()
		if !strings.Contains(msg, path) {
			t.Errorf("ReadFile() error = %q, want path %q", msg, path)
		}
		if !strings.Contains(strings.ToLower(msg), "parse") {
			t.Errorf("ReadFile() error = %q, want parse context", msg)
		}
	})

	t.Run("unsupported version", func(t *testing.T) {
		for _, version := range []int{0, 2, 7} {
			t.Run(fmt.Sprintf("version %d", version), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "runtime_state.json")
				raw := fmt.Sprintf(`{"version":%d,"triggers":[],"routes":[],"recent_events":[]}`, version)
				if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
					t.Fatalf("WriteFile(%s) error = %v", path, err)
				}
				_, err := ReadFile(path)
				if !errors.Is(err, ErrUnsupportedVersion) {
					t.Fatalf("ReadFile() error = %v, want ErrUnsupportedVersion", err)
				}
				msg := err.Error()
				if !strings.Contains(msg, path) {
					t.Errorf("ReadFile() error = %q, want path %q", msg, path)
				}
				if !strings.Contains(msg, fmt.Sprintf("got version %d", version)) {
					t.Errorf("ReadFile() error = %q, want got version %d", msg, version)
				}
				if !strings.Contains(msg, fmt.Sprintf("want %d", Version)) {
					t.Errorf("ReadFile() error = %q, want version %d", msg, Version)
				}
			})
		}
	})
}

func TestRoutesFromConfigCopiesOrderMatchAndParams(t *testing.T) {
	srcMatch := map[string]string{
		"labels.alertname": "High CPU",
		"status":           "firing",
	}
	srcParams := json.RawMessage(`{"workspace":"infra","cwd":"/tmp/infra"}`)
	cfg := []config.Route{
		{Match: srcMatch, Action: "spawn_agent", Params: srcParams},
		{Match: nil, Action: "catch_all", Params: json.RawMessage(`{"route":"nil-match"}`)},
		{Match: map[string]string{}, Action: "catch_all", Params: json.RawMessage(`{"route":"empty-match"}`)},
	}

	got := RoutesFromConfig(cfg)
	if len(got) != 3 {
		t.Fatalf("RoutesFromConfig() len = %d, want 3", len(got))
	}
	wantActions := []string{"spawn_agent", "catch_all", "catch_all"}
	for i, want := range wantActions {
		if got[i].Action != want {
			t.Errorf("RoutesFromConfig()[%d].Action = %q, want %q", i, got[i].Action, want)
		}
	}
	if got[0].Match == nil {
		t.Fatal("RoutesFromConfig()[0].Match = nil, want non-nil map")
	}
	if !reflect.DeepEqual(got[0].Match, srcMatch) {
		t.Errorf("RoutesFromConfig()[0].Match = %#v, want %#v", got[0].Match, srcMatch)
	}
	if string(got[0].Params) != string(srcParams) {
		t.Errorf("RoutesFromConfig()[0].Params = %s, want %s", got[0].Params, srcParams)
	}
	for _, i := range []int{1, 2} {
		if got[i].Match == nil {
			t.Errorf("RoutesFromConfig()[%d].Match = nil, want non-nil empty map", i)
		} else if len(got[i].Match) != 0 {
			t.Errorf("RoutesFromConfig()[%d].Match = %#v, want empty map", i, got[i].Match)
		}
	}

	srcMatch["labels.alertname"] = "mutated"
	delete(srcMatch, "status")
	srcMatch["extra"] = "mutated"
	srcParams[0] = '['
	cfg[0].Action = "mutated"

	if !reflect.DeepEqual(got[0].Match, map[string]string{"labels.alertname": "High CPU", "status": "firing"}) {
		t.Errorf("snapshot match changed with source: %#v", got[0].Match)
	}
	if string(got[0].Params) != `{"workspace":"infra","cwd":"/tmp/infra"}` {
		t.Errorf("snapshot params changed with source: %s", got[0].Params)
	}
	if got[0].Action != "spawn_agent" {
		t.Errorf("snapshot action changed with source: %q", got[0].Action)
	}
	if empty := RoutesFromConfig(nil); empty == nil || len(empty) != 0 {
		t.Errorf("RoutesFromConfig(nil) = %#v, want non-nil empty slice", empty)
	}
}
