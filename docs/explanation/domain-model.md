# Domain Model

This page explains the concepts that the repository and its `telegram-notify` plugin are built around, and how those concepts relate to each other. Terms are collected in the [Glossary](../glossary.md).

## Plugin as the unit of ownership

The repository is a monorepo, but its unit of ownership is the individual plugin. A plugin is a directory under `plugins/<name>/` that Herdr can install from a GitHub subdirectory. Herdr clones the entire repository into its managed checkout and sets the plugin root to the manifest directory, so the repository-root Go module and shared packages are available during the plugin build. Plugin source lives in the root module under `plugins/<name>/`, shared helpers live under `shared/` ([glossary](../glossary.md)), and each plugin keeps its own manifest, tests, README, and runtime identity without duplicated source files.

## Manifest as the contract with Herdr

A plugin declares its identity and behaviour in `herdr-plugin.toml`. The manifest tells Herdr the plugin's id, display name, version, minimum Herdr version, supported platforms, build command, and event hooks. For `telegram-notify`, the manifest declares one event hook on `pane.agent_status_changed` that runs the compiled Go binary.

The manifest is the boundary between the repository and the Herdr runtime. Inside the plugin, Go code owns parsing, formatting, state checks, detail extraction, and network calls; outside it, Herdr owns event detection, process invocation, the live agent state exposed through its CLI, and the [`herdr agent read`](../glossary.md) terminal view. The plugin does not poll Herdr continuously; on a `done` or `blocked` event it uses `herdr agent get` to confirm that the status is still current and to obtain the agent's `name`, `cwd`, and `agent_session` metadata.

## Events, statuses, and the meaning of done

Herdr emits plugin events as JSON payloads in environment variables. The event relevant to `telegram-notify` is `pane.agent_status_changed`, whose `data` object carries the pane's `agent_status` together with identifiers and agent labels. Herdr's status vocabulary includes `working`, `blocked`, `idle`, `done`, and `unknown`.

The `done` status has a specific meaning: the agent is idle and its completion has not been marked seen. When the user is already viewing the completion in the active tab, Herdr marks it seen and reports `idle` instead. Filtering on `done` therefore encodes the user's actual requirement — notify about finished work the user has not seen — without the plugin maintaining any seen-state of its own.

The `blocked` status means the agent is waiting at a recognized approval or question UI that needs input. It is a different condition from `done` (the agent has not finished; it needs the user to respond), but it is also useful to hear about when the user is away from Herdr. Both `done` and `blocked` notifications are therefore delayed by the same five minutes: an immediate notification can be distracting while the user is still in the middle of reviewing, prompting, or an agent may unblock momentarily, while the unchanged-state check keeps the alert relevant. Statuses other than `done` and `blocked`, including `working`, `idle`, and `unknown`, stay ignored.

On a `done` or `blocked` event, `telegram-notify` reads the agent state, including Herdr's `state_change_seq`, and waits five minutes. It then reads the state again and notifies only if the agent is still in that same status with the same sequence number. If the user viewed the completion, the agent moved to another status or repeated the same status after an intervening change, or the pane closed during the delay, the notification is skipped. The sequence comparison distinguishes the original state change from a fresh one that happens after an intervening status change. After the final state check passes, the plugin gathers optional notification detail without changing the gating outcome: it reads the bounded tail of the pi [`agent transcript`](../glossary.md) when `agent_session.kind` is `path`, and for blocked agents or when no transcript assistant text is found it reads a cleaned [`terminal snapshot`](../glossary.md) through `herdr agent read`.

A context snapshot accompanies the event in `HERDR_PLUGIN_CONTEXT_JSON`. It carries user-facing labels for the workspace and tab, plus focused-pane information. The event's agent status decides whether a notification is considered; the context supplies the human-readable location for the message.

## Notification content

A notification is a plain-text message built from the event, context, live agent state, and optional details. The agent label is chosen by fallback: `display_agent` from the event, then `agent`, then `focused_pane_agent` from the context, and finally the literal `Agent`. The location line similarly falls back from workspace label to workspace id and from tab label to tab id, joining whatever is available with ` · `. When no location data exists, the line is omitted. These fallbacks keep the message useful even when Herdr's optional fields are absent.

After the existing first line and location line, optional details appear in fixed order: `Project:` from `cwd` (tail-truncated to 200 UTF-16 units); `Name:` when the agent's Herdr name differs from the displayed label; `Task:` from the latest user prompt in the [agent transcript](../glossary.md) condensed to one line and head-truncated to 300 UTF-16 units; `Reply:` for `done` or `Last message:` for `blocked` from the latest assistant text in the transcript, preserving line breaks and head-truncated to 1200 UTF-16 units; and `Screen:` from the cleaned [terminal snapshot](../glossary.md), keeping the last 12 non-empty lines and tail-truncating to 600 UTF-16 units. The whole message is head-truncated to 4000 UTF-16 units so it stays below Telegram's 4096-character limit. Transcript and screen reads are fail-soft: unavailable or malformed data omits the affected lines instead of failing the notification. See the [Configuration Reference](../reference/configuration.md#message-format) for exact fallbacks and limits.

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
    Plugin -->|herdr agent get status, seq, cwd, session| Herdr
    Plugin -->|herdr agent read for blocked or fallback screen| Herdr
    Transcript[("Pi session transcript JSONL")] -->|bounded tail read| Plugin
    Plugin -->|after 5 min if still done or blocked and unchanged, with fail-soft details| BotAPI["Telegram Bot API"]
    BotAPI -->|message| Chat["Telegram chat"]
```

The inputs to the plugin are separate: Herdr supplies the event, context, live agent state, and terminal screen, the local pi session file supplies transcript details when available, and the rendered config directory supplies credentials. When the event status is neither `done` nor `blocked`, the plugin exits successfully without consulting the context, Herdr's CLI, the transcript, or the Telegram API. For a `done` or `blocked` event, a five-minute wait and a second state read gate whether the Telegram API is contacted; details are gathered only after that gate, as explored in the [Request Lifecycle](request-lifecycle.md).
