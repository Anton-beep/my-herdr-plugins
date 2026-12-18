// Package snapshot defines the runtime snapshot schema and persists it
// atomically for read-only consumers such as the TUI panel.
package snapshot

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
)

const (
	Version                  = 1
	MaxRecentEvents          = 20
	MaxErrorBytes            = 512
	DefaultHeartbeatInterval = 5 * time.Second
	HeartbeatStaleAfter      = 15 * time.Second
)

var (
	ErrNoSnapshot         = errors.New("no runtime snapshot")
	ErrUnsupportedVersion = errors.New("unsupported runtime snapshot version")
)

// Snapshot is the full runtime state written by the service.
type Snapshot struct {
	Version          int           `json:"version"`
	ServiceStartedAt time.Time     `json:"service_started_at"`
	HeartbeatAt      time.Time     `json:"heartbeat_at"`
	Triggers         []Trigger     `json:"triggers"`
	Routes           []Route       `json:"routes"`
	RecentEvents     []RecentEvent `json:"recent_events"`
}

// Trigger describes one active trigger and its optional scheduling metadata.
type Trigger struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Kind            string     `json:"kind"`
	Endpoint        string     `json:"endpoint"`
	Schedule        string     `json:"schedule"`
	NextCheck       *time.Time `json:"next_check"`
	LastTriggeredAt *time.Time `json:"last_triggered_at,omitempty"`
}

// Route describes one active route in evaluation order.
type Route struct {
	Match  map[string]string `json:"match"`
	Action string            `json:"action"`
	Params json.RawMessage   `json:"params"`
}

// RecentEvent records the bounded outcome history for the current service run.
type RecentEvent struct {
	At        time.Time      `json:"at"`
	TriggerID string         `json:"trigger_id"`
	Source    string         `json:"source"`
	Kind      string         `json:"kind"`
	EventID   string         `json:"event_id"`
	Route     *int           `json:"route,omitempty"`
	Action    string         `json:"action,omitempty"`
	Outcome   engine.Outcome `json:"outcome"`
	Error     string         `json:"error"`
}

// ReadFile reads and validates a version 1 runtime snapshot from path.
func ReadFile(path string) (Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Snapshot{}, fmt.Errorf("%w: %s", ErrNoSnapshot, path)
		}
		return Snapshot{}, fmt.Errorf("read runtime snapshot %s: %w", path, err)
	}

	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, fmt.Errorf("parse runtime snapshot %s: %w", path, err)
	}
	if snap.Version != Version {
		return Snapshot{}, fmt.Errorf("%w: %s: got version %d, want %d", ErrUnsupportedVersion, path, snap.Version, Version)
	}
	return snap, nil
}

// RoutesFromConfig copies configured routes in evaluation order for the
// snapshot, normalizing a nil or empty match map.
func RoutesFromConfig(routes []config.Route) []Route {
	copied := make([]Route, 0, len(routes))
	for _, route := range routes {
		copied = append(copied, Route{
			Match:  copyMatch(route.Match),
			Action: route.Action,
			Params: copyParams(route.Params),
		})
	}
	return copied
}

func sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if !utf8.ValidString(text) {
		text = string([]rune(text))
	}
	text = strings.NewReplacer("\r", " ", "\n", " ").Replace(text)
	text = strings.TrimSpace(text)
	if len(text) > MaxErrorBytes {
		cut := MaxErrorBytes
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut]
	}
	return text
}

func cloneSnapshot(snap Snapshot) Snapshot {
	return Snapshot{
		Version:          snap.Version,
		ServiceStartedAt: snap.ServiceStartedAt,
		HeartbeatAt:      snap.HeartbeatAt,
		Triggers:         cloneTriggers(snap.Triggers),
		Routes:           cloneRoutes(snap.Routes),
		RecentEvents:     cloneRecentEvents(snap.RecentEvents),
	}
}

func cloneTriggers(triggers []Trigger) []Trigger {
	copied := make([]Trigger, 0, len(triggers))
	for _, trigger := range triggers {
		item := trigger
		if trigger.NextCheck != nil {
			nextCheck := *trigger.NextCheck
			item.NextCheck = &nextCheck
		}
		if trigger.LastTriggeredAt != nil {
			lastTriggeredAt := *trigger.LastTriggeredAt
			item.LastTriggeredAt = &lastTriggeredAt
		}
		copied = append(copied, item)
	}
	return copied
}

func cloneRoutes(routes []Route) []Route {
	copied := make([]Route, 0, len(routes))
	for _, route := range routes {
		copied = append(copied, Route{
			Match:  copyMatch(route.Match),
			Action: route.Action,
			Params: copyParams(route.Params),
		})
	}
	return copied
}

func cloneRecentEvents(events []RecentEvent) []RecentEvent {
	copied := make([]RecentEvent, 0, len(events))
	for _, event := range events {
		item := event
		if event.Route != nil {
			route := *event.Route
			item.Route = &route
		}
		copied = append(copied, item)
	}
	return copied
}

func copyMatch(match map[string]string) map[string]string {
	copied := make(map[string]string, len(match))
	for key, value := range match {
		copied[key] = value
	}
	return copied
}

func copyParams(params json.RawMessage) json.RawMessage {
	if params == nil {
		return nil
	}
	copied := make(json.RawMessage, len(params))
	copy(copied, params)
	return copied
}
