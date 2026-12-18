package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestPanelRequiresStateDirAndRejectsExtraArgs(t *testing.T) {
	previous := runPanelProgram
	t.Cleanup(func() { runPanelProgram = previous })
	called := false
	runPanelProgram = func(string) error {
		called = true
		return nil
	}

	t.Run("missing state dir", func(t *testing.T) {
		called = false
		empty := func(string) string { return "" }
		err := run([]string{"panel"}, empty)
		if err == nil {
			t.Fatal("run(panel) error = nil, want error")
		}
		if !strings.Contains(err.Error(), "HERDR_PLUGIN_STATE_DIR") {
			t.Errorf("run(panel) error = %q, want mention of HERDR_PLUGIN_STATE_DIR", err.Error())
		}
		if !strings.Contains(err.Error(), "panel:") {
			t.Errorf("run(panel) error = %q, want panel prefix", err.Error())
		}
		if called {
			t.Error("panel runner called despite missing HERDR_PLUGIN_STATE_DIR")
		}
	})

	t.Run("extra args", func(t *testing.T) {
		called = false
		getenv := func(name string) string {
			if name == "HERDR_PLUGIN_STATE_DIR" {
				return t.TempDir()
			}
			return ""
		}
		err := run([]string{"panel", "extra"}, getenv)
		if err == nil {
			t.Fatal("run(panel extra) error = nil, want error")
		}
		if !strings.Contains(err.Error(), "unexpected arguments") {
			t.Errorf("run(panel extra) error = %q, want mention of unexpected arguments", err.Error())
		}
		if called {
			t.Error("panel runner called despite extra arguments")
		}
	})
}

func TestPanelRequiresOnlyStateDirAndUsesRuntimeStatePath(t *testing.T) {
	stateDir := t.TempDir()
	var gotPath string
	var queries []string
	getenv := func(name string) string {
		queries = append(queries, name)
		if name == "HERDR_PLUGIN_STATE_DIR" {
			return stateDir
		}
		return ""
	}

	previous := runPanelProgram
	t.Cleanup(func() { runPanelProgram = previous })
	runPanelProgram = func(snapshotPath string) error {
		gotPath = snapshotPath
		return nil
	}

	if err := run([]string{"panel"}, getenv); err != nil {
		t.Fatalf("run(panel) error = %v, want nil", err)
	}
	wantPath := filepath.Join(stateDir, "runtime_state.json")
	if gotPath != wantPath {
		t.Errorf("panel runner snapshot path = %q, want %q", gotPath, wantPath)
	}
	for _, name := range queries {
		if name != "HERDR_PLUGIN_STATE_DIR" {
			t.Errorf("run(panel) queried environment variable %q, want only HERDR_PLUGIN_STATE_DIR", name)
		}
	}
}

func TestPanelPropagatesRunnerError(t *testing.T) {
	previous := runPanelProgram
	t.Cleanup(func() { runPanelProgram = previous })
	sentinel := errors.New("runner boom")
	runPanelProgram = func(string) error { return sentinel }

	getenv := func(name string) string {
		if name == "HERDR_PLUGIN_STATE_DIR" {
			return t.TempDir()
		}
		return ""
	}

	err := run([]string{"panel"}, getenv)
	if !errors.Is(err, sentinel) {
		t.Fatalf("run(panel) error = %v, want %v", err, sentinel)
	}
}

func TestPanelRunResultMapsCleanExitsOnly(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{name: "nil", err: nil},
		{name: "interrupted", err: tea.ErrInterrupted},
		{name: "wrapped interrupted", err: fmt.Errorf("wrapped: %w", tea.ErrInterrupted)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := panelRunResult(tc.err); err != nil {
				t.Errorf("panelRunResult(%v) = %v, want nil", tc.err, err)
			}
		})
	}

	sentinel := errors.New("terminal failure")
	err := panelRunResult(sentinel)
	if !errors.Is(err, sentinel) {
		t.Fatalf("panelRunResult(sentinel) = %v, want %v", err, sentinel)
	}
	if !strings.Contains(err.Error(), "panel:") {
		t.Errorf("panelRunResult(sentinel) = %q, want panel prefix", err.Error())
	}
}

type manifestSection struct {
	name   string
	fields map[string]string
}

func parseManifestSections(t *testing.T, data []byte) []manifestSection {
	t.Helper()
	sections := []manifestSection{{name: "", fields: map[string]string{}}}
	for i, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[[") && strings.HasSuffix(line, "]]") {
			name := strings.TrimSpace(line[2 : len(line)-2])
			if name == "" {
				t.Fatalf("manifest line %d: empty section header %q", i+1, line)
			}
			sections = append(sections, manifestSection{name: name, fields: map[string]string{}})
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("manifest line %d: cannot parse %q", i+1, line)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		current := &sections[len(sections)-1]
		if _, duplicate := current.fields[key]; duplicate {
			t.Fatalf("manifest line %d: duplicate key %q in section %q", i+1, key, current.name)
		}
		current.fields[key] = value
	}
	return sections
}

func manifestSectionsNamed(sections []manifestSection, name string) []manifestSection {
	var matched []manifestSection
	for _, section := range sections {
		if section.name == name {
			matched = append(matched, section)
		}
	}
	return matched
}

func manifestStringField(t *testing.T, section manifestSection, key string) string {
	t.Helper()
	raw, ok := section.fields[key]
	if !ok {
		t.Fatalf("manifest section %q missing field %q", section.name, key)
	}
	var value string
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatalf("manifest section %q field %q value %q: %v", section.name, key, raw, err)
	}
	return value
}

func manifestStringArrayField(t *testing.T, section manifestSection, key string) []string {
	t.Helper()
	raw, ok := section.fields[key]
	if !ok {
		t.Fatalf("manifest section %q missing field %q", section.name, key)
	}
	var value []string
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatalf("manifest section %q field %q value %q: %v", section.name, key, raw, err)
	}
	return value
}

func TestManifestDeclaresTriggersPaneAndKeepsStartupHook(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "herdr-plugin.toml"))
	if err != nil {
		t.Fatalf("read herdr-plugin.toml: %v", err)
	}
	sections := parseManifestSections(t, data)
	topLevel := manifestSectionsNamed(sections, "")
	if len(topLevel) != 1 {
		t.Fatalf("top-level sections = %d, want 1", len(topLevel))
	}
	if got := manifestStringField(t, topLevel[0], "id"); got != "my-herdr-plugins.trigger-action" {
		t.Errorf("manifest id = %q, want %q", got, "my-herdr-plugins.trigger-action")
	}

	builds := manifestSectionsNamed(sections, "build")
	if len(builds) != 1 {
		t.Fatalf("build sections = %d, want 1", len(builds))
	}
	wantBuild := []string{"go", "build", "-trimpath", "-o", "bin/trigger-action", "./cmd/trigger-action"}
	if got := manifestStringArrayField(t, builds[0], "command"); !reflect.DeepEqual(got, wantBuild) {
		t.Errorf("build command = %q, want %q", got, wantBuild)
	}

	startups := manifestSectionsNamed(sections, "startup")
	if len(startups) != 1 {
		t.Fatalf("startup sections = %d, want 1", len(startups))
	}
	wantStartup := []string{"./bin/trigger-action", "ensure-service"}
	if got := manifestStringArrayField(t, startups[0], "command"); !reflect.DeepEqual(got, wantStartup) {
		t.Errorf("startup command = %q, want %q", got, wantStartup)
	}

	panes := manifestSectionsNamed(sections, "panes")
	if len(panes) != 1 {
		t.Fatalf("panes sections = %d, want 1", len(panes))
	}
	pane := panes[0]
	if got := manifestStringField(t, pane, "id"); got != "triggers" {
		t.Errorf("pane id = %q, want %q", got, "triggers")
	}
	if got := manifestStringField(t, pane, "title"); got != "Trigger Action" {
		t.Errorf("pane title = %q, want %q", got, "Trigger Action")
	}
	if got := manifestStringField(t, pane, "placement"); got != "overlay" {
		t.Errorf("pane placement = %q, want %q", got, "overlay")
	}
	wantPanel := []string{"./bin/trigger-action", "panel"}
	if got := manifestStringArrayField(t, pane, "command"); !reflect.DeepEqual(got, wantPanel) {
		t.Errorf("pane command = %q, want %q", got, wantPanel)
	}

	for _, forbidden := range []string{"events", "actions"} {
		if found := manifestSectionsNamed(sections, forbidden); len(found) != 0 {
			t.Errorf("%s sections = %d, want 0", forbidden, len(found))
		}
	}
}
