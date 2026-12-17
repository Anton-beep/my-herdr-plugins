package executil

import (
	"context"
	"os/exec"
	"time"
)

const maxOutputBytes = 4096

// CommandWaitDelay bounds how long external commands wait for stdout/stderr
// pipes held open by grandchildren after the process exits or its context ends.
var CommandWaitDelay = 5 * time.Second

// CommandContext returns an exec.Cmd with CommandWaitDelay applied.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = CommandWaitDelay
	return cmd
}

// CapOutput truncates output to the maximum retained error output size.
func CapOutput(output string) string {
	if len(output) > maxOutputBytes {
		return output[:maxOutputBytes]
	}
	return output
}
