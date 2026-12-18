package panel

import (
	"errors"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

const (
	minPaneWidth    = 50
	minPaneHeight   = 10
	wideMinWidth    = 100
	refreshInterval = time.Second
	tabCount        = 3

	baseChromeRows        = 4 // header, tab bar, separator, footer
	minBodyRowsWithBanner = 5 // list box with one row plus an empty detail box
	paneBorderSize        = 1
	panePaddingX          = 1
)

// paneInnerWidth returns the content width inside a bordered, padded pane.
func paneInnerWidth(width int) int {
	inner := width - 2*paneBorderSize - 2*panePaddingX
	if inner < 0 {
		return 0
	}
	return inner
}

// Options configures a Model with injected data, time, theme, and color
// profile dependencies.
type Options struct {
	Loader         func() (snapshot.Snapshot, error)
	SnapshotPath   string
	Now            func() time.Time
	Location       *time.Location
	Profile        colorprofile.Profile
	DarkBackground bool
}

// Tab identifies the active panel section.
type Tab int

const (
	TabTriggers Tab = iota
	TabRoutes
	TabEvents
)

func (t Tab) String() string {
	switch t {
	case TabRoutes:
		return "Routes"
	case TabEvents:
		return "Events"
	default:
		return "Triggers"
	}
}

type snapshotLoadedMsg struct {
	snap snapshot.Snapshot
	err  error
}

type refreshTickMsg struct{}

type layout struct {
	tooSmall         bool
	wide             bool
	listWidth        int
	detailWidth      int
	listRows         int
	detailRows       int
	bodyRows         int
	stackedSeparator bool
}

// Model is the Bubble Tea model for the read-only trigger-action panel.
type Model struct {
	loader         func() (snapshot.Snapshot, error)
	snapshotPath   string
	now            func() time.Time
	location       *time.Location
	profile        colorprofile.Profile
	darkBackground bool

	snap         snapshot.Snapshot
	haveSnapshot bool
	loadErr      error
	lastValidAt  time.Time

	width     int
	height    int
	activeTab Tab
	selected  [tabCount]int
	listTop   [tabCount]int
	detailTop [tabCount]int
	helpOpen  bool
}

// NewModel returns a panel model using opts, applying defaults for omitted
// dependencies and tolerating a nil loader by returning load errors.
func NewModel(opts Options) Model {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	location := opts.Location
	if location == nil {
		location = time.Local
	}
	profile := opts.Profile
	if profile == colorprofile.Unknown {
		profile = colorprofile.TrueColor
	}
	loader := opts.Loader
	if loader == nil {
		loader = func() (snapshot.Snapshot, error) {
			return snapshot.Snapshot{}, errors.New("snapshot loader is not configured")
		}
	}
	return Model{
		loader:         loader,
		snapshotPath:   opts.SnapshotPath,
		now:            now,
		location:       location,
		profile:        profile,
		darkBackground: opts.DarkBackground,
		width:          80,
		height:         24,
	}
}

// Init starts the initial snapshot load and refresh tick.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.loadCmd(), tickCmd())
}

func (m Model) loadCmd() tea.Cmd {
	loader := m.loader
	return func() tea.Msg {
		snap, err := loader()
		return snapshotLoadedMsg{snap: snap, err: err}
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(refreshInterval, func(time.Time) tea.Msg {
		return refreshTickMsg{}
	})
}

// Update handles snapshot loads, refresh ticks, resizes, and key presses.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case snapshotLoadedMsg:
		if msg.err != nil {
			m.loadErr = msg.err
		} else {
			m.snap = msg.snap
			m.haveSnapshot = true
			m.loadErr = nil
			m.lastValidAt = m.now()
		}
		m.clampOffsets()
		return m, nil
	case refreshTickMsg:
		return m, tea.Batch(m.loadCmd(), tickCmd())
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.clampOffsets()
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	default:
		return m, nil
	}
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, keys.Help):
		m.helpOpen = !m.helpOpen
		return m, nil
	case key.Matches(msg, keys.CloseHelp):
		m.helpOpen = false
		return m, nil
	case key.Matches(msg, keys.Refresh):
		return m, m.loadCmd()
	}
	if m.helpOpen {
		return m, nil
	}
	switch {
	case key.Matches(msg, keys.NextTab):
		m.setTab(Tab((int(m.activeTab) + 1) % tabCount))
	case key.Matches(msg, keys.PrevTab):
		m.setTab(Tab((int(m.activeTab) + tabCount - 1) % tabCount))
	case key.Matches(msg, keys.Tab1):
		m.setTab(TabTriggers)
	case key.Matches(msg, keys.Tab2):
		m.setTab(TabRoutes)
	case key.Matches(msg, keys.Tab3):
		m.setTab(TabEvents)
	case key.Matches(msg, keys.Up):
		m.moveSelection(-1)
	case key.Matches(msg, keys.Down):
		m.moveSelection(1)
	case key.Matches(msg, keys.Home):
		m.setSelection(0)
	case key.Matches(msg, keys.End):
		m.setSelection(m.listLen() - 1)
	case key.Matches(msg, keys.PgUp):
		m.scrollDetail(-m.detailPageSize())
	case key.Matches(msg, keys.PgDn):
		m.scrollDetail(m.detailPageSize())
	}
	return m, nil
}

func (m *Model) setTab(tab Tab) {
	if tab < TabTriggers || tab > TabEvents {
		return
	}
	m.activeTab = tab
	m.clampOffsets()
}

func (m *Model) moveSelection(delta int) {
	n := m.listLen()
	if n == 0 {
		m.setSelection(0)
		return
	}
	m.setSelection(m.selected[m.activeTab] + delta)
}

func (m *Model) setSelection(index int) {
	n := m.listLen()
	if n == 0 {
		index = 0
	} else {
		if index < 0 {
			index = 0
		}
		if index >= n {
			index = n - 1
		}
	}
	if index != m.selected[m.activeTab] {
		m.selected[m.activeTab] = index
		m.detailTop[m.activeTab] = 0
	}
	m.clampOffsets()
}

func (m *Model) scrollDetail(delta int) {
	maxTop := m.maxDetailTop()
	top := m.detailTop[m.activeTab] + delta
	if top < 0 {
		top = 0
	}
	if top > maxTop {
		top = maxTop
	}
	m.detailTop[m.activeTab] = top
}

func (m Model) detailPageSize() int {
	rows := m.layout().detailRows
	if rows < 1 {
		return 1
	}
	return rows
}

func (m Model) maxDetailTop() int {
	l := m.layout()
	rows := l.detailRows
	if rows < 1 {
		rows = 1
	}
	lines := m.detailVisualLinesForTab(m.activeTab, m.selected[m.activeTab], l)
	if len(lines) <= rows {
		return 0
	}
	return len(lines) - rows
}

func (m *Model) clampOffsets() {
	l := m.layout()
	for tab := TabTriggers; tab <= TabEvents; tab++ {
		n := m.listLenFor(tab)
		if n <= 0 {
			m.selected[tab] = 0
			m.listTop[tab] = 0
			m.detailTop[tab] = 0
			continue
		}
		if m.selected[tab] < 0 {
			m.selected[tab] = 0
		}
		if m.selected[tab] >= n {
			m.selected[tab] = n - 1
		}
		rows := l.listRows
		if rows > 0 {
			if m.listTop[tab] > m.selected[tab] {
				m.listTop[tab] = m.selected[tab]
			}
			if m.selected[tab] >= m.listTop[tab]+rows {
				m.listTop[tab] = m.selected[tab] - rows + 1
			}
			maxListTop := n - rows
			if maxListTop < 0 {
				maxListTop = 0
			}
			if m.listTop[tab] > maxListTop {
				m.listTop[tab] = maxListTop
			}
		} else if m.listTop[tab] >= n {
			m.listTop[tab] = n - 1
		}
		if m.listTop[tab] < 0 {
			m.listTop[tab] = 0
		}

		detailRows := l.detailRows
		if detailRows < 1 {
			detailRows = 1
		}
		lines := m.detailVisualLinesForTab(tab, m.selected[tab], l)
		maxTop := len(lines) - detailRows
		if maxTop < 0 {
			maxTop = 0
		}
		if m.detailTop[tab] < 0 {
			m.detailTop[tab] = 0
		}
		if m.detailTop[tab] > maxTop {
			m.detailTop[tab] = maxTop
		}
	}
}

func (m Model) layout() layout {
	if m.width < minPaneWidth || m.height < minPaneHeight {
		return layout{tooSmall: true}
	}
	l := layout{wide: m.width >= wideMinWidth}
	chrome := baseChromeRows + len(m.bannerLines())
	bodyHeight := m.height - chrome
	if bodyHeight < 0 {
		bodyHeight = 0
	}
	l.bodyRows = bodyHeight
	if l.wide {
		l.listWidth = m.width / 3
		l.detailWidth = m.width - l.listWidth
		rows := bodyHeight - 2
		if rows < 0 {
			rows = 0
		}
		l.listRows = rows
		l.detailRows = rows
		return l
	}
	l.listWidth = m.width
	l.detailWidth = m.width
	// Keep the stacked separator only when both bordered boxes still keep at
	// least one content row: 4 border rows + 2 content rows + 1 separator row.
	l.stackedSeparator = bodyHeight >= 7
	overhead := 4
	if l.stackedSeparator {
		overhead++
	}
	total := bodyHeight - overhead
	if total < 0 {
		total = 0
	}
	l.listRows = total * 2 / 5
	if total >= 1 && l.listRows < 1 {
		l.listRows = 1
	}
	l.detailRows = total - l.listRows
	return l
}

func (m Model) listLen() int {
	return m.listLenFor(m.activeTab)
}

func (m Model) listLenFor(tab Tab) int {
	switch tab {
	case TabTriggers:
		return len(m.snap.Triggers)
	case TabRoutes:
		return len(m.snap.Routes)
	case TabEvents:
		return len(m.snap.RecentEvents)
	default:
		return 0
	}
}

// detailVisualLinesForTab returns the detail lines wrapped to the detail pane
// width for the current layout; scrolling operates on these visual lines.
func (m Model) detailVisualLinesForTab(tab Tab, index int, l layout) []string {
	raw := m.detailLinesForTab(tab, index)
	if len(raw) == 0 {
		return nil
	}
	width := paneInnerWidth(l.detailWidth)
	if width <= 0 {
		return raw
	}
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		out = append(out, wrapPlainLines(line, width)...)
	}
	return out
}

func (m Model) detailLinesForTab(tab Tab, index int) []string {
	now := m.now()
	switch tab {
	case TabTriggers:
		if index < 0 || index >= len(m.snap.Triggers) {
			return nil
		}
		return triggerDetailLines(m.snap.Triggers[index], now, m.location, m.serviceState())
	case TabRoutes:
		if index < 0 || index >= len(m.snap.Routes) {
			return nil
		}
		return routeDetailLines(m.snap.Routes[index], index)
	case TabEvents:
		ev, ok := m.eventAtDisplayIndex(index)
		if !ok {
			return nil
		}
		return eventDetailLines(ev, now, m.location)
	default:
		return nil
	}
}

func (m Model) eventAtDisplayIndex(index int) (snapshot.RecentEvent, bool) {
	if index < 0 || index >= len(m.snap.RecentEvents) {
		return snapshot.RecentEvent{}, false
	}
	return m.snap.RecentEvents[len(m.snap.RecentEvents)-1-index], true
}

func (m Model) serviceState() string {
	if !m.haveSnapshot || m.loadErr != nil {
		return "snapshot error"
	}
	if m.now().Sub(m.snap.HeartbeatAt) <= snapshot.HeartbeatStaleAfter {
		return "running"
	}
	return "offline/stale"
}
