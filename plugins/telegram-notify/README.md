# Telegram Notify

Herdr plugin (`my-herdr-plugins.telegram-notify`, version `0.5.0`) that sends a Telegram message when a coding agent finishes unseen work (`done`) or is blocked waiting for input (`blocked`) and remains in that status for 5 minutes. For agents spawned by `trigger-action`, the message also shows the triggering alert and, on `done`, the agent's recent terminal output. It also adds available task details: project directory, optional agent name, latest user prompt, latest assistant message, and for blocked agents a cleaned terminal excerpt of the approval or question UI.

## When it notifies

The plugin manifest hooks `pane.agent_status_changed` and runs `./bin/telegram-notify`. A notification is considered only when `data.agent_status` is `done` or `blocked`, compared case-insensitively after trimming whitespace. Herdr reports `done` for finished work the user has not seen and `blocked` when the agent is waiting at a recognized approval or question UI that needs input. All other statuses exit successfully without reading context, querying Herdr, waiting, or making a network request.

For a `done` or `blocked` event, the plugin requires `data.pane_id`, reads the agent's live state with `herdr agent get <pane_id>` through `HERDR_BIN_PATH` (falling back to `herdr` on `PATH`), and records `agent_status` and `state_change_seq`. It waits 5 minutes, then reads the agent state again. A Telegram message is sent only when the live status still matches the event status and the `state_change_seq` is unchanged. If the live status differs (for example a `blocked` agent is no longer blocked, or a `done` completion was already seen), the agent changed state or repeated the status during the wait, or the agent no longer exists, the plugin exits successfully without sending.

Messages look like this:

```text
✅ <agent> finished
<workspace> · <tab>
```

or, for a blocked agent:

```text
⚠️ <agent> blocked
<workspace> · <tab>
```

The second line is omitted when both workspace and tab details are unavailable. The agent name falls back through `display_agent`, `agent`, `context.focused_pane_agent`, and finally `Agent`.

## Message content

After the final state check passes, the plugin gathers optional detail lines:

- `Project: <cwd>` from `herdr agent get` (tail-truncated to 200 UTF-16 units with a leading `…`).
- `Name: <agent name>` when `name` is non-empty and differs from the displayed agent label.
- `Task: <latest user prompt>` and `Reply: <latest assistant text>` for `done`, or `Last message: <latest assistant text>` for `blocked`, from the pi session transcript when `agent_session.kind` is `path`. The reader scans at most the last 1 MiB of the JSONL file from the end, ignores `thinking`/`toolCall`/`toolResult` content, joins text blocks with blank lines, and stops at the latest user message so an older turn's assistant text is never used. `Task` collapses whitespace to one line and is truncated to 300 UTF-16 units with a trailing `…`; the assistant text keeps line breaks and is truncated to 1200 UTF-16 units with a trailing `…`.
- `Screen: <cleaned terminal excerpt>` from `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text` when the status is `blocked` or when no transcript assistant text is available. The excerpt has border-only TUI lines dropped, border characters trimmed from line edges, blank lines removed, the last 12 non-empty lines kept, and the last 600 UTF-16 units kept with a leading `…` if shortened.

The base message is capped at 4000 UTF-16 units with a trailing `…` before any origin/output block is appended. Transcript and screen reads are fail-soft: a missing session path, unreadable or malformed transcript, unsupported session kind, or failed `herdr agent read` simply omits those lines; only config, event/context parse, `herdr agent get`, and Telegram failures are fatal.

## Trigger origin and output

When `trigger-action` spawns an agent, it writes a shared per-pane origin record containing the alert name, severity, summary, fingerprint, start time, and event identity. After the 5-minute recheck, `telegram-notify` looks up that record for the pane and appends a `Trigger:` block after the base/detail lines. For `done` it also reads the last 200 terminal lines through `herdr agent read <pane_id> --source recent-unwrapped --lines 200 --format text` and appends an `Agent output:` block. For example:

```text
✅ alert-c6eadffa-f5edb4 finished
opal-vpn · alert

Trigger: Grafana alert "High CPU"
severity: critical · summary: CPU usage is above 95%
fingerprint: c6eadffa33fcdf37 · startsAt: 2026-01-02T03:04:05Z

Agent output:
<last lines of the agent terminal>
```

Blocked messages include the trigger block but not agent output, and keep the origin record for a later `done`. The origin record is deleted only after a `done` message is sent successfully. If the origin is missing or unreadable, if `herdr agent read` fails, or if deleting the record fails, the plugin logs a warning and still sends the base or trigger-only message. Long messages are split into chunks at Telegram's 4096 UTF-16 code-unit limit by `shared/telegram.SplitMessage`. Origin lookup and output enrichment are disabled when `agent_origin_dir` is empty or absent.

Missing or malformed config, malformed event JSON, malformed context JSON on a `done` or `blocked` event, a missing `pane_id` on an accepted event, a failed Herdr agent state query, and Telegram API failures are written to stderr as `telegram-notify: <error>` and exit with status 1. Origin lookup, output read, and origin delete failures are logged as warnings and do not suppress the notification or change its successful exit status; transcript and screen detail failures are also fail-soft and simply omit their lines. The bot token is never included in error output.

## Configuration

The plugin reads `$HERDR_PLUGIN_CONFIG_DIR/config.json` on every invocation, so no restart is needed after it changes. The file must contain non-empty credentials; `agent_origin_dir` is optional and must be an absolute path when set:

```json
{
  "telegram_bot_token": "...",
  "telegram_chat_id": "...",
  "agent_origin_dir": "/home/user/.local/state/my-herdr-plugins/agent-origins"
}
```

The config is rendered by the repository's Ansible playbook (`ansible/playbook.yml`) from Ansible Vault-encrypted credentials, with `agent_origin_dir` rendered from the shared `herdr_agent_origin_dir` variable. Fill the vault values first, then from the repository's `ansible/` directory run:

```bash
ansible-playbook playbook.yml
```

The playbook also creates the shared origin directory with mode `0700`.

## Development

Run these commands from `plugins/telegram-notify`:

```bash
go test ./...
go vet ./...
go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify
```

A manual smoke check for a non-accepted event (`idle`, `working`, or `unknown`) exits 0 without Herdr lookup or network access; accepted statuses are `done` and `blocked`:

```bash
tmp="$(mktemp -d)"
printf '{"telegram_bot_token":"x","telegram_chat_id":"y"}' > "$tmp/config.json"
HERDR_PLUGIN_CONFIG_DIR="$tmp" \
HERDR_PLUGIN_EVENT_JSON='{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"idle"}}' \
HERDR_PLUGIN_CONTEXT_JSON='not json' \
./bin/telegram-notify
rm -rf "$tmp" bin/telegram-notify
```

A successful `done` or `blocked` event keeps the hook process running for 5 minutes before the final state check and Telegram request. The built `bin/telegram-notify` binary is gitignored and is not committed.
