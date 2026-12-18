package panel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

const (
	localTimeLayout = "2006-01-02 15:04:05"
	clockTimeLayout = "15:04:05"
)

var spawnAgentParamOrder = []string{"workspace", "cwd", "agent_kind", "agent_name", "prompt_file"}

func formatLocal(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	return t.In(loc).Format(localTimeLayout)
}

func formatClock(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	return t.In(loc).Format(clockTimeLayout)
}

func formatAge(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	if d < time.Second {
		return "0s"
	}
	seconds := int64(d / time.Second)
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	minutes := seconds / 60
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	hours := minutes / 60
	if hours < 24 {
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dd", hours/24)
}

func formatRelative(t, now time.Time) string {
	if t.After(now) {
		return "in " + formatAge(t.Sub(now))
	}
	return formatAge(now.Sub(t)) + " ago"
}

func matchSummary(match map[string]string) string {
	if len(match) == 0 {
		return "catch-all"
	}
	keys := sortedMatchKeys(match)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+match[key])
	}
	return strings.Join(parts, ", ")
}

func matchDetailLines(match map[string]string) []string {
	if len(match) == 0 {
		return []string{"any firing alert (catch-all)"}
	}
	keys := sortedMatchKeys(match)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+match[key])
	}
	return lines
}

func sortedMatchKeys(match map[string]string) []string {
	keys := make([]string, 0, len(match))
	for key := range match {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func formatParams(action string, params json.RawMessage) []string {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return []string{"(none)"}
	}
	if action == "spawn_agent" {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err == nil {
			if len(obj) == 0 {
				return []string{"(none)"}
			}
			return formatSpawnAgentParams(obj)
		}
	}

	var value any
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return []string{string(trimmed)}
	}
	if value == nil {
		return []string{"(none)"}
	}
	if obj, ok := value.(map[string]any); ok && len(obj) == 0 {
		return []string{"(none)"}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		return []string{string(trimmed)}
	}
	return strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
}

func formatSpawnAgentParams(obj map[string]json.RawMessage) []string {
	lines := make([]string, 0, len(obj))
	seen := make(map[string]bool, len(obj))
	for _, key := range spawnAgentParamOrder {
		raw, ok := obj[key]
		if !ok {
			continue
		}
		seen[key] = true
		lines = append(lines, key+"="+formatParamValue(raw, true))
	}
	unknown := make([]string, 0, len(obj))
	for key := range obj {
		if !seen[key] {
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	for _, key := range unknown {
		lines = append(lines, key+"="+formatParamValue(obj[key], false))
	}
	if len(lines) == 0 {
		return []string{"(none)"}
	}
	return lines
}

func formatParamValue(raw json.RawMessage, unquoteString bool) string {
	if unquoteString {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return s
		}
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}

func eventIDSummary(id string) string {
	runes := []rune(id)
	if len(runes) <= 32 {
		return id
	}
	return string(runes[:31]) + "…"
}

func sanitizeDisplayText(s string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = snapshot.MaxErrorBytes
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ").Replace(s)
	s = strings.TrimSpace(s)
	if len(s) > maxBytes {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return s
}

func outcomeLabel(o engine.Outcome) string {
	switch o {
	case engine.OutcomeSucceeded:
		return "✓ succeeded"
	case engine.OutcomeFailed:
		return "✗ failed"
	case engine.OutcomeDuplicate:
		return "↺ duplicate"
	case engine.OutcomeUnmatched:
		return "· unmatched"
	default:
		return string(o)
	}
}

func triggerDetailLines(trg snapshot.Trigger, now time.Time, loc *time.Location, serviceState string) []string {
	lines := []string{
		fmt.Sprintf("%s (%s)", trg.Name, trg.ID),
		"id: " + trg.ID,
		"kind: " + trg.Kind,
		"endpoint: " + displayOrDash(trg.Endpoint),
	}
	switch {
	case trg.Schedule == "" && trg.NextCheck == nil:
		lines = append(lines, "schedule: event-driven — no next check")
	case trg.Schedule != "":
		lines = append(lines, "schedule: "+trg.Schedule)
		if trg.NextCheck != nil {
			lines = append(lines, nextCheckLine(*trg.NextCheck, now, loc))
		} else {
			lines = append(lines, "next check: unknown")
		}
	default:
		lines = append(lines, "schedule: (none)")
		lines = append(lines, nextCheckLine(*trg.NextCheck, now, loc))
	}
	if trg.LastTriggeredAt == nil || trg.LastTriggeredAt.IsZero() {
		lines = append(lines, "last fired: never")
	} else {
		lines = append(lines, fmt.Sprintf("last fired: %s (%s)", formatLocal(*trg.LastTriggeredAt, loc), formatRelative(*trg.LastTriggeredAt, now)))
	}
	lines = append(lines, "service: "+serviceState)
	return lines
}

func nextCheckLine(t, now time.Time, loc *time.Location) string {
	return fmt.Sprintf("next check: %s (%s)", formatLocal(t, loc), formatRelative(t, now))
}

func displayOrDash(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

func routeDetailLines(rt snapshot.Route, index int) []string {
	lines := []string{fmt.Sprintf("route %d", index)}
	if len(rt.Match) == 0 {
		lines = append(lines, "match: "+matchDetailLines(rt.Match)[0])
	} else {
		lines = append(lines, "match:")
		for _, line := range matchDetailLines(rt.Match) {
			lines = append(lines, "  "+line)
		}
	}
	lines = append(lines, "action: "+rt.Action)
	params := formatParams(rt.Action, rt.Params)
	if len(params) == 1 && params[0] == "(none)" {
		lines = append(lines, "params: (none)")
	} else {
		lines = append(lines, "params:")
		for _, line := range params {
			lines = append(lines, "  "+line)
		}
	}
	return lines
}

func eventDetailLines(ev snapshot.RecentEvent, now time.Time, loc *time.Location) []string {
	lines := []string{
		"time: " + formatLocal(ev.At, loc),
		"trigger: " + ev.TriggerID,
		"source: " + ev.Source,
		"kind: " + ev.Kind,
		"event id: " + ev.EventID,
	}
	if ev.Route != nil {
		lines = append(lines, fmt.Sprintf("route: %d", *ev.Route))
	}
	if ev.Action != "" {
		lines = append(lines, "action: "+ev.Action)
	}
	lines = append(lines, "outcome: "+outcomeLabel(ev.Outcome))
	if ev.Error != "" {
		lines = append(lines, "error: "+sanitizeDisplayText(ev.Error, snapshot.MaxErrorBytes))
	}
	return lines
}
