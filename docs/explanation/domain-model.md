# Domain Model

This page explains the concepts that the repository and its `telegram-notify` plugin are built around, and how those concepts relate to each other. Terms are collected in the [Glossary](../glossary.md).

## Plugin as the unit of ownership

The repository is a monorepo, but its unit of ownership is the individual plugin. A plugin is a directory under `plugins/<name>/` that Herdr can install from a GitHub subdirectory as a complete checkout. Because Herdr treats the manifest directory as the plugin root, everything the plugin needs to build and run lives inside that directory: its Go module, its manifest, its tests, its README, and any committed `vendor/` packages. Cross-plugin helpers live in the repository's shared module ([glossary](../glossary.md)) under `shared/` and are copied into each plugin by `go mod vendor`; the committed vendor tree keeps each plugin directory a complete checkout while giving shared helpers one source of truth.

## Manifest as the contract with Herdr

A plugin declares its identity and behaviour in `herdr-plugin.toml`. The manifest tells Herdr the plugin's id, display name, version, minimum Herdr version, supported platforms, build command, and event hooks. For `telegram-notify`, the manifest declares one event hook on `pane.agent_status_changed` that runs the compiled Go binary.

The manifest is the boundary between the repository and the Herdr runtime. Inside the plugin, Go code owns parsing, formatting, and network calls; outside it, Herdr owns event detection and process invocation. The plugin does not poll Herdr or call its CLI at runtime.

## Events, statuses, and the meaning of done

Herdr emits plugin events as JSON payloads in environment variables. The event relevant to `telegram-notify` is `pane.agent_status_changed`, whose `data` object carries the pane's `agent_status` together with identifiers and agent labels. Herdr's status vocabulary includes `working`, `blocked`, `idle`, `done`, and `unknown`.

The `done` status has a specific meaning: the agent is idle and its completion has not been marked seen. When the user is already viewing the completion in the active tab, Herdr marks it seen and reports `idle` instead. Filtering on `done` therefore encodes the user's actual requirement — notify only about finished work the user has not seen — without the plugin maintaining any seen-state of its own. `blocked` is a different condition and intentionally does not notify.

A context snapshot accompanies the event in `HERDR_PLUGIN_CONTEXT_JSON`. It carries user-facing labels for the workspace and tab, plus focused-pane information. The event's agent status decides whether a notification happens; the context supplies the human-readable location for the message.

## Notification content

A notification is a short text message built from the event and context. The agent label is chosen by fallback: `display_agent` from the event, then `agent`, then `focused_pane_agent` from the context, and finally the literal `Agent`. The location line similarly falls back from workspace label to workspace id and from tab label to tab id, joining whatever is available with ` · `. When no location data exists, the line is omitted. These fallbacks keep the message useful even when Herdr's optional fields are absent.

## Credentials, configuration, and rendering

The plugin needs two credentials at runtime: a Telegram bot token and a chat id. They are kept separate from the plugin source. The repository stores them encrypted in Ansible Vault, and an Ansible playbook renders them into the Herdr-assigned config directory as `config.json`. At runtime the plugin only knows about the config directory injected by Herdr; it does not know about Ansible or the vault.

This separation gives each side a single concern. The plugin has a simple JSON contract (`telegram_bot_token` and `telegram_chat_id`) and reads it on every invocation. The repository's Ansible layer owns secret encryption, validation, directory discovery, and file permissions. Because the plugin rereads the file each time it runs, rotating credentials requires re-running the playbook but not restarting Herdr.

## Concept relationships

```mermaid
graph LR
    Owner["Repository owner"] -->|encrypts| Vault["Ansible Vault"]
    Vault -->|vars| Playbook["Ansible playbook"]
    Playbook -->|renders config.json| ConfigDir["Herdr plugin config directory"]
    ConfigDir -->|read on invocation| Plugin["telegram-notify plugin"]
    Herdr["Herdr runtime"] -->|pane.agent_status_changed + context| Plugin
    Plugin -->|done status only| BotAPI["Telegram Bot API"]
    BotAPI -->|message| Chat["Telegram chat"]
```

The two inputs to the plugin are independent: Herdr supplies the event and context, while the rendered config directory supplies credentials. When the event is not `done`, the plugin exits successfully without consulting the context or the Telegram API, which is the key gating behaviour explored in the [Request Lifecycle](request-lifecycle.md).
