package herdr

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrAgentNotFound reports that Herdr no longer knows the requested pane target.
var ErrAgentNotFound = errors.New("agent not found")

// AgentState is Herdr's live state for one agent pane.
type AgentState struct {
	Status         string
	StateChangeSeq uint64
}

// Event is a Herdr plugin event payload.
type Event struct {
	Event string    `json:"event"`
	Data  EventData `json:"data"`
}

// EventData is the per-event detail object in a Herdr event payload.
type EventData struct {
	Type         string `json:"type"`
	PaneID       string `json:"pane_id"`
	WorkspaceID  string `json:"workspace_id"`
	AgentStatus  string `json:"agent_status"`
	Agent        string `json:"agent"`
	DisplayAgent string `json:"display_agent"`
	Title        string `json:"title"`
}

// Context is a snapshot of Herdr's current UI state passed via HERDR_PLUGIN_CONTEXT_JSON.
type Context struct {
	WorkspaceLabel    string `json:"workspace_label"`
	TabLabel          string `json:"tab_label"`
	WorkspaceID       string `json:"workspace_id"`
	TabID             string `json:"tab_id"`
	FocusedPaneID     string `json:"focused_pane_id"`
	FocusedPaneAgent  string `json:"focused_pane_agent"`
	FocusedPaneStatus string `json:"focused_pane_status"`
}

// ParseEvent decodes a Herdr event JSON payload.
func ParseEvent(raw string) (Event, error) {
	var event Event
	if err := json.Unmarshal([]byte(raw), &event); err != nil {
		return Event{}, fmt.Errorf("parse herdr event: %w", err)
	}
	return event, nil
}

// ParseContext decodes a Herdr context JSON snapshot.
func ParseContext(raw string) (Context, error) {
	var ctx Context
	if err := json.Unmarshal([]byte(raw), &ctx); err != nil {
		return Context{}, fmt.Errorf("parse herdr context: %w", err)
	}
	return ctx, nil
}

// ShouldNotify reports whether the event represents an agent finishing or blocked.
func ShouldNotify(event Event) bool {
	return IsDone(event.Data.AgentStatus) || IsBlocked(event.Data.AgentStatus)
}

// IsDone reports whether an agent status means finished and not yet seen.
func IsDone(status string) bool {
	return normalizeStatus(status) == "done"
}

// IsBlocked reports whether an agent status means blocked.
func IsBlocked(status string) bool {
	return normalizeStatus(status) == "blocked"
}

// SameStatus reports whether two agent statuses normalize to the same non-empty value.
func SameStatus(a, b string) bool {
	normalizedA := normalizeStatus(a)
	return normalizedA != "" && normalizedA == normalizeStatus(b)
}

func normalizeStatus(status string) string {
	return strings.ToLower(strings.TrimSpace(status))
}

// FormatMessage renders the done or blocked notification for Telegram.
func FormatMessage(event Event, ctx Context) string {
	agent := firstNonEmpty(
		event.Data.DisplayAgent,
		event.Data.Agent,
		ctx.FocusedPaneAgent,
	)
	if agent == "" {
		agent = "Agent"
	}

	message := "✅ " + agent + " finished"
	if IsBlocked(event.Data.AgentStatus) {
		message = "⚠️ " + agent + " blocked"
	}

	workspace := firstNonEmpty(ctx.WorkspaceLabel, ctx.WorkspaceID)
	tab := firstNonEmpty(ctx.TabLabel, ctx.TabID)

	location := make([]string, 0, 2)
	if workspace != "" {
		location = append(location, workspace)
	}
	if tab != "" {
		location = append(location, tab)
	}
	if len(location) > 0 {
		message += "\n" + strings.Join(location, " · ")
	}

	return message
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
