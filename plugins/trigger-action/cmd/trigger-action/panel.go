package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/panel"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

type panelRunner func(snapshotPath string) error

var runPanelProgram panelRunner = runTeaPanel

// runPanel validates the panel environment and launches the TUI against the
// runtime snapshot in the plugin state directory.
func runPanel(getenv func(string) string) error {
	stateDir, err := requireEnv(getenv, "HERDR_PLUGIN_STATE_DIR")
	if err != nil {
		return fmt.Errorf("panel: %w", err)
	}
	return runPanelProgram(filepath.Join(stateDir, "runtime_state.json"))
}

func runTeaPanel(path string) error {
	profile := colorprofile.Detect(os.Stdout, os.Environ())
	darkBackground := lipgloss.HasDarkBackground(os.Stdin, os.Stdout)
	model := panel.NewModel(panel.Options{
		Loader: func() (snapshot.Snapshot, error) {
			return snapshot.ReadFile(path)
		},
		SnapshotPath:   path,
		Now:            time.Now,
		Location:       time.Local,
		Profile:        profile,
		DarkBackground: darkBackground,
	})
	_, err := tea.NewProgram(model, tea.WithColorProfile(profile)).Run()
	return panelRunResult(err)
}

// panelRunResult maps Bubble Tea's clean exit statuses to nil and wraps
// unexpected program errors.
func panelRunResult(err error) error {
	if err == nil || errors.Is(err, tea.ErrInterrupted) {
		return nil
	}
	return fmt.Errorf("panel: %w", err)
}
