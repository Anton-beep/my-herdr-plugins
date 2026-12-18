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

func writeFakeHerdr(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "herdr")
	content := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake herdr: %v", err)
	}
	return path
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

func TestRunIgnoresUnacceptedEvent(t *testing.T) {
	configDir := t.TempDir()
	writeConfigFile(t, configDir, `{"telegram_bot_token":"test-token","telegram_chat_id":"test-chat"}`)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_PLUGIN_EVENT_JSON", `{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"idle"}}`)
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", "not json")

	if err := run(); err != nil {
		t.Fatalf("run() error = %v, want nil for non-accepted event", err)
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

func TestRunRejectsDoneEventWithoutPaneID(t *testing.T) {
	configDir := t.TempDir()
	writeConfigFile(t, configDir, `{"telegram_bot_token":"test-token","telegram_chat_id":"test-chat"}`)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_PLUGIN_EVENT_JSON", `{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"done","display_agent":"Pi"}}`)
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{}`)

	err := run()
	if err == nil {
		t.Fatal("run() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "pane_id") {
		t.Errorf("run() error = %q, want it to mention pane_id", err)
	}
}

func TestRunSkipsDoneEventWhenAgentAlreadySeen(t *testing.T) {
	configDir := t.TempDir()
	writeConfigFile(t, configDir, `{"telegram_bot_token":"test-token","telegram_chat_id":"test-chat"}`)
	fakeHerdr := writeFakeHerdr(t, `printf '%s\n' '{"id":"cli:agent:get","result":{"agent":{"agent_status":"idle","state_change_seq":8}},"type":"agent_info"}'`)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_BIN_PATH", fakeHerdr)
	t.Setenv("HERDR_PLUGIN_EVENT_JSON", `{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"done","pane_id":"pane-1","display_agent":"Pi"}}`)
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{}`)

	if err := run(); err != nil {
		t.Fatalf("run() error = %v, want nil when agent is already seen", err)
	}
}

func TestRunRejectsBlockedEventWithoutPaneID(t *testing.T) {
	configDir := t.TempDir()
	writeConfigFile(t, configDir, `{"telegram_bot_token":"test-token","telegram_chat_id":"test-chat"}`)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_PLUGIN_EVENT_JSON", `{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"blocked","display_agent":"Pi"}}`)
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{}`)

	err := run()
	if err == nil {
		t.Fatal("run() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "pane_id") {
		t.Errorf("run() error = %q, want it to mention pane_id", err)
	}
}

func TestRunSkipsBlockedEventWhenAgentAlreadyUnblocked(t *testing.T) {
	configDir := t.TempDir()
	writeConfigFile(t, configDir, `{"telegram_bot_token":"test-token","telegram_chat_id":"test-chat"}`)
	fakeHerdr := writeFakeHerdr(t, `printf '%s\n' '{"id":"cli:agent:get","result":{"agent":{"agent_status":"idle","state_change_seq":8}},"type":"agent_info"}'`)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_BIN_PATH", fakeHerdr)
	t.Setenv("HERDR_PLUGIN_EVENT_JSON", `{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"blocked","pane_id":"pane-1","display_agent":"Pi"}}`)
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{}`)

	if err := run(); err != nil {
		t.Fatalf("run() error = %v, want nil when agent is already unblocked", err)
	}
}

func TestRunSkipsDoneEventWhenAgentNotFound(t *testing.T) {
	configDir := t.TempDir()
	writeConfigFile(t, configDir, `{"telegram_bot_token":"test-token","telegram_chat_id":"test-chat"}`)
	fakeHerdr := writeFakeHerdr(t, `printf '%s\n' '{"id":"cli:agent:get","error":{"code":"agent_not_found","message":"agent target pane-1 not found"}}'
exit 1`)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_BIN_PATH", fakeHerdr)
	t.Setenv("HERDR_PLUGIN_EVENT_JSON", `{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"done","pane_id":"pane-1","display_agent":"Pi"}}`)
	t.Setenv("HERDR_PLUGIN_CONTEXT_JSON", `{}`)

	if err := run(); err != nil {
		t.Fatalf("run() error = %v, want nil when agent no longer exists", err)
	}
}
