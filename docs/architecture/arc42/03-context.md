# 03 Context and Scope

## System boundary

The system in scope is the **Herdr Plugins repository**: the source code, manifests, tests, Ansible configuration, and documentation for the repository's plugins. Its runtime deliverables are the `telegram-notify` Go binary launched by Herdr as an event-hook command, and the `trigger-action` Go binary invoked by Herdr as the `ensure-service` startup hook, run by systemd as the long-lived `serve` engine, and launched by Herdr as the `panel` command for the trigger TUI pane. Herdr itself, Grafana, `systemd --user`, the Telegram Bot API, and the user's Telegram chat are external systems.

```mermaid
graph LR
    User["User / operator"] -->|works with agents in| Herdr["Herdr default session"]
    User -->|configures vault, routes, prompts| Ansible["Ansible playbook + Vault + prompts"]
    Ansible -->|renders config.json and prompts| ConfigDir[("Herdr plugin config directory")]
    Ansible -->|renders systemd user unit| Systemd["systemd --user"]
    Ansible -->|herdr plugin config-dir| Herdr
    Herdr -->|event hook| Telegram["telegram-notify plugin"]
    Transcript[("Pi session JSONL transcript")] -->|bounded tail read when session kind is path| Telegram
    Telegram -->|HTTPS sendMessage on done or blocked with task details and origin/output| BotAPI["Telegram Bot API"]
    BotAPI -->|message| Chat["Telegram chat"]
    Herdr -->|startup hook ensure-service| TriggerAction["trigger-action plugin"]
    TriggerAction -->|writes launcher, restarts unit| Systemd
    Systemd -->|runs launcher: trigger-action serve| TriggerAction
    Grafana["Grafana"] -->|signed POST webhook| TriggerAction
    TriggerAction -->|CLI workspace/tab/agent calls, socket ping| Herdr
    TriggerAction -->|writes dedupe state and runtime snapshot| StateDir[("Herdr plugin state directory")]
    TriggerAction -->|writes per-pane origin records| OriginDir[("agent_origin_dir shared origin store")]
    OriginDir -->|reads and deletes after recheck| Telegram
    Herdr -->|pane entrypoint triggers: trigger-action panel| Panel["trigger-action TUI panel"]
    Panel -->|reads runtime_state.json| StateDir
    User -->|views live trigger status in| Panel
    Chat -->|read by| User
```

A C4 Level 1 context diagram for `telegram-notify` is in [Diagrams](../diagrams/index.md).

## Actors and external systems

| Actor or system | Type | Interaction with the repository |
|-----------------|------|---------------------------------|
| User / repository owner | Person | Runs coding agents in Herdr, receives Telegram notifications and Grafana alerts, reviews spawned investigations, opens the trigger TUI panel to inspect active triggers, routes, and recent outcomes, develops the plugins, and maintains the repository. |
| Maintainer / operator | Person | Edits encrypted vault credentials, non-secret config, and prompt source files; runs the Ansible playbook; configures the Grafana contact point; installs and starts plugins manually. |
| Herdr runtime | External software system | Emits `pane.agent_status_changed` events, injects plugin environment variables, runs `./bin/telegram-notify`, the `trigger-action` startup hook, and the `triggers` pane command, answers `herdr plugin config-dir` and `herdr plugin pane open`, serves CLI workspace/tab/agent commands including `herdr agent get` state/metadata queries and `herdr agent read` terminal snapshots, and exposes the default session Unix socket. |
| Pi session transcript | External data store | JSONL session file path supplied by Herdr `agent_session.value` when `kind` is `path`; `telegram-notify` reads at most its last 1 MiB fail-soft for the latest user task and assistant text. |
| Trigger-action TUI panel | Plugin component (in scope) | Read-only Bubble Tea process launched by Herdr from the `triggers` manifest pane entrypoint; polls `runtime_state.json` and renders triggers, routes, and events without reading `config.json` or mutating state. |
| Herdr plugin config directory | External data store | Receives rendered `config.json` and copied `prompts/` files from Ansible; supplies `$HERDR_PLUGIN_CONFIG_DIR` to both plugins. |
| Herdr plugin state directory | External data store | `HERDR_PLUGIN_STATE_DIR` holds the `run-service.sh` launcher written by `ensure-service`, `grafana_dedupe.json` written by `serve`, and `runtime_state.json` written by `serve` and read by the panel. |
| Shared agent origin directory | External data store | `agent_origin_dir` (rendered from `herdr_agent_origin_dir`) holds per-pane origin records written by `trigger-action` and read/deleted by `telegram-notify`; directory mode `0700`, files mode `0600`. |
| Grafana | External software system | Sends signed HTTP `POST` alert webhooks to the trigger-action engine. |
| systemd --user | External software system | Loads the rendered user unit, starts and restarts the launcher on request or failure, and collects service stderr logs in journald. |
| systemd user directory | External data store | `$XDG_CONFIG_HOME/systemd/user` (default `~/.config/systemd/user`) receives `herdr-trigger-action-plugin.service` from Ansible and is read by `systemd --user`. |
| Telegram Bot API | External software system | Receives outbound `POST /bot<token>/sendMessage` requests and delivers messages. |
| Telegram chat | External system | Displays the notification message to the user. |
| Ansible Vault file | Repository configuration | Stores encrypted Telegram credentials and the Grafana HMAC secret, decrypted by the playbook using the local vault password. |

## External interfaces

| Interface | Direction | Protocol / format |
|-----------|-----------|-------------------|
| Herdr event hook invocation | Inbound | Process execution with JSON payloads in `HERDR_PLUGIN_EVENT_JSON` and `HERDR_PLUGIN_CONTEXT_JSON`, plus `HERDR_PLUGIN_CONFIG_DIR` and `HERDR_BIN_PATH`. |
| Herdr startup hook invocation | Inbound | Process execution `./bin/trigger-action ensure-service` with `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_PLUGIN_ROOT`, `HERDR_BIN_PATH`, and `HERDR_SOCKET_PATH`. |
| Herdr pane invocation | Inbound | Process execution `./bin/trigger-action panel` from the `triggers` manifest pane entrypoint with `HERDR_PLUGIN_STATE_DIR` (the only required variable). |
| Grafana webhook | Inbound | HTTP `POST` only at `listen_addr` + `webhook_path`, body at most 1 MiB, hex HMAC-SHA256 signature header over the raw body or over `timestamp + ":" + body` when a timestamp header is configured, JSON Alertmanager/Grafana payload. Responses are `200`, `400`, `401`, `404`, `405`, `413`, `500`, or `503`. |
| Herdr CLI calls | Outbound | `HERDR_BIN_PATH` (fallback `herdr`) commands `workspace list`, `workspace create`, `tab create`, `agent list`, `agent start`, and `agent prompt`, decoded from JSON success and error envelopes; `server_not_running` maps to `ErrServerNotRunning`. `telegram-notify` additionally runs `agent get` and `agent read`: `--lines 200` for enriched `done` origin messages and `--lines 80` for blocked or transcript-fallback screen details. |
| Herdr socket watchdog | Outbound | Raw `{"id":"watchdog","method":"ping","params":{}}` request over the Unix socket at `HERDR_SOCKET_PATH` expecting a `pong` result. |
| systemd user control | Outbound / configuration time | `systemctl --user restart herdr-trigger-action-plugin.service` from `ensure-service`; `systemctl --user daemon-reload` from Ansible only when the unit changed. |
| Plugin config files | Inbound | Telegram `config.json` with `telegram_bot_token`, `telegram_chat_id`, and optional `agent_origin_dir`; trigger-action `config.json` with `listen_addr`, optional `webhook_path`, `agent_origin_dir`, `grafana` verification settings, and ordered `routes`. |
| Prompt files | Inbound | Go `text/template` files under `$HERDR_PLUGIN_CONFIG_DIR/prompts/`, referenced by relative filename from route `prompt_file` and rendered with event fields. |
| Dedupe state file | Inbound / outbound | JSON map at `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json`, mode `0600`, atomic temp-file-plus-rename writes. |
| Runtime snapshot file | Outbound / inbound | Version 1 JSON at `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`, mode `0600`, atomic temp-file-plus-rename writes by `serve`; the panel reads it every second and on manual refresh. |
| Agent origin files | Outbound / inbound | Per-pane JSON at `$agent_origin_dir/<sha256(pane_id)>.json`, mode `0600`, atomic writes through `shared/atomicfile`, 7-day TTL; written by `trigger-action` after prompt submission, read by `telegram-notify` after its recheck, and deleted after a successful `done` send. |
| Telegram sendMessage | Outbound | HTTPS `POST` with JSON body `chat_id`, `text`, and `disable_web_page_preview: true`. |
| Herdr CLI config-dir query | Build/configuration time | `herdr plugin config-dir my-herdr-plugins.telegram-notify` and `herdr plugin config-dir my-herdr-plugins.trigger-action` print the plugin config directories. |
| Herdr CLI agent state query | Outbound/read at runtime | `herdr agent get <pane_id>` via `HERDR_BIN_PATH` (or `herdr` on `PATH`) returns JSON with `agent_status`, `state_change_seq`, `agent`, `name`, `cwd`, and `agent_session` before and after the 5-minute wait. |
| Herdr CLI agent output read | Outbound/read at runtime | `herdr agent read <pane_id> --source recent-unwrapped --lines 200 --format text` returns recent terminal output for enriched `done` origin messages; `--lines 80` returns a terminal snapshot for blocked or transcript-fallback screen details. |
| Pi session transcript file | Inbound/read at runtime | When `agent_session.kind` is `path`, the plugin reads at most the last 1 MiB of the JSONL file to extract the latest user prompt and assistant text, ignoring malformed or read errors. |
| Ansible Vault and playbook | Configuration time | `ansible-vault edit` and `ansible-playbook playbook.yml` run locally from `ansible/`; the playbook renders configs, copies `ansible/prompts/`, and installs the systemd user unit. |

## Scope

| In scope | Out of scope |
|----------|--------------|
| Plugin source, root Go module, tests, manifests, READMEs, shared helpers under `shared/`, and systemd unit templates | Herdr runtime implementation and agent lifecycle |
| Outbound Telegram `sendMessage` notification on `done` or `blocked` after a 5-minute live-state recheck, including fail-soft task/message/screen details and trigger origin/recent output for triggered agents | Telegram polling, replies, commands, or other Bot API methods |
| Grafana webhook verification, firing-alert parsing, ordered routing, persistent dedupe, and action execution (`spawn_agent` or `ignore`) | Grafana polling, Grafana Live/socket integration, resolved-alert handling, or triggers other than Grafana (only optional `schedule` and `next_check` snapshot fields are defined) |
| Read-only runtime snapshot and trigger TUI panel opened through the manifest pane entrypoint | Native Herdr sidebar sections, mutating panel controls, panel HTTP/metrics endpoints, log streaming, or new network listeners |
| Trigger-action service lifecycle through the Herdr startup hook, launcher, systemd user service, and socket watchdog | Named Herdr sessions, multiple Herdr servers, macOS/launchd, or Windows support |
| Encrypted credential storage and local config, prompt, and unit rendering | Installing, linking, enabling, or starting plugins or modifying the user's real Herdr or systemd configuration automatically |
| Per-plugin Ansible tasks and templates | Third-party Go modules outside the approved TUI stack for the trigger panel or runtime-loaded plugin extensions |
| Docs-as-code site with tutorials, guides, reference, explanation, arc42, ADRs, and runbooks | Publishing the repository, creating remotes, CI pipelines, or installing plugins |

!!! warning "TODO"
    Formal protocol versioning and schema files for the Grafana webhook payload and Herdr CLI envelopes are not yet defined. Add them if external consumers or additional triggers need stable wire contracts.
