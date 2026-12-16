# 01 Introduction and Goals

## Purpose

Herdr Plugins is a personal monorepo for plugins that extend the Herdr terminal/agent runtime. Each plugin is self-contained under `plugins/<name>/` and can be installed independently by Herdr from a GitHub subdirectory. The repository also owns the Ansible configuration that stores plugin credentials encrypted and renders local plugin config files.

The first plugin, `telegram-notify`, sends a Telegram message when a coding agent finishes unseen work and remains in the `done` status for five minutes. Herdr reports that condition as the `done` agent status. The plugin is event-driven: Herdr runs a hook on `pane.agent_status_changed`, and the Go binary decides whether to wait and eventually send a notification.

The primary audience is the repository owner, who develops and uses the plugins, and future contributors who maintain or extend them.

## Quality goals

| Priority | Quality goal | Motivation |
|----------|--------------|------------|
| 1 | Independent installability | Herdr installs each plugin from its own subdirectory; one plugin's changes must not break another's checkout or build. |
| 2 | Credential security | Telegram credentials must never appear in plaintext in the repository or in error output. |
| 3 | Simplicity and minimal dependencies | The plugin uses the Go standard library, an in-process wait with a live Herdr state recheck, and a small event-driven surface with no daemon, polling, or retry machinery. |
| 4 | Testability and verifiability | Behavior is covered by colocated Go tests, and the Ansible playbook can be verified against temporary directories without touching real Herdr configuration. |
| 5 | Clear, maintainable documentation | Features and architecture choices are documented with docs-as-code, Diátaxis, arc42, and ADRs so future changes stay understandable. |

## Stakeholders

| Stakeholder | Interest |
|-------------|----------|
| Repository owner / plugin user | Wants notifications for unseen agent completions and easy management of personal plugins and credentials. |
| Maintainer / contributor | Needs a clear layout, conventions, tests, and architecture documentation to add or change plugins safely. |
| Herdr runtime | Consumes plugin manifests, runs build and event-hook commands, and supplies plugin environment variables. |
| Telegram Bot API | External delivery service for outbound notification messages. |

!!! warning "TODO"
    Formal business metrics, budget constraints, and any additional stakeholders (for example future plugin consumers) are not defined for this personal repository. Add them here if the project grows beyond personal use.
