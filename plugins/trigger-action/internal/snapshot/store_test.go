package snapshot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", desc)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func mustJSONString(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal(%v) error = %v", value, err)
	}
	return string(data)
}

func baseTriggers() []Trigger {
	return []Trigger{{
		ID:       "grafana",
		Name:     "Grafana webhook",
		Kind:     "webhook",
		Endpoint: "http://127.0.0.1:8787/webhooks/grafana",
	}}
}

func baseRoutes() []Route {
	return []Route{{
		Match:  map[string]string{},
		Action: "spawn_agent",
		Params: json.RawMessage(`{}`),
	}}
}

func openTestStore(t *testing.T, path string, clock *testClock, triggers []Trigger, routes []Route) (*Store, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	store := Open(path, triggers, routes, Options{
		Now:    clock.Now,
		Logger: log.New(logs, "", 0),
	})
	if store == nil {
		t.Fatal("Open() = nil")
	}
	t.Cleanup(store.Close)
	return store, logs
}

func TestOpenWritesInitialSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "runtime_state.json")
	fixed := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	clock := &testClock{now: fixed}
	logs := &syncBuffer{}
	triggers := []Trigger{{
		ID:       "grafana",
		Name:     "Grafana webhook",
		Kind:     "webhook",
		Endpoint: "http://127.0.0.1:8787/webhooks/grafana",
	}}
	routes := []Route{{
		Match:  map[string]string{"labels.alertname": "High CPU"},
		Action: "spawn_agent",
		Params: json.RawMessage(`{"workspace":"infra"}`),
	}}

	store := Open(path, triggers, routes, Options{
		Now:    clock.Now,
		Logger: log.New(logs, "", 0),
	})
	if store == nil {
		t.Fatal("Open() = nil")
	}
	t.Cleanup(store.Close)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat(%s) error = %v", path, err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("snapshot mode = %o, want 600", info.Mode().Perm())
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("json.Unmarshal(snapshot) error = %v", err)
	}
	if len(doc) != 6 {
		t.Errorf("snapshot keys = %d, want 6: %s", len(doc), raw)
	}
	if got := strings.TrimSpace(string(doc["version"])); got != "1" {
		t.Errorf("snapshot version = %s, want 1", got)
	}
	if got := strings.TrimSpace(string(doc["service_started_at"])); got != `"2026-12-17T12:00:00Z"` {
		t.Errorf("service_started_at = %s, want 2026-12-17T12:00:00Z", got)
	}
	if got := strings.TrimSpace(string(doc["heartbeat_at"])); got != `"2026-12-17T12:00:00Z"` {
		t.Errorf("heartbeat_at = %s, want 2026-12-17T12:00:00Z", got)
	}
	if got := strings.TrimSpace(string(doc["recent_events"])); got != "[]" {
		t.Errorf("recent_events = %s, want []", got)
	}

	var triggerDocs []map[string]json.RawMessage
	if err := json.Unmarshal(doc["triggers"], &triggerDocs); err != nil {
		t.Fatalf("json.Unmarshal(triggers) error = %v", err)
	}
	if len(triggerDocs) != 1 {
		t.Fatalf("triggers len = %d, want 1", len(triggerDocs))
	}
	for _, key := range []string{"id", "name", "kind", "endpoint", "schedule", "next_check"} {
		if _, ok := triggerDocs[0][key]; !ok {
			t.Errorf("trigger JSON missing key %q: %s", key, doc["triggers"])
		}
	}
	if len(triggerDocs[0]) != 6 {
		t.Errorf("trigger JSON keys = %d, want 6: %s", len(triggerDocs[0]), doc["triggers"])
	}
	if _, ok := triggerDocs[0]["last_triggered_at"]; ok {
		t.Errorf("trigger JSON includes last_triggered_at with nil value: %s", doc["triggers"])
	}
	if got := strings.TrimSpace(string(triggerDocs[0]["id"])); got != `"grafana"` {
		t.Errorf("trigger id = %s, want grafana", got)
	}
	if got := strings.TrimSpace(string(triggerDocs[0]["schedule"])); got != `""` {
		t.Errorf("trigger schedule = %s, want empty string", got)
	}
	if got := strings.TrimSpace(string(triggerDocs[0]["next_check"])); got != "null" {
		t.Errorf("trigger next_check = %s, want null", got)
	}

	var routeDocs []map[string]json.RawMessage
	if err := json.Unmarshal(doc["routes"], &routeDocs); err != nil {
		t.Fatalf("json.Unmarshal(routes) error = %v", err)
	}
	if len(routeDocs) != 1 {
		t.Fatalf("routes len = %d, want 1", len(routeDocs))
	}
	for _, key := range []string{"match", "action", "params"} {
		if _, ok := routeDocs[0][key]; !ok {
			t.Errorf("route JSON missing key %q: %s", key, doc["routes"])
		}
	}
	if len(routeDocs[0]) != 3 {
		t.Errorf("route JSON keys = %d, want 3: %s", len(routeDocs[0]), doc["routes"])
	}
	if got := strings.TrimSpace(string(routeDocs[0]["action"])); got != `"spawn_agent"` {
		t.Errorf("route action = %s, want spawn_agent", got)
	}
	if got := strings.TrimSpace(string(routeDocs[0]["params"])); got != `{"workspace":"infra"}` {
		t.Errorf("route params = %s, want workspace params", got)
	}
	var match map[string]string
	if err := json.Unmarshal(routeDocs[0]["match"], &match); err != nil {
		t.Fatalf("json.Unmarshal(match) error = %v", err)
	}
	if len(match) != 1 || match["labels.alertname"] != "High CPU" {
		t.Errorf("route match = %#v, want labels.alertname=High CPU", match)
	}

	snap, err := ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if snap.Version != Version {
		t.Errorf("Version = %d, want %d", snap.Version, Version)
	}
	if !snap.ServiceStartedAt.Equal(fixed) || !snap.HeartbeatAt.Equal(fixed) {
		t.Errorf("timestamps = %v/%v, want %v", snap.ServiceStartedAt, snap.HeartbeatAt, fixed)
	}
	if len(snap.Triggers) != 1 || snap.Triggers[0].ID != "grafana" {
		t.Errorf("Triggers = %#v, want grafana", snap.Triggers)
	}
	if len(snap.Routes) != 1 || snap.Routes[0].Action != "spawn_agent" {
		t.Errorf("Routes = %#v, want spawn_agent", snap.Routes)
	}
	if snap.RecentEvents == nil || len(snap.RecentEvents) != 0 {
		t.Errorf("RecentEvents = %#v, want non-nil empty slice", snap.RecentEvents)
	}

	triggers[0].Name = "mutated trigger"
	routes[0].Match["labels.alertname"] = "mutated match"
	routes[0].Params[0] = '['
	got := store.Snapshot()
	if got.Triggers[0].Name != "Grafana webhook" {
		t.Errorf("store trigger changed with input: %q", got.Triggers[0].Name)
	}
	if got.Routes[0].Match["labels.alertname"] != "High CPU" {
		t.Errorf("store route match changed with input: %#v", got.Routes[0].Match)
	}
	if string(got.Routes[0].Params) != `{"workspace":"infra"}` {
		t.Errorf("store route params changed with input: %s", got.Routes[0].Params)
	}

	got.Triggers[0].Name = "snapshot mutated trigger"
	got.Routes[0].Match["labels.alertname"] = "snapshot mutated match"
	got.Routes[0].Params[0] = '['
	gotAgain := store.Snapshot()
	if gotAgain.Triggers[0].Name != "Grafana webhook" {
		t.Errorf("store trigger changed with snapshot copy: %q", gotAgain.Triggers[0].Name)
	}
	if gotAgain.Routes[0].Match["labels.alertname"] != "High CPU" {
		t.Errorf("store route match changed with snapshot copy: %#v", gotAgain.Routes[0].Match)
	}
	if string(gotAgain.Routes[0].Params) != `{"workspace":"infra"}` {
		t.Errorf("store route params changed with snapshot copy: %s", gotAgain.Routes[0].Params)
	}
	if gotAgain.RecentEvents == nil {
		t.Error("Snapshot().RecentEvents = nil, want non-nil empty slice")
	}

	if strings.Contains(logs.String(), "write runtime snapshot") {
		t.Errorf("unexpected write failure log: %s", logs.String())
	}
}

func TestOpenMergesTriggerLastTriggeredAtAndResetsRunState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime_state.json")
	prevLast := time.Date(2026, 12, 17, 11, 30, 0, 0, time.UTC)
	prevObsolete := time.Date(2026, 12, 17, 10, 45, 0, 0, time.UTC)
	previous := Snapshot{
		Version:          Version,
		ServiceStartedAt: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC),
		HeartbeatAt:      time.Date(2026, 12, 17, 11, 59, 0, 0, time.UTC),
		Triggers: []Trigger{
			{ID: "grafana", Name: "Old Grafana", Kind: "webhook", LastTriggeredAt: &prevLast},
			{ID: "obsolete", Name: "Obsolete", Kind: "webhook", LastTriggeredAt: &prevObsolete},
		},
		Routes: []Route{
			{Match: map[string]string{"old": "route"}, Action: "old_action", Params: json.RawMessage(`{"old":true}`)},
		},
		RecentEvents: []RecentEvent{
			{
				At:        time.Date(2026, 12, 17, 11, 50, 0, 0, time.UTC),
				TriggerID: "grafana",
				Source:    "grafana",
				Kind:      "alert.firing",
				EventID:   "old-event",
				Action:    "old_action",
				Outcome:   engine.OutcomeSucceeded,
			},
		},
	}
	data, err := json.Marshal(previous)
	if err != nil {
		t.Fatalf("json.Marshal(previous) error = %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("WriteFile(%s) error = %v", path, err)
	}

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	clock := &testClock{now: now}
	logs := &syncBuffer{}
	triggers := []Trigger{
		{ID: "grafana", Name: "Grafana webhook", Kind: "webhook", Endpoint: "http://127.0.0.1:8787/webhooks/grafana"},
		{ID: "new-trigger", Name: "New trigger", Kind: "webhook", Endpoint: "http://127.0.0.1:8787/webhooks/new"},
	}
	routes := []Route{
		{Match: map[string]string{"new": "route"}, Action: "spawn_agent", Params: json.RawMessage(`{"new":true}`)},
	}
	store := Open(path, triggers, routes, Options{Now: clock.Now, Logger: log.New(logs, "", 0)})
	if store == nil {
		t.Fatal("Open() = nil")
	}
	t.Cleanup(store.Close)

	disk, err := ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	for _, tc := range []struct {
		name string
		snap Snapshot
	}{
		{name: "memory", snap: store.Snapshot()},
		{name: "disk", snap: disk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := tc.snap
			if snap.Version != Version {
				t.Errorf("Version = %d, want %d", snap.Version, Version)
			}
			if !snap.ServiceStartedAt.Equal(now) {
				t.Errorf("ServiceStartedAt = %v, want %v", snap.ServiceStartedAt, now)
			}
			if !snap.HeartbeatAt.Equal(now) {
				t.Errorf("HeartbeatAt = %v, want %v", snap.HeartbeatAt, now)
			}
			if len(snap.Triggers) != 2 {
				t.Fatalf("Triggers len = %d, want 2", len(snap.Triggers))
			}
			grafana := snap.Triggers[0]
			if grafana.ID != "grafana" || grafana.Name != "Grafana webhook" {
				t.Errorf("Triggers[0] = %#v, want current grafana trigger", grafana)
			}
			if grafana.LastTriggeredAt == nil {
				t.Fatal("grafana LastTriggeredAt = nil, want inherited timestamp")
			}
			if !grafana.LastTriggeredAt.Equal(prevLast) {
				t.Errorf("grafana LastTriggeredAt = %v, want %v", grafana.LastTriggeredAt, prevLast)
			}
			if grafana.LastTriggeredAt.Location() != time.UTC {
				t.Errorf("grafana LastTriggeredAt location = %v, want UTC", grafana.LastTriggeredAt.Location())
			}
			newTrigger := snap.Triggers[1]
			if newTrigger.ID != "new-trigger" || newTrigger.Name != "New trigger" {
				t.Errorf("Triggers[1] = %#v, want current new-trigger", newTrigger)
			}
			if newTrigger.LastTriggeredAt != nil {
				t.Errorf("new-trigger LastTriggeredAt = %v, want nil", newTrigger.LastTriggeredAt)
			}
			for _, trigger := range snap.Triggers {
				if trigger.ID == "obsolete" {
					t.Error("obsolete trigger was inherited")
				}
			}
			if len(snap.Routes) != 1 {
				t.Fatalf("Routes len = %d, want 1", len(snap.Routes))
			}
			if snap.Routes[0].Action != "spawn_agent" || snap.Routes[0].Match["new"] != "route" || string(snap.Routes[0].Params) != `{"new":true}` {
				t.Errorf("Routes[0] = %#v, want current new route", snap.Routes[0])
			}
			if snap.RecentEvents == nil || len(snap.RecentEvents) != 0 {
				t.Errorf("RecentEvents = %#v, want non-nil empty slice", snap.RecentEvents)
			}
		})
	}
}

func TestOpenIgnoresMissingCorruptAndUnsupportedPreviousSnapshot(t *testing.T) {
	fixed := time.Date(2026, 12, 17, 12, 0, 5, 0, time.UTC)
	cases := []struct {
		name    string
		write   func(path string) error
		wantLog []string
	}{
		{
			name:    "missing",
			wantLog: []string{"no runtime snapshot"},
		},
		{
			name: "corrupt",
			write: func(path string) error {
				return os.WriteFile(path, []byte(`{"version":1,"triggers":[`), 0o600)
			},
			wantLog: []string{"parse runtime snapshot"},
		},
		{
			name: "unsupported version",
			write: func(path string) error {
				prevLast := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)
				data, err := json.Marshal(map[string]any{
					"version": 2,
					"triggers": []map[string]any{
						{"id": "grafana", "last_triggered_at": prevLast.Format(time.RFC3339)},
					},
				})
				if err != nil {
					return err
				}
				return os.WriteFile(path, data, 0o600)
			},
			wantLog: []string{"unsupported runtime snapshot version", "got version 2, want 1"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state", "runtime_state.json")
			if tc.write != nil {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatalf("MkdirAll(%s) error = %v", filepath.Dir(path), err)
				}
				if err := tc.write(path); err != nil {
					t.Fatalf("write previous snapshot error = %v", err)
				}
			}
			clock := &testClock{now: fixed}
			logs := &syncBuffer{}
			store := Open(path, baseTriggers(), baseRoutes(), Options{
				Now:    clock.Now,
				Logger: log.New(logs, "", 0),
			})
			if store == nil {
				t.Fatal("Open() = nil")
			}
			t.Cleanup(store.Close)

			snap := store.Snapshot()
			if snap.Version != Version {
				t.Errorf("Version = %d, want %d", snap.Version, Version)
			}
			if !snap.ServiceStartedAt.Equal(fixed) || !snap.HeartbeatAt.Equal(fixed) {
				t.Errorf("timestamps = %v/%v, want %v", snap.ServiceStartedAt, snap.HeartbeatAt, fixed)
			}
			if len(snap.Triggers) != 1 || snap.Triggers[0].ID != "grafana" {
				t.Fatalf("Triggers = %#v, want grafana", snap.Triggers)
			}
			if snap.Triggers[0].LastTriggeredAt != nil {
				t.Errorf("LastTriggeredAt = %v, want nil", snap.Triggers[0].LastTriggeredAt)
			}
			if len(snap.Routes) != 1 || snap.Routes[0].Action != "spawn_agent" {
				t.Errorf("Routes = %#v, want spawn_agent", snap.Routes)
			}
			if len(snap.RecentEvents) != 0 {
				t.Errorf("RecentEvents len = %d, want 0", len(snap.RecentEvents))
			}

			fresh, err := ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile(fresh) error = %v", err)
			}
			if fresh.Version != Version {
				t.Errorf("fresh Version = %d, want %d", fresh.Version, Version)
			}
			if !fresh.ServiceStartedAt.Equal(fixed) || !fresh.HeartbeatAt.Equal(fixed) {
				t.Errorf("fresh timestamps = %v/%v, want %v", fresh.ServiceStartedAt, fresh.HeartbeatAt, fixed)
			}
			if len(fresh.Triggers) != 1 || fresh.Triggers[0].LastTriggeredAt != nil {
				t.Errorf("fresh Triggers = %#v, want grafana with nil LastTriggeredAt", fresh.Triggers)
			}

			logText := logs.String()
			if !strings.Contains(logText, "load previous runtime snapshot") {
				t.Errorf("log = %q, want load previous runtime snapshot warning", logText)
			}
			if !strings.Contains(logText, path) {
				t.Errorf("log = %q, want path %q", logText, path)
			}
			for _, want := range tc.wantLog {
				if !strings.Contains(logText, want) {
					t.Errorf("log = %q, want substring %q", logText, want)
				}
			}
			if strings.Contains(logText, "write runtime snapshot") {
				t.Errorf("unexpected write failure log: %s", logText)
			}
		})
	}
}

func TestHeartbeatUpdatesAndCloseStopsGoroutine(t *testing.T) {
	t.Run("heartbeat updates memory and disk then close stops writes", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		t0 := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
		clock := &testClock{now: t0}
		logs := &syncBuffer{}
		store := Open(path, baseTriggers(), baseRoutes(), Options{
			Now:               clock.Now,
			Logger:            log.New(logs, "", 0),
			HeartbeatInterval: 10 * time.Millisecond,
		})
		if store == nil {
			t.Fatal("Open() = nil")
		}
		t.Cleanup(store.Close)

		if snap := store.Snapshot(); !snap.HeartbeatAt.Equal(t0) {
			t.Fatalf("initial HeartbeatAt = %v, want %v", snap.HeartbeatAt, t0)
		}
		store.Start()

		t1 := t0.Add(time.Second)
		clock.Set(t1)
		waitFor(t, 2*time.Second, "heartbeat t1 in memory and disk", func() bool {
			if snap := store.Snapshot(); !snap.HeartbeatAt.Equal(t1) {
				return false
			}
			disk, err := ReadFile(path)
			return err == nil && disk.HeartbeatAt.Equal(t1)
		})
		if snap := store.Snapshot(); !snap.ServiceStartedAt.Equal(t0) {
			t.Errorf("ServiceStartedAt = %v, want %v", snap.ServiceStartedAt, t0)
		}

		t2 := t0.Add(2 * time.Second)
		clock.Set(t2)
		waitFor(t, 2*time.Second, "heartbeat t2 in memory and disk", func() bool {
			if snap := store.Snapshot(); !snap.HeartbeatAt.Equal(t2) {
				return false
			}
			disk, err := ReadFile(path)
			return err == nil && disk.HeartbeatAt.Equal(t2)
		})

		clock.Set(t0.Add(3 * time.Second))
		store.Close()
		baselineFile, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile after Close error = %v", err)
		}
		baselineSnap := store.Snapshot()
		clock.Set(t0.Add(4 * time.Second))
		time.Sleep(50 * time.Millisecond)
		afterFile, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile after Close wait error = %v", err)
		}
		if !bytes.Equal(baselineFile, afterFile) {
			t.Error("snapshot file changed after Close")
		}
		if !store.Snapshot().HeartbeatAt.Equal(baselineSnap.HeartbeatAt) {
			t.Errorf("HeartbeatAt changed after Close: got %v, want %v", store.Snapshot().HeartbeatAt, baselineSnap.HeartbeatAt)
		}
		store.Close()
		if strings.Contains(logs.String(), "write runtime snapshot") {
			t.Errorf("unexpected write failure log: %s", logs.String())
		}
	})

	t.Run("close before start and twice is safe", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		t0 := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
		clock := &testClock{now: t0}
		logs := &syncBuffer{}
		store := Open(path, baseTriggers(), baseRoutes(), Options{
			Now:               clock.Now,
			Logger:            log.New(logs, "", 0),
			HeartbeatInterval: 10 * time.Millisecond,
		})
		if store == nil {
			t.Fatal("Open() = nil")
		}
		store.Close()
		store.Close()
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile before wait error = %v", err)
		}
		clock.Set(t0.Add(time.Second))
		time.Sleep(30 * time.Millisecond)
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile after wait error = %v", err)
		}
		if !bytes.Equal(before, after) {
			t.Error("snapshot write occurred after Close before Start")
		}
		if snap := store.Snapshot(); !snap.HeartbeatAt.Equal(t0) {
			t.Errorf("HeartbeatAt = %v, want %v", snap.HeartbeatAt, t0)
		}
	})

	t.Run("close does not write final snapshot", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		t0 := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
		clock := &testClock{now: t0}
		logs := &syncBuffer{}
		store := Open(path, baseTriggers(), baseRoutes(), Options{
			Now:               clock.Now,
			Logger:            log.New(logs, "", 0),
			HeartbeatInterval: time.Hour,
		})
		if store == nil {
			t.Fatal("Open() = nil")
		}
		store.Start()
		clock.Set(t0.Add(time.Minute))
		store.Close()
		if snap := store.Snapshot(); !snap.HeartbeatAt.Equal(t0) {
			t.Errorf("HeartbeatAt after Close = %v, want %v (no final write)", snap.HeartbeatAt, t0)
		}
		disk, err := ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if !disk.HeartbeatAt.Equal(t0) {
			t.Errorf("disk HeartbeatAt after Close = %v, want %v", disk.HeartbeatAt, t0)
		}
	})
}

func TestObserveEventBoundsHistorySanitizesErrorAndAttributesTrigger(t *testing.T) {
	t.Run("bounds history and preserves event attribution", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		t0 := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
		clock := &testClock{now: t0}
		store, _ := openTestStore(t, path, clock, baseTriggers(), baseRoutes())

		routeFor := func(i int) (*int, string) {
			switch i % 3 {
			case 0:
				idx := 0
				return &idx, "spawn_agent"
			case 1:
				idx := 1
				return &idx, "spawn_agent"
			default:
				return nil, ""
			}
		}
		outcomeFor := func(i int, hasRoute bool) (engine.Outcome, error) {
			if hasRoute {
				if i%4 == 0 {
					return engine.OutcomeFailed, fmt.Errorf("failure-%d", i)
				}
				return engine.OutcomeSucceeded, nil
			}
			if i%2 == 0 {
				return engine.OutcomeDuplicate, nil
			}
			return engine.OutcomeUnmatched, nil
		}

		for i := 0; i < 25; i++ {
			clock.Set(t0.Add(time.Duration(i) * time.Second))
			route, action := routeFor(i)
			outcome, obsErr := outcomeFor(i, route != nil)
			obs := engine.Observation{
				Event: event.Event{
					Source: "grafana",
					Kind:   "alert.firing",
					ID:     fmt.Sprintf("evt-%d", i),
					Fields: map[string]any{"secret": "DO-NOT-STORE"},
				},
				RouteIndex: route,
				Action:     action,
				Outcome:    outcome,
				Err:        obsErr,
			}
			if err := store.ObserveEvent(context.Background(), obs); err != nil {
				t.Fatalf("ObserveEvent() event %d error = %v", i, err)
			}
		}

		snap := store.Snapshot()
		if len(snap.RecentEvents) != MaxRecentEvents {
			t.Fatalf("RecentEvents len = %d, want %d", len(snap.RecentEvents), MaxRecentEvents)
		}
		for j, ev := range snap.RecentEvents {
			i := j + 5
			wantRoute, wantAction := routeFor(i)
			wantOutcome, wantErr := outcomeFor(i, wantRoute != nil)
			if want := t0.Add(time.Duration(i) * time.Second); !ev.At.Equal(want) {
				t.Errorf("RecentEvents[%d].At = %v, want %v", j, ev.At, want)
			}
			if ev.TriggerID != "grafana" || ev.Source != "grafana" || ev.Kind != "alert.firing" {
				t.Errorf("RecentEvents[%d] identity = %#v", j, ev)
			}
			if want := fmt.Sprintf("evt-%d", i); ev.EventID != want {
				t.Errorf("RecentEvents[%d].EventID = %q, want %q", j, ev.EventID, want)
			}
			if ev.Outcome != wantOutcome {
				t.Errorf("RecentEvents[%d].Outcome = %q, want %q", j, ev.Outcome, wantOutcome)
			}
			if wantRoute != nil {
				if ev.Route == nil || *ev.Route != *wantRoute {
					t.Errorf("RecentEvents[%d].Route = %v, want %d", j, ev.Route, *wantRoute)
				}
				if ev.Action != wantAction {
					t.Errorf("RecentEvents[%d].Action = %q, want %q", j, ev.Action, wantAction)
				}
			} else {
				if ev.Route != nil {
					t.Errorf("RecentEvents[%d].Route = %v, want nil", j, *ev.Route)
				}
				if ev.Action != "" {
					t.Errorf("RecentEvents[%d].Action = %q, want empty", j, ev.Action)
				}
			}
			wantErrText := ""
			if wantErr != nil {
				wantErrText = wantErr.Error()
			}
			if ev.Error != wantErrText {
				t.Errorf("RecentEvents[%d].Error = %q, want %q", j, ev.Error, wantErrText)
			}
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%s) error = %v", path, err)
		}
		if bytes.Contains(raw, []byte("DO-NOT-STORE")) {
			t.Error("snapshot contains event Fields data")
		}
		if bytes.Contains(raw, []byte(`"fields"`)) {
			t.Error("snapshot contains fields key")
		}
		var doc struct {
			RecentEvents []map[string]json.RawMessage `json:"recent_events"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("json.Unmarshal(snapshot) error = %v", err)
		}
		if len(doc.RecentEvents) != MaxRecentEvents {
			t.Fatalf("disk recent_events len = %d, want %d", len(doc.RecentEvents), MaxRecentEvents)
		}
		for j, fields := range doc.RecentEvents {
			i := j + 5
			wantRoute, wantAction := routeFor(i)
			wantOutcome, wantErr := outcomeFor(i, wantRoute != nil)
			for _, key := range []string{"at", "trigger_id", "source", "kind", "event_id", "outcome", "error"} {
				if _, ok := fields[key]; !ok {
					t.Errorf("event %d JSON missing %q", i, key)
				}
			}
			if got, want := string(fields["at"]), mustJSONString(t, t0.Add(time.Duration(i)*time.Second)); got != want {
				t.Errorf("event %d JSON at = %s, want %s", i, got, want)
			}
			if got, want := string(fields["outcome"]), mustJSONString(t, wantOutcome); got != want {
				t.Errorf("event %d JSON outcome = %s, want %s", i, got, want)
			}
			wantErrText := ""
			if wantErr != nil {
				wantErrText = wantErr.Error()
			}
			if got, want := string(fields["error"]), mustJSONString(t, wantErrText); got != want {
				t.Errorf("event %d JSON error = %s, want %s", i, got, want)
			}
			if wantRoute != nil {
				routeRaw, ok := fields["route"]
				if !ok {
					t.Errorf("event %d JSON missing route", i)
				} else if got, want := string(routeRaw), fmt.Sprintf("%d", *wantRoute); got != want {
					t.Errorf("event %d JSON route = %s, want %s", i, got, want)
				}
				if got, want := string(fields["action"]), mustJSONString(t, wantAction); got != want {
					t.Errorf("event %d JSON action = %s, want %s", i, got, want)
				}
			} else {
				if _, ok := fields["route"]; ok {
					t.Errorf("event %d JSON includes route for nil route", i)
				}
				if _, ok := fields["action"]; ok {
					t.Errorf("event %d JSON includes action for empty action", i)
				}
			}
		}
	})

	t.Run("trigger id from handler context falls back to source", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		clock := &testClock{now: time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)}
		store, _ := openTestStore(t, path, clock, baseTriggers(), baseRoutes())

		handler := store.Handler("grafana", func(ctx context.Context, events []event.Event) error {
			idx := 0
			err := store.ObserveEvent(ctx, engine.Observation{
				Event:      events[0],
				RouteIndex: &idx,
				Action:     "spawn_agent",
				Outcome:    engine.OutcomeSucceeded,
			})
			idx = 99
			return err
		})
		if err := handler(context.Background(), []event.Event{{
			Source: "other-source",
			Kind:   "alert.firing",
			ID:     "ctx-id",
			Fields: map[string]any{"secret": "DO-NOT-STORE"},
		}}); err != nil {
			t.Fatalf("Handler() error = %v", err)
		}
		if err := store.ObserveEvent(context.Background(), engine.Observation{
			Event:   event.Event{Source: "fallback-source", Kind: "other.kind", ID: "fallback-id"},
			Outcome: engine.OutcomeFailed,
			Err:     errors.New("before routing"),
		}); err != nil {
			t.Fatalf("ObserveEvent() error = %v", err)
		}

		snap := store.Snapshot()
		if len(snap.RecentEvents) != 2 {
			t.Fatalf("RecentEvents len = %d, want 2", len(snap.RecentEvents))
		}
		first := snap.RecentEvents[0]
		if first.TriggerID != "grafana" {
			t.Errorf("context event TriggerID = %q, want grafana", first.TriggerID)
		}
		if first.Source != "other-source" || first.Kind != "alert.firing" || first.EventID != "ctx-id" {
			t.Errorf("context event identity = %#v", first)
		}
		if first.Route == nil || *first.Route != 0 {
			t.Errorf("context event Route = %v, want copied 0", first.Route)
		}
		if first.Action != "spawn_agent" || first.Outcome != engine.OutcomeSucceeded || first.Error != "" {
			t.Errorf("context event action/outcome/error = %q/%q/%q", first.Action, first.Outcome, first.Error)
		}

		second := snap.RecentEvents[1]
		if second.TriggerID != "fallback-source" {
			t.Errorf("fallback event TriggerID = %q, want fallback-source", second.TriggerID)
		}
		if second.Source != "fallback-source" || second.Kind != "other.kind" || second.EventID != "fallback-id" {
			t.Errorf("fallback event identity = %#v", second)
		}
		if second.Route != nil || second.Action != "" {
			t.Errorf("fallback event route/action = %v/%q, want nil/empty", second.Route, second.Action)
		}
		if second.Outcome != engine.OutcomeFailed || second.Error != "before routing" {
			t.Errorf("fallback event outcome/error = %q/%q", second.Outcome, second.Error)
		}

		snap.Triggers[0].Name = "mutated trigger"
		snap.RecentEvents[0].EventID = "mutated event"
		*snap.RecentEvents[0].Route = 7
		fresh := store.Snapshot()
		if fresh.Triggers[0].Name != "Grafana webhook" {
			t.Errorf("store trigger changed through snapshot copy: %q", fresh.Triggers[0].Name)
		}
		if fresh.RecentEvents[0].EventID != "ctx-id" {
			t.Errorf("store event changed through snapshot copy: %q", fresh.RecentEvents[0].EventID)
		}
		if fresh.RecentEvents[0].Route == nil || *fresh.RecentEvents[0].Route != 0 {
			t.Errorf("store route changed through snapshot copy: %v", fresh.RecentEvents[0].Route)
		}
	})

	t.Run("sanitizes multiline and invalid utf8 errors", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		clock := &testClock{now: time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)}
		store, _ := openTestStore(t, path, clock, baseTriggers(), baseRoutes())

		if err := store.ObserveEvent(context.Background(), engine.Observation{
			Event:   event.Event{Source: "grafana", ID: "multi"},
			Outcome: engine.OutcomeFailed,
			Err:     errors.New("  first line\nsecond line\rthird line \n"),
		}); err != nil {
			t.Fatalf("ObserveEvent(multiline) error = %v", err)
		}
		invalidUTF8 := string([]byte{'b', 'a', 'd', 0xff, ' ', 'b', 'y', 't', 'e'})
		if err := store.ObserveEvent(context.Background(), engine.Observation{
			Event:   event.Event{Source: "grafana", ID: "invalid"},
			Outcome: engine.OutcomeFailed,
			Err:     errors.New(invalidUTF8),
		}); err != nil {
			t.Fatalf("ObserveEvent(invalid utf8) error = %v", err)
		}

		snap := store.Snapshot()
		if len(snap.RecentEvents) != 2 {
			t.Fatalf("RecentEvents len = %d, want 2", len(snap.RecentEvents))
		}
		multi := snap.RecentEvents[0].Error
		if want := "first line second line third line"; multi != want {
			t.Errorf("multiline error = %q, want %q", multi, want)
		}
		if strings.ContainsAny(multi, "\r\n") {
			t.Errorf("multiline error still contains CR/LF: %q", multi)
		}
		got := snap.RecentEvents[1].Error
		if !utf8.ValidString(got) {
			t.Errorf("invalid utf8 error = %q, want valid UTF-8", got)
		}
		if !strings.Contains(got, string(utf8.RuneError)) {
			t.Errorf("invalid utf8 error = %q, want replacement rune", got)
		}
		if !strings.HasPrefix(got, "bad") || !strings.HasSuffix(got, "byte") {
			t.Errorf("invalid utf8 error = %q, want bad...byte", got)
		}
	})

	t.Run("truncates oversized errors at utf8 boundary", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		clock := &testClock{now: time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)}
		store, _ := openTestStore(t, path, clock, baseTriggers(), baseRoutes())

		longASCII := strings.Repeat("a", 600)
		boundarySplit := "a" + strings.Repeat("é", 300)
		evenMultibyte := strings.Repeat("é", 300)
		for i, errText := range []string{longASCII, boundarySplit, evenMultibyte} {
			if err := store.ObserveEvent(context.Background(), engine.Observation{
				Event:   event.Event{Source: "grafana", ID: fmt.Sprintf("long-%d", i)},
				Outcome: engine.OutcomeFailed,
				Err:     errors.New(errText),
			}); err != nil {
				t.Fatalf("ObserveEvent(long %d) error = %v", i, err)
			}
		}

		snap := store.Snapshot()
		if len(snap.RecentEvents) != 3 {
			t.Fatalf("RecentEvents len = %d, want 3", len(snap.RecentEvents))
		}
		ascii := snap.RecentEvents[0].Error
		if len(ascii) != MaxErrorBytes {
			t.Errorf("ascii error len = %d, want %d", len(ascii), MaxErrorBytes)
		}
		if ascii != longASCII[:MaxErrorBytes] {
			t.Errorf("ascii error truncated to wrong content")
		}
		if !utf8.ValidString(ascii) {
			t.Errorf("ascii error = %q, want valid UTF-8", ascii)
		}

		split := snap.RecentEvents[1].Error
		wantSplit := "a" + strings.Repeat("é", 255)
		if len(split) > MaxErrorBytes {
			t.Errorf("boundary-split error len = %d, want <= %d", len(split), MaxErrorBytes)
		}
		if !utf8.ValidString(split) {
			t.Errorf("boundary-split error = %q, want valid UTF-8", split)
		}
		if split != wantSplit {
			t.Errorf("boundary-split error = %q (len %d), want %q (len %d)", split, len(split), wantSplit, len(wantSplit))
		}

		even := snap.RecentEvents[2].Error
		wantEven := strings.Repeat("é", 256)
		if len(even) > MaxErrorBytes {
			t.Errorf("multibyte error len = %d, want <= %d", len(even), MaxErrorBytes)
		}
		if !utf8.ValidString(even) {
			t.Errorf("multibyte error = %q, want valid UTF-8", even)
		}
		if even != wantEven {
			t.Errorf("multibyte error len = %d, want %d", len(even), len(wantEven))
		}

		disk, err := ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if len(disk.RecentEvents) != 3 {
			t.Fatalf("disk RecentEvents len = %d, want 3", len(disk.RecentEvents))
		}
		if disk.RecentEvents[0].Error != ascii || disk.RecentEvents[1].Error != split || disk.RecentEvents[2].Error != even {
			t.Errorf("disk errors differ from memory errors")
		}
	})
}

func TestHandlerUpdatesTriggerActivityOnlyForNonEmptyBatches(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

	t.Run("empty batch leaves last triggered at unset and preserves error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		clock := &testClock{now: t0}
		store, _ := openTestStore(t, path, clock, baseTriggers(), baseRoutes())

		sentinel := errors.New("empty batch failure")
		called := false
		var gotCtx context.Context
		var gotEvents []event.Event
		handler := store.Handler("grafana", func(ctx context.Context, events []event.Event) error {
			called = true
			gotCtx = ctx
			gotEvents = events
			return sentinel
		})
		ctx := context.Background()
		events := []event.Event{}
		if err := handler(ctx, events); err != sentinel {
			t.Fatalf("Handler() error = %v, want %v", err, sentinel)
		}
		if !called {
			t.Fatal("next handler was not called")
		}
		if gotCtx != ctx {
			t.Error("empty batch next handler received a different context")
		}
		if len(gotEvents) != 0 {
			t.Errorf("empty batch next events len = %d, want 0", len(gotEvents))
		}
		if snap := store.Snapshot(); snap.Triggers[0].LastTriggeredAt != nil {
			t.Errorf("LastTriggeredAt = %v, want nil", snap.Triggers[0].LastTriggeredAt)
		}
		disk, err := ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if disk.Triggers[0].LastTriggeredAt != nil {
			t.Errorf("disk LastTriggeredAt = %v, want nil", disk.Triggers[0].LastTriggeredAt)
		}
	})

	t.Run("non-empty batch sets activity and propagates trigger context", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		t1 := t0.Add(2 * time.Minute)
		clock := &testClock{now: t1}
		triggers := append(baseTriggers(), Trigger{ID: "other", Name: "Other"})
		store, _ := openTestStore(t, path, clock, triggers, baseRoutes())

		sentinel := errors.New("next handler failure")
		called := false
		activitySetBeforeNext := false
		var gotEvents []event.Event
		handler := store.Handler("grafana", func(ctx context.Context, events []event.Event) error {
			called = true
			gotEvents = events
			snap := store.Snapshot()
			activitySetBeforeNext = snap.Triggers[0].LastTriggeredAt != nil && snap.Triggers[0].LastTriggeredAt.Equal(t1)
			idx := 0
			if err := store.ObserveEvent(ctx, engine.Observation{
				Event:      events[0],
				RouteIndex: &idx,
				Action:     "spawn_agent",
				Outcome:    engine.OutcomeFailed,
				Err:        sentinel,
			}); err != nil {
				return fmt.Errorf("observe: %w", err)
			}
			return sentinel
		})
		events := []event.Event{
			{Source: "other-source", Kind: "alert.firing", ID: "batch-1"},
			{Source: "other-source", Kind: "alert.firing", ID: "batch-2"},
		}
		if err := handler(context.Background(), events); err != sentinel {
			t.Fatalf("Handler() error = %v, want %v", err, sentinel)
		}
		if !called {
			t.Fatal("next handler was not called")
		}
		if len(gotEvents) != 2 || gotEvents[0].ID != "batch-1" || gotEvents[1].ID != "batch-2" {
			t.Errorf("next handler events = %#v, want original batch", gotEvents)
		}
		if !activitySetBeforeNext {
			t.Error("last_triggered_at was not set before next handler ran")
		}

		snap := store.Snapshot()
		if len(snap.Triggers) != 2 {
			t.Fatalf("Triggers len = %d, want 2", len(snap.Triggers))
		}
		if snap.Triggers[0].LastTriggeredAt == nil {
			t.Fatalf("grafana LastTriggeredAt = nil, want %v", t1)
		}
		if !snap.Triggers[0].LastTriggeredAt.Equal(t1) {
			t.Errorf("grafana LastTriggeredAt = %v, want %v", snap.Triggers[0].LastTriggeredAt, t1)
		}
		if snap.Triggers[0].LastTriggeredAt.Location() != time.UTC {
			t.Errorf("grafana LastTriggeredAt location = %v, want UTC", snap.Triggers[0].LastTriggeredAt.Location())
		}
		if snap.Triggers[1].LastTriggeredAt != nil {
			t.Errorf("other LastTriggeredAt = %v, want nil", snap.Triggers[1].LastTriggeredAt)
		}

		disk, err := ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if disk.Triggers[0].LastTriggeredAt == nil || !disk.Triggers[0].LastTriggeredAt.Equal(t1) {
			t.Errorf("disk grafana LastTriggeredAt = %v, want %v", disk.Triggers[0].LastTriggeredAt, t1)
		}

		if len(snap.RecentEvents) != 1 {
			t.Fatalf("RecentEvents len = %d, want 1", len(snap.RecentEvents))
		}
		ev := snap.RecentEvents[0]
		if ev.TriggerID != "grafana" {
			t.Errorf("RecentEvents[0].TriggerID = %q, want grafana", ev.TriggerID)
		}
		if ev.Source != "other-source" || ev.EventID != "batch-1" {
			t.Errorf("RecentEvents[0] identity = %#v", ev)
		}
		if ev.Action != "spawn_agent" || ev.Outcome != engine.OutcomeFailed || ev.Error != "next handler failure" {
			t.Errorf("RecentEvents[0] action/outcome/error = %q/%q/%q", ev.Action, ev.Outcome, ev.Error)
		}
	})

	t.Run("unknown trigger returns error and handler swallows it", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "runtime_state.json")
		clock := &testClock{now: t0}
		store, logs := openTestStore(t, path, clock, baseTriggers(), baseRoutes())

		err := store.RecordTriggerActivity("missing")
		if err == nil {
			t.Fatal("RecordTriggerActivity() error = nil, want unknown trigger error")
		}
		if !strings.Contains(err.Error(), "missing") {
			t.Errorf("RecordTriggerActivity() error = %q, want trigger ID", err)
		}

		called := false
		handler := store.Handler("missing", func(ctx context.Context, events []event.Event) error {
			called = true
			return nil
		})
		if err := handler(context.Background(), []event.Event{{Source: "other", ID: "x"}}); err != nil {
			t.Fatalf("Handler() error = %v, want nil", err)
		}
		if !called {
			t.Fatal("next handler was not called for unknown trigger")
		}
		if snap := store.Snapshot(); snap.Triggers[0].LastTriggeredAt != nil {
			t.Errorf("LastTriggeredAt = %v, want nil", snap.Triggers[0].LastTriggeredAt)
		}
		logText := logs.String()
		if !strings.Contains(logText, "missing") || !strings.Contains(logText, "unknown trigger") {
			t.Errorf("log = %q, want unknown trigger warning for missing", logText)
		}
	})
}

func TestHandlerAndObserveFailuresAreLoggedAndSwallowed(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "runtime_state.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatalf("Mkdir(%s) error = %v", path, err)
	}

	t0 := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	clock := &testClock{now: t0}
	logs := &syncBuffer{}
	store := Open(path, baseTriggers(), baseRoutes(), Options{
		Now:               clock.Now,
		Logger:            log.New(logs, "", 0),
		HeartbeatInterval: 10 * time.Millisecond,
	})
	if store == nil {
		t.Fatal("Open() = nil")
	}
	t.Cleanup(store.Close)

	snap := store.Snapshot()
	if snap.Version != Version {
		t.Errorf("Version = %d, want %d", snap.Version, Version)
	}
	if len(snap.Triggers) != 1 || snap.Triggers[0].ID != "grafana" {
		t.Errorf("Triggers = %#v, want grafana", snap.Triggers)
	}
	if len(snap.Routes) != 1 || snap.Routes[0].Action != "spawn_agent" {
		t.Errorf("Routes = %#v, want spawn_agent", snap.Routes)
	}
	if snap.RecentEvents == nil || len(snap.RecentEvents) != 0 {
		t.Errorf("RecentEvents = %#v, want non-nil empty slice", snap.RecentEvents)
	}
	if !snap.ServiceStartedAt.Equal(t0) || !snap.HeartbeatAt.Equal(t0) {
		t.Errorf("timestamps = %v/%v, want %v", snap.ServiceStartedAt, snap.HeartbeatAt, t0)
	}

	logText := logs.String()
	if !strings.Contains(logText, "load previous runtime snapshot") || !strings.Contains(logText, path) {
		t.Errorf("logs = %q, want previous snapshot warning naming %q", logText, path)
	}
	if !strings.Contains(logText, "write runtime snapshot") {
		t.Errorf("logs = %q, want initial snapshot write failure", logText)
	}

	nextErr := errors.New("handler next error")
	nextCalled := false
	handler := store.Handler("grafana", func(ctx context.Context, events []event.Event) error {
		nextCalled = true
		return nextErr
	})
	before := logs.String()
	if err := handler(context.Background(), []event.Event{{Source: "grafana", Kind: "alert.firing", ID: "handler-id"}}); err != nextErr {
		t.Fatalf("Handler() error = %v, want %v", err, nextErr)
	}
	if !nextCalled {
		t.Fatal("next handler was not called after write failure")
	}
	handlerLog := strings.TrimPrefix(logs.String(), before)
	if !strings.Contains(handlerLog, "record trigger activity") || !strings.Contains(handlerLog, "grafana") || !strings.Contains(handlerLog, path) {
		t.Errorf("handler log = %q, want write failure naming grafana and %q", handlerLog, path)
	}
	snap = store.Snapshot()
	if snap.Triggers[0].LastTriggeredAt == nil || !snap.Triggers[0].LastTriggeredAt.Equal(t0) {
		t.Errorf("LastTriggeredAt = %v, want %v retained in memory", snap.Triggers[0].LastTriggeredAt, t0)
	}

	observeErr := store.ObserveEvent(context.Background(), engine.Observation{
		Event:   event.Event{Source: "grafana", Kind: "alert.firing", ID: "observe-id"},
		Outcome: engine.OutcomeSucceeded,
	})
	if observeErr == nil {
		t.Fatal("ObserveEvent() error = nil, want persistence error")
	}
	snap = store.Snapshot()
	if len(snap.RecentEvents) != 1 || snap.RecentEvents[0].EventID != "observe-id" {
		t.Fatalf("RecentEvents = %#v, want retained observe-id event", snap.RecentEvents)
	}

	beforeHeartbeat := logs.String()
	initialWrites := strings.Count(beforeHeartbeat, "write runtime snapshot")
	store.Start()
	waitFor(t, 2*time.Second, "first heartbeat failure log", func() bool {
		return strings.Count(logs.String(), "write runtime snapshot") > initialWrites
	})
	t1 := t0.Add(time.Second)
	clock.Set(t1)
	waitFor(t, 2*time.Second, "heartbeat memory update after write failure", func() bool {
		return store.Snapshot().HeartbeatAt.Equal(t1)
	})
	waitFor(t, 2*time.Second, "continued heartbeat failure logs", func() bool {
		return strings.Count(logs.String(), "write runtime snapshot") > initialWrites+1
	})
}
