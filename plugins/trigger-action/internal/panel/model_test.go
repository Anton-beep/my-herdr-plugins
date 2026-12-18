package panel

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

func t4Now() time.Time {
	return time.Date(2026, 12, 17, 12, 35, 1, 0, time.UTC)
}

func t4Loc() *time.Location {
	return time.FixedZone("UTC-5", -5*60*60)
}

func t4Snapshot(now time.Time) snapshot.Snapshot {
	route := 0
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
		},
		Routes: []snapshot.Route{
			{Action: "spawn_agent"},
			{
				Match:  map[string]string{"alertname": "High CPU"},
				Action: "shell",
			},
		},
		RecentEvents: []snapshot.RecentEvent{
			{
				At:        now.Add(-2 * time.Minute),
				TriggerID: "grafana",
				Source:    "grafana",
				Kind:      "alert.firing",
				EventID:   "old-event",
				Route:     &route,
				Action:    "spawn_agent",
				Outcome:   engine.OutcomeSucceeded,
			},
			{
				At:        now.Add(-30 * time.Second),
				TriggerID: "grafana",
				Source:    "grafana",
				Kind:      "alert.firing",
				EventID:   "new-event",
				Outcome:   engine.OutcomeUnmatched,
			},
		},
	}
}

func t4SnapshotWithTriggers(now time.Time, count int) snapshot.Snapshot {
	snap := t4Snapshot(now)
	snap.Triggers = make([]snapshot.Trigger, 0, count)
	for i := 0; i < count; i++ {
		snap.Triggers = append(snap.Triggers, snapshot.Trigger{
			ID:       "trig-" + string(rune('a'+i)),
			Name:     "Trigger " + string(rune('A'+i)),
			Kind:     "webhook",
			Endpoint: "http://127.0.0.1:8787/webhooks/" + string(rune('a'+i)),
		})
	}
	return snap
}

func t4Model(loader func() (snapshot.Snapshot, error), nowFn func() time.Time) Model {
	return NewModel(Options{
		Loader:         loader,
		SnapshotPath:   "/state/runtime_state.json",
		Now:            nowFn,
		Location:       t4Loc(),
		Profile:        colorprofile.ASCII,
		DarkBackground: true,
	})
}

func t4Update(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(msg)
	next, ok := updated.(Model)
	if !ok {
		t.Fatalf("Update returned %T, want Model", updated)
	}
	return next, cmd
}

func t4RunLoadCmd(t *testing.T, cmd tea.Cmd) snapshotLoadedMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("load command is nil")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		if len(batch) == 0 {
			t.Fatal("batch command is empty")
		}
		msg = batch[0]()
	}
	loaded, ok := msg.(snapshotLoadedMsg)
	if !ok {
		t.Fatalf("load command yielded %T, want snapshotLoadedMsg", msg)
	}
	return loaded
}

func t4Key(code rune, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: text}
}

func t4Load(t *testing.T, m Model, snap snapshot.Snapshot) Model {
	t.Helper()
	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = t4Update(t, m, snapshotLoadedMsg{snap: snap})
	return m
}

func TestModelLoadsSnapshotTracksServiceStateAndErrors(t *testing.T) {
	now := t4Now()
	loads := 0
	var loadErr error
	snap := t4Snapshot(now)
	m := t4Model(func() (snapshot.Snapshot, error) {
		loads++
		if loadErr != nil {
			return snapshot.Snapshot{}, loadErr
		}
		return snap, nil
	}, func() time.Time { return now })

	initCmd := m.Init()
	if initCmd == nil {
		t.Fatal("Init() = nil, want batch command")
	}
	if loads != 0 {
		t.Fatalf("NewModel/Init invoked loader eagerly: loads = %d", loads)
	}
	loaded := t4RunLoadCmd(t, initCmd)
	if loaded.err != nil {
		t.Fatalf("initial load error = %v", loaded.err)
	}
	m, _ = t4Update(t, m, loaded)
	if !m.haveSnapshot || m.loadErr != nil {
		t.Fatalf("after load haveSnapshot=%v loadErr=%v", m.haveSnapshot, m.loadErr)
	}
	if !m.lastValidAt.Equal(t4Now()) {
		t.Errorf("lastValidAt = %v, want %v", m.lastValidAt, t4Now())
	}
	if got := m.serviceState(); got != "running" {
		t.Errorf("serviceState() = %q, want running", got)
	}

	// Heartbeat boundary: <= 15s running, > 15s offline/stale, future running.
	now = t4Now().Add(15 * time.Second)
	if got := m.serviceState(); got != "running" {
		t.Errorf("serviceState(15s) = %q, want running", got)
	}
	now = t4Now().Add(15*time.Second + time.Nanosecond)
	if got := m.serviceState(); got != "offline/stale" {
		t.Errorf("serviceState(15s+1ns) = %q, want offline/stale", got)
	}
	now = t4Now().Add(-time.Hour)
	if got := m.serviceState(); got != "running" {
		t.Errorf("serviceState(future heartbeat) = %q, want running", got)
	}
	futureView := m.View().Content
	if !strings.Contains(futureView, "running") || !strings.Contains(futureView, "heartbeat in 1h") {
		t.Errorf("future heartbeat view missing running/in 1h:\n%s", futureView)
	}

	now = t4Now()
	loadErr = errors.New("read runtime snapshot: corrupt")
	m, cmd := t4Update(t, m, t4Key('r', "r"))
	if loads != 1 {
		t.Fatalf("before refresh loads = %d, want 1", loads)
	}
	errMsg := t4RunLoadCmd(t, cmd)
	if errMsg.err == nil {
		t.Fatal("refresh command yielded nil error, want loader error")
	}
	if loads != 2 {
		t.Fatalf("after refresh loads = %d, want 2", loads)
	}
	m, _ = t4Update(t, m, errMsg)
	if got := m.serviceState(); got != "snapshot error" {
		t.Errorf("serviceState(error) = %q, want snapshot error", got)
	}
	if !m.haveSnapshot {
		t.Error("haveSnapshot = false after error, want previous snapshot retained")
	}
	if !m.lastValidAt.Equal(t4Now()) {
		t.Errorf("lastValidAt = %v, want previous %v", m.lastValidAt, t4Now())
	}
	errorView := m.View().Content
	for _, want := range []string{"snapshot error", "read runtime snapshot: corrupt", "Grafana webhook"} {
		if !strings.Contains(errorView, want) {
			t.Errorf("error view missing %q:\n%s", want, errorView)
		}
	}

	// Error after a valid snapshot keeps lastValidAt and shows its age.
	now = t4Now().Add(5 * time.Second)
	m, _ = t4Update(t, m, snapshotLoadedMsg{err: errors.New("parse snapshot: truncated")})
	if !m.lastValidAt.Equal(t4Now()) {
		t.Errorf("lastValidAt after second error = %v, want %v", m.lastValidAt, t4Now())
	}
	agedView := m.View().Content
	for _, want := range []string{"snapshot error: parse snapshot: truncated", "last valid 5s ago", "Grafana webhook"} {
		if !strings.Contains(agedView, want) {
			t.Errorf("aged error view missing %q:\n%s", want, agedView)
		}
	}

	// A later success clears the error banner and updates lastValidAt.
	now = t4Now().Add(6 * time.Second)
	snap.HeartbeatAt = now
	loadErr = nil
	m, _ = t4Update(t, m, snapshotLoadedMsg{snap: snap})
	if m.loadErr != nil {
		t.Fatalf("loadErr = %v after success, want nil", m.loadErr)
	}
	if got := m.serviceState(); got != "running" {
		t.Errorf("serviceState after recovery = %q, want running", got)
	}
	if !m.lastValidAt.Equal(now) {
		t.Errorf("lastValidAt = %v, want %v", m.lastValidAt, now)
	}
	recoveredView := m.View().Content
	for _, unwanted := range []string{"snapshot error:", "last valid"} {
		if strings.Contains(recoveredView, unwanted) {
			t.Errorf("recovered view still contains %q:\n%s", unwanted, recoveredView)
		}
	}
}

func TestModelLoadErrorWithoutSnapshot(t *testing.T) {
	m := t4Model(func() (snapshot.Snapshot, error) {
		return snapshot.Snapshot{}, errors.New("parse runtime snapshot")
	}, func() time.Time { return t4Now() })
	if got := m.serviceState(); got != "snapshot error" {
		t.Errorf("serviceState() before load = %q, want snapshot error", got)
	}
	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = t4Update(t, m, snapshotLoadedMsg{err: errors.New("parse runtime snapshot")})
	if m.haveSnapshot {
		t.Fatal("haveSnapshot = true after failed initial load")
	}
	view := m.View().Content
	for _, want := range []string{"snapshot error", "snapshot path: /state/runtime_state.json", "parse runtime snapshot"} {
		if !strings.Contains(view, want) {
			t.Errorf("failed initial load view missing %q:\n%s", want, view)
		}
	}
}

func TestModelTabsAndNumberKeys(t *testing.T) {
	m := t4Model(func() (snapshot.Snapshot, error) {
		return t4Snapshot(t4Now()), nil
	}, func() time.Time { return t4Now() })
	m = t4Load(t, m, t4Snapshot(t4Now()))

	if m.activeTab != TabTriggers {
		t.Fatalf("initial activeTab = %v, want TabTriggers", m.activeTab)
	}
	if !strings.Contains(m.View().Content, "> [1 Triggers (1)]") {
		t.Errorf("initial active tab not marked in:\n%s", m.View().Content)
	}

	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	if m.activeTab != TabRoutes {
		t.Errorf("tab -> %v, want TabRoutes", m.activeTab)
	}
	if !strings.Contains(m.View().Content, "> [2 Routes (2)]") {
		t.Errorf("Routes active tab not marked in:\n%s", m.View().Content)
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	if m.activeTab != TabEvents {
		t.Errorf("tab -> %v, want TabEvents", m.activeTab)
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	if m.activeTab != TabTriggers {
		t.Errorf("tab wrap -> %v, want TabTriggers", m.activeTab)
	}

	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.activeTab != TabEvents {
		t.Errorf("shift+tab wrap -> %v, want TabEvents", m.activeTab)
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.activeTab != TabRoutes {
		t.Errorf("shift+tab -> %v, want TabRoutes", m.activeTab)
	}

	m, _ = t4Update(t, m, t4Key('3', "3"))
	if m.activeTab != TabEvents {
		t.Errorf("3 -> %v, want TabEvents", m.activeTab)
	}
	m, _ = t4Update(t, m, t4Key('1', "1"))
	if m.activeTab != TabTriggers {
		t.Errorf("1 -> %v, want TabTriggers", m.activeTab)
	}
	m, _ = t4Update(t, m, t4Key('2', "2"))
	if m.activeTab != TabRoutes {
		t.Errorf("2 -> %v, want TabRoutes", m.activeTab)
	}
	if !strings.Contains(m.View().Content, "Routes") {
		t.Errorf("active tab label Routes not visible:\n%s", m.View().Content)
	}
}

func TestModelSelectionAndScrollBounds(t *testing.T) {
	snap := t4SnapshotWithTriggers(t4Now(), 8)
	m := t4Model(func() (snapshot.Snapshot, error) { return snap, nil }, func() time.Time { return t4Now() })
	m = t4Load(t, m, snap)
	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})

	if m.selected[TabTriggers] != 0 || m.listTop[TabTriggers] != 0 || m.detailTop[TabTriggers] != 0 {
		t.Fatalf("initial selection offsets = selected:%d listTop:%d detailTop:%d, want zeros",
			m.selected[TabTriggers], m.listTop[TabTriggers], m.detailTop[TabTriggers])
	}

	// Up/k clamp at 0.
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
	if m.selected[TabTriggers] != 0 {
		t.Errorf("up at 0 -> selected %d, want 0", m.selected[TabTriggers])
	}
	m, _ = t4Update(t, m, t4Key('k', "k"))
	if m.selected[TabTriggers] != 0 {
		t.Errorf("k at 0 -> selected %d, want 0", m.selected[TabTriggers])
	}

	// Down/j move and clamp at last item.
	m, _ = t4Update(t, m, t4Key('g', "g")) // home/g
	m, _ = t4Update(t, m, t4Key('G', "G")) // end/G -> last
	if m.selected[TabTriggers] != 7 {
		t.Fatalf("G -> selected %d, want 7", m.selected[TabTriggers])
	}
	if m.listTop[TabTriggers] != 2 {
		t.Errorf("G listTop = %d, want 2 (selected visible with 6 rows)", m.listTop[TabTriggers])
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.selected[TabTriggers] != 7 {
		t.Errorf("down at end -> selected %d, want 7", m.selected[TabTriggers])
	}
	m, _ = t4Update(t, m, t4Key('j', "j"))
	if m.selected[TabTriggers] != 7 {
		t.Errorf("j at end -> selected %d, want 7", m.selected[TabTriggers])
	}
	m, _ = t4Update(t, m, t4Key('k', "k"))
	if m.selected[TabTriggers] != 6 {
		t.Errorf("k -> selected %d, want 6", m.selected[TabTriggers])
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.selected[TabTriggers] != 7 {
		t.Errorf("down -> selected %d, want 7", m.selected[TabTriggers])
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyHome})
	if m.selected[TabTriggers] != 0 || m.listTop[TabTriggers] != 0 {
		t.Errorf("home -> selected %d listTop %d, want 0/0", m.selected[TabTriggers], m.listTop[TabTriggers])
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyEnd})
	if m.selected[TabTriggers] != 7 {
		t.Errorf("end -> selected %d, want 7", m.selected[TabTriggers])
	}
	m, _ = t4Update(t, m, t4Key('g', "g"))
	if m.selected[TabTriggers] != 0 {
		t.Errorf("g -> selected %d, want 0", m.selected[TabTriggers])
	}

	// Resize to a short stacked layout so detail scrolling is active.
	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 80, Height: 12})
	l := m.layout()
	if l.wide || l.tooSmall {
		t.Fatalf("80x12 layout wide=%v tooSmall=%v, want stacked valid", l.wide, l.tooSmall)
	}
	if l.listRows != 1 || l.detailRows != 2 {
		t.Fatalf("80x12 layout rows = list:%d detail:%d, want 1/2", l.listRows, l.detailRows)
	}
	detailLines := triggerDetailLines(m.snap.Triggers[m.selected[TabTriggers]], t4Now(), t4Loc(), m.serviceState())
	maxDetailTop := max(0, len(detailLines)-l.detailRows)
	if maxDetailTop == 0 {
		t.Fatal("test fixture detail lines too short to scroll")
	}
	if m.listTop[TabTriggers] != 0 {
		t.Errorf("resize listTop = %d, want 0 after home selection", m.listTop[TabTriggers])
	}

	// pgdown moves by detailRows and clamps at max.
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.detailTop[TabTriggers] != 2 {
		t.Errorf("first pgdown detailTop = %d, want 2", m.detailTop[TabTriggers])
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.detailTop[TabTriggers] != 4 {
		t.Errorf("second pgdown detailTop = %d, want 4", m.detailTop[TabTriggers])
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.detailTop[TabTriggers] != maxDetailTop {
		t.Errorf("clamped pgdown detailTop = %d, want %d", m.detailTop[TabTriggers], maxDetailTop)
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if m.detailTop[TabTriggers] != max(0, maxDetailTop-2) {
		t.Errorf("pgup detailTop = %d, want %d", m.detailTop[TabTriggers], max(0, maxDetailTop-2))
	}
	for i := 0; i < 5; i++ {
		m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	}
	if m.detailTop[TabTriggers] != 0 {
		t.Errorf("pgup clamp detailTop = %d, want 0", m.detailTop[TabTriggers])
	}

	// Selection change resets detailTop.
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.detailTop[TabTriggers] == 0 {
		t.Fatal("detailTop did not move before selection change")
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.selected[TabTriggers] != 1 {
		t.Errorf("down after home -> selected %d, want 1", m.selected[TabTriggers])
	}
	if m.detailTop[TabTriggers] != 0 {
		t.Errorf("selection change detailTop = %d, want reset to 0", m.detailTop[TabTriggers])
	}

	// Resize to tall stacked layout clamps listTop and detailTop.
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyEnd})
	if m.selected[TabTriggers] != 7 || m.listTop[TabTriggers] != 7 {
		t.Fatalf("end in short layout selected/listTop = %d/%d, want 7/7", m.selected[TabTriggers], m.listTop[TabTriggers])
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.detailTop[TabTriggers] == 0 {
		t.Fatal("detailTop did not move before resize")
	}
	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.listTop[TabTriggers] != 2 {
		t.Errorf("tall stacked resize listTop = %d, want 2", m.listTop[TabTriggers])
	}
	if m.detailTop[TabTriggers] != 0 {
		t.Errorf("tall stacked resize detailTop = %d, want clamped 0", m.detailTop[TabTriggers])
	}

	// Resize to wide layout clamps listTop to 0 when all rows fit.
	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	if !m.layout().wide {
		t.Fatal("120x30 layout is not wide")
	}
	if m.listTop[TabTriggers] != 0 || m.detailTop[TabTriggers] != 0 {
		t.Errorf("wide resize offsets = listTop:%d detailTop:%d, want 0/0", m.listTop[TabTriggers], m.detailTop[TabTriggers])
	}

	// Reload with fewer items clamps selection and offsets.
	smaller := t4Snapshot(t4Now())
	m, _ = t4Update(t, m, snapshotLoadedMsg{snap: smaller})
	if m.selected[TabTriggers] != 0 || m.listTop[TabTriggers] != 0 || m.detailTop[TabTriggers] != 0 {
		t.Errorf("reload clamp offsets = selected:%d listTop:%d detailTop:%d, want zeros",
			m.selected[TabTriggers], m.listTop[TabTriggers], m.detailTop[TabTriggers])
	}
}

func TestModelRefreshHelpQuitAndResize(t *testing.T) {
	loads := 0
	m := t4Model(func() (snapshot.Snapshot, error) {
		loads++
		return t4Snapshot(t4Now()), nil
	}, func() time.Time { return t4Now() })
	m = t4Load(t, m, t4Snapshot(t4Now()))

	// r invokes loader and yields snapshotLoadedMsg.
	m, cmd := t4Update(t, m, t4Key('r', "r"))
	loaded := t4RunLoadCmd(t, cmd)
	if loads != 1 || loaded.err != nil {
		t.Fatalf("r loads = %d err = %v, want 1/nil", loads, loaded.err)
	}
	m, _ = t4Update(t, m, loaded)

	// refreshTickMsg returns load command plus next tick.
	m, cmd = t4Update(t, m, refreshTickMsg{})
	if cmd == nil {
		t.Fatal("refreshTickMsg returned nil command")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("refreshTickMsg command = %T len %d, want BatchMsg len 2", cmd(), len(batch))
	}
	if _, ok := batch[0]().(snapshotLoadedMsg); !ok {
		t.Errorf("refreshTickMsg first batch cmd did not yield snapshotLoadedMsg")
	}
	if loads != 2 {
		t.Errorf("refreshTickMsg load count = %d, want 2", loads)
	}

	// ? toggles help and esc closes when open.
	if strings.Contains(m.View().Content, "Keyboard shortcuts") {
		t.Fatal("help overlay visible before ?")
	}
	m, _ = t4Update(t, m, t4Key('?', "?"))
	if !m.helpOpen {
		t.Fatal("? did not open help")
	}
	helpView := m.View().Content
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

	// Navigation keys are ignored while help is open.
	activeTab := m.activeTab
	selected := m.selected[activeTab]
	listTop := m.listTop[activeTab]
	detailTop := m.detailTop[activeTab]
	for _, msg := range []tea.Msg{
		tea.KeyPressMsg{Code: tea.KeyTab},
		t4Key('2', "2"),
		tea.KeyPressMsg{Code: tea.KeyDown},
		t4Key('g', "g"),
		tea.KeyPressMsg{Code: tea.KeyPgDown},
	} {
		m, _ = t4Update(t, m, msg)
	}
	if m.activeTab != activeTab || m.selected[activeTab] != selected || m.listTop[activeTab] != listTop || m.detailTop[activeTab] != detailTop {
		t.Errorf("help open navigation changed state: tab=%v selected=%d listTop=%d detailTop=%d",
			m.activeTab, m.selected[activeTab], m.listTop[activeTab], m.detailTop[activeTab])
	}

	m, _ = t4Update(t, m, t4Key('?', "?"))
	if m.helpOpen || strings.Contains(m.View().Content, "Keyboard shortcuts") {
		t.Error("? did not close help")
	}
	m, _ = t4Update(t, m, t4Key('?', "?"))
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.helpOpen {
		t.Error("esc did not close help")
	}
	m, cmd = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.helpOpen || cmd != nil {
		t.Error("esc with help closed should be a no-op")
	}

	// q and ctrl+c quit even while help is open.
	m, _ = t4Update(t, m, t4Key('?', "?"))
	m, cmd = t4Update(t, m, t4Key('q', "q"))
	if cmd == nil {
		t.Fatal("q returned nil quit command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("q command yielded %T, want tea.QuitMsg", cmd())
	}
	m, _ = t4Update(t, m, tea.KeyPressMsg{Code: tea.KeyEsc}) // close help opened above
	if m.helpOpen {
		t.Fatal("esc did not close help after quit-key checks")
	}
	m, cmd = t4Update(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+c returned nil quit command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("ctrl+c command yielded %T, want tea.QuitMsg", cmd())
	}

	// Window size layouts.
	resizeCases := []struct {
		width, height int
		wantWide      bool
		wantTooSmall  bool
	}{
		{width: 120, height: 30, wantWide: true, wantTooSmall: false},
		{width: 99, height: 24, wantWide: false, wantTooSmall: false},
		{width: 100, height: 24, wantWide: true, wantTooSmall: false},
		{width: 50, height: 10, wantWide: false, wantTooSmall: false},
		{width: 49, height: 10, wantWide: false, wantTooSmall: true},
		{width: 40, height: 8, wantWide: false, wantTooSmall: true},
	}
	for _, tc := range resizeCases {
		m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
		l := m.layout()
		if l.wide != tc.wantWide || l.tooSmall != tc.wantTooSmall {
			t.Errorf("layout(%dx%d) wide=%v tooSmall=%v, want wide=%v tooSmall=%v",
				tc.width, tc.height, l.wide, l.tooSmall, tc.wantWide, tc.wantTooSmall)
		}
		if !tc.wantTooSmall {
			if l.listWidth <= 0 || l.detailWidth <= 0 {
				t.Errorf("layout(%dx%d) widths = list:%d detail:%d, want positive", tc.width, tc.height, l.listWidth, l.detailWidth)
			}
			if tc.wantWide && l.listWidth+l.detailWidth != tc.width {
				t.Errorf("layout(%dx%d) widths sum = %d, want %d", tc.width, tc.height, l.listWidth+l.detailWidth, tc.width)
			}
			if !tc.wantWide && (l.listWidth != tc.width || l.detailWidth != tc.width) {
				t.Errorf("layout(%dx%d) stacked widths = %d/%d, want %d", tc.width, tc.height, l.listWidth, l.detailWidth, tc.width)
			}
		}
	}

	// At the declared minimum 50x10 the stacked layout drops its separator so
	// both the list and the detail pane keep one content row.
	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 50, Height: 10})
	minLayout := m.layout()
	if minLayout.stackedSeparator {
		t.Errorf("50x10 stackedSeparator = true, want false")
	}
	if minLayout.listRows < 1 || minLayout.detailRows < 1 {
		t.Fatalf("50x10 layout rows = list:%d detail:%d, want >=1 each", minLayout.listRows, minLayout.detailRows)
	}
	minView := m.View().Content
	for _, want := range []string{"Grafana webhook", "Grafana webhook (grafana)"} {
		if !strings.Contains(minView, want) {
			t.Errorf("50x10 view missing %q:\n%s", want, minView)
		}
	}

	// With an error banner, 50x10 leaves only one content row: the list keeps
	// it and the detail pane renders empty borders rather than failing silently.
	m, _ = t4Update(t, m, snapshotLoadedMsg{err: errors.New("parse snapshot: truncated")})
	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 50, Height: 10})
	bannerLayout := m.layout()
	if bannerLayout.listRows != 1 || bannerLayout.detailRows != 0 {
		t.Fatalf("50x10 banner layout rows = list:%d detail:%d, want 1/0", bannerLayout.listRows, bannerLayout.detailRows)
	}
	bannerView := m.View().Content
	for _, want := range []string{"snapshot error: parse snapshot: truncated", "last fired never"} {
		if !strings.Contains(bannerView, want) {
			t.Errorf("50x10 banner view missing %q:\n%s", want, bannerView)
		}
	}
	if strings.Contains(bannerView, "(grafana)") {
		t.Errorf("50x10 banner view rendered detail content with zero detail rows:\n%s", bannerView)
	}
	m, _ = t4Update(t, m, snapshotLoadedMsg{snap: t4Snapshot(t4Now())})

	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	if l := m.layout(); l.listWidth != 40 || l.detailWidth != 80 || l.listRows <= 0 || l.detailRows <= 0 {
		t.Errorf("120x30 layout = %+v, want listWidth 40 detailWidth 80 positive rows", l)
	}
}

func TestModelNoRealIOAndRejectsNilLoader(t *testing.T) {
	m := NewModel(Options{SnapshotPath: "/nonexistent/runtime_state.json"})
	if m.now == nil {
		t.Error("NewModel default Now is nil")
	}
	if m.location != time.Local {
		t.Errorf("NewModel default Location = %v, want time.Local", m.location)
	}
	if m.profile != colorprofile.TrueColor {
		t.Errorf("NewModel default Profile = %v, want TrueColor", m.profile)
	}
	if m.width != 80 || m.height != 24 {
		t.Errorf("NewModel default size = %dx%d, want 80x24", m.width, m.height)
	}
	if m.Init() == nil {
		t.Error("Init() = nil for nil loader model")
	}

	if _, err := m.loader(); err == nil {
		t.Fatal("nil loader did not produce an error")
	}
	m, cmd := t4Update(t, m, t4Key('r', "r"))
	if cmd == nil {
		t.Fatal("refresh with nil loader returned nil command")
	}
	msg, ok := cmd().(snapshotLoadedMsg)
	if !ok {
		t.Fatalf("nil loader refresh yielded %T, want snapshotLoadedMsg", cmd())
	}
	if msg.err == nil {
		t.Fatal("nil loader refresh error = nil, want loader error")
	}
	m, _ = t4Update(t, m, msg)
	view := m.View()
	if !view.AltScreen {
		t.Error("View().AltScreen = false, want true")
	}
	if view.Content == "" {
		t.Error("View().Content is empty")
	}

	// Injected loader/clock/profile only, with no real filesystem or TTY.
	clock := t4Now()
	injected := NewModel(Options{
		Loader:   func() (snapshot.Snapshot, error) { return t4Snapshot(clock), nil },
		Now:      func() time.Time { return clock },
		Location: t4Loc(),
		Profile:  colorprofile.ASCII,
	})
	injected = t4Load(t, injected, t4Snapshot(clock))
	if !strings.Contains(injected.View().Content, "Grafana webhook") {
		t.Errorf("injected model view missing snapshot content:\n%s", injected.View().Content)
	}
	if strings.Contains(injected.View().Content, "\x1b") {
		t.Error("ASCII profile view contains ANSI escape")
	}
}
