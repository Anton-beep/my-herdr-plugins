# 07 Deployment View

## Environments

| Environment | Location | Purpose | Components |
|-------------|----------|---------|------------|
| Local development | Linux/WSL2 workstation | Develop, build, and test plugins and documentation. | Go toolchain, Ansible core, `uv` + Zensical, temporary config/state directories, fake `herdr` and `systemctl` commands, and fake Unix sockets for verification. |
| User runtime | Herdr installation on Linux (or macOS for `telegram-notify` only) | Run installed plugins, deliver Telegram notifications, and serve signed Grafana webhooks through the trigger-action engine. | Herdr runtime, `telegram-notify` plugin checkout and binary, `trigger-action` plugin checkout and binary, rendered `config.json` and `prompts/` in Herdr's plugin config directories, `systemd --user` with the installed `herdr-trigger-action-plugin.service` unit, launcher and dedupe state in `HERDR_PLUGIN_STATE_DIR`. |
| External services | Network | Send alert webhooks and deliver Telegram messages. | Grafana alerting webhook sender, Telegram Bot API, and the user's Telegram chat. |
| Documentation preview | Local workstation | Preview docs at `http://localhost:8000`. | `uv run --with-requirements docs/requirements.txt zensical serve`. |

There are no staging or production servers managed by this repository.

## Deployment artifacts

| Artifact | Produced by | Destination / lifecycle |
|----------|-------------|-------------------------|
| Plugin checkout | Herdr installation from `Anton-beep/my-herdr-plugins/plugins/telegram-notify` or `Anton-beep/my-herdr-plugins/plugins/trigger-action` (manual, after publishing) | Herdr-managed plugin directory. Not performed by repository development commands. |
| Vendored shared packages | `./scripts/vendor-shared.sh` from the repository root runs `go mod vendor` in each plugin | Committed under each plugin's `vendor/` directory; used automatically by plugin `go build`, `go test`, and `go vet` in Herdr subdirectory checkouts without the parent repository. |
| `bin/telegram-notify` | Herdr build command or local `go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify` | Inside the plugin checkout; gitignored build output. |
| `bin/trigger-action` | Herdr build command or local `go build -trimpath -o bin/trigger-action ./cmd/trigger-action` | Inside the plugin checkout; gitignored build output. |
| Telegram `config.json` | `ansible-playbook playbook.yml` from `ansible/` | Directory reported by `herdr plugin config-dir my-herdr-plugins.telegram-notify`, mode `0600`, directory mode `0700`. |
| Trigger-action `config.json` | Same playbook using `trigger-action-config.json.j2` | Directory reported by `herdr plugin config-dir my-herdr-plugins.trigger-action`, mode `0600`, directory mode `0700`; contains the Vault HMAC secret and non-secret routes. |
| Runtime prompt files | Playbook copies each basename from gitignored `ansible/prompts/` when present | `$HERDR_PLUGIN_CONFIG_DIR/prompts/`, directory mode `0700`, files mode `0600`; source prompt content is never committed. |
| Trigger-action systemd user unit | Playbook renders `ansible/templates/herdr-trigger-action-plugin.service.j2` | `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` (default `~/.config/systemd/user/herdr-trigger-action-plugin.service`), mode `0644`, directory mode `0700`; no `[Install]` section. |
| Stable launcher `run-service.sh` | Herdr startup hook `./bin/trigger-action ensure-service` | `$HERDR_PLUGIN_STATE_DIR/run-service.sh`, mode `0700`, atomically replaced via temp file and rename on each hook run. |
| Dedupe state `grafana_dedupe.json` | `trigger-action serve` at runtime | `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json`, mode `0600`, atomic temp-file-plus-rename writes; pruned on load and save for entries older than 7 days. |
| Static documentation site | `uv run --with-requirements docs/requirements.txt zensical build --strict` | `site/` in the working tree; gitignored and never committed. |

The playbook calculates the trigger-action state directory from the same XDG rules Herdr uses: `$XDG_STATE_HOME/herdr/plugins/my-herdr-plugins.trigger-action`, or `$HOME/.local/state/herdr/plugins/my-herdr-plugins.trigger-action` when `XDG_STATE_HOME` is unset. The unit's `ExecStart` is the `run-service.sh` path inside that directory, which must match the `HERDR_PLUGIN_STATE_DIR` that Herdr injects into the startup hook where `ensure-service` writes the launcher.

## Deployment flow

```mermaid
flowchart LR
    subgraph Workstation["Developer workstation"]
        Repo["Git repository checkout"]
        Build["Go build / tests"]
        Ansible["Ansible playbook<br/>Vault vars + config.yml + prompts/"]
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
        Herdr -->|done event hook| TelegramPlugin
        Unit --> Systemd
        Systemd -->|ExecStart| Launcher
        Launcher --> Engine
        Engine --> Dedupe
        Engine -->|CLI workspace/tab/agent| Herdr
        Herdr -->|startup hook ensure-service| TriggerPlugin
        TriggerPlugin -->|atomically writes launcher| Launcher
        TriggerPlugin -->|systemctl --user restart| Systemd
        TriggerConfig --> Engine
    end
    Repo -->|manual plugin install| TelegramPlugin
    Repo -->|manual plugin install| TriggerPlugin
    Build -.->|same build commands| TelegramPlugin
    Build -.->|same build commands| TriggerPlugin
    Ansible -->|config-dir + render config.json| TelegramConfig
    Ansible -->|config-dir + render config.json + copy prompts| TriggerConfig
    Ansible -->|render unit + daemon-reload when changed| Unit
    Ansible -->|herdr plugin config-dir| Herdr
    TelegramPlugin -->|HTTPS sendMessage| Telegram["Telegram Bot API"]
    Grafana["Grafana"] -->|signed POST webhook| Engine
```

## Operational notes

- `telegram-notify` has no service to start or stop. Herdr launches the binary per matching event, and each run reads `config.json` fresh, so credential rotation only requires editing the vault and re-running the playbook with no Herdr restart.
- `trigger-action` setup is manual and ordered: install/link the plugin in Herdr, create gitignored prompt files under `ansible/prompts/`, fill `vault_grafana_webhook_hmac_secret` with `ansible-vault edit`, edit non-secret variables in `ansible/group_vars/all/config.yml`, and run `ansible-playbook playbook.yml` from `ansible/`.
- The playbook writes trigger-action `config.json`, copies prompt files, renders the `systemd --user` unit, and runs `systemctl --user daemon-reload` only when the unit template changed. It never enables, starts, or restarts the service.
- Start or restart Herdr so the startup hook runs `./bin/trigger-action ensure-service`. The hook writes `$HERDR_PLUGIN_STATE_DIR/run-service.sh` and runs `systemctl --user restart herdr-trigger-action-plugin.service`. A manual service restart works only after a start hook has written the launcher.
- `serve` loads `config.json` and prompt templates once at startup and caches compiled templates per process. After config, prompt, or unit changes, rerun the playbook and restart Herdr or run `systemctl --user restart herdr-trigger-action-plugin.service` manually.
- The service exits `0` when the default Herdr socket disappears for about 20 seconds or on `SIGTERM`/`SIGINT` after draining in-flight HTTP handlers for up to 15 seconds. Because the unit uses `Restart=on-failure`, it does not restart after exit `0` and waits for the next Herdr startup hook.
- Inspect service logs with `journalctl --user -u herdr-trigger-action-plugin.service -f`; application logs use stderr with prefix `trigger-action: ` and go to journald.
- Dedupe state persists across restarts in `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json`; a corrupt or unreadable file is a fatal startup error, and removing it clears dedupe history.
- Real plugin installation, Grafana contact-point changes, and any change to the user's Herdr or systemd configuration remain manual and explicitly requested actions.
- After editing code under `shared/`, run `./scripts/vendor-shared.sh` from the repository root and commit `shared/` together with the updated `plugins/*/vendor/` trees. Do not run `go mod tidy` or `go mod vendor` inside an installed plugin checkout that lacks the repository's `shared/` directory; build, test, and vet use `vendor/`.
- Ansible verification and local development must use temporary config/state/home directories, a fake `herdr_bin`, a fake `trigger_action_systemctl_bin`, and a temporary unit destination (`trigger_action_systemd_user_dir`), never the real `herdr` binary, real systemd user state, or the user's real config directory.

!!! warning "TODO"
    Publishing to GitHub, plugin release versioning, CI/CD automation, and rollback procedures are not defined yet. Add them here when a remote and release process exist.
