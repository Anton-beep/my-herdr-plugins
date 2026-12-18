# Trigger Action

Herdr plugin (`my-herdr-plugins.trigger-action`) that receives signed Grafana alert webhooks, matches firing alerts against ordered routes, and either spawns a coding agent in a configured Herdr workspace and working directory with a rendered prompt file or ignores the alert without side effects.

The webhook engine runs in a systemd user service. Herdr's plugin startup hook writes a stable launcher and restarts `herdr-trigger-action-plugin.service`, the engine exits when the default Herdr session's socket disappears, and a read-only TUI panel in a Herdr plugin pane displays the service's runtime snapshot. Only Linux and the default Herdr session are supported.

## How it works

- The manifest declares one startup hook, `["./bin/trigger-action", "ensure-service"]`, and one `[[panes]]` entrypoint `triggers` (`["./bin/trigger-action", "panel"]`, default placement `overlay`). It declares no events or actions.
- Grafana sends `POST` requests to `http://<listen_addr><webhook_path>` with an HMAC-SHA256 signature over the raw request body.
- The service verifies the signature, parses firing alerts, ignores resolved alerts, deduplicates episodes in a persistent state file, and evaluates routes in order.
- The first matching route runs its configured action: `spawn_agent` finds or creates a Herdr workspace by label, opens a tab at the configured `cwd`, starts an agent, submits the rendered prompt file, and records the trigger origin for that pane; `ignore` accepts the alert without running any action or Herdr side effect.
- `telegram-notify` reads the shared origin record after its 5-minute recheck and reports the trigger plus the agent's terminal output in the existing Telegram message; trigger recording is best-effort and `shared/agentorigin`, `shared/agentoutput`, and `shared/telegram` provide the shared implementation.
- The service owns `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`, a version 1 snapshot written atomically with mode `0600` containing active triggers, ordered routes, and the newest 20 event outcomes, updated on trigger activity, event outcomes, and a 5-second heartbeat. The `panel` subcommand reads only that snapshot and requires only `HERDR_PLUGIN_STATE_DIR`.
- Prompt files and non-secret route settings are deployed by Ansible; the prompt files remain Go templates rendered by the service at request time. The HMAC secret is stored only in Ansible Vault.

See [Configure Trigger Action](../../docs/plugins/trigger-action.md) for step-by-step setup, the [TUI panel](#tui-panel) section below for panel use, and [Trigger Action Reference](../../docs/reference/trigger-action.md) for the complete technical reference.

## Install, build, and setup

Installing, linking, or enabling the plugin is a manual step; setting up this repository does not install any plugin. After the repository is published, install it with:

```bash
herdr plugin install Anton-beep/my-herdr-plugins/plugins/trigger-action
```

Herdr runs the manifest build command from the plugin root:

```bash
go build -trimpath -o bin/trigger-action ./cmd/trigger-action
```

The built `bin/trigger-action` binary is gitignored and is not committed.

### Ansible setup

Run Ansible commands from the repository's `ansible/` directory. The playbook requires `herdr` on `PATH` (or a `herdr_bin` override) and the gitignored `ansible/.vault_pass` file matching `ansible/group_vars/all/vault.yml`.

1. Store the Grafana webhook HMAC secret in Ansible Vault. Generate a value with `openssl rand -hex 32`, then set `vault_grafana_webhook_hmac_secret` in `ansible/group_vars/all/vault.yml` using `ansible-vault edit group_vars/all/vault.yml`. Do not commit the generated value or a decrypted vault file.

2. Create prompt source files under `ansible/prompts/`. This directory is gitignored and no real prompt content is committed. The default route in `ansible/group_vars/all/trigger-action.yml` references `investigate-generic.md`, so create `ansible/prompts/investigate-generic.md` or change the route's `prompt_file` to a file you create. The playbook copies these files into `$HERDR_PLUGIN_CONFIG_DIR/prompts/` with directory mode `0700` and file mode `0600`. If `ansible/prompts/` is absent, the playbook creates an empty runtime prompts directory, and `serve` fails startup while a configured route references a missing prompt file.

3. Edit non-secret variables in `ansible/group_vars/all/trigger-action.yml`: `trigger_action_routes`, `trigger_action_plugin_id`, and `trigger_action_systemd_user_dir`. The default route configuration is:

   ```yaml
   trigger_action_routes:
     - match:
         labels.alertname: "One account reached 50 SSH/RTSP destinations in 1h"
       action: "ignore"
     - match:
         labels.alertname: "One account reached 200 SSH/RTSP destinations in 1h"
       action: "ignore"
     - match: {}
       action: "spawn_agent"
       params:
         workspace: "opal-vpn"
         cwd: "/home/usr/1progr/1MY/opal-vpn"
         agent_kind: "pi"
         prompt_file: "investigate-generic.md"
   ```

   The default routes ignore the two opal-vpn scan-cardinality alert titles before the catch-all spawns an agent for every other firing alert.

   The shared `herdr_agent_origin_dir` variable in `ansible/group_vars/all/vars.yml` (default `$XDG_STATE_HOME/my-herdr-plugins/agent-origins` or `$HOME/.local/state/my-herdr-plugins/agent-origins`) sets the directory where `trigger-action` writes agent origin records and `telegram-notify` reads them. The playbook creates it with mode `0700` and renders it as `agent_origin_dir` into both plugin configs.

   Single-use runtime defaults are hardcoded in `ansible/templates/trigger-action-config.json.j2`: `listen_addr` (`10.44.0.12:8787`), `webhook_path` (`/webhooks/grafana`), `grafana.signature_header` (`X-Grafana-Alerting-Signature`), `grafana.timestamp_header` (empty), and `grafana.timestamp_max_skew_seconds` (`300`). Edit that template to change them. The service unit's launcher path is computed in `ansible/templates/herdr-trigger-action-plugin.service.j2`.

   Put specific label-matching routes before a catch-all route (`match: {}` or an omitted `match`). Routes are checked in order and the first match wins; the catch-all catches every remaining firing alert.

4. Copy prompt files and render the configuration and systemd unit by running the playbook from `ansible/`:

   ```bash
   ansible-playbook playbook.yml
   ```

   The playbook asserts that `vault_grafana_webhook_hmac_secret` and at least one route are non-empty, creates the shared `herdr_agent_origin_dir` directory with mode `0700`, locates the plugin config directory with `{{ herdr_bin }} plugin config-dir my-herdr-plugins.trigger-action`, writes `config.json` with mode `0600`, copies prompt files, writes `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` (default `~/.config/systemd/user/herdr-trigger-action-plugin.service`) with mode `0644`, and runs `systemctl --user daemon-reload` when the unit changed. It never enables or starts the service and never restarts a running service. Trigger-action tasks are tagged `trigger-action`; use `--tags trigger-action` to run only these tasks.

5. Configure a Grafana webhook contact point as described below, then start or restart Herdr so the startup hook writes the launcher and starts the service. Running `ensure-service` is what creates `$HERDR_PLUGIN_STATE_DIR/run-service.sh`; a manual `systemctl --user restart herdr-trigger-action-plugin.service` only works after the launcher exists. After later config or prompt changes, either restart Herdr or run `systemctl --user restart herdr-trigger-action-plugin.service` manually because `serve` loads config and prompt templates at startup.

## Grafana contact point

Configure the contact point in Grafana's UI:

1. Open **Alerts & IRM** → **Alerting** → **Notification configuration** → **Contact points**.
2. Add a contact point and choose the **Webhook** integration.
3. Set **URL** to `http://10.44.0.12:8787/webhooks/grafana`, using the host and port from `listen_addr` and the path from `webhook_path`. The default `10.44.0.12:8787` binds the EasyTier VPN interface; adjust it and the firewall if Grafana runs elsewhere.
4. Set the HTTP method to **POST**.
5. Set **HMAC Signature Secret** to the exact value stored in `vault_grafana_webhook_hmac_secret`.
6. Set **HMAC Signature Header** to `X-Grafana-Alerting-Signature` or the configured `signature_header` value.
7. Leave **Timestamp Header** empty when `timestamp_header` is empty. If you configure `timestamp_header`, enter the same header name in Grafana; the plugin then requires a Unix-seconds timestamp header and verifies the signature over `timestamp + ":" + body`, rejecting values outside `timestamp_max_skew_seconds`.
8. Save the contact point and route alerts to it using the relevant notification policy or alert rule.

Only `POST` requests are accepted. Resolved alerts are ignored; Grafana retries non-2xx responses while the service is running.

## Service lifecycle

- On Herdr startup after session restore and again after live handoff, Herdr runs the manifest startup hook `./bin/trigger-action ensure-service`.
- `ensure-service` validates `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_PLUGIN_ROOT`, `HERDR_BIN_PATH`, and `HERDR_SOCKET_PATH`. It creates `HERDR_PLUGIN_STATE_DIR` with mode `0700` when missing, writes the launcher `$HERDR_PLUGIN_STATE_DIR/run-service.sh` atomically with mode `0700`, then runs `systemctl --user restart herdr-trigger-action-plugin.service` with a 15-second timeout and no existence checks.
- The launcher exports the captured config directory, state directory, Herdr binary path, and default-session socket path; it deliberately does not export `HERDR_ENV`. It execs `<plugin root>/bin/trigger-action serve`, so updating the plugin and restarting Herdr runs the new binary from the new versioned checkout path.
- The unit template `ansible/templates/herdr-trigger-action-plugin.service.j2` renders `Type=simple`, `ExecStart=<launcher path>`, `Restart=on-failure`, `RestartSec=2`, and no `[Install]` section. Ansible installs it but never enables or starts it.
- After config, prompt, route, and dedupe validation succeeds, `serve` constructs the runtime snapshot store, reads any previous `$HERDR_PLUGIN_STATE_DIR/runtime_state.json` best-effort to inherit each trigger's `last_triggered_at` by `id`, resets routes, recent events, and service timestamps, writes the initial snapshot atomically with mode `0600`, and starts a 5-second heartbeat. Trigger activity and event outcomes update the snapshot; snapshot write and observer failures are logged and never change webhook status codes, dedupe records, or action results.
- `serve` pings the Herdr Unix socket every 5 seconds with a 2-second timeout. After 4 consecutive ping failures (about 20 seconds), it shuts down the HTTP server gracefully and exits with status 0. A successful ping resets the failure count, so short restarts and handoffs are tolerated.
- `SIGTERM` and `SIGINT` stop accepting requests, drain in-flight handlers for up to 15 seconds, cancel remaining action contexts, and exit with status 0. Shutdown closes the snapshot heartbeat goroutine without requiring a final snapshot write.
- The plugin state directory holds `run-service.sh`, `grafana_dedupe.json`, and `runtime_state.json`. `serve` is the only writer of the dedupe and snapshot files; the panel reads `runtime_state.json` without writing anything.
- Logs go to stderr with prefix `trigger-action: ` and appear in journald under systemd. Logs never include secrets, HMAC signatures, or full rendered prompts.

Inspect service logs with:

```bash
journalctl --user -u herdr-trigger-action-plugin.service -f
```

## TUI panel

The plugin opens a read-only, auto-refreshing Bubble Tea terminal UI in a Herdr plugin pane. Open it with:

```bash
herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers
```

The manifest pane entrypoint `triggers` defaults to placement `overlay`. Override the placement when opening it:

```bash
herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers --placement split
```

Valid placements are `split`, `tab`, `zoomed`, `popup`, and `overlay`. No Herdr core, configuration, or keybinding changes are required.

`./bin/trigger-action panel` requires only `HERDR_PLUGIN_STATE_DIR`; it does not require or query `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_BIN_PATH`, or `HERDR_SOCKET_PATH`, rejects extra arguments, never reads `config.json`, and never writes or mutates state. It exits `0` on `q`/Ctrl+C or `SIGINT`/`SIGTERM` after restoring the terminal.

### Panel layout and tabs

The persistent header shows the panel title, a service state badge, heartbeat age, and current local time. The badge is `● running` while `now - heartbeat_at <= 15s`, `○ offline/stale` when the heartbeat is older than 15 seconds, and `! snapshot error` when no valid snapshot is loaded or the latest load failed. Colors are always accompanied by labels and symbols, so no meaning depends on color alone.

Three tabs with item counts show the active configuration and recent activity, with a selectable list and a detail pane:

- **Triggers** lists the active trigger with name, kind, and last-fired relative time; the detail pane shows the name and id, id, kind, endpoint, schedule and next-check information, last fired as local time plus relative age (or `never`), and the current service state. The Grafana webhook shows `schedule: event-driven — no next check`. A future scheduled trigger with `schedule` and `next_check` shows `schedule: <value>` plus `next check: <local timestamp> (in <relative>)`; a schedule without a next check shows `next check: unknown`; a `next_check` without a schedule shows `schedule: (none)` plus the next check.
- **Routes** lists each active route in evaluation order with its zero-based route number, match summary (`catch-all` for an empty match), and action. The detail pane shows the full sorted `key=value` match criteria (`any firing alert (catch-all)` when empty), action, and params. `spawn_agent` params appear as ordered `key=value` lines (`workspace`, `cwd`, `agent_kind`, optional `agent_name`, `prompt_file`) with unknown fields preserved; other actions render pretty-printed JSON; missing params render `(none)`.
- **Events** lists the newest 20 outcomes from the current service run, newest first, showing local time, route number and action (or the outcome when no route was selected), outcome label, and a shortened event ID. The detail pane shows the local timestamp, trigger id, source, kind, full event ID, route and action when present, outcome, and error text when present. Outcomes are labeled `✓ succeeded`, `✗ failed`, `↺ duplicate`, and `· unmatched`; duplicate and unmatched events have no route or action fields. Empty tabs show `no triggers`, `no routes`, or `no events yet`.

Panes at least 100 columns wide show the list and detail side by side; narrower panes stack the detail below the list. Panes smaller than `50x10` show `pane too small: need at least 50x10 (have <width>x<height>)` instead of a broken layout. The panel polls the snapshot every second and reloads immediately on `r`.

### Keybindings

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

The panel exposes no mutating controls: it cannot trigger or cancel actions, edit config, clear state, or write files. While help is open, `?` or `esc` closes it, and `q`/Ctrl+C and `r` still work.

### Runtime snapshot

Path: `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`; `version` is `1`; mode `0600`; writes use a temporary file plus atomic rename through `shared/atomicfile`. `serve` is the only writer. It writes the full snapshot after startup validation, on trigger activity and event outcomes, and every 5 seconds as a heartbeat, and closes the heartbeat on shutdown without requiring a final write.

Schema summary:

| Field | Semantics |
|-------|-----------|
| `version` | Snapshot schema version, currently `1`; the panel rejects other versions with an error naming the got and expected versions. |
| `service_started_at` | UTC timestamp when the current service run started. |
| `heartbeat_at` | UTC timestamp of the last heartbeat; `now - heartbeat_at <= 15s` is `running`, otherwise `offline/stale`. |
| `triggers` | Active triggers with `id`, `name`, `kind`, `endpoint`, `schedule`, `next_check`, and optional `last_triggered_at`. The Grafana trigger uses id `grafana`, name `Grafana webhook`, kind `webhook`, endpoint `http://<listen_addr><webhook_path>`, empty `schedule`, `null` `next_check`, and omits `last_triggered_at` until it has fired. |
| `routes` | Active routes in evaluation order with `match`, `action`, and `params` copied from active config exactly as configured; templates remain templates and `prompt_file` is a filename, not prompt content. |
| `recent_events` | Up to the newest 20 outcomes for the current service run with `at`, `trigger_id`, `source`, `kind`, `event_id`, optional zero-based `route`, optional `action`, `outcome`, and `error`. |

`outcome` is exactly one of `duplicate`, `unmatched`, `succeeded`, or `failed`. Route-selected events include zero-based `route` and `action` and finish as `succeeded` or `failed`; duplicate, unmatched, and pre-routing failures omit them, and no speculative route or action record is written for events that do not reach an outcome. `error` is always present, empty when there is no error, and otherwise single-line valid UTF-8 of at most 512 bytes. `last_triggered_at` updates only when the trigger hands a non-empty event batch to the engine; resolved-only or ignored payloads do not count.

On service startup, the previous snapshot is read best-effort: each current trigger inherits `last_triggered_at` from a parseable previous version 1 snapshot with the same `id`, while routes, recent events, service timestamps, and heartbeat are rebuilt fresh. A missing, corrupt, or unsupported-version previous snapshot logs a warning and starts fresh; it never fails startup. Snapshot write and observer failures are logged and swallowed, leaving the in-memory snapshot authoritative and later writes to retry; they never change webhook status codes, dedupe records, or action results.

The snapshot is safe to display and contains only non-secret active route match criteria and params as configured plus bounded operational metadata. It never contains the Grafana HMAC secret, signature headers, prompt source content, rendered prompt text, full event `fields`, or unbounded error output. The panel never reads `config.json`, so routes and triggers reflect what the running service loaded; config or route edits (including `prompt_file` names) appear only after the service restarts, and prompt content is never stored or displayed.

### Failure states

| Situation | Panel behavior |
|-----------|----------------|
| Missing snapshot and no valid snapshot loaded yet | Badge `! snapshot error`; `no runtime snapshot yet` frame with the snapshot path and a hint to start or restart the service; polling continues and clears once a valid snapshot appears. |
| Corrupt or unsupported-version snapshot and no valid snapshot loaded yet | Badge `! snapshot error`; `snapshot error` frame with the path and a sanitized error naming got and expected versions for unsupported versions; polling continues. |
| Load error after a valid snapshot loaded | Last valid data stays visible under a persistent `snapshot error: <message> · last valid <age>` banner above the content; badge `! snapshot error`; polling continues and a later valid load clears the banner. |
| Heartbeat older than 15 seconds | Badge `○ offline/stale` with the last heartbeat age; the last snapshot remains visible. |
| Pane smaller than `50x10` | `pane too small: need at least 50x10 (have <width>x<height>)` hint. |
| Empty tab | `no triggers`, `no routes`, or `no events yet`. |

Snapshot load errors never exit the panel; it stays interactive and keeps polling. The panel exits only on `q`/Ctrl+C, `SIGINT`/`SIGTERM`, or an unexpected terminal program error.

### Dependencies

The TUI uses an approved third-party dependency exception: `charm.land/bubbletea/v2 v2.4.1`, `charm.land/lipgloss/v2 v2.1.1`, `charm.land/bubbles/v2 v2.2.2`, their transitive modules, and `github.com/charmbracelet/colorprofile`, pinned in the repository-root `go.mod`/`go.sum`. Only `plugins/trigger-action/internal/panel` and the panel wiring in `cmd/trigger-action` import this stack; core trigger, engine, router, snapshot, action, dedupe, prompt, service, and shared packages stay on the standard library plus repository packages. The three TUI modules use `charm.land/...` module paths rather than redirecting `github.com/charmbracelet/...` paths, and there is no cgo, nested `go.mod`/`go.sum`, or `vendor/` directory. See [ADR-0009](../../docs/decisions/0009-observe-trigger-action-with-snapshot-and-tui-panel.md).

## Configuration

The service reads `$HERDR_PLUGIN_CONFIG_DIR/config.json` once at startup. Unknown JSON fields and trailing JSON data are rejected. Strings are whitespace-trimmed.

| Key | Type | Required | Default | Rules |
|-----|------|----------|---------|-------|
| `listen_addr` | String | Yes | None | Non-empty listen address such as `127.0.0.1:8787`. |
| `webhook_path` | String | No | `/webhooks/grafana` | Must start with `/`. |
| `agent_origin_dir` | String | No | Empty (disabled) | Absolute path where spawned agent origin records are written for `telegram-notify`; rendered by Ansible from `herdr_agent_origin_dir`. |
| `grafana.hmac_secret` | String | Yes | None | Non-empty after trimming; errors never include the value. |
| `grafana.signature_header` | String | No | `X-Grafana-Alerting-Signature` | HTTP header carrying the hex HMAC-SHA256 signature. |
| `grafana.timestamp_header` | String | No | Empty | When set, requests must include this Unix-seconds header and the signature covers `timestamp + ":" + body`. |
| `grafana.timestamp_max_skew_seconds` | Integer | No | `300` | Allowed absolute difference from the current time in seconds when `timestamp_header` is set. `0` is replaced by the default `300`; negative values are rejected at config load. |
| `routes` | Array | Yes | None | At least one route. Each route requires a registered `action`; empty `match` keys are rejected. |

Route objects contain:

| Field | Type | Required | Behavior |
|-------|------|----------|----------|
| `match` | Object of string to string | No | Dotted event field paths mapped to exact string values. Every entry must match. Omitted or `{}` is a catch-all for firing alerts not matched earlier. |
| `action` | String | Yes | Registered action name: `spawn_agent` or `ignore`. An unknown action fails startup. |
| `params` | JSON object | Depends on action | Passed to the action. For `spawn_agent`, unknown fields and missing required fields fail startup route validation. |

Example configuration shape:

```json
{
  "listen_addr": "127.0.0.1:8787",
  "webhook_path": "/webhooks/grafana",
  "agent_origin_dir": "/home/user/.local/state/my-herdr-plugins/agent-origins",
  "grafana": {
    "hmac_secret": "from Ansible Vault",
    "signature_header": "X-Grafana-Alerting-Signature",
    "timestamp_header": "",
    "timestamp_max_skew_seconds": 300
  },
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
  ]
}
```

If no route matches a firing alert, the service logs the event, accepts the webhook with status 200, runs no action, and records no dedupe entry. Route selection is not part of the dedupe key.

The TUI panel does not read `config.json`; it displays the active routes and triggers from `runtime_state.json`, so config or route edits (including `prompt_file` names) become visible in the panel only after the service restarts, and prompt content is never stored or displayed.

## Prompt templates

Routes reference prompt files by relative filename in `prompt_file`. Files are resolved under `$HERDR_PLUGIN_CONFIG_DIR/prompts/`; absolute paths, paths that escape that directory, and non-regular files are rejected. The service loads and compiles each referenced prompt at startup; missing files or template syntax errors fail startup. Prompt files are cached per process, so edits require a service restart.

Prompt files use the same Go `text/template` data as route params. All known top-level event fields are always present, and `labels`, `annotations`, `values`, `groupLabels`, `commonLabels`, and `commonAnnotations` are non-nil string maps, so missing optional values render as empty strings instead of failing. Referencing an unknown top-level field fails preparation before any Herdr mutation. A prompt that renders empty or whitespace-only fails the action.

Example prompt file:

```markdown
# Investigate {{ .labels.alertname }}

Fingerprint: {{ .fingerprint }}
Started at: {{ .startsAt }}
Severity: {{ .labels.severity }}
Summary: {{ .annotations.summary }}
Runbook: {{ .annotations.runbook_url }}
Dashboard: {{ .dashboardURL }}
```

Supported top-level fields are `labels`, `annotations`, `values`, `fingerprint`, `startsAt`, `endsAt`, `status`, `generatorURL`, `dashboardURL`, `panelURL`, `silenceURL`, `imageURL`, `receiver`, `orgID`, `orgId`, `groupLabels`, `commonLabels`, `commonAnnotations`, `externalURL`, `title`, `message`, `version`, `groupKey`, `truncatedAlerts`, and `state`. See the [Reference](../../docs/reference/trigger-action.md#route-matching-and-template-fields) for types and normalization.

## ignore action

`ignore` accepts no params: omit `params`, set it to `null`, or set it to `{}`. Any other value, including an object with fields, fails startup validation. `Prepare` returns no prepared value and `Execute` performs no Herdr call. A matched alert is accepted with HTTP 200, its dedupe key is recorded on success like other successful actions, and the panel records the zero-based route and action `ignore` with outcome `succeeded`.

Put exact-match `ignore` routes before a catch-all route to suppress specific alerts. Route matching is exact, so if an alert rule title changes (for example, when a threshold changes), update the route's `labels.alertname` value too.

## spawn_agent action

Route params for `spawn_agent`:

| Param | Required | Templated | Rules |
|-------|----------|-----------|-------|
| `workspace` | Yes | Yes | Non-empty rendered Herdr workspace label; exact label match. Creates the workspace when no match exists; more than one matching workspace is an ambiguous error. |
| `cwd` | Yes | Yes | Non-empty rendered absolute path to an existing directory. Used for workspace creation and the new tab. |
| `agent_kind` | Yes | Yes | Non-empty rendered kind passed to `herdr agent start --kind`. Herdr validates the kind. |
| `agent_name` | No | Yes | Rendered name must match `[a-z][a-z0-9_-]{0,31}`. When empty, the default name is `alert-<first 8 chars of fingerprint>-<first 6 hex chars of sha256(normalized startsAt)>`. |
| `prompt_file` | Yes | No | Static filename relative to `$HERDR_PLUGIN_CONFIG_DIR/prompts/`. |

All validation and template rendering happen before any Herdr workspace, tab, or agent side effect. `Execute` then calls the Herdr CLI with `HERDR_BIN_PATH` (fallback `herdr`) and inherits `HERDR_SOCKET_PATH`:

1. `herdr agent list` to collect live agent names.
2. `herdr workspace list` to find a workspace with the exact configured label.
3. If no workspace matches: `herdr workspace create --cwd <cwd> --label <workspace> --no-focus`.
4. `herdr tab create --workspace <workspace_id> --cwd <cwd> --no-focus`.
5. `herdr agent start <agent_name> --kind <agent_kind> --pane <pane_id>`.
6. `herdr agent prompt <agent_name> <prompt>` as a single argv value, without `--wait`, so the action returns after submission while the investigation continues.
7. If `agent_origin_dir` is configured, write the pane's origin record through `shared/agentorigin` after the prompt succeeds. Origin write failures are logged and do not fail the action.

If a live agent already uses the selected name, the action picks the first free name among `<name>-2`, `<name>-3`, and so on, truncating the base so the result stays within 32 characters. The whole action is bounded to 90 seconds and is detached from the HTTP request context, while the HTTP handler still waits for the result to choose its response status. If a Herdr step fails, no dedupe entry is recorded and Grafana can retry; a retry after a partial failure may leave a partially created workspace, tab, or agent in place.

## HMAC, status codes, and deduplication

- The HTTP server serves only `webhook_path` and accepts only `POST`. Request bodies are limited to 1 MiB. Path checks happen before method checks, and HMAC verification happens on the raw body before JSON parsing.
- The signature is lowercase or uppercase hex HMAC-SHA256 over the raw body, or over `timestamp + ":" + body` when `timestamp_header` is set. Comparison is constant-time. Missing, malformed, stale, or mismatched signatures return 401.
- Only firing alerts are processed. Resolved alerts and non-firing statuses are ignored. Firing alerts require `fingerprint` and a parseable RFC3339Nano `startsAt`. Unknown payload fields are ignored; trailing JSON data is rejected. `truncatedAlerts > 0` is logged as a warning.

| Status | When |
|--------|------|
| 200 | Webhook accepted, or all firing alerts were duplicates/ignored, or no route matched. |
| 400 | Malformed JSON or trailing data, or missing/invalid `fingerprint`/`startsAt` on a firing alert. |
| 401 | Missing, malformed, stale, or invalid HMAC signature or timestamp header. |
| 404 | Request path is not `webhook_path`. |
| 405 | Method is not `POST`; the response includes `Allow: POST`. |
| 413 | Body exceeds 1 MiB. |
| 500 | Action, engine, or dedupe persistence failure other than Herdr being unavailable. |
| 503 | Herdr is unavailable (`server_not_running`); no dedupe entry is recorded, so retry can succeed. |

Deduplication state lives in `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json` with mode `0600` and atomic temp-file-plus-rename writes. Keys are `<source>:<event id>`; Grafana events use `grafana:<fingerprint>:<UTC RFC3339Nano startsAt>`. Entries expire 7 days after their last successful or duplicate occurrence and are pruned when the state file is loaded and saved; an expired entry found during a duplicate check is treated as absent and removed. Successful actions record the key; duplicate keys are skipped, accepted with status 200, and refresh the entry timestamp. Resolved alerts and unmatched alerts record nothing. A corrupt or unreadable state file is a fatal startup error.

For a batch of firing alerts, all alerts are parsed, dedupe-checked, routed, and prepared before any action executes. Actions execute in alert order and stop at the first failure; earlier successful alerts remain recorded in dedupe, and Grafana retries the failed and later alerts.

## Troubleshooting

| Symptom | Cause and fix |
|---------|---------------|
| Service exits immediately at startup, or restarts repeatedly | Check `journalctl --user -u herdr-trigger-action-plugin.service`. A missing or invalid `config.json`, missing or malformed prompt file, unknown action, invalid route params, or corrupt `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json` is fatal. Fix the file or rerun Ansible, then restart the service. |
| Startup fails with a missing prompt error | The route references a file that is not in `$HERDR_PLUGIN_CONFIG_DIR/prompts/`. Create the file in `ansible/prompts/`, rerun the playbook from `ansible/`, and restart the service. For the default route, create `ansible/prompts/investigate-generic.md`. |
| Grafana reports 401 | The HMAC secret, signature header, or timestamp header does not match between `config.json` and the Grafana contact point. Re-enter the same `vault_grafana_webhook_hmac_secret` value in Grafana, check `grafana.signature_header` and `grafana.timestamp_header` in `ansible/templates/trigger-action-config.json.j2` and the rendered `config.json`, rerun the playbook, and restart the service. If timestamp verification is enabled, the timestamp must be Unix seconds within the configured skew. |
| Grafana reports 503 | Herdr is not running or the default session socket is unavailable (`server_not_running`). Start the default Herdr session; no dedupe entry was recorded, so a Grafana retry can succeed. |
| Grafana reports 400 | Check the payload is a single valid JSON object with `fingerprint` and parseable `startsAt` on every firing alert. |
| Grafana reports 500 | Check the service log for the action or dedupe error. Common causes include a missing `cwd`, an ambiguous workspace label, or a Herdr CLI failure. |
| Herdr startup hook reports `systemctl` failure | The systemd user unit is not installed. Run the playbook from `ansible/` and verify the unit exists at `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` (default `~/.config/systemd/user/herdr-trigger-action-plugin.service`). |
| No service starts after Ansible | Ansible installs but does not enable or start the unit. Start or restart Herdr so the startup hook runs `ensure-service`, or run `systemctl --user restart herdr-trigger-action-plugin.service` after the launcher has been written by a startup hook. |
| Config or prompt edits have no effect | `serve` loads config and prompt templates once at startup. Restart Herdr or run `systemctl --user restart herdr-trigger-action-plugin.service`. |
| An `ignore` route does not suppress an alert | Routes match `labels.alertname` exactly and the first matching route wins. Check the alert's actual rule title and the route order; update the match if the opal-vpn threshold or title changed. |
| Dedupe state is corrupt | Startup fails with the state path in the error. Move or remove `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json`, then restart; removing it clears dedupe history. |
| Panel shows `no runtime snapshot yet` | `serve` has not written `$HERDR_PLUGIN_STATE_DIR/runtime_state.json` yet, or the service failed startup. Check `journalctl --user -u herdr-trigger-action-plugin.service`, fix the startup error, and start or restart Herdr or the service. The panel keeps polling and clears once a valid snapshot appears. |
| Panel shows a snapshot error frame or banner | `runtime_state.json` is missing, corrupt, has an unsupported version, or cannot be read. The panel keeps the last valid snapshot visible with a banner and keeps polling. Check the service log for `write runtime snapshot` errors and restart the service to write a fresh snapshot. |
| Panel header shows `offline/stale` | The heartbeat is older than 15 seconds because the service stopped or the default Herdr session ended. Check the service log, then restart Herdr or run `systemctl --user restart herdr-trigger-action-plugin.service`. The last snapshot remains visible while stale. |
| Panel shows routes or triggers that do not match edited config | The panel displays the config loaded by the running service, which reads config and prompts once at startup. Restart Herdr or run `systemctl --user restart herdr-trigger-action-plugin.service` after edits. |
| Panel shows a `pane too small` hint | Resize the pane to at least `50x10`. Panes 100 columns or wider show list and detail side by side; narrower panes stack them vertically. |

## Extension guide

Triggers, routing, actions, and event handling are separate packages; the boundaries are Go packages, not runtime-loaded plugins. Adding a trigger or action means adding a package and wiring it in `cmd/trigger-action/main.go`.

- **Event** (`internal/event`): normalized `Event{Source, Kind, ID, Fields}`. An optional `ID` forms the dedupe key `<source>:<id>`; an empty `ID` disables dedupe for that event.
- **Trigger** (`internal/trigger`): implement `Name() string` and `Run(ctx context.Context, handle trigger.Handler) error`. `handle` receives a batch of events; the Grafana HTTP trigger is the first implementation and exposes a `snapshot.Trigger` descriptor with optional `schedule` and `next_check` fields for future scheduled triggers. To add another source, implement the interface, supply its descriptor to `snapshot.Open`, wrap its handler with `snapshot.Store.Handler` to record `last_triggered_at` for non-empty batches, and start it next to the Grafana trigger in `runServe`.
- **Router** (`internal/router`): maps an event to at most one `Invocation{Action, Params, RouteIndex}` using ordered config routes and exact dotted-path matches, where `RouteIndex` is the zero-based index of the first matching route. A future decision model can replace the routing stage in the engine wiring without changing triggers or actions.
- **Action** (`internal/action`): implement `Name() string`, `Validate(params json.RawMessage) error`, `Prepare(req action.Request) (action.Prepared, error)`, and `Execute(ctx context.Context, prepared action.Prepared) error`. Register the action with `action.NewRegistry` in `runServe`; route config references it by `Name`. `Validate` runs at startup for every route; `Prepare` must finish all validation and rendering before `Execute` performs side effects. `spawn_agent` and `ignore` are registered by default. The panel renders `spawn_agent` params in a fixed order and other actions as pretty-printed JSON.
- **Engine** (`internal/engine`): serializes batches with one mutex, checks dedupe, routes, prepares all events before executing any action, executes in order, records dedupe keys on success, and bounds each action to 90 seconds on a base context detached from the request. It accepts an optional `Observer` (`SetObserver`; `Observation{Event, RouteIndex, Action, Outcome, Err}` in `internal/engine/observer.go`) that receives `duplicate`, `unmatched`, `succeeded`, or `failed` outcomes with route and action attribution only for route-selected outcomes. A nil observer preserves existing behavior, and observer failures are logged and swallowed.
- **Runtime snapshot** (`internal/snapshot`): defines version 1 `Snapshot`, `Trigger`, `Route`, and `RecentEvent`; `Store` owns `runtime_state.json`, writes atomically with mode `0600`, implements `engine.Observer` with the newest 20 outcomes and sanitized errors, and wraps trigger handlers to record `last_triggered_at` only for non-empty event batches. `ReadFile` validates version `1` for the panel.
- **Agent origin** (`shared/agentorigin`): writes one per-pane record after a successful `spawn_agent` prompt and exposes atomic lookup/delete with a 7-day TTL. `telegram-notify` consumes it on `done`; `shared/agentoutput` reads `herdr agent read`, and `shared/telegram` provides the Telegram client and message splitting.

## Development and verification

Run these commands from `plugins/trigger-action`:

```bash
go test ./...
go vet ./...
go build -trimpath -o bin/trigger-action ./cmd/trigger-action
```

Build the documentation from the repository root:

```bash
uv run --with-requirements docs/requirements.txt zensical build --strict
```

Tests and verification must never invoke the real `herdr` or `systemctl` binaries or touch the user's real Herdr config/state directories or systemd user state. Use temporary directories, fake `herdr` and `systemctl` scripts, and fake Unix sockets. Panel model and view tests are headless: they inject snapshots, clock, location, color profile, and window sizes and never open a real TTY; runtime snapshot tests use temporary state directories and injected clocks. Test fixtures must not use `ansible/prompts/`; create prompt files in temporary directories or committed `testdata` instead. Never commit secrets, rendered `config.json` files, or prompt files, and remove any built binary before committing.
