# Glossary

This glossary defines the shared ubiquitous language used across the repository's documentation. See [Explanation](explanation/index.md) for the concepts behind these terms.

`ADR`
:   Architecture Decision Record. A short, numbered, immutable record of one significant decision, its context, options, and consequences. See [Architecture Decisions](decisions/index.md).

`Agent status`
:   The state Herdr reports for a coding agent pane, such as `working`, `blocked`, `idle`, `done`, or `unknown`. Only `done` triggers a notification. See the `Done status` entry below and the [Configuration reference](reference/configuration.md).

`Ansible Vault`
:   Ansible's encryption feature used to store plugin credentials in `ansible/group_vars/all/vault.yml`. Decrypted with the gitignored `ansible/.vault_pass` file. See [Configuration reference](reference/configuration.md).

`arc42`
:   An eleven-section template for describing software architecture. The repository's architecture documentation lives under [arc42](architecture/arc42/01-introduction.md).

`Config directory`
:   The directory Herdr assigns to a plugin and exposes as `HERDR_PLUGIN_CONFIG_DIR`. It contains the rendered `config.json` read on every plugin invocation. See [Configuration reference](reference/configuration.md).

`Diátaxis`
:   A documentation taxonomy with four distinct page types: Tutorial, How-to, Reference, and Explanation. Each page in this repository belongs to exactly one type. See [How-to guides](how-to/index.md), [Reference](reference/index.md), and [Explanation](explanation/index.md).

`Done status`
:   Herdr's `done` agent status, meaning the agent is idle and its completion has not been marked seen. A completion in the actively viewed tab becomes `idle`, so reacting only to `done` avoids notifying while the user is looking at the result. `telegram-notify` waits 5 minutes and notifies only if `done` persists with the same `state_change_seq`. See the [Domain model](explanation/domain-model.md#events-statuses-and-the-meaning-of-done).

`Event hook`
:   A command declared in a plugin manifest and run by Herdr for a specific event. The `telegram-notify` manifest hooks `pane.agent_status_changed` and runs `./bin/telegram-notify`. See [Runtime view](architecture/arc42/06-runtime-view.md).

`Herdr`
:   The terminal/agent runtime that hosts coding agents, loads plugin manifests, injects plugin environment variables, and emits plugin events. See [Context and scope](architecture/arc42/03-context.md).

`Plugin`
:   A self-contained directory under `plugins/<name>/` that Herdr can install independently from the repository, containing a manifest, build command, runtime command, Go module, tests, and README. See [Add a plugin](how-to/add-a-plugin.md).

`Plugin manifest`
:   The `herdr-plugin.toml` file that declares a plugin's identity, version, minimum Herdr version, supported platforms, build command, and event hooks. See [Configuration reference](reference/configuration.md).

`State change sequence`
:   Herdr's `state_change_seq` value for an agent pane, which changes when the agent's status changes. `telegram-notify` captures it on the `done` event and compares it after the 5-minute delay so a newer completion does not trigger an early notification. See [Request lifecycle](explanation/request-lifecycle.md).

`Telegram Bot API`
:   The external HTTPS service used by the plugin's `sendMessage` endpoint to deliver notifications to a Telegram chat. See [Domain model](explanation/domain-model.md).

`Zensical`
:   The static site generator that builds this documentation from Markdown, `mkdocs.yml`, and `docs/.nav.yml`. It is the maintained successor to Material for MkDocs. See [ADR-0001](decisions/0001-use-zensical-for-documentation.md).
