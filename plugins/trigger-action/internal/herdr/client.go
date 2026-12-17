package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const maxStderrBytes = 4096

// commandWaitDelay bounds how long a Herdr CLI call waits for stdout/stderr
// pipes held open by grandchildren after the process exits or its context ends.
var commandWaitDelay = 5 * time.Second

// ErrServerNotRunning reports that the default Herdr server is unavailable.
var ErrServerNotRunning = errors.New("herdr server not running")

// Workspace identifies a Herdr workspace by ID and label.
type Workspace struct {
	ID    string
	Label string
}

// Agent describes a live Herdr agent by name and agent kind.
type Agent struct {
	Name  string
	Agent string
}

// Client invokes the Herdr CLI and decodes its JSON response envelopes.
type Client struct {
	Bin string
}

// NewClient returns a client that runs bin, defaulting to "herdr" when empty.
func NewClient(bin string) *Client {
	if bin == "" {
		bin = "herdr"
	}
	return &Client{Bin: bin}
}

// ListWorkspaces lists all workspaces in the default Herdr session.
func (c *Client) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	result, err := c.run(ctx, "workspace", "list")
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}

	var payload struct {
		Workspaces []struct {
			WorkspaceID string `json:"workspace_id"`
			Label       string `json:"label"`
		} `json:"workspaces"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		return nil, fmt.Errorf("list workspaces: decode result: %w", err)
	}

	workspaces := make([]Workspace, 0, len(payload.Workspaces))
	for _, item := range payload.Workspaces {
		workspaces = append(workspaces, Workspace{ID: item.WorkspaceID, Label: item.Label})
	}
	return workspaces, nil
}

// CreateWorkspace creates a workspace with label at cwd without focusing it.
func (c *Client) CreateWorkspace(ctx context.Context, label, cwd string) (Workspace, error) {
	result, err := c.run(ctx, "workspace", "create", "--cwd", cwd, "--label", label, "--no-focus")
	if err != nil {
		return Workspace{}, fmt.Errorf("create workspace: %w", err)
	}

	var payload struct {
		Workspace struct {
			WorkspaceID string `json:"workspace_id"`
			Label       string `json:"label"`
		} `json:"workspace"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		return Workspace{}, fmt.Errorf("create workspace: decode result: %w", err)
	}
	if payload.Workspace.WorkspaceID == "" {
		return Workspace{}, fmt.Errorf("create workspace: response missing workspace_id")
	}

	workspace := Workspace{
		ID:    payload.Workspace.WorkspaceID,
		Label: payload.Workspace.Label,
	}
	if workspace.Label == "" {
		workspace.Label = label
	}
	return workspace, nil
}

// CreateTab creates a tab in workspaceID at cwd without focusing it and
// returns the new root pane ID.
func (c *Client) CreateTab(ctx context.Context, workspaceID, cwd string) (string, error) {
	result, err := c.run(ctx, "tab", "create", "--workspace", workspaceID, "--cwd", cwd, "--no-focus")
	if err != nil {
		return "", fmt.Errorf("create tab: %w", err)
	}

	var payload struct {
		RootPane struct {
			PaneID string `json:"pane_id"`
		} `json:"root_pane"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		return "", fmt.Errorf("create tab: decode result: %w", err)
	}
	if payload.RootPane.PaneID == "" {
		return "", fmt.Errorf("create tab: response missing root_pane.pane_id")
	}
	return payload.RootPane.PaneID, nil
}

// ListAgents lists live agents in the default Herdr session. Agents without a
// name have an empty Name.
func (c *Client) ListAgents(ctx context.Context) ([]Agent, error) {
	result, err := c.run(ctx, "agent", "list")
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	var payload struct {
		Agents []struct {
			Name  string `json:"name"`
			Agent string `json:"agent"`
		} `json:"agents"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		return nil, fmt.Errorf("list agents: decode result: %w", err)
	}

	agents := make([]Agent, 0, len(payload.Agents))
	for _, item := range payload.Agents {
		agents = append(agents, Agent{Name: item.Name, Agent: item.Agent})
	}
	return agents, nil
}

// StartAgent starts an agent of kind in paneID with the given name.
func (c *Client) StartAgent(ctx context.Context, name, kind, paneID string) error {
	if _, err := c.run(ctx, "agent", "start", name, "--kind", kind, "--pane", paneID); err != nil {
		return fmt.Errorf("start agent: %w", err)
	}
	return nil
}

// PromptAgent submits prompt to the named agent as a single argv value.
func (c *Client) PromptAgent(ctx context.Context, name, prompt string) error {
	if _, err := c.run(ctx, "agent", "prompt", name, prompt); err != nil {
		return fmt.Errorf("prompt agent: %w", err)
	}
	return nil
}

type responseEnvelope struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result"`
}

type errorEnvelope struct {
	ID    string `json:"id"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) run(ctx context.Context, args ...string) (json.RawMessage, error) {
	bin := c.Bin
	if bin == "" {
		bin = "herdr"
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = commandWaitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, commandError(err, stderr.Bytes())
	}

	var envelope responseEnvelope
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &envelope); err != nil {
		return nil, fmt.Errorf("decode herdr response: %w", err)
	}
	return envelope.Result, nil
}

func commandError(runErr error, stderr []byte) error {
	trimmed := strings.TrimSpace(string(stderr))

	var envelope errorEnvelope
	if err := json.Unmarshal([]byte(trimmed), &envelope); err == nil {
		code := strings.TrimSpace(envelope.Error.Code)
		message := strings.TrimSpace(envelope.Error.Message)
		if code != "" || message != "" {
			if code == "server_not_running" {
				if message != "" {
					return fmt.Errorf("%w: %s", ErrServerNotRunning, message)
				}
				return ErrServerNotRunning
			}
			switch {
			case code != "" && message != "":
				return fmt.Errorf("herdr API error %s: %s", code, message)
			case code != "":
				return fmt.Errorf("herdr API error %s", code)
			default:
				return fmt.Errorf("herdr API error: %s", message)
			}
		}
	}

	if trimmed != "" {
		return fmt.Errorf("herdr command failed (%w): %s", runErr, capStderr(trimmed))
	}
	return fmt.Errorf("herdr command failed: %w", runErr)
}

func capStderr(stderr string) string {
	if len(stderr) > maxStderrBytes {
		return stderr[:maxStderrBytes]
	}
	return stderr
}
