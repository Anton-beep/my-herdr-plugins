package herdrcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/herdr"
)

// Client reads live agent state through the Herdr CLI.
type Client struct {
	Bin string
}

// NewClient resolves the Herdr executable from Herdr's injected path, falling
// back to herdr on PATH for manual runs.
func NewClient() *Client {
	bin := os.Getenv("HERDR_BIN_PATH")
	if bin == "" {
		bin = "herdr"
	}
	return &Client{Bin: bin}
}

type agentGetResponse struct {
	Result struct {
		Agent struct {
			Agent          string `json:"agent"`
			Name           string `json:"name"`
			Cwd            string `json:"cwd"`
			AgentStatus    string `json:"agent_status"`
			StateChangeSeq uint64 `json:"state_change_seq"`
			AgentSession   struct {
				Agent string `json:"agent"`
				Kind  string `json:"kind"`
				Value string `json:"value"`
			} `json:"agent_session"`
		} `json:"agent"`
	} `json:"result"`
}

type errorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

const (
	screenSource = "recent-unwrapped"
	screenLines  = "80"
)

// AgentState runs `herdr agent get <paneID>` and returns the parsed state.
func (c *Client) AgentState(ctx context.Context, paneID string) (herdr.AgentState, error) {
	stdout, err := c.run(ctx, "agent", "get", paneID)
	if err != nil {
		return herdr.AgentState{}, err
	}

	var response agentGetResponse
	if err := json.Unmarshal(stdout, &response); err != nil {
		return herdr.AgentState{}, fmt.Errorf("parse herdr agent get response: %w", err)
	}
	agent := response.Result.Agent
	if strings.TrimSpace(agent.AgentStatus) == "" {
		return herdr.AgentState{}, fmt.Errorf("parse herdr agent get response: missing agent_status")
	}

	return herdr.AgentState{
		Status:         strings.TrimSpace(agent.AgentStatus),
		StateChangeSeq: agent.StateChangeSeq,
		Agent:          strings.TrimSpace(agent.Agent),
		Name:           strings.TrimSpace(agent.Name),
		Cwd:            strings.TrimSpace(agent.Cwd),
		Session: herdr.AgentSession{
			Agent: strings.TrimSpace(agent.AgentSession.Agent),
			Kind:  strings.TrimSpace(agent.AgentSession.Kind),
			Value: strings.TrimSpace(agent.AgentSession.Value),
		},
	}, nil
}

// AgentScreen runs `herdr agent read` and returns the recent terminal text.
func (c *Client) AgentScreen(ctx context.Context, paneID string) (string, error) {
	stdout, err := c.run(ctx, "agent", "read", paneID, "--source", screenSource, "--lines", screenLines, "--format", "text")
	if err != nil {
		return "", err
	}
	return string(stdout), nil
}

func (c *Client) run(ctx context.Context, args ...string) ([]byte, error) {
	bin := c.Bin
	if bin == "" {
		bin = "herdr"
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		prefix := "herdr " + strings.Join(args[:min(3, len(args))], " ")
		for _, data := range [][]byte{stdout.Bytes(), stderr.Bytes()} {
			if code, message, ok := parseErrorResponse(data); ok {
				if code == "agent_not_found" {
					return nil, herdr.ErrAgentNotFound
				}
				detail := code
				if message != "" {
					detail += ": " + message
				}
				return nil, fmt.Errorf("%s: %s", prefix, detail)
			}
		}
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return nil, fmt.Errorf("%s: %w: %s", prefix, err, detail)
		}
		return nil, fmt.Errorf("%s: %w", prefix, err)
	}

	return stdout.Bytes(), nil
}

func parseErrorResponse(data []byte) (string, string, bool) {
	var response errorResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return "", "", false
	}
	if response.Error.Code == "" {
		return "", "", false
	}
	return response.Error.Code, response.Error.Message, true
}
