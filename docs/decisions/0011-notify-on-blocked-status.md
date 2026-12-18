# ADR-0011: Notify on blocked status

- **Date:** 2026-12-18
- **Status:** Accepted; extended by [ADR-0012](0012-report-triggered-agent-origin-in-telegram.md) and [ADR-0013](0013-include-task-details-in-telegram-notifications.md)
- **Deciders:** Repository owner

## Context

ADR-0004 limited `telegram-notify` to Herdr's `done` status and explicitly excluded `blocked`. ADR-0010 then added a five-minute delay in the event-hook process, with `herdr agent get` state reads before and after the wait and a `state_change_seq` comparison so a notification waits for an unchanged status.

The requirement now extends Telegram notifications to agents that are `blocked`, meaning Herdr reports that the agent is waiting at a recognized approval or question UI and needs user input. Blocked notifications should use the same five-minute delay chosen for `done`, so the user is notified only when a blocked agent remains blocked rather than about a transient prompt.

## Decision Drivers

- Notify for `blocked` agents after they remain blocked for five minutes.
- Preserve existing `done` notification behavior and message format.
- Reuse the existing live-state query and `state_change_seq` verification.
- Add no new config keys, background daemon, durable state, or Go dependency.
- Keep status gating case-insensitive after trimming whitespace and continue ignoring other statuses.

## Options Considered

### Option A: Extend the shared delayed flow to `done` and `blocked`

Accept `done` and `blocked` in the same event gate. For either status, require `pane_id`, parse context, read live state with `herdr agent get`, wait five minutes, recheck status and `state_change_seq`, and format the first message line according to the event status. Pros: one delay and verification path for both statuses, no duplicated timing logic, preserves the existing `done` behavior, and needs no new dependencies or state. Cons: `blocked` events also hold one Herdr-managed hook process open for the delay, and a Herdr stop during the wait loses the pending notification.

### Option B: Add a separate blocked handler path

Detect `blocked` separately and duplicate the wait, recheck, and send flow. Pros: blocked behavior is isolated. Cons: duplicates timing and verification logic and risks drift between the two statuses. Not chosen.

### Option C: Notify immediately on `blocked`

Send as soon as a `blocked` event arrives without waiting. Pros: the user hears about blocked agents sooner and the flow is simpler. Cons: the user chose the same five-minute delay as `done`; an agent may be unblocked quickly or the user may still be actively working near the prompt. Rejected.

## Decision

We choose **Option A**. `telegram-notify` accepts `done` and `blocked` case-insensitively after trimming whitespace in the same event gate and delayed recheck flow. For either accepted status it requires `pane_id`, parses context, records the live `agent_status` and `state_change_seq` from `herdr agent get`, waits five minutes, and sends only if the live status still matches the event status and `state_change_seq` is unchanged. Messages start with `✅ <agent> finished` for `done` or `⚠️ <agent> blocked` for `blocked`, keeping the existing optional `<workspace> · <tab>` second line. Statuses other than `done` and `blocked` remain immediate no-op exits.

## Consequences

**Positive:**
- Blocked agents notify after five minutes only when they are still blocked and unchanged.
- Both statuses share one delay, state check, and formatting path with no duplicated logic.
- Existing `done` notification behavior and message format are preserved.
- No new configuration, daemon, queue, state store, or dependency is introduced.

**Negative / Trade-offs:**
- Each `blocked` event holds one Herdr-managed plugin command process open for five minutes, and a Herdr stop during the wait loses the pending notification.
- If a blocked agent unblocks, changes status, repeats blocked with a new `state_change_seq`, or disappears during the wait, the notification is skipped.
- The `⚠️` message label is fixed in code and not configurable.

**Neutral:**
- The manifest version bumps to `0.3.0` and its description becomes `Notify Telegram when an agent finishes unseen work or is blocked.`
- Status matching remains case-insensitive after trimming whitespace for both `done` and `blocked`.

## References

- `plugins/telegram-notify/herdr-plugin.toml`
- `plugins/telegram-notify/cmd/telegram-notify/main_test.go`
- `plugins/telegram-notify/internal/herdr/herdr.go`
- `plugins/telegram-notify/internal/herdr/herdr_test.go`
- `plugins/telegram-notify/internal/notify/notify.go`
- `plugins/telegram-notify/internal/notify/notify_test.go`
- [ADR-0012: Report triggered agent origin and output in Telegram](0012-report-triggered-agent-origin-in-telegram.md)
- [ADR-0013: Include task and message details in Telegram notifications](0013-include-task-details-in-telegram-notifications.md)
- [ADR-0004: Notify on Herdr done status only](0004-notify-on-herdr-done-status-only.md)
- [ADR-0010: Delay done notifications by five minutes](0010-delay-done-notifications.md)
- [Request Lifecycle](../explanation/request-lifecycle.md)
- [Domain Model](../explanation/domain-model.md)
- Design specification: `docs/superpowers/specs/2026-12-18-telegram-notify-blocked-design.md` (local, gitignored)
