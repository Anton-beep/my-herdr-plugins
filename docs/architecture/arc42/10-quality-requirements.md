# 10 Quality Requirements

## Quality tree

| Quality attribute | Concern | Verification approach |
|-------------------|---------|-----------------------|
| Security | Telegram credentials and the Grafana webhook HMAC secret stay encrypted at rest and absent from version control, logs, and error output; `trigger-action` authenticates webhook requests before parsing them. | Manual secret scan (`git grep`/`git status`), code review, and unit tests asserting token redaction, config errors omit secret values, HMAC verification precedes payload parsing, and authentication-failure logs contain neither the secret nor the supplied signature. |
| Functional correctness | Telegram notifications fire only for `done` status with correct agent/location fallbacks; `trigger-action` verifies signed Grafana webhooks, ignores resolved alerts, applies first-match routes, prepares the whole batch before any side effect, deduplicates firing episodes, and executes `spawn_agent`. | Colocated tests in `shared/` and both plugins' `internal/...` and `cmd/...` packages. |
| Reliability | Invalid configuration or malformed payloads fail clearly before any network or Herdr side effect; non-`done` events exit cleanly; `trigger-action` maps `server_not_running` to `503` without recording dedupe, stops at the first execution failure, and exits `0` on Herdr disappearance or signals and `1` on startup, listen, or unexpected watchdog errors. | Entrypoint, config, trigger, engine, herdr, dedupe, service, and coordination tests, including fake Unix socket watchdogs and fake Herdr CLI scripts. |
| Operability | Errors are readable in Herdr's plugin command log or journald; Telegram credential rotation needs no restart; `trigger-action` config and prompt changes require a service restart. | Error message checks in tests; playbook temporary-directory render verification; documented rotation and configuration steps. |
| Maintainability | Both plugins are small, standard-library-only, and independently installable; shared helpers live once under `shared/` in the root module; docs and decisions stay current. | Root and plugin `go test ./...`, `go vet ./...`, `go build`, plugin isolation review, and Zensical strict build. |
| Portability | `telegram-notify` builds and runs on Linux and macOS as declared in its manifest; `trigger-action` targets Linux with systemd user services. | Go standard library only; manifest platform check; local build on the development platform (Linux/WSL2). |
| Independence | Plugins install and build from their own manifest directories inside the repository checkout; shared packages resolve through the repository-root Go module with no duplicated source. | Manifest build command uses relative paths inside plugin root; build check from `plugins/<name>/` in a full repository checkout matching Herdr's managed layout; review of new plugins. |

## Quality scenarios

| ID | Scenario | Expected outcome |
|----|----------|------------------|
| QS-1 | Agent reports `done` with full display name, workspace label, and tab label. | Telegram receives `✅ <display_agent> finished` on line 1 and `<workspace> · <tab>` on line 2. |
| QS-2 | Agent reports `idle`, `working`, `blocked`, or `unknown`, with malformed context JSON. | Hook exits `0`, makes no Telegram request, and does not parse context. |
| QS-3 | `config.json` is missing or a credential is empty. | Hook exits `1` with a stderr message naming the path or field, makes no network request, and never prints credential values. |
| QS-4 | Telegram returns a non-2xx response or cannot be reached. | Hook exits `1` with status/response detail or underlying transport error; the token-bearing URL is absent from output. |
| QS-5 | Vault credentials are empty when running the playbook. | Playbook fails at the assertion before invoking `herdr plugin config-dir`. |
| QS-6 | Vault credentials are valid and `herdr_bin` points at a temporary fake in a render test. | Temporary directory is created with mode `0700`; `config.json` is written with mode `0600` and the two expected string keys. |
| QS-7 | Credentials change in the vault while Herdr is running. | Re-running the playbook updates `config.json`; the next event uses the new values without restarting Herdr. |
| QS-8 | A plugin is installed from its GitHub subdirectory. | Herdr clones the full repository checkout and runs the manifest build command from the plugin root; Go resolves the root `go.mod` and `shared/` packages, and the build succeeds without duplicated source. |
| QS-9 | Grafana sends a signed firing webhook with a valid signature, matching route, valid params, and prompt file. | HTTP `200` after `spawn_agent` prepares without Herdr calls, then calls `agent list`/workspace/tab/agent CLI steps and passes the prompt as one argv value; the dedupe key is recorded only after success; logs omit the secret, signature, and rendered prompt. |
| QS-10 | A Grafana webhook has a missing, malformed, stale, or mismatched signature. | HTTP `401` before JSON parsing or routing, no Herdr calls, and the authentication-failure log contains neither the configured secret nor the supplied signature. |
| QS-11 | A firing batch contains an invalid alert, or a later alert fails preparation. | Invalid payload returns HTTP `400`; preparation failure returns HTTP `500`; no action in the batch executes and no dedupe entries are recorded; earlier successful batches remain recorded. |
| QS-12 | The same `fingerprint` and `startsAt` arrives in a retry, repeats in one webhook, or was last seen more than 7 days ago. | Duplicate accepted with HTTP `200` and no second agent spawn; unexpired entry timestamp refreshes; in-batch duplicates execute at most once; expired entries are treated as absent and pruned on load and save. |
| QS-13 | Herdr returns `server_not_running` or a `spawn_agent` step fails after partial Herdr calls. | HTTP `503` for `server_not_running`, otherwise `500`; the failed alert records no dedupe key so Grafana retry can run; retry after partial failure may leave an existing workspace, tab, or agent because there is no rollback or durable replay queue. |
| QS-14 | Herdr stops answering socket pings for about 20 seconds, or the service receives `SIGTERM`/`SIGINT`. | HTTP server drains in-flight handlers up to 15 seconds, remaining action contexts are canceled, and `serve` exits `0`; a trigger listen error or unexpected watchdog error exits `1`. |
| QS-15 | The playbook runs trigger-action tasks with temporary directories and fake `herdr`/`systemctl` commands. | `config.json` renders with mode `0600` in a `0700` directory without printing the secret (`no_log`); prompt files are copied with mode `0600`; the unit renders with mode `0644`; daemon reload runs only when the unit changed; no task enables, starts, or restarts the service. |
| QS-16 | Shared helper code under `shared/` changes. | There is only one shared copy; `go test ./...`, `go vet ./...`, and both plugin builds pass from a full repository checkout with no vendor refresh or duplicated files. |

## Quantitative quality targets

No latency, uptime, or delivery SLOs are formally defined for these personal, best-effort plugins. `telegram-notify` has a hard 10-second HTTP timeout and caps error response body reads at 4096 bytes. `trigger-action` caps webhook bodies at 1 MiB, uses 5-second header-read and 2-minute write timeouts, bounds action execution at 90 seconds with a 15-second graceful shutdown, prunes dedupe entries older than 7 days on load and save, and has no durable replay queue for missed or failed alerts.

!!! warning "TODO"
    Define quantitative availability and latency targets if the plugins move beyond personal use, or if retries/queues are introduced.
