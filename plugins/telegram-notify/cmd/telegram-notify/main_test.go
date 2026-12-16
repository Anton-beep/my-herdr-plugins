package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfigFile(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0o600); err != nil {
		t.Fatalf("write config.json: %v", err)
	}
}

func TestRunRequiresConfigDir(t *testing.T) {
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", "")

	err := run()
	if err == nil {
		t.Fatal("run() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "HERDR_PLUGIN_CONFIG_DIR") {
		t.Errorf("run() error = %q, want it to mention HERDR_PLUGIN_CONFIG_DIR", err)
	}
}

func TestRunIgnoresNonDoneEvent(t *testing.T) {
	configDir := t.TempDir()
	writeConfigFile(t, configDir, `{"telegram_bot_token":"test-token","telegram_chat_id":"test-chat"}`)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_PLUGIN_EVENT_JSON", `{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"idle"}}`)
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", "not json")

	if err := run(); err != nil {
		t.Fatalf("run() error = %v, want nil for non-done event", err)
	}
}

func TestRunRejectsMalformedEvent(t *testing.T) {
	configDir := t.TempDir()
	writeConfigFile(t, configDir, `{"telegram_bot_token":"test-token","telegram_chat_id":"test-chat"}`)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_PLUGIN_EVENT_JSON", "{")
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", "{}")

	if err := run(); err == nil {
		t.Fatal("run() error = nil, want error for malformed event JSON")
	}
}

func TestRunMissingConfigFile(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_PLUGIN_EVENT_JSON", `{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"done","display_agent":"Pi"}}`)
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{}`)

	err := run()
	if err == nil {
		t.Fatal("run() error = nil, want error for missing config.json")
	}
	if !strings.Contains(err.Error(), "config.json") {
		t.Errorf("run() error = %q, want it to mention config.json", err)
	}
}
