# Telegram Notify

Herdr plugin (`my-herdr-plugins.telegram-notify`, version `0.4.0`) that sends a Telegram message when a coding agent finishes unseen work (`done`) or is blocked waiting for input (`blocked`) and remains in that status for 5 minutes. The message includes available task details: project directory, agent name, latest user prompt, latest assistant message, and for blocked agents a cleaned terminal excerpt of the approval or question UI.

## When it notifies

The plugin manifest hooks `pane.agent_status_changed` and runs `./bin/telegram-notify`. A notification is considered only when `data.agent_status` is `done` or `blocked`, compared case-insensitively after trimming whitespace. Herdr reports `done` for finished work the user has not seen and `blocked` when the agent is waiting at a recognized approval or question UI that needs input. All other statuses exit successfully without reading context, querying Herdr, waiting, or making a network request.

For a `done` or `blocked` event, the plugin requires `data.pane_id`, reads the agent's live state with `herdr agent get <pane_id>` through `HERDR_BIN_PATH` (falling back to `herdr` on `PATH`), and records `agent_status` and `state_change_seq`. It waits 5 minutes, then reads the agent state again. A Telegram message is sent only when the live status still matches the event status and the `state_change_seq` is unchanged. If the live status differs (for example a `blocked` agent is no longer blocked, or a `done` completion was already seen), the agent changed state or repeated the status during the wait, or the agent no longer exists, the plugin exits successfully without sending.

## Message content

The first line is `✅ <agent> finished` for `done` or `⚠️ <agent> blocked` for `blocked`. The optional second line is `<workspace> · <tab>` (omitted when both are unavailable). The agent label falls back through `display_agent`, `agent`, `context.focused_pane_agent`, and finally `Agent`.

After the final state check passes, the plugin gathers optional detail lines:

- `Project: <cwd>` from `herdr agent get` (tail-truncated to 200 UTF-16 units with a leading `…`).
- `Name: <agent name>` when `name` is non-empty and differs from the displayed agent label.
- `Task: <latest user prompt>` and `Reply: <latest assistant text>` for `done`, or `Last message: <latest assistant text>` for `blocked`, from the pi session transcript when `agent_session.kind` is `path`. The reader scans at most the last 1 MiB of the JSONL file from the end, ignores `thinking`/`toolCall`/`toolResult` content, joins text blocks with blank lines, and stops at the latest user message so an older turn's assistant text is never used. `Task` collapses whitespace to one line and is truncated to 300 UTF-16 units with a trailing `…`; the assistant text keeps line breaks and is truncated to 1200 UTF-16 units with a trailing `…`.
- `Screen: <cleaned terminal excerpt>` from `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text` when the status is `blocked` or when no transcript assistant text is available. The excerpt has border-only TUI lines dropped, border characters trimmed from line edges, blank lines removed, the last 12 non-empty lines kept, and the last 600 UTF-16 units kept with a leading `…` if shortened.

The whole message is capped at 4000 UTF-16 units with a trailing `…`. Transcript and screen reads are fail-soft: a missing session path, unreadable or malformed transcript, unsupported session kind, or failed `herdr agent read` simply omits those lines; only config, event/context parse, `herdr agent get`, and Telegram failures are fatal.

Example for a finished agent:

```text
✅ pi finished
project · agent
Project: /home/usr/projects/app
Task: fix the failing login test
Reply: Fixed the session expiry check and all tests pass.
```

Example for a blocked agent:

```text
⚠️ pi blocked
project · agent
Task: update the deployment manifest
Last message: I will change resources.limits.cpu; approve the edit?
Screen: Approve edit to deploy.yaml?
[y] yes [n] no
```

Missing or malformed config, malformed event JSON, malformed context JSON on a `done` or `blocked` event, a missing `pane_id` on an accepted event, a failed `herdr agent get` state query, and Telegram API failures are written to stderr as `telegram-notify: <error>` and exit with status 1. The bot token is never included in error output.

## Configuration

The plugin reads `$HERDR_PLUGIN_CONFIG_DIR/config.json` on every invocation, so no restart is needed after it changes. The file must contain non-empty credentials:

```json
{
  "telegram_bot_token": "...",
  "telegram_chat_id": "..."
}
```

The config is rendered by the repository's Ansible playbook (`ansible/playbook.yml`) from Ansible Vault-encrypted credentials. Fill the vault values first, then from the repository's `ansible/` directory run:

```bash
ansible-playbook playbook.yml
```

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
