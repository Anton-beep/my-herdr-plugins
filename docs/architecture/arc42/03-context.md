# 03 Context and Scope

## System boundary

The system in scope is the **Herdr Plugins repository**: the source code, manifests, tests, Ansible configuration, and documentation for the repository's plugins. Its runtime deliverables are the `telegram-notify` Go binary launched by Herdr as an event-hook command, and the `trigger-action` Go binary invoked by Herdr as the `ensure-service` startup hook and run by systemd as the long-lived `serve` engine. Herdr itself, Grafana, `systemd --user`, the Telegram Bot API, and the user's Telegram chat are external systems.

```mermaid
graph LR
    User["User / operator"] -->|works with agents in| Herdr["Herdr default session"]
    User -->|configures vault, routes, prompts| Ansible["Ansible playbook + Vault + prompts"]
    Ansible -->|renders config.json and prompts| ConfigDir[("Herdr plugin config directory")]
    Ansible -->|renders systemd user unit| Systemd["systemd --user"]
    Ansible -->|herdr plugin config-dir| Herdr
    Herdr -->|event hook| Telegram["telegram-notify plugin"]
    Telegram -->|HTTPS sendMessage on done| BotAPI["Telegram Bot API"]
    BotAPI -->|message| Chat["Telegram chat"]
    Herdr -->|startup hook ensure-service| TriggerAction["trigger-action plugin"]
    TriggerAction -->|writes launcher, restarts unit| Systemd
    Systemd -->|runs launcher: trigger-action serve| TriggerAction
    Grafana["Grafana"] -->|signed POST webhook| TriggerAction
    TriggerAction -->|CLI workspace/tab/agent calls, socket ping| Herdr
    TriggerAction -->|state| StateDir[("Herdr plugin state directory")]
    Chat -->|read by| User
```

A C4 Level 1 context diagram for `telegram-notify` is in [Diagrams](../diagrams/index.md).

## Actors and external systems

| Actor or system | Type | Interaction with the repository |
|-----------------|------|---------------------------------|
| User / repository owner | Person | Runs coding agents in Herdr, receives Telegram notifications and Grafana alerts, reviews spawned investigations, develops the plugins, and maintains the repository. |
| Maintainer / operator | Person | Edits encrypted vault credentials, non-secret config, and prompt source files; runs the Ansible playbook; configures the Grafana contact point; installs and starts plugins manually. |
| Herdr runtime | External software system | Emits `pane.agent_status_changed` events, injects plugin environment variables, runs `./bin/telegram-notify` and the `trigger-action` startup hook, answers `herdr plugin config-dir`, serves CLI workspace/tab/agent commands, and exposes the default session Unix socket. |
| Herdr plugin config directory | External data store | Receives rendered `config.json` and copied `prompts/` files from Ansible; supplies `$HERDR_PLUGIN_CONFIG_DIR` to both plugins. |
| Herdr plugin state directory | External data store | `HERDR_PLUGIN_STATE_DIR` holds the `run-service.sh` launcher written by `ensure-service` and `grafana_dedupe.json` written by `serve`. |
| Grafana | External software system | Sends signed HTTP `POST` alert webhooks to the trigger-action engine. |
| systemd --user | External software system | Loads the rendered user unit, starts and restarts the launcher on request or failure, and collects service stderr logs in journald. |
| systemd user directory | External data store | `$XDG_CONFIG_HOME/systemd/user` (default `~/.config/systemd/user`) receives `herdr-trigger-action-plugin.service` from Ansible and is read by `systemd --user`. |
| Telegram Bot API | External software system | Receives outbound `POST /bot<token>/sendMessage` requests and delivers messages. |
| Telegram chat | External system | Displays the notification message to the user. |
| Ansible Vault file | Repository configuration | Stores encrypted Telegram credentials and the Grafana HMAC secret, decrypted by the playbook using the local vault password. |

## External interfaces

| Interface | Direction | Protocol / format |
|-----------|-----------|-------------------|
| Herdr event hook invocation | Inbound | Process execution with JSON payloads in `HERDR_PLUGIN_EVENT_JSON` and `HERDR_PLUGIN_CONTEXT_JSON`, plus `HERDR_PLUGIN_CONFIG_DIR`. |
| Herdr startup hook invocation | Inbound | Process execution `./bin/trigger-action ensure-service` with `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_PLUGIN_ROOT`, `HERDR_BIN_PATH`, and `HERDR_SOCKET_PATH`. |
| Grafana webhook | Inbound | HTTP `POST` only at `listen_addr` + `webhook_path`, body at most 1 MiB, hex HMAC-SHA256 signature header over the raw body or over `timestamp + ":" + body` when a timestamp header is configured, JSON Alertmanager/Grafana payload. Responses are `200`, `400`, `401`, `404`, `405`, `413`, `500`, or `503`. |
| Herdr CLI calls | Outbound | `HERDR_BIN_PATH` (fallback `herdr`) commands `workspace list`, `workspace create`, `tab create`, `agent list`, `agent start`, and `agent prompt`, decoded from JSON success and error envelopes; `server_not_running` maps to `ErrServerNotRunning`. |
| Herdr socket watchdog | Outbound | Raw `{"id":"watchdog","method":"ping","params":{}}` request over the Unix socket at `HERDR_SOCKET_PATH` expecting a `pong` result. |
| systemd user control | Outbound / configuration time | `systemctl --user restart herdr-trigger-action-plugin.service` from `ensure-service`; `systemctl --user daemon-reload` from Ansible only when the unit changed. |
| Plugin config files | Inbound | Telegram `config.json` with `telegram_bot_token` and `telegram_chat_id`; trigger-action `config.json` with `listen_addr`, optional `webhook_path`, `grafana` verification settings, and ordered `routes`. |
| Prompt files | Inbound | Go `text/template` files under `$HERDR_PLUGIN_CONFIG_DIR/prompts/`, referenced by relative filename from route `prompt_file` and rendered with event fields. |
| Dedupe state file | Inbound / outbound | JSON map at `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json`, mode `0600`, atomic temp-file-plus-rename writes. |
| Telegram sendMessage | Outbound | HTTPS `POST` with JSON body `chat_id`, `text`, and `disable_web_page_preview: true`. |
| Herdr CLI config-dir query | Build/configuration time | `herdr plugin config-dir my-herdr-plugins.telegram-notify` and `herdr plugin config-dir my-herdr-plugins.trigger-action` print the plugin config directories. |
| Ansible Vault and playbook | Configuration time | `ansible-vault edit` and `ansible-playbook playbook.yml` run locally from `ansible/`; the playbook renders configs, copies `ansible/prompts/`, and installs the systemd user unit. |

## Scope

| In scope | Out of scope |
|----------|--------------|
| Plugin source, Go modules, tests, manifests, READMEs, committed plugin `vendor/` trees, shared helpers under `shared/`, and systemd unit templates | Herdr runtime implementation and agent lifecycle |
| Outbound Telegram `sendMessage` notification on `done` only | Telegram polling, replies, commands, or other Bot API methods |
| Grafana webhook verification, firing-alert parsing, ordered routing, persistent dedupe, and `spawn_agent` execution | Grafana polling, Grafana Live/socket integration, resolved-alert handling, or triggers other than Grafana |
| Trigger-action service lifecycle through the Herdr startup hook, launcher, systemd user service, and socket watchdog | Named Herdr sessions, multiple Herdr servers, macOS/launchd, or Windows support |
| Encrypted credential storage and local config, prompt, and unit rendering | Installing, linking, enabling, or starting plugins or modifying the user's real Herdr or systemd configuration automatically |
| Per-plugin Ansible tasks and templates | Third-party Go modules, remote shared modules, or runtime-loaded plugin extensions |
| Docs-as-code site with tutorials, guides, reference, explanation, arc42, ADRs, and runbooks | Publishing the repository, creating remotes, CI pipelines, or installing plugins |

!!! warning "TODO"
    Formal protocol versioning and schema files for the Grafana webhook payload and Herdr CLI envelopes are not yet defined. Add them if external consumers or additional triggers need stable wire contracts.
