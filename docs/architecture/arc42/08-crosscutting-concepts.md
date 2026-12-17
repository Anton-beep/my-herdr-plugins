# 08 Cross-Cutting Concepts

## Security

- Telegram credentials and the Grafana webhook HMAC secret are stored encrypted with Ansible Vault in `ansible/group_vars/all/vault.yml`. The vault password lives only in gitignored `ansible/.vault_pass`; plaintext tokens, secret values, decrypted vault content, and rendered `config.json` files are never committed.
- The playbook fails before invoking Herdr if Telegram credentials or `vault_grafana_webhook_hmac_secret` are empty after trimming, or if the trigger-action route list is empty.
- Rendered config directories, the runtime prompts directory, and the systemd user directory have mode `0700`; Telegram and trigger-action `config.json` files, copied prompt files, and the dedupe state file have mode `0600`; the launcher has mode `0700`; the systemd user unit has mode `0644`.
- Config loading errors name the path and missing field but never echo credential or HMAC secret values.
- The Telegram client unwraps `*url.Error` on transport failures so the token-bearing request URL never appears in error output. Non-2xx response bodies are capped at 4096 bytes.
- The Telegram plugin sends only an agent label and workspace/tab labels; source code and prompts are not included in notifications.
- Grafana webhook authentication uses hex HMAC-SHA256 over the raw request body, compared in constant time, before JSON parsing. With `grafana.timestamp_header` configured, the signature covers `timestamp + ":" + body` and timestamps outside `timestamp_max_skew_seconds` are rejected, limiting replay windows.
- The Grafana trigger serves only the configured `webhook_path`, accepts only `POST`, caps request bodies at 1 MiB, and returns generic response bodies (`unauthorized`, `bad request`, and so on) while logging the verification or parsing error without secrets or signatures.
- Prompt file names are resolved relative to `$HERDR_PLUGIN_CONFIG_DIR/prompts/`; empty names, absolute paths, `..` traversal, and non-regular files are rejected. Rendered prompts are passed to `herdr agent prompt` as a single argv value without a shell or `--wait`.
- Trigger-action starts and targets only the default Herdr session. The launcher captures `HERDR_SOCKET_PATH` and `HERDR_BIN_PATH`, deliberately does not export `HERDR_ENV`, and the watchdog pings the same socket the Herdr CLI uses.
- The service runs as the same OS user as Herdr under `systemd --user`; the Herdr socket is owner-only and no network listener is opened beyond the configured `listen_addr`.
- Application logging never includes secrets, HMAC signatures, or full rendered prompts. Errors wrap their cause with `%w` and identify the operation, path, or field without echoing credential values.

## Error handling and logging

- `cmd/telegram-notify/main.go` sets the log prefix to `telegram-notify: ` and exits `1` on any error returned by `run()`.
- `cmd/trigger-action/main.go` sets `log.SetFlags(0)` and the prefix `trigger-action: `, logs `serve` and `ensure-service` errors to stderr, and exits `1` when `run()` returns an error. Under systemd, stderr goes to journald.
- Errors are written once to stderr; there is no structured logging, metrics, or successful-run output. Herdr captures hook stderr and exit status in its plugin command log, while systemd captures trigger-action service logs in journald.
- Non-`done` Telegram events are a normal successful outcome: exit `0` with no output and no network request. Context JSON is parsed lazily only for `done` events, so irrelevant events tolerate missing or malformed context.
- Errors wrap their cause and identify the operation (config load, event parse, context parse, or Telegram send) without leaking secrets.
- Trigger-action startup errors are fatal before the HTTP server starts: missing environment variables, invalid config, unknown actions, invalid route params, missing or malformed prompt files, listen failures, and corrupt dedupe state all return an error and exit `1`.
- `ensure-service` validates all five required hook environment variables before writing the launcher, atomically replaces the launcher, and returns an error naming the launcher path or unit if writing or `systemctl --user restart` fails. `systemctl` failure output is capped at 4096 bytes.
- Trigger-action HTTP errors map to explicit statuses: `404` wrong path, `405` wrong method with `Allow: POST`, `413` body over 1 MiB, `401` authentication failure, `400` malformed JSON or invalid firing alert, `503` when a Herdr call wraps `ErrServerNotRunning`, and `500` for other action, engine, or dedupe persistence failures.
- Watchdog ping failures increment a consecutive counter; a `pong` resets it. After 4 consecutive failures (about 20 seconds), `ErrHerdrGone` shuts the service down cleanly with exit `0`, so `Restart=on-failure` does not restart it without Herdr. `SIGTERM` and `SIGINT` also exit `0` after graceful shutdown; unexpected trigger or watchdog errors exit `1`.
- Herdr CLI failures are decoded from stderr JSON error envelopes when available; `server_not_running` maps to `ErrServerNotRunning` so triggers can return `503`, and raw stderr is capped at 4096 bytes.

## Configuration

- `telegram-notify` receives runtime input exclusively through environment variables injected by Herdr: `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_EVENT_JSON`, and `HERDR_PLUGIN_CONTEXT_JSON`. It supports no command-line flags and rereads `config.json` on every event so changes take effect without restarting Herdr.
- Telegram credential strings are trimmed and required to be non-empty. `telegram_chat_id` remains a string so negative group IDs work.
- Both config loaders use `shared/configfile`: `telegram-notify` decodes with `Decode`, while `trigger-action` uses `DecodeStrict` to reject unknown fields and trailing JSON; errors name the config path and never echo credential or HMAC secret values.
- `trigger-action ensure-service` reads `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_PLUGIN_ROOT`, `HERDR_BIN_PATH`, and `HERDR_SOCKET_PATH` from the Herdr startup hook, creates `HERDR_PLUGIN_STATE_DIR` with mode `0700` when missing, and writes the captured variables into the launcher, except `HERDR_PLUGIN_ROOT`, which only locates the binary to exec.
- `trigger-action serve` reads `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_SOCKET_PATH`, and optional `HERDR_BIN_PATH` (fallback `herdr`) from the launcher environment.
- Trigger-action `config.json` is loaded once at startup with unknown fields and trailing JSON rejected. Defaults are `webhook_path=/webhooks/grafana`, `signature_header=X-Grafana-Alerting-Signature`, `timestamp_header=""`, and `timestamp_max_skew_seconds=300` (negative values are rejected); `listen_addr`, non-empty `grafana.hmac_secret`, and at least one route are required.
- Routes are ordered and first-match-wins; `match` is a map of dotted event field paths to exact string values, and an omitted or empty `match` is a catch-all. Each route's action must be registered, and the action validates its raw params at startup.
- Prompt templates are loaded and compiled by the prompt store at startup and cached per process; route config and prompt edits therefore require a service restart (a Herdr restart or manual `systemctl --user restart`).
- Dedupe state is stored at `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json` with keys `<source>:<event id>`, a 7-day TTL since last occurrence, pruning on load and save with expired entries treated as absent during duplicate checks, and atomic `0600` writes. A missing file starts empty; a corrupt or unreadable file is fatal at startup.
- The Ansible playbook discovers both plugin config directories through the Herdr CLI instead of hard-coding paths, keeps non-secret trigger-action settings in `ansible/group_vars/all/config.yml`, and calculates the systemd unit's launcher path from `$XDG_STATE_HOME` or `$HOME/.local/state`.

## Network behavior and reliability

- Telegram requests use `POST <base>/bot<token>/sendMessage` with a 10-second HTTP timeout. Request bodies set `disable_web_page_preview: true`. Delivery is best-effort: there are no retries, queues, or durable state, so a failed request is reported to Herdr's plugin log and not replayed.
- Both HTTP clients and servers close response bodies; Telegram non-2xx bodies are read through a 4096-byte limit. The trigger-action HTTP server sets a 5-second read-header timeout, a 2-minute write timeout, and drains in-flight handlers for up to 15 seconds during shutdown.
- The engine serializes event handling under one mutex. For each webhook batch it parses all firing alerts first, then prepares every dedupe-checked and routed alert before executing any action, then executes sequentially in alert order and stops at the first failure. Earlier successful alerts remain recorded in dedupe; failed and later alerts are not.
- Each action is bounded to 90 seconds on a context derived from the service's detached action base context rather than the HTTP request context, so a client disconnect does not abort an in-flight Herdr mutation. Shutdown cancels remaining action contexts after the HTTP drain window.
- Dedupe suppresses repeated firing episodes while still allowing retries after failure: duplicates return `200` and refresh their timestamp; failed, unmatched, and resolved alerts record nothing; `server_not_running` returns `503` specifically so Grafana can retry. There is no durable replay queue, so missed webhooks while the service is down depend on Grafana retries.
- A retry after a partial Herdr failure can leave a partially created workspace, tab, or agent because the action is not transactional. Live-agent name collision suffixes keep retries from prompting an unrelated agent.
- The service is tied to the default Herdr session by a Unix-socket watchdog: ping immediately and every 5 seconds with a 2-second timeout; 4 consecutive failures trigger clean exit `0`. Systemd uses `Restart=on-failure` and `RestartSec=2`, so startup failures retry while a clean Herdr-gone exit stays down until the next Herdr startup hook.

## Portability

- The `telegram-notify` manifest declares `linux` and `macos`; Windows is not supported in the first manifest. Its own code and `shared/configfile` use standard library packages only (`encoding/json`, `net/http`, `os`, `path/filepath`, `strings`, `time`) with no shell or platform-specific calls.
- The `trigger-action` manifest declares `linux` only. It depends on `systemd --user`, Unix sockets, and Linux-style desktop session paths, and targets only the default Herdr session; macOS/launchd and Windows are out of scope.
- Both plugins and the shared packages use only the Go standard library inside the single repository-root module; plugins import shared packages directly. Trigger-action also uses `os/exec` to invoke the Herdr CLI and `systemctl`, `net` Unix sockets for the watchdog, and filesystem permissions (`0700`/`0600`) for config, prompts, launcher, and state.

## Documentation and maintainability

- Documentation is docs-as-code, versioned with the code and reviewed with it.
- Pages follow Diátaxis categories; architecture follows arc42; decisions follow MADR ADRs; diagrams are Mermaid code blocks; navigation comes from `docs/.nav.yml` and `mkdocs.yml` is read by Zensical.
- Domain terms are defined in [Glossary](../../glossary.md), including trigger, action, route, dedupe, trigger-action engine, and prompt file.
- Verification relies on colocated Go tests for `shared/` and both plugins, `go vet`, builds from each plugin directory inside a full repository checkout matching Herdr's managed checkout layout, Ansible syntax/render checks against temporary directories with fake `herdr` and `systemctl` commands, and a Zensical strict build.
