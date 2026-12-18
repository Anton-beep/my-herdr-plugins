# Glossary

This glossary defines the shared ubiquitous language used across the repository's documentation. See [Explanation](explanation/index.md) for the concepts behind these terms.

`Action`
:   A named operation a trigger-action route runs for a matched event, implemented with `Validate`, `Prepare`, and `Execute` behind the action registry. Only `spawn_agent` is currently implemented. See [Trigger Action Engine](explanation/trigger-action-engine.md) and [Trigger Action Reference](reference/trigger-action.md).

`ADR`
:   Architecture Decision Record. A short, numbered, immutable record of one significant decision, its context, options, and consequences. See [Architecture Decisions](decisions/index.md).

`Agent origin`
:   A per-pane record written by `trigger-action` after `spawn_agent` submits a prompt and read by `telegram-notify` to attribute a completion notification to the external trigger that started the agent. Stored by `shared/agentorigin` under the shared `agent_origin_dir` (mode `0700` directory, mode `0600` files, atomic writes, 7-day TTL) with selected `source`, `kind`, `event_id`, `alert_name`, `severity`, `summary`, `fingerprint`, and `starts_at` fields. `telegram-notify` consumes the record after a successful `done` send, keeps it on `blocked`, and falls back to the base message when it is missing or unreadable. See [Configuration Reference](reference/configuration.md), [Request Lifecycle](explanation/request-lifecycle.md), and [ADR-0012](decisions/0012-report-triggered-agent-origin-in-telegram.md).

`Agent output`
:   The recent terminal output of an agent read through `herdr agent read <pane_id> --source recent-unwrapped --lines 200 --format text` by the shared `agentoutput` reader. `telegram-notify` appends it under `Agent output:` for `done` messages that have an `Agent origin`, splits long messages at Telegram's 4096 UTF-16 code-unit limit, and omits the section when reading fails. See [Configuration Reference](reference/configuration.md) and [ADR-0012](decisions/0012-report-triggered-agent-origin-in-telegram.md).

`Agent status`
:   The state Herdr reports for a coding agent pane, such as `working`, `blocked`, `idle`, `done`, or `unknown`. Only `done` and `blocked` trigger a notification. See the `Done status` and `Blocked status` entries below and the [Configuration reference](reference/configuration.md).

`Agent transcript`
:   The pi session JSONL file referenced by Herdr's `agent_session` field when `kind` is `path`. `telegram-notify` reads at most the last 1 MiB to extract the latest user prompt (`Task`) and latest assistant text (`Reply` or `Last message`), ignoring `thinking`, `toolCall`, and `toolResult` content. Missing or malformed transcripts are ignored. See [Domain model](explanation/domain-model.md#notification-content), [Request lifecycle](explanation/request-lifecycle.md), and [ADR-0013](decisions/0013-include-task-details-in-telegram-notifications.md).

`Ansible Vault`
:   Ansible's encryption feature used to store plugin credentials in `ansible/group_vars/all/vault.yml`. Decrypted with the gitignored `ansible/.vault_pass` file. See [Configuration reference](reference/configuration.md).

`arc42`
:   An eleven-section template for describing software architecture. The repository's architecture documentation lives under [arc42](architecture/arc42/01-introduction.md).

`Blocked status`
:   Herdr's `blocked` agent status, meaning the agent is waiting at a recognized approval or question UI that needs input. `telegram-notify` waits 5 minutes and notifies only if `blocked` persists with the same `state_change_seq`, labelling the message `⚠️ <agent> blocked`. See the [Domain model](explanation/domain-model.md#events-statuses-and-the-meaning-of-done).

`Config directory`
:   The directory Herdr assigns to a plugin and exposes as `HERDR_PLUGIN_CONFIG_DIR`. It contains the rendered `config.json` read on every plugin invocation. See [Configuration reference](reference/configuration.md).

`Dedupe`
:   Persistent suppression of already-handled trigger events, keyed by `<source>:<event id>` in `$HERDR_PLUGIN_STATE_DIR/grafana_dedupe.json` with a 7-day time-to-live since the last successful or duplicate occurrence. Entries are pruned on load and save; duplicates refresh the timestamp, and Grafana keys are `grafana:<fingerprint>:<UTC RFC3339Nano startsAt>`. See [Trigger Action Engine](explanation/trigger-action-engine.md) and [Trigger Action Reference](reference/trigger-action.md).

`Diátaxis`
:   A documentation taxonomy with four distinct page types: Tutorial, How-to, Reference, and Explanation. Each page in this repository belongs to exactly one type. See [How-to guides](how-to/index.md), [Reference](reference/index.md), and [Explanation](explanation/index.md).

`Done status`
:   Herdr's `done` agent status, meaning the agent is idle and its completion has not been marked seen. A completion in the actively viewed tab becomes `idle`, so reacting to `done` avoids notifying while the user is looking at the result. `telegram-notify` waits 5 minutes and notifies only if `done` persists with the same `state_change_seq`, labelling the message `✅ <agent> finished`. See the [Domain model](explanation/domain-model.md#events-statuses-and-the-meaning-of-done).

`Event hook`
:   A command declared in a plugin manifest and run by Herdr for a specific event. The `telegram-notify` manifest hooks `pane.agent_status_changed` and runs `./bin/telegram-notify`. See [Runtime view](architecture/arc42/06-runtime-view.md).

`Herdr`
:   The terminal/agent runtime that hosts coding agents, loads plugin manifests, injects plugin environment variables, and emits plugin events. See [Context and scope](architecture/arc42/03-context.md).

`Plugin`
:   A directory under `plugins/<name>/` that Herdr can install independently from the repository, containing a manifest, build command, runtime command, source packages, tests, and README. Plugin packages belong to the repository-root Go module. See [Add a plugin](how-to/add-a-plugin.md).

`Plugin manifest`
:   The `herdr-plugin.toml` file that declares a plugin's identity, version, minimum Herdr version, supported platforms, build command, event hooks, startup hooks, and panes. See [Configuration reference](reference/configuration.md) and [Trigger Action Reference](reference/trigger-action.md).

`Prompt file`
:   A Go `text/template` file containing the prompt submitted to a spawned agent. Source files live gitignored in `ansible/prompts/`, Ansible copies them to `$HERDR_PLUGIN_CONFIG_DIR/prompts/` with mode `0600`, and routes reference them by relative filename in `prompt_file`. See [Configure Trigger Action](plugins/trigger-action.md) and [Trigger Action Reference](reference/trigger-action.md).

`Route`
:   An ordered trigger-action rule with `match`, `action`, and `params` that maps an event to one action; routes are evaluated in list order, the first match wins, and an omitted or empty `match` is a catch-all. See [Trigger Action Engine](explanation/trigger-action-engine.md) and [Trigger Action Reference](reference/trigger-action.md).

`Runtime snapshot`
:   Version 1 JSON state file at `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`, mode `0600`, written atomically by `trigger-action serve` as the only writer and read by the trigger TUI panel; the service also reads the previous file best-effort at startup for `last_triggered_at` inheritance. It holds service start and heartbeat times, active triggers with optional `schedule`, `next_check`, and `last_triggered_at`, ordered active routes, and the newest 20 event outcomes for the current service run; the service is `running` while `now - heartbeat_at <= 15s` and otherwise `offline/stale`. On startup, each current trigger inherits `last_triggered_at` by trigger `id` from the previous snapshot while routes, recent events, service timestamps, and heartbeat are rebuilt fresh; a missing or corrupt previous file logs a warning and starts fresh, and unknown versions are rejected by the panel with a `snapshot error` state. It never contains the Grafana HMAC secret, signature headers, prompt source or rendered text, full event fields, or unbounded error output. See [Trigger Action Reference](reference/trigger-action.md), [Trigger Action Engine](explanation/trigger-action-engine.md), and [ADR-0009](decisions/0009-observe-trigger-action-with-snapshot-and-tui-panel.md).

`Shared module`
:   The shared packages under `shared/` inside the repository's single root Go module `github.com/Anton-beep/my-herdr-plugins`: `configfile`, `atomicfile`, `executil`, `agentorigin`, `agentoutput`, and `telegram`. Herdr retains the repository root in its managed plugin checkout, so plugin builds import these packages directly without vendored copies. See [ADR-0008](decisions/0008-use-one-root-go-module.md) and [Conventions](reference/conventions.md).

`State change sequence`
:   Herdr's `state_change_seq` value for an agent pane, which changes when the agent's status changes. `telegram-notify` captures it on `done` and `blocked` events and compares it after the 5-minute delay so a newer status change does not trigger an early notification. See [Request lifecycle](explanation/request-lifecycle.md).

`Telegram Bot API`
:   The external HTTPS service used by the plugin's `sendMessage` endpoint to deliver notifications to a Telegram chat. See [Domain model](explanation/domain-model.md).

`Terminal snapshot`
:   A cleaned excerpt from `herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text`. `telegram-notify` includes it as `Screen:` for blocked agents and as a fallback when no transcript assistant text is available, keeping at most the last 12 non-empty lines and 600 UTF-16 units after removing TUI borders and blank lines. See [Request lifecycle](explanation/request-lifecycle.md) and [ADR-0013](decisions/0013-include-task-details-in-telegram-notifications.md).

`Trigger`
:   A long-running event source implementing `Name` and `Run` that emits normalized `Event` batches to the trigger-action engine. The Grafana webhook server is the first trigger. See [Trigger Action Engine](explanation/trigger-action-engine.md) and [Trigger Action Reference](reference/trigger-action.md).

`Trigger TUI panel`
:   Read-only Bubble Tea terminal UI opened from the Herdr plugin pane entrypoint `triggers` via `./bin/trigger-action panel`, which requires only `HERDR_PLUGIN_STATE_DIR`. It polls the runtime snapshot every second and on `r`, renders `Triggers`, `Routes`, and `Events` tabs with a persistent service-state header, and exposes no mutating controls: it only displays the snapshot and never triggers actions, edits config, or writes state. See [Trigger Action Reference](reference/trigger-action.md), [Configure Trigger Action](plugins/trigger-action.md), and [ADR-0009](decisions/0009-observe-trigger-action-with-snapshot-and-tui-panel.md).

`Trigger-action engine`
:   The long-lived `serve` process of the `trigger-action` plugin that verifies webhooks, deduplicates firing alerts, routes events, and executes actions in Herdr. It runs in the `herdr-trigger-action-plugin.service` systemd user service started by the Herdr startup hook and exits when the default Herdr socket disappears. See [Trigger Action Engine](explanation/trigger-action-engine.md), [Configure Trigger Action](plugins/trigger-action.md), [Trigger Action Reference](reference/trigger-action.md), and [ADR-0006](decisions/0006-supervise-trigger-action-with-systemd-user-service.md).

`Zensical`
:   The static site generator that builds this documentation from Markdown, `mkdocs.yml`, and `docs/.nav.yml`. It is the maintained successor to Material for MkDocs. See [ADR-0001](decisions/0001-use-zensical-for-documentation.md).
