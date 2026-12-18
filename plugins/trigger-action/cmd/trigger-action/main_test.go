package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/service"
)

func TestRunRejectsMissingOrUnknownSubcommand(t *testing.T) {
	getenv := func(string) string { return "" }

	cases := []struct {
		name string
		args []string
	}{
		{name: "missing", args: nil},
		{name: "unknown", args: []string{"bogus"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := run(tc.args, getenv)
			if err == nil {
				t.Fatalf("run(%q) error = nil, want error", tc.args)
			}
			if tc.name == "missing" && !strings.Contains(err.Error(), "panel") {
				t.Errorf("run(%q) error = %q, want mention of panel in usage", tc.args, err.Error())
			}
			if tc.name == "unknown" && !strings.Contains(err.Error(), "bogus") {
				t.Errorf("run(%q) error = %q, want mention of %q", tc.args, err.Error(), "bogus")
			}
			if tc.name == "unknown" && !strings.Contains(err.Error(), "panel") {
				t.Errorf("run(%q) error = %q, want mention of panel among valid subcommands", tc.args, err.Error())
			}
		})
	}
}

func TestEnsureServiceRequiresPluginEnv(t *testing.T) {
	base := map[string]string{
		"HERDR_PLUGIN_CONFIG_DIR": t.TempDir(),
		"HERDR_PLUGIN_STATE_DIR":  t.TempDir(),
		"HERDR_PLUGIN_ROOT":       t.TempDir(),
		"HERDR_BIN_PATH":          filepath.Join(t.TempDir(), "herdr"),
		"HERDR_SOCKET_PATH":       filepath.Join(t.TempDir(), "herdr.sock"),
	}

	vars := []string{
		"HERDR_PLUGIN_CONFIG_DIR",
		"HERDR_PLUGIN_STATE_DIR",
		"HERDR_PLUGIN_ROOT",
		"HERDR_BIN_PATH",
		"HERDR_SOCKET_PATH",
	}

	for _, missing := range vars {
		t.Run(missing, func(t *testing.T) {
			for key, value := range base {
				t.Setenv(key, value)
			}
			t.Setenv(missing, "")
			t.Setenv("PATH", t.TempDir())

			err := run([]string{"ensure-service"}, os.Getenv)
			if err == nil {
				t.Fatalf("run(ensure-service) error = nil, want error for missing %s", missing)
			}
			if !strings.Contains(err.Error(), missing) {
				t.Errorf("run(ensure-service) error = %q, want mention of %q", err.Error(), missing)
			}

			launcherPath := filepath.Join(base["HERDR_PLUGIN_STATE_DIR"], service.LauncherName)
			if _, statErr := os.Stat(launcherPath); statErr == nil {
				t.Errorf("launcher %s created despite missing %s", launcherPath, missing)
			}
		})
	}
}

func TestEnsureServiceWritesLauncherAndCallsFakeSystemctl(t *testing.T) {
	configDir := t.TempDir()
	stateDir := t.TempDir()
	root := t.TempDir()
	herdrBin := filepath.Join(t.TempDir(), "herdr")
	socketPath := filepath.Join(t.TempDir(), "herdr.sock")

	fakeBinDir := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "systemctl-args.txt")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$FAKE_SYSTEMCTL_ARGS_FILE\"\n"
	scriptPath := filepath.Join(fakeBinDir, "systemctl")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake systemctl: %v", err)
	}

	t.Setenv("PATH", fakeBinDir)
	t.Setenv("FAKE_SYSTEMCTL_ARGS_FILE", argsFile)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_PLUGIN_STATE_DIR", stateDir)
	t.Setenv("HERDR_PLUGIN_ROOT", root)
	t.Setenv("HERDR_BIN_PATH", herdrBin)
	t.Setenv("HERDR_SOCKET_PATH", socketPath)

	if err := run([]string{"ensure-service"}, os.Getenv); err != nil {
		t.Fatalf("run(ensure-service) error = %v", err)
	}

	launcherPath := filepath.Join(stateDir, service.LauncherName)
	info, err := os.Stat(launcherPath)
	if err != nil {
		t.Fatalf("stat launcher %s: %v", launcherPath, err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("launcher mode = %o, want 0700", info.Mode().Perm())
	}

	log, err := os.ReadFile(launcherPath)
	if err != nil {
		t.Fatalf("read launcher %s: %v", launcherPath, err)
	}
	wantExec := "exec '" + filepath.Join(root, "bin", "trigger-action") + "' serve"
	if !strings.Contains(string(log), wantExec) {
		t.Errorf("launcher content missing %q:\n%s", wantExec, log)
	}

	argsData, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read fake systemctl args %s: %v", argsFile, err)
	}
	gotArgs := strings.Split(strings.TrimSpace(string(argsData)), "\n")
	wantArgs := []string{"--user", "restart", service.UnitName}
	if len(gotArgs) != len(wantArgs) {
		t.Fatalf("systemctl args = %q, want %q", gotArgs, wantArgs)
	}
	for i := range wantArgs {
		if gotArgs[i] != wantArgs[i] {
			t.Errorf("systemctl args[%d] = %q, want %q", i, gotArgs[i], wantArgs[i])
		}
	}
}

func TestServeRequiresConfigAndStateAndSocket(t *testing.T) {
	base := map[string]string{
		"HERDR_PLUGIN_CONFIG_DIR": t.TempDir(),
		"HERDR_PLUGIN_STATE_DIR":  t.TempDir(),
		"HERDR_SOCKET_PATH":       filepath.Join(t.TempDir(), "herdr.sock"),
	}

	vars := []string{
		"HERDR_PLUGIN_CONFIG_DIR",
		"HERDR_PLUGIN_STATE_DIR",
		"HERDR_SOCKET_PATH",
	}

	for _, missing := range vars {
		t.Run(missing, func(t *testing.T) {
			for key, value := range base {
				t.Setenv(key, value)
			}
			t.Setenv(missing, "")

			err := run([]string{"serve"}, os.Getenv)
			if err == nil {
				t.Fatalf("run(serve) error = nil, want error for missing %s", missing)
			}
			if !strings.Contains(err.Error(), missing) {
				t.Errorf("run(serve) error = %q, want mention of %q", err.Error(), missing)
			}
		})
	}
}

func TestServeRejectsInvalidConfig(t *testing.T) {
	configDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, "config.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatalf("write config.json: %v", err)
	}

	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_PLUGIN_STATE_DIR", t.TempDir())
	t.Setenv("HERDR_SOCKET_PATH", filepath.Join(t.TempDir(), "herdr.sock"))

	err := run([]string{"serve"}, os.Getenv)
	if err == nil {
		t.Fatal("run(serve) error = nil, want error for invalid config")
	}
	if !strings.Contains(err.Error(), "config") {
		t.Errorf("run(serve) error = %q, want mention of config", err.Error())
	}
}
