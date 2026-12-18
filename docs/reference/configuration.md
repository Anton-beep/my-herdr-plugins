# Configuration

This reference lists the environment variables, config file keys, manifest fields, and Ansible variables used by the repository and its `telegram-notify` plugin. For the `trigger-action` plugin, see [Trigger Action Reference](trigger-action.md).

## Plugin runtime environment

Herdr injects these environment variables into the plugin event-hook command. The plugin reads no command-line flags.

| Variable | Type | Required | Default | Behavior |
|----------|------|----------|---------|----------|
| `HERDR_PLUGIN_CONFIG_DIR` | String (filesystem path) | Yes | None | Directory containing `config.json`. An unset or empty value fails before reading any other input. |
| `HERDR_PLUGIN_EVENT_JSON` | String (JSON object) | Yes | None | Herdr event payload. Missing, empty, or malformed JSON fails with exit status `1`. |
| `HERDR_PLUGIN_CONTEXT_JSON` | String (JSON object) | Only for `done` or `blocked` events | None | Herdr UI context snapshot. Parsed only after the event status matches `done` or `blocked`; otherwise ignored, including malformed values. Missing or malformed JSON on an accepted event fails with exit status `1`. |
| `HERDR_BIN_PATH` | String (filesystem path) | No | `herdr` | Herdr executable used on `done` or `blocked` events to run `herdr agent get <pane_id>` and, for blocked or transcript-unavailable detail gathering, `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text`. Herdr injects it into runtime commands; the plugin falls back to `herdr` on `PATH` when unset or empty. |

The config file path is `<HERDR_PLUGIN_CONFIG_DIR>/config.json`.

## Config file

The config file is rendered JSON with two string keys. Unknown keys are ignored during decoding.

| Key | Type | Required | Default | Rules |
|-----|------|----------|---------|-------|
| `telegram_bot_token` | String | Yes | None | Leading and trailing whitespace is trimmed; the remaining value must be non-empty. Errors never include the value. |
| `telegram_chat_id` | String | Yes | None | Leading and trailing whitespace is trimmed; the remaining value must be non-empty. Kept as a string so negative group IDs and numeric IDs both work. |

Example shape:

```json
{
  "telegram_bot_token": "...",
  "telegram_chat_id": "..."
}
```

The plugin loads this file on every invocation, so changes take effect without restarting Herdr. The file is rendered with mode `0600` inside a directory with mode `0700`.

## Herdr event payload

`HERDR_PLUGIN_EVENT_JSON` decodes into the following fields. Unknown fields are ignored.

| Field | JSON type | Use |
|-------|-----------|-----|
| `event` | String | Parsed; not evaluated for notification gating. |
| `data.type` | String | Parsed; not evaluated for notification gating. |
| `data.pane_id` | String | Required for `done` or `blocked` events; passed to `herdr agent get <pane_id>` for the initial and delayed state checks. Not used in the message. |
| `data.workspace_id` | String | Parsed; not used in the message. |
| `data.agent_status` | String | Compared case-insensitively after trimming whitespace against `done` and `blocked`. Only `done` and `blocked` trigger a notification. |
| `data.agent` | String | Second fallback for the agent label in the message. |
| `data.display_agent` | String | First fallback for the agent label in the message. |
| `data.title` | String | Parsed; not used in the message. |

## Herdr context payload

`HERDR_PLUGIN_CONTEXT_JSON` decodes into the following fields. Unknown fields are ignored.

| Field | JSON type | Use |
|-------|-----------|-----|
| `workspace_label` | String | First fallback for the workspace part of the message location line. |
| `workspace_id` | String | Fallback when `workspace_label` is empty. |
| `tab_label` | String | First fallback for the tab part of the message location line. |
| `tab_id` | String | Fallback when `tab_label` is empty. |
| `focused_pane_agent` | String | Third fallback for the agent label in the message. |
| `focused_pane_id` | String | Parsed; not used in the message. |
| `focused_pane_status` | String | Parsed; not used in the message. |

## Message format

- Agent label: first non-empty trimmed value among `data.display_agent`, `data.agent`, `focused_pane_agent`, otherwise `Agent`.
- Location parts: workspace is the first non-empty trimmed value among `workspace_label` and `workspace_id`; tab is the first non-empty trimmed value among `tab_label` and `tab_id`.
- Non-empty location parts are joined with ` · `.
- First line: `✅ <agent> finished` for `done`; `⚠️ <agent> blocked` for `blocked`.
- Second line: the location, omitted entirely when both workspace and tab are absent.
- Optional detail lines follow in this order, each omitted when its value is empty:
  - `Project: <cwd>` from `herdr agent get`; tail-truncated to 200 UTF-16 units with a leading `…`.
  - `Name: <name>` from `herdr agent get` when `name` differs from the displayed agent label.
  - `Task: <latest user prompt>` condensed to one line and head-truncated to 300 UTF-16 units with a trailing `…`.
  - `Reply: <latest assistant text>` for `done`, or `Last message: <latest assistant text>` for `blocked`, preserving line breaks and head-truncated to 1200 UTF-16 units with a trailing `…`.
  - `Screen: <cleaned terminal excerpt>` when present; the last 12 non-empty lines are kept, border-only TUI lines are dropped, border characters are trimmed from line edges, blank lines are removed, and the result is tail-truncated to 600 UTF-16 units with a leading `…`.
- The whole message is head-truncated to 4000 UTF-16 units with a trailing `…`.

## Agent detail sources

After the final `herdr agent get` succeeds and a Telegram sender is configured, the handler gathers optional details. Both sources are fail-soft: any missing path, unsupported session kind, read error, or malformed content simply omits the affected lines.

| Source | When read | Fields and rules |
|--------|-----------|------------------|
| `herdr agent get <pane_id>` | Initial and final state checks; fields from the final response feed the message | `agent`, `name`, `cwd`, and `agent_session` (`agent`, `kind`, `value`) are trimmed and retained with `agent_status` and `state_change_seq`. |
| Pi session transcript (`agent_session.kind` is `path`) | After the final state check when `agent_session.value` is non-empty | Read at most the last 1 MiB of the JSONL file from the end. The newest user message text sets `Task` and stops the scan; the newest assistant text block found after that user message sets the assistant text. Content may be a JSON string or an array of `{type,text}` blocks; `thinking`, `toolCall`, and `toolResult` content is ignored; malformed lines are skipped. |
| Terminal snapshot (`herdr agent read`) | After the final state check when the status is `blocked` or no transcript assistant text was found | Runs `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text`; output is cleaned as described in [Message format](#message-format). |

## Notification timing

| Property | Value |
|----------|-------|
| Trigger | `data.agent_status` is `done` or `blocked` (case-insensitive after trimming). |
| Initial state read | `herdr agent get <data.pane_id>` via `HERDR_BIN_PATH`, capturing `agent_status` and `state_change_seq`. If the live `agent_status` does not match the event status (`done` or `blocked`) or the agent is not found, the hook exits `0` without waiting or sending. |
| Delay | 5 minutes (`notify.DefaultDelay`). |
| Final state read | `herdr agent get <data.pane_id>`. The notification is sent only if `agent_status` still matches the event status and `state_change_seq` equals the initial value. |
| Detail gathering | After the final state read passes and a sender is configured, the handler reads the pi transcript tail when `agent_session.kind` is `path` and reads the terminal screen when blocked or when no transcript assistant text exists. Detail errors are ignored. |
| Skipped outcomes | If the live status differs from the event status before or after the delay (for example a `blocked` agent is no longer blocked, or a `done` completion was seen), the agent changes state or repeats (`state_change_seq` differs), or the agent is not found, the hook exits `0` without sending or gathering details. |
| Retries | None. |

## Telegram Bot API request

| Property | Value | Default |
|----------|-------|---------|
| Base URL | Public Bot API endpoint | `https://api.telegram.org` |
| Method and path | `POST /bot<token>/sendMessage` | None |
| Request content type | `application/json` | None |
| Request body fields | `chat_id` (string), `text` (string), `disable_web_page_preview` (`true`) | None |
| HTTP timeout | Bounded per request | 10 seconds |
| Retries | None | None |
| Error body cap | Non-2xx response bodies are read up to 4096 bytes | 4096 bytes |

The client treats non-2xx responses as errors containing the HTTP status and trimmed, capped response body. Transport errors unwrap `*url.Error` so the token-bearing request URL is never included in error output.

## Plugin manifest

Manifest path: `plugins/telegram-notify/herdr-plugin.toml`.

| Field | Value |
|-------|-------|
| `id` | `my-herdr-plugins.telegram-notify` |
| `name` | `Telegram Notify` |
| `version` | `0.4.0` |
| `min_herdr_version` | `0.9.5` |
| `description` | `Notify Telegram with agent task and message details when an agent finishes unseen work or is blocked.` |
| `platforms` | `["linux", "macos"]` |
| `[[build]].command` | `["go", "build", "-trimpath", "-o", "bin/telegram-notify", "./cmd/telegram-notify"]` |
| `[[events]].on` | `pane.agent_status_changed` |
| `[[events]].command` | `["./bin/telegram-notify"]` |

## Ansible variables and rendered output

The playbook runs from `ansible/` using `ansible/ansible.cfg`, which sets `inventory = inventory.yml` and `vault_password_file = .vault_pass`.

| Variable | Source | Type | Required | Default | Rules |
|----------|--------|------|----------|---------|-------|
| `vault_telegram_bot_token` | `ansible/group_vars/all/vault.yml` (encrypted) | String | Yes | None (vault placeholder is empty) | Must be non-empty after trimming before the playbook calls Herdr. |
| `vault_telegram_chat_id` | `ansible/group_vars/all/vault.yml` (encrypted) | String | Yes | None (vault placeholder is empty) | Must be non-empty after trimming before the playbook calls Herdr. |
| `herdr_bin` | `ansible/group_vars/all/vars.yml` (plaintext) | String (executable path or name) | No | `herdr` | Invoked as `{{ herdr_bin }} plugin config-dir my-herdr-plugins.telegram-notify` to locate the config directory. |

Playbook tasks are tagged `telegram-notify`. Rendered output properties:

| Path | Mode | Content |
|------|------|---------|
| Directory reported by `herdr plugin config-dir my-herdr-plugins.telegram-notify` | `0700` | Created if absent. |
| `<config dir>/config.json` | `0600` | JSON object with exactly the string keys `telegram_bot_token` and `telegram_chat_id`. |

## Exit status and errors

| Condition | Exit status | Output |
|-----------|-------------|--------|
| Agent status is neither `done` nor `blocked` (with valid config and event) | `0` | No output; no context parse, Herdr agent query, wait, or network request. |
| `done` or `blocked` event skipped (live status differs from event status before or after the delay, agent already seen, state or `state_change_seq` changed, or agent not found) | `0` | No output; no Telegram request. |
| Notification sent successfully | `0` | No output. |
| Transcript or terminal screen unavailable, unreadable, malformed, or failed | `0` (when Telegram send succeeds) | Affected detail lines are omitted; the base notification still sends. |
| Missing `HERDR_PLUGIN_CONFIG_DIR`, missing or malformed `config.json`, empty credential, malformed event JSON, missing `pane_id` on a `done` or `blocked` event, malformed context JSON on a `done` or `blocked` event, failed `herdr agent get` query, or Telegram send failure | `1` | Single error line on stderr prefixed `telegram-notify: `. Credential values and token-bearing URLs are excluded. |
