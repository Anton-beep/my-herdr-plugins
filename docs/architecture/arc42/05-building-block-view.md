# 05 Building Block View

## Level 1: repository and plugin decomposition

```mermaid
graph TD
    HerdrRuntime["Herdr runtime"] -->|runs event hook| Entry["cmd/telegram-notify<br/>main.go"]
    Entry --> ConfigPkg["internal/config<br/>Config, Load"]
    Entry --> NotifyPkg["internal/notify<br/>Sender, Handle"]
    Entry --> TelegramPkg["internal/telegram<br/>Client, SendMessage"]
    ConfigFile[("HERDR_PLUGIN_CONFIG_DIR/config.json")] --> ConfigPkg
    NotifyPkg --> HerdrPkg["internal/herdr<br/>Event, Context, ParseEvent, ParseContext, ShouldNotify, FormatMessage"]
    NotifyPkg -->|Sender interface| TelegramPkg
    TelegramPkg -->|HTTPS POST sendMessage| BotAPI["Telegram Bot API"]
    Ansible["ansible/<br/>playbook.yml + templates + Vault vars"] -->|renders config.json| ConfigFile
    Ansible -->|herdr plugin config-dir| HerdrRuntime
    Docs["docs/ + mkdocs.yml<br/>Zensical documentation"] -.-> Entry
```

## Building blocks

| Building block | Location | Responsibility | Key interfaces |
|----------------|----------|----------------|----------------|
| Plugin entrypoint | `plugins/telegram-notify/cmd/telegram-notify/main.go` | Reads `HERDR_PLUGIN_CONFIG_DIR`, load config, invokes the notification handler, logs errors with prefix `telegram-notify: `, exits `0` or `1`. | `run() error`; process exit status. |
| Config loader | `plugins/telegram-notify/internal/config/config.go` | Reads and decodes `config.json`, trims whitespace from credentials, rejects empty values without echoing secrets. | `Config{TelegramBotToken, TelegramChatID}`, `Load(path) (Config, error)`. |
| Herdr payload adapter | `plugins/telegram-notify/internal/herdr/herdr.go` | Decodes event and context JSON, evaluates the `done` status gate, formats the notification message with agent and location fallbacks. | `Event`, `EventData`, `Context`, `ParseEvent`, `ParseContext`, `ShouldNotify`, `FormatMessage`. |
| Notification handler | `plugins/telegram-notify/internal/notify/notify.go` | Orchestrates parsing, status gating, lazy context parsing, message formatting, and sender invocation. | `Sender` interface (`SendMessage`), `Handle(ctx, cfg, eventJSON, contextJSON, sender) (bool, error)`. |
| Telegram client | `plugins/telegram-notify/internal/telegram/client.go` | Sends JSON `sendMessage` requests to the Telegram Bot API with a 10-second timeout, caps error bodies, and redacts token-bearing URLs from transport errors. | `Client{BaseURL, HTTPClient}`, `NewClient()`, `SendMessage(ctx, token, chatID, text) error`. |
| Plugin manifest | `plugins/telegram-notify/herdr-plugin.toml` | Declares plugin identity, minimum Herdr version, platforms, build command, and `pane.agent_status_changed` event hook. | Herdr plugin manifest schema. |
| Ansible configuration layer | `ansible/` (`ansible.cfg`, `inventory.yml`, `playbook.yml`, `group_vars/all/vault.yml`, `templates/telegram-notify-config.json.j2`) | Encrypts and validates Telegram credentials, queries the plugin config directory through Herdr, creates the directory with mode `0700`, and renders `config.json` with mode `0600`. | Playbook tags `telegram-notify`; vars `vault_telegram_bot_token`, `vault_telegram_chat_id`, `herdr_bin`. |
| Documentation system | `docs/`, `docs/.nav.yml`, `mkdocs.yml`, `docs/requirements.txt` | Publishes docs-as-code content organized by Diátaxis, arc42, ADRs, and runbooks with Zensical. | Zensical build and serve commands; awesome-nav navigation files. |

## Dependency rules

- `internal/notify` depends on `internal/config` for the `Config` value type and on `internal/herdr` for payload models and formatting.
- `internal/notify` depends on an abstract `Sender`, not on `internal/telegram`; `cmd/telegram-notify` wires the concrete `telegram.NewClient()` implementation.
- `internal/config`, `internal/herdr`, and `internal/telegram` do not import each other or `internal/notify`.
- Each plugin remains its own Go module. No file or package under `plugins/<name>/` imports from another plugin or from the repository root.

## Extension points

New plugins follow the same pattern: a manifest at the plugin root, a thin `cmd/<name>/main.go`, focused `internal/` packages with colocated tests, and independent `go.mod`. See [Add a New Plugin](../../how-to/add-a-plugin.md).
