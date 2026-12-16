# 08 Cross-Cutting Concepts

## Security

- Telegram credentials are stored encrypted with Ansible Vault in `ansible/group_vars/all/vault.yml`. The vault password lives only in gitignored `ansible/.vault_pass`; plaintext tokens, decrypted vault content, and rendered `config.json` files are never committed.
- The playbook fails before invoking Herdr if either credential is empty after trimming.
- Rendered config directories have mode `0700` and `config.json` has mode `0600`.
- Config loading errors name the path and missing field but never echo credential values.
- The Telegram client unwraps `*url.Error` on transport failures so the token-bearing request URL never appears in error output. Non-2xx response bodies are capped at 4096 bytes.
- The plugin sends only an agent label and workspace/tab labels; source code and prompts are not included in notifications.

## Error handling and logging

- `cmd/telegram-notify/main.go` sets the log prefix to `telegram-notify: ` and exits `1` on any error returned by `run()`.
- Errors are written once to stderr; there is no structured logging, metrics, or successful-run output.
- Non-`done` events are a normal successful outcome: exit `0` with no output and no network request.
- `done` events that are already seen, change state or `state_change_seq`, or whose agent disappears before the final check also exit `0` silently without sending.
- Context JSON is parsed lazily only for `done` events, so irrelevant events tolerate missing or malformed context.
- Errors wrap their cause and identify the operation (config load, event/context parse, Herdr agent state read, or Telegram send) without leaking secrets.
- Herdr captures hook stderr and exit status in its plugin command log; a `done` hook's log entry appears after the 5-minute delay completes.

## Configuration

- Runtime input arrives exclusively through environment variables injected by Herdr: `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_EVENT_JSON`, `HERDR_PLUGIN_CONTEXT_JSON`, and `HERDR_BIN_PATH`. The plugin supports no command-line flags.
- `HERDR_BIN_PATH` selects the Herdr executable for `herdr agent get` state checks; it falls back to `herdr` on `PATH` when unset. The notification delay is a fixed 5-minute constant (`notify.DefaultDelay`).
- `config.json` is read on every invocation, so changes take effect without restarting Herdr.
- Credential strings are trimmed and required to be non-empty. `telegram_chat_id` remains a string so negative group IDs work.
- The Ansible playbook discovers the plugin config directory through the Herdr CLI instead of hard-coding paths.

## Network behavior and reliability

- Telegram requests use `POST <base>/bot<token>/sendMessage` with a 10-second HTTP timeout.
- Request bodies set `disable_web_page_preview: true`.
- On `done` events, the hook process sleeps 5 minutes, then issues a second `herdr agent get` query and sends only if `agent_status` is still `done` with the same `state_change_seq`. The wait is a single Herdr-managed plugin command process, not a detached daemon, queue, or durable timer; if Herdr stops during the wait, the pending notification is lost.
- Delivery is best-effort: there are no retries or durable queue, so a failed request is reported to Herdr's plugin log and not replayed.
- Responses are closed after reading; non-2xx bodies are read through a 4096-byte limit.

## Portability

- The plugin manifest declares `linux` and `macos`; Windows is not supported in the first manifest.
- Go implementation uses standard library packages only (`bytes`, `context`, `encoding/json`, `errors`, `fmt`, `io`, `net/http`, `net/url`, `os`, `os/exec`, `path/filepath`, `strings`, `time`).
- Runtime behavior depends on environment variables, the local config file, and the Herdr CLI (`HERDR_BIN_PATH` with fallback `herdr`) for `done` state checks. Commands are executed as argv directly without a shell, so behavior is consistent on Linux and macOS.

## Documentation and maintainability

- Documentation is docs-as-code, versioned with the code and reviewed with it.
- Pages follow Diátaxis categories; architecture follows arc42; decisions follow MADR ADRs; diagrams are Mermaid code blocks; navigation comes from `docs/.nav.yml` and `mkdocs.yml` is read by Zensical.
- Domain terms are defined in [Glossary](../../glossary.md).
- Verification relies on colocated Go tests, `go vet`, a build, Ansible syntax/render checks against temporary directories, and a Zensical strict build.
