package panel

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
)

// theme holds the Lip Gloss styles for the panel. Colors are chosen for both
// light and dark backgrounds; styling never replaces the textual labels.
type theme struct {
	title            lipgloss.Style
	border           lipgloss.Style
	activeTab        lipgloss.Style
	inactiveTab      lipgloss.Style
	selected         lipgloss.Style
	dim              lipgloss.Style
	rowName          lipgloss.Style
	errorStyle       lipgloss.Style
	running          lipgloss.Style
	offline          lipgloss.Style
	outcomeSucceeded lipgloss.Style
	outcomeFailed    lipgloss.Style
	outcomeDuplicate lipgloss.Style
	outcomeUnmatched lipgloss.Style
	helpTitle        lipgloss.Style
}

func newTheme(profile colorprofile.Profile, darkBackground bool) theme {
	lightDark := lipgloss.LightDark(darkBackground)
	complete := lipgloss.Complete(profile)
	color := func(light, dark string) color.Color {
		chosen := lightDark(lipgloss.Color(light), lipgloss.Color(dark))
		return complete(chosen, chosen, chosen)
	}
	// ASCII output must not contain SGR attributes at all; emphasis is only
	// enabled for profiles that render color escapes.
	emphasis := profile > colorprofile.ASCII
	base := lipgloss.NewStyle()
	dimColor := color("#6B7280", "#6C7086")
	return theme{
		title:            base.Foreground(color("#1D4ED8", "#7AA2F7")).Bold(emphasis),
		border:           base.BorderForeground(color("#6B7280", "#565F89")),
		activeTab:        base.Foreground(color("#0F766E", "#7DCFFF")).Bold(emphasis),
		inactiveTab:      base.Foreground(dimColor),
		selected:         base.Foreground(color("#9333EA", "#BB9AF7")).Bold(emphasis),
		dim:              base.Foreground(dimColor),
		rowName:          base.Foreground(color("#111827", "#C0CAF5")),
		errorStyle:       base.Foreground(color("#B91C1C", "#F7768E")).Bold(emphasis),
		running:          base.Foreground(color("#15803D", "#9ECE6A")).Bold(emphasis),
		offline:          base.Foreground(color("#B45309", "#E0AF68")).Bold(emphasis),
		outcomeSucceeded: base.Foreground(color("#15803D", "#9ECE6A")),
		outcomeFailed:    base.Foreground(color("#B91C1C", "#F7768E")),
		outcomeDuplicate: base.Foreground(color("#B45309", "#E0AF68")),
		outcomeUnmatched: base.Foreground(dimColor),
		helpTitle:        base.Foreground(color("#1D4ED8", "#7AA2F7")).Bold(emphasis),
	}
}

func (t theme) outcomeStyle(outcome engine.Outcome) lipgloss.Style {
	switch outcome {
	case engine.OutcomeSucceeded:
		return t.outcomeSucceeded
	case engine.OutcomeFailed:
		return t.outcomeFailed
	case engine.OutcomeDuplicate:
		return t.outcomeDuplicate
	case engine.OutcomeUnmatched:
		return t.outcomeUnmatched
	default:
		return t.dim
	}
}

func (t theme) serviceStateStyle(state string) lipgloss.Style {
	switch state {
	case "running":
		return t.running
	case "offline/stale":
		return t.offline
	default:
		return t.errorStyle
	}
}

func (t theme) pane(width, rows int) lipgloss.Style {
	return t.border.
		Border(lipgloss.RoundedBorder()).
		Padding(0, panePaddingX).
		Width(width).
		Height(rows + 2*paneBorderSize)
}
