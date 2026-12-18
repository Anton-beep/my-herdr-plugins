# ADR-0004: Notify on Herdr done status only

- **Date:** 2026-12-16
- **Status:** Superseded by [ADR-0010](0010-delay-done-notifications.md) and [ADR-0011](0011-notify-on-blocked-status.md)
- **Deciders:** Repository owner

## Context

The `telegram-notify` plugin must send a Telegram message when a coding agent finishes work the user has not seen yet. Herdr exposes `pane.agent_status_changed` plugin events whose `data.agent_status` can be `working`, `blocked`, `idle`, `done`, or `unknown`. Herdr's `done` status means the agent is idle and its completion has not been marked seen; when the user is already viewing the completion in the active tab, Herdr marks it seen and reports `idle`.

The notification hook runs as a short-lived command with event and context JSON injected as environment variables. The design must avoid duplicate notifications, avoid notifying while the user is already watching the result, and stay small without a background daemon or state store.

## Decision Drivers

- Notify only for finished unseen work, matching the user's stated requirement.
- Do not notify for `blocked`, `idle`, `working`, or `unknown` statuses.
- Avoid polling, daemons, and plugin-maintained seen-state tracking.
- Keep the plugin testable with sample JSON payloads and no Herdr socket calls at runtime.
- Fail visibly for malformed payloads or delivery errors through the process exit status.

## Options Considered

### Option A: Event hook on `pane.agent_status_changed`, notify only on `done`

Declare the event hook in `herdr-plugin.toml` and let the binary parse the injected event, returning successfully for any status other than `done`. Pros: event-driven and immediate, matches Herdr's unseen-completion semantics, no daemon or polling, testable with payloads. Cons: delivery is best-effort per event with no retry or queue; malformed context on non-done events is ignored rather than reported.

### Option B: Poll `herdr agent list` from a background process

Run a supervised process that periodically queries Herdr and tracks which completions were already notified. Pros: could retry and deduplicate independently. Cons: needs lifecycle supervision, adds latency, reimplements seen-state tracking, and contradicts the small event-hook plugin model.

### Option C: Notify on both `done` and `blocked`

Treat blocked agents as needing attention too. Pros: alerts the user about stalled agents as well as finished ones. Cons: changes the requirement from finished unseen work to attention needed; `blocked` is a different condition and produces extra notifications the user did not ask for.

## Decision

We choose **Option A** because Herdr's `done` status already encodes "finished and not yet seen", so an event hook that filters on `done` fulfils the requirement without polling, daemons, or custom seen-state tracking.

## Consequences

**Positive:**
- Notifications correspond to finished work the user has not seen.
- No background process or Herdr CLI/socket calls are needed at runtime.
- Event gating is easily tested with sample JSON payloads.
- Non-`done` events exit successfully without parsing context or calling Telegram.

**Negative / Trade-offs:**
- A failed Telegram request is not retried and the notification is lost; failure is reported only through the exit status and stderr log.
- Future changes to Herdr status semantics require revisiting the `done` gate.

**Neutral:**
- The plugin manifest declares one event hook: `on = "pane.agent_status_changed"`, `command = ["./bin/telegram-notify"]`.
- `HERDR_PLUGIN_CONTEXT_JSON` is parsed only for `done` events.

## References

- `plugins/telegram-notify/herdr-plugin.toml`
- `plugins/telegram-notify/internal/herdr/herdr.go`
- `plugins/telegram-notify/internal/notify/notify.go`
- [Request Lifecycle](../explanation/request-lifecycle.md)
- [Domain Model](../explanation/domain-model.md)
