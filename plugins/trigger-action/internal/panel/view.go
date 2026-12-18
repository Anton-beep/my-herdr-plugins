package panel

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

const (
	panelTitle = "Trigger Action"
	footerText = "tab switch tab · j/k move · pgup/pgdn scroll · r refresh · ? help · q quit"
)

// View renders the panel shell into the alternate screen.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	l := m.layout()
	if l.tooSmall {
		return fmt.Sprintf("pane too small: need at least %dx%d (have %dx%d)", minPaneWidth, minPaneHeight, m.width, m.height)
	}
	lines := make([]string, 0, m.height)
	lines = append(lines, m.headerLine(m.now()))
	lines = append(lines, m.tabLine())
	lines = append(lines, strings.Repeat("─", m.width))
	if m.loadErr != nil && m.haveSnapshot {
		lines = append(lines, m.bannerLines()...)
	}
	lines = append(lines, m.bodyLines(l)...)
	lines = append(lines, footerText)
	return strings.Join(lines, "\n")
}

func (m Model) headerLine(now time.Time) string {
	heartbeat := "unknown"
	if m.haveSnapshot && !m.snap.HeartbeatAt.IsZero() {
		heartbeat = formatRelative(m.snap.HeartbeatAt, now)
	}
	return fmt.Sprintf("%s  [%s]  heartbeat %s  %s", panelTitle, m.badge(), heartbeat, formatClock(now, m.location))
}

func (m Model) badge() string {
	switch m.serviceState() {
	case "running":
		return "● running"
	case "offline/stale":
		return "○ offline/stale"
	default:
		return "! snapshot error"
	}
}

func (m Model) bannerLines() []string {
	if m.loadErr == nil || !m.haveSnapshot {
		return nil
	}
	msg := sanitizeDisplayText(m.loadErr.Error(), snapshot.MaxErrorBytes)
	return []string{fmt.Sprintf("snapshot error: %s · last valid %s", msg, formatRelative(m.lastValidAt, m.now()))}
}

func (m Model) tabLine() string {
	parts := make([]string, 0, tabCount)
	for tab := TabTriggers; tab <= TabEvents; tab++ {
		label := fmt.Sprintf("%d %s (%d)", int(tab)+1, tab.String(), m.listLenFor(tab))
		if tab == m.activeTab {
			parts = append(parts, "> ["+label+"]")
		} else {
			parts = append(parts, "  ["+label+"]")
		}
	}
	return strings.Join(parts, "  ") + "   r refresh · ? help"
}

func (m Model) bodyLines(l layout) []string {
	if m.helpOpen {
		return m.helpLines()
	}
	if !m.haveSnapshot {
		return m.snapshotErrorFrame()
	}
	listBox := renderBox(m.listLines(l), l.listWidth, l.listRows)
	detailBox := renderBox(m.detailPaneLines(l), l.detailWidth, l.detailRows)
	if l.wide {
		return joinHorizontal(listBox, detailBox)
	}
	lines := make([]string, 0, len(listBox)+len(detailBox)+1)
	lines = append(lines, listBox...)
	if l.stackedSeparator {
		lines = append(lines, strings.Repeat("-", m.width))
	}
	lines = append(lines, detailBox...)
	return lines
}

func (m Model) helpLines() []string {
	return []string{
		"Keyboard shortcuts",
		"  q/ctrl+c            quit",
		"  tab/shift+tab       switch tab",
		"  1/2/3               Triggers / Routes / Events",
		"  up/down or j/k      move selection",
		"  home/end or g/G     jump to bounds",
		"  pgup/pgdown (pgdn)  scroll details",
		"  r                   refresh snapshot",
		"  ?                   toggle help",
		"  esc                 close help",
	}
}

func (m Model) snapshotErrorFrame() []string {
	pathLine := "snapshot path: " + m.snapshotPath
	if m.loadErr == nil || errors.Is(m.loadErr, snapshot.ErrNoSnapshot) {
		return []string{
			"no runtime snapshot yet",
			pathLine,
			"start or restart the trigger-action service to create it",
		}
	}
	return []string{
		"snapshot error",
		pathLine,
		"error: " + sanitizeDisplayText(m.loadErr.Error(), snapshot.MaxErrorBytes),
		"start or restart the trigger-action service to recreate it",
	}
}

func (m Model) listLines(l layout) []string {
	n := m.listLen()
	if n == 0 {
		return []string{emptyListMessage(m.activeTab)}
	}
	rows := l.listRows
	if rows < 0 {
		rows = 0
	}
	top := m.listTop[m.activeTab]
	if top < 0 {
		top = 0
	}
	lines := make([]string, 0, rows)
	for i := 0; i < rows; i++ {
		index := top + i
		if index >= n {
			break
		}
		row := m.listRow(m.activeTab, index)
		if index == m.selected[m.activeTab] {
			row = "> " + row
		} else {
			row = "  " + row
		}
		lines = append(lines, row)
	}
	return lines
}

func (m Model) listRow(tab Tab, index int) string {
	now := m.now()
	switch tab {
	case TabTriggers:
		if index < 0 || index >= len(m.snap.Triggers) {
			return ""
		}
		trg := m.snap.Triggers[index]
		lastFired := "never"
		if trg.LastTriggeredAt != nil && !trg.LastTriggeredAt.IsZero() {
			lastFired = formatRelative(*trg.LastTriggeredAt, now)
		}
		return fmt.Sprintf("%s · %s · last fired %s", trg.Name, trg.Kind, lastFired)
	case TabRoutes:
		if index < 0 || index >= len(m.snap.Routes) {
			return ""
		}
		rt := m.snap.Routes[index]
		return fmt.Sprintf("route %d: %s -> %s", index, matchSummary(rt.Match), rt.Action)
	case TabEvents:
		ev, ok := m.eventAtDisplayIndex(index)
		if !ok {
			return ""
		}
		target := string(ev.Outcome)
		if ev.Route != nil {
			target = fmt.Sprintf("route %d", *ev.Route)
			if ev.Action != "" {
				target += " " + ev.Action
			}
		} else if ev.Action != "" {
			target = ev.Action
		}
		return fmt.Sprintf("%s  %s  %s  %s", formatClock(ev.At, m.location), target, outcomeLabel(ev.Outcome), eventIDSummary(ev.EventID))
	default:
		return ""
	}
}

func (m Model) detailPaneLines(l layout) []string {
	if m.listLen() == 0 {
		return []string{emptyListMessage(m.activeTab)}
	}
	all := m.detailLines()
	top := m.detailTop[m.activeTab]
	if top < 0 {
		top = 0
	}
	if top > len(all) {
		top = len(all)
	}
	end := top + l.detailRows
	if end > len(all) {
		end = len(all)
	}
	if end < top {
		end = top
	}
	return append([]string(nil), all[top:end]...)
}

func emptyListMessage(tab Tab) string {
	switch tab {
	case TabRoutes:
		return "no routes"
	case TabEvents:
		return "no events yet"
	default:
		return "no triggers"
	}
}

func renderBox(lines []string, width, rows int) []string {
	if width < 0 {
		width = 0
	}
	if rows < 0 {
		rows = 0
	}
	innerWidth := width - 2
	if innerWidth < 0 {
		innerWidth = 0
	}
	border := "+" + strings.Repeat("-", innerWidth) + "+"
	out := make([]string, 0, rows+2)
	out = append(out, border)
	for i := 0; i < rows; i++ {
		content := ""
		if i < len(lines) {
			content = lines[i]
		}
		out = append(out, "|"+fitWidth(content, innerWidth)+"|")
	}
	out = append(out, border)
	return out
}

func fitWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) > width {
		var b strings.Builder
		used := 0
		for _, r := range s {
			w := lipgloss.Width(string(r))
			if used+w > width {
				break
			}
			b.WriteRune(r)
			used += w
		}
		s = b.String()
	}
	if pad := width - lipgloss.Width(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

func joinHorizontal(left, right []string) []string {
	height := len(left)
	if len(right) > height {
		height = len(right)
	}
	out := make([]string, 0, height)
	for i := 0; i < height; i++ {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out = append(out, l+r)
	}
	return out
}
