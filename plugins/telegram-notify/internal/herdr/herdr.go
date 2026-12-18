package herdr

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

// ErrAgentNotFound reports that Herdr no longer knows the requested pane target.
var ErrAgentNotFound = errors.New("agent not found")

// AgentSession is Herdr's reported session identity for an agent.
type AgentSession struct {
	Agent string
	Kind  string
	Value string
}

// AgentState is Herdr's live state for one agent pane.
type AgentState struct {
	Status         string
	StateChangeSeq uint64
	Agent          string
	Name           string
	Cwd            string
	Session        AgentSession
}

// Details is additional notification context gathered after the final state check.
type Details struct {
	Task        string
	LastMessage string
	Screen      string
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
func FormatMessage(event Event, ctx Context, state AgentState, details Details) string {
	agent := firstNonEmpty(
		event.Data.DisplayAgent,
		event.Data.Agent,
		ctx.FocusedPaneAgent,
	)
	if agent == "" {
		agent = "Agent"
	}

	blocked := IsBlocked(event.Data.AgentStatus)
	message := "✅ " + agent + " finished"
	if blocked {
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

	lines := make([]string, 0, 6)
	if project := singleLine(state.Cwd); project != "" {
		lines = append(lines, "Project: "+truncateTailUnits(project, maxProjectUnits))
	}
	if name := singleLine(state.Name); name != "" && name != agent {
		lines = append(lines, "Name: "+name)
	}
	if task := singleLine(details.Task); task != "" {
		lines = append(lines, "Task: "+truncateHeadUnits(task, maxTaskUnits))
	}
	if lastMessage := cleanText(details.LastMessage); lastMessage != "" {
		label := "Reply: "
		if blocked {
			label = "Last message: "
		}
		lines = append(lines, label+truncateHeadUnits(lastMessage, maxMessageUnits))
	}
	if screen := cleanScreen(details.Screen); screen != "" {
		lines = append(lines, "Screen: "+truncateTailUnits(screen, maxScreenUnits))
	}
	if len(lines) > 0 {
		message += "\n" + strings.Join(lines, "\n")
	}
	return truncateHeadUnits(message, maxTotalUnits)
}

const (
	maxTaskUnits       = 300
	maxMessageUnits    = 1200
	maxScreenUnits     = 600
	maxProjectUnits    = 200
	maxTotalUnits      = 4000
	maxScreenLineCount = 12
	borderChars        = "─━│┃┌┐└┘├┤┬┴┼╭╮╯╰═║╔╗╚╝╠╣╦╩╬"
)

func singleLine(value string) string {
	return strings.Join(strings.Fields(cleanText(value)), " ")
}

func cleanText(value string) string {
	value = strings.ToValidUTF8(value, "\uFFFD")
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	value = strings.ReplaceAll(value, "\t", " ")

	var b strings.Builder
	for _, r := range value {
		if r == '\n' || (r >= 0x20 && r != 0x7f) {
			b.WriteRune(r)
		}
	}

	lines := strings.Split(b.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	return text
}

func cleanScreen(raw string) string {
	text := cleanText(raw)
	if text == "" {
		return ""
	}

	cleaned := make([]string, 0, len(text))
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.Trim(line, " "+borderChars))
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}
	if len(cleaned) > maxScreenLineCount {
		cleaned = cleaned[len(cleaned)-maxScreenLineCount:]
	}
	return strings.Join(cleaned, "\n")
}

func truncateHeadUnits(value string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf16Len(value) <= max {
		return value
	}
	if max == 1 {
		return "…"
	}

	var b strings.Builder
	used := 0
	for _, r := range value {
		width := utf16.RuneLen(r)
		if width < 0 {
			width = 1
		}
		if used+width > max-1 {
			break
		}
		b.WriteRune(r)
		used += width
	}
	return b.String() + "…"
}

func truncateTailUnits(value string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf16Len(value) <= max {
		return value
	}
	if max == 1 {
		return "…"
	}

	runes := []rune(value)
	used := 0
	start := len(runes)
	for i := len(runes) - 1; i >= 0; i-- {
		width := utf16.RuneLen(runes[i])
		if width < 0 {
			width = 1
		}
		if used+width > max-1 {
			break
		}
		used += width
		start = i
	}
	return "…" + string(runes[start:])
}

func utf16Len(value string) int {
	units := 0
	for _, r := range value {
		width := utf16.RuneLen(r)
		if width < 0 {
			width = 1
		}
		units += width
	}
	return units
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
