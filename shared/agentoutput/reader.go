// Package agentoutput reads an agent's recent terminal output through Herdr.
package agentoutput

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Anton-beep/my-herdr-plugins/shared/executil"
)

// DefaultLines is the number of recent output lines requested for a report.
const DefaultLines = 200

// Reader invokes the Herdr CLI to read agent terminal output.
type Reader struct {
	Bin string
}

// NewReader returns a Reader for bin, defaulting to "herdr" when empty.
func NewReader(bin string) *Reader {
	bin = strings.TrimSpace(bin)
	if bin == "" {
		bin = "herdr"
	}
	return &Reader{Bin: bin}
}

// Read returns the last lines of paneID's unwrapped terminal output as text.
func (r *Reader) Read(ctx context.Context, paneID string, lines int) (string, error) {
	paneID = strings.TrimSpace(paneID)
	if paneID == "" {
		return "", errors.New("agent output: pane_id is required")
	}
	if lines <= 0 {
		return "", fmt.Errorf("agent output: lines must be positive, got %d", lines)
	}

	bin := "herdr"
	if r != nil && strings.TrimSpace(r.Bin) != "" {
		bin = strings.TrimSpace(r.Bin)
	}
	cmd := executil.CommandContext(
		ctx,
		bin,
		"agent", "read", paneID,
		"--source", "recent-unwrapped",
		"--lines", strconv.Itoa(lines),
		"--format", "text",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail != "" {
			return "", fmt.Errorf("herdr agent read %s: %w: %s", paneID, err, executil.CapOutput(detail))
		}
		return "", fmt.Errorf("herdr agent read %s: %w", paneID, err)
	}
	return stdout.String(), nil
}
