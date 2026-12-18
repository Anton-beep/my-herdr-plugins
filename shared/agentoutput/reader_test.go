package agentoutput

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func writeFakeHerdr(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "herdr")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("write fake herdr: %v", err)
	}
	return path
}

func TestReadRunsHerdrAgentReadAndReturnsOutput(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "args.log")
	bin := writeFakeHerdr(t, fmt.Sprintf(`
printf '%%s\n' "$@" > %s
printf '  final report line 1\nline 2\n'
`, shellQuote(logPath)))

	reader := &Reader{Bin: bin}
	output, err := reader.Read(context.Background(), " pane-1 ", 200)
	if err != nil {
		t.Fatalf("Read() error = %v, want nil", err)
	}
	wantOutput := "  final report line 1\nline 2\n"
	if output != wantOutput {
		t.Errorf("Read() output = %q, want %q", output, wantOutput)
	}

	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read args log: %v", err)
	}
	wantArgs := "agent\nread\npane-1\n--source\nrecent-unwrapped\n--lines\n200\n--format\ntext\n"
	if string(logged) != wantArgs {
		t.Errorf("herdr args = %q, want %q", string(logged), wantArgs)
	}
}

func TestNewReaderDefaultsToHerdrAndTrims(t *testing.T) {
	if got := NewReader("").Bin; got != "herdr" {
		t.Errorf(`NewReader("").Bin = %q, want %q`, got, "herdr")
	}
	if got := NewReader("  /custom/herdr  ").Bin; got != "/custom/herdr" {
		t.Errorf(`NewReader(bin).Bin = %q, want %q`, got, "/custom/herdr")
	}
}

func TestReadRejectsMissingPaneIDAndNonPositiveLines(t *testing.T) {
	reader := &Reader{Bin: "herdr-does-not-exist"}
	cases := []struct {
		name       string
		paneID     string
		lines      int
		wantSubstr string
	}{
		{name: "empty pane id", paneID: "", lines: 200, wantSubstr: "pane_id"},
		{name: "whitespace pane id", paneID: "   ", lines: 200, wantSubstr: "pane_id"},
		{name: "zero lines", paneID: "pane-1", lines: 0, wantSubstr: "lines"},
		{name: "negative lines", paneID: "pane-1", lines: -1, wantSubstr: "lines"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := reader.Read(context.Background(), tc.paneID, tc.lines)
			if err == nil {
				t.Fatal("Read() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("Read() error = %q, want substring %q", err, tc.wantSubstr)
			}
		})
	}
}

func TestReadReportsCommandErrorAndFallsBackToStdout(t *testing.T) {
	t.Run("stderr", func(t *testing.T) {
		bin := writeFakeHerdr(t, `printf 'permission denied\n' >&2
exit 3`)
		reader := &Reader{Bin: bin}
		_, err := reader.Read(context.Background(), "pane-1", 20)
		if err == nil {
			t.Fatal("Read() error = nil, want error")
		}
		if !strings.Contains(err.Error(), "herdr agent read") || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("Read() error = %q, want herdr agent read and stderr", err)
		}
	})

	t.Run("stdout fallback", func(t *testing.T) {
		bin := writeFakeHerdr(t, `printf '{"error":{"code":"agent_not_found"}}\n'
exit 1`)
		reader := &Reader{Bin: bin}
		_, err := reader.Read(context.Background(), "pane-1", 20)
		if err == nil {
			t.Fatal("Read() error = nil, want error")
		}
		if !strings.Contains(err.Error(), "agent_not_found") {
			t.Errorf("Read() error = %q, want stdout error detail", err)
		}
	})
}

func TestReadPropagatesCancelledContext(t *testing.T) {
	bin := writeFakeHerdr(t, `printf 'should not run\n'`)
	reader := &Reader{Bin: bin}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := reader.Read(ctx, "pane-1", 20)
	if err == nil {
		t.Fatal("Read() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("Read() error = %q, want context canceled", err)
	}
}
