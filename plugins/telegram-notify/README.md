# Telegram Notify

Herdr plugin (`my-herdr-plugins.telegram-notify`) that sends a Telegram message when a coding agent finishes unseen work and remains in the `done` state for 5 minutes.

## When it notifies

The plugin manifest hooks `pane.agent_status_changed` and runs `./bin/telegram-notify`. A notification is considered only when `data.agent_status` is `done`, compared case-insensitively after trimming whitespace. All other statuses exit successfully without reading context, querying Herdr, waiting, or making a network request.

For a `done` event, the plugin requires `data.pane_id`, reads the agent's live state with `herdr agent get <pane_id>` through `HERDR_BIN_PATH` (falling back to `herdr` on `PATH`), and records `state_change_seq`. It waits 5 minutes, then reads the agent state again. A Telegram message is sent only when the agent is still `done` with the same `state_change_seq`. If the agent was already seen (`idle`), changed state or completed again during the wait, or no longer exists, the plugin exits successfully without sending.

Messages look like this:

```text
✅ <agent> finished
<workspace> · <tab>
```

The second line is omitted when both workspace and tab details are unavailable. The agent name falls back through `display_agent`, `agent`, `context.focused_pane_agent`, and finally `Agent`.

Missing or malformed config, malformed event JSON or context JSON on a `done` event, a missing `pane_id`, a failed Herdr agent state query, and Telegram API failures are written to stderr as `telegram-notify: <error>` and exit with status 1. The bot token is never included in error output.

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

A manual smoke check for a non-`done` event exits 0 without Herdr lookup or network access:

```bash
tmp="$(mktemp -d)"
printf '{"telegram_bot_token":"x","telegram_chat_id":"y"}' > "$tmp/config.json"
HERDR_PLUGIN_CONFIG_DIR="$tmp" \
HERDR_PLUGIN_EVENT_JSON='{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"idle"}}' \
HERDR_PLUGIN_CONTEXT_JSON='not json' \
./bin/telegram-notify
rm -rf "$tmp" bin/telegram-notify
```

A successful `done` event keeps the hook process running for 5 minutes before the final state check and Telegram request. The built `bin/telegram-notify` binary is gitignored and is not committed.
