// Package agentorigin stores which external trigger started a Herdr agent so
// other plugins can attribute that agent's completion notification.
package agentorigin

import "time"

// DefaultTTL is how long an origin record remains eligible for lookup.
const DefaultTTL = 7 * 24 * time.Hour

// Origin identifies the trigger event that spawned an agent.
type Origin struct {
	PaneID      string    `json:"pane_id"`
	Agent       string    `json:"agent,omitempty"`
	Source      string    `json:"source"`
	Kind        string    `json:"kind"`
	EventID     string    `json:"event_id,omitempty"`
	AlertName   string    `json:"alert_name,omitempty"`
	Severity    string    `json:"severity,omitempty"`
	Summary     string    `json:"summary,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	StartsAt    string    `json:"starts_at,omitempty"`
	RecordedAt  time.Time `json:"recorded_at"`
}
