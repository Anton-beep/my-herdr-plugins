# Trigger Action Engine

This page explains how the `trigger-action` plugin turns an external trigger into a Herdr action, why the engine runs as a systemd user service tied to the default Herdr session, how operators observe its runtime state through the snapshot and TUI panel, and how new triggers, routers, and actions fit into the design. Terms are defined in the [Glossary](../glossary.md); exact config keys, status codes, and command behavior are in the [Trigger Action Reference](../reference/trigger-action.md), and setup steps are in [Configure Trigger Action](../plugins/trigger-action.md).

## From external event to Herdr action

The plugin separates three concerns that change for different reasons: a **trigger** receives events from the outside world, a **router** chooses an action for a normalized event, and an **action** performs the Herdr work. The engine sits between them, serializing event batches so dedupe checks and Herdr mutations cannot race.

A Grafana webhook is the first trigger. The HTTP handler serves only the configured `webhook_path`, accepts only `POST`, caps the body at 1 MiB, and verifies the HMAC-SHA256 signature over the raw body before parsing JSON. After verification, the payload parser emits one normalized event per firing alert, ignores resolved and other non-firing alerts, and rejects firing alerts without a `fingerprint` or parseable `startsAt`. Each event carries `source=grafana`, `kind=alert.firing`, a dedupe ID of `<fingerprint>:<UTC RFC3339Nano startsAt>`, and a `fields` map containing alert and group data for matching and templates.

```mermaid
flowchart LR
    Grafana["Grafana webhook"] -->|POST signed body| Verify["Verify HMAC-SHA256<br/>and optional timestamp"]
    Verify -->|valid| Parse["Parse payload<br/>keep firing alerts only"]
    Parse -->|normalized events| Engine["Engine<br/>serialized batch handling"]
    Engine --> Dedupe{"Dedupe key<br/>already seen?"}
    Dedupe -->|duplicate| Refresh["Refresh timestamp<br/>return HTTP 200"]
    Dedupe -->|new| Route{"First matching route?"}
    Route -->|none| Ignore["Log and return HTTP 200<br/>no dedupe entry"]
    Route -->|match| Prepare["Prepare action<br/>render params and prompt"]
    Prepare --> Execute["Execute action in alert order"]
    Execute -->|success| Record["Record dedupe key<br/>return HTTP 200"]
    Execute -->|failure| Fail["Stop batch<br/>HTTP 500 or 503<br/>failed key not recorded"]
```

The engine checks and executes a batch in two phases. It first checks each event's dedupe key, selects the first matching route, and calls `Prepare` on the selected action for every alert without running any Herdr mutation. Only after all alerts in the batch are dedupe-checked, routed, and prepared does it execute actions in alert order. This ordering means a validation or template-rendering failure later in a batch cannot leave earlier alerts' Herdr workspaces, tabs, or agents partially applied. Execution stops at the first failure; earlier successful alerts remain recorded in dedupe, while the failed alert and later alerts are not, so Grafana retries can process them.

Each action runs with a 90-second timeout derived from a detached base context, not from the HTTP request context. A Grafana client disconnect therefore does not abort a Herdr workspace, tab, or agent operation that is already in progress, while the HTTP handler still waits for the action result to choose `200`, `500`, or `503`. Actions execute sequentially under one engine mutex, which keeps workspace, tab, and agent mutations deterministic and prevents two alerts from racing on dedupe state or live agent names.

## Service lifecycle tied to Herdr

Herdr plugin v1 supports one-shot startup hooks and event hooks, not a supervised daemon or a stop hook. The plugin therefore uses a thin Herdr startup hook to write a launcher and ask systemd to restart a user service, and the service itself watches the default Herdr socket and exits when Herdr is gone. [ADR-0006](../decisions/0006-supervise-trigger-action-with-systemd-user-service.md) records why systemd supervision was chosen over a plugin pane or a hook-spawned background process.

```mermaid
sequenceDiagram
    participant H as Herdr default session
    participant E as trigger-action ensure-service
    participant S as systemd --user
    participant L as run-service.sh
    participant A as trigger-action serve
    H->>E: Run startup hook after socket is ready (also after handoff)
    E->>E: Validate hook environment variables
    E->>L: Atomically write launcher mode 0700
    E->>S: systemctl --user restart herdr-trigger-action-plugin.service
    S->>L: ExecStart launcher
    L->>A: Export env vars and exec bin/trigger-action serve
    A->>A: Load config.json, prompt templates, and dedupe state
    loop Every 5 seconds
        A->>H: Raw ping over HERDR_SOCKET_PATH
        H-->>A: pong
    end
    H--x A: Socket disappears for about 20 seconds
    A-->>S: Drain HTTP server and exit 0
```

The launcher is a stable path under `HERDR_PLUGIN_STATE_DIR`; rewriting it on every Herdr startup means a plugin update followed by a Herdr start or handoff runs the new binary from the new checkout even though Herdr's versioned plugin root changed. The launcher captures `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_BIN_PATH`, and `HERDR_SOCKET_PATH`, deliberately omits `HERDR_ENV`, and execs the current checkout's `bin/trigger-action serve`. Only the default Herdr session is supported because the launcher pins that session's socket and binary environment.

Ansible installs the user unit at `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` with `Type=simple`, `ExecStart` pointing at the launcher path, `Restart=on-failure`, `RestartSec=2`, and no `[Install]` section. Ansible never enables or starts it, and `ensure-service` performs no existence checks on the unit or service state: if the unit is missing, `systemctl --user restart` fails and the Herdr startup hook reports the error. Starting the service only through the startup hook keeps the engine tied to a running Herdr session instead of starting at boot or login. With `Restart=on-failure`, a startup error is retried by systemd every two seconds, while a clean exit after Herdr disappears is not restarted until the next Herdr startup hook runs.

While the service runs, it also owns a runtime snapshot that a separate read-only panel process displays; the next section explains that design.

## Observing runtime state without widening the surface

Operators need to see what the running service actually loaded and what it recently did. Reading `config.json` shows edits that may not have been loaded, `grafana_dedupe.json` only shows seen keys, and journald logs are unstructured. The plugin therefore has `serve` write a versioned runtime snapshot to `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`, and a read-only TUI panel opened from a Herdr plugin pane displays it.

A Herdr manifest pane is the only plugin UI surface available in Herdr plugin v1. Herdr does not expose a plugin-owned native sidebar section next to Spaces and Agents, and this repository does not modify Herdr core, configuration, or user keybindings. A second HTTP listener or status endpoint would add an exposure and authentication question for observability alone and would fail whenever the service is stopped. Parsing config, dedupe state, and logs would still miss the active routes and reliable outcome attribution. A service-owned snapshot file reuses the existing atomic state-file pattern, adds no network listener or auth surface, remains readable while the service is stopped, and can hold coherent active config plus bounded runtime outcomes. Because the panel reads only the snapshot and never `config.json`, it shows what the running service loaded; config or route edits remain invisible until the service restarts, and prompt content is never part of the snapshot.

```mermaid
flowchart LR
    Batch["Trigger firing batch"] --> Wrapper["Store.Handler<br/>records last_triggered_at"]
    Wrapper --> Engine["Engine"]
    Engine -->|Observer outcomes| Store["snapshot.Store"]
    Wrapper --> Store
    Previous["Previous runtime_state.json"] -.->|inherit last_triggered_at by id| Store
    Store -->|atomic write mode 0600| Snapshot["runtime_state.json"]
    Snapshot -->|poll every 1s and r| Panel["Trigger TUI panel"]
```

Instrumentation stays out of core behavior. The engine accepts an optional `Observer` interface (`SetObserver` and `Observation{Event, RouteIndex, Action, Outcome, Err}`), and the router exposes the matched zero-based route index in `Invocation.RouteIndex`. Triggers and actions stay unaware of the snapshot and panel. The service wraps the engine handler with `snapshot.Store.Handler`, which sets `last_triggered_at` only when the trigger hands a non-empty event batch to the engine, so resolved-only or ignored payloads do not count, and attaches the trigger id to the context so duplicate and unmatched outcomes still attribute to the active trigger. Outcomes are `duplicate`, `unmatched`, `succeeded`, and `failed`; `route` and `action` are recorded only when the event reached a route-selected outcome, and no speculative record is written for events that do not reach one. A nil observer preserves existing behavior, and observer or snapshot write failures are logged and swallowed, so they never alter webhook status codes, dedupe records, or action results. Event errors stored in the snapshot are sanitized to single-line valid UTF-8 of at most 512 bytes.

Keeping all history across restarts would let recent outcomes and routes contradict the newly loaded configuration. The snapshot therefore persists only `last_triggered_at` by trigger id: on startup `serve` reads the previous snapshot best-effort, lets each current trigger inherit its last-fired time, and rebuilds routes, recent events, service timestamps, and heartbeat fresh. A missing, corrupt, or unsupported-version previous snapshot logs a warning and starts fresh rather than failing startup, so observability never prevents the service from running.

The panel is a separate read-only process launched by the manifest pane entrypoint `triggers` (`./bin/trigger-action panel`). It requires only `HERDR_PLUGIN_STATE_DIR`, polls every second and on `r`, and derives service state from heartbeat age: `running` while `now - heartbeat_at <= 15s` and `offline/stale` after, with a `snapshot error` state when loading fails. If a load fails after a valid snapshot, the last valid data stays visible under an error banner with a `last valid` age while polling continues; a later valid load clears the banner. If no valid snapshot has loaded, the panel shows an explicit no-snapshot or error frame with the path and a start/restart hint. Missing, corrupt, or unsupported-version files never terminate the panel; users quit with `q`/Ctrl+C or a termination signal. The panel exposes no mutating controls, so observability cannot trigger, cancel, clear, or edit anything.

Safety follows from what the snapshot omits. The snapshot is written with mode `0600` through `shared/atomicfile` and is safe to display: it stores only service timestamps, trigger display metadata, active route match criteria and non-secret params exactly as configured (templates stay unrendered and `prompt_file` values are filenames, not prompt content), and bounded event identity and outcome metadata. It never contains the Grafana HMAC secret, signature headers, prompt source content, rendered prompt text, full event `fields`, or unbounded error output. The panel adds no listener, metrics endpoint, log streaming surface, or authentication path; the only service listener remains the configured webhook address. Optional `schedule` and `next_check` trigger fields are part of version 1 so a future scheduled trigger can show its schedule and next run without changing the panel; the current Grafana webhook leaves them empty or null and the panel displays `schedule: event-driven — no next check`.

The interactive panel uses a maintained pure-Go TUI stack: `charm.land/bubbletea/v2 v2.4.1`, `charm.land/lipgloss/v2 v2.1.1`, `charm.land/bubbles/v2 v2.2.2`, their transitive modules, and `github.com/charmbracelet/colorprofile`, pinned in the root `go.mod`/`go.sum`. This is a deliberate exception to the standard-library-only rule of [ADR-0003](../decisions/0003-use-go-standard-library-and-per-plugin-modules.md) and [ADR-0008](../decisions/0008-use-one-root-go-module.md): a maintained TUI handles alternate-screen input, resize messages, timers, borders, spacing, and theme-adaptive color, with headless model and view tests via an injected loader, clock, location, color profile, and window sizes. The exception is isolated: only `internal/panel` and panel wiring in `cmd/trigger-action` import the stack, the three modules use `charm.land/...` module paths rather than redirecting `github.com/charmbracelet/...` paths, core packages and `shared/` stay on the standard library plus repository packages, and no cgo, nested module, or vendored copy is added. [ADR-0009](../decisions/0009-observe-trigger-action-with-snapshot-and-tui-panel.md) records the decision.

## Webhook authentication and payload rationale

HMAC-SHA256 over the raw request body gives Grafana a shared-secret authentication mechanism without a custom token scheme or a Grafana API token. The plugin verifies the signature before JSON parsing, compares expected and provided MACs in constant time, and optionally requires a Unix-seconds timestamp header. When a timestamp header is configured, the signature covers `timestamp + ":" + body` and timestamps outside `timestamp_max_skew_seconds` are rejected, limiting replay windows for captured requests. Missing, malformed, stale, or mismatched signatures all produce `401` before any payload work occurs.

Only firing alerts are acted on, and resolved alerts are ignored. The plugin's purpose is to start an investigation when an alert enters a firing episode; recovery does not need an agent, and acting on resolved alerts would turn `spawn_agent` into a recovery workflow that the design does not provide. Ignoring non-firing alerts also means they never create a dedupe entry or refresh one. Because the engine has no durable replay queue, handling a batch is best-effort: Grafana's own retries cover a non-2xx response, and a failed Herdr call records no dedupe entry so a later retry can succeed. In particular, `server_not_running` maps to `503` specifically to signal that retry is safe. A retry after a partial Herdr failure can leave a workspace, tab, or agent in place, which is accepted for this personal plugin.

Dedupe is persistent because Grafana retries and repeat notifications for a still-firing alert deliver the same alert instance more than once. The key includes both fingerprint and normalized `startsAt`, so retries of the same firing episode collide while a later episode of the same fingerprint has a new start time and runs again. Route selection is not part of the key because only the first matching route executes per event. A duplicate is accepted with `200` and refreshes the key's timestamp; successful execution records the key; failed, unmatched, and ignored alerts record nothing. Entries expire after 7 days since their last occurrence and are pruned on load and save, with expired entries treated as absent during duplicate checks, so long-firing alerts stay suppressed while quiet episodes age out. The state file is written atomically with mode `0600`, and a corrupt or unreadable file is a fatal startup error so the service cannot silently lose suppression and spawn duplicate investigations.

## Why `spawn_agent` prepares before touching Herdr

`spawn_agent` owns all validation and rendering in `Prepare`, before any workspace, tab, or agent side effect. It renders `workspace`, `cwd`, `agent_kind`, optional `agent_name`, and the prompt file with the event's template data, rejects empty rendered values, requires `cwd` to be an absolute existing directory, checks the final agent-name pattern, and rejects a prompt that renders empty or whitespace-only. Templates use Go `text/template` with `missingkey=zero`, and all known top-level event fields are present with non-nil maps, so optional labels and URLs such as `labels.zone`, `dashboardURL`, or `silenceURL` render as empty strings instead of failing. Referencing an unknown top-level field does fail preparation, catching typos before any side effect.

Prompt content is stored in separate files because prompts are longer, operator-owned, and easier to edit as Markdown or text than as escaped JSON config strings. Source files live in gitignored `ansible/prompts/`, and Ansible copies them into `$HERDR_PLUGIN_CONFIG_DIR/prompts/` with restrictive permissions. Routes reference a file by relative filename under that directory; absolute paths, traversal outside the directory, and non-regular files are rejected, and prompt files are loaded and compiled at startup so missing files or syntax errors fail before the webhook server starts.

When `agent_name` is omitted, the action derives `alert-<first 8 fingerprint>-<first 6 hex sha256(normalized startsAt)>` so retries of the same alert target the same base name. Herdr agent names must be unique among live agents, so `Execute` lists live agents and picks the first free suffix among `<name>`, `<name>-2`, and later candidates, truncated to 32 characters. The action then finds a workspace with the exact label, creates it when absent, opens a tab at `cwd`, starts the agent, and submits the prompt as a single argv value without a shell or `--wait`. An ambiguous duplicate workspace label fails rather than choosing arbitrarily. After the prompt succeeds, `Execute` writes a per-pane origin record through `shared/agentorigin` when `agent_origin_dir` is configured; a write failure is logged and swallowed so it cannot cause a duplicate retry.

## Reporting triggered agents in Telegram

`telegram-notify` complements the engine after an agent finishes or blocks. The 5-minute delay and unchanged-state recheck stay in the event hook, and only after that recheck does the handler read the pane's shared origin record. `shared/agentorigin` stores one file per pane under `agent_origin_dir` (default `$XDG_STATE_HOME/my-herdr-plugins/agent-origins` or `$HOME/.local/state/my-herdr-plugins/agent-origins`, files mode `0600`, directory mode `0700`, 7-day TTL) with selected trigger fields and no secrets, signature headers, prompt content, or full event fields. `done` messages use `shared/agentoutput` to run `herdr agent read <pane_id> --source recent-unwrapped --lines 200 --format text` and append the stripped output after the trigger block; `blocked` messages include only the trigger block and keep the record. The record is deleted after a successful `done` send, and `shared/telegram.SplitMessage` chunks long messages at 4096 UTF-16 code units. All lookup, output-read, and delete failures fall back or log without suppressing the notification. See [ADR-0012](../decisions/0012-report-triggered-agent-origin-in-telegram.md).

## Extension points and current limits

The boundaries are Go packages rather than runtime-loaded plugins, so adding a capability means adding a package and wiring it in `cmd/trigger-action`. The interfaces are deliberately small:

- `internal/event` defines the normalized `Event{Source, Kind, ID, Fields}` value; an empty `ID` disables dedupe for that event.
- `internal/trigger` defines `Trigger` with `Name` and `Run(ctx, handle)`; a future Telegram, Moodle, or email source would emit batches through the same `Handler` interface, supply a `snapshot.Trigger` descriptor, be wrapped with `snapshot.Store.Handler` so non-empty batches update `last_triggered_at`, and be started alongside the Grafana trigger in `runServe`.
- `internal/router` maps an event to an ordered `Invocation{Action, Params, RouteIndex}` using exact dotted-path matches and first-match wins, where `RouteIndex` is the zero-based index used for snapshot attribution. A future decision model can replace or wrap this routing stage without changing triggers or actions.
- `internal/action` defines `Name`, `Validate`, `Prepare`, and `Execute` plus the action registry. New actions register in `runServe` and are referenced by name from route config; `Validate` runs for every configured route at startup. `spawn_agent` performs the Herdr workspace, tab, agent, and prompt sequence and records the pane's trigger origin best-effort after prompt success, while `ignore` accepts matching alerts with no params and performs no side effects; the panel renders `spawn_agent` params in a fixed order and other actions as generic pretty-printed JSON.
- `internal/engine` owns serialization, dedupe, routing, prepare-before-execute ordering, the 90-second action bound, and recording successful keys. It accepts an optional `Observer` for `duplicate`, `unmatched`, `succeeded`, and `failed` outcomes with route and action attribution only for route-selected outcomes; a nil observer preserves existing behavior, and observer failures are logged and swallowed. It does not depend on Grafana, Herdr CLI details, concrete actions, snapshot, or panel.
- `internal/snapshot` defines version 1 `Snapshot`, `Trigger`, `Route`, and `RecentEvent`; `Store` owns `runtime_state.json`, writes it atomically with mode `0600`, implements `engine.Observer` with a bounded newest-20 history and sanitized errors, and wraps trigger handlers to record `last_triggered_at` only for non-empty batches. `Open` inherits `last_triggered_at` by trigger id, and `ReadFile` validates version `1` for the panel. New triggers supply a descriptor whose optional `schedule` and `next_check` fields are reserved for future scheduled triggers.
- `internal/panel` renders the read-only TUI from the snapshot with an injected loader, clock, location, color profile, and background flag; it performs no direct filesystem, TTY, or signal access and exposes no mutating controls.
- `shared/agentorigin`, `shared/agentoutput`, and `shared/telegram` hold the cross-plugin origin store, Herdr `agent read` wrapper, and Telegram client plus message splitting used by `trigger-action` and `telegram-notify`; `shared/configfile`, `shared/atomicfile`, and `shared/executil` keep the earlier helpers.

Current limits follow from the same design: only the Grafana webhook trigger, the `spawn_agent` and `ignore` actions, only the default Herdr session, and only Linux with `systemd --user` are implemented. There is no durable replay queue, no resolved-alert handling, no local decision model, and no cron or scheduled trigger implementation (only optional `schedule` and `next_check` snapshot fields and their display). Observability is a terminal pane rather than a native Herdr sidebar section, with no HTTP status or metrics endpoint, log streaming surface, or mutating controls, and the panel shows active config only after the service restarts; those remain additive future work rather than changes to the existing contracts.
