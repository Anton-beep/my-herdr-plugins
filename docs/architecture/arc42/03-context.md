# 03 Context and Scope

## System boundary

The system in scope is the **Herdr Plugins repository**: the source code, manifests, tests, Ansible configuration, and documentation for the repository's plugins. Its runtime deliverable for the first plugin is the `telegram-notify` Go binary, launched by Herdr as an event-hook command. Herdr itself, the Telegram Bot API, and the user's Telegram chat are external systems.

The C4 Level 1 context diagram is in [Diagrams](../diagrams/index.md).

## Actors and external systems

| Actor or system | Type | Interaction with the repository |
|-----------------|------|---------------------------------|
| User / repository owner | Person | Runs coding agents in Herdr, receives Telegram notifications, develops the plugins, and maintains the repository. |
| Maintainer / operator | Person | Edits encrypted vault credentials and runs the Ansible playbook to render plugin configuration. |
| Herdr runtime | External software system | Emits `pane.agent_status_changed` events, injects plugin environment variables, launches `./bin/telegram-notify`, answers `herdr plugin config-dir`, and serves `herdr agent get` state queries. |
| Herdr plugin config directory | External data store | Receives rendered `config.json` from Ansible and supplies `$HERDR_PLUGIN_CONFIG_DIR/config.json` to the plugin. |
| Telegram Bot API | External software system | Receives outbound `POST /bot<token>/sendMessage` requests and delivers messages. |
| Telegram chat | External system | Displays the notification message to the user. |
| Ansible Vault file | Repository configuration | Stores encrypted Telegram credentials and is decrypted by the playbook using the local vault password. |

## External interfaces

| Interface | Direction | Protocol / format |
|-----------|-----------|-------------------|
| Herdr event hook invocation | Inbound | Process execution with JSON payloads in `HERDR_PLUGIN_EVENT_JSON` and `HERDR_PLUGIN_CONTEXT_JSON`, plus `HERDR_PLUGIN_CONFIG_DIR`. |
| Plugin config file | Inbound | JSON file `config.json` with string keys `telegram_bot_token` and `telegram_chat_id`. |
| Telegram sendMessage | Outbound | HTTPS `POST` with JSON body `chat_id`, `text`, and `disable_web_page_preview: true`. |
| Herdr CLI config-dir query | Build/configuration time | `herdr plugin config-dir my-herdr-plugins.telegram-notify` prints the plugin config directory. |
| Herdr CLI agent state query | Outbound/read at runtime | `herdr agent get <pane_id>` via `HERDR_BIN_PATH` (or `herdr` on `PATH`) returns JSON with `agent_status` and `state_change_seq` before and after the 5-minute wait. |
| Ansible Vault and playbook | Configuration time | `ansible-vault edit` and `ansible-playbook playbook.yml` run locally from `ansible/`. |

## Scope

| In scope | Out of scope |
|----------|--------------|
| Plugin source, Go module, tests, manifest, and README | Herdr runtime implementation and agent lifecycle |
| Outbound Telegram `sendMessage` notification on `done` after a 5-minute live-state recheck | Telegram polling, replies, commands, or other Bot API methods |
| Encrypted credential storage and local config rendering | Managing the user's real Herdr configuration automatically |
| Per-plugin Ansible tasks and config templates | Shared Go modules across plugins |
| Docs-as-code site with tutorials, guides, reference, explanation, arc42, ADRs, and runbooks | Publishing the repository, creating remotes, CI pipelines, or installing plugins |

!!! warning "TODO"
    Add a formal interface specification if future plugins introduce additional event hooks, external APIs, or config formats.
