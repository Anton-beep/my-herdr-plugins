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
			AgentStatus    string `json:"agent_status"`
			StateChangeSeq uint64 `json:"state_change_seq"`
		} `json:"agent"`
	} `json:"result"`
}

type errorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// AgentState runs `herdr agent get <paneID>` and returns the parsed state.
func (c *Client) AgentState(ctx context.Context, paneID string) (herdr.AgentState, error) {
	bin := c.Bin
	if bin == "" {
		bin = "herdr"
	}

	cmd := exec.CommandContext(ctx, bin, "agent", "get", paneID)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if code, message, ok := parseErrorResponse(stdout.Bytes()); ok {
			if code == "agent_not_found" {
				return herdr.AgentState{}, herdr.ErrAgentNotFound
			}
			detail := code
			if message != "" {
				detail += ": " + message
			}
			return herdr.AgentState{}, fmt.Errorf("herdr agent get %s: %s", paneID, detail)
		}
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return herdr.AgentState{}, fmt.Errorf("herdr agent get %s: %w: %s", paneID, err, detail)
		}
		return herdr.AgentState{}, fmt.Errorf("herdr agent get %s: %w", paneID, err)
	}

	var response agentGetResponse
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		return herdr.AgentState{}, fmt.Errorf("parse herdr agent get response: %w", err)
	}
	if strings.TrimSpace(response.Result.Agent.AgentStatus) == "" {
		return herdr.AgentState{}, fmt.Errorf("parse herdr agent get response: missing agent_status")
	}

	return herdr.AgentState{
		Status:         response.Result.Agent.AgentStatus,
		StateChangeSeq: response.Result.Agent.StateChangeSeq,
	}, nil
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
