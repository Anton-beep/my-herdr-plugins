# Trigger Action Reference

This reference lists the manifest, subcommands, environment variables, config keys, route matching, template fields, prompt files, HMAC webhook behavior, deduplication state, runtime snapshot, TUI panel, `ignore` and `spawn_agent` actions, engine and service lifecycle, systemd unit, Ansible variables, and error behavior of the `trigger-action` plugin.

## Plugin manifest

Manifest path: `plugins/trigger-action/herdr-plugin.toml`.

| Field | Value |
|-------|-------|
| `id` | `my-herdr-plugins.trigger-action` |
| `name` | `Trigger Action` |
| `version` | `0.3.0` |
| `min_herdr_version` | `0.9.5` |
| `description` | `Run configurable actions in Herdr from external triggers.` |
| `platforms` | `["linux"]` |
| `[[build]].command` | `["go", "build", "-trimpath", "-o", "bin/trigger-action", "./cmd/trigger-action"]` |
| `[[startup]].command` | `["./bin/trigger-action", "ensure-service"]` |
| `[[panes]].id` | `triggers` |
| `[[panes]].title` | `Trigger Action` |
| `[[panes]].placement` | `overlay` |
| `[[panes]].command` | `["./bin/trigger-action", "panel"]` |

The manifest declares one startup hook, one `[[panes]]` entrypoint, and no `[[events]]` or `[[actions]]`. The plugin targets Linux and only the default Herdr session. The pane entrypoint opens the read-only TUI panel as a terminal pane; `overlay` is the default placement, and operators can override it with `herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers --placement split|tab|zoomed|popup|overlay` without changing Herdr core, configuration, or user keybindings.

## Subcommands and environment

Binary entrypoint: `./bin/trigger-action <serve|ensure-service|panel>`. A missing subcommand, unknown subcommand, or extra argument exits with status 1 and a usage error.

### `serve`

Loads config, prompts, and dedupe state once, runs the Grafana webhook server and the Herdr socket watchdog, and exits when either stops. Requires no arguments.

| Variable | Required | Default | Behavior |
|----------|----------|---------|----------|
| `HERDR_PLUGIN_CONFIG_DIR` | Yes | None | Directory containing `config.json` and `prompts/`. |
| `HERDR_PLUGIN_STATE_DIR` | Yes | None | Directory containing `grafana_dedupe.json` and `runtime_state.json`. Shared agent-origin records use the separately configured `agent_origin_dir`. |
| `HERDR_SOCKET_PATH` | Yes | None | Unix socket path pinged by the watchdog and used by Herdr CLI commands through inherited environment. |
| `HERDR_BIN_PATH` | No | `herdr` | Executable invoked for Herdr CLI calls. |

### `ensure-service`

Startup hook subcommand. Validates the plugin environment, atomically writes the launcher script, and runs `systemctl --user restart herdr-trigger-action-plugin.service` with no existence checks. Requires no arguments.

| Variable | Required | Behavior |
|----------|----------|----------|
| `HERDR_PLUGIN_CONFIG_DIR` | Yes | Captured in the launcher as `HERDR_PLUGIN_CONFIG_DIR`. |
| `HERDR_PLUGIN_STATE_DIR` | Yes | Captured in the launcher as `HERDR_PLUGIN_STATE_DIR`; launcher is written as `<state dir>/run-service.sh`. |
| `HERDR_PLUGIN_ROOT` | Yes | Plugin root used to build the launcher exec path `<plugin root>/bin/trigger-action serve`; not exported by the launcher. |
| `HERDR_BIN_PATH` | Yes | Captured in the launcher as `HERDR_BIN_PATH`. |
| `HERDR_SOCKET_PATH` | Yes | Captured in the launcher as `HERDR_SOCKET_PATH`. |

The launcher is mode `0700`, shell-quotes each captured value, and contains exports for `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_BIN_PATH`, and `HERDR_SOCKET_PATH`, followed by `exec <plugin root>/bin/trigger-action serve`. It deliberately does not export `HERDR_ENV`. `ensure-service` creates `HERDR_PLUGIN_STATE_DIR` with mode `0700` when it is missing before writing the launcher, and a directory creation failure is returned as an error. The `systemctl` restart command has a 15-second timeout, and failure output is included in the error capped at 4096 bytes.

### `panel`

Runs the read-only TUI panel against the runtime snapshot until quit or termination. Rejects extra arguments.

| Variable | Required | Behavior |
|----------|----------|----------|
| `HERDR_PLUGIN_STATE_DIR` | Yes | Resolves the snapshot at `<state dir>/runtime_state.json`. |

The `panel` subcommand does not require or query `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_BIN_PATH`, or `HERDR_SOCKET_PATH`. It does not read `config.json`, never writes state or mutates configuration, and adds no network listener. After validating `HERDR_PLUGIN_STATE_DIR`, it loads the snapshot at startup, polls every second and on `r`, runs the Bubble Tea program on the alternate screen with the detected color profile and dark-background preference, and restores the terminal on exit. It exits `0` on `q`/Ctrl+C or `SIGINT`/`SIGTERM`; an unexpected program error is wrapped with `panel: ` and exits `1`. Open the pane with `herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers`; add `--placement split|tab|zoomed|popup|overlay` to override the default `overlay` placement.

## Configuration file

Path: `$HERDR_PLUGIN_CONFIG_DIR/config.json`. The service reads it once at startup; unknown JSON fields and trailing JSON data are rejected. Top-level string fields and route `action` values are trimmed.

| Key | Type | Required | Default | Rules |
|-----|------|----------|---------|-------|
| `listen_addr` | String | Yes | None | Must be non-empty after trimming. Used as the HTTP listen address, for example `127.0.0.1:8787`. |
| `webhook_path` | String | No | `/webhooks/grafana` | Empty uses the default; otherwise must start with `/`. |
| `agent_origin_dir` | String | No | Empty (disabled) | Leading and trailing whitespace is trimmed. When non-empty, must be an absolute path. Directory where `spawn_agent` records each pane's trigger origin for `telegram-notify` through `shared/agentorigin`. |
| `grafana` | Object | Yes | None | Holds webhook verification settings. |
| `grafana.hmac_secret` | String | Yes | None | Must be non-empty after trimming. Errors name the config path and field but never include the value. |
| `grafana.signature_header` | String | No | `X-Grafana-Alerting-Signature` | Header name carrying the hex HMAC-SHA256 signature. Empty uses the default. |
| `grafana.timestamp_header` | String | No | Empty | Empty disables timestamp verification. Non-empty requires the timestamp header and changes the signed message as described below. |
| `grafana.timestamp_max_skew_seconds` | Integer | No | `300` | Used as seconds of allowed absolute clock skew when `timestamp_header` is set. The value `0` is replaced by `300`; negative values are rejected at config load. |
| `routes` | Array | Yes | None | Must contain at least one route. |
| `routes[i].match` | Object of string to string | No | Empty | Dotted field paths to exact string values. Empty keys are rejected. Omitted or `{}` is a catch-all. |
| `routes[i].action` | String | Yes | None | Must be non-empty and registered: `spawn_agent` or `ignore`. |
| `routes[i].params` | JSON object | Depends on action | None | Passed to the action. Validated at startup by the action. |

At startup, `router.New` validates every route: the action must be registered, and `action.Validate(params)` must accept the raw params. For `spawn_agent`, startup validation checks non-empty JSON with no unknown fields, required non-empty parameters, compilable Go templates, and loadable and compilable prompt files. For `ignore`, startup validation accepts omitted, `null`, or `{}` params and rejects any other value. Any failure prevents `serve` from starting.

## Route matching and template fields

Routes are evaluated in list order and the first matching route wins. `match` is a map of dotted event field paths to exact string values, such as `labels.alertname`, `labels.severity`, `annotations.team`, or `status`. Every entry must match. Field lookup traverses the event field maps and compares the values with Go's `fmt.Sprint` string representation. A route with `match: {}` or an omitted `match` matches every firing alert and is intended to be last as a catch-all. When no route matches, the service logs the event, returns HTTP 200, runs no action, and records no dedupe entry.

Each firing alert produces one event with source `grafana`, kind `alert.firing`, and dedupe ID `<fingerprint>:<startsAt normalized to UTC RFC3339Nano>`. The template data is the event's field map. All known top-level fields are present even when the payload omits them; map fields are non-nil empty maps, and string fields are empty strings when absent. Templates use Go `text/template` with `missingkey=zero`, so missing keys inside `labels`, `annotations`, and other string maps render as empty strings.

| Top-level field | Go type | Source and normalization |
|-----------------|---------|-------------------------|
| `labels` | `map[string]string` | Alert labels; non-nil, empty when absent. |
| `annotations` | `map[string]string` | Alert annotations; non-nil, empty when absent. |
| `values` | `map[string]string` | Alert values stringified with `fmt.Sprint`; `null` becomes empty string, numbers keep their JSON literal text, and booleans become `true`/`false`. |
| `fingerprint` | `string` | Alert fingerprint as supplied; required for firing alerts. |
| `startsAt` | `string` | Alert `startsAt` normalized to UTC RFC3339Nano; required for firing alerts and must parse as RFC3339Nano. |
| `endsAt` | `string` | Alert `endsAt` as supplied. |
| `status` | `string` | Per-alert status trimmed and lowercased; `firing` for processed events. |
| `generatorURL` | `string` | Alert `generatorURL` as supplied. |
| `dashboardURL` | `string` | Alert `dashboardURL` as supplied. |
| `panelURL` | `string` | Alert `panelURL` as supplied. |
| `silenceURL` | `string` | Alert `silenceURL` as supplied. |
| `imageURL` | `string` | Alert `imageURL` as supplied. |
| `receiver` | `string` | Group-level `receiver`. |
| `orgID` | `int` | Group-level `orgId`. |
| `orgId` | `int` | Group-level `orgId`, duplicated for compatibility. |
| `groupLabels` | `map[string]string` | Group-level `groupLabels`; non-nil, empty when absent. |
| `commonLabels` | `map[string]string` | Group-level `commonLabels`; non-nil, empty when absent. |
| `commonAnnotations` | `map[string]string` | Group-level `commonAnnotations`; non-nil, empty when absent. |
| `externalURL` | `string` | Group-level `externalURL`. |
| `title` | `string` | Group-level `title`. |
| `message` | `string` | Group-level `message`. |
| `version` | `string` | Group-level `version`. |
| `groupKey` | `string` | Group-level `groupKey`. |
| `truncatedAlerts` | `int` | Group-level `truncatedAlerts`. |
| `state` | `string` | Group-level `state`. |

Template rendering is used for `spawn_agent` parameters `workspace`, `cwd`, `agent_kind`, and optional `agent_name`, and for each prompt file body. `prompt_file` itself is a static filename, not a template. Template syntax errors in params or prompt files fail startup validation. At request preparation, referencing an unknown top-level field or failing template execution rejects the alert before any Herdr side effect.

## Prompt files

Prompt sources live in `ansible/prompts/`, which is gitignored and contains no committed prompt content. The Ansible playbook copies each regular file's basename into the runtime prompts directory `$HERDR_PLUGIN_CONFIG_DIR/prompts/`, creating that directory with mode `0700` and files with mode `0600`. If `ansible/prompts/` is absent, the playbook creates an empty runtime prompts directory; routes referencing missing files then fail service startup.

A route's `prompt_file` is resolved as a relative filename under the runtime prompts directory. Empty names, absolute paths, `.`, paths that escape the directory through `..`, and non-regular files are rejected. The service reads and compiles referenced prompt files at startup through route validation and caches compiled templates per process. Prompt syntax errors fail startup; prompt file edits require a service restart. At preparation, the prompt template renders against the event fields, and an empty or whitespace-only result fails preparation.

## Grafana webhook behavior

The HTTP server listens on `listen_addr` and serves only `webhook_path`. Request handling order is: path check (404), method check (405 with `Allow: POST`), body read with a 1 MiB limit (413 when exceeded; other read errors 400), HMAC verification (401), JSON parsing and firing-alert validation (400), then event handling (200, 500, or 503).

HMAC verification uses hex HMAC-SHA256 and constant-time comparison. Without a timestamp header it signs the raw request body. With `grafana.timestamp_header` configured, the request must contain a Unix-seconds timestamp in that header; the plugin verifies HMAC-SHA256 over `timestamp + ":" + body`, rejects missing or non-integer timestamps, and rejects timestamps whose absolute difference from the current time exceeds `timestamp_max_skew_seconds`. The signature header value is trimmed and may be lowercase or uppercase hex. A missing signature header, malformed hex, missing timestamp, invalid timestamp, stale timestamp, or signature mismatch returns 401. Verification happens before JSON parsing.

The payload parser accepts standard Alertmanager/Grafana webhook JSON. Unknown payload fields are ignored; trailing JSON data is rejected. The `alerts` array may mix firing and resolved alerts: only alerts whose trimmed, lowercased `status` is `firing` produce events; resolved and other statuses are ignored. Firing alerts must have a non-empty `fingerprint` and a parseable RFC3339Nano `startsAt`, otherwise the request returns 400 before any action runs. Groups with no firing alerts produce no events. `truncatedAlerts > 0` logs a warning but is not rejected.

| Status | Response body | When |
|--------|---------------|------|
| 200 | Empty | Webhook accepted; all firing alerts were executed, duplicates, ignored, or unmatched. |
| 400 | `bad request` | Body read error, malformed JSON, trailing JSON, or missing/invalid `fingerprint`/`startsAt` on a firing alert. |
| 401 | `unauthorized` | Missing, malformed, stale, or mismatched HMAC signature or timestamp. |
| 404 | `not found` | Path does not equal `webhook_path`. |
| 405 | `method not allowed` | Method is not `POST`; `Allow: POST` is set. |
| 413 | `request body too large` | Body exceeds 1 MiB. |
| 500 | `internal server error` | Action, engine, or dedupe persistence failure other than Herdr unavailable. |
| 503 | `service unavailable` | Herdr CLI returned `server_not_running`; no dedupe entry is recorded, so retries can succeed. |

Server timeouts are 5 seconds for reading request headers and 2 minutes for writing responses. Shutdown drains in-flight handlers for up to 15 seconds before canceling remaining actions. Error logs never include secrets, HMAC signatures, or full rendered prompts.

## Deduplication state

Dedupe state is a JSON object at `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json` mapping keys to last-seen UTC RFC3339 timestamps. The file is written with mode `0600` through a temporary file in the state directory followed by rename. A missing file starts an empty store; a corrupt or unreadable file is a fatal startup error naming the state path.

Keys are `<source>:<event id>`. Grafana keys are `grafana:<fingerprint>:<startsAt normalized to UTC RFC3339Nano>`. Route selection is not part of the key. Entries older than 7 days since their last occurrence are pruned when the state file is loaded and saved, and an expired entry encountered during a duplicate check is treated as absent and removed. Successful action execution records the key. A duplicate key is skipped, accepted with HTTP 200, and refreshes the entry timestamp and persists the state. Failed actions, unmatched alerts, and resolved alerts do not record or refresh entries. Persistence errors from dedupe checks or records return an error to the engine, which produces HTTP 500.

## Runtime snapshot

Path: `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`, version `1`, mode `0600`. `trigger-action serve` is the only writer; it writes the full file atomically through a temporary file in the state directory followed by rename (`shared/atomicfile`). The panel reads the file and never writes or mutates it.

The service constructs the snapshot store after config, prompt, router, and dedupe startup validation succeeds, writes the initial snapshot, and updates it on trigger activity, event outcomes, and every 5 seconds as a heartbeat. Shutdown closes the heartbeat goroutine without requiring a final write; the panel infers staleness from `heartbeat_at`. Snapshot write failures are logged (`write runtime snapshot: ...`), swallowed, and leave the in-memory snapshot authoritative for later retries; they never change webhook status codes, dedupe records, or action results.

Top-level fields:

| Field | Type | Semantics |
|-------|------|-----------|
| `version` | Integer | `1`. The panel rejects any other version with an error naming the got and expected (`1`) versions. |
| `service_started_at` | RFC3339 timestamp (UTC) | Time the current service run started. |
| `heartbeat_at` | RFC3339 timestamp (UTC) | Last heartbeat; the panel shows `running` while `now - heartbeat_at <= 15s` and `offline/stale` otherwise. |
| `triggers` | Array | Active trigger objects: `id` (stable persistence id, `grafana`), `name` (`Grafana webhook`), `kind` (`webhook`), `endpoint` (`http://<listen_addr><webhook_path>`), `schedule` (string, empty for the Grafana webhook), `next_check` (RFC3339 timestamp or `null`, reserved for future scheduled triggers), and optional `last_triggered_at` (RFC3339 timestamp, omitted when the trigger has never fired). |
| `routes` | Array | Validated active routes in evaluation order: `match` (string-to-string map; `{}` for catch-all), `action`, and `params` (JSON copied from active config exactly as configured; templates remain templates). Route order is significant and history route indices are zero-based. |
| `recent_events` | Array | Up to the newest 20 event outcomes for the current service run, oldest-first in the file; the panel displays them newest-first. Each object has `at` (RFC3339 timestamp), `trigger_id`, `source`, `kind`, `event_id`, optional `route` (zero-based matched route index), optional `action`, `outcome`, and `error`. |

Field semantics:

- `outcome` is exactly `duplicate`, `unmatched`, `succeeded`, or `failed`. `duplicate` is a dedupe skip; `unmatched` means no route matched; route-selected events carry zero-based `route` and `action` with `succeeded` or `failed`; `failed` includes missing-action, preparation, execution, and dedupe-persistence errors. Failures before routing, such as a dedupe check failure, use `failed` with no `route` or `action`.
- `route` and `action` are omitted unless the event reached a route-selected outcome; no speculative route or action record is written for events that do not reach an outcome. Events still prepared when an earlier execution fails in the same batch are not recorded because they did not reach an outcome.
- `error` is always present, empty when there is no error, and otherwise a single-line valid UTF-8 message of at most 512 bytes (carriage returns and newlines are replaced with spaces and truncation happens on a UTF-8 boundary).
- `event_id` is the normalized event's dedupe id; for Grafana firing alerts it is `<fingerprint>:<startsAt normalized to UTC RFC3339Nano>`.
- `last_triggered_at` updates only when the trigger hands a non-empty event batch to the engine; resolved-only or ignored payloads produce no events and do not update it. Any non-empty firing batch updates it before engine processing, including duplicate or unmatched events.
- On service startup, the previous snapshot is read best-effort. If it parses as JSON with version `1`, each current trigger inherits `last_triggered_at` from the previous snapshot with the same `id`; routes, recent events, `service_started_at`, and `heartbeat_at` are rebuilt fresh. A missing, corrupt, or unsupported-version previous snapshot logs `load previous runtime snapshot: ...` and starts fresh; it never fails startup.
- The snapshot contains only non-secret active route `match` and `params` exactly as configured and bounded operational metadata. It never contains `grafana.hmac_secret`, signature headers, prompt source content, rendered prompt text, full event `fields`, or unbounded error output. Route params include `prompt_file` filenames, not prompt content.
- `snapshot.ReadFile` returns a missing-file error wrapping `ErrNoSnapshot`, read and parse errors naming the path, and a version-mismatch error wrapping `ErrUnsupportedVersion` with the path and got/expected versions. The panel displays these errors and keeps polling.

Example snapshot:

```json
{
  "version": 1,
  "service_started_at": "2026-12-17T12:00:00Z",
  "heartbeat_at": "2026-12-17T12:34:59Z",
  "triggers": [
    {
      "id": "grafana",
      "name": "Grafana webhook",
      "kind": "webhook",
      "endpoint": "http://127.0.0.1:8787/webhooks/grafana",
      "schedule": "",
      "next_check": null,
      "last_triggered_at": "2026-12-17T12:34:56Z"
    }
  ],
  "routes": [
    {
      "match": {"labels.alertname": "One account reached 50 SSH/RTSP destinations in 1h"},
      "action": "ignore"
    },
    {
      "match": {"labels.alertname": "High CPU usage"},
      "action": "spawn_agent",
      "params": {
        "workspace": "infra",
        "cwd": "/home/usr/projects/infra",
        "agent_kind": "pi",
        "prompt_file": "investigate-high-cpu.md"
      }
    },
    {
      "match": {},
      "action": "spawn_agent",
      "params": {
        "workspace": "investigations",
        "cwd": "/home/usr/projects/on-call",
        "agent_kind": "pi",
        "prompt_file": "investigate-generic.md"
      }
    }
  ],
  "recent_events": [
    {
      "at": "2026-12-17T12:34:57Z",
      "trigger_id": "grafana",
      "source": "grafana",
      "kind": "alert.firing",
      "event_id": "abc123:2026-12-17T12:34:00Z",
      "route": 0,
      "action": "spawn_agent",
      "outcome": "succeeded",
      "error": ""
    }
  ]
}
```

## TUI panel

The manifest pane entrypoint `triggers` runs `./bin/trigger-action panel` in a terminal pane. Open it with:

```bash
herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers
```

Default placement is `overlay`. Override it with `--placement split|tab|zoomed|popup|overlay`, for example `--placement split`. The panel requires only `HERDR_PLUGIN_STATE_DIR`, is read-only, exposes no mutating controls, never reads `config.json`, writes no state, and adds no listener or endpoint. It displays the config the running service loaded, so config or route edits (including `prompt_file` names) appear only after the service restarts; prompt content is never stored or displayed.

The persistent header shows the panel title `Trigger Action`, a service state badge, heartbeat age, and the current local time. Service state is `● running` while `now - heartbeat_at <= 15s`, `○ offline/stale` when the heartbeat is older than 15 seconds, and `! snapshot error` when no valid snapshot is loaded or the latest load failed. A load error after a valid snapshot keeps the last valid data visible with a banner instead of replacing it. Colors are always accompanied by textual labels and symbols; no meaning depends on color alone.

Three tabs show item counts in the tab bar (`1 Triggers`, `2 Routes`, `3 Events`); the active tab is marked with a leading `>` in addition to color. Each tab has a selectable list and a detail pane:

- **Triggers:** List rows show name, kind, and last-fired relative time; the detail pane shows the name and id, id, kind, endpoint (`—` when empty), schedule and next-check information, last fired as a local timestamp plus relative age (or `never`), and the current service state. With no `schedule` and no `next_check`, the line reads `schedule: event-driven — no next check` (the Grafana webhook). A future scheduled trigger with both values shows `schedule: <value>` and `next check: <local timestamp> (in <relative>)`; a schedule without a next check shows `next check: unknown`; a `next_check` without a schedule shows `schedule: (none)` plus the next check.
- **Routes:** List rows show the zero-based route number, match summary (`catch-all` for an empty match), and action; the detail pane shows the route number, each matching criterion sorted as `key=value` (`any firing alert (catch-all)` for an empty match), action, and params. `spawn_agent` params display as ordered `key=value` lines (`workspace`, `cwd`, `agent_kind`, optional `agent_name`, `prompt_file`) with unknown fields preserved; other actions display pretty-printed JSON; missing params display `(none)`.
- **Events:** Newest first, bounded to the 20 newest outcomes from the current service run. List rows show local time, route number and action (or the outcome when no route was selected), outcome label, and a shortened event ID; the detail pane shows local timestamp, trigger id, source, kind, full event ID, route and action when present, outcome, and error text when present. Outcomes are labeled `✓ succeeded`, `✗ failed`, `↺ duplicate`, and `· unmatched`; duplicate and unmatched events have no route or action fields. Empty tabs show `no triggers`, `no routes`, or `no events yet`.

Panes at least 100 columns wide show the list and detail side by side; narrower panes stack the detail below the list. Panes smaller than `50x10` show `pane too small: need at least 50x10 (have <width>x<height>)` instead of a broken layout. The panel polls the snapshot every second and reloads immediately on `r`.

| Key | Action |
|-----|--------|
| `q`, `Ctrl+C` | Quit and restore the terminal. |
| `tab`, `shift+tab` | Switch to the next or previous tab. |
| `1`, `2`, `3` | Switch directly to Triggers, Routes, or Events. |
| `up`/`down`, `j`/`k` | Move list selection. |
| `home`/`end`, `g`/`G` | Jump to the first or last list item. |
| `pgup`/`pgdown` | Scroll the detail pane. |
| `r` | Reload the snapshot immediately. |
| `?` | Toggle the help view listing all bindings. |
| `esc` | Close help. |

While help is open, `?` or `esc` closes it, and `q`/Ctrl+C and `r` still work. The panel has no mutating controls: it cannot trigger or cancel actions, edit config, clear state, or write files.

Panel states:

| Situation | Panel behavior |
|-----------|----------------|
| No valid snapshot loaded and the file is missing | Badge `! snapshot error`; `no runtime snapshot yet` frame with the snapshot path and a hint to start or restart the service; polling continues. |
| No valid snapshot loaded and the file is corrupt or has an unsupported version | Badge `! snapshot error`; `snapshot error` frame with the path and sanitized error text (unsupported versions name got and expected `1`); polling continues. |
| Load fails after a valid snapshot loaded | Last valid snapshot stays visible; persistent banner `snapshot error: <message> · last valid <age>` above the content; badge `! snapshot error`; polling continues; a later valid load updates data and clears the banner. |
| Heartbeat older than 15 seconds | Badge `○ offline/stale` with the last heartbeat age; the last snapshot remains visible. |
| Missing or empty section data | Empty list and detail show `no triggers`, `no routes`, or `no events yet`. |
| Pane below `50x10` | `pane too small` hint with minimum and current size. |

Snapshot load errors never exit the panel; it stays interactive and keeps polling. The panel exits on `q`/Ctrl+C, `SIGINT`/`SIGTERM`, or an unexpected terminal program error.

### TUI dependency exception

The root module records `charm.land/bubbletea/v2 v2.4.1`, `charm.land/lipgloss/v2 v2.1.1`, `charm.land/bubbles/v2 v2.2.2`, their transitive modules, and `github.com/charmbracelet/colorprofile` in `go.mod`/`go.sum`. Only `internal/panel` and the panel wiring in `cmd/trigger-action` import this stack; all other trigger-action packages and `shared/` import only the Go standard library plus repository packages. The three TUI modules use `charm.land/...` module paths, not redirecting `github.com/charmbracelet/...` paths. No cgo, nested `go.mod`/`go.sum`, or `vendor/` directory is added. [ADR-0009](../decisions/0009-observe-trigger-action-with-snapshot-and-tui-panel.md) records the approved exception.

## `ignore` action

`ignore` accepts no params: omit `params`, set it to `null`, or set it to `{}`. Any other value, including an object with fields, fails startup validation. `Prepare` returns no prepared value and `Execute` performs no Herdr call. A matched alert is accepted with HTTP `200`, its dedupe key is recorded on success like other successful actions, and the runtime snapshot records the zero-based route and action `ignore` with outcome `succeeded`. Put exact-match `ignore` routes before a catch-all route to suppress specific alerts without spawning agents. Route matching is exact, so changes to an alert rule title require updating the route's `labels.alertname` value.

## `spawn_agent` action

`spawn_agent` is configured in a route's `params`.

| Param | Type | Required | Templated | Rules |
|-------|------|----------|-----------|-------|
| `workspace` | String | Yes | Yes | Non-empty after trimming and after rendering. Exact Herdr workspace label match. Creates a workspace when none matches; more than one match fails as ambiguous. |
| `cwd` | String | Yes | Yes | Non-empty after trimming and after rendering. Rendered value must be an absolute path to an existing directory. |
| `agent_kind` | String | Yes | Yes | Non-empty after trimming and after rendering; passed to `herdr agent start --kind`. Herdr validates the kind. |
| `agent_name` | String | No | Yes | Optional template. When configured, the rendered name must match `^[a-z][a-z0-9_-]{0,31}$`. |
| `prompt_file` | String | Yes | No | Non-empty static filename relative to `$HERDR_PLUGIN_CONFIG_DIR/prompts/`. |

Unknown params fields and trailing JSON are rejected. Startup validation checks param structure, required fields, compiled parameter templates, and the prompt file. Preparation renders `workspace`, `cwd`, `agent_kind`, optional `agent_name`, checks non-empty rendered strings, verifies `cwd` is absolute and an existing directory, renders the prompt file to non-whitespace, and validates the final agent name pattern before any Herdr side effect.

When `agent_name` is empty, the default name is `alert-<first 8 chars of fingerprint>-<first 6 lowercase hex chars of SHA-256(startsAt normalized to UTC RFC3339Nano)>`; for fingerprint `c6eadffa33fcdf37` and `startsAt` `2026-01-02T03:04:05Z`, the name is `alert-c6eadffa-f5edb4`. Before starting the agent, the action lists live agents with `herdr agent list` and selects the first free name among `<name>`, `<name>-2`, `<name>-3`, and so on; each candidate truncates the base so the result is at most 32 characters. Only non-empty `name` values from live agents participate in collision checks.

`Execute` calls the Herdr CLI using `HERDR_BIN_PATH` (fallback `herdr`) and inherits the process environment, including `HERDR_SOCKET_PATH` from the launcher. The CLI sequence is:

1. `herdr agent list` to collect live agent names.
2. `herdr workspace list` to find a workspace with the exact label; if none matches, `herdr workspace create --cwd <cwd> --label <workspace> --no-focus`.
3. `herdr tab create --workspace <workspace_id> --cwd <cwd> --no-focus` and read `result.root_pane.pane_id`.
4. `herdr agent start <agent_name> --kind <agent_kind> --pane <pane_id>`.
5. `herdr agent prompt <agent_name> <prompt>` with the rendered prompt as one argv value, without `--wait`, and without a shell.
6. After the prompt succeeds, if `agent_origin_dir` is configured, write the pane's origin record through `shared/agentorigin` with `source`, `kind`, `event_id`, `alert_name` (`labels.alertname`), `severity` (`labels.severity`), `summary` (`annotations.summary`), `fingerprint`, `starts_at`, the pane ID, and the chosen agent name. Origin write failures are logged and do not fail the action.

The client decodes each Herdr CLI success envelope `{ "id": ..., "result": ... }`. Non-zero exits are parsed as stderr JSON error envelopes `{ "id": ..., "error": { "code": ..., "message": ... } }`; the code `server_not_running` maps to `ErrServerNotRunning`, which produces HTTP 503, and other codes or messages produce action errors that produce HTTP 500. The whole action runs under a 90-second context derived from the service's detached action base context, not the HTTP request context; the HTTP handler still waits for the action result. If a Herdr step fails, no dedupe entry is recorded so Grafana can retry. A retry after a partial failure can leave a partially created workspace, tab, or agent in place.

## Engine and service lifecycle

The engine serializes event handling with a single mutex, so dedupe checks and Herdr mutations cannot race. For each HTTP batch it parses all firing alerts first, then in the preparation phase checks each key in the dedupe store, routes each event, and calls `Prepare` for every selected action without executing any action. A key repeated within one batch is checked only once, so duplicate `fingerprint` and `startsAt` alerts in one webhook execute at most once. Preparation errors abort the batch before any action runs. Execution then proceeds in alert order and stops at the first error. Successful earlier alerts remain recorded in dedupe; the failed alert and later alerts are not recorded, so Grafana retries can process them. A failed action maps to HTTP 503 when the error wraps `herdr.ErrServerNotRunning`, otherwise HTTP 500.

The service constructs the runtime snapshot store after config, prompt, router, and dedupe validation succeeds. `snapshot.Store.Handler` wraps the engine handler to set `last_triggered_at` for non-empty event batches and attach the trigger id; the engine's optional `Observer` receives duplicate, unmatched, succeeded, and failed outcomes with zero-based route and action attribution only for route-selected outcomes, feeding `recent_events`. A nil observer or a failing observer/snapshot write logs and is swallowed without changing engine return values, dedupe entries, or action results. See [Runtime snapshot](#runtime-snapshot) and [TUI panel](#tui-panel).

While running, the watchdog sends a raw `{"id":"watchdog","method":"ping","params":{}}` request over the Unix socket at `HERDR_SOCKET_PATH` immediately and then every 5 seconds, with a 2-second timeout per attempt. A `pong` result resets the failure count. After 4 consecutive failures (about 20 seconds), the watchdog returns `herdr server unavailable`; the HTTP server shuts down gracefully and `serve` exits with status 0. `SIGTERM` and `SIGINT` also shut down gracefully and exit 0 after waiting up to 15 seconds for in-flight handlers and canceling remaining action contexts. A trigger listen error or unexpected watchdog error exits with status 1. Logs use stderr with `log.SetFlags(0)` and prefix `trigger-action: `; under systemd they go to journald.

## Systemd unit and launcher

The Ansible unit template is `ansible/templates/herdr-trigger-action-plugin.service.j2` and installs to `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` (default `~/.config/systemd/user/herdr-trigger-action-plugin.service`) with mode `0644`. The rendered unit is:

```ini
[Unit]
Description=Herdr trigger-action engine

[Service]
Type=simple
ExecStart=<launcher path>
Restart=on-failure
RestartSec=2
```

The unit has no `[Install]` section. Ansible never enables or starts it; it runs `systemctl --user daemon-reload` only when the unit template changed. The unit's `ExecStart` is `$HERDR_PLUGIN_STATE_DIR/run-service.sh`, the launcher written by `ensure-service` with mode `0700` and atomically replaced on each Herdr startup hook run. The launcher execs the current plugin checkout's `bin/trigger-action serve`, so a plugin update followed by a Herdr start or handoff runs the new binary. Manual restarts use `systemctl --user restart herdr-trigger-action-plugin.service`.

The playbook computes the Herdr state directory as `$XDG_STATE_HOME/herdr/plugins/my-herdr-plugins.trigger-action`, or `$HOME/.local/state/herdr/plugins/my-herdr-plugins.trigger-action` when `XDG_STATE_HOME` is unset. The launcher path is the `run-service.sh` file inside that directory.

## Ansible variables and files

Run Ansible commands from `ansible/`, which uses `ansible/ansible.cfg` with `inventory = inventory.yml` and `vault_password_file = .vault_pass`.

| File or variable | Type or source | Required or default | Rules and rendered result |
|------------------|----------------|---------------------|--------------------------|
| `vault_grafana_webhook_hmac_secret` | `ansible/group_vars/all/vault.yml` (encrypted) | Required; vault placeholder is empty | Must be non-empty after trimming and string coercion before the playbook calls Herdr. Rendered into `grafana.hmac_secret`. Never stored in `trigger-action.yml` or committed in plaintext. |
| `trigger_action_routes` | `ansible/group_vars/all/trigger-action.yml` | Required; default contains two `ignore` routes for the opal-vpn scan-cardinality alert titles followed by a catch-all `spawn_agent` route | Must contain at least one route and is rendered into `routes`. The default catch-all route uses workspace `opal-vpn`, cwd `/home/usr/1progr/1MY/opal-vpn`, agent kind `pi`, and prompt file `investigate-generic.md`. |
| `herdr_bin` | `ansible/group_vars/all/vars.yml` (plaintext) | Default `herdr` | Invoked as `{{ herdr_bin }} plugin config-dir my-herdr-plugins.trigger-action` to locate the config directory; override with `-e herdr_bin=...` for temporary test executables. |
| `herdr_agent_origin_dir` | `ansible/group_vars/all/vars.yml` (plaintext) | Default `{{ (lookup('env', 'XDG_STATE_HOME') or (lookup('env', 'HOME') ~ '/.local/state')) }}/my-herdr-plugins/agent-origins` | Shared origin-record directory rendered into both plugin configs as `agent_origin_dir` and created by the playbook with mode `0700`. |
| `trigger_action_plugin_id` | `ansible/group_vars/all/trigger-action.yml` | `my-herdr-plugins.trigger-action` | Plugin id used in config-dir lookup and the systemd unit launcher path. |
| `trigger_action_systemd_user_dir` | `ansible/group_vars/all/trigger-action.yml` | `{{ (lookup('env', 'XDG_CONFIG_HOME') or (lookup('env', 'HOME') ~ '/.config')) }}/systemd/user` | Destination directory for the unit file; created with mode `0700`. |

Single-use runtime defaults are hardcoded in `ansible/templates/trigger-action-config.json.j2`: `listen_addr` (`10.44.0.12:8787`), `webhook_path` (`/webhooks/grafana`), `grafana.signature_header` (`X-Grafana-Alerting-Signature`), `grafana.timestamp_header` (`""`), and `grafana.timestamp_max_skew_seconds` (`300`). Edit the template to change them. The launcher path in `ansible/templates/herdr-trigger-action-plugin.service.j2` is computed inline from `$XDG_STATE_HOME` or `$HOME/.local/state`, `trigger_action_plugin_id`, and `run-service.sh`.

Ansible files:

| Path | Purpose |
|------|---------|
| `ansible/group_vars/all/vars.yml` | Non-secret shared variables such as `herdr_bin` and `herdr_agent_origin_dir`. |
| `ansible/group_vars/all/trigger-action.yml` | Non-secret trigger-action variables `trigger_action_plugin_id`, `trigger_action_systemd_user_dir`, and `trigger_action_routes`. |
| `ansible/group_vars/all/vault.yml` | Vault-encrypted `vault_grafana_webhook_hmac_secret`. |
| `ansible/templates/trigger-action-config.json.j2` | Renders `config.json` with the vault secret, `agent_origin_dir`, hardcoded single-use defaults, and routes. |
| `ansible/templates/herdr-trigger-action-plugin.service.j2` | Renders the systemd user unit with the computed launcher path. |
| `ansible/prompts/` | Gitignored operator prompt source files; copied to `$HERDR_PLUGIN_CONFIG_DIR/prompts/`. |
| `ansible/playbook.yml` | Tagged `trigger-action` tasks for assertions, config directory discovery, config and unit rendering, prompt copying, and conditional daemon reload. |

Playbook tasks tagged `trigger-action` perform these actions in order: assert the vault secret and routes are present; ensure the shared `herdr_agent_origin_dir` directory exists with mode `0700`; locate the config directory with `{{ herdr_bin }} plugin config-dir {{ trigger_action_plugin_id }}`; ensure the config directory mode `0700`; render `config.json` mode `0600`; ensure `$HERDR_PLUGIN_CONFIG_DIR/prompts` mode `0700`; stat `{{ playbook_dir }}/prompts`; find files there when present; copy each basename into the runtime prompts directory mode `0600`; ensure the systemd user directory mode `0700`; render the unit mode `0644`; and run `systemctl --user daemon-reload` when the unit changed. No task enables, starts, or restarts the service.

## Errors and exit statuses

The binary logs errors to stderr with the prefix `trigger-action: ` and no timestamp prefix, and exits with status 1 on a returned error.

| Command or condition | Exit status | Behavior |
|----------------------|-------------|----------|
| Missing, unknown, or extra subcommand arguments | 1 | Usage or unknown subcommand error. |
| `serve` missing `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, or `HERDR_SOCKET_PATH` | 1 | Error names the missing variable. |
| `serve` config, prompt, route, or dedupe load failure, listen failure, or trigger error | 1 | Error wraps the cause and names the config, prompt, action, or state path as applicable; secrets are not echoed. |
| `serve` `SIGTERM`/`SIGINT` or watchdog `herdr server unavailable` | 0 | HTTP server drained, remaining actions canceled. |
| `serve` unexpected watchdog error | 1 | Watchdog error wrapped and returned. |
| `ensure-service` missing any of `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_PLUGIN_ROOT`, `HERDR_BIN_PATH`, `HERDR_SOCKET_PATH` | 1 | Error names the missing variable and no launcher is written. |
| `ensure-service` launcher write failure or `systemctl --user restart herdr-trigger-action-plugin.service` failure/timeout | 1 | Error names the launcher path or unit; systemctl output is capped at 4096 bytes. |
| `ensure-service` success | 0 | Launcher written and restart command succeeded. |
| `panel` missing `HERDR_PLUGIN_STATE_DIR` or extra arguments | 1 | `panel: ...` error before the TUI starts. |
| `panel` clean quit (`q`/Ctrl+C) or `SIGINT`/`SIGTERM` | 0 | Terminal restored. |
| `panel` unexpected Bubble Tea program error | 1 | Error wrapped with `panel: `. |
| `panel` missing, corrupt, or unsupported-version snapshot | None (panel keeps running) | Error frame or banner described in [TUI panel](#tui-panel); polling continues and the panel never exits on snapshot errors. |
| `serve` previous runtime snapshot missing, corrupt, or unsupported version | None (service keeps running) | Warning logged (`load previous runtime snapshot: ...`); service starts fresh instead of failing. |
| `serve` runtime snapshot write or observer callback failure | None (service keeps running) | Logged (`write runtime snapshot: ...`, `record trigger activity ...`, `observe event outcome: ...`) and swallowed; in-memory snapshot remains authoritative; webhook status codes, dedupe records, and action results are unchanged. |
| `serve` `spawn_agent` origin-record write failure | None (action still succeeds) | Logged (`record agent origin: ...`) and swallowed; no dedupe change, so the spawned agent and report remain; `telegram-notify` falls back to the base message without trigger details. |
