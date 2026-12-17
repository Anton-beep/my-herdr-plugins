package executil

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommandContextSetsWaitDelay(t *testing.T) {
	previous := CommandWaitDelay
	CommandWaitDelay = 50 * time.Millisecond
	t.Cleanup(func() { CommandWaitDelay = previous })

	cmd := CommandContext(context.Background(), "true")
	if cmd.WaitDelay != 50*time.Millisecond {
		t.Errorf("cmd.WaitDelay = %v, want %v", cmd.WaitDelay, 50*time.Millisecond)
	}
}

func TestCommandContextBoundsGrandchildPipes(t *testing.T) {
	previous := CommandWaitDelay
	CommandWaitDelay = 50 * time.Millisecond
	t.Cleanup(func() { CommandWaitDelay = previous })

	dir := t.TempDir()
	script := filepath.Join(dir, "fake")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 5 &\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake command: %v", err)
	}

	var output bytes.Buffer
	cmd := CommandContext(context.Background(), script)
	cmd.Stdout = &output
	cmd.Stderr = &output

	start := time.Now()
	err := cmd.Run()
	elapsed := time.Since(start)
	if !errors.Is(err, exec.ErrWaitDelay) {
		t.Errorf("Run() error = %v, want exec.ErrWaitDelay", err)
	}
	if elapsed > 2*time.Second {
		t.Errorf("Run() took %v, want WaitDelay bound near 50ms", elapsed)
	}
}

func TestCapOutput(t *testing.T) {
	short := "short output"
	if got := CapOutput(short); got != short {
		t.Errorf("CapOutput(short) = %q, want unchanged", got)
	}

	exact := strings.Repeat("x", 4096)
	if got := CapOutput(exact); got != exact {
		t.Errorf("CapOutput(exact 4096 bytes) changed length to %d", len(got))
	}

	long := strings.Repeat("x", 4096) + "TAIL"
	got := CapOutput(long)
	if len(got) != 4096 {
		t.Errorf("len(CapOutput(long)) = %d, want 4096", len(got))
	}
	if strings.Contains(got, "TAIL") {
		t.Error("CapOutput(long) includes bytes past 4096")
	}
}
