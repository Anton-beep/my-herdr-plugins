# ADR-0006: Supervise trigger-action with a systemd user service

- **Date:** 2026-12-17
- **Status:** Accepted
- **Deciders:** Repository owner

## Context

The `trigger-action` plugin runs a long-lived HTTP webhook engine that receives signed Grafana alerts and calls the Herdr CLI to create workspaces, tabs, and agents in the default Herdr session. That engine must run only while the default Herdr session is alive, start after the session API socket is ready, survive repeat startup events after live handoff, and stop cleanly when Herdr disappears. It must also be restartable when startup fails, write logs somewhere inspectable, and read credentials from Ansible-rendered config and prompt files without touching the user's real Herdr or systemd state during development.

Herdr plugin v1 has no supervised daemon facility: a manifest can declare one-shot startup hooks and event hooks, but not a managed background process or a stop hook. A startup hook must exit, and there is no plugin stop hook to clean up a long-running child. The plugin targets Linux and the default Herdr session only, so `systemd --user` is available as the same OS user as Herdr with access to the owner-only Unix socket. Ansible already owns encrypted secret storage and config rendering for the repository, including the Herdr-assigned plugin config directory.

## Decision Drivers

- Run the webhook engine only while the default Herdr session is running and exit it cleanly when Herdr goes away.
- Use a supervisor with automatic restart on failure, process supervision, and accessible logs without writing a custom supervisor.
- Start or restart the service idempotently on every Herdr startup and live handoff, including after a plugin update changes the versioned checkout path.
- Keep the Herdr plugin manifest one-shot and compatible with plugin v1; do not require changes to Herdr itself.
- Avoid starting the service at boot or login when Herdr is not running.
- Let Ansible install deployment artifacts and permissions while keeping plugin source independent of machine-specific paths.
- Keep development and verification testable with temporary directories, fake `herdr` and `systemctl` commands, and fake Unix sockets.

## Options Considered

### Option A: Run the engine in a Herdr plugin pane

Declare a plugin pane that runs `trigger-action serve` inside a Herdr terminal pane. Pros: the process lives visibly inside Herdr and needs no systemd unit. Cons: Herdr plugin v1 has no supervised daemon or pane lifecycle contract for this use case; the engine depends on a terminal pane staying open, has no restart or journald supervision, is awkward to start or restart from startup hooks, and cannot reliably detect shutdown when the session ends.

### Option B: Spawn a background daemon directly from the startup hook

Have `ensure-service` detach and background `trigger-action serve` directly, storing its pid. Pros: no systemd dependency and one fewer deployment artifact. Cons: the process is unsupervised with no restart or journald integration, orphan or duplicate processes are likely across handoffs, startup failure handling is brittle, and the Herdr startup hook contract expects a one-shot command that exits.

### Option C: Systemd user service started by a Herdr startup hook

Install a `systemd --user` unit from Ansible with no `[Install]` section and never enable or start it from Ansible. On each Herdr startup and handoff, the manifest startup hook `["./bin/trigger-action", "ensure-service"]` atomically writes a stable mode-`0700` launcher at `$HERDR_PLUGIN_STATE_DIR/run-service.sh`, then runs `systemctl --user restart herdr-trigger-action-plugin.service` with no existence checks. The launcher captures `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_BIN_PATH`, and `HERDR_SOCKET_PATH`, omits `HERDR_ENV`, and execs the current checkout's `bin/trigger-action serve`. The unit uses `Type=simple`, `ExecStart=<launcher path>`, `Restart=on-failure`, and `RestartSec=2`. Inside `serve`, a watchdog pings the default Herdr Unix socket every 5 seconds with a 2-second timeout and exits with status 0 after four consecutive failures (about 20 seconds); `SIGTERM` and `SIGINT` also drain in-flight requests and exit 0. Only Linux and the default session are supported. Pros: systemd supervises the process, restarts failures, routes stderr logs to journald, and makes restart from startup hooks idempotent; the watchdog ties shutdown to the default Herdr socket; the stable launcher handles versioned checkout updates; no `[Install]` section means no autostart outside Herdr. Cons: requires Linux with a working `systemd --user` manager; a missing unit makes the Herdr startup hook fail because there are no existence checks; shutdown detection waits for the watchdog failure window; config or prompt changes require a Herdr restart or a manual `systemctl --user restart`.

## Decision

We choose **Option C** because `systemd --user` provides supervision, restart, and journald logging without a custom supervisor or changes to Herdr, while the startup hook starts or restarts the unit exactly when the default Herdr session becomes available and the socket watchdog makes the service exit cleanly when that session disappears. Ansible only installs and renders the unit and never enables or starts it, and the startup hook keeps no existence checks so a missing or broken installation fails visibly through the Herdr hook result.

## Consequences

**Positive:**
- The webhook engine has process supervision, restart on failure, and logs in journald through `journalctl --user -u herdr-trigger-action-plugin.service`.
- Service start and restart follow Herdr startup and handoff, including after plugin updates because the launcher execs the current checkout path.
- The socket watchdog ends the service with status 0 when the default Herdr session disappears, so `Restart=on-failure` does not restart it without Herdr.
- The unit has no `[Install]` section and Ansible never enables or starts it, so the engine is not started at boot or login outside Herdr.
- `ensure-service` is testable with a fake `systemctl`, and the watchdog with a fake Unix socket server.

**Negative / Trade-offs:**
- The plugin is Linux-only and depends on a working `systemd --user` manager; macOS/launchd and named Herdr sessions are out of scope.
- `ensure-service` performs no existence checks, so an uninstalled unit or unavailable user manager makes the Herdr startup hook fail.
- A manual `systemctl --user restart herdr-trigger-action-plugin.service` works only after a Herdr startup hook has written the launcher.
- `serve` loads config and prompt templates once at startup, so config, prompt, or unit edits require a Herdr restart or a manual service restart.
- Socket loss is detected after about 20 seconds of failed pings, and failures restart after a 2-second delay.
- If a multi-step Herdr action fails partway through, a retry can leave a partially created workspace, tab, or agent; no dedupe entry is recorded so retry remains possible.

**Neutral:**
- Unit name: `herdr-trigger-action-plugin.service`; unit path: `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` (default `~/.config/systemd/user/herdr-trigger-action-plugin.service`).
- Launcher path: `$HERDR_PLUGIN_STATE_DIR/run-service.sh`; Ansible computes the unit's `ExecStart` from the corresponding `$XDG_STATE_HOME/herdr/plugins/my-herdr-plugins.trigger-action` path.
- Ansible runs `systemctl --user daemon-reload` only when the unit template changed; it never restarts the running service.
- The launcher deliberately does not export `HERDR_ENV`, and only the default Herdr session's socket is targeted.

## References

- [Trigger Action Engine](../explanation/trigger-action-engine.md)
- [Configure Trigger Action](../how-to/configure-trigger-action.md)
- [Trigger Action Reference](../reference/trigger-action.md)
- [ADR-0003: Use Go standard library and per-plugin modules](0003-use-go-standard-library-and-per-plugin-modules.md)
- [ADR-0005: Manage secrets with Ansible Vault and rendered config](0005-manage-secrets-with-ansible-vault.md)
- `plugins/trigger-action/herdr-plugin.toml`
- `plugins/trigger-action/internal/service/ensure.go`
- `plugins/trigger-action/internal/service/watchdog.go`
- `ansible/templates/herdr-trigger-action-plugin.service.j2`
- `ansible/playbook.yml`
