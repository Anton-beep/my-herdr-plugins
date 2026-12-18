# Herdr Plugins Documentation

Herdr Plugins is a personal monorepo of Herdr plugins that are installed one at a time. Each plugin lives under `plugins/<name>/` with its own manifest, build command, source packages, tests, and README, all within the repository-root Go module. Shared helpers live under `shared/` and are imported directly without duplicated copies. The `telegram-notify` plugin sends a Telegram message when a coding agent has finished unseen work (`done`) or is blocked (`blocked`) and has remained in that status for 5 minutes, including available task, latest-message, and blocked-screen details plus trigger origin and recent output for agents spawned by `trigger-action`. The `trigger-action` plugin receives signed Grafana alert webhooks, spawns coding agents in configured Herdr workspaces with templated prompts, and records agent origin records for `telegram-notify`. This documentation is for the repository owner and contributors who develop, configure, operate, or extend these plugins.

## Quick navigation

| Section | What it covers |
|---------|----------------|
| [Plugins](plugins/index.md) | All plugin information: what each plugin does, how to install it in Herdr, and how to configure it with Ansible Vault variables and rendered config. |
| [Tutorials](tutorials/index.md) | Learning-oriented walkthroughs for getting the project running locally. |
| [How-to guides](how-to/index.md) | Task-oriented instructions for adding plugins and other repository workflows. |
| [Reference](reference/index.md) | Exact environment variables, configuration keys, defaults, and repository conventions. |
| [Explanation](explanation/index.md) | Conceptual background on the domain model and the event-to-notification lifecycle. |
| [Architecture](architecture/index.md) | arc42 architecture documentation and C4 context diagrams. |
| [Decisions](decisions/index.md) | Architecture Decision Records recording significant technical choices. |
| [Runbooks](runbooks/index.md) | Operational procedures for local development and credential rotation. |

## Local docs preview

```bash
uv run --with-requirements docs/requirements.txt zensical serve
```

Open <http://localhost:8000> after the server starts.
