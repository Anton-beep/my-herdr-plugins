# 01 Introduction and Goals

## Purpose

Herdr Plugins is a personal monorepo for plugins that extend the Herdr terminal/agent runtime. Each plugin lives under `plugins/<name>/` with its own manifest and can be installed independently by Herdr from a GitHub subdirectory. All plugin and shared Go packages belong to one repository-root module (`github.com/Anton-beep/my-herdr-plugins`), and cross-plugin helpers live only under `shared/` with no duplicated copies. Herdr clones the whole repository into its managed checkout, so plugin builds resolve the root module directly. The repository also owns the Ansible configuration that stores plugin credentials encrypted and renders local plugin config files, prompt files, and a systemd user unit.

The first plugin, `telegram-notify`, sends a Telegram message when a coding agent finishes unseen work or is blocked and remains in that status for five minutes. Herdr reports those conditions as the `done` and `blocked` agent statuses. The plugin is event-driven: Herdr runs a hook on `pane.agent_status_changed`, and the Go binary decides whether to wait, gathers fail-soft task details from the pi session transcript and a terminal fallback plus trigger origin/recent output for agents spawned by `trigger-action`, and eventually sends a notification containing the task, latest message, blocked screen excerpt, and triggered-agent origin/output when available.

The second plugin, `trigger-action`, receives signed Grafana alert webhooks in a long-lived engine, matches firing alerts against ordered routes, and spawns coding agents in configured Herdr workspaces and working directories with templated prompt files. The engine runs in `herdr-trigger-action-plugin.service`, a systemd user service started and restarted by a Herdr startup hook, and exits when the default Herdr socket disappears. A read-only TUI panel opened from a Herdr plugin pane displays the active triggers, ordered routes, and recent event outcomes from a runtime snapshot written by the service.

The primary audience is the repository owner, who develops and uses the plugins, and future contributors who maintain or extend them.

## Quality goals

| Priority | Quality goal | Motivation |
|----------|--------------|------------|
| 1 | Independent installability | Herdr installs each plugin from its own subdirectory and keeps the repository checkout in its managed installation; one plugin's manifest and configuration stay independent, and shared Go helpers have one source under `shared/`. |
| 2 | Credential and webhook security | Telegram credentials and the Grafana HMAC secret must never appear in plaintext in the repository or in error output, and trigger-action must authenticate webhook requests before parsing them. |
| 3 | At-a-glance operator observability | A read-only trigger-action TUI panel and runtime snapshot show the active triggers, routes, and recent event outcomes without reading `config.json` or journald, while staying useful when the service stops or the snapshot is missing or corrupt. |
| 4 | Simplicity and minimal dependencies | Both plugins use the Go standard library except the approved TUI stack for the trigger-action panel; `telegram-notify` stays a stateless event hook with an in-process wait and live Herdr state recheck, and `trigger-action` keeps its runtime surface minimal with systemd supervision instead of a custom daemon. |
| 5 | Service lifecycle tied to Herdr | The trigger-action engine runs only while the default Herdr session is running: the startup hook starts or restarts it, and a socket watchdog exits it when Herdr disappears. |
| 6 | Testability and verifiability | Behavior is covered by colocated Go tests, and the Ansible playbook can be verified against temporary directories, fake `herdr` and `systemctl` commands, and fake Unix sockets without touching real Herdr configuration or systemd user state. |
| 7 | Clear, maintainable documentation | Features and architecture choices are documented with docs-as-code, Diátaxis, arc42, and ADRs so future changes stay understandable. |

## Stakeholders

| Stakeholder | Interest |
|-------------|-----------|
| Repository owner / plugin user | Wants notifications with task, message, and triggered-agent origin/output details for unseen agent completions and blocked agents, configurable alert-to-agent investigations, at-a-glance visibility into active triggers, routes, and recent outcomes, and easy management of personal plugins, prompts, and credentials. |
| Maintainer / contributor | Needs a clear layout, conventions, tests, and architecture documentation to add or change plugins safely. |
| Herdr runtime | Consumes plugin manifests, runs build commands, event hooks, startup hooks, and plugin panes, supplies plugin environment variables and the default session socket, and answers CLI workspace/tab/agent commands. |
| Grafana | External alerting system that sends signed firing-alert webhooks to the trigger-action engine. |
| systemd --user | Supervises `herdr-trigger-action-plugin.service`, restarts it on failure, and collects its stderr logs in journald. |
| Telegram Bot API | External delivery service for outbound notification messages. |

!!! warning "TODO"
    Formal business metrics, budget constraints, and any additional stakeholders (for example future plugin consumers) are not defined for this personal repository. Add them here if the project grows beyond personal use.
