package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action/spawnagent"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/dedupe"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/engine"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/grafana"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/herdr"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/prompt"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/router"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/service"
)

const (
	ensureServiceTimeout  = 15 * time.Second
	maxCommandOutputBytes = 4096
)

// commandWaitDelay bounds how long external commands wait for stdout/stderr
// pipes held open by grandchildren after the process exits or its context ends.
var commandWaitDelay = 5 * time.Second

func main() {
	log.SetFlags(0)
	log.SetPrefix("trigger-action: ")
	if err := run(os.Args[1:], os.Getenv); err != nil {
		log.Fatal(err)
	}
}

func run(args []string, getenv func(string) string) error {
	if getenv == nil {
		getenv = os.Getenv
	}
	if len(args) == 0 {
		return errors.New("usage: trigger-action <serve|ensure-service>")
	}

	switch args[0] {
	case "serve":
		if len(args) > 1 {
			return fmt.Errorf("serve: unexpected arguments: %q", args[1:])
		}
		return runServe(getenv)
	case "ensure-service":
		if len(args) > 1 {
			return fmt.Errorf("ensure-service: unexpected arguments: %q", args[1:])
		}
		return runEnsureService(getenv)
	default:
		return fmt.Errorf("unknown subcommand %q (want serve or ensure-service)", args[0])
	}
}

func requireEnv(getenv func(string) string, name string) (string, error) {
	value := getenv(name)
	if value == "" {
		return "", fmt.Errorf("missing required environment variable %s", name)
	}
	return value, nil
}

func runEnsureService(getenv func(string) string) error {
	configDir, err := requireEnv(getenv, "HERDR_PLUGIN_CONFIG_DIR")
	if err != nil {
		return fmt.Errorf("ensure-service: %w", err)
	}
	stateDir, err := requireEnv(getenv, "HERDR_PLUGIN_STATE_DIR")
	if err != nil {
		return fmt.Errorf("ensure-service: %w", err)
	}
	root, err := requireEnv(getenv, "HERDR_PLUGIN_ROOT")
	if err != nil {
		return fmt.Errorf("ensure-service: %w", err)
	}
	herdrBin, err := requireEnv(getenv, "HERDR_BIN_PATH")
	if err != nil {
		return fmt.Errorf("ensure-service: %w", err)
	}
	socketPath, err := requireEnv(getenv, "HERDR_SOCKET_PATH")
	if err != nil {
		return fmt.Errorf("ensure-service: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), ensureServiceTimeout)
	defer cancel()

	cfg := service.EnsureConfig{
		PluginConfigDir: configDir,
		PluginStateDir:  stateDir,
		PluginRoot:      root,
		HerdrBinPath:    herdrBin,
		HerdrSocketPath: socketPath,
	}
	return service.Ensure(ctx, cfg, runCommand)
}

func runCommand(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = commandWaitDelay
	output, err := cmd.CombinedOutput()
	if err != nil {
		trimmed := strings.TrimSpace(string(output))
		if trimmed != "" {
			return fmt.Errorf("%w: %s", err, capOutput(trimmed))
		}
		return err
	}
	return nil
}

func capOutput(output string) string {
	if len(output) > maxCommandOutputBytes {
		return output[:maxCommandOutputBytes]
	}
	return output
}

func runServe(getenv func(string) string) error {
	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	return runServeContext(signalCtx, getenv)
}

// runServeContext runs the service until parent is canceled or the trigger or
// watchdog stops.
func runServeContext(parent context.Context, getenv func(string) string) error {
	configDir, err := requireEnv(getenv, "HERDR_PLUGIN_CONFIG_DIR")
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	stateDir, err := requireEnv(getenv, "HERDR_PLUGIN_STATE_DIR")
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	socketPath, err := requireEnv(getenv, "HERDR_SOCKET_PATH")
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	herdrBin := getenv("HERDR_BIN_PATH")
	if herdrBin == "" {
		herdrBin = "herdr"
	}

	cfg, err := config.Load(filepath.Join(configDir, "config.json"))
	if err != nil {
		return err
	}

	prompts := prompt.NewStore(filepath.Join(configDir, "prompts"))
	client := herdr.NewClient(herdrBin)
	spawnAction := spawnagent.New(client, prompts)
	registry := action.NewRegistry(spawnAction)

	route, err := router.New(cfg.Routes, registry)
	if err != nil {
		return err
	}

	store, err := dedupe.Open(filepath.Join(stateDir, "grafana_dedupe.json"))
	if err != nil {
		return err
	}

	logger := log.Default()

	actionBaseCtx, cancelActions := context.WithCancel(context.Background())
	defer cancelActions()

	runCtx, cancelRun := context.WithCancel(parent)
	defer cancelRun()

	eng := engine.New(route, registry, store, actionBaseCtx, logger)
	trig := grafana.NewTrigger(cfg, logger)
	watchdog := service.Watchdog{SocketPath: socketPath}

	return coordinateServe(runCtx, cancelRun, cancelActions,
		func(ctx context.Context) error { return trig.Run(ctx, eng.HandleEvents) },
		func(ctx context.Context) error { return watchdog.Run(ctx) },
	)
}

// coordinateServe runs triggerRun and watchdogRun under runCtx until either
// returns, cancels the other, waits for it, and then cancels action execution.
// Watchdog ErrHerdrGone and context cancellation shut down cleanly; trigger
// errors take precedence and unexpected watchdog errors are wrapped.
func coordinateServe(runCtx context.Context, cancelRun, cancelActions context.CancelFunc, triggerRun, watchdogRun func(context.Context) error) error {
	triggerErrCh := make(chan error, 1)
	go func() {
		triggerErrCh <- triggerRun(runCtx)
	}()

	watchdogErrCh := make(chan error, 1)
	go func() {
		watchdogErrCh <- watchdogRun(runCtx)
	}()

	var triggerErr, watchdogErr error
	select {
	case triggerErr = <-triggerErrCh:
		cancelRun()
		watchdogErr = <-watchdogErrCh
	case watchdogErr = <-watchdogErrCh:
		cancelRun()
		triggerErr = <-triggerErrCh
	}

	cancelActions()

	if triggerErr != nil {
		return triggerErr
	}
	if watchdogErr != nil && !errors.Is(watchdogErr, service.ErrHerdrGone) && !errors.Is(watchdogErr, context.Canceled) {
		return fmt.Errorf("watchdog: %w", watchdogErr)
	}
	return nil
}
