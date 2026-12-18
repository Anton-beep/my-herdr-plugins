package panel

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

const panelTitle = "Trigger Action"
const footerText = "tab switch tab · j/k move · pgup/pgdn scroll · r refresh · ? help · q quit"

type segment struct {
	text  string
	style lipgloss.Style
}

// View renders the panel and applies the injected color profile to the final
// content before returning it for the alternate screen.
func (m Model) View() tea.View {
	var buf bytes.Buffer
	writer := colorprofile.Writer{Forward: &buf, Profile: m.profile}
	_, _ = writer.WriteString(m.render())
	v := tea.NewView(buf.String())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	l := m.layout()
	if l.tooSmall {
		return fmt.Sprintf("pane too small: need at least %dx%d (have %dx%d)", minPaneWidth, minPaneHeight, m.width, m.height)
	}
	th := newTheme(m.profile, m.darkBackground)
	now := m.now()
	lines := make([]string, 0, m.height)
	lines = append(lines, m.headerLine(th, now))
	lines = append(lines, m.tabLine(th))
	lines = append(lines, m.separatorLine(th))
	if len(m.bannerLines()) > 0 {
		lines = append(lines, m.styledBannerLines(th)...)
	}
	lines = append(lines, m.bodyLines(th, l, now)...)
	lines = append(lines, m.footerLine(th))
	if len(lines) > m.height {
		lines = lines[:m.height]
	}
	return strings.Join(lines, "\n")
}

func (m Model) headerLine(th theme, now time.Time) string {
	heartbeat := "unknown"
	if m.haveSnapshot && !m.snap.HeartbeatAt.IsZero() {
		heartbeat = formatRelative(m.snap.HeartbeatAt, now)
	}
	state := m.serviceState()
	segs := []segment{
		{text: panelTitle, style: th.title},
		{text: "  [", style: th.dim},
		{text: m.badge(), style: th.serviceStateStyle(state)},
		{text: "]  heartbeat " + heartbeat, style: th.dim},
		{text: "  " + formatClock(now, m.location), style: th.dim},
	}
	return renderSegments(segs, m.width)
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
	if m.loadErr == nil || !m.haveSnapshot || m.width <= 0 || m.height < minPaneHeight {
		return nil
	}
	msg := sanitizeDisplayText(m.loadErr.Error(), snapshot.MaxErrorBytes)
	text := fmt.Sprintf("snapshot error: %s · last valid %s", msg, formatRelative(m.lastValidAt, m.now()))
	wrapped := wrapPlainLines(text, m.width)
	maxLines := m.maxBannerLines()
	if maxLines <= 0 {
		return nil
	}
	if len(wrapped) > maxLines {
		wrapped = wrapped[:maxLines]
	}
	return wrapped
}

func (m Model) maxBannerLines() int {
	if m.height < minPaneHeight {
		return 0
	}
	maxLines := m.height - baseChromeRows - minBodyRowsWithBanner
	if maxLines < 0 {
		return 0
	}
	return maxLines
}

func (m Model) styledBannerLines(th theme) []string {
	raw := m.bannerLines()
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		lines = append(lines, renderSegments([]segment{{text: line, style: th.errorStyle}}, m.width))
	}
	return lines
}

func (m Model) tabLine(th theme) string {
	segs := make([]segment, 0, tabCount*2+1)
	for tab := TabTriggers; tab <= TabEvents; tab++ {
		if tab != TabTriggers {
			segs = append(segs, segment{text: "  "})
		}
		label := fmt.Sprintf("%d %s (%d)", int(tab)+1, tab.String(), m.listLenFor(tab))
		if tab == m.activeTab {
			segs = append(segs, segment{text: "> [" + label + "]", style: th.activeTab})
		} else {
			segs = append(segs, segment{text: "  [" + label + "]", style: th.inactiveTab})
		}
	}
	segs = append(segs, segment{text: "   r refresh · ? help", style: th.dim})
	return renderSegments(segs, m.width)
}

func (m Model) separatorLine(th theme) string {
	return th.dim.Render(strings.Repeat("─", m.width))
}

func (m Model) footerLine(th theme) string {
	return renderSegments([]segment{{text: footerText, style: th.dim}}, m.width)
}

func (m Model) bodyLines(th theme, l layout, now time.Time) []string {
	if m.helpOpen {
		return m.helpPaneLines(th, l)
	}
	if !m.haveSnapshot {
		return m.snapshotErrorFrame(th, l)
	}
	listBox := renderPane(th, m.listPaneLines(th, l, now), l.listWidth, l.listRows)
	detailBox := renderPane(th, m.detailPaneLines(th, l, now), l.detailWidth, l.detailRows)
	if l.wide {
		return strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, listBox, detailBox), "\n")
	}
	parts := []string{listBox}
	if l.stackedSeparator {
		parts = append(parts, th.dim.Render(strings.Repeat("─", m.width)))
	}
	parts = append(parts, detailBox)
	return strings.Split(lipgloss.JoinVertical(lipgloss.Left, parts...), "\n")
}

func (m Model) helpPaneLines(th theme, l layout) []string {
	lines := fullHelpLines()
	if len(lines) > l.bodyRows {
		lines = compactHelpLines()
	}
	if len(lines) > l.bodyRows {
		lines = lines[:l.bodyRows]
	}
	out := make([]string, 0, l.bodyRows)
	for i, line := range lines {
		style := lipgloss.NewStyle()
		if i == 0 {
			style = th.helpTitle
		}
		out = append(out, renderSegments([]segment{{text: line, style: style}}, m.width))
	}
	for len(out) < l.bodyRows {
		out = append(out, strings.Repeat(" ", m.width))
	}
	return out
}

func fullHelpLines() []string {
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

func compactHelpLines() []string {
	return []string{
		"Keyboard shortcuts",
		"  q/ctrl+c quit · ? toggle help · esc close",
		"  tab/shift+tab · 1/2/3 switch tabs",
		"  up/down or j/k · home/end or g/G move",
		"  pgup/pgdown (pgdn) scroll · r refresh",
	}
}

func (m Model) snapshotErrorFrame(th theme, l layout) []string {
	raw := m.snapshotErrorFrameLines()
	wrapped := make([]string, 0, len(raw))
	for _, line := range raw {
		wrapped = append(wrapped, wrapPlainLines(line, m.width)...)
	}
	if len(wrapped) > l.bodyRows {
		wrapped = wrapped[:l.bodyRows]
	}
	out := make([]string, 0, l.bodyRows)
	for _, line := range wrapped {
		out = append(out, renderSegments(frameLineSegments(th, line), m.width))
	}
	for len(out) < l.bodyRows {
		out = append(out, strings.Repeat(" ", m.width))
	}
	return out
}

func (m Model) snapshotErrorFrameLines() []string {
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

func frameLineSegments(th theme, line string) []segment {
	switch {
	case strings.HasPrefix(line, "no runtime snapshot yet"):
		return []segment{{text: line, style: th.title}}
	case strings.HasPrefix(line, "snapshot error"):
		return []segment{{text: line, style: th.errorStyle}}
	case strings.HasPrefix(line, "error:"):
		return []segment{{text: line, style: th.errorStyle}}
	case strings.HasPrefix(line, "snapshot path:"):
		return []segment{{text: line, style: th.dim}}
	default:
		return []segment{{text: line, style: th.dim}}
	}
}

func (m Model) listPaneLines(th theme, l layout, now time.Time) []string {
	inner := paneInnerWidth(l.listWidth)
	if inner <= 0 {
		return nil
	}
	n := m.listLen()
	if n == 0 {
		return []string{renderSegments([]segment{{text: emptyListMessage(m.activeTab), style: th.dim}}, inner)}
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
		selected := index == m.selected[m.activeTab]
		segs := m.listRowSegments(th, m.activeTab, index, selected, inner, now)
		lines = append(lines, renderSegments(segs, inner))
	}
	return lines
}

func (m Model) listRowSegments(th theme, tab Tab, index int, selected bool, width int, now time.Time) []segment {
	marker := segment{text: "  "}
	nameStyle := th.rowName
	if selected {
		marker = segment{text: "> ", style: th.selected}
		nameStyle = th.selected
	}
	rowBudget := width - lipgloss.Width(marker.text)
	if rowBudget < 0 {
		rowBudget = 0
	}
	switch tab {
	case TabTriggers:
		if index < 0 || index >= len(m.snap.Triggers) {
			return []segment{marker}
		}
		trg := m.snap.Triggers[index]
		lastFired := "never"
		if trg.LastTriggeredAt != nil && !trg.LastTriggeredAt.IsZero() {
			lastFired = formatRelative(*trg.LastTriggeredAt, now)
		}
		full := []segment{
			{text: trg.Name, style: nameStyle},
			{text: " · ", style: th.dim},
			{text: trg.Kind, style: th.dim},
			{text: " · last fired ", style: th.dim},
			{text: lastFired, style: th.dim},
		}
		if segmentsWidth(full) <= rowBudget {
			return append([]segment{marker}, full...)
		}
		compact := []segment{
			{text: trg.Name, style: nameStyle},
			{text: " · ", style: th.dim},
			{text: trg.Kind, style: th.dim},
			{text: " · ", style: th.dim},
			{text: lastFired, style: th.dim},
		}
		return append([]segment{marker}, compact...)
	case TabRoutes:
		if index < 0 || index >= len(m.snap.Routes) {
			return []segment{marker}
		}
		rt := m.snap.Routes[index]
		return append([]segment{marker},
			segment{text: fmt.Sprintf("route %d", index), style: nameStyle},
			segment{text: ": ", style: th.dim},
			segment{text: matchSummary(rt.Match), style: th.rowName},
			segment{text: " -> ", style: th.dim},
			segment{text: rt.Action, style: th.dim},
		)
	case TabEvents:
		ev, ok := m.eventAtDisplayIndex(index)
		if !ok {
			return []segment{marker}
		}
		clock := segment{text: formatClock(ev.At, m.location), style: th.dim}
		outcome := segment{text: outcomeLabel(ev.Outcome), style: th.outcomeStyle(ev.Outcome)}
		eventID := segment{text: eventIDSummary(ev.EventID), style: th.dim}
		target := eventTargetSegments(th, ev, nameStyle)
		full := concatSegments([]segment{marker, clock}, []segment{{text: "  "}}, target, []segment{{text: "  "}, outcome}, []segment{{text: "  "}, eventID})
		if segmentsWidth(full) <= width {
			return full
		}
		compact := concatSegments([]segment{marker, clock}, []segment{{text: " "}}, target, []segment{{text: " "}, outcome}, []segment{{text: " "}, eventID})
		if segmentsWidth(compact) <= width {
			return compact
		}
		if ev.Route != nil {
			routeOnly := []segment{{text: fmt.Sprintf("route %d", *ev.Route), style: nameStyle}}
			return concatSegments([]segment{marker, clock}, []segment{{text: " "}}, routeOnly, []segment{{text: " "}, outcome}, []segment{{text: " "}, eventID})
		}
		return compact
	default:
		return []segment{marker}
	}
}

func eventTargetSegments(th theme, ev snapshot.RecentEvent, nameStyle lipgloss.Style) []segment {
	if ev.Route != nil {
		segs := []segment{{text: fmt.Sprintf("route %d", *ev.Route), style: nameStyle}}
		if ev.Action != "" {
			segs = append(segs, segment{text: " " + ev.Action, style: th.dim})
		}
		return segs
	}
	if ev.Action != "" {
		return []segment{{text: ev.Action, style: nameStyle}}
	}
	return []segment{{text: string(ev.Outcome), style: th.dim}}
}

func (m Model) detailPaneLines(th theme, l layout, now time.Time) []string {
	inner := paneInnerWidth(l.detailWidth)
	if inner <= 0 {
		return nil
	}
	if m.listLen() == 0 {
		return []string{renderSegments([]segment{{text: emptyListMessage(m.activeTab), style: th.dim}}, inner)}
	}
	if l.detailRows <= 0 {
		return nil
	}
	all := m.detailVisualLinesForTab(m.activeTab, m.selected[m.activeTab], l)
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
	lines := make([]string, 0, end-top)
	for i := top; i < end; i++ {
		segs := m.detailLineSegments(th, m.activeTab, m.selected[m.activeTab], all[i], i == 0)
		lines = append(lines, renderSegments(segs, inner))
	}
	return lines
}

func (m Model) detailLineSegments(th theme, tab Tab, index int, line string, isTitle bool) []segment {
	if isTitle && (tab == TabTriggers || tab == TabRoutes) {
		return []segment{{text: line, style: th.title}}
	}
	if !strings.HasPrefix(line, " ") {
		if label, value, ok := splitDetailLabel(line); ok {
			if value == "" {
				return []segment{{text: line, style: th.dim}}
			}
			valueStyle := lipgloss.NewStyle()
			switch {
			case tab == TabEvents && label == "outcome":
				if ev, found := m.eventAtDisplayIndex(index); found {
					valueStyle = th.outcomeStyle(ev.Outcome)
				}
			case tab == TabEvents && label == "error":
				valueStyle = th.errorStyle
			case label == "service":
				valueStyle = th.serviceStateStyle(value)
			}
			return []segment{
				{text: label + ": ", style: th.dim},
				{text: value, style: valueStyle},
			}
		}
	}
	return []segment{{text: line}}
}

func splitDetailLabel(line string) (label, value string, ok bool) {
	if idx := strings.Index(line, ": "); idx > 0 {
		return line[:idx], line[idx+2:], true
	}
	if strings.HasSuffix(line, ":") {
		return strings.TrimSuffix(line, ":"), "", true
	}
	return "", "", false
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

func renderPane(th theme, lines []string, width, rows int) string {
	if width <= 0 {
		return ""
	}
	if rows <= 0 {
		horizontal := strings.Repeat("─", max(width-2*paneBorderSize, 0))
		top := th.border.Render("╭" + horizontal + "╮")
		bottom := th.border.Render("╰" + horizontal + "╯")
		return top + "\n" + bottom
	}
	content := make([]string, 0, rows)
	for i := 0; i < rows; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		content = append(content, line)
	}
	return th.pane(width, rows).Render(strings.Join(content, "\n"))
}

func concatSegments(parts ...[]segment) []segment {
	total := 0
	for _, part := range parts {
		total += len(part)
	}
	out := make([]segment, 0, total)
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func segmentsWidth(segs []segment) int {
	total := 0
	for _, seg := range segs {
		total += lipgloss.Width(seg.text)
	}
	return total
}

func renderSegments(segs []segment, width int) string {
	if width <= 0 {
		return ""
	}
	var b strings.Builder
	used := 0
	for _, seg := range segs {
		if used >= width {
			break
		}
		text := seg.text
		if text == "" {
			continue
		}
		remaining := width - used
		segWidth := lipgloss.Width(text)
		if segWidth > remaining {
			text = truncatePlain(text, remaining)
			if text == "" {
				break
			}
			segWidth = lipgloss.Width(text)
		}
		b.WriteString(seg.style.Render(text))
		used += segWidth
		if segWidth < lipgloss.Width(seg.text) {
			break
		}
	}
	if pad := width - used; pad > 0 {
		b.WriteString(strings.Repeat(" ", pad))
	}
	return b.String()
}

func truncatePlain(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	budget := width - 1
	var b strings.Builder
	used := 0
	for _, r := range s {
		w := lipgloss.Width(string(r))
		if used+w > budget {
			break
		}
		b.WriteRune(r)
		used += w
	}
	if used+lipgloss.Width("…") <= width {
		b.WriteString("…")
	}
	return b.String()
}

func wrapPlainLines(s string, width int) []string {
	if width <= 0 || lipgloss.Width(s) <= width {
		return []string{s}
	}
	return strings.Split(lipgloss.Wrap(s, width, ""), "\n")
}
