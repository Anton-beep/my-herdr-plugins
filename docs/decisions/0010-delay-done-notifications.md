# ADR-0010: Delay done notifications by five minutes

- **Date:** 2026-12-17
- **Status:** Accepted; extended by [ADR-0011](0011-notify-on-blocked-status.md)
- **Deciders:** Repository owner

## Context

ADR-0004 made `telegram-notify` send a message immediately when Herdr emitted a `done` status. The requirement has changed: a notification should be sent only after the agent has been `done` and unseen for more than five minutes. If the user views the completion, the agent resumes work, a newer completion occurs, or the pane closes during that window, no notification should be sent.

Herdr's `done` state already means the agent is idle and its completion has not been seen, but a short-lived event hook has no built-in timer. The plugin can query live agent state with `herdr agent get <pane_id>`, which returns `agent_status`, `state_change_seq`, and other fields when invoked through the injected `HERDR_BIN_PATH`. Herdr increments `state_change_seq` when the agent's status changes, so comparing the initial and final value distinguishes the original completion from a newer one.

## Decision Drivers

- Wait five minutes after `done` before sending any Telegram request.
- Send only when the agent is still `done` and unseen after the delay.
- Skip silently when the agent is seen, changed state, completed again, or disappeared.
- Avoid a polling daemon, durable queue, or plugin-maintained seen-state tracking.
- Keep the behavior testable with injected state readers and sleepers.
- Use the Go standard library and Herdr's existing CLI rather than adding dependencies.

## Options Considered

### Option A: Sleep in the event-hook process and recheck state via `herdr agent get`

On a `done` event, validate `pane_id` and context, query `herdr agent get <pane_id>` for the initial `agent_status` and `state_change_seq`, sleep five minutes in the same process, query again, and send only if status is still `done` and `state_change_seq` is unchanged. Pros: simple, event-driven, no daemon or durable state, reuses Herdr's own unseen-state meaning, easy to test through interfaces. Cons: each `done` event occupies a Herdr-managed plugin command process for five minutes; a Herdr server shutdown during the wait loses the pending notification; runtime now depends on the Herdr CLI.

### Option B: Detached background worker with a pending state file

Return immediately from the hook and spawn a detached worker that sleeps and then checks Herdr. Pros: event-hook process finishes quickly. Cons: Herdr's plugin documentation warns that plugins must manage detached background processes before the parent exits; requires durable state, cleanup, and deduplication across restarts and updates; more failure modes for a personal plugin.

### Option C: Polling daemon or external scheduler

Run a supervised plugin process or OS scheduler that periodically scans agent states and sends notifications. Pros: can survive individual hook invocations and manage retries. Cons: needs service lifecycle, seen-state tracking, duplicate prevention, and platform-specific scheduling; contradicts the small event-hook plugin model.

## Decision

We choose **Option A** because keeping the delay inside the event-hook process with two `herdr agent get` checks directly implements "still done and unseen after five minutes" using Herdr's own status and `state_change_seq`, without introducing a daemon, durable queue, or new dependency.

## Consequences

**Positive:**
- Notifications are delayed five minutes and sent only for an unchanged, unseen completion.
- Seen completions (`idle`), state changes, newer completions (`state_change_seq` changed), and closed panes are skipped without a Telegram request.
- The handler remains testable with injected `AgentStatusReader`, `Sender`, and sleep function.
- No polling loop, detached worker, or durable plugin state is required.

**Negative / Trade-offs:**
- Each `done` event holds one Herdr-managed plugin command process open for five minutes, so the hook appears in Herdr's plugin command log only after it sends or skips.
- If Herdr stops or restarts during the wait, the pending notification is lost with no retry or replay.
- On `done` events the plugin now depends on `HERDR_BIN_PATH` (or `herdr` on `PATH`) and on Herdr exposing `state_change_seq`.
- The 5-minute delay is fixed in code and not configurable through `config.json`.

**Neutral:**
- The manifest still declares the same `pane.agent_status_changed` event hook; non-`done` events remain immediate no-op exits.
- `internal/herdrcli` owns the CLI invocation and JSON parsing, while `internal/notify` depends on an `AgentStatusReader` interface.
- ADR-0004 is superseded for the immediate-notification behavior but its `done`-only gating decision remains in effect.

## References

- [ADR-0004: Notify on Herdr done status only](0004-notify-on-herdr-done-status-only.md)
- `plugins/telegram-notify/internal/notify/notify.go`
- `plugins/telegram-notify/internal/herdrcli/client.go`
- [Request Lifecycle](../explanation/request-lifecycle.md)
- <https://herdr.dev/llms-full.txt>
