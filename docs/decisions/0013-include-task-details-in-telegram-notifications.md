# ADR-0013: Include task and message details in Telegram notifications

- **Date:** 2026-12-18
- **Status:** Accepted
- **Deciders:** Repository owner

## Context

ADR-0011 made `telegram-notify` send `✅ <agent> finished` or `⚠️ <agent> blocked` followed by the optional `<workspace> · <tab>` location after the agent remained in that status with the same `state_change_seq` for five minutes. ADR-0012 then added trigger-origin records and recent terminal output for agents spawned by `trigger-action`, but for ordinary agents the message still does not say what the agent was working on, what it finished with, or what input it is waiting for. A blocked notification in particular gives no indication of the approval or question UI that stopped the agent. This decision is numbered ADR-0013 because ADR-0012 already records triggered-agent origin reporting.

Herdr's `herdr agent get <pane_id>` response already exposes more live metadata than the plugin parses: `agent`, `name`, `cwd`, and `agent_session` with `agent`/`kind`/`value` fields. For pi agents, `agent_session` is a path to a JSONL session file containing the latest user prompt and assistant text blocks. Herdr also exposes `herdr agent read <pane_id> --source recent-unwrapped --lines N --format text`, which returns recent terminal text for any agent kind; for blocked agents this includes the visible approval or question UI, though it also contains TUI chrome, wrapping, and tool output.

## Decision Drivers

- Include the task the agent was working on and the latest message or waiting prompt in `done` and `blocked` notifications.
- Prefer exact, unwrapped conversation text for pi agents while keeping a fallback that works for any Herdr agent kind.
- Keep detail reads fail-soft: missing transcripts, malformed JSONL, unsupported session kinds, or failed `herdr agent read` calls must not prevent the base notification or change exit status.
- Keep existing timing, status gating, config keys, and fatal-error behavior unchanged.
- Add no new config keys, background daemons, durable state, retries, or Go dependencies.
- Keep Telegram messages within the Bot API's 4096-character limit and avoid sending unbounded content.

## Options Considered

### Option A: Terminal snapshot only

Read `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text` after the final state check and append cleaned lines to the notification. Pros: works for every Herdr agent kind with one CLI call; blocked dialogs are directly visible. Cons: terminal output mixes tool output, TUI chrome, and wrapped lines with the answer, so the latest assistant reply is noisy and harder to read.

### Option B: Transcript extraction only

Read the `agent_session` path from `herdr agent get`, scan the bounded JSONL tail for the latest user text and assistant text, and include those lines. Pros: exact, unwrapped task and reply with no terminal noise; no extra Herdr CLI call. Cons: only works when the agent exposes a supported session file path (currently pi's JSONL format); other agent kinds and format changes would lose all detail.

### Option C: Hybrid transcript with terminal fallback (chosen)

Use the pi transcript for `Task` and `Reply`/`Last message` when `agent_session.kind` is `path`; include a cleaned `herdr agent read` excerpt for `blocked` agents so the approval or question UI is shown, and use the same screen excerpt for `done` when no transcript assistant message is available. Also include `Project` from `cwd` and `Name` when it differs from the displayed agent label. Pros: high-signal exact text for pi, a working fallback for other agent kinds and blocked dialogs, and no new dependencies or state. Cons: reads a local session file and adds a second optional Herdr CLI call for blocked/fallback cases; terminal cleaning is heuristic; notification content may include sensitive prompt or terminal text sent to the configured Telegram chat.

## Decision

We choose **Option C**. After the final `herdr agent get` state check passes and a Telegram sender is configured, `telegram-notify` gathers these optional details and appends them to the base message; the existing ADR-0012 `Trigger:` and, on `done`, `Agent output:` blocks remain appended after them when an origin record exists, and `shared/telegram.SplitMessage` splits long messages into Telegram chunks:

- `Project:` from the final state's `cwd` (tail-truncated to 200 UTF-16 units).
- `Name:` when the final state's `name` is non-empty and differs from the displayed agent label.
- `Task:` and `Reply:` (for `done`) or `Last message:` (for `blocked`) from a bounded tail read of the pi session JSONL file when `agent_session.kind` is `path`: read at most the last 1 MiB, scan message lines from the end, take the newest user text as `Task` and stop there so an older turn's assistant text is never used, ignore `thinking`/`toolCall`/`toolResult` content, and join `text` blocks with blank lines. `Task` is condensed to one line and head-truncated to 300 UTF-16 units; the assistant text preserves line breaks and is head-truncated to 1200 UTF-16 units.
- `Screen:` from `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text` when the status is `blocked` or no transcript assistant text was found. The excerpt drops border-only lines, trims border characters from line edges, removes blank lines, keeps the last 12 non-empty lines, and is tail-truncated to 600 UTF-16 units.

The whole message is head-truncated to 4000 UTF-16 units with a trailing `…`. Transcript and screen reads are fail-soft: errors omit the affected lines and never turn a successful notification into an error or nonzero exit. Existing first-line labels, location fallbacks, 5-minute delay, status matching, config keys, and fatal-error conditions remain unchanged.

## Consequences

**Positive:**
- `done` notifications show the latest task and assistant reply for pi agents in clean, unwrapped text.
- `blocked` notifications show the latest task/message and the visible approval or question UI when readable.
- Other agent kinds and unreadable sessions still receive base notifications with a cleaned terminal excerpt when available.
- Detail extraction stays testable with injected transcript and screen readers; all existing tests for gating, waiting, errors, and message fallbacks remain valid.

**Negative / Trade-offs:**
- Notification content now includes prompt text, assistant text, and terminal output, which may contain sensitive data; the text is truncated and sent to the configured Telegram chat.
- Pi transcript extraction depends on the agent's JSONL schema and `agent_session.kind = path`; format changes degrade to the terminal fallback rather than failing the notification.
- Blocked and transcript-unavailable events make one additional `herdr agent read` CLI call, and `herdr agent get` is now expected to expose `cwd`, `name`, and `agent_session` fields for full detail.
- Terminal cleaning cannot perfectly distinguish dialog content from TUI chrome; the excerpt keeps the last 12 non-empty lines after border cleanup.

**Neutral:**
- The manifest version bumps to `0.5.0` (ADR-0012 bumped `0.4.0`) and its description becomes `Notify Telegram with trigger origin, agent output, and task details when an agent finishes unseen work or is blocked.`
- `internal/transcript` is a new standard-library-only package; `internal/herdrcli` gains `AgentScreen`, and `internal/notify.Handler` gains optional `Screens` and `ReadTranscript` dependencies.
- No new config keys, state files, retries, queues, daemons, or dependencies are introduced.

## References

- [ADR-0010: Delay done notifications by five minutes](0010-delay-done-notifications.md)
- [ADR-0011: Notify on blocked status](0011-notify-on-blocked-status.md)
- [ADR-0012: Report triggered agent origin and output in Telegram](0012-report-triggered-agent-origin-in-telegram.md)
- `plugins/telegram-notify/internal/herdr/herdr.go`
- `plugins/telegram-notify/internal/herdrcli/client.go`
- `plugins/telegram-notify/internal/transcript/transcript.go`
- `plugins/telegram-notify/internal/notify/notify.go`
- [Request Lifecycle](../explanation/request-lifecycle.md)
- [Domain Model](../explanation/domain-model.md)
- Design specification: `docs/superpowers/specs/2026-12-18-telegram-notify-message-details-design.md` (local, gitignored)
