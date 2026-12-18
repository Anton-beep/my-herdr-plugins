package herdrcli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/herdr"
)

func writeFakeHerdr(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "herdr")
	content := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake herdr: %v", err)
	}
	return path
}

func TestNewClientUsesHerdrBinPath(t *testing.T) {
	t.Setenv("HERDR_BIN_PATH", "/custom/herdr")

	client := NewClient()
	if client.Bin != "/custom/herdr" {
		t.Errorf("NewClient().Bin = %q, want %q", client.Bin, "/custom/herdr")
	}
}

func TestNewClientDefaultsToHerdr(t *testing.T) {
	t.Setenv("HERDR_BIN_PATH", "")

	client := NewClient()
	if client.Bin != "herdr" {
		t.Errorf("NewClient().Bin = %q, want %q", client.Bin, "herdr")
	}
}

func TestClientAgentStateRunsHerdrAgentGet(t *testing.T) {
	script := writeFakeHerdr(t, `
if [ "$1" != "agent" ] || [ "$2" != "get" ] || [ "$3" != "pane-1" ]; then
  printf 'unexpected args: %s\n' "$*" >&2
  exit 2
fi
printf '%s\n' '{"id":"cli:agent:get","result":{"agent":{"agent_status":"done","state_change_seq":42,"focused":false}},"type":"agent_info"}'
`)
	client := &Client{Bin: script}

	state, err := client.AgentState(context.Background(), "pane-1")
	if err != nil {
		t.Fatalf("AgentState() error = %v, want nil", err)
	}
	want := herdr.AgentState{Status: "done", StateChangeSeq: 42}
	if state != want {
		t.Errorf("AgentState() = %+v, want %+v", state, want)
	}
}

func TestClientAgentStateNotFound(t *testing.T) {
	script := writeFakeHerdr(t, `
printf '%s\n' '{"id":"cli:agent:get","error":{"code":"agent_not_found","message":"agent target pane-1 not found"}}'
exit 1
`)
	client := &Client{Bin: script}

	_, err := client.AgentState(context.Background(), "pane-1")
	if !errors.Is(err, herdr.ErrAgentNotFound) {
		t.Fatalf("AgentState() error = %v, want ErrAgentNotFound", err)
	}
}

func TestClientAgentStateCommandError(t *testing.T) {
	script := writeFakeHerdr(t, `
printf 'connection refused\n' >&2
exit 3
`)
	client := &Client{Bin: script}

	_, err := client.AgentState(context.Background(), "pane-1")
	if err == nil {
		t.Fatal("AgentState() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("AgentState() error = %q, want it to include stderr", err)
	}
}

func TestClientAgentStateMalformedResponse(t *testing.T) {
	script := writeFakeHerdr(t, `printf 'not json\n'`)
	client := &Client{Bin: script}

	if _, err := client.AgentState(context.Background(), "pane-1"); err == nil {
		t.Fatal("AgentState() error = nil, want error")
	}
}
