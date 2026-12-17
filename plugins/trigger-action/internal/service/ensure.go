package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// UnitName is the systemd user unit that hosts the trigger-action engine.
const UnitName = "herdr-trigger-action-plugin.service"

// LauncherName is the stable launcher script filename written under the
// plugin state directory.
const LauncherName = "run-service.sh"

// EnsureConfig holds the paths captured by the Herdr startup hook and written
// into the launcher script.
type EnsureConfig struct {
	PluginConfigDir string
	PluginStateDir  string
	PluginRoot      string
	HerdrBinPath    string
	HerdrSocketPath string
}

// Ensure validates cfg, writes the launcher script atomically under
// PluginStateDir, and restarts the systemd user unit via run. It performs no
// existence checks on the unit or service state.
func Ensure(ctx context.Context, cfg EnsureConfig, run func(ctx context.Context, name string, args ...string) error) error {
	if err := validateEnsureConfig(cfg); err != nil {
		return err
	}
	if err := writeLauncher(cfg.PluginStateDir, launcherContent(cfg)); err != nil {
		return err
	}
	if err := run(ctx, "systemctl", "--user", "restart", UnitName); err != nil {
		return fmt.Errorf("ensure service: restart %s: %w", UnitName, err)
	}
	return nil
}

func validateEnsureConfig(cfg EnsureConfig) error {
	required := []struct {
		label string
		value string
	}{
		{"PluginConfigDir (HERDR_PLUGIN_CONFIG_DIR)", cfg.PluginConfigDir},
		{"PluginStateDir (HERDR_PLUGIN_STATE_DIR)", cfg.PluginStateDir},
		{"PluginRoot", cfg.PluginRoot},
		{"HerdrBinPath (HERDR_BIN_PATH)", cfg.HerdrBinPath},
		{"HerdrSocketPath (HERDR_SOCKET_PATH)", cfg.HerdrSocketPath},
	}
	for _, field := range required {
		if field.value == "" {
			return fmt.Errorf("ensure service: %s is required", field.label)
		}
	}
	return nil
}

func launcherContent(cfg EnsureConfig) string {
	execPath := filepath.Join(cfg.PluginRoot, "bin", "trigger-action")

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	fmt.Fprintf(&b, "export HERDR_PLUGIN_CONFIG_DIR=%s\n", shellQuote(cfg.PluginConfigDir))
	fmt.Fprintf(&b, "export HERDR_PLUGIN_STATE_DIR=%s\n", shellQuote(cfg.PluginStateDir))
	fmt.Fprintf(&b, "export HERDR_BIN_PATH=%s\n", shellQuote(cfg.HerdrBinPath))
	fmt.Fprintf(&b, "export HERDR_SOCKET_PATH=%s\n", shellQuote(cfg.HerdrSocketPath))
	fmt.Fprintf(&b, "exec %s serve\n", shellQuote(execPath))
	return b.String()
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func writeLauncher(stateDir, content string) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("ensure service: create state directory %s: %w", stateDir, err)
	}

	target := filepath.Join(stateDir, LauncherName)

	tmp, err := os.CreateTemp(stateDir, LauncherName+".tmp-*")
	if err != nil {
		return fmt.Errorf("ensure service: create launcher temp file in %s: %w", stateDir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o700); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("ensure service: chmod launcher %s: %w", tmpPath, err)
	}
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("ensure service: write launcher %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("ensure service: close launcher %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("ensure service: install launcher %s: %w", target, err)
	}
	cleanup = false
	return nil
}
