package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recordedRun struct {
	name string
	args []string
}

func TestEnsureWritesLauncherAndRestartsUnit(t *testing.T) {
	configDir := filepath.Join(t.TempDir(), "config")
	stateDir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatalf("create config dir: %v", err)
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatalf("create state dir: %v", err)
	}
	root := t.TempDir()
	herdrBin := filepath.Join(t.TempDir(), "herdr")
	socketPath := filepath.Join(t.TempDir(), "herdr.sock")

	cfg := EnsureConfig{
		PluginConfigDir: configDir,
		PluginStateDir:  stateDir,
		PluginRoot:      root,
		HerdrBinPath:    herdrBin,
		HerdrSocketPath: socketPath,
	}

	var calls []recordedRun
	run := func(ctx context.Context, name string, args ...string) error {
		calls = append(calls, recordedRun{name: name, args: append([]string(nil), args...)})
		return nil
	}

	if err := Ensure(context.Background(), cfg, run); err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}

	launcherPath := filepath.Join(stateDir, LauncherName)
	info, err := os.Stat(launcherPath)
	if err != nil {
		t.Fatalf("stat launcher: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("launcher mode = %o, want 0700", info.Mode().Perm())
	}

	data, err := os.ReadFile(launcherPath)
	if err != nil {
		t.Fatalf("read launcher: %v", err)
	}
	content := string(data)
	for _, want := range []string{
		"export HERDR_PLUGIN_CONFIG_DIR='" + configDir + "'",
		"export HERDR_PLUGIN_STATE_DIR='" + stateDir + "'",
		"export HERDR_BIN_PATH='" + herdrBin + "'",
		"export HERDR_SOCKET_PATH='" + socketPath + "'",
		"exec '" + filepath.Join(root, "bin", "trigger-action") + "' serve",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("launcher content missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "HERDR_ENV") {
		t.Errorf("launcher content must not export HERDR_ENV:\n%s", content)
	}

	if len(calls) != 1 {
		t.Fatalf("run called %d times, want 1", len(calls))
	}
	if calls[0].name != "systemctl" {
		t.Errorf("run name = %q, want %q", calls[0].name, "systemctl")
	}
	wantArgs := []string{"--user", "restart", UnitName}
	if len(calls[0].args) != len(wantArgs) {
		t.Fatalf("run args = %q, want %q", calls[0].args, wantArgs)
	}
	for i := range wantArgs {
		if calls[0].args[i] != wantArgs[i] {
			t.Errorf("run args[%d] = %q, want %q", i, calls[0].args[i], wantArgs[i])
		}
	}

	entries, err := os.ReadDir(stateDir)
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != LauncherName {
		t.Errorf("state dir entries = %v, want only %q", entries, LauncherName)
	}
}

func TestEnsureCreatesMissingStateDirectory(t *testing.T) {
	configDir := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatalf("create config dir: %v", err)
	}
	stateDir := filepath.Join(t.TempDir(), "missing", "state")

	cfg := EnsureConfig{
		PluginConfigDir: configDir,
		PluginStateDir:  stateDir,
		PluginRoot:      t.TempDir(),
		HerdrBinPath:    filepath.Join(t.TempDir(), "herdr"),
		HerdrSocketPath: filepath.Join(t.TempDir(), "herdr.sock"),
	}

	run := func(ctx context.Context, name string, args ...string) error { return nil }
	if err := Ensure(context.Background(), cfg, run); err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}

	info, err := os.Stat(stateDir)
	if err != nil {
		t.Fatalf("stat state dir: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("state dir is not a directory")
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("state dir mode = %o, want 0700", info.Mode().Perm())
	}

	launcherInfo, err := os.Stat(filepath.Join(stateDir, LauncherName))
	if err != nil {
		t.Fatalf("stat launcher: %v", err)
	}
	if launcherInfo.Mode().Perm() != 0o700 {
		t.Errorf("launcher mode = %o, want 0700", launcherInfo.Mode().Perm())
	}
}

func TestEnsureQuotesPathsWithSingleQuotes(t *testing.T) {
	configDir := filepath.Join(t.TempDir(), "it's config")
	stateDir := filepath.Join(t.TempDir(), "state's dir")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatalf("create config dir: %v", err)
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatalf("create state dir: %v", err)
	}

	cfg := EnsureConfig{
		PluginConfigDir: configDir,
		PluginStateDir:  stateDir,
		PluginRoot:      filepath.Join(t.TempDir(), "plugin's root"),
		HerdrBinPath:    filepath.Join(t.TempDir(), "herdr'bin"),
		HerdrSocketPath: filepath.Join(t.TempDir(), "herdr's.sock"),
	}

	run := func(ctx context.Context, name string, args ...string) error { return nil }
	if err := Ensure(context.Background(), cfg, run); err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(stateDir, LauncherName))
	if err != nil {
		t.Fatalf("read launcher: %v", err)
	}
	content := string(data)
	wantConfig := "export HERDR_PLUGIN_CONFIG_DIR='" + strings.ReplaceAll(configDir, "'", `'\''`) + "'"
	if !strings.Contains(content, wantConfig) {
		t.Errorf("launcher content missing %q:\n%s", wantConfig, content)
	}
	if !strings.Contains(content, `'\''`) {
		t.Errorf("launcher content missing single-quote escape sequence:\n%s", content)
	}
	wantExec := "exec '" + strings.ReplaceAll(filepath.Join(cfg.PluginRoot, "bin", "trigger-action"), "'", `'\''`) + "' serve"
	if !strings.Contains(content, wantExec) {
		t.Errorf("launcher content missing %q:\n%s", wantExec, content)
	}
}

func TestEnsureRejectsMissingEnvValues(t *testing.T) {
	base := EnsureConfig{
		PluginConfigDir: "/tmp/config",
		PluginStateDir:  "/tmp/state",
		PluginRoot:      "/tmp/root",
		HerdrBinPath:    "/tmp/herdr",
		HerdrSocketPath: "/tmp/herdr.sock",
	}

	cases := []struct {
		name    string
		mutate  func(*EnsureConfig)
		wantSub string
	}{
		{
			name:    "config dir",
			mutate:  func(c *EnsureConfig) { c.PluginConfigDir = "" },
			wantSub: "HERDR_PLUGIN_CONFIG_DIR",
		},
		{
			name:    "state dir",
			mutate:  func(c *EnsureConfig) { c.PluginStateDir = "" },
			wantSub: "HERDR_PLUGIN_STATE_DIR",
		},
		{
			name:    "plugin root",
			mutate:  func(c *EnsureConfig) { c.PluginRoot = "" },
			wantSub: "PluginRoot",
		},
		{
			name:    "herdr bin",
			mutate:  func(c *EnsureConfig) { c.HerdrBinPath = "" },
			wantSub: "HERDR_BIN_PATH",
		},
		{
			name:    "herdr socket",
			mutate:  func(c *EnsureConfig) { c.HerdrSocketPath = "" },
			wantSub: "HERDR_SOCKET_PATH",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			tc.mutate(&cfg)
			called := false
			run := func(ctx context.Context, name string, args ...string) error {
				called = true
				return nil
			}
			err := Ensure(context.Background(), cfg, run)
			if err == nil {
				t.Fatalf("Ensure() error = nil, want error for missing %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("Ensure() error = %q, want mention of %q", err.Error(), tc.wantSub)
			}
			if called {
				t.Errorf("run was called despite invalid config")
			}
		})
	}
}

func TestEnsurePropagatesSystemctlFailure(t *testing.T) {
	stateDir := t.TempDir()
	cfg := EnsureConfig{
		PluginConfigDir: t.TempDir(),
		PluginStateDir:  stateDir,
		PluginRoot:      t.TempDir(),
		HerdrBinPath:    filepath.Join(t.TempDir(), "herdr"),
		HerdrSocketPath: filepath.Join(t.TempDir(), "herdr.sock"),
	}
	sentinel := errors.New("systemctl failed")
	run := func(ctx context.Context, name string, args ...string) error {
		return sentinel
	}

	err := Ensure(context.Background(), cfg, run)
	if err == nil {
		t.Fatal("Ensure() error = nil, want error")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("Ensure() error = %v, want wrapped %v", err, sentinel)
	}

	if _, statErr := os.Stat(filepath.Join(stateDir, LauncherName)); statErr != nil {
		t.Errorf("launcher not written before systemctl call: %v", statErr)
	}
}
