# 02 Constraints

## Technical constraints

| Constraint | Details |
|------------|---------|
| Herdr platform | Plugin manifests and event hooks target Herdr `0.9.5` or newer. Herdr clones the repository into a managed checkout and sets the plugin root to the manifest subdirectory; build commands run in that plugin directory and can resolve the repository-root `go.mod` and `shared/` packages. |
| Herdr event contract | `telegram-notify` uses the supported `pane.agent_status_changed` event hook. Herdr injects `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_EVENT_JSON`, `HERDR_PLUGIN_CONTEXT_JSON`, and `HERDR_BIN_PATH` into event-hook commands. |
| Live agent state | `herdr agent get <pane_id>` returns the agent's `agent_status`, `state_change_seq`, `agent`, `name`, `cwd`, and `agent_session` (`agent`, `kind`, `value`); `telegram-notify` reads it before and after the 5-minute delay and uses the final values for message details. |
| Notification timing | A `done` or `blocked` event waits 5 minutes and is sent only if the agent is still that status with the same `state_change_seq`; the delay is fixed in code, and details are gathered only after the final check passes. |
| Agent detail sources | When `agent_session.kind` is `path`, `telegram-notify` reads at most the last 1 MiB of the pi session JSONL tail for the latest user prompt and assistant text; for blocked agents or when no transcript assistant text exists it runs `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text`. Both reads are fail-soft and bounded. |
| Herdr startup hook contract | `trigger-action` uses the manifest startup hook `./bin/trigger-action ensure-service`, which receives `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_PLUGIN_ROOT`, `HERDR_BIN_PATH`, and `HERDR_SOCKET_PATH`. Only the default Herdr session and its socket are supported. |
| Herdr plugin pane contract | Herdr plugin v1 supports terminal processes only for plugin UI, not native sidebar widgets. The `trigger-action` manifest adds one `[[panes]]` entrypoint with `id = "triggers"`, `title = "Trigger Action"`, `placement = "overlay"`, and `command = ["./bin/trigger-action", "panel"]`. The panel process receives the plugin environment and requires only `HERDR_PLUGIN_STATE_DIR`. Operators can override placement with `herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers --placement split|tab|zoomed|popup|overlay`; Herdr core, configuration, and user keybindings are not changed. |
| Runtime snapshot contract | The service is the only writer of `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`, a version `1` JSON file with mode `0600` written atomically through `shared/atomicfile`; the panel is read-only, never reads `config.json`, and rejects unknown versions with a `snapshot error` state. A 5-second service heartbeat defines `running` while `now - heartbeat_at <= 15s` and `offline/stale` after, and the newest 20 outcomes are kept for the current run with single-line UTF-8 errors capped at 512 bytes. |
| Plugin config discovery | `herdr plugin config-dir <plugin-id>` prints and creates the plugin config directory; its path is not hard-coded in the playbook. |
| Supported platforms | The `telegram-notify` manifest declares `platforms = ["linux", "macos"]`; `trigger-action` declares `platforms = ["linux"]` because it deploys a systemd user service. Windows is out of scope for now. |
| Go version and dependencies | The single repository-root module `github.com/Anton-beep/my-herdr-plugins` targets Go `1.27.5` and uses only the standard library except the approved pure-Go TUI stack for the panel: `charm.land/bubbletea/v2 v2.4.1`, `charm.land/lipgloss/v2 v2.1.1`, `charm.land/bubbles/v2 v2.2.2`, and their transitive modules plus `github.com/charmbracelet/colorprofile` for color-profile detection and output, recorded in root `go.mod`/`go.sum`. Only `plugins/trigger-action/internal/panel` and the panel wiring in `cmd/trigger-action` import this stack; core trigger, engine, router, snapshot, action, dedupe, prompt, service, and shared packages import only the standard library plus repository packages. Module paths use `charm.land/...`, not redirecting `github.com/charmbracelet/...` paths. Plugin packages live under `.../plugins/<name>/...` and shared helpers under `.../shared/...`; no cgo, nested `go.mod`, `go.sum`, or `vendor/` directories are committed. |
| Ansible tooling | Ansible core `2.22.1`; commands run from `ansible/`; secrets are encrypted with Ansible Vault; rendered configs, copied prompts, and the trigger-action systemd user unit are written with explicit modes; a local vault password lives in gitignored `ansible/.vault_pass`. |
| Development environment | Current development environment is Linux/WSL2. |
| Documentation tooling | Zensical reads `mkdocs.yml` and `docs/.nav.yml`; build output goes to `site/` and is never committed. Python `3.11+` is required and `uv` manages the docs environment. Material for MkDocs reaches end of life on `2027-05-05` and is not used. |

## Organizational constraints

| Constraint | Details |
|------------|---------|
| Repository scope | Personal monorepo; each plugin has its own manifest, config/state identity, and build command, while all Go packages share the repository-root module. Cross-plugin helpers live only under `shared/` and are imported directly. |
| Manual installation | Installing, linking, or enabling plugins and changing the user's Herdr configuration are manual actions that happen only when explicitly requested. |
| No remote or CI | The repository initially has no GitHub remote, no CI configuration, and no license file. Publishing and GitHub installation are separate future steps. |
| Ansible verification rule | Ansible tests and verification use temporary config, state, and systemd directories, a fake `herdr_bin` that prints a temporary config directory, a fake `systemctl` command, and fake Unix sockets; they never use the real `herdr` binary, the user's real Herdr configuration, or real systemd user state during development. |
| Git identity | Commits use the repository-configured Git identity; no agent or placeholder identity and no co-author trailers. |

## Legal and security constraints

| Constraint | Details |
|------------|---------|
| Secret handling | Telegram bot tokens and chat ids, the Grafana webhook HMAC secret, decrypted vault content, `ansible/.vault_pass`, and rendered `config.json` files must never be committed. |
| `telegram-notify` non-goals | No Telegram polling, command handling, replies, other Bot API methods, retries, message queues, durable state, background daemons, detached workers, or notifications for statuses other than `done` and `blocked`. |
| `trigger-action` non-goals | No Grafana polling, triggers other than signed Grafana webhooks, cron or scheduled trigger implementation (only optional `schedule` and `next_check` snapshot fields and their display), resolved-alert handling, durable replay queue for missed or failed alerts, named Herdr sessions, or macOS/launchd and Windows support. |
| Trigger TUI panel non-goals | No native Herdr sidebar section or widget, no mutating controls or action invocation, no HTTP status endpoint, metrics endpoint, log streaming, or new network listener for the panel, and no changes to Herdr core/config or the user's keybindings. |
| Snapshot data safety | The runtime snapshot contains only non-secret active route match/params and bounded operational metadata; it never contains the Grafana HMAC secret, signature headers, prompt source content, rendered prompt text, full event `fields`, or unbounded error output. |
| Token redaction | `telegram-notify`: the Telegram token-bearing request URL must not appear in logs or error output. `trigger-action`: the Grafana HMAC secret, supplied signatures, and rendered prompts must not appear in logs or error output. |
| Message content | `telegram-notify` notifications include the agent and workspace/tab labels plus bounded optional details: project path (200 UTF-16 units), optional agent name, one-line task prompt (300), latest assistant text (1200), cleaned terminal excerpt (last 12 lines, 600), and a 4000-unit whole-message cap; credentials, full source files, and unbounded text are never included. `trigger-action` renders prompts from event fields and passes them only to Herdr's `agent prompt` argv; rendered prompts are never logged or committed. |

!!! warning "TODO"
    License choice, data-retention requirements, and any regulatory constraints have not been decided. Record them here before distributing the plugins beyond personal use.
