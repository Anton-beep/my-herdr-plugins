# Diagrams

Diagrams in this repository are Mermaid code blocks embedded in Markdown; binary diagram images are not committed. This page holds the C4 Level 1 System Context diagram for Herdr Plugins, the `telegram-notify` plugin, and the trigger-origin reporting flow. Building blocks are described in [05 Building Block View](../arc42/05-building-block-view.md).

| Diagram | Description |
|---------|-------------|
| [C4 Level 1: System Context](#c4-level-1-system-context) | Shows users, the Herdr Plugins system boundary, Herdr runtime, config and origin stores, and Telegram systems. |

## C4 Level 1: System Context

```mermaid
graph LR
    User["👤 User / Repository Owner<br/>[Person]<br/>Runs coding agents and receives notifications"]
    Maintainer["👤 Maintainer / Operator<br/>[Person]<br/>Edits vault and runs Ansible"]

    subgraph Repo["Herdr Plugins repository [Software System]"]
        Plugin["telegram-notify plugin<br/>[Container: Go binary]"]
        TriggerPlugin["trigger-action plugin<br/>[Container: Go service + panel]"]
        ConfigTool["Ansible playbook + vars + Vault vars<br/>[Container: local configuration]"]
        Docs["Documentation site<br/>[Container: Zensical static site]"]
    end

    Herdr["Herdr runtime<br/>[External Software System]"]
    ConfigDir[("Herdr plugin config directory<br/>[External Data Store]")]
    OriginStore[("Shared agent origin dir<br/>[External Data Store]")]
    Transcript[("Pi session JSONL transcript<br/>[External Data Store]")]
    TelegramAPI["Telegram Bot API<br/>[External Software System]"]
    TelegramChat["Telegram chat<br/>[External System]"]

    User -->|works with coding agents in| Herdr
    Maintainer -->|edits encrypted credentials| ConfigTool
    ConfigTool -->|queries config directory path| Herdr
    ConfigTool -->|renders config.json mode 0600| ConfigDir
    ConfigTool -->|creates origin dir mode 0700| OriginStore
    Herdr -->|pane.agent_status_changed event + context env vars| Plugin
    Herdr -->|startup hook and signed alert webhooks| TriggerPlugin
    TriggerPlugin -->|writes per-pane origin after prompt| OriginStore
    OriginStore -->|reads and deletes after recheck| Plugin
    Plugin -->|herdr agent get status/metadata + herdr agent read 200-line origin output and 80-line screen| Herdr
    Transcript -->|bounded tail read when session kind is path| Plugin
    ConfigDir -->|config.json credentials and agent_origin_dir| Plugin
    Plugin -->|HTTPS POST sendMessage after 5 min if still done or blocked and unchanged| TelegramAPI
    TelegramAPI -->|delivers notification| TelegramChat
    TelegramChat -->|message seen by| User
    Maintainer -->|previews/edits docs| Docs
```

## Legend

| Notation | Meaning |
|----------|---------|
| `👤 ... [Person]` | Human actor who interacts with the system. |
| `subgraph ... [Software System]` | Software system in scope: the Herdr Plugins repository's deliverables and configuration tooling. |
| `[Container: ...]` | Major deployable unit or configuration component inside the system boundary. |
| `[External Software System]` | System outside the repository boundary that the system integrates with. |
| `[External Data Store]` | Filesystem directory managed by Herdr and written by the Ansible playbook. |
| `[External System]` | External destination that presents notifications to a person. |
| `-->` with label | Runtime interaction or data flow between two elements; arrow direction indicates the direction of the interaction or data. |
| `-.->` | Supporting or development-time relationship. |

## Reading the diagram

The plugins have independent inputs: Herdr supplies the event and context environment variables and answers the live `herdr agent get` state/metadata checks, `herdr agent read` origin-output reads, and `herdr agent read --lines 80` screen details; the local pi session transcript supplies optional task and assistant text; and the rendered `config.json` supplies credentials and the shared origin directory path. `trigger-action` writes a per-pane origin record after submitting an alert prompt, and `telegram-notify` reads it after its 5-minute recheck so the Telegram message can show what triggered the agent and, for `done`, its recent output, alongside task/message/blocked-screen details. Detail reads are fail-soft and bounded. Both plugins' only outbound internet interaction is the HTTPS `sendMessage` call to the Telegram Bot API. Credential and origin-directory configuration happens locally through Ansible Vault and the Herdr CLI, separately from runtime event handling. See [Runtime View](../arc42/06-runtime-view.md) for the sequence of calls.
