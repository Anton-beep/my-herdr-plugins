package panel

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

func TestFormatTimeAndRelative(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 35, 1, 0, time.UTC)
	loc := time.FixedZone("UTC-5", -5*60*60)

	if got, want := formatLocal(now, loc), "2026-12-17 07:35:01"; got != want {
		t.Errorf("formatLocal = %q, want %q", got, want)
	}
	if got, want := formatClock(now, loc), "07:35:01"; got != want {
		t.Errorf("formatClock = %q, want %q", got, want)
	}

	ageCases := []struct {
		name string
		d    time.Duration
		want string
	}{
		{name: "zero", d: 0, want: "0s"},
		{name: "subsecond", d: 400 * time.Millisecond, want: "0s"},
		{name: "seconds floor", d: 2*time.Second + 999*time.Millisecond, want: "2s"},
		{name: "minutes floor", d: 3*time.Minute + 59*time.Second, want: "3m"},
		{name: "hours floor", d: 4*time.Hour + 59*time.Minute, want: "4h"},
		{name: "days floor", d: 5*24*time.Hour + 23*time.Hour, want: "5d"},
	}
	for _, tc := range ageCases {
		if got := formatAge(tc.d); got != tc.want {
			t.Errorf("formatAge(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}

	relCases := []struct {
		name string
		t    time.Time
		want string
	}{
		{name: "now", t: now, want: "0s ago"},
		{name: "subsecond past", t: now.Add(-400 * time.Millisecond), want: "0s ago"},
		{name: "2s past", t: now.Add(-2 * time.Second), want: "2s ago"},
		{name: "3m past", t: now.Add(-3 * time.Minute), want: "3m ago"},
		{name: "future 5m", t: now.Add(5 * time.Minute), want: "in 5m"},
		{name: "future 20s", t: now.Add(20 * time.Second), want: "in 20s"},
		{name: "future subsecond", t: now.Add(400 * time.Millisecond), want: "in 0s"},
	}
	for _, tc := range relCases {
		if got := formatRelative(tc.t, now); got != tc.want {
			t.Errorf("formatRelative(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestMatchSummaryAndDetail(t *testing.T) {
	if got, want := matchSummary(nil), "catch-all"; got != want {
		t.Errorf("matchSummary(nil) = %q, want %q", got, want)
	}
	if got, want := matchSummary(map[string]string{}), "catch-all"; got != want {
		t.Errorf("matchSummary(empty) = %q, want %q", got, want)
	}
	match := map[string]string{
		"severity":  "critical",
		"alertname": "High CPU",
	}
	if got, want := matchSummary(match), "alertname=High CPU, severity=critical"; got != want {
		t.Errorf("matchSummary = %q, want %q", got, want)
	}

	if got, want := matchDetailLines(nil), []string{"any firing alert (catch-all)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("matchDetailLines(nil) = %#v, want %#v", got, want)
	}
	if got, want := matchDetailLines(map[string]string{}), []string{"any firing alert (catch-all)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("matchDetailLines(empty) = %#v, want %#v", got, want)
	}
	wantLines := []string{"alertname=High CPU", "severity=critical"}
	if got := matchDetailLines(match); !reflect.DeepEqual(got, wantLines) {
		t.Errorf("matchDetailLines = %#v, want %#v", got, wantLines)
	}
}

func TestFormatParams(t *testing.T) {
	t.Run("spawn_agent ordered with optional agent_name", func(t *testing.T) {
		params := json.RawMessage(`{"prompt_file":"/tmp/p.md","agent_kind":"codex","workspace":"{{ .Labels.workspace }}","cwd":"/srv","agent_name":"helper","zeta":true,"alpha":{"a":1}}`)
		want := []string{
			"workspace={{ .Labels.workspace }}",
			"cwd=/srv",
			"agent_kind=codex",
			"agent_name=helper",
			"prompt_file=/tmp/p.md",
			`alpha={"a":1}`,
			"zeta=true",
		}
		if got := formatParams("spawn_agent", params); !reflect.DeepEqual(got, want) {
			t.Errorf("formatParams = %#v, want %#v", got, want)
		}
	})

	t.Run("spawn_agent omits absent agent_name and sorts unknown keys", func(t *testing.T) {
		params := json.RawMessage(`{"workspace":"infra","cwd":"/srv","agent_kind":"codex","prompt_file":"prompt.md","zebra":"last","alpha":"first"}`)
		want := []string{
			"workspace=infra",
			"cwd=/srv",
			"agent_kind=codex",
			"prompt_file=prompt.md",
			`alpha="first"`,
			`zebra="last"`,
		}
		if got := formatParams("spawn_agent", params); !reflect.DeepEqual(got, want) {
			t.Errorf("formatParams = %#v, want %#v", got, want)
		}
	})

	t.Run("generic action pretty JSON with sorted keys and no HTML escaping", func(t *testing.T) {
		params := json.RawMessage(`{"z":"last","a":{"b":1,"a":"<x>"},"unknown":true}`)
		wantText := "{\n" +
			"  \"a\": {\n" +
			"    \"a\": \"<x>\",\n" +
			"    \"b\": 1\n" +
			"  },\n" +
			"  \"unknown\": true,\n" +
			"  \"z\": \"last\"\n" +
			"}"
		want := strings.Split(wantText, "\n")
		if got := formatParams("shell", params); !reflect.DeepEqual(got, want) {
			t.Errorf("formatParams = %#v, want %#v", got, want)
		}
	})

	t.Run("invalid JSON falls back to raw string", func(t *testing.T) {
		params := json.RawMessage(`{not-json`)
		if got, want := formatParams("shell", params), []string{`{not-json`}; !reflect.DeepEqual(got, want) {
			t.Errorf("formatParams(invalid) = %#v, want %#v", got, want)
		}
		if got, want := formatParams("spawn_agent", params), []string{`{not-json`}; !reflect.DeepEqual(got, want) {
			t.Errorf("formatParams(spawn_agent invalid) = %#v, want %#v", got, want)
		}
	})

	t.Run("empty params", func(t *testing.T) {
		for _, params := range []json.RawMessage{nil, json.RawMessage(""), json.RawMessage("   "), json.RawMessage("null"), json.RawMessage("{}")} {
			for _, action := range []string{"spawn_agent", "shell"} {
				if got, want := formatParams(action, params), []string{"(none)"}; !reflect.DeepEqual(got, want) {
					t.Errorf("formatParams(%s, %q) = %#v, want %#v", action, string(params), got, want)
				}
			}
		}
	})
}

func TestEventIDSummaryOutcomeAndSanitize(t *testing.T) {
	if got, want := eventIDSummary("short-id"), "short-id"; got != want {
		t.Errorf("eventIDSummary(short) = %q, want %q", got, want)
	}
	id32 := strings.Repeat("a", 32)
	if got := eventIDSummary(id32); got != id32 {
		t.Errorf("eventIDSummary(32 runes) = %q, want unchanged", got)
	}
	id33 := strings.Repeat("é", 33)
	wantSummary := strings.Repeat("é", 31) + "…"
	if got := eventIDSummary(id33); got != wantSummary {
		t.Errorf("eventIDSummary(33 runes) = %q, want %q", got, wantSummary)
	}
	if utf8.RuneCountInString(eventIDSummary(id33)) != 32 {
		t.Errorf("eventIDSummary(33 runes) rune count = %d, want 32", utf8.RuneCountInString(eventIDSummary(id33)))
	}

	outcomeCases := []struct {
		outcome engine.Outcome
		want    string
	}{
		{outcome: engine.OutcomeSucceeded, want: "✓ succeeded"},
		{outcome: engine.OutcomeFailed, want: "✗ failed"},
		{outcome: engine.OutcomeDuplicate, want: "↺ duplicate"},
		{outcome: engine.OutcomeUnmatched, want: "· unmatched"},
	}
	for _, tc := range outcomeCases {
		if got := outcomeLabel(tc.outcome); got != tc.want {
			t.Errorf("outcomeLabel(%q) = %q, want %q", tc.outcome, got, tc.want)
		}
	}

	if got, want := sanitizeDisplayText("  a\nb\rc\r\nd  ", 0), "a b c d"; got != want {
		t.Errorf("sanitizeDisplayText(newlines) = %q, want %q", got, want)
	}
	invalid := string([]byte{0xff, 'o', 'k'})
	if got := sanitizeDisplayText(invalid, 0); !utf8.ValidString(got) || got != "\uFFFDok" {
		t.Errorf("sanitizeDisplayText(invalid utf8) = %q, want %q", got, "\uFFFDok")
	}
	long := strings.Repeat("x", 600)
	if got := sanitizeDisplayText(long, 0); len(got) != 512 {
		t.Errorf("sanitizeDisplayText(600 bytes) len = %d, want 512", len(got))
	}
	multibyte := strings.Repeat("é", 600)
	got := sanitizeDisplayText(multibyte, 0)
	if !utf8.ValidString(got) || len(got) > 512 || len(got) != 512 {
		t.Errorf("sanitizeDisplayText(multibyte) len = %d valid = %v, want valid 512", len(got), utf8.ValidString(got))
	}
	gotCustom := sanitizeDisplayText(strings.Repeat("é", 6), 10)
	if gotCustom != strings.Repeat("é", 5) {
		t.Errorf("sanitizeDisplayText(custom cap) = %q, want 5 runes", gotCustom)
	}
}

func TestTriggerDetailLines(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 35, 1, 0, time.UTC)
	loc := time.FixedZone("UTC-5", -5*60*60)

	grafana := snapshot.Trigger{
		ID:       "grafana",
		Name:     "Grafana webhook",
		Kind:     "webhook",
		Endpoint: "http://127.0.0.1:8787/webhooks/grafana",
	}
	wantGrafana := []string{
		"Grafana webhook (grafana)",
		"id: grafana",
		"kind: webhook",
		"endpoint: http://127.0.0.1:8787/webhooks/grafana",
		"schedule: event-driven — no next check",
		"last fired: never",
		"service: running",
	}
	if got := triggerDetailLines(grafana, now, loc, "running"); !reflect.DeepEqual(got, wantGrafana) {
		t.Errorf("triggerDetailLines(grafana) = %#v, want %#v", got, wantGrafana)
	}

	next := now.Add(5 * time.Minute)
	last := now.Add(-3 * time.Minute)
	scheduled := snapshot.Trigger{
		ID:              "nightly",
		Name:            "Nightly check",
		Kind:            "schedule",
		Endpoint:        "",
		Schedule:        "0 * * * *",
		NextCheck:       &next,
		LastTriggeredAt: &last,
	}
	gotScheduled := triggerDetailLines(scheduled, now, loc, "offline/stale")
	for _, want := range []string{
		"Nightly check (nightly)",
		"endpoint: —",
		"schedule: 0 * * * *",
		"next check: 2026-12-17 07:40:01 (in 5m)",
		"last fired: 2026-12-17 07:32:01 (3m ago)",
		"service: offline/stale",
	} {
		if !containsLine(gotScheduled, want) {
			t.Errorf("triggerDetailLines(scheduled) missing %q in %#v", want, gotScheduled)
		}
	}

	scheduledUnknownNext := scheduled
	scheduledUnknownNext.NextCheck = nil
	if got := triggerDetailLines(scheduledUnknownNext, now, loc, "running"); !containsLine(got, "next check: unknown") {
		t.Errorf("triggerDetailLines(schedule without next) missing unknown next check: %#v", got)
	}

	zeroTime := time.Time{}
	zeroLast := snapshot.Trigger{ID: "zero", Name: "Zero", Kind: "webhook", LastTriggeredAt: &zeroTime}
	if got := triggerDetailLines(zeroLast, now, loc, "running"); !containsLine(got, "last fired: never") {
		t.Errorf("triggerDetailLines(zero last fired) missing never: %#v", got)
	}

	nextOnly := snapshot.Trigger{ID: "other", Name: "Other", Kind: "schedule", Schedule: "", NextCheck: &next}
	gotNextOnly := triggerDetailLines(nextOnly, now, loc, "running")
	if !containsLine(gotNextOnly, "schedule: (none)") {
		t.Errorf("triggerDetailLines(next check without schedule) missing schedule none: %#v", gotNextOnly)
	}
	if !containsLine(gotNextOnly, "next check: 2026-12-17 07:40:01 (in 5m)") {
		t.Errorf("triggerDetailLines(next check without schedule) missing next check: %#v", gotNextOnly)
	}
}

func TestRouteDetailLines(t *testing.T) {
	catchAll := snapshot.Route{
		Action: "spawn_agent",
		Params: json.RawMessage(`{"workspace":"infra","cwd":"/srv","agent_kind":"codex","prompt_file":"p.md"}`),
	}
	wantCatchAll := []string{
		"route 0",
		"match: any firing alert (catch-all)",
		"action: spawn_agent",
		"params:",
		"  workspace=infra",
		"  cwd=/srv",
		"  agent_kind=codex",
		"  prompt_file=p.md",
	}
	if got := routeDetailLines(catchAll, 0); !reflect.DeepEqual(got, wantCatchAll) {
		t.Errorf("routeDetailLines(catch-all) = %#v, want %#v", got, wantCatchAll)
	}

	matched := snapshot.Route{
		Match:  map[string]string{"severity": "critical", "alertname": "High CPU"},
		Action: "shell",
		Params: json.RawMessage(`{"a":{"b":1},"label":"<x>"}`),
	}
	wantMatched := []string{
		"route 1",
		"match:",
		"  alertname=High CPU",
		"  severity=critical",
		"action: shell",
		"params:",
		"  {",
		`    "a": {`,
		`      "b": 1`,
		`    },`,
		`    "label": "<x>"`,
		`  }`,
	}
	if got := routeDetailLines(matched, 1); !reflect.DeepEqual(got, wantMatched) {
		t.Errorf("routeDetailLines(matched) = %#v, want %#v", got, wantMatched)
	}

	noParams := snapshot.Route{Action: "shell"}
	wantNoParams := []string{
		"route 2",
		"match: any firing alert (catch-all)",
		"action: shell",
		"params: (none)",
	}
	if got := routeDetailLines(noParams, 2); !reflect.DeepEqual(got, wantNoParams) {
		t.Errorf("routeDetailLines(no params) = %#v, want %#v", got, wantNoParams)
	}
}

func TestEventDetailLines(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 35, 1, 0, time.UTC)
	loc := time.FixedZone("UTC-5", -5*60*60)
	route := 1
	fullID := strings.Repeat("id-", 20)
	ev := snapshot.RecentEvent{
		At:        now,
		TriggerID: "grafana",
		Source:    "grafana",
		Kind:      "alert.firing",
		EventID:   fullID,
		Route:     &route,
		Action:    "spawn_agent",
		Outcome:   engine.OutcomeSucceeded,
	}
	want := []string{
		"time: 2026-12-17 07:35:01",
		"trigger: grafana",
		"source: grafana",
		"kind: alert.firing",
		"event id: " + fullID,
		"route: 1",
		"action: spawn_agent",
		"outcome: ✓ succeeded",
	}
	if got := eventDetailLines(ev, now, loc); !reflect.DeepEqual(got, want) {
		t.Errorf("eventDetailLines(succeeded) = %#v, want %#v", got, want)
	}

	dup := snapshot.RecentEvent{
		At:        now,
		TriggerID: "grafana",
		Source:    "grafana",
		Kind:      "alert.firing",
		EventID:   "dup-1",
		Outcome:   engine.OutcomeDuplicate,
		Error:     "line1\nline2",
	}
	gotDup := eventDetailLines(dup, now, loc)
	for _, line := range gotDup {
		if strings.HasPrefix(line, "route:") || strings.HasPrefix(line, "action:") {
			t.Errorf("eventDetailLines(duplicate) unexpected %q", line)
		}
	}
	if !containsLine(gotDup, "outcome: ↺ duplicate") {
		t.Errorf("eventDetailLines(duplicate) missing outcome label: %#v", gotDup)
	}
	if !containsLine(gotDup, "error: line1 line2") {
		t.Errorf("eventDetailLines(duplicate) missing sanitized error: %#v", gotDup)
	}
}

func containsLine(lines []string, want string) bool {
	for _, line := range lines {
		if line == want {
			return true
		}
	}
	return false
}
