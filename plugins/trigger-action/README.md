# Trigger Action

Herdr plugin (`my-herdr-plugins.trigger-action`) that receives signed Grafana alert webhooks, matches firing alerts against ordered routes, and spawns a coding agent in a configured Herdr workspace and working directory with a rendered prompt file.

The webhook engine runs in a systemd user service. Herdr's plugin startup hook writes a stable launcher and restarts `herdr-trigger-action-plugin.service`, and the engine exits when the default Herdr session's socket disappears. Only Linux and the default Herdr session are supported.

## How it works

- The manifest declares one startup hook, `["./bin/trigger-action", "ensure-service"]`, and no events, actions, or panes.
- Grafana sends `POST` requests to `http://<listen_addr><webhook_path>` with an HMAC-SHA256 signature over the raw request body.
- The service verifies the signature, parses firing alerts, ignores resolved alerts, deduplicates episodes in a persistent state file, and evaluates routes in order.
- The first matching route runs `spawn_agent`, which finds or creates a Herdr workspace by label, opens a tab at the configured `cwd`, starts an agent, and submits the rendered prompt file.
- Prompt files and non-secret route settings are deployed by Ansible; the prompt files remain Go templates rendered by the service at request time. The HMAC secret is stored only in Ansible Vault.

See [Configure Trigger Action](../../docs/how-to/configure-trigger-action.md) for step-by-step setup and [Trigger Action Reference](../../docs/reference/trigger-action.md) for the complete technical reference.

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

2. Create prompt source files under `ansible/prompts/`. This directory is gitignored and no real prompt content is committed. The default route in `ansible/group_vars/all/config.yml` references `investigate-generic.md`, so create `ansible/prompts/investigate-generic.md` or change the route's `prompt_file` to a file you create. The playbook copies these files into `$HERDR_PLUGIN_CONFIG_DIR/prompts/` with directory mode `0700` and file mode `0600`. If `ansible/prompts/` is absent, the playbook creates an empty runtime prompts directory, and `serve` fails startup while a configured route references a missing prompt file.

3. Edit non-secret deployment variables in `ansible/group_vars/all/config.yml`: `trigger_action_listen_addr`, `trigger_action_webhook_path`, `trigger_action_hmac_signature_header`, `trigger_action_hmac_timestamp_header`, `trigger_action_hmac_timestamp_max_skew_seconds`, and `trigger_action_routes`. The default configuration is:

   ```yaml
   trigger_action_listen_addr: "127.0.0.1:8787"
   trigger_action_webhook_path: "/webhooks/grafana"
   trigger_action_hmac_signature_header: "X-Grafana-Alerting-Signature"
   trigger_action_hmac_timestamp_header: ""
   trigger_action_hmac_timestamp_max_skew_seconds: 300
   trigger_action_routes:
     - match: {}
       action: "spawn_agent"
       params:
         workspace: "investigations"
         cwd: "{{ lookup('env', 'HOME') }}/investigations"
         agent_kind: "pi"
         prompt_file: "investigate-generic.md"
   ```

   Put specific label-matching routes before a catch-all route (`match: {}` or an omitted `match`). Routes are checked in order and the first match wins; the catch-all catches every remaining firing alert.

4. Copy prompt files and render the configuration and systemd unit by running the playbook from `ansible/`:

   ```bash
   ansible-playbook playbook.yml
   ```

   The playbook asserts that `vault_grafana_webhook_hmac_secret` and at least one route are non-empty, locates the plugin config directory with `{{ herdr_bin }} plugin config-dir my-herdr-plugins.trigger-action`, writes `config.json` with mode `0600`, copies prompt files, writes `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` (default `~/.config/systemd/user/herdr-trigger-action-plugin.service`) with mode `0644`, and runs `systemctl --user daemon-reload` when the unit changed. It never enables or starts the service and never restarts a running service. Trigger-action tasks are tagged `trigger-action`; use `--tags trigger-action` to run only these tasks.

5. Configure a Grafana webhook contact point as described below, then start or restart Herdr so the startup hook writes the launcher and starts the service. Running `ensure-service` is what creates `$HERDR_PLUGIN_STATE_DIR/run-service.sh`; a manual `systemctl --user restart herdr-trigger-action-plugin.service` only works after the launcher exists. After later config or prompt changes, either restart Herdr or run `systemctl --user restart herdr-trigger-action-plugin.service` manually because `serve` loads config and prompt templates at startup.

## Grafana contact point

Configure the contact point in Grafana's UI:

1. Open **Alerts & IRM** → **Alerting** → **Notification configuration** → **Contact points**.
2. Add a contact point and choose the **Webhook** integration.
3. Set **URL** to `http://<host>:<port>/webhooks/grafana`, using the host and port from `listen_addr` and the path from `webhook_path`. The default `127.0.0.1:8787` only accepts local connections; use a reachable listen address and firewall rules if Grafana runs on another host.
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
- `serve` pings the Herdr Unix socket every 5 seconds with a 2-second timeout. After 4 consecutive ping failures (about 20 seconds), it shuts down the HTTP server gracefully and exits with status 0. A successful ping resets the failure count, so short restarts and handoffs are tolerated.
- `SIGTERM` and `SIGINT` stop accepting requests, drain in-flight handlers for up to 15 seconds, cancel remaining action contexts, and exit with status 0.
- Logs go to stderr with prefix `trigger-action: ` and appear in journald under systemd. Logs never include secrets, HMAC signatures, or full rendered prompts.

Inspect service logs with:

```bash
journalctl --user -u herdr-trigger-action-plugin.service -f
```

## Configuration

The service reads `$HERDR_PLUGIN_CONFIG_DIR/config.json` once at startup. Unknown JSON fields and trailing JSON data are rejected. Strings are whitespace-trimmed.

| Key | Type | Required | Default | Rules |
|-----|------|----------|---------|-------|
| `listen_addr` | String | Yes | None | Non-empty listen address such as `127.0.0.1:8787`. |
| `webhook_path` | String | No | `/webhooks/grafana` | Must start with `/`. |
| `grafana.hmac_secret` | String | Yes | None | Non-empty after trimming; errors never include the value. |
| `grafana.signature_header` | String | No | `X-Grafana-Alerting-Signature` | HTTP header carrying the hex HMAC-SHA256 signature. |
| `grafana.timestamp_header` | String | No | Empty | When set, requests must include this Unix-seconds header and the signature covers `timestamp + ":" + body`. |
| `grafana.timestamp_max_skew_seconds` | Integer | No | `300` | Allowed absolute difference from the current time in seconds when `timestamp_header` is set. `0` is replaced by the default `300`; negative values are rejected at config load. |
| `routes` | Array | Yes | None | At least one route. Each route requires a registered `action`; empty `match` keys are rejected. |

Route objects contain:

| Field | Type | Required | Behavior |
|-------|------|----------|----------|
| `match` | Object of string to string | No | Dotted event field paths mapped to exact string values. Every entry must match. Omitted or `{}` is a catch-all for firing alerts not matched earlier. |
| `action` | String | Yes | Registered action name; currently only `spawn_agent`. An unknown action fails startup. |
| `params` | JSON object | Depends on action | Passed to the action. For `spawn_agent`, unknown fields and missing required fields fail startup route validation. |

Example configuration shape:

```json
{
  "listen_addr": "127.0.0.1:8787",
  "webhook_path": "/webhooks/grafana",
  "grafana": {
    "hmac_secret": "from Ansible Vault",
    "signature_header": "X-Grafana-Alerting-Signature",
    "timestamp_header": "",
    "timestamp_max_skew_seconds": 300
  },
  "routes": [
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
| Grafana reports 401 | The HMAC secret, signature header, or timestamp header does not match between `config.json` and the Grafana contact point. Re-enter the same `vault_grafana_webhook_hmac_secret` value in Grafana, check `trigger_action_hmac_signature_header` and `trigger_action_hmac_timestamp_header`, rerun the playbook, and restart the service. If timestamp verification is enabled, the timestamp must be Unix seconds within the configured skew. |
| Grafana reports 503 | Herdr is not running or the default session socket is unavailable (`server_not_running`). Start the default Herdr session; no dedupe entry was recorded, so a Grafana retry can succeed. |
| Grafana reports 400 | Check the payload is a single valid JSON object with `fingerprint` and parseable `startsAt` on every firing alert. |
| Grafana reports 500 | Check the service log for the action or dedupe error. Common causes include a missing `cwd`, an ambiguous workspace label, or a Herdr CLI failure. |
| Herdr startup hook reports `systemctl` failure | The systemd user unit is not installed. Run the playbook from `ansible/` and verify the unit exists at `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` (default `~/.config/systemd/user/herdr-trigger-action-plugin.service`). |
| No service starts after Ansible | Ansible installs but does not enable or start the unit. Start or restart Herdr so the startup hook runs `ensure-service`, or run `systemctl --user restart herdr-trigger-action-plugin.service` after the launcher has been written by a startup hook. |
| Config or prompt edits have no effect | `serve` loads config and prompt templates once at startup. Restart Herdr or run `systemctl --user restart herdr-trigger-action-plugin.service`. |
| Dedupe state is corrupt | Startup fails with the state path in the error. Move or remove `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json`, then restart; removing it clears dedupe history. |

## Extension guide

Triggers, routing, actions, and event handling are separate packages; the boundaries are Go packages, not runtime-loaded plugins. Adding a trigger or action means adding a package and wiring it in `cmd/trigger-action/main.go`.

- **Event** (`internal/event`): normalized `Event{Source, Kind, ID, Fields}`. An optional `ID` forms the dedupe key `<source>:<id>`; an empty `ID` disables dedupe for that event.
- **Trigger** (`internal/trigger`): implement `Name() string` and `Run(ctx context.Context, handle trigger.Handler) error`. `handle` receives a batch of events; the Grafana HTTP trigger is the first implementation. To add another source, implement the interface and start it next to the Grafana trigger in `runServe`.
- **Router** (`internal/router`): maps an event to at most one `Invocation{Action, Params}` using ordered config routes and exact dotted-path matches. A future decision model can replace the routing stage in the engine wiring without changing triggers or actions.
- **Action** (`internal/action`): implement `Name() string`, `Validate(params json.RawMessage) error`, `Prepare(req action.Request) (action.Prepared, error)`, and `Execute(ctx context.Context, prepared action.Prepared) error`. Register the action with `action.NewRegistry` in `runServe`; route config references it by `Name`. `Validate` runs at startup for every route; `Prepare` must finish all validation and rendering before `Execute` performs side effects.
- **Engine** (`internal/engine`): serializes batches with one mutex, checks dedupe, routes, prepares all events before executing any action, executes in order, records dedupe keys on success, and bounds each action to 90 seconds on a base context detached from the request.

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

Tests and verification must never invoke the real `herdr` or `systemctl` binaries or touch the user's real Herdr config/state directories or systemd user state. Use temporary directories, fake `herdr` and `systemctl` scripts, and fake Unix sockets. Test fixtures must not use `ansible/prompts/`; create prompt files in temporary directories or committed `testdata` instead. Never commit secrets, rendered `config.json` files, or prompt files, and remove any built binary before committing.
