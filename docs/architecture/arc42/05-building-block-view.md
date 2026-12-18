# 05 Building Block View

## Level 1: repository and plugin decomposition

```mermaid
flowchart TD
    HerdrRuntime["Herdr runtime"]
    BotAPI["Telegram Bot API"]
    Grafana["Grafana"]
    Systemd["systemd --user"]
    Ansible["ansible/<br/>playbook.yml, vars, templates, Vault vars, prompts"]
    Docs["docs/ + mkdocs.yml<br/>Zensical documentation"]

    subgraph SharedModule["shared/ packages (root Go module)"]
        SharedConfigfile["configfile<br/>Read, Decode, DecodeStrict"]
        SharedAtomicfile["atomicfile<br/>WriteFile"]
        SharedExecutil["executil<br/>CommandContext, CapOutput"]
        SharedAgentOrigin["agentorigin<br/>Origin, Store"]
        SharedAgentOutput["agentoutput<br/>Reader"]
        SharedTelegram["telegram<br/>Client, NewClient, SplitMessage"]
    end

    subgraph TelegramPlugin["plugins/telegram-notify"]
        TelegramEntry["cmd/telegram-notify<br/>main.go"]
        TelegramConfig["internal/config<br/>Config, Load"]
        TelegramNotify["internal/notify<br/>Handler, Handle, DefaultDelay, enrichMessage"]
        TelegramHerdr["internal/herdr<br/>Event, Context, AgentState, AgentSession, Details, ErrAgentNotFound, ParseEvent, ParseContext, ShouldNotify, IsDone, IsBlocked, SameStatus, FormatMessage"]
        TelegramCLI["internal/herdrcli<br/>Client, AgentState, AgentScreen"]
        TelegramTranscript["internal/transcript<br/>Messages, Read"]
        TelegramEntries["herdr-plugin.toml"]
    end

    subgraph TriggerActionPlugin["plugins/trigger-action"]
        TriggerEntry["cmd/trigger-action<br/>main.go: serve, ensure-service, panel"]
        TriggerService["internal/service<br/>Ensure, Watchdog, Ping"]
        TriggerGrafana["internal/grafana<br/>Trigger, Verifier, ParseEvents"]
        TriggerEngine["internal/engine<br/>Engine, HandleEvents"]
        TriggerRouter["internal/router<br/>Router, Invocation"]
        TriggerAction["internal/action<br/>Action, Registry"]
        SpawnAgent["internal/action/spawnagent<br/>spawn_agent"]
        IgnoreAction["internal/action/ignore<br/>ignore"]
        TriggerClient["internal/herdr<br/>Client"]
        TriggerDedupe["internal/dedupe<br/>Store"]
        TriggerPrompt["internal/prompt + render<br/>Store, Template"]
        TriggerSnapshot["internal/snapshot<br/>Store, Observer, ReadFile, Handler"]
        TriggerPanel["internal/panel<br/>Model, Update, View, Format"]
        TriggerContracts["internal/config + event + trigger"]
        TriggerEntries["herdr-plugin.toml"]
    end

    ConfigFile[("HERDR_PLUGIN_CONFIG_DIR<br/>config.json + prompts/")]
    TranscriptFile[("Pi session JSONL transcript<br/>agent_session.value when kind=path")]
    StateFile[("HERDR_PLUGIN_STATE_DIR<br/>run-service.sh + grafana_dedupe.json + runtime_state.json")]
    OriginDir[("agent_origin_dir<br/>per-pane origin files")]
    UnitFile[("systemd user unit<br/>herdr-trigger-action-plugin.service")]

    HerdrRuntime -->|pane.agent_status_changed event hook| TelegramEntry
    TelegramEntry --> TelegramConfig
    TelegramEntry --> TelegramNotify
    TelegramEntry --> SharedTelegram
    TelegramEntry --> SharedAgentOrigin
    TelegramEntry --> SharedAgentOutput
    TelegramEntry --> TelegramCLI
    TelegramEntry --> TelegramTranscript
    TelegramNotify --> TelegramHerdr
    TelegramNotify -->|Sender interface| SharedTelegram
    TelegramNotify -->|AgentOriginStore interface| SharedAgentOrigin
    TelegramNotify -->|AgentOutputReader interface| SharedAgentOutput
    TelegramNotify -->|AgentStatusReader interface| TelegramCLI
    TelegramNotify -->|AgentScreenReader interface| TelegramCLI
    TelegramNotify -->|ReadTranscript func| TelegramTranscript
    TelegramCLI -->|herdr agent get pane_id + herdr agent read screen| HerdrRuntime
    TelegramTranscript -->|bounded tail read| TranscriptFile
    SharedAgentOutput -->|herdr agent read pane_id| HerdrRuntime
    SharedTelegram -->|HTTPS POST sendMessage| BotAPI
    SharedAgentOrigin -->|reads and deletes origin records| OriginDir

    HerdrRuntime -->|startup hook ensure-service| TriggerEntry
    HerdrRuntime -->|pane entrypoint triggers: panel| TriggerEntry
    TriggerEntry --> TriggerService
    TriggerEntry --> TriggerGrafana
    TriggerEntry --> TriggerEngine
    TriggerEntry --> TriggerRouter
    TriggerEntry --> TriggerAction
    TriggerEntry --> TriggerClient
    TriggerEntry --> TriggerDedupe
    TriggerEntry --> TriggerPrompt
    TriggerEntry --> TriggerSnapshot
    TriggerEntry --> TriggerPanel
    TriggerEntry --> TriggerContracts
    TriggerAction --> SpawnAgent
    TriggerAction --> IgnoreAction
    TriggerGrafana -->|normalized event batches via Store.Handler| TriggerEngine
    TriggerGrafana -->|Descriptor metadata| TriggerSnapshot
    TriggerEngine --> TriggerRouter
    TriggerEngine --> TriggerAction
    TriggerEngine --> TriggerDedupe
    TriggerEngine --> TriggerContracts
    TriggerSnapshot --> TriggerEngine
    TriggerSnapshot --> TriggerContracts
    TriggerSnapshot -->|writes runtime_state.json| StateFile
    TriggerPanel --> TriggerSnapshot
    TriggerPanel --> TriggerEngine
    SpawnAgent --> TriggerPrompt
    SpawnAgent --> TriggerClient
    SpawnAgent -->|records origin after prompt| SharedAgentOrigin
    SharedAgentOrigin -->|atomic 0600 files| OriginDir
    TriggerClient -->|CLI workspace/tab/agent commands| HerdrRuntime
    TriggerService -->|writes launcher| StateFile
    TriggerService -->|systemctl restart unit| Systemd
    Systemd -->|ExecStart launcher: trigger-action serve| TriggerEntry
    Grafana -->|signed POST webhook| TriggerGrafana

    Ansible -->|renders config.json| ConfigFile
    Ansible -->|copies prompts| ConfigFile
    Ansible -->|creates origin dir mode 0700| OriginDir
    Ansible -->|renders unit| UnitFile
    UnitFile --> Systemd
    Ansible -->|herdr plugin config-dir| HerdrRuntime
    ConfigFile --> TelegramConfig
    ConfigFile --> TriggerContracts
    ConfigFile --> TriggerPrompt
    StateFile --> TriggerDedupe
    StateFile -->|runtime_state.json| TriggerPanel
    TelegramConfig --> SharedConfigfile
    TriggerContracts --> SharedConfigfile
    TriggerDedupe --> SharedAtomicfile
    TriggerService --> SharedAtomicfile
    TriggerSnapshot --> SharedAtomicfile
    TriggerEntry --> SharedExecutil
    TriggerClient --> SharedExecutil
    SharedAgentOrigin --> SharedAtomicfile
    Docs -.-> TelegramEntry
    Docs -.-> TriggerEntry
```

## Building blocks

| Building block | Location | Responsibility | Key interfaces |
|----------------|----------|----------------|----------------|
| Plugin entrypoint | `plugins/telegram-notify/cmd/telegram-notify/main.go` | Reads `HERDR_PLUGIN_CONFIG_DIR`, loads config, wires the handler with the shared Telegram sender, Herdr CLI state and screen readers, transcript reader, optional shared origin store and output reader, and 5-minute delay, logs errors with prefix `telegram-notify: `, and exits `0` or `1`. | `run() error`; process exit status. |
| Config loader | `plugins/telegram-notify/internal/config/config.go` | Reads and decodes `config.json` through `shared/configfile`, trims whitespace from credentials and `agent_origin_dir`, rejects empty credentials and non-absolute origin paths without echoing secrets. | `Config{TelegramBotToken, TelegramChatID, AgentOriginDir}`, `Load(path) (Config, error)`. |
| Herdr payload adapter | `plugins/telegram-notify/internal/herdr/herdr.go` | Decodes event and context JSON, evaluates the `done` and `blocked` status gate, models live agent state including `agent`, `name`, `cwd`, and `agent_session` plus `Details{Task, LastMessage, Screen}`, formats the notification with project/name/task/reply/last-message/screen lines, cleans terminal text, and applies UTF-16 truncation limits. | `Event`, `EventData`, `Context`, `AgentSession`, `AgentState`, `Details`, `ErrAgentNotFound`, `ParseEvent`, `ParseContext`, `ShouldNotify`, `IsDone`, `IsBlocked`, `SameStatus`, `FormatMessage`. |
| Herdr CLI state reader | `plugins/telegram-notify/internal/herdrcli/client.go` | Resolves `HERDR_BIN_PATH` (fallback `herdr`), runs `herdr agent get <pane_id>` and parses `agent_status`, `state_change_seq`, `agent`, `name`, `cwd`, and `agent_session`; runs `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text` for terminal screen details; maps `agent_not_found` from stdout or stderr error envelopes to the domain error. | `Client{Bin}`, `NewClient()`, `AgentState(ctx, paneID) (herdr.AgentState, error)`, `AgentScreen(ctx, paneID) (string, error)`. |
| Pi transcript reader | `plugins/telegram-notify/internal/transcript/transcript.go` | Reads at most the last 1 MiB of a pi session JSONL file, scans message lines from the end for the latest user text (`Task`) and newest assistant text after that user message (`LastMessage`), supports string or text-block content, ignores thinking/tool-call/tool-result content, and skips malformed lines. | `Messages{Task, LastMessage}`, `Read(path) (Messages, error)`. |
| Notification handler | `plugins/telegram-notify/internal/notify/notify.go`, `origin.go` | Orchestrates event gating, lazy context parsing, initial state read, 5-minute wait, final state read with live status matching and `state_change_seq` comparison, fail-soft transcript and screen detail gathering, optional origin lookup, output read for `done`, trigger/output/detail message enrichment, multi-chunk sender invocation, and origin deletion after a successful `done` send. Origin, output-read, and delete failures are logged and fall back without failing the notification; detail read failures are ignored. | `Sender`, `AgentStatusReader`, `AgentOutputReader`, `AgentOriginStore`, `AgentScreenReader`, `Handler{Sender, Agents, Outputs, Origins, Screens, ReadTranscript, Delay, Sleep, Logf}`, `DefaultDelay`, `Handle(ctx, cfg, eventJSON, contextJSON) (bool, error)`, `enrichMessage`. |
| Telegram client and message splitting | `shared/telegram/client.go`, `shared/telegram/message.go` | Shared Telegram client sends JSON `sendMessage` requests with a 10-second timeout, caps error bodies, redacts token-bearing URLs, and splits long text into chunks of at most 4096 UTF-16 code units preferring newlines. | `Client{BaseURL, HTTPClient}`, `NewClient()`, `SendMessage(ctx, token, chatID, text) error`, `SplitMessage(text) []string`, `MaxMessageLength`. |
| Agent origin store | `shared/agentorigin/agentorigin.go`, `store.go` | Defines `Origin` (`pane_id`, `agent`, `source`, `kind`, `event_id`, `alert_name`, `severity`, `summary`, `fingerprint`, `starts_at`, `recorded_at`) and a per-pane SHA-256-named JSON store with atomic mode-`0600` writes, mode-`0700` directory creation, trimming, validation, 7-day TTL expiry, and delete semantics. | `Origin`, `Store{Dir, Now, TTL}`, `Put`, `Get`, `Delete`, `DefaultTTL`. |
| Agent output reader | `shared/agentoutput/reader.go` | Invokes `HERDR_BIN_PATH`/`herdr` `agent read <pane-id> --source recent-unwrapped --lines <N> --format text` through `shared/executil`, returning raw stdout or an error with capped stderr/stdout detail. | `Reader{Bin}`, `NewReader(bin)`, `Read(ctx, paneID, lines) (string, error)`, `DefaultLines = 200`. |
| Plugin manifest | `plugins/telegram-notify/herdr-plugin.toml` | Declares plugin identity, minimum Herdr version, platforms, build command, and `pane.agent_status_changed` event hook. | Herdr plugin manifest schema. |
| Trigger-action entrypoint | `plugins/trigger-action/cmd/trigger-action/main.go` | Dispatches `serve`, `ensure-service`, and `panel`, requires the environment variables for each subcommand, wires config, prompt store, Herdr client, optional shared origin store, action registry, router, dedupe store, runtime snapshot store, engine with observer, Grafana trigger with activity wrapper, and watchdog, and maps shutdown and errors to exit status. | `run(args, getenv) error`; `serve`, `ensure-service`, and `panel` subcommands; `trigger-action: ` stderr prefix. |
| Trigger-action panel runner | `plugins/trigger-action/cmd/trigger-action/panel.go` | Validates `HERDR_PLUGIN_STATE_DIR`, forms `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`, builds the panel model with the snapshot file reader, detects color profile and dark background, runs the Bubble Tea program on the alternate screen, and maps clean exits and signals to success. It requires no config directory, Herdr binary, or socket path. | `runPanel`, `runTeaPanel`, `panelRunResult`; injectable `panelRunner`. |
| Trigger-action contracts | `plugins/trigger-action/internal/config/config.go`, `internal/event/event.go`, `internal/trigger/trigger.go` | Loads and validates `config.json` through strict `shared/configfile` decoding with defaults and unknown-field rejection; defines normalized `Event{Source, Kind, ID, Fields}`; defines `Trigger` (`Name`, `Run`) and `Handler` interfaces. | `config.Load`, `event.Event`, `trigger.Trigger`, `trigger.Handler`. |
| Grafana trigger | `plugins/trigger-action/internal/grafana/` | Serves only the configured path with `POST` and a 1 MiB body limit; verifies hex HMAC-SHA256 on the raw body with optional timestamp skew in constant time; parses Alertmanager/Grafana payloads, emits one event per firing alert, ignores resolved alerts, maps batch errors to `500` or `503`, and exposes its runtime snapshot descriptor (`grafana`, `Grafana webhook`, `webhook`, endpoint URL). | `NewTrigger`, `Trigger.Descriptor`, `Trigger.Run`, `Trigger.Handler`, `Verifier.Verify`, `ParseEvents`, `ParseResult`. |
| Engine | `plugins/trigger-action/internal/engine/engine.go`, `internal/engine/observer.go` | Serializes event batches under a mutex, checks and refreshes dedupe keys, routes events, prepares every selected action before executing any action, executes sequentially and stops at the first failure, and bounds each action to 90 seconds on a detached base context. Accepts an optional `Observer` that receives duplicate, unmatched, succeeded, or failed outcomes with matched route/action attribution; nil observers preserve existing behavior and observer failures are logged and swallowed. | `Engine`, `New`, `SetObserver`, `HandleEvents(ctx, events) error`; `Observer`, `Observation`, `Outcome` constants `duplicate`, `unmatched`, `succeeded`, `failed`. |
| Router | `plugins/trigger-action/internal/router/router.go` | Validates every configured route's action and raw params at startup, preserves config order, matches exact dotted field paths, and returns the first matching invocation with its zero-based route index. | `Router`, `New(routes, registry)`, `Route(event) (Invocation, bool)`; `Invocation{Action, Params, RouteIndex}`. |
| Action registry, `spawn_agent`, and `ignore` | `plugins/trigger-action/internal/action/`, `internal/action/spawnagent/`, `internal/action/ignore/` | Defines the `Action` contract (`Name`, `Validate`, `Prepare`, `Execute`) and registry; `spawn_agent` decodes and renders params and the prompt file, validates workspace/cwd/agent kind/agent name and render output before side effects, executes the Herdr workspace/tab/agent CLI sequence with live-name collision suffixes, and records the pane's origin record best-effort through `shared/agentorigin` after prompt success; `ignore` validates that no params are supplied (omitted, `null`, or `{}`), and its `Prepare` and `Execute` are no-ops so matched alerts are accepted and deduplicated without Herdr calls. | `action.Action`, `action.Request`, `action.Registry`, `spawnagent.New`, `Params`, `ignore.New`. |
| Prompt and template rendering | `plugins/trigger-action/internal/prompt/store.go`, `internal/render/render.go` | Resolves safe relative prompt filenames under the runtime prompts directory, rejects empty names, absolute paths, traversal, and non-regular files, caches compiled templates per process, compiles `text/template` with `missingkey=zero`, and rejects unknown top-level template fields during rendering. | `prompt.Store`, `prompt.NewStore`, `Store.Load`, `render.Template`, `render.Compile`, `Template.Render`. |
| Herdr CLI client | `plugins/trigger-action/internal/herdr/client.go` | Executes `HERDR_BIN_PATH` (fallback `herdr`) without a shell, decodes JSON success envelopes, maps stderr JSON error envelopes, treats `server_not_running` as `ErrServerNotRunning`, and caps error stderr at 4096 bytes. | `Client`, `NewClient`, `ListWorkspaces`, `CreateWorkspace`, `CreateTab`, `ListAgents`, `StartAgent`, `PromptAgent`. |
| Dedupe store | `plugins/trigger-action/internal/dedupe/store.go` | Persists seen keys with last-seen UTC timestamps in a JSON state file with mode `0600` through `shared/atomicfile` writes, prunes entries older than 7 days on load and save, treats expired entries as absent on duplicate checks, refreshes timestamps on unexpired duplicate checks, and treats unreadable or corrupt state as a startup error. | `Store`, `Open(path)`, `Seen(key) (bool, error)`, `Record(key) error`, `TTL`. |
| Runtime snapshot | `plugins/trigger-action/internal/snapshot/` (`snapshot.go`, `store.go`, `observe.go`) | Defines the version 1 snapshot schema (`Snapshot`, `Trigger`, `Route`, `RecentEvent`) and constants (5-second heartbeat, 15-second stale threshold, 20 recent events, 512-byte error cap). `Open` reads a previous snapshot best-effort, merges `last_triggered_at` by trigger `id`, resets routes/recent events/timestamps/heartbeat, and writes mode-`0600` atomically via `shared/atomicfile`; the heartbeat goroutine rewrites every 5 seconds; `Handler` records trigger activity only for non-empty batches and propagates the trigger ID; `ObserveEvent` implements `engine.Observer` with a bounded 20-entry ring and sanitized single-line UTF-8 errors; `ReadFile` returns and validates the version `1` snapshot for the panel; write/observer failures are logged and retained in memory. | `Open`, `Store.Start`, `Store.Close`, `Store.Snapshot`, `Store.Handler`, `Store.ObserveEvent`, `ReadFile`, `RoutesFromConfig`, `Version`, `HeartbeatStaleAfter`, `MaxRecentEvents`, `MaxErrorBytes`. |
| Trigger TUI panel | `plugins/trigger-action/internal/panel/` (`model.go`, `view.go`, `format.go`, `keys.go`, `styles.go`) | Pure read-only Bubble Tea model and rendering: polls the snapshot every second and on `r`, shows a persistent header with service badge (`running`, `offline/stale`, `snapshot error`), heartbeat age, and local time; renders `Triggers`, `Routes`, and `Events` tabs with list and detail/scroll/help states; retains the last valid snapshot with an error banner after a later load failure; shows explicit missing/corrupt/unsupported frames; supports wide, stacked, and `50x10` minimum-too-small layouts; uses Lip Gloss borders and colors with textual labels; has no mutating controls, performs no direct filesystem, TTY, or signal access, and renders deterministically under injected loader, clock, location, and color profile. | `Options`, `NewModel`, `Model.Init`, `Model.Update`, `Model.View`, `Tab` values; injected loader, clock, location, color profile, and dark-background flag. |
| Service lifecycle helpers | `plugins/trigger-action/internal/service/ensure.go`, `internal/service/watchdog.go` | `Ensure` validates hook environment, atomically writes the mode-`0700` launcher through `shared/atomicfile`, and restarts the unit via `systemctl --user restart` with no existence checks; `Watchdog` pings the default Herdr Unix socket every 5 seconds with a 2-second timeout and returns `ErrHerdrGone` after 4 consecutive failures. | `EnsureConfig`, `Ensure`, `UnitName`, `LauncherName`, `Watchdog`, `Ping`, `ErrHerdrGone`. |
| Trigger-action manifest | `plugins/trigger-action/herdr-plugin.toml` | Declares plugin identity, Linux-only platform, minimum Herdr version `0.9.5`, build command for `bin/trigger-action`, startup hook `["./bin/trigger-action", "ensure-service"]`, and one pane entrypoint `id = "triggers"`, `title = "Trigger Action"`, `placement = "overlay"`, `command = ["./bin/trigger-action", "panel"]`, with no event hooks. | Herdr plugin manifest schema. |
| Shared JSON config helpers | `shared/configfile/configfile.go` | Reads config files and decodes JSON with permissive or strict validation while preserving plugin error wording. | `Read`, `Decode`, `DecodeStrict`. |
| Shared atomic file writer | `shared/atomicfile/atomicfile.go` | Creates parent directories with mode `0700`, writes a temp file in the target directory with the requested mode, and atomically renames it; used for dedupe state, service launcher, runtime snapshot, and agent origin files. | `WriteFile`. |
| Shared command helpers | `shared/executil/executil.go` | Builds `exec.Cmd` values with a bounded `WaitDelay` and caps retained command error output at 4096 bytes. | `CommandWaitDelay`, `CommandContext`, `CapOutput`. |
| Ansible configuration layer | `ansible/` (`ansible.cfg`, `inventory.yml`, `playbook.yml`, `group_vars/all/trigger-action.yml`, `group_vars/all/vars.yml`, `group_vars/all/vault.yml`, `templates/telegram-notify-config.json.j2`, `templates/trigger-action-config.json.j2`, `templates/herdr-trigger-action-plugin.service.j2`, gitignored `prompts/`) | Encrypts and validates Telegram credentials and the Grafana HMAC secret, queries both plugin config directories through Herdr, creates the shared `herdr_agent_origin_dir` directory with mode `0700`, renders both `config.json` files with mode `0600` in `0700` directories including `agent_origin_dir`, copies prompt files into the runtime prompts directory with mode `0600`, renders the systemd user unit with mode `0644`, and reloads systemd user units only when the unit changed; never enables, starts, or restarts the service. Vault variables hold secrets; shared plaintext variables `herdr_bin` and `herdr_agent_origin_dir` live in `group_vars/all/vars.yml`, and plugin-specific non-secret variables live in `group_vars/all/trigger-action.yml`. | Playbook tags `telegram-notify` and `trigger-action`; vault vars `vault_telegram_bot_token`, `vault_telegram_chat_id`, `vault_grafana_webhook_hmac_secret`; plaintext vars `herdr_bin`, `herdr_agent_origin_dir`, and `trigger_action_*`; docs/reference/trigger-action.md lists all trigger-action vars. |
| Documentation system | `docs/`, `docs/.nav.yml`, `mkdocs.yml`, `docs/requirements.txt` | Publishes docs-as-code content organized by plugin pages, Diátaxis, arc42, ADRs, and runbooks with Zensical. | Zensical build and serve commands; awesome-nav navigation files. |

## Dependency rules

- `internal/notify` depends on `internal/config` for the `Config` value type, on `internal/herdr` for payload models, details, status matching, and formatting, and on `internal/transcript` for transcript message types.
- `internal/notify` depends on abstract `Sender`, `AgentStatusReader`, `AgentOriginStore`, `AgentOutputReader`, and `AgentScreenReader` interfaces plus an injected transcript reader function, not on `shared/telegram`, `internal/herdrcli`, `shared/agentorigin`, or `shared/agentoutput`; `cmd/telegram-notify` wires `telegram.NewClient()`, `herdrcli.NewClient()` for state and screen reads, `agentorigin.Store`, `agentoutput.NewReader()`, and `transcript.Read`.
- `internal/herdrcli` depends on `internal/herdr` for `AgentState` and `ErrAgentNotFound`.
- `internal/config`, `internal/herdr`, `internal/herdrcli`, and `internal/transcript` in `telegram-notify` do not import each other or `internal/notify`.
- `internal/engine` depends on `internal/event`, `internal/action`, `internal/router`, and `internal/dedupe`; its optional `Observer` interface lives in `internal/engine/observer.go`, and the engine does not import the Grafana trigger, concrete actions, Herdr CLI packages, snapshot store, or panel.
- `internal/grafana` depends on `internal/config`, `internal/herdr` for `ErrServerNotRunning`, `internal/trigger`, `internal/event` through payload parsing, and `internal/snapshot` for the `Descriptor` return type; it does not import the engine, router, or actions.
- `internal/snapshot` depends on `internal/config`, `internal/engine` for `Observer`/`Observation`/`Outcome`, `internal/event`, `internal/trigger`, and `shared/atomicfile`; it does not import the Grafana trigger, router, panel, actions, or Herdr client.
- `internal/panel` depends on `internal/snapshot`, the `internal/engine` outcome constants, and the approved TUI stack (`charm.land/bubbletea/v2`, `charm.land/lipgloss/v2`, `charm.land/bubbles/v2`, and `github.com/charmbracelet/colorprofile`); it does not import the Grafana trigger, router, actions, or Herdr client, and performs no direct filesystem, TTY, or signal access. Its loader, clock, location, color profile, and background flag are injected, defaulting to `time.Now` and `time.Local` only when omitted. `cmd/trigger-action` is the only other package importing the TUI stack, in panel wiring.
- `internal/action/spawnagent` depends on `internal/action`, `internal/herdr`, `internal/prompt`, `internal/render`, `internal/event`, and `shared/agentorigin`; `internal/action/ignore` depends only on `internal/action`; `internal/prompt` depends on `internal/render`; the `internal/herdr` client and `internal/render` have no internal dependencies.
- `internal/dedupe` and `internal/service` are independent of the engine, trigger, action, snapshot, and panel packages. `cmd/trigger-action` is the composition root that wires concrete implementations.
- All plugin and shared packages belong to one repository-root Go module (`github.com/Anton-beep/my-herdr-plugins`). No file under `plugins/<name>/` imports another plugin. Only `internal/panel` and `cmd/trigger-action` panel wiring import the approved TUI stack; all other plugin packages and `shared/` use only the standard library plus repository packages.
- `shared/configfile` is imported by both config loaders; `shared/atomicfile` by trigger-action dedupe, service launcher, runtime snapshot, and agent origin writes; `shared/executil` by the trigger-action entrypoint, Herdr CLI client, and agent output reader; `shared/agentorigin` by trigger-action and telegram-notify; `shared/agentoutput` and `shared/telegram` by telegram-notify. Shared packages have one copy under `shared/`; Herdr's managed checkout retains the repository root so builds from `plugins/<name>/` resolve the root `go.mod`.

## Extension points

New plugins follow the same pattern: a manifest at the plugin root, a thin `cmd/<name>/main.go`, focused `internal/` packages with colocated tests, and packages added to the repository-root Go module. Plugins reuse cross-plugin helpers by importing packages from `shared/` directly; no nested `go.mod` or copied source is added. See [Add a New Plugin](../../how-to/add-a-plugin.md). The trigger-action engine exposes package-level extension points for new triggers, routers, actions, and optional outcome observers, and the runtime snapshot schema includes optional `schedule` and `next_check` trigger fields for future scheduled triggers, as described in the [Trigger Action Engine](../../explanation/trigger-action-engine.md#extension-points-and-current-limits) explanation page and the plugin README.
