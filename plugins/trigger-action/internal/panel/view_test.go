package panel

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

func t4ViewSnapshot(now time.Time) snapshot.Snapshot {
	snap := t4Snapshot(now)
	snap.HeartbeatAt = now.Add(-2 * time.Second)
	return snap
}

func TestViewShellHeaderTabsFooterHelpAndTooSmall(t *testing.T) {
	now := t4Now()
	snap := t4ViewSnapshot(now)
	m := t4Model(func() (snapshot.Snapshot, error) { return snap, nil }, func() time.Time { return now })
	m = t4Load(t, m, snap)

	view := m.View()
	if !view.AltScreen {
		t.Error("View().AltScreen = false, want true")
	}
	content := view.Content
	if strings.Contains(content, "\x1b") {
		t.Errorf("ASCII profile view contains ANSI escape:\n%q", content)
	}

	for _, want := range []string{
		"Trigger Action",
		"● running",
		"heartbeat 2s ago",
		"07:35:01",
		"> [1 Triggers (1)]",
		"[2 Routes (2)]",
		"[3 Events (2)]",
		"r refresh",
		"? help",
		"tab",
		"j/k move",
		"pgup/pgdn scroll",
		"q quit",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("running shell missing %q:\n%s", want, content)
		}
	}

	if again := m.View().Content; again != content {
		t.Errorf("View() is not deterministic:\nfirst:\n%s\nsecond:\n%s", content, again)
	}

	// Help overlay lists all bindings.
	m, _ = t4Update(t, m, t4Key('?', "?"))
	help := m.View().Content
	for _, want := range []string{"Keyboard shortcuts", "q/ctrl+c", "tab/shift+tab", "1/2/3", "up/down or j/k", "home/end or g/G", "pgup/pgdown", "pgdn", "esc"} {
		if !strings.Contains(help, want) {
			t.Errorf("help override missing %q:\n%s", want, help)
		}
	}
	m, _ = t4Update(t, m, t4Key('?', "?"))

	// Offline/stale badge with heartbeat age and local clock.
	later := snap.HeartbeatAt.Add(16 * time.Second)
	now = later
	offline := m.View().Content
	for _, want := range []string{
		"○ offline/stale",
		"heartbeat 16s ago",
		"07:35:15",
	} {
		if !strings.Contains(offline, want) {
			t.Errorf("offline shell missing %q:\n%s", want, offline)
		}
	}
	if strings.Contains(offline, "● running") {
		t.Errorf("offline shell still shows running badge:\n%s", offline)
	}

	// Error after valid snapshot keeps last valid data and shows a sanitized bounded banner.
	now = t4Now().Add(5 * time.Second)
	longErr := errors.New("bad\n" + strings.Repeat("x", 600))
	m, _ = t4Update(t, m, snapshotLoadedMsg{err: longErr})
	errorContent := m.View().Content
	if !m.haveSnapshot || !strings.Contains(errorContent, "Grafana webhook") {
		t.Errorf("error after valid snapshot lost last valid content:\n%s", errorContent)
	}
	for _, want := range []string{
		"snapshot error:",
		"bad ",
		"last valid 5s ago",
	} {
		if !strings.Contains(errorContent, want) {
			t.Errorf("error banner missing %q:\n%s", want, errorContent)
		}
	}
	if strings.Contains(errorContent, "bad\n") {
		t.Errorf("error banner contains raw newline:\n%q", errorContent)
	}
	if strings.Contains(errorContent, strings.Repeat("x", 520)) {
		t.Error("error banner did not cap oversize error text at 512 bytes")
	}
	if !strings.Contains(errorContent, "snapshot error") {
		t.Errorf("error badge missing from header:\n%s", errorContent)
	}

	// Error without a valid snapshot shows the error frame.
	noSnapModel := t4Model(func() (snapshot.Snapshot, error) {
		return snapshot.Snapshot{}, errors.New("parse runtime snapshot: invalid character")
	}, func() time.Time { return now })
	noSnapModel, _ = t4Update(t, noSnapModel, tea.WindowSizeMsg{Width: 120, Height: 30})
	noSnapModel, _ = t4Update(t, noSnapModel, snapshotLoadedMsg{err: errors.New("parse runtime snapshot: invalid character")})
	frame := noSnapModel.View().Content
	for _, want := range []string{
		"snapshot error",
		"snapshot path: /state/runtime_state.json",
		"parse runtime snapshot: invalid character",
	} {
		if !strings.Contains(frame, want) {
			t.Errorf("error frame missing %q:\n%s", want, frame)
		}
	}

	// Missing snapshot frame.
	missingModel := t4Model(func() (snapshot.Snapshot, error) {
		return snapshot.Snapshot{}, fmt.Errorf("%w: /state/runtime_state.json", snapshot.ErrNoSnapshot)
	}, func() time.Time { return now })
	missingModel, _ = t4Update(t, missingModel, tea.WindowSizeMsg{Width: 120, Height: 30})
	missingModel, _ = t4Update(t, missingModel, snapshotLoadedMsg{
		err: fmt.Errorf("%w: /state/runtime_state.json", snapshot.ErrNoSnapshot),
	})
	missingFrame := missingModel.View().Content
	for _, want := range []string{
		"no runtime snapshot yet",
		"snapshot path: /state/runtime_state.json",
		"start or restart",
	} {
		if !strings.Contains(missingFrame, want) {
			t.Errorf("missing frame missing %q:\n%s", want, missingFrame)
		}
	}

	// Too-small hint includes minimum and current size.
	for _, tc := range []struct {
		width, height int
		want          string
	}{
		{width: 49, height: 10, want: "pane too small: need at least 50x10 (have 49x10)"},
		{width: 40, height: 8, want: "pane too small: need at least 50x10 (have 40x8)"},
	} {
		m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
		tooSmall := m.View()
		if !tooSmall.AltScreen {
			t.Errorf("too-small view AltScreen = false, want true")
		}
		if !strings.Contains(tooSmall.Content, tc.want) {
			t.Errorf("too-small view = %q, want %q", tooSmall.Content, tc.want)
		}
	}
	m, _ = t4Update(t, m, tea.WindowSizeMsg{Width: 50, Height: 10})
	if strings.Contains(m.View().Content, "pane too small") {
		t.Errorf("50x10 view mistakenly shows too-small:\n%s", m.View().Content)
	}
}

func TestViewDeterministicUnderASCIIProfile(t *testing.T) {
	now := t4Now()
	snap := t4ViewSnapshot(now)
	build := func() Model {
		m := NewModel(Options{
			Loader:         func() (snapshot.Snapshot, error) { return snap, nil },
			SnapshotPath:   "/state/runtime_state.json",
			Now:            func() time.Time { return now },
			Location:       t4Loc(),
			Profile:        colorprofile.ASCII,
			DarkBackground: true,
		})
		return t4Load(t, m, snap)
	}
	first := build().View().Content
	second := build().View().Content
	if first != second {
		t.Errorf("View() differs across identical models:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
	if strings.Contains(first, "\x1b[") {
		t.Errorf("ASCII view contains ANSI SGR:\n%q", first)
	}
}
