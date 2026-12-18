package panel

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

func t5Now() time.Time {
	return time.Date(2026, 12, 17, 12, 35, 1, 0, time.UTC)
}

func t5Location() *time.Location {
	return time.FixedZone("Test", -5*60*60)
}

func t5Update(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	updated, _ := m.Update(msg)
	next, ok := updated.(Model)
	if !ok {
		t.Fatalf("Update returned %T, want Model", updated)
	}
	return next
}

func t5Key(code rune, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: text}
}

// renderModel builds an ASCII-profile model, loads snap through Update, and
// sends the default 120x30 window size.
func renderModel(t *testing.T, snap snapshot.Snapshot, opts Options) Model {
	t.Helper()
	if opts.SnapshotPath == "" {
		opts.SnapshotPath = "/state/runtime_state.json"
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return t5Now() }
	}
	if opts.Location == nil {
		opts.Location = t5Location()
	}
	if opts.Profile == colorprofile.Unknown {
		opts.Profile = colorprofile.ASCII
	}
	if opts.Loader == nil {
		opts.Loader = func() (snapshot.Snapshot, error) {
			return snap, nil
		}
	}
	m := NewModel(opts)
	m = t5Update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = t5Update(t, m, snapshotLoadedMsg{snap: snap})
	return m
}

func t5Resize(t *testing.T, m Model, width, height int) Model {
	t.Helper()
	return t5Update(t, m, tea.WindowSizeMsg{Width: width, Height: height})
}

func t5LoadError(t *testing.T, m Model, err error) Model {
	t.Helper()
	return t5Update(t, m, snapshotLoadedMsg{err: err})
}

func t5FailedModel(t *testing.T, err error, opts Options, width, height int) Model {
	t.Helper()
	if opts.SnapshotPath == "" {
		opts.SnapshotPath = "/state/runtime_state.json"
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return t5Now() }
	}
	if opts.Location == nil {
		opts.Location = t5Location()
	}
	if opts.Profile == colorprofile.Unknown {
		opts.Profile = colorprofile.ASCII
	}
	if opts.Loader == nil {
		opts.Loader = func() (snapshot.Snapshot, error) {
			return snapshot.Snapshot{}, err
		}
	}
	m := NewModel(opts)
	m = t5Update(t, m, tea.WindowSizeMsg{Width: width, Height: height})
	m = t5Update(t, m, snapshotLoadedMsg{err: err})
	return m
}

func t5PanelSnapshot(now time.Time) snapshot.Snapshot {
	routeZero := 0
	nextScheduled := now.Add(5 * time.Minute)
	lastScheduled := now.Add(-3 * time.Minute)
	nextOnly := now.Add(10 * time.Minute)
	longEventID := strings.Repeat("evt-", 12)
	return snapshot.Snapshot{
		Version:          snapshot.Version,
		ServiceStartedAt: now.Add(-time.Hour),
		HeartbeatAt:      now,
		Triggers: []snapshot.Trigger{
			{
				ID:       "grafana",
				Name:     "Grafana webhook",
				Kind:     "webhook",
				Endpoint: "http://127.0.0.1:8787/webhooks/grafana",
			},
			{
				ID:              "nightly",
				Name:            "Nightly check",
				Kind:            "schedule",
				Schedule:        "0 * * * *",
				NextCheck:       &nextScheduled,
				LastTriggeredAt: &lastScheduled,
			},
			{
				ID:       "hourly",
				Name:     "Hourly check",
				Kind:     "schedule",
				Schedule: "0 * * * *",
			},
			{
				ID:        "next-only",
				Name:      "Next-only check",
				Kind:      "schedule",
				NextCheck: &nextOnly,
			},
		},
		Routes: []snapshot.Route{
			{
				Action: "spawn_agent",
				Params: []byte(`{"workspace":"infra","cwd":"/srv","agent_kind":"codex","prompt_file":"p.md","agent_name":"helper"}`),
			},
			{
				Match:  map[string]string{"severity": "critical", "alertname": "High CPU"},
				Action: "shell",
				Params: []byte(`{"z":"last","a":{"b":1}}`),
			},
		},
		RecentEvents: []snapshot.RecentEvent{
			{
				At:        now.Add(-2 * time.Minute),
				TriggerID: "grafana",
				Source:    "grafana",
				Kind:      "alert.firing",
				EventID:   longEventID,
				Route:     &routeZero,
				Action:    "spawn_agent",
				Outcome:   engine.OutcomeSucceeded,
				Error:     "execute shell: exit status 1\n" + strings.Repeat("detail-", 20),
			},
			{
				At:        now.Add(-60 * time.Second),
				TriggerID: "grafana",
				Source:    "grafana",
				Kind:      "alert.firing",
				EventID:   "unmatched-event",
				Outcome:   engine.OutcomeUnmatched,
			},
			{
				At:        now.Add(-30 * time.Second),
				TriggerID: "grafana",
				Source:    "grafana",
				Kind:      "alert.firing",
				EventID:   "duplicate-event",
				Outcome:   engine.OutcomeDuplicate,
			},
		},
	}
}

func t5AssertFits(t *testing.T, content string, width, height int) {
	t.Helper()
	lines := strings.Split(content, "\n")
	if len(lines) > height {
		t.Errorf("view has %d lines, want <= %d:\n%s", len(lines), height, content)
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got > width {
			t.Errorf("line %d width = %d, want <= %d: %q", i, got, width, line)
		}
	}
}

func t5StripSGR(s string) string {
	return regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(s, "")
}

func t5SGRBefore(content, label string) string {
	idx := strings.Index(content, label)
	if idx < 0 {
		return ""
	}
	matches := regexp.MustCompile(`\x1b\[[0-9;]*m`).FindAllString(content[:idx], -1)
	if len(matches) == 0 {
		return ""
	}
	return matches[len(matches)-1]
}

func TestViewTriggerDetailsGrafanaAndScheduledVariants(t *testing.T) {
	now := t5Now()
	m := renderModel(t, t5PanelSnapshot(now), Options{DarkBackground: true})
	m = t5Resize(t, m, 80, 24)

	view := m.View().Content
	for _, want := range []string{
		"Trigger Action",
		"● running",
		"Grafana webhook (grafana)",
		"id: grafana",
		"kind: webhook",
		"endpoint: http://127.0.0.1:8787/webhooks/grafana",
		"schedule: event-driven — no next check",
		"last fired: never",
		"service: running",
		"Grafana webhook · webhook · last fired never",
		"╭",
		"│",
		"╰",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("trigger view missing %q:\n%s", want, view)
		}
	}
	t5AssertFits(t, view, 80, 24)

	// Scheduled trigger with next_check: local timestamp and relative time.
	m = t5Update(t, m, t5Key('j', "j"))
	scheduled := m.View().Content
	for _, want := range []string{
		"Nightly check (nightly)",
		"schedule: 0 * * * *",
		"next check: 2026-12-17 07:40:01 (in 5m)",
		"last fired: 2026-12-17 07:32:01 (3m ago)",
		"Nightly check · schedule · last fired 3m ago",
	} {
		if !strings.Contains(scheduled, want) {
			t.Errorf("scheduled trigger view missing %q:\n%s", want, scheduled)
		}
	}

	// Scheduled trigger without next_check.
	m = t5Update(t, m, t5Key('j', "j"))
	unknownNext := m.View().Content
	for _, want := range []string{
		"Hourly check (hourly)",
		"schedule: 0 * * * *",
		"next check: unknown",
		"last fired: never",
	} {
		if !strings.Contains(unknownNext, want) {
			t.Errorf("schedule without next view missing %q:\n%s", want, unknownNext)
		}
	}

	// Schedule empty but next_check present still shows the next check.
	m = t5Update(t, m, t5Key('j', "j"))
	nextOnly := m.View().Content
	for _, want := range []string{
		"Next-only check (next-only)",
		"schedule: (none)",
		"next check: 2026-12-17 07:45:01 (in 10m)",
	} {
		if !strings.Contains(nextOnly, want) {
			t.Errorf("next-check-only view missing %q:\n%s", want, nextOnly)
		}
	}
}

func TestViewRouteListAndDetails(t *testing.T) {
	now := t5Now()
	m := renderModel(t, t5PanelSnapshot(now), Options{DarkBackground: true})
	m = t5Resize(t, m, 80, 36)
	m = t5Update(t, m, t5Key('2', "2"))

	catchAll := m.View().Content
	for _, want := range []string{
		"route 0: catch-all -> spawn_agent",
		"route 1: alertname=High CPU, severity=critical -> shell",
		"route 0",
		"match: any firing alert (catch-all)",
		"action: spawn_agent",
		"workspace=infra",
		"cwd=/srv",
		"agent_kind=codex",
		"agent_name=helper",
		"prompt_file=p.md",
		"╭",
		"╰",
	} {
		if !strings.Contains(catchAll, want) {
			t.Errorf("route view missing %q:\n%s", want, catchAll)
		}
	}
	t5AssertFits(t, catchAll, 80, 36)

	m = t5Update(t, m, t5Key('j', "j"))
	fieldMatch := m.View().Content
	for _, want := range []string{
		"route 1",
		"match:",
		"  alertname=High CPU",
		"  severity=critical",
		"action: shell",
		"params:",
		`  "z": "last"`,
		`  "a": {`,
		`    "b": 1`,
	} {
		if !strings.Contains(fieldMatch, want) {
			t.Errorf("field match route view missing %q:\n%s", want, fieldMatch)
		}
	}
	t5AssertFits(t, fieldMatch, 80, 36)

	empty := t5PanelSnapshot(now)
	empty.Routes = nil
	emptyModel := renderModel(t, empty, Options{DarkBackground: true})
	emptyModel = t5Update(t, emptyModel, t5Key('2', "2"))
	if !strings.Contains(emptyModel.View().Content, "no routes") {
		t.Errorf("empty routes view missing 'no routes':\n%s", emptyModel.View().Content)
	}
}

func TestViewEventsListDetailOutcomesAndEmpty(t *testing.T) {
	now := t5Now()
	m := renderModel(t, t5PanelSnapshot(now), Options{DarkBackground: true})
	m = t5Resize(t, m, 80, 36)
	m = t5Update(t, m, t5Key('3', "3"))

	view := m.View().Content
	for _, want := range []string{
		"07:34:31",
		"07:34:01",
		"07:33:01",
		"route 0",
		"spawn_agent",
		"✓ succeeded",
		"· unmatched",
		"↺ duplicate",
		"duplicate-event",
		"unmatched-event",
		eventIDSummary(strings.Repeat("evt-", 12)),
		"time: 2026-12-17 07:34:31",
		"trigger: grafana",
		"source: grafana",
		"kind: alert.firing",
		"event id: duplicate-event",
		"outcome: ↺ duplicate",
		"╭",
		"╰",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("events view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "route:") || strings.Contains(view, "action:") {
		t.Errorf("duplicate detail unexpectedly includes route/action fields:\n%s", view)
	}
	newest := strings.Index(view, "07:34:31")
	unmatched := strings.Index(view, "07:34:01")
	oldest := strings.Index(view, "07:33:01")
	if !(newest >= 0 && newest < unmatched && unmatched < oldest) {
		t.Errorf("events not newest-first: indices newest=%d unmatched=%d oldest=%d", newest, unmatched, oldest)
	}
	t5AssertFits(t, view, 80, 36)

	// Move to the unmatched event: still no route/action fields.
	m = t5Update(t, m, t5Key('j', "j"))
	unmatchedView := m.View().Content
	for _, want := range []string{"time: 2026-12-17 07:34:01", "event id: unmatched-event", "outcome: · unmatched"} {
		if !strings.Contains(unmatchedView, want) {
			t.Errorf("unmatched detail view missing %q:\n%s", want, unmatchedView)
		}
	}
	if strings.Contains(unmatchedView, "route:") || strings.Contains(unmatchedView, "action:") {
		t.Errorf("unmatched detail unexpectedly includes route/action fields:\n%s", unmatchedView)
	}

	// Move to the oldest event: full ID, route/action, and wrapped error text.
	m = t5Update(t, m, t5Key('j', "j"))
	oldestView := m.View().Content
	for _, want := range []string{
		"time: 2026-12-17 07:33:01",
		"event id: " + strings.Repeat("evt-", 12),
		"route: 0",
		"action: spawn_agent",
		"outcome: ✓ succeeded",
		"error:",
		"detail-detail-",
	} {
		if !strings.Contains(oldestView, want) {
			t.Errorf("oldest detail view missing %q:\n%s", want, oldestView)
		}
	}
	t5AssertFits(t, oldestView, 80, 36)

	empty := t5PanelSnapshot(now)
	empty.RecentEvents = nil
	emptyModel := renderModel(t, empty, Options{DarkBackground: true})
	emptyModel = t5Update(t, emptyModel, t5Key('3', "3"))
	if !strings.Contains(emptyModel.View().Content, "no events yet") {
		t.Errorf("empty events view missing 'no events yet':\n%s", emptyModel.View().Content)
	}
}

func TestViewOutcomeLabelsAndColorsAreRedundant(t *testing.T) {
	now := t5Now()
	snap := snapshot.Snapshot{
		Version:          snapshot.Version,
		ServiceStartedAt: now.Add(-time.Hour),
		HeartbeatAt:      now,
		RecentEvents: []snapshot.RecentEvent{
			{At: now.Add(-4 * time.Minute), TriggerID: "grafana", Source: "grafana", Kind: "alert.firing", EventID: "evt-ok", Outcome: engine.OutcomeSucceeded},
			{At: now.Add(-3 * time.Minute), TriggerID: "grafana", Source: "grafana", Kind: "alert.firing", EventID: "evt-fail", Outcome: engine.OutcomeFailed},
			{At: now.Add(-2 * time.Minute), TriggerID: "grafana", Source: "grafana", Kind: "alert.firing", EventID: "evt-dup", Outcome: engine.OutcomeDuplicate},
			{At: now.Add(-1 * time.Minute), TriggerID: "grafana", Source: "grafana", Kind: "alert.firing", EventID: "evt-unmatched", Outcome: engine.OutcomeUnmatched},
		},
	}
	labels := []string{
		outcomeLabel(engine.OutcomeSucceeded),
		outcomeLabel(engine.OutcomeFailed),
		outcomeLabel(engine.OutcomeDuplicate),
		outcomeLabel(engine.OutcomeUnmatched),
	}

	ascii := renderModel(t, snap, Options{Profile: colorprofile.ASCII, DarkBackground: true})
	ascii = t5Resize(t, ascii, 80, 30)
	ascii = t5Update(t, ascii, t5Key('3', "3"))
	asciiView := ascii.View().Content
	if strings.Contains(asciiView, "\x1b") {
		t.Errorf("ASCII view contains ESC bytes:\n%q", asciiView)
	}
	for _, label := range labels {
		if !strings.Contains(asciiView, label) {
			t.Errorf("ASCII outcome view missing label %q:\n%s", label, asciiView)
		}
	}

	trueColor := renderModel(t, snap, Options{Profile: colorprofile.TrueColor, DarkBackground: true})
	trueColor = t5Resize(t, trueColor, 80, 30)
	trueColor = t5Update(t, trueColor, t5Key('3', "3"))
	coloredView := trueColor.View().Content
	if !strings.Contains(coloredView, "\x1b[") {
		t.Fatalf("TrueColor view has no ANSI SGR codes:\n%q", coloredView)
	}
	colors := make(map[string]string, len(labels))
	for _, label := range labels {
		if !strings.Contains(coloredView, label) {
			t.Errorf("TrueColor outcome view missing label %q:\n%s", label, coloredView)
		}
		code := t5SGRBefore(coloredView, label)
		if code == "" {
			t.Errorf("outcome label %q has no preceding SGR color:\n%q", label, coloredView)
			continue
		}
		if other, ok := colors[code]; ok {
			t.Errorf("outcome labels %q and %q share color code %q", label, other, code)
		}
		colors[code] = label
	}
}

func TestViewErrorBannerWrappingCapAndLastValidRetention(t *testing.T) {
	base := t5Now()
	now := base
	opts := Options{
		Now:            func() time.Time { return now },
		DarkBackground: true,
	}
	snap := t5PanelSnapshot(base)
	m := renderModel(t, snap, opts)
	m = t5Resize(t, m, 80, 24)

	now = base.Add(5 * time.Second)
	longErr := errors.New("first line\nsecond line " + strings.Repeat("x", 1000))
	m = t5LoadError(t, m, longErr)
	view := m.View().Content
	if !strings.Contains(view, "Grafana webhook") {
		t.Errorf("last valid snapshot lost after error:\n%s", view)
	}
	for _, want := range []string{
		"snapshot error:",
		"first line second line",
		"last valid 5s ago",
		"╭",
		"│",
		"╰",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("error banner view missing %q:\n%s", want, view)
		}
	}
	if got := strings.Count(view, "x"); got > snapshot.MaxErrorBytes {
		t.Errorf("error banner has %d x bytes, want <= %d", got, snapshot.MaxErrorBytes)
	}
	if strings.Contains(view, "first line\nsecond line") {
		t.Errorf("error banner retained raw newline:\n%q", view)
	}
	t5AssertFits(t, view, 80, 24)
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "│") {
			if !strings.HasPrefix(line, "│") || !strings.HasSuffix(line, "│") {
				t.Errorf("wrapped content broke pane borders on line %q", line)
			}
		}
	}

	// A later successful load clears the banner.
	now = base.Add(6 * time.Second)
	recovered := snap
	recovered.HeartbeatAt = now
	m = t5Update(t, m, snapshotLoadedMsg{snap: recovered})
	recoveredView := m.View().Content
	for _, unwanted := range []string{"snapshot error:", "last valid"} {
		if strings.Contains(recoveredView, unwanted) {
			t.Errorf("recovered view still contains %q:\n%s", unwanted, recoveredView)
		}
	}
}

func TestViewMissingCorruptUnsupportedSnapshotFrames(t *testing.T) {
	missingErr := fmt.Errorf("%w: /state/runtime_state.json", snapshot.ErrNoSnapshot)
	missing := t5FailedModel(t, missingErr, Options{DarkBackground: true}, 120, 30)
	missingView := missing.View().Content
	for _, want := range []string{
		"no runtime snapshot yet",
		"snapshot path: /state/runtime_state.json",
		"start or restart",
	} {
		if !strings.Contains(missingView, want) {
			t.Errorf("missing snapshot frame missing %q:\n%s", want, missingView)
		}
	}
	t5AssertFits(t, missingView, 120, 30)

	corruptErr := errors.New("parse runtime snapshot /state/runtime_state.json: invalid character '}' looking for beginning of value")
	corrupt := t5FailedModel(t, corruptErr, Options{DarkBackground: true}, 120, 30)
	corruptView := corrupt.View().Content
	for _, want := range []string{
		"snapshot error",
		"snapshot path: /state/runtime_state.json",
		"parse runtime snapshot /state/runtime_state.json: invalid character",
		"start or restart",
	} {
		if !strings.Contains(corruptView, want) {
			t.Errorf("corrupt snapshot frame missing %q:\n%s", want, corruptView)
		}
	}
	t5AssertFits(t, corruptView, 120, 30)

	unsupportedErr := fmt.Errorf("%w: /state/runtime_state.json: got version 2, want 1", snapshot.ErrUnsupportedVersion)
	unsupported := t5FailedModel(t, unsupportedErr, Options{DarkBackground: true}, 120, 30)
	unsupportedView := unsupported.View().Content
	for _, want := range []string{
		"snapshot error",
		"unsupported runtime snapshot version",
		"/state/runtime_state.json: got version 2, want 1",
		"want 1",
	} {
		if !strings.Contains(unsupportedView, want) {
			t.Errorf("unsupported snapshot frame missing %q:\n%s", want, unsupportedView)
		}
	}
	t5AssertFits(t, unsupportedView, 120, 30)

	// Small frames wrap/clip without breaking dimensions.
	smallMissing := t5FailedModel(t, missingErr, Options{DarkBackground: true}, 50, 10)
	t5AssertFits(t, smallMissing.View().Content, 50, 10)
	smallCorrupt := t5FailedModel(t, corruptErr, Options{DarkBackground: true}, 50, 10)
	t5AssertFits(t, smallCorrupt.View().Content, 50, 10)
	smallUnsupported := t5FailedModel(t, unsupportedErr, Options{DarkBackground: true}, 50, 10)
	t5AssertFits(t, smallUnsupported.View().Content, 50, 10)
}

func TestViewResponsiveLayoutsAndBounds(t *testing.T) {
	now := t5Now()
	base := renderModel(t, t5PanelSnapshot(now), Options{DarkBackground: true})

	wide := base
	wide = t5Resize(t, wide, 120, 30)
	wideView := wide.View().Content
	t5AssertFits(t, wideView, 120, 30)
	sideBySide := false
	for _, line := range strings.Split(wideView, "\n") {
		if strings.Contains(line, "(grafana)") && strings.Contains(line, "webhook · webhook") {
			sideBySide = true
			break
		}
	}
	if !sideBySide {
		t.Errorf("120x30 view does not show list and detail side by side:\n%s", wideView)
	}
	for _, want := range []string{"╭", "╮", "╰", "╯", "│"} {
		if !strings.Contains(wideView, want) {
			t.Errorf("120x30 view missing border %q:\n%s", want, wideView)
		}
	}

	stacked := t5Resize(t, base, 80, 24)
	stackedView := stacked.View().Content
	t5AssertFits(t, stackedView, 80, 24)
	listRowIdx := strings.Index(stackedView, "last fired never")
	detailIdx := strings.Index(stackedView, "(grafana)")
	if listRowIdx < 0 || detailIdx < 0 || listRowIdx >= detailIdx {
		t.Errorf("80x24 stacked order list=%d detail=%d, want list before detail:\n%s", listRowIdx, detailIdx, stackedView)
	}
	for _, line := range strings.Split(stackedView, "\n") {
		if strings.Contains(line, "(grafana)") && strings.Contains(line, "last fired never") {
			t.Errorf("80x24 stacked view rendered side by side: %q", line)
		}
	}

	// The minimum supported size keeps one list row and one detail row.
	minimum := t5Resize(t, base, 50, 10)
	minLayout := minimum.layout()
	if minLayout.listRows < 1 || minLayout.detailRows < 1 {
		t.Fatalf("50x10 layout rows = %d/%d, want >=1 each", minLayout.listRows, minLayout.detailRows)
	}
	minimumView := minimum.View().Content
	if strings.Contains(minimumView, "pane too small") {
		t.Errorf("50x10 view incorrectly shows too-small hint:\n%s", minimumView)
	}
	for _, want := range []string{"Grafana webhook · webhook · last fired never", "Grafana webhook (grafana)"} {
		if !strings.Contains(minimumView, want) {
			t.Errorf("50x10 view missing %q:\n%s", want, minimumView)
		}
	}
	t5AssertFits(t, minimumView, 50, 10)

	tooSmall := t5Resize(t, base, 40, 8)
	tooSmallView := tooSmall.View().Content
	if !strings.Contains(tooSmallView, "pane too small: need at least 50x10 (have 40x8)") {
		t.Errorf("40x8 view = %q, want too-small hint with 50x10 and current size", tooSmallView)
	}

	for _, tc := range []struct{ width, height int }{
		{120, 30},
		{80, 24},
		{60, 15},
	} {
		m := t5Resize(t, base, tc.width, tc.height)
		t5AssertFits(t, m.View().Content, tc.width, tc.height)
	}

	for _, tc := range []struct{ width, height int }{
		{0, 0},
		{-1, -1},
		{0, 24},
		{80, 0},
		{10, 5},
	} {
		m := t5Resize(t, base, tc.width, tc.height)
		if got := m.View().Content; got == "" {
			t.Errorf("view at %dx%d is empty", tc.width, tc.height)
		}
	}
}

func TestViewHelpShowsAllBindingsAndScrolledDetail(t *testing.T) {
	now := t5Now()
	m := renderModel(t, t5PanelSnapshot(now), Options{DarkBackground: true})
	m = t5Resize(t, m, 80, 12)
	initial := m.View().Content
	if !strings.Contains(initial, "(grafana)") {
		t.Fatalf("initial 80x12 detail missing title:\n%s", initial)
	}

	m = t5Update(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	scrolled := m.View().Content
	for _, want := range []string{"kind: webhook", "endpoint: http://127.0.0.1:8787/webhooks/grafana"} {
		if !strings.Contains(scrolled, want) {
			t.Errorf("scrolled detail view missing %q:\n%s", want, scrolled)
		}
	}
	if strings.Contains(scrolled, "(grafana)") {
		t.Errorf("scrolled detail view still shows first line:\n%s", scrolled)
	}

	helpModel := renderModel(t, t5PanelSnapshot(now), Options{DarkBackground: true})
	helpModel = t5Update(t, helpModel, t5Key('?', "?"))
	helpView := helpModel.View().Content
	for _, want := range []string{
		"Keyboard shortcuts",
		"q/ctrl+c",
		"tab/shift+tab",
		"1/2/3",
		"up/down or j/k",
		"home/end or g/G",
		"pgup/pgdown",
		"pgdn",
		"r",
		"?",
		"esc",
	} {
		if !strings.Contains(helpView, want) {
			t.Errorf("help view missing %q:\n%s", want, helpView)
		}
	}
	t5AssertFits(t, helpView, 120, 30)

	// Help is bounded at the minimum pane size.
	helpModel = t5Resize(t, helpModel, 50, 10)
	smallHelp := helpModel.View().Content
	t5AssertFits(t, smallHelp, 50, 10)
	for _, want := range []string{"Keyboard shortcuts", "q/ctrl+c", "tab/shift+tab", "1/2/3", "up/down or j/k", "home/end or g/G", "pgup/pgdown", "pgdn", "r", "?", "esc"} {
		if !strings.Contains(smallHelp, want) {
			t.Errorf("50x10 help view missing %q:\n%s", want, smallHelp)
		}
	}

	// Dark and light backgrounds change theme colors without changing labels.
	dark := renderModel(t, t5PanelSnapshot(now), Options{Profile: colorprofile.TrueColor, DarkBackground: true})
	dark = t5Resize(t, dark, 80, 24)
	light := renderModel(t, t5PanelSnapshot(now), Options{Profile: colorprofile.TrueColor, DarkBackground: false})
	light = t5Resize(t, light, 80, 24)
	darkView := dark.View().Content
	lightView := light.View().Content
	for _, want := range []string{"Trigger Action", "● running", "Grafana webhook (grafana)"} {
		if !strings.Contains(darkView, want) {
			t.Errorf("dark view missing %q:\n%s", want, darkView)
		}
		if !strings.Contains(lightView, want) {
			t.Errorf("light view missing %q:\n%s", want, lightView)
		}
	}
	if darkView == lightView {
		t.Error("dark and light background views are identical, want theme difference")
	}
	if t5StripSGR(darkView) != t5StripSGR(lightView) {
		t.Errorf("dark and light labels differ after stripping ANSI:\ndark:\n%s\nlight:\n%s", t5StripSGR(darkView), t5StripSGR(lightView))
	}
}
