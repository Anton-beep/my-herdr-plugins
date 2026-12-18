package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/service"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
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
				"match":  map[string]string{"labels.alertname": "High CPU"},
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

func discardLogger() *log.Logger {
	return log.New(io.Discard, "", 0)
}

func hmacSHA256Hex(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func waitForSnapshot(t *testing.T, path string, desc string, cond func(snapshot.Snapshot) bool) snapshot.Snapshot {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		snap, err := snapshot.ReadFile(path)
		if err == nil && cond(snap) {
			return snap
		}
		lastErr = err
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s (last error: %v)", desc, lastErr)
	return snapshot.Snapshot{}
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
			time.Sleep(10 * time.Millisecond)
			conn, err = net.DialTimeout("tcp", addr, 50*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				return
			}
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
		done <- runServeContextWithLogger(context.Background(), getenv, discardLogger())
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
		done <- runServeContextWithLogger(ctx, getenv, discardLogger())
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

func TestRunServeContextWritesSnapshotAndRecordOutcomes(t *testing.T) {
	addr := freeTCPAddr(t)
	getenv := writeServeTestEnv(t, addr)
	snapshotPath := filepath.Join(getenv("HERDR_PLUGIN_STATE_DIR"), "runtime_state.json")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runServeContextWithLogger(ctx, getenv, discardLogger())
	}()

	waitForTCPListener(t, addr, done)
	snap := waitForSnapshot(t, snapshotPath, "initial runtime snapshot", func(snapshot.Snapshot) bool {
		return true
	})
	if snap.Version != snapshot.Version {
		t.Errorf("snapshot version = %d, want %d", snap.Version, snapshot.Version)
	}
	if len(snap.Triggers) != 1 {
		t.Fatalf("len(trigger) = %d, want 1", len(snap.Triggers))
	}
	trig := snap.Triggers[0]
	if trig.ID != "grafana" {
		t.Errorf("trigger ID = %q, want %q", trig.ID, "grafana")
	}
	if trig.Name != "Grafana webhook" {
		t.Errorf("trigger Name = %q, want %q", trig.Name, "Grafana webhook")
	}
	if trig.Kind != "webhook" {
		t.Errorf("trigger Kind = %q, want %q", trig.Kind, "webhook")
	}
	wantEndpoint := "http://" + addr + "/webhooks/grafana"
	if trig.Endpoint != wantEndpoint {
		t.Errorf("trigger Endpoint = %q, want %q", trig.Endpoint, wantEndpoint)
	}
	if len(snap.Routes) != 1 {
		t.Fatalf("len(routes) = %d, want 1", len(snap.Routes))
	}
	route := snap.Routes[0]
	if len(route.Match) != 1 || route.Match["labels.alertname"] != "High CPU" {
		t.Errorf("route Match = %#v, want labels.alertname=High CPU", route.Match)
	}
	if route.Action != "spawn_agent" {
		t.Errorf("route Action = %q, want %q", route.Action, "spawn_agent")
	}
	var params map[string]string
	if err := json.Unmarshal(route.Params, &params); err != nil {
		t.Fatalf("json.Unmarshal(route.Params) error = %v", err)
	}
	if params["workspace"] != "infra" || params["prompt_file"] != "investigate.md" {
		t.Errorf("route Params = %#v, want workspace=infra and prompt_file=investigate.md", params)
	}
	if len(snap.RecentEvents) != 0 {
		t.Errorf("len(recent_events) = %d, want 0", len(snap.RecentEvents))
	}

	body := []byte(`{"status":"firing","alerts":[{"status":"firing","fingerprint":"fp-other","startsAt":"2026-01-02T03:04:05Z","labels":{"alertname":"Other"}}]}`)
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/webhooks/grafana", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("http.NewRequest() error = %v", err)
	}
	req.Header.Set("X-Grafana-Alerting-Signature", hmacSHA256Hex("test-secret", body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("webhook request error = %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("close response body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webhook status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	snap = waitForSnapshot(t, snapshotPath, "recent event outcome", func(s snapshot.Snapshot) bool {
		return len(s.RecentEvents) >= 1
	})
	if len(snap.RecentEvents) != 1 {
		t.Fatalf("len(recent_events) = %d, want 1", len(snap.RecentEvents))
	}
	ev := snap.RecentEvents[0]
	if ev.Outcome != engine.OutcomeUnmatched {
		t.Errorf("event Outcome = %q, want %q", ev.Outcome, engine.OutcomeUnmatched)
	}
	if ev.TriggerID != "grafana" {
		t.Errorf("event TriggerID = %q, want %q", ev.TriggerID, "grafana")
	}
	if ev.Source != "grafana" {
		t.Errorf("event Source = %q, want %q", ev.Source, "grafana")
	}
	if ev.Kind != "alert.firing" {
		t.Errorf("event Kind = %q, want %q", ev.Kind, "alert.firing")
	}
	if ev.EventID != "fp-other:2026-01-02T03:04:05Z" {
		t.Errorf("event EventID = %q, want %q", ev.EventID, "fp-other:2026-01-02T03:04:05Z")
	}
	if ev.Route != nil {
		t.Errorf("event Route = %v, want nil", *ev.Route)
	}
	if ev.Action != "" {
		t.Errorf("event Action = %q, want empty", ev.Action)
	}
	if snap.Triggers[0].LastTriggeredAt == nil {
		t.Error("trigger LastTriggeredAt = nil, want non-nil")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runServeContextWithLogger() after cancel error = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runServeContextWithLogger() did not return after context cancellation")
	}
}

func TestRunServeContextIgnoreRoutesSkipSpawnAgent(t *testing.T) {
	addr := freeTCPAddr(t)
	configDir := t.TempDir()
	stateDir := t.TempDir()
	socketPath := filepath.Join(t.TempDir(), "herdr.sock")
	cwd := t.TempDir()
	herdrBin := filepath.Join(t.TempDir(), "herdr-must-not-run")

	promptsDir := filepath.Join(configDir, "prompts")
	if err := os.MkdirAll(promptsDir, 0o700); err != nil {
		t.Fatalf("create prompts dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(promptsDir, "investigate.md"), []byte("Investigate {{ .labels.alertname }}"), 0o600); err != nil {
		t.Fatalf("write prompt: %v", err)
	}

	routes := []map[string]any{
		{
			"match":  map[string]string{"labels.alertname": "One account reached 50 SSH/RTSP destinations in 1h"},
			"action": "ignore",
		},
		{
			"match":  map[string]string{"labels.alertname": "One account reached 200 SSH/RTSP destinations in 1h"},
			"action": "ignore",
		},
		{
			"match":  map[string]string{},
			"action": "spawn_agent",
			"params": map[string]string{
				"workspace":   "infra",
				"cwd":         cwd,
				"agent_kind":  "pi",
				"prompt_file": "investigate.md",
			},
		},
	}
	cfg := map[string]any{
		"listen_addr": addr,
		"grafana":     map[string]any{"hmac_secret": "test-secret"},
		"routes":      routes,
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
	getenv := func(name string) string { return env[name] }
	snapshotPath := filepath.Join(stateDir, "runtime_state.json")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runServeContextWithLogger(ctx, getenv, discardLogger())
	}()

	waitForTCPListener(t, addr, done)
	select {
	case err := <-done:
		t.Fatalf("runServeContextWithLogger() returned before snapshot: %v", err)
	default:
	}
	waitForSnapshot(t, snapshotPath, "initial runtime snapshot", func(snapshot.Snapshot) bool { return true })

	body := []byte(`{"status":"firing","alerts":[{"status":"firing","fingerprint":"fp-warn","startsAt":"2026-01-02T03:04:05Z","labels":{"alertname":"One account reached 50 SSH/RTSP destinations in 1h"}},{"status":"firing","fingerprint":"fp-crit","startsAt":"2026-01-02T03:04:05Z","labels":{"alertname":"One account reached 200 SSH/RTSP destinations in 1h"}}]}`)
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/webhooks/grafana", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("http.NewRequest() error = %v", err)
	}
	req.Header.Set("X-Grafana-Alerting-Signature", hmacSHA256Hex("test-secret", body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("webhook request error = %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("close response body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webhook status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	snap := waitForSnapshot(t, snapshotPath, "ignored alert outcomes", func(s snapshot.Snapshot) bool {
		return len(s.RecentEvents) >= 2
	})
	wantEvents := map[string]int{
		"fp-warn:2026-01-02T03:04:05Z": 0,
		"fp-crit:2026-01-02T03:04:05Z": 1,
	}
	for _, ev := range snap.RecentEvents {
		wantRoute, ok := wantEvents[ev.EventID]
		if !ok {
			t.Fatalf("unexpected recent event id %q", ev.EventID)
		}
		if ev.Outcome != engine.OutcomeSucceeded {
			t.Errorf("event %q Outcome = %q, want %q", ev.EventID, ev.Outcome, engine.OutcomeSucceeded)
		}
		if ev.Action != "ignore" {
			t.Errorf("event %q Action = %q, want %q", ev.EventID, ev.Action, "ignore")
		}
		if ev.Route == nil || *ev.Route != wantRoute {
			t.Errorf("event %q Route = %v, want %d", ev.EventID, ev.Route, wantRoute)
		}
		if ev.Error != "" {
			t.Errorf("event %q Error = %q, want empty", ev.EventID, ev.Error)
		}
		delete(wantEvents, ev.EventID)
	}
	if len(wantEvents) != 0 {
		t.Errorf("missing recent events: %#v", wantEvents)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runServeContextWithLogger() error = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runServeContextWithLogger() did not return after context cancellation")
	}
}

func TestRunServeContextSnapshotWriteFailureDoesNotFailStartup(t *testing.T) {
	addr := freeTCPAddr(t)
	getenv := writeServeTestEnv(t, addr)
	snapshotPath := filepath.Join(getenv("HERDR_PLUGIN_STATE_DIR"), "runtime_state.json")
	if err := os.Mkdir(snapshotPath, 0o700); err != nil {
		t.Fatalf("Mkdir(%s) error = %v", snapshotPath, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runServeContextWithLogger(ctx, getenv, discardLogger())
	}()

	waitForTCPListener(t, addr, done)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runServeContextWithLogger() after cancel error = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runServeContextWithLogger() did not return after context cancellation")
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
