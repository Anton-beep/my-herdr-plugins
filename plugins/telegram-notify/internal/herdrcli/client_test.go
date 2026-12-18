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
printf '%s\n' '{"id":"cli:agent:get","result":{"agent":{"agent":" pi ","name":" alert-1 ","cwd":"/repo","agent_session":{"agent":"pi","kind":"path","value":" /tmp/s.jsonl "},"agent_status":"done","state_change_seq":42,"focused":false}},"type":"agent_info"}'
`)
	client := &Client{Bin: script}

	state, err := client.AgentState(context.Background(), "pane-1")
	if err != nil {
		t.Fatalf("AgentState() error = %v, want nil", err)
	}
	want := herdr.AgentState{
		Status:         "done",
		StateChangeSeq: 42,
		Agent:          "pi",
		Name:           "alert-1",
		Cwd:            "/repo",
		Session:        herdr.AgentSession{Agent: "pi", Kind: "path", Value: "/tmp/s.jsonl"},
	}
	if state != want {
		t.Errorf("AgentState() = %+v, want %+v", state, want)
	}
}

func TestClientAgentScreenRunsHerdrAgentRead(t *testing.T) {
	script := writeFakeHerdr(t, `
if [ "$1" != "agent" ] || [ "$2" != "read" ] || [ "$3" != "pane-1" ] || [ "$4" != "--source" ] || [ "$5" != "recent-unwrapped" ] || [ "$6" != "--lines" ] || [ "$7" != "80" ] || [ "$8" != "--format" ] || [ "$9" != "text" ]; then
  printf 'unexpected args: %s\n' "$*" >&2
  exit 2
fi
printf 'line one\nline two\n'
`)
	client := &Client{Bin: script}

	screen, err := client.AgentScreen(context.Background(), "pane-1")
	if err != nil {
		t.Fatalf("AgentScreen() error = %v, want nil", err)
	}
	want := "line one\nline two\n"
	if screen != want {
		t.Errorf("AgentScreen() = %q, want %q", screen, want)
	}
}

func TestClientAgentScreenNotFound(t *testing.T) {
	script := writeFakeHerdr(t, `
printf '%s\n' '{"id":"cli:agent:read","error":{"code":"agent_not_found","message":"agent target pane-1 not found"}}'
exit 1
`)
	client := &Client{Bin: script}

	_, err := client.AgentScreen(context.Background(), "pane-1")
	if !errors.Is(err, herdr.ErrAgentNotFound) {
		t.Fatalf("AgentScreen() error = %v, want ErrAgentNotFound", err)
	}
}

func TestClientAgentScreenCommandError(t *testing.T) {
	script := writeFakeHerdr(t, `
printf 'screen read failed\n' >&2
exit 3
`)
	client := &Client{Bin: script}

	_, err := client.AgentScreen(context.Background(), "pane-1")
	if err == nil {
		t.Fatal("AgentScreen() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "screen read failed") {
		t.Errorf("AgentScreen() error = %q, want it to include stderr", err)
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

func TestClientAgentStateNotFoundOnStderr(t *testing.T) {
	script := writeFakeHerdr(t, `
printf '%s\n' '{"error":{"code":"agent_not_found","message":"agent target pane-1 not found"},"id":"cli:agent:get"}' >&2
exit 1
`)
	client := &Client{Bin: script}

	_, err := client.AgentState(context.Background(), "pane-1")
	if !errors.Is(err, herdr.ErrAgentNotFound) {
		t.Fatalf("AgentState() error = %v, want ErrAgentNotFound", err)
	}
}

func TestClientAgentScreenNotFoundOnStderr(t *testing.T) {
	script := writeFakeHerdr(t, `
printf '%s\n' '{"error":{"code":"agent_not_found","message":"agent target pane-1 not found"},"id":"cli:agent:read"}' >&2
exit 1
`)
	client := &Client{Bin: script}

	_, err := client.AgentScreen(context.Background(), "pane-1")
	if !errors.Is(err, herdr.ErrAgentNotFound) {
		t.Fatalf("AgentScreen() error = %v, want ErrAgentNotFound", err)
	}
}
