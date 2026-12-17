# Trigger Action Reference

This reference lists the manifest, subcommands, environment variables, config keys, route matching, template fields, prompt files, HMAC webhook behavior, deduplication state, `spawn_agent` action, systemd unit, Ansible variables, and error behavior of the `trigger-action` plugin.

## Plugin manifest

Manifest path: `plugins/trigger-action/herdr-plugin.toml`.

| Field | Value |
|-------|-------|
| `id` | `my-herdr-plugins.trigger-action` |
| `name` | `Trigger Action` |
| `version` | `0.1.0` |
| `min_herdr_version` | `0.9.5` |
| `description` | `Run configurable actions in Herdr from external triggers.` |
| `platforms` | `["linux"]` |
| `[[build]].command` | `["go", "build", "-trimpath", "-o", "bin/trigger-action", "./cmd/trigger-action"]` |
| `[[startup]].command` | `["./bin/trigger-action", "ensure-service"]` |

The manifest declares one startup hook and no `[[events]]`, actions, or panes. The plugin targets Linux and only the default Herdr session.

## Subcommands and environment

Binary entrypoint: `./bin/trigger-action <serve|ensure-service>`. A missing subcommand, unknown subcommand, or extra argument exits with status 1 and a usage error.

### `serve`

Loads config, prompts, and dedupe state once, runs the Grafana webhook server and the Herdr socket watchdog, and exits when either stops. Requires no arguments.

| Variable | Required | Default | Behavior |
|----------|----------|---------|----------|
| `HERDR_PLUGIN_CONFIG_DIR` | Yes | None | Directory containing `config.json` and `prompts/`. |
| `HERDR_PLUGIN_STATE_DIR` | Yes | None | Directory containing `grafana_dedupe.json`. |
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

## Configuration file

Path: `$HERDR_PLUGIN_CONFIG_DIR/config.json`. The service reads it once at startup; unknown JSON fields and trailing JSON data are rejected. Top-level string fields and route `action` values are trimmed.

| Key | Type | Required | Default | Rules |
|-----|------|----------|---------|-------|
| `listen_addr` | String | Yes | None | Must be non-empty after trimming. Used as the HTTP listen address, for example `127.0.0.1:8787`. |
| `webhook_path` | String | No | `/webhooks/grafana` | Empty uses the default; otherwise must start with `/`. |
| `grafana` | Object | Yes | None | Holds webhook verification settings. |
| `grafana.hmac_secret` | String | Yes | None | Must be non-empty after trimming. Errors name the config path and field but never include the value. |
| `grafana.signature_header` | String | No | `X-Grafana-Alerting-Signature` | Header name carrying the hex HMAC-SHA256 signature. Empty uses the default. |
| `grafana.timestamp_header` | String | No | Empty | Empty disables timestamp verification. Non-empty requires the timestamp header and changes the signed message as described below. |
| `grafana.timestamp_max_skew_seconds` | Integer | No | `300` | Used as seconds of allowed absolute clock skew when `timestamp_header` is set. The value `0` is replaced by `300`; negative values are rejected at config load. |
| `routes` | Array | Yes | None | Must contain at least one route. |
| `routes[i].match` | Object of string to string | No | Empty | Dotted field paths to exact string values. Empty keys are rejected. Omitted or `{}` is a catch-all. |
| `routes[i].action` | String | Yes | None | Must be non-empty and registered; currently only `spawn_agent`. |
| `routes[i].params` | JSON object | Depends on action | None | Passed to the action. Validated at startup by the action. |

At startup, `router.New` validates every route: the action must be registered, and `action.Validate(params)` must accept the raw params. For `spawn_agent`, startup validation checks non-empty JSON with no unknown fields, required non-empty parameters, compilable Go templates, and loadable and compilable prompt files. Any failure prevents `serve` from starting.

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

## `spawn_agent` action

`spawn_agent` is the only registered action and is configured in a route's `params`.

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

The client decodes each Herdr CLI success envelope `{ "id": ..., "result": ... }`. Non-zero exits are parsed as stderr JSON error envelopes `{ "id": ..., "error": { "code": ..., "message": ... } }`; the code `server_not_running` maps to `ErrServerNotRunning`, which produces HTTP 503, and other codes or messages produce action errors that produce HTTP 500. The whole action runs under a 90-second context derived from the service's detached action base context, not the HTTP request context; the HTTP handler still waits for the action result. If a Herdr step fails, no dedupe entry is recorded so Grafana can retry. A retry after a partial failure can leave a partially created workspace, tab, or agent in place.

## Engine and service lifecycle

The engine serializes event handling with a single mutex, so dedupe checks and Herdr mutations cannot race. For each HTTP batch it parses all firing alerts first, then in the preparation phase checks each key in the dedupe store, routes each event, and calls `Prepare` for every selected action without executing any action. A key repeated within one batch is checked only once, so duplicate `fingerprint` and `startsAt` alerts in one webhook execute at most once. Preparation errors abort the batch before any action runs. Execution then proceeds in alert order and stops at the first error. Successful earlier alerts remain recorded in dedupe; the failed alert and later alerts are not recorded, so Grafana retries can process them. A failed action maps to HTTP 503 when the error wraps `herdr.ErrServerNotRunning`, otherwise HTTP 500.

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
| `vault_grafana_webhook_hmac_secret` | `ansible/group_vars/all/vault.yml` (encrypted) | Required; vault placeholder is empty | Must be non-empty after trimming and string coercion before the playbook calls Herdr. Rendered into `grafana.hmac_secret`. Never stored in `config.yml` or committed in plaintext. |
| `trigger_action_listen_addr` | `ansible/group_vars/all/config.yml` | Default `127.0.0.1:8787` | Rendered into `listen_addr`. |
| `trigger_action_webhook_path` | `ansible/group_vars/all/config.yml` | Default `/webhooks/grafana` | Rendered into `webhook_path`. |
| `trigger_action_hmac_signature_header` | `ansible/group_vars/all/config.yml` | Default `X-Grafana-Alerting-Signature` | Rendered into `grafana.signature_header`. |
| `trigger_action_hmac_timestamp_header` | `ansible/group_vars/all/config.yml` | Default empty string | Rendered into `grafana.timestamp_header`. |
| `trigger_action_hmac_timestamp_max_skew_seconds` | `ansible/group_vars/all/config.yml` | Default `300` | Coerced to integer and rendered into `grafana.timestamp_max_skew_seconds`. |
| `trigger_action_routes` | `ansible/group_vars/all/config.yml` | Required; default contains one catch-all `spawn_agent` route | Must contain at least one route and is rendered into `routes`. The default route uses workspace `investigations`, cwd `{{ lookup('env', 'HOME') }}/investigations`, agent kind `pi`, and prompt file `investigate-generic.md`. |
| `herdr_bin` | Playbook var | Default `herdr` | Invoked as `{{ herdr_bin }} plugin config-dir my-herdr-plugins.trigger-action` to locate the config directory. |
| `trigger_action_plugin_id` | Playbook var | `my-herdr-plugins.trigger-action` | Plugin id used in config-dir lookup and state path. |
| `trigger_action_systemctl_bin` | Playbook var | Default `systemctl` | Command used for `--user daemon-reload` when the unit changed. |
| `trigger_action_systemd_user_dir` | Playbook var | `{{ (lookup('env', 'XDG_CONFIG_HOME') or (lookup('env', 'HOME') ~ '/.config')) }}/systemd/user` | Destination directory for the unit file; created with mode `0700`. |
| `trigger_action_state_root` | Playbook var | `{{ lookup('env', 'XDG_STATE_HOME') or (lookup('env', 'HOME') ~ '/.local/state') }}` | Root for computing the launcher path. |
| `trigger_action_state_dir` | Playbook var | `{{ trigger_action_state_root }}/herdr/plugins/{{ trigger_action_plugin_id }}` | Herdr plugin state directory. |
| `trigger_action_launcher_path` | Playbook var | `{{ trigger_action_state_dir }}/run-service.sh` | Rendered into the unit's `ExecStart`. |

Ansible files:

| Path | Purpose |
|------|---------|
| `ansible/group_vars/all/config.yml` | Non-secret trigger-action settings and default route. |
| `ansible/group_vars/all/vault.yml` | Vault-encrypted `vault_grafana_webhook_hmac_secret`. |
| `ansible/templates/trigger-action-config.json.j2` | Renders `config.json` with the vault secret and non-secret settings. |
| `ansible/templates/herdr-trigger-action-plugin.service.j2` | Renders the systemd user unit. |
| `ansible/prompts/` | Gitignored operator prompt source files; copied to `$HERDR_PLUGIN_CONFIG_DIR/prompts/`. |
| `ansible/playbook.yml` | Tagged `trigger-action` tasks for assertions, config directory discovery, config and unit rendering, prompt copying, and conditional daemon reload. |

Playbook tasks tagged `trigger-action` perform these actions in order: assert the vault secret and routes are present; locate the config directory with `{{ herdr_bin }} plugin config-dir {{ trigger_action_plugin_id }}`; ensure the config directory mode `0700`; render `config.json` mode `0600`; ensure `$HERDR_PLUGIN_CONFIG_DIR/prompts` mode `0700`; stat `{{ playbook_dir }}/prompts`; find files there when present; copy each basename into the runtime prompts directory mode `0600`; ensure the systemd user directory mode `0700`; render the unit mode `0644`; and run `{{ trigger_action_systemctl_bin }} --user daemon-reload` when the unit changed. No task enables, starts, or restarts the service.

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
