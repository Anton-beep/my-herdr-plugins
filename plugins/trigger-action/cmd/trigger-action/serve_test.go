package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/service"
	"github.com/Anton-beep/my-herdr-plugins/shared/executil"
)

func writeServeTestEnv(t *testing.T, listenAddr string) func(string) string {
	t.Helper()

	configDir := t.TempDir()
	stateDir := t.TempDir()
	socketPath := filepath.Join(t.TempDir(), "herdr.sock")
	cwd := t.TempDir()
	herdrBin := filepath.Join(t.TempDir(), "herdr")

	promptsDir := filepath.Join(configDir, "prompts")
	if err := os.MkdirAll(promptsDir, 0o700); err != nil {
		t.Fatalf("create prompts dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(promptsDir, "investigate.md"), []byte("Investigate {{ .labels.alertname }}"), 0o600); err != nil {
		t.Fatalf("write prompt: %v", err)
	}

	cfg := map[string]any{
		"listen_addr": listenAddr,
		"grafana":     map[string]any{"hmac_secret": "test-secret"},
		"routes": []map[string]any{
			{
				"action": "spawn_agent",
				"params": map[string]string{
					"workspace":   "infra",
					"cwd":         cwd,
					"agent_kind":  "pi",
					"prompt_file": "investigate.md",
				},
			},
		},
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.json"), data, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	env := map[string]string{
		"HERDR_PLUGIN_CONFIG_DIR": configDir,
		"HERDR_PLUGIN_STATE_DIR":  stateDir,
		"HERDR_SOCKET_PATH":       socketPath,
		"HERDR_BIN_PATH":          herdrBin,
	}
	return func(name string) string { return env[name] }
}

func freeTCPAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for free port: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
	return addr
}

func waitForTCPListener(t *testing.T, addr string, done <-chan error) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("runServeContext() returned before listener was ready: %v", err)
		default:
		}
		conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for listener on %s", addr)
}

func TestCoordinateServeReturnsNilForCleanShutdown(t *testing.T) {
	t.Run("watchdog herdr gone", func(t *testing.T) {
		runCtx, cancelRun := context.WithCancel(context.Background())
		defer cancelRun()
		triggerStopped := make(chan struct{})
		err := coordinateServe(runCtx, cancelRun, func() {},
			func(ctx context.Context) error {
				<-ctx.Done()
				close(triggerStopped)
				return nil
			},
			func(ctx context.Context) error {
				return fmt.Errorf("herdr gone: %w", service.ErrHerdrGone)
			},
		)
		if err != nil {
			t.Fatalf("coordinateServe() error = %v, want nil", err)
		}
		select {
		case <-triggerStopped:
		default:
			t.Error("triggerRun was not canceled before coordinateServe returned")
		}
	})

	t.Run("trigger returns nil", func(t *testing.T) {
		runCtx, cancelRun := context.WithCancel(context.Background())
		defer cancelRun()
		watchdogStopped := make(chan struct{})
		err := coordinateServe(runCtx, cancelRun, func() {},
			func(ctx context.Context) error {
				return nil
			},
			func(ctx context.Context) error {
				<-ctx.Done()
				close(watchdogStopped)
				return ctx.Err()
			},
		)
		if err != nil {
			t.Fatalf("coordinateServe() error = %v, want nil", err)
		}
		select {
		case <-watchdogStopped:
		default:
			t.Error("watchdogRun was not canceled before coordinateServe returned")
		}
	})

	t.Run("parent context canceled", func(t *testing.T) {
		parent, cancelParent := context.WithCancel(context.Background())
		defer cancelParent()
		runCtx, cancelRun := context.WithCancel(parent)
		defer cancelRun()
		started := make(chan struct{}, 2)
		done := make(chan error, 1)
		go func() {
			done <- coordinateServe(runCtx, cancelRun, func() {},
				func(ctx context.Context) error {
					started <- struct{}{}
					<-ctx.Done()
					return nil
				},
				func(ctx context.Context) error {
					started <- struct{}{}
					<-ctx.Done()
					return ctx.Err()
				},
			)
		}()

		<-started
		<-started
		cancelParent()

		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("coordinateServe() error = %v, want nil", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("coordinateServe() did not return after parent cancellation")
		}
	})
}

func TestCoordinateServeTriggerErrorReturnsError(t *testing.T) {
	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	sentinel := errors.New("listen failed")
	watchdogStopped := make(chan struct{})
	err := coordinateServe(runCtx, cancelRun, func() {},
		func(ctx context.Context) error {
			return sentinel
		},
		func(ctx context.Context) error {
			<-ctx.Done()
			close(watchdogStopped)
			return ctx.Err()
		},
	)
	if !errors.Is(err, sentinel) {
		t.Fatalf("coordinateServe() error = %v, want %v", err, sentinel)
	}
	select {
	case <-watchdogStopped:
	default:
		t.Error("watchdogRun was not canceled before coordinateServe returned")
	}
}

func TestCoordinateServeUnexpectedWatchdogErrorReturnsError(t *testing.T) {
	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	sentinel := errors.New("watchdog boom")
	err := coordinateServe(runCtx, cancelRun, func() {},
		func(ctx context.Context) error {
			<-ctx.Done()
			return nil
		},
		func(ctx context.Context) error {
			return sentinel
		},
	)
	if err == nil {
		t.Fatal("coordinateServe() error = nil, want error")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("coordinateServe() error = %v, want %v", err, sentinel)
	}
	if !strings.Contains(err.Error(), "watchdog") {
		t.Errorf("coordinateServe() error = %q, want mention of watchdog", err)
	}
}

func TestCoordinateServeCancelsActionsAfterComponentsStop(t *testing.T) {
	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	var returned atomic.Int32
	var actionCancelCalls atomic.Int32
	var actionCancelAfter atomic.Int32
	cancelActions := func() {
		actionCancelCalls.Add(1)
		actionCancelAfter.Store(returned.Load())
	}

	err := coordinateServe(runCtx, cancelRun, cancelActions,
		func(ctx context.Context) error {
			<-ctx.Done()
			returned.Add(1)
			return nil
		},
		func(ctx context.Context) error {
			returned.Add(1)
			return fmt.Errorf("herdr gone: %w", service.ErrHerdrGone)
		},
	)
	if err != nil {
		t.Fatalf("coordinateServe() error = %v, want nil", err)
	}
	if got := actionCancelCalls.Load(); got != 1 {
		t.Errorf("cancelActions calls = %d, want 1", got)
	}
	if got := actionCancelAfter.Load(); got != 2 {
		t.Errorf("cancelActions observed %d returned components, want 2", got)
	}
}

func TestRunServeListenErrorReturnsError(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen on temp address: %v", err)
	}
	defer func() { _ = listener.Close() }()
	addr := listener.Addr().String()

	getenv := writeServeTestEnv(t, addr)
	done := make(chan error, 1)
	go func() {
		done <- runServeContext(context.Background(), getenv)
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("runServeContext() error = nil, want listen error")
		}
		if !strings.Contains(err.Error(), addr) {
			t.Errorf("runServeContext() error = %q, want mention of %q", err, addr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runServeContext() did not return after listen error")
	}
}

func TestRunServeContextCancelReturnsNil(t *testing.T) {
	addr := freeTCPAddr(t)
	getenv := writeServeTestEnv(t, addr)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runServeContext(ctx, getenv)
	}()

	waitForTCPListener(t, addr, done)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runServeContext() after cancel error = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runServeContext() did not return after context cancellation")
	}
}

func TestRunCommandWaitDelayBoundsGrandchildPipes(t *testing.T) {
	previous := executil.CommandWaitDelay
	executil.CommandWaitDelay = 50 * time.Millisecond
	t.Cleanup(func() { executil.CommandWaitDelay = previous })

	dir := t.TempDir()
	script := filepath.Join(dir, "systemctl")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 5 &\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake command: %v", err)
	}

	start := time.Now()
	err := runCommand(context.Background(), script)
	elapsed := time.Since(start)
	if !errors.Is(err, exec.ErrWaitDelay) {
		t.Errorf("runCommand() error = %v, want exec.ErrWaitDelay", err)
	}
	if elapsed > 2*time.Second {
		t.Errorf("runCommand() took %v, want WaitDelay bound near 50ms", elapsed)
	}
}
