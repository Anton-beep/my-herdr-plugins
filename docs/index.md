# Herdr Plugins Documentation

Herdr Plugins is a personal monorepo of self-contained Herdr plugins that are installed one at a time. Each plugin lives under `plugins/<name>/` with its own Go module, manifest, build command, tests, README, and committed vendor packages for shared helpers from `shared/`. The first plugin, `telegram-notify`, sends a Telegram message when a coding agent finishes unseen work. This documentation is for the repository owner and contributors who develop, configure, operate, or extend these plugins.

## Quick navigation

| Section | What it covers |
|---------|----------------|
| [Tutorials](tutorials/index.md) | Learning-oriented walkthroughs for getting the project running locally. |
| [How-to guides](how-to/index.md) | Task-oriented instructions for configuring credentials and adding plugins. |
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
