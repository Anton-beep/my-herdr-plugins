# Herdr Plugins

A personal monorepo of Herdr plugins under `plugins/<name>/`. Each plugin has its own manifest, build command, source packages, tests, README, and config/state identity, while all Go packages share one repository-root module (`github.com/Anton-beep/my-herdr-plugins`). Shared helpers live under `shared/` and are imported directly with no duplicated copies.

Herdr clones the whole repository into its managed plugin checkout and runs each plugin's manifest build command from `plugins/<name>/`, so Go resolves the root `go.mod` and `shared/` packages.

Setting up this repository does not install, link, or enable any plugin in your Herdr setup. Installing a plugin is a manual step.

## Plugins

- `telegram-notify` — sends a Telegram message when a coding agent has finished unseen work (`done`) or is blocked (`blocked`) and has remained in that status for 5 minutes.
- `trigger-action` — receives signed Grafana alert webhooks and spawns coding agents in configured Herdr workspaces with templated prompts.

After the repository is published, install each plugin manually from its subdirectory, for example:

```bash
herdr plugin install Anton-beep/my-herdr-plugins/plugins/telegram-notify
herdr plugin install Anton-beep/my-herdr-plugins/plugins/trigger-action
```

## Documentation

```bash
uv run --with-requirements docs/requirements.txt zensical serve
```
