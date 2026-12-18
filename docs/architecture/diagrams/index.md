# Diagrams

Diagrams in this repository are Mermaid code blocks embedded in Markdown; binary diagram images are not committed. This page holds the C4 Level 1 System Context diagram for Herdr Plugins and the `telegram-notify` plugin. Building blocks are described in [05 Building Block View](../arc42/05-building-block-view.md).

| Diagram | Description |
|---------|-------------|
| [C4 Level 1: System Context](#c4-level-1-system-context) | Shows users, the Herdr Plugins system boundary, Herdr runtime, config directory, and Telegram systems. |

## C4 Level 1: System Context

```mermaid
graph LR
    User["👤 User / Repository Owner<br/>[Person]<br/>Runs coding agents and receives notifications"]
    Maintainer["👤 Maintainer / Operator<br/>[Person]<br/>Edits vault and runs Ansible"]

    subgraph Repo["Herdr Plugins repository [Software System]"]
        Plugin["telegram-notify plugin<br/>[Container: Go binary]"]
        ConfigTool["Ansible playbook + vars + Vault vars<br/>[Container: local configuration]"]
        Docs["Documentation site<br/>[Container: Zensical static site]"]
    end

    Herdr["Herdr runtime<br/>[External Software System]"]
    ConfigDir[("Herdr plugin config directory<br/>[External Data Store]")]
    TelegramAPI["Telegram Bot API<br/>[External Software System]"]
    TelegramChat["Telegram chat<br/>[External System]"]

    User -->|works with coding agents in| Herdr
    Maintainer -->|edits encrypted credentials| ConfigTool
    ConfigTool -->|queries config directory path| Herdr
    ConfigTool -->|renders config.json mode 0600| ConfigDir
    Herdr -->|pane.agent_status_changed event + context env vars| Plugin
    Plugin -->|herdr agent get status, seq, cwd, session metadata| Herdr
    Plugin -->|herdr agent read for blocked or fallback screen| Herdr
    Transcript[("Pi session JSONL transcript")] -->|bounded tail read| Plugin
    ConfigDir -->|config.json credentials| Plugin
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

The plugin has two independent inputs: Herdr supplies the event and context environment variables, answers the live `herdr agent get` state/metadata checks, and provides `herdr agent read` terminal snapshots when needed, while the local pi session transcript supplies optional task and assistant text and the rendered `config.json` supplies credentials. Its only outbound interaction with the internet is the HTTPS `sendMessage` call to the Telegram Bot API, made only when a `done` or `blocked` event remains in the same status unchanged after 5 minutes; detail reads are fail-soft and bounded. Credential configuration happens locally through Ansible Vault and the Herdr CLI, separately from runtime event handling. See [Runtime View](../arc42/06-runtime-view.md) for the sequence of calls.
