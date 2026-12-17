# 05 Building Block View

## Level 1: repository and plugin decomposition

```mermaid
flowchart TD
    HerdrRuntime["Herdr runtime"]
    BotAPI["Telegram Bot API"]
    Grafana["Grafana"]
    Systemd["systemd --user"]
    Ansible["ansible/<br/>playbook.yml, templates, Vault vars, prompts"]
    Docs["docs/ + mkdocs.yml<br/>Zensical documentation"]

    subgraph SharedModule["shared/ packages (root Go module)"]
        SharedConfigfile["configfile<br/>Read, Decode, DecodeStrict"]
        SharedAtomicfile["atomicfile<br/>WriteFile"]
        SharedExecutil["executil<br/>CommandContext, CapOutput"]
    end

    subgraph TelegramPlugin["plugins/telegram-notify"]
        TelegramEntry["cmd/telegram-notify<br/>main.go"]
        TelegramConfig["internal/config<br/>Config, Load"]
        TelegramNotify["internal/notify<br/>Sender, Handle"]
        TelegramHerdr["internal/herdr<br/>Event, Context, ParseEvent, ParseContext, ShouldNotify, FormatMessage"]
        TelegramClient["internal/telegram<br/>Client, SendMessage"]
        TelegramEntries["herdr-plugin.toml"]
    end

    subgraph TriggerActionPlugin["plugins/trigger-action"]
        TriggerEntry["cmd/trigger-action<br/>main.go: serve, ensure-service"]
        TriggerService["internal/service<br/>Ensure, Watchdog, Ping"]
        TriggerGrafana["internal/grafana<br/>Trigger, Verifier, ParseEvents"]
        TriggerEngine["internal/engine<br/>Engine, HandleEvents"]
        TriggerRouter["internal/router<br/>Router, Invocation"]
        TriggerAction["internal/action<br/>Action, Registry"]
        SpawnAgent["internal/action/spawnagent<br/>spawn_agent"]
        TriggerClient["internal/herdr<br/>Client"]
        TriggerDedupe["internal/dedupe<br/>Store"]
        TriggerPrompt["internal/prompt + render<br/>Store, Template"]
        TriggerContracts["internal/config + event + trigger"]
        TriggerEntries["herdr-plugin.toml"]
    end

    ConfigFile[("HERDR_PLUGIN_CONFIG_DIR<br/>config.json + prompts/")]
    StateFile[("HERDR_PLUGIN_STATE_DIR<br/>run-service.sh + grafana_dedupe.json")]
    UnitFile[("systemd user unit<br/>herdr-trigger-action-plugin.service")]

    HerdrRuntime -->|pane.agent_status_changed event hook| TelegramEntry
    TelegramEntry --> TelegramConfig
    TelegramEntry --> TelegramNotify
    TelegramNotify --> TelegramHerdr
    TelegramNotify -->|Sender interface| TelegramClient
    TelegramClient -->|HTTPS POST sendMessage| BotAPI

    HerdrRuntime -->|startup hook ensure-service| TriggerEntry
    TriggerEntry --> TriggerService
    TriggerEntry --> TriggerGrafana
    TriggerEntry --> TriggerEngine
    TriggerEntry --> TriggerRouter
    TriggerEntry --> TriggerAction
    TriggerEntry --> TriggerClient
    TriggerEntry --> TriggerDedupe
    TriggerEntry --> TriggerPrompt
    TriggerEntry --> TriggerContracts
    TriggerAction --> SpawnAgent
    TriggerGrafana -->|normalized event batches| TriggerEngine
    TriggerEngine --> TriggerRouter
    TriggerEngine --> TriggerAction
    TriggerEngine --> TriggerDedupe
    TriggerEngine --> TriggerContracts
    SpawnAgent --> TriggerPrompt
    SpawnAgent --> TriggerClient
    TriggerClient -->|CLI workspace/tab/agent commands| HerdrRuntime
    TriggerService -->|writes launcher| StateFile
    TriggerService -->|systemctl restart unit| Systemd
    Systemd -->|ExecStart launcher: trigger-action serve| TriggerEntry
    Grafana -->|signed POST webhook| TriggerGrafana

    Ansible -->|renders config.json| ConfigFile
    Ansible -->|copies prompts| ConfigFile
    Ansible -->|renders unit| UnitFile
    UnitFile --> Systemd
    Ansible -->|herdr plugin config-dir| HerdrRuntime
    ConfigFile --> TelegramConfig
    ConfigFile --> TriggerContracts
    ConfigFile --> TriggerPrompt
    StateFile --> TriggerDedupe
    TelegramConfig --> SharedConfigfile
    TriggerContracts --> SharedConfigfile
    TriggerDedupe --> SharedAtomicfile
    TriggerService --> SharedAtomicfile
    TriggerEntry --> SharedExecutil
    TriggerClient --> SharedExecutil
    Docs -.-> TelegramEntry
    Docs -.-> TriggerEntry
```

## Building blocks

| Building block | Location | Responsibility | Key interfaces |
|----------------|----------|----------------|----------------|
| Plugin entrypoint | `plugins/telegram-notify/cmd/telegram-notify/main.go` | Reads `HERDR_PLUGIN_CONFIG_DIR`, load config, invokes the notification handler, logs errors with prefix `telegram-notify: `, exits `0` or `1`. | `run() error`; process exit status. |
| Config loader | `plugins/telegram-notify/internal/config/config.go` | Reads and decodes `config.json` through `shared/configfile`, trims whitespace from credentials, rejects empty values without echoing secrets. | `Config{TelegramBotToken, TelegramChatID}`, `Load(path) (Config, error)`. |
| Herdr payload adapter | `plugins/telegram-notify/internal/herdr/herdr.go` | Decodes event and context JSON, evaluates the `done` status gate, formats the notification message with agent and location fallbacks. | `Event`, `EventData`, `Context`, `ParseEvent`, `ParseContext`, `ShouldNotify`, `FormatMessage`. |
| Notification handler | `plugins/telegram-notify/internal/notify/notify.go` | Orchestrates parsing, status gating, lazy context parsing, message formatting, and sender invocation. | `Sender` interface (`SendMessage`), `Handle(ctx, cfg, eventJSON, contextJSON, sender) (bool, error)`. |
| Telegram client | `plugins/telegram-notify/internal/telegram/client.go` | Sends JSON `sendMessage` requests to the Telegram Bot API with a 10-second timeout, caps error bodies, and redacts token-bearing URLs from transport errors. | `Client{BaseURL, HTTPClient}`, `NewClient()`, `SendMessage(ctx, token, chatID, text) error`. |
| Plugin manifest | `plugins/telegram-notify/herdr-plugin.toml` | Declares plugin identity, minimum Herdr version, platforms, build command, and `pane.agent_status_changed` event hook. | Herdr plugin manifest schema. |
| Trigger-action entrypoint | `plugins/trigger-action/cmd/trigger-action/main.go` | Dispatches `serve` and `ensure-service`, requires the plugin environment variables, wires config, prompt store, Herdr client, action registry, router, dedupe store, engine, Grafana trigger, and watchdog, and maps shutdown and errors to exit status. | `run(args, getenv) error`; `serve` and `ensure-service` subcommands; `trigger-action: ` stderr prefix. |
| Trigger-action contracts | `plugins/trigger-action/internal/config/config.go`, `internal/event/event.go`, `internal/trigger/trigger.go` | Loads and validates `config.json` through strict `shared/configfile` decoding with defaults and unknown-field rejection; defines normalized `Event{Source, Kind, ID, Fields}`; defines `Trigger` (`Name`, `Run`) and `Handler` interfaces. | `config.Load`, `event.Event`, `trigger.Trigger`, `trigger.Handler`. |
| Grafana trigger | `plugins/trigger-action/internal/grafana/` | Serves only the configured path with `POST` and a 1 MiB body limit; verifies hex HMAC-SHA256 on the raw body with optional timestamp skew in constant time; parses Alertmanager/Grafana payloads, emits one event per firing alert, ignores resolved alerts, and maps batch errors to `500` or `503`. | `NewTrigger`, `Trigger.Run`, `Trigger.Handler`, `Verifier.Verify`, `ParseEvents`, `ParseResult`. |
| Engine | `plugins/trigger-action/internal/engine/engine.go` | Serializes event batches under a mutex, checks and refreshes dedupe keys, routes events, prepares every selected action before executing any action, executes sequentially and stops at the first failure, and bounds each action to 90 seconds on a detached base context. | `Engine`, `New`, `HandleEvents(ctx, events) error`. |
| Router | `plugins/trigger-action/internal/router/router.go` | Validates every configured route's action and raw params at startup, preserves config order, matches exact dotted field paths, and returns the first matching invocation. | `Router`, `New(routes, registry)`, `Route(event) (Invocation, bool)`. |
| Action registry and `spawn_agent` | `plugins/trigger-action/internal/action/`, `internal/action/spawnagent/` | Defines the `Action` contract (`Name`, `Validate`, `Prepare`, `Execute`) and registry; `spawn_agent` decodes and renders params and the prompt file, validates workspace/cwd/agent kind/agent name and render output before side effects, and executes the Herdr workspace/tab/agent CLI sequence with live-name collision suffixes. | `action.Action`, `action.Request`, `action.Registry`, `spawnagent.New`, `Params`. |
| Prompt and template rendering | `plugins/trigger-action/internal/prompt/store.go`, `internal/render/render.go` | Resolves safe relative prompt filenames under the runtime prompts directory, rejects empty names, absolute paths, traversal, and non-regular files, caches compiled templates per process, compiles `text/template` with `missingkey=zero`, and rejects unknown top-level template fields during rendering. | `prompt.Store`, `prompt.NewStore`, `Store.Load`, `render.Template`, `render.Compile`, `Template.Render`. |
| Herdr CLI client | `plugins/trigger-action/internal/herdr/client.go` | Executes `HERDR_BIN_PATH` (fallback `herdr`) without a shell, decodes JSON success envelopes, maps stderr JSON error envelopes, treats `server_not_running` as `ErrServerNotRunning`, and caps error stderr at 4096 bytes. | `Client`, `NewClient`, `ListWorkspaces`, `CreateWorkspace`, `CreateTab`, `ListAgents`, `StartAgent`, `PromptAgent`. |
| Dedupe store | `plugins/trigger-action/internal/dedupe/store.go` | Persists seen keys with last-seen UTC timestamps in a JSON state file with mode `0600` through `shared/atomicfile` writes, prunes entries older than 7 days on load and save, treats expired entries as absent on duplicate checks, refreshes timestamps on unexpired duplicate checks, and treats unreadable or corrupt state as a startup error. | `Store`, `Open(path)`, `Seen(key) (bool, error)`, `Record(key) error`, `TTL`. |
| Service lifecycle helpers | `plugins/trigger-action/internal/service/ensure.go`, `internal/service/watchdog.go` | `Ensure` validates hook environment, atomically writes the mode-`0700` launcher through `shared/atomicfile`, and restarts the unit via `systemctl --user restart` with no existence checks; `Watchdog` pings the default Herdr Unix socket every 5 seconds with a 2-second timeout and returns `ErrHerdrGone` after 4 consecutive failures. | `EnsureConfig`, `Ensure`, `UnitName`, `LauncherName`, `Watchdog`, `Ping`, `ErrHerdrGone`. |
| Trigger-action manifest | `plugins/trigger-action/herdr-plugin.toml` | Declares plugin identity, Linux-only platform, minimum Herdr version `0.9.5`, build command for `bin/trigger-action`, and startup hook `["./bin/trigger-action", "ensure-service"]` with no event hooks. | Herdr plugin manifest schema. |
| Shared JSON config helpers | `shared/configfile/configfile.go` | Reads config files and decodes JSON with permissive or strict validation while preserving plugin error wording. | `Read`, `Decode`, `DecodeStrict`. |
| Shared atomic file writer | `shared/atomicfile/atomicfile.go` | Creates parent directories with mode `0700`, writes a temp file in the target directory with the requested mode, and atomically renames it. | `WriteFile`. |
| Shared command helpers | `shared/executil/executil.go` | Builds `exec.Cmd` values with a bounded `WaitDelay` and caps retained command error output at 4096 bytes. | `CommandWaitDelay`, `CommandContext`, `CapOutput`. |
| Ansible configuration layer | `ansible/` (`ansible.cfg`, `inventory.yml`, `playbook.yml`, `group_vars/all/config.yml`, `group_vars/all/vault.yml`, `templates/telegram-notify-config.json.j2`, `templates/trigger-action-config.json.j2`, `templates/herdr-trigger-action-plugin.service.j2`, gitignored `prompts/`) | Encrypts and validates Telegram credentials and the Grafana HMAC secret, queries both plugin config directories through Herdr, renders `config.json` with mode `0600` in `0700` directories, copies prompt files into the runtime prompts directory with mode `0600`, renders the systemd user unit with mode `0644`, and reloads systemd user units only when the unit changed; never enables, starts, or restarts the service. | Playbook tags `telegram-notify` and `trigger-action`; docs/reference/trigger-action.md lists all vars. |
| Documentation system | `docs/`, `docs/.nav.yml`, `mkdocs.yml`, `docs/requirements.txt` | Publishes docs-as-code content organized by Diátaxis, arc42, ADRs, and runbooks with Zensical. | Zensical build and serve commands; awesome-nav navigation files. |

## Dependency rules

- `internal/notify` depends on `internal/config` for the `Config` value type and on `internal/herdr` for payload models and formatting.
- `internal/notify` depends on an abstract `Sender`, not on `internal/telegram`; `cmd/telegram-notify` wires the concrete `telegram.NewClient()` implementation.
- `internal/config`, `internal/herdr`, and `internal/telegram` in `telegram-notify` do not import each other or `internal/notify`.
- `internal/engine` depends on `internal/event`, `internal/action`, `internal/router`, and `internal/dedupe`; it does not import the Grafana trigger, concrete actions, or Herdr CLI packages.
- `internal/grafana` depends on `internal/config`, `internal/herdr` for `ErrServerNotRunning`, `internal/trigger`, and `internal/event` through payload parsing; it does not import the engine, router, or actions.
- `internal/action/spawnagent` depends on `internal/action`, `internal/herdr`, `internal/prompt`, and `internal/render`; `internal/prompt` depends on `internal/render`; the `internal/herdr` client and `internal/render` have no internal dependencies.
- `internal/dedupe` and `internal/service` are independent of the engine, trigger, and action packages. `cmd/trigger-action` is the composition root that wires concrete implementations.
- All plugin and shared packages belong to one repository-root Go module (`github.com/Anton-beep/my-herdr-plugins`). No file under `plugins/<name>/` imports another plugin, and no plugin uses third-party dependencies.
- `shared/configfile` is imported by both config loaders; `shared/atomicfile` by trigger-action dedupe and service writes; `shared/executil` by the trigger-action entrypoint and Herdr CLI client. Shared packages have one copy under `shared/`; Herdr's managed checkout retains the repository root so builds from `plugins/<name>/` resolve the root `go.mod`.

## Extension points

New plugins follow the same pattern: a manifest at the plugin root, a thin `cmd/<name>/main.go`, focused `internal/` packages with colocated tests, and packages added to the repository-root Go module. Plugins reuse cross-plugin helpers by importing packages from `shared/` directly; no nested `go.mod` or copied source is added. See [Add a New Plugin](../../how-to/add-a-plugin.md). The trigger-action engine exposes package-level extension points for new triggers, routers, and actions as described in the [Trigger Action Engine](../../explanation/trigger-action-engine.md#extension-points-and-current-limits) explanation page and the plugin README.
