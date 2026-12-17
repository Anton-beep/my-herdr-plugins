# Trigger Action Engine

This page explains how the `trigger-action` plugin turns an external trigger into a Herdr action, why the engine runs as a systemd user service tied to the default Herdr session, and how new triggers, routers, and actions fit into the design. Terms are defined in the [Glossary](../glossary.md); exact config keys, status codes, and command behavior are in the [Trigger Action Reference](../reference/trigger-action.md), and setup steps are in [Configure Trigger Action](../how-to/configure-trigger-action.md).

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

## Webhook authentication and payload rationale

HMAC-SHA256 over the raw request body gives Grafana a shared-secret authentication mechanism without a custom token scheme or a Grafana API token. The plugin verifies the signature before JSON parsing, compares expected and provided MACs in constant time, and optionally requires a Unix-seconds timestamp header. When a timestamp header is configured, the signature covers `timestamp + ":" + body` and timestamps outside `timestamp_max_skew_seconds` are rejected, limiting replay windows for captured requests. Missing, malformed, stale, or mismatched signatures all produce `401` before any payload work occurs.

Only firing alerts are acted on, and resolved alerts are ignored. The plugin's purpose is to start an investigation when an alert enters a firing episode; recovery does not need an agent, and acting on resolved alerts would turn `spawn_agent` into a recovery workflow that the design does not provide. Ignoring non-firing alerts also means they never create a dedupe entry or refresh one. Because the engine has no durable replay queue, handling a batch is best-effort: Grafana's own retries cover a non-2xx response, and a failed Herdr call records no dedupe entry so a later retry can succeed. In particular, `server_not_running` maps to `503` specifically to signal that retry is safe. A retry after a partial Herdr failure can leave a workspace, tab, or agent in place, which is accepted for this personal plugin.

Dedupe is persistent because Grafana retries and repeat notifications for a still-firing alert deliver the same alert instance more than once. The key includes both fingerprint and normalized `startsAt`, so retries of the same firing episode collide while a later episode of the same fingerprint has a new start time and runs again. Route selection is not part of the key because only the first matching route executes per event. A duplicate is accepted with `200` and refreshes the key's timestamp; successful execution records the key; failed, unmatched, and ignored alerts record nothing. Entries expire after 7 days since their last occurrence and are pruned on load and save, with expired entries treated as absent during duplicate checks, so long-firing alerts stay suppressed while quiet episodes age out. The state file is written atomically with mode `0600`, and a corrupt or unreadable file is a fatal startup error so the service cannot silently lose suppression and spawn duplicate investigations.

## Why `spawn_agent` prepares before touching Herdr

`spawn_agent` owns all validation and rendering in `Prepare`, before any workspace, tab, or agent side effect. It renders `workspace`, `cwd`, `agent_kind`, optional `agent_name`, and the prompt file with the event's template data, rejects empty rendered values, requires `cwd` to be an absolute existing directory, checks the final agent-name pattern, and rejects a prompt that renders empty or whitespace-only. Templates use Go `text/template` with `missingkey=zero`, and all known top-level event fields are present with non-nil maps, so optional labels and URLs such as `labels.zone`, `dashboardURL`, or `silenceURL` render as empty strings instead of failing. Referencing an unknown top-level field does fail preparation, catching typos before any side effect.

Prompt content is stored in separate files because prompts are longer, operator-owned, and easier to edit as Markdown or text than as escaped JSON config strings. Source files live in gitignored `ansible/prompts/`, and Ansible copies them into `$HERDR_PLUGIN_CONFIG_DIR/prompts/` with restrictive permissions. Routes reference a file by relative filename under that directory; absolute paths, traversal outside the directory, and non-regular files are rejected, and prompt files are loaded and compiled at startup so missing files or syntax errors fail before the webhook server starts.

When `agent_name` is omitted, the action derives `alert-<first 8 fingerprint>-<first 6 hex sha256(normalized startsAt)>` so retries of the same alert target the same base name. Herdr agent names must be unique among live agents, so `Execute` lists live agents and picks the first free suffix among `<name>`, `<name>-2`, and later candidates, truncated to 32 characters. The action then finds a workspace with the exact label, creates it when absent, opens a tab at `cwd`, starts the agent, and submits the prompt as a single argv value without a shell or `--wait`. An ambiguous duplicate workspace label fails rather than choosing arbitrarily.

## Extension points and current limits

The boundaries are Go packages rather than runtime-loaded plugins, so adding a capability means adding a package and wiring it in `cmd/trigger-action`. The interfaces are deliberately small:

- `internal/event` defines the normalized `Event{Source, Kind, ID, Fields}` value; an empty `ID` disables dedupe for that event.
- `internal/trigger` defines `Trigger` with `Name` and `Run(ctx, handle)`; a future Telegram, Moodle, or email source would emit batches through the same `Handler` interface and be started alongside the Grafana trigger in `runServe`.
- `internal/router` maps an event to an ordered `Invocation{Action, Params}` using exact dotted-path matches and first-match wins. A future decision model can replace or wrap this routing stage without changing triggers or actions.
- `internal/action` defines `Name`, `Validate`, `Prepare`, and `Execute` plus the action registry. New actions register in `runServe` and are referenced by name from route config; `Validate` runs for every configured route at startup.
- `internal/engine` owns serialization, dedupe, routing, prepare-before-execute ordering, the 90-second action bound, and recording successful keys. It does not depend on Grafana, Herdr CLI details, or concrete actions.

Current limits follow from the same design: only the Grafana webhook trigger, only the `spawn_agent` action, only the default Herdr session, and only Linux with `systemd --user` are implemented. There is no durable replay queue, no resolved-alert handling, and no local decision model; those remain additive future work rather than changes to the existing trigger, route, action, or engine contracts.
