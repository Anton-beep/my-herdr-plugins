# Request Lifecycle

This page explains how a Herdr agent status change becomes a Telegram message, and why the components are arranged in this order. For exact fields and error codes, see the [Configuration Reference](../reference/configuration.md).

## Overview

Herdr invokes the plugin binary once per matched event. Events whose status is neither `done` nor `blocked` are short-lived: the binary reads config and the event and exits without contacting Herdr's agent state or Telegram. A `done` or `blocked` event keeps the hook process alive for 5 minutes: it reads the live agent state through the Herdr CLI, waits, rechecks the state, gathers optional transcript/screen details when the same status is still unchanged, and sends only if that status persists. For an agent whose trigger origin was recorded by `trigger-action`, the handler then looks up that origin after the recheck, reads the agent's recent terminal output for `done`, and appends the trigger and output to the message. There is no daemon, queue, or retained state between invocations.

```mermaid
sequenceDiagram
    participant H as Herdr runtime
    participant M as telegram-notify main
    participant C as internal/config
    participant N as internal/notify
    participant R as Herdr CLI
    participant F as Pi session JSONL
    participant O as shared/agentorigin
    participant U as shared/agentoutput
    participant T as shared/telegram
    participant A as Telegram Bot API
    H->>M: Run hook with event, context, config-dir, HERDR_BIN_PATH env
    M->>C: Load(<config dir>/config.json)
    C-->>M: Valid credentials or error
    M->>N: Handler.Handle(eventJSON, contextJSON)
    N->>N: ParseEvent and ShouldNotify
    alt Agent status is neither done nor blocked
        N-->>M: false, nil
        M-->>H: Exit 0 without agent query or network call
    else Agent status is done or blocked
        N->>N: Require pane_id and ParseContext
        N->>R: herdr agent get <pane_id>
        R-->>N: agent_status and state_change_seq
        alt Live status differs or agent not found
            N-->>M: false, nil
            M-->>H: Exit 0 without wait or network call
        else Still matches event status
            N->>N: Sleep 5 minutes
            N->>R: herdr agent get <pane_id>
            R-->>N: agent_status and state_change_seq
            alt Still same status with same state_change_seq
                N->>F: Read transcript tail when agent_session.kind is path
                F-->>N: Task and Last message or error (ignored)
                alt Status is blocked or no transcript assistant text
                    N->>R: AgentScreen(ctx, pane_id)
                    R->>H: herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text
                    H-->>R: recent terminal text
                    R-->>N: screen or error (ignored)
                end
                N->>N: Build base message with optional details and UTF-16 limits
                opt agent_origin_dir configured
                    N->>O: Get(pane_id)
                    O-->>N: origin or absent/error
                end
                opt origin found and event status done
                    N->>U: Read(pane_id, 200)
                    U->>R: herdr agent read pane_id --source recent-unwrapped --lines 200 --format text
                    R-->>U: recent terminal output
                    U-->>N: output or error
                end
                N->>N: enrich and split message chunks
                N->>T: SendMessage(token, chatID, chunk) for each chunk
                T->>A: POST /bot<token>/sendMessage
                A-->>T: HTTP response
                alt 2xx response for all chunks
                    T-->>N: nil
                    opt origin found and event status done
                        N->>O: Delete(pane_id)
                    end
                    N-->>M: true, nil
                    M-->>H: Exit 0
                else Non-2xx or transport error
                    T-->>N: Error without token
                    N-->>M: false, error
                    M-->>H: Error on stderr, exit 1
                end
            else Seen, changed, mismatched, or agent not found
                N-->>M: false, nil
                M-->>H: Exit 0 without Telegram request
            end
        end
    end
```

## Stages

### 1. Herdr emits the event and runs the hook

When a pane's agent status changes, Herdr matches its manifest event hook and starts `./bin/telegram-notify` from the plugin root. Herdr injects `HERDR_PLUGIN_EVENT_JSON`, `HERDR_PLUGIN_CONTEXT_JSON`, `HERDR_PLUGIN_CONFIG_DIR`, and `HERDR_BIN_PATH`. The process boundary keeps the plugin isolated from Herdr internals and makes each invocation reproducible from environment variables and the CLI.

### 2. Main loads configuration

The entrypoint requires `HERDR_PLUGIN_CONFIG_DIR` and loads `config.json` before looking at the event. Loading first means invalid or missing credentials fail immediately and consistently, even for events that would not notify. `internal/config` trims strings, rejects empty credential values, validates that optional `agent_origin_dir` is an absolute path when set, and keeps credential values out of error messages. When `agent_origin_dir` is empty or absent, origin enrichment is disabled and the base message is sent.

### 3. Event parsing and status gating

`internal/notify.Handler.Handle` parses `HERDR_PLUGIN_EVENT_JSON`. A malformed payload is an error because the plugin cannot know whether the event was relevant. Once parsed, `ShouldNotify` compares `data.agent_status` to `done` and `blocked` case-insensitively after trimming whitespace. Every other status returns without parsing the context, querying Herdr, waiting, or constructing a network request, so an `idle`, `working`, or `unknown` event exits successfully even when `HERDR_PLUGIN_CONTEXT_JSON` is absent or malformed.

### 4. `done` or `blocked` validation and initial state read

For a `done` or `blocked` event, the handler requires `data.pane_id`, then parses the context snapshot so malformed context fails immediately and the notification message can be built from the event's original workspace and tab labels. It then runs `herdr agent get <pane_id>` through `internal/herdrcli`, using `HERDR_BIN_PATH` (falling back to `herdr` on `PATH`). The returned live status and `state_change_seq` are recorded. If the live status does not match the event status (for example, a `done` completion was viewed right away or a `blocked` agent was unblocked) or the agent is gone (`agent_not_found`), the hook exits `0` without waiting.

### 5. Five-minute delay

If the agent's live status still matches the event status, the handler waits 5 minutes in the same event-hook process. The wait is context-aware so cancellation interrupts it. This keeps the delay bounded to the event's own hook invocation and avoids a separate daemon, detached worker, or durable scheduler.

### 6. Final state check, detail gathering, and message formatting

After the delay, the handler queries `herdr agent get <pane_id>` again. It sends only when the live status is still the event status and `state_change_seq` matches the initial read, proving the status has remained unchanged for the full delay. If the live status differs, the agent was seen or moved to another status, the status repeated (new `state_change_seq`), or the agent disappeared, the hook exits `0` silently without gathering details or looking up an origin. The final response's `cwd`, `name`, and `agent_session` fields are kept for the message.

After the final state check and a sender check, the handler gathers optional details fail-soft. When `agent_session.kind` is `path` and the value is non-empty, it reads at most the last 1 MiB of the pi JSONL file from the end, takes the newest user message text as `Task` and the newest assistant text after that user message as the assistant text, and ignores `thinking`, `toolCall`, `toolResult`, malformed lines, and errors. When the event status is `blocked`, or when no transcript assistant text was found, it calls `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text` as a terminal fallback; read errors are ignored. Transcript and screen details are documented in the [Configuration Reference](../reference/configuration.md#agent-detail-sources). The formatter keeps the first line `✅ <agent> finished` for `done` or `⚠️ <agent> blocked` for `blocked`, the existing agent and location fallback chain, and appends optional `Project:`, `Name:`, `Task:`, `Reply:` or `Last message:`, and `Screen:` lines with the limits in the [Configuration Reference](../reference/configuration.md#message-format); the base message is capped at 4000 UTF-16 units.

After detail collection, when `agent_origin_dir` is configured, the handler reads the per-pane `agentorigin` record. If found, it appends a trigger block with the Grafana alert or generic source/kind, optional alert name, severity, summary, fingerprint, start time, or event ID. For `done`, it reads the last 200 terminal lines through `shared/agentoutput` and appends an `Agent output:` block; `blocked` messages keep the trigger block only. Missing or unreadable origin records and output-read errors are logged and fall back to the base or trigger-only message rather than failing the notification. The origin record is deleted only after all chunks of a `done` message are sent successfully.

### 7. Telegram delivery

`shared/telegram.Client` posts JSON to `<base>/bot<token>/sendMessage` with the chat id, message text, and `disable_web_page_preview: true`. The client uses a 10-second timeout and reads at most 4096 bytes of a non-2xx response body for the error message. On transport failure it unwraps `*url.Error` and reports only the underlying error, because the request URL contains the bot token. The token is never logged by the application. The handler sends each chunk produced by `shared/telegram.SplitMessage`, so long enriched messages arrive as multiple messages of at most 4096 UTF-16 code units.

### 8. Error reporting and exit status

A successful send, a skipped `done` or `blocked` event, or an ignored non-accepted event exits `0` silently, except that origin lookup, agent-output read, and origin delete failures emit a warning on stderr prefixed `telegram-notify: ` while the notification still sends. Transcript and terminal screen detail read failures are fail-soft and still exit `0` when the notification sends. Any failure — missing config directory, unreadable or invalid config, empty credentials, non-absolute `agent_origin_dir`, malformed event JSON, missing `pane_id` on a `done` or `blocked` event, malformed context JSON on a `done` or `blocked` event, a failed `herdr agent get` query, or Telegram failure — is printed to stderr once with the `telegram-notify: ` prefix and exits `1`. Herdr records that failure in its plugin command log.

## Rationale and trade-offs

The design stays event-driven: there is no polling loop, background daemon, or plugin-owned seen-state. The five-minute wait is implemented inside the hook process, so Herdr already tracks and logs the command, but each `done` or `blocked` event holds one plugin command process open for the delay (Herdr's plugin command log records it when it finishes). If the Herdr server stops during the wait, that pending notification is lost and not replayed. Delivery remains best-effort with no retries or durable queue, and config is reread on every invocation rather than cached, which removes any need to restart Herdr after rotating credentials. Origin enrichment is also best-effort: the shared record is a per-pane file written by `trigger-action` and consumed by `telegram-notify`, and failures fall back to the existing message rather than blocking delivery. Detail extraction happens only after all gates pass, reads only a bounded transcript tail and one 80-line terminal snapshot when needed, and is fail-soft so missing or malformed agent session files never suppress a base notification. Because task prompts, assistant messages, and terminal excerpts are sent to the configured Telegram chat, the message content is capped and should be treated as sensitive.
