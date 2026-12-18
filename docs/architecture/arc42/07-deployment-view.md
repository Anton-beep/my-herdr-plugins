# 07 Deployment View

## Environments

| Environment | Location | Purpose | Components |
|-------------|----------|---------|------------|
| Local development | Linux/WSL2 workstation | Develop, build, and test plugins and documentation. | Go toolchain, Ansible core, `uv` + Zensical, temporary config/state directories, fake `herdr` and `systemctl` commands, and fake Unix sockets for verification. |
| User runtime | Herdr installation on Linux (or macOS for `telegram-notify` only) | Run installed plugins, deliver Telegram notifications, serve signed Grafana webhooks through the trigger-action engine, and show live trigger status in a Herdr pane. | Herdr runtime, `telegram-notify` plugin checkout and binary, `trigger-action` plugin checkout and binary, rendered `config.json` and `prompts/` in Herdr's plugin config directories, shared `agent_origin_dir` origin records, `systemd --user` with the installed `herdr-trigger-action-plugin.service` unit, launcher, dedupe state, and `runtime_state.json` in `HERDR_PLUGIN_STATE_DIR`, and the trigger TUI panel opened from the `triggers` manifest pane. |
| External services | Network | Send alert webhooks and deliver Telegram messages. | Grafana alerting webhook sender, Telegram Bot API, and the user's Telegram chat. |
| Documentation preview | Local workstation | Preview docs at `http://localhost:8000`. | `uv run --with-requirements docs/requirements.txt zensical serve`. |

There are no staging or production servers managed by this repository.

## Deployment artifacts

| Artifact | Produced by | Destination / lifecycle |
|----------|-------------|-------------------------|
| Plugin checkout | Herdr installation from `Anton-beep/my-herdr-plugins/plugins/telegram-notify` or `Anton-beep/my-herdr-plugins/plugins/trigger-action` (manual, after publishing) | Herdr-managed full-repository checkout; `plugin_root` is the manifest subdirectory inside it. Not performed by repository development commands. |
| `bin/telegram-notify` | Herdr build command or local `go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify` | Inside the plugin checkout; gitignored build output. |
| `bin/trigger-action` | Herdr build command or local `go build -trimpath -o bin/trigger-action ./cmd/trigger-action` | Inside the plugin checkout; gitignored build output. |
| Telegram `config.json` | `ansible-playbook playbook.yml` from `ansible/` | Directory reported by `herdr plugin config-dir my-herdr-plugins.telegram-notify`, mode `0600`, directory mode `0700`. |
| Trigger-action `config.json` | Same playbook using `trigger-action-config.json.j2` | Directory reported by `herdr plugin config-dir my-herdr-plugins.trigger-action`, mode `0600`, directory mode `0700`; contains the Vault HMAC secret and non-secret routes. |
| Runtime prompt files | Playbook copies each basename from gitignored `ansible/prompts/` when present | `$HERDR_PLUGIN_CONFIG_DIR/prompts/`, directory mode `0700`, files mode `0600`; source prompt content is never committed. |
| Trigger-action systemd user unit | Playbook renders `ansible/templates/herdr-trigger-action-plugin.service.j2` | `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` (default `~/.config/systemd/user/herdr-trigger-action-plugin.service`), mode `0644`, directory mode `0700`; no `[Install]` section. |
| Stable launcher `run-service.sh` | Herdr startup hook `./bin/trigger-action ensure-service` | `$HERDR_PLUGIN_STATE_DIR/run-service.sh`, mode `0700`, atomically replaced via temp file and rename on each hook run. |
| Dedupe state `grafana_dedupe.json` | `trigger-action serve` at runtime | `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json`, mode `0600`, atomic temp-file-plus-rename writes; pruned on load and save for entries older than 7 days. |
| Runtime snapshot `runtime_state.json` | `trigger-action serve` at runtime after startup validation | `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`, version `1`, mode `0600`, atomic temp-file-plus-rename writes on startup, trigger activity, event outcomes, and every 5-second heartbeat; read-only for the TUI panel and never created by Ansible. Startup inherits `last_triggered_at` by trigger `id` from a valid previous snapshot and rebuilds routes, recent events, service timestamps, and heartbeat. |
| Shared agent origin records | `trigger-action serve` after a successful `spawn_agent` prompt | Files under `agent_origin_dir` (from `herdr_agent_origin_dir`), mode `0600` in a mode-`0700` directory, atomic writes through `shared/atomicfile`, 7-day TTL; read and deleted by `telegram-notify` after its 5-minute recheck and a successful `done` send. |
| Manifest pane entrypoint `triggers` | Declared in `plugins/trigger-action/herdr-plugin.toml` | Herdr terminal pane titled `Trigger Action`, default placement `overlay`, command `["./bin/trigger-action", "panel"]`; opened from Herdr's plugin pane UI or with `herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers`, with placement override `--placement split|tab|zoomed|popup|overlay`. |
| Static documentation site | `uv run --with-requirements docs/requirements.txt zensical build --strict` | `site/` in the working tree; gitignored and never committed. |

The playbook calculates the trigger-action state directory from the same XDG rules Herdr uses: `$XDG_STATE_HOME/herdr/plugins/my-herdr-plugins.trigger-action`, or `$HOME/.local/state/herdr/plugins/my-herdr-plugins.trigger-action` when `XDG_STATE_HOME` is unset. The unit's `ExecStart` is the `run-service.sh` path inside that directory, which must match the `HERDR_PLUGIN_STATE_DIR` that Herdr injects into the startup hook where `ensure-service` writes the launcher.

## Deployment flow

```mermaid
flowchart LR
    subgraph Workstation["Developer workstation"]
        Repo["Git repository checkout"]
        Build["Go build / tests"]
        Ansible["Ansible playbook<br/>group_vars (vars.yml + plugin yml) + Vault vars + prompts/"]
        Docs["Zensical docs build/serve"]
        Repo --> Build
        Repo --> Ansible
        Repo --> Docs
    end
    subgraph HerdrHost["User Linux runtime"]
        Herdr["Herdr default session"]
        TelegramPlugin["telegram-notify checkout + binary"]
        TelegramConfig["telegram-notify config.json"]
        TriggerPlugin["trigger-action checkout + binary"]
        TriggerConfig["trigger-action config.json + prompts/"]
        Unit["herdr-trigger-action-plugin.service"]
        Systemd["systemd --user"]
        Launcher["run-service.sh"]
        Engine["trigger-action serve"]
        Dedupe["grafana_dedupe.json"]
        Snapshot["runtime_state.json"]
        OriginDir[("agent_origin_dir origin files")]
        Panel["trigger-action panel (TUI pane)"]
        Herdr -->|done or blocked event hook| TelegramPlugin
        Unit --> Systemd
        Systemd -->|ExecStart| Launcher
        Launcher --> Engine
        Engine --> Dedupe
        Engine -->|writes atomically mode 0600| Snapshot
        Engine -->|writes per-pane origin after prompt| OriginDir
        OriginDir -->|read and delete after recheck| TelegramPlugin
        Engine -->|CLI workspace/tab/agent| Herdr
        Herdr -->|startup hook ensure-service| TriggerPlugin
        TriggerPlugin -->|atomically writes launcher| Launcher
        TriggerPlugin -->|systemctl --user restart| Systemd
        Herdr -->|pane entrypoint triggers| Panel
        Panel -->|reads every 1s and on r| Snapshot
        TriggerConfig --> Engine
    end
    Repo -->|manual plugin install| TelegramPlugin
    Repo -->|manual plugin install| TriggerPlugin
    Build -.->|same build commands| TelegramPlugin
    Build -.->|same build commands| TriggerPlugin
    Ansible -->|config-dir + render config.json| TelegramConfig
    Ansible -->|config-dir + render config.json + copy prompts| TriggerConfig
    Ansible -->|create shared origin dir mode 0700| OriginDir
    Ansible -->|render unit + daemon-reload when changed| Unit
    Ansible -->|herdr plugin config-dir| Herdr
    TelegramPlugin -->|HTTPS sendMessage| Telegram["Telegram Bot API"]
    Grafana["Grafana"] -->|signed POST webhook| Engine
```

## Operational notes

- `telegram-notify` has no service to start or stop. Herdr launches the binary per matching event, and each run reads `config.json` fresh, so credential rotation only requires editing the vault and re-running the playbook with no Herdr restart. A `done` or `blocked` event keeps its event-hook process alive for the 5-minute delay before the final state check and notification; if `agent_origin_dir` is configured, `telegram-notify` reads the shared origin record and recent output for `done` messages.
- The playbook creates the shared `herdr_agent_origin_dir` directory with mode `0700` and renders its path as `agent_origin_dir` into both plugin configs. `trigger-action` writes per-pane origin records there after prompt submission, and `telegram-notify` reads and deletes them after its recheck and successful `done` send. The origin record and output read are best-effort; failures do not suppress notifications or fail a spawn.
- `trigger-action` setup is manual and ordered: install/link the plugin in Herdr, create gitignored prompt files under `ansible/prompts/`, fill `vault_grafana_webhook_hmac_secret` with `ansible-vault edit`, edit non-secret variables in `ansible/group_vars/all/trigger-action.yml`, and run `ansible-playbook playbook.yml` from `ansible/`.
- The playbook writes trigger-action `config.json`, copies prompt files, creates the shared origin directory, renders the `systemd --user` unit, and runs `systemctl --user daemon-reload` only when the unit template changed. It never enables, starts, or restarts the service.
- Start or restart Herdr so the startup hook runs `./bin/trigger-action ensure-service`. The hook writes `$HERDR_PLUGIN_STATE_DIR/run-service.sh` and runs `systemctl --user restart herdr-trigger-action-plugin.service`. A manual service restart works only after a start hook has written the launcher.
- `serve` loads `config.json` and prompt templates once at startup and caches compiled templates per process. After config, prompt, or unit changes, rerun the playbook and restart Herdr or run `systemctl --user restart herdr-trigger-action-plugin.service` manually.
- The service exits `0` when the default Herdr socket disappears for about 20 seconds or on `SIGTERM`/`SIGINT` after draining in-flight HTTP handlers for up to 15 seconds. Because the unit uses `Restart=on-failure`, it does not restart after exit `0` and waits for the next Herdr startup hook.
- Inspect service logs with `journalctl --user -u herdr-trigger-action-plugin.service -f`; application logs use stderr with prefix `trigger-action: ` and go to journald.
- Open the trigger panel with `herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers` or from Herdr's plugin pane UI. The manifest default placement is `overlay`; add `--placement split|tab|zoomed|popup|overlay` to override it. The panel requires only `HERDR_PLUGIN_STATE_DIR` and never reads `config.json`.
- `serve` writes `$HERDR_PLUGIN_STATE_DIR/runtime_state.json` at startup after validation, on trigger activity and event outcomes, and every 5 seconds as a heartbeat. The panel polls it every second and on `r`; the service shows `running` while `now - heartbeat_at <= 15s` and `offline/stale` after that, while still displaying the last snapshot.
- The runtime snapshot is mode `0600` and contains only non-secret active route/params and bounded operational metadata; it excludes the HMAC secret, signature headers, prompt source and rendered text, full event fields, and unbounded errors. The service is its only writer; the panel is read-only.
- Panel troubleshooting: `no runtime snapshot yet` means start or restart the service so `serve` writes the file; `offline/stale` means the service stopped, restarted, or lost its Herdr socket heartbeat (check journald); `snapshot error` means the latest load failed (missing, corrupt, or unsupported) and, after a previously valid load, the last valid snapshot stays visible with a banner until a later valid write; a missing or corrupt previous snapshot only logs a warning and starts the service fresh. Snapshot write failures are logged and swallowed and do not alter webhook behavior.
- Dedupe state persists across restarts in `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json`; a corrupt or unreadable file is a fatal startup error, and removing it clears dedupe history.
- Real plugin installation, Grafana contact-point changes, and any change to the user's Herdr or systemd configuration remain manual and explicitly requested actions.
- All Go packages share the repository-root `go.mod`. Edits under `shared/` require no module refresh or copied vendor tree; rerun `go test ./...` and `go vet ./...` from the repository root or affected directories. Herdr's managed GitHub checkout keeps the repository root, so manifest builds from `plugins/<name>/` resolve the root `go.mod` and `shared/` packages.
- Ansible verification and local development must use temporary config/state/home directories, a fake `herdr_bin`, a fake `systemctl` executable ahead of `PATH`, and a temporary unit destination (`trigger_action_systemd_user_dir`), never the real `herdr` binary, real systemd user state, or the user's real config directory.

!!! warning "TODO"
    Publishing to GitHub, CI/CD automation, and rollback procedures are not defined yet. Add them here when a remote and release process exist.
