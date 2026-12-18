# ADR-0012: Report triggered agent origin and output in Telegram

- **Date:** 2026-12-18
- **Status:** Accepted; extended by [ADR-0013](0013-include-task-details-in-telegram-notifications.md)
- **Deciders:** Repository owner

## Context

`trigger-action` spawns coding agents from signed Grafana alert webhooks, and `telegram-notify` sends a Telegram completion or blocked message after a 5-minute unchanged-state recheck. Operators want to see, in the existing Telegram message, what triggered a spawned agent and what the agent output when it finished. The agents are started by `trigger-action`, but notifications are delivered by `telegram-notify` using the already configured Telegram bot.

The plugins are independently installed and each has its own config directory, state directory, and config contract. Go's `internal` package rules prevent `trigger-action` from importing `telegram-notify` internals, and duplicating code or having both plugins send notifications would create drift and duplicate messages.

## Decision Drivers

- Deliver one Telegram message per completion using the existing bot credentials, 5-minute delay, and `state_change_seq` recheck.
- Show the triggering alert details and the agent's final terminal output for agents spawned by `trigger-action`.
- Share reusable code through `shared/` packages rather than importing another plugin or duplicating implementations.
- Keep existing notifications for agents with no origin record unchanged.
- Never fail a spawn or suppress a notification because origin storage or output reading fails.
- Do not add a Telegram listener, polling loop, new Herdr event hook, new network listener, or third-party dependency.

## Options Considered

### Option A: Shared origin record written by `trigger-action` and read by `telegram-notify` (chosen)

`trigger-action` writes a small per-pane origin record after `agent prompt` succeeds; `telegram-notify` looks it up after its existing delay and recheck, reads the agent's terminal tail, appends both to the message, and consumes the record after a successful `done` send. Shared packages under `shared/` own the record store, the Herdr output reader, and the Telegram client/message splitting. Pros: one notification, existing credentials and timing preserved, cross-plugin contact is one non-secret file per pane, and all shared logic has one source under `shared/`. Cons: adds an optional `agent_origin_dir` config key and a shared runtime directory that Ansible must render into both plugins, and the output is a terminal snapshot rather than a structured message.

### Option B: `trigger-action` sends reports itself using shared notification code

`trigger-action` watches spawned agents for completion (a background watcher or its own event hook) and sends the report itself with the trigger details and output, reusing shared Telegram and output packages. Pros: origin details stay inside `trigger-action`. Cons: it needs Telegram bot credentials in its own config, must persist and recover pending reports across service restarts, and would duplicate `telegram-notify`'s “finished” message unless `telegram-notify` is taught to skip those agents through another shared marker. That reintroduces cross-plugin state and adds a second sender.

### Option C: Encode the trigger in the tab label or agent name

Set the tab label or agent name to the alert title so the existing `telegram-notify` location line shows what triggered it. Pros: no new files or packages. Cons: labels and names are length-limited, lossy, and unsuitable for severity, summary, fingerprint, and start time; the agent output still would not be included.

## Decision

We choose **Option A**. `shared/agentorigin` defines the origin record and a per-pane store under the `agent_origin_dir` path rendered by Ansible from the shared `herdr_agent_origin_dir` variable (default `$XDG_STATE_HOME/my-herdr-plugins/agent-origins` or `$HOME/.local/state/my-herdr-plugins/agent-origins`). Files use SHA-256-derived names, mode `0600` through `shared/atomicfile`, with a mode `0700` directory and a 7-day TTL.

`trigger-action` records selected fields (`source`, `kind`, `event_id`, `alert_name`, `severity`, `summary`, `fingerprint`, `starts_at`) with the pane ID and chosen agent name after `herdr agent prompt` succeeds. Recording is best-effort: write failures are logged and do not change the webhook result.

`telegram-notify` keeps its existing 5-minute delay and live-state `agent_status`/`state_change_seq` recheck. After the recheck it looks up the pane's origin record, reads the last 200 lines with `shared/agentoutput` (`herdr agent read <pane_id> --source recent-unwrapped --lines 200 --format text`), and appends a `Trigger:` block and, for `done`, an `Agent output:` block. `blocked` messages include only the trigger block and keep the origin record. The origin is deleted only after all `done` message chunks are sent successfully; lookup, output-read, and delete failures are logged and do not fail the notification. Messages are split at 4096 UTF-16 code units using `shared/telegram.SplitMessage`, and the Telegram client moves to `shared/telegram`.

Both plugins treat `agent_origin_dir` as optional; an empty value disables origin recording/enrichment and preserves the previous message behavior. Plugin versions bump to `trigger-action` `0.3.0` and `telegram-notify` `0.4.0`.

## Consequences

**Positive:**
- Operators receive one Telegram message containing the trigger details and the agent's recent output for triggered agents.
- Existing bot credentials, 5-minute delay, recheck semantics, and failure reporting stay in `telegram-notify`.
- Origin storage, output reading, Telegram delivery, and message splitting have single shared implementations under `shared/`.
- Origin lookup and output read failures fall back without suppressing notifications, and spawn success does not depend on origin persistence.
- Existing notifications for agents without an origin record are unchanged.

**Negative / Trade-offs:**
- Both plugins require a shared runtime directory path rendered by Ansible, and that path must be readable and writable by the user's plugins; the directory is created by the playbook and on first write.
- The agent output is a rendered terminal tail from Herdr and may include TUI chrome or omit older scrollback; it is not a structured final-message API.
- A stale origin record can remain for a pane whose agent disappears; the 7-day TTL, per-pane lookup, and `done` consumption bound its effect.
- The shared origin record stores selected alert text (alert name, severity, summary) on disk; it never stores the HMAC secret, signature headers, prompt content, or full event fields.

**Neutral:**
- `trigger-action` continues to submit prompts without waiting for completion; `telegram-notify` remains the only notification sender.
- `agent_origin_dir` is optional in both config files, so existing rendered configs keep working until the playbook is rerun.

## References

- [ADR-0004: Notify on Herdr done status only](0004-notify-on-herdr-done-status-only.md)
- [ADR-0005: Manage secrets with Ansible Vault and rendered config](0005-manage-secrets-with-ansible-vault.md)
- [ADR-0008: Use one root Go module for plugins and shared helpers](0008-use-one-root-go-module.md)
- [ADR-0010: Delay done notifications by five minutes](0010-delay-done-notifications.md)
- [ADR-0011: Notify on blocked status](0011-notify-on-blocked-status.md)
- [ADR-0013: Include task and message details in Telegram notifications](0013-include-task-details-in-telegram-notifications.md)
- `shared/agentorigin/`, `shared/agentoutput/`, `shared/telegram/`
- `plugins/trigger-action/internal/action/spawnagent/spawnagent.go`
- `plugins/telegram-notify/internal/notify/notify.go`, `origin.go`
- [Configuration Reference](../reference/configuration.md)
- [Trigger Action Reference](../reference/trigger-action.md)
