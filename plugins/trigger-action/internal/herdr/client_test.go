package herdr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/shared/executil"
)

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func newFakeHerdr(t *testing.T, stdout, stderr string, exitCode int) (binPath, argsPath string) {
	t.Helper()
	dir := t.TempDir()
	argsPath = filepath.Join(dir, "args.log")
	binPath = filepath.Join(dir, "herdr")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + shellQuote(argsPath) + "\n" +
		"printf '%s' " + shellQuote(stdout) + "\n" +
		"printf '%s' " + shellQuote(stderr) + " >&2\n" +
		fmt.Sprintf("exit %d\n", exitCode)
	if err := os.WriteFile(binPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake herdr: %v", err)
	}
	return binPath, argsPath
}

func readFakeArgs(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fake herdr args: %v", err)
	}
	trimmed := strings.TrimSuffix(string(data), "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func assertArgs(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("recorded args = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("args[%d] = %q, want %q (all: %q)", i, got[i], want[i], got)
		}
	}
}

func TestListWorkspacesParsesEnvelope(t *testing.T) {
	bin, argsPath := newFakeHerdr(t,
		`{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[{"workspace_id":"w1","label":"infra"}]}}`,
		"", 0)

	workspaces, err := NewClient(bin).ListWorkspaces(context.Background())
	if err != nil {
		t.Fatalf("ListWorkspaces() error = %v", err)
	}

	want := []Workspace{{ID: "w1", Label: "infra"}}
	if !reflect.DeepEqual(workspaces, want) {
		t.Errorf("ListWorkspaces() = %#v, want %#v", workspaces, want)
	}
	assertArgs(t, readFakeArgs(t, argsPath), []string{"workspace", "list"})
}

func TestCreateWorkspaceArgsAndParse(t *testing.T) {
	bin, argsPath := newFakeHerdr(t,
		`{"id":"cli:workspace:create","result":{"type":"workspace_created","workspace":{"workspace_id":"w2","label":"infra"}}}`,
		"", 0)

	workspace, err := NewClient(bin).CreateWorkspace(context.Background(), "infra", "/repo")
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}

	want := Workspace{ID: "w2", Label: "infra"}
	if workspace != want {
		t.Errorf("CreateWorkspace() = %#v, want %#v", workspace, want)
	}
	assertArgs(t, readFakeArgs(t, argsPath), []string{
		"workspace", "create", "--cwd", "/repo", "--label", "infra", "--no-focus",
	})
}

func TestCreateWorkspaceDefaultsLabelFromArgument(t *testing.T) {
	bin, _ := newFakeHerdr(t,
		`{"id":"cli:workspace:create","result":{"type":"workspace_created","workspace":{"workspace_id":"w2"}}}`,
		"", 0)

	workspace, err := NewClient(bin).CreateWorkspace(context.Background(), "infra", "/repo")
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	if workspace.Label != "infra" {
		t.Errorf("CreateWorkspace() label = %q, want %q", workspace.Label, "infra")
	}
}

func TestCreateTabArgsAndParse(t *testing.T) {
	bin, argsPath := newFakeHerdr(t,
		`{"id":"cli:tab:create","result":{"type":"tab_created","root_pane":{"pane_id":"w1:p2"}}}`,
		"", 0)

	paneID, err := NewClient(bin).CreateTab(context.Background(), "w1", "/repo")
	if err != nil {
		t.Fatalf("CreateTab() error = %v", err)
	}
	if paneID != "w1:p2" {
		t.Errorf("CreateTab() = %q, want %q", paneID, "w1:p2")
	}
	assertArgs(t, readFakeArgs(t, argsPath), []string{
		"tab", "create", "--workspace", "w1", "--cwd", "/repo", "--no-focus",
	})
}

func TestListAgentsParsesNames(t *testing.T) {
	bin, argsPath := newFakeHerdr(t,
		`{"id":"cli:agent:list","result":{"type":"agent_list","agents":[{"name":"alert-1","agent":"pi"},{"agent":"claude"},{"name":"alert-2"}]}}`,
		"", 0)

	agents, err := NewClient(bin).ListAgents(context.Background())
	if err != nil {
		t.Fatalf("ListAgents() error = %v", err)
	}

	want := []Agent{
		{Name: "alert-1", Agent: "pi"},
		{Name: "", Agent: "claude"},
		{Name: "alert-2", Agent: ""},
	}
	if !reflect.DeepEqual(agents, want) {
		t.Errorf("ListAgents() = %#v, want %#v", agents, want)
	}
	assertArgs(t, readFakeArgs(t, argsPath), []string{"agent", "list"})
}

func TestStartAndPromptArgs(t *testing.T) {
	t.Run("start", func(t *testing.T) {
		bin, argsPath := newFakeHerdr(t,
			`{"id":"cli:agent:start","result":{"type":"agent_started"}}`, "", 0)

		err := NewClient(bin).StartAgent(context.Background(), "alert-1", "pi", "w1:p2")
		if err != nil {
			t.Fatalf("StartAgent() error = %v", err)
		}
		assertArgs(t, readFakeArgs(t, argsPath), []string{
			"agent", "start", "alert-1", "--kind", "pi", "--pane", "w1:p2",
		})
	})

	t.Run("prompt", func(t *testing.T) {
		bin, argsPath := newFakeHerdr(t,
			`{"id":"cli:agent:prompt","result":{"type":"agent_prompted"}}`, "", 0)

		err := NewClient(bin).PromptAgent(context.Background(), "alert-1", "text with spaces")
		if err != nil {
			t.Fatalf("PromptAgent() error = %v", err)
		}
		assertArgs(t, readFakeArgs(t, argsPath), []string{
			"agent", "prompt", "alert-1", "text with spaces",
		})
	})

	t.Run("prompt error omits prompt text", func(t *testing.T) {
		bin, argsPath := newFakeHerdr(t, "",
			`{"id":"cli:agent:prompt","error":{"code":"agent_not_found","message":"agent unavailable"}}`,
			1)

		prompt := "text with spaces"
		err := NewClient(bin).PromptAgent(context.Background(), "alert-1", prompt)
		if err == nil {
			t.Fatal("PromptAgent() error = nil, want error")
		}
		if strings.Contains(err.Error(), prompt) {
			t.Errorf("PromptAgent() error %q contains prompt text", err)
		}
		assertArgs(t, readFakeArgs(t, argsPath), []string{
			"agent", "prompt", "alert-1", prompt,
		})
	})
}

func TestClientCommandWaitDelayBoundsGrandchildPipes(t *testing.T) {
	previous := executil.CommandWaitDelay
	executil.CommandWaitDelay = 50 * time.Millisecond
	t.Cleanup(func() { executil.CommandWaitDelay = previous })

	dir := t.TempDir()
	bin := filepath.Join(dir, "herdr")
	script := "#!/bin/sh\nsleep 5 &\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake herdr: %v", err)
	}

	start := time.Now()
	_, err := NewClient(bin).ListWorkspaces(context.Background())
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("ListWorkspaces() error = nil, want WaitDelay error")
	}
	if !errors.Is(err, exec.ErrWaitDelay) {
		t.Errorf("ListWorkspaces() error = %v, want exec.ErrWaitDelay", err)
	}
	if elapsed > 2*time.Second {
		t.Errorf("ListWorkspaces() took %v, want WaitDelay bound near 50ms", elapsed)
	}
}

func TestServerNotRunningMapsSentinel(t *testing.T) {
	const serverDown = `{"id":"cli:workspace:list","error":{"code":"server_not_running","message":"default session is not running"}}`
	bin, _ := newFakeHerdr(t, "", serverDown, 1)
	client := NewClient(bin)

	ops := []struct {
		name   string
		wantOp string
		call   func(context.Context) error
	}{
		{
			name:   "ListWorkspaces",
			wantOp: "list workspaces",
			call: func(ctx context.Context) error {
				_, err := client.ListWorkspaces(ctx)
				return err
			},
		},
		{
			name:   "CreateWorkspace",
			wantOp: "create workspace",
			call: func(ctx context.Context) error {
				_, err := client.CreateWorkspace(ctx, "infra", "/repo")
				return err
			},
		},
		{
			name:   "CreateTab",
			wantOp: "create tab",
			call: func(ctx context.Context) error {
				_, err := client.CreateTab(ctx, "w1", "/repo")
				return err
			},
		},
		{
			name:   "ListAgents",
			wantOp: "list agents",
			call: func(ctx context.Context) error {
				_, err := client.ListAgents(ctx)
				return err
			},
		},
		{
			name:   "StartAgent",
			wantOp: "start agent",
			call: func(ctx context.Context) error {
				return client.StartAgent(ctx, "alert-1", "pi", "w1:p2")
			},
		},
		{
			name:   "PromptAgent",
			wantOp: "prompt agent",
			call: func(ctx context.Context) error {
				return client.PromptAgent(ctx, "alert-1", "text with spaces")
			},
		},
	}

	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			err := op.call(context.Background())
			if err == nil {
				t.Fatal("error = nil, want error")
			}
			if !errors.Is(err, ErrServerNotRunning) {
				t.Errorf("errors.Is(err, ErrServerNotRunning) = false, err = %v", err)
			}
			if !strings.Contains(err.Error(), "default session is not running") {
				t.Errorf("error = %q, want server message", err)
			}
			if !strings.Contains(err.Error(), op.wantOp) {
				t.Errorf("error = %q, want operation %q", err, op.wantOp)
			}
		})
	}
}

func TestCLIAndAPIErrorsIncludeCodeOrUsage(t *testing.T) {
	t.Run("api error includes code and message", func(t *testing.T) {
		bin, _ := newFakeHerdr(t, "",
			`{"id":"cli:workspace:create","error":{"code":"invalid_request","message":"cwd does not exist"}}`,
			1)

		_, err := NewClient(bin).CreateWorkspace(context.Background(), "infra", "/missing")
		if err == nil {
			t.Fatal("CreateWorkspace() error = nil, want error")
		}
		if errors.Is(err, ErrServerNotRunning) {
			t.Errorf("errors.Is(err, ErrServerNotRunning) = true, err = %v", err)
		}
		for _, want := range []string{"create workspace", "invalid_request", "cwd does not exist"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error = %q, want substring %q", err, want)
			}
		}
	})

	t.Run("plain usage stderr returns error without json panic", func(t *testing.T) {
		bin, _ := newFakeHerdr(t, "", "usage: herdr workspace list [flags]\n\nunknown command\n", 2)

		_, err := NewClient(bin).ListWorkspaces(context.Background())
		if err == nil {
			t.Fatal("ListWorkspaces() error = nil, want error")
		}
		for _, want := range []string{"list workspaces", "usage: herdr workspace list [flags]", "unknown command"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error = %q, want substring %q", err, want)
			}
		}
	})

	t.Run("plain stderr is capped at 4096 bytes", func(t *testing.T) {
		bin, _ := newFakeHerdr(t, "", "  "+strings.Repeat("x", 5000)+"\n", 2)

		_, err := NewClient(bin).ListWorkspaces(context.Background())
		if err == nil {
			t.Fatal("ListWorkspaces() error = nil, want error")
		}
		if !strings.Contains(err.Error(), strings.Repeat("x", 4096)) {
			t.Errorf("error does not contain 4096 stderr bytes")
		}
		if strings.Contains(err.Error(), strings.Repeat("x", 4097)) {
			t.Errorf("error contains more than 4096 stderr bytes")
		}
	})
}

func TestEmptyBinDefaultsToHerdr(t *testing.T) {
	client := NewClient("")
	if client.Bin != "herdr" {
		t.Fatalf("NewClient(\"\").Bin = %q, want %q", client.Bin, "herdr")
	}

	bin, argsPath := newFakeHerdr(t,
		`{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[]}}`, "", 0)
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))

	workspaces, err := client.ListWorkspaces(context.Background())
	if err != nil {
		t.Fatalf("ListWorkspaces() error = %v", err)
	}
	if len(workspaces) != 0 {
		t.Errorf("len(ListWorkspaces()) = %d, want 0", len(workspaces))
	}
	assertArgs(t, readFakeArgs(t, argsPath), []string{"workspace", "list"})
}

func TestMalformedSuccessResponseReturnsError(t *testing.T) {
	bin, _ := newFakeHerdr(t, "not json", "", 0)

	_, err := NewClient(bin).ListWorkspaces(context.Background())
	if err == nil {
		t.Fatal("ListWorkspaces() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "list workspaces") {
		t.Errorf("error = %q, want operation name", err)
	}
}
