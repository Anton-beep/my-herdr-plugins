# Herdr Plugins

A personal monorepo of self-contained Herdr plugins. Each plugin lives in its own directory under `plugins/<name>/` with its own Go module, manifest, build command, tests, README, and committed `vendor/` packages when it imports the shared module under `shared/`.

Shared Go helpers live in `shared/` as a separate module. Each plugin requires it through a local `replace` directive and commits the packages it uses under `vendor/`, so Herdr can still build a plugin from its subdirectory alone. After changing `shared/`, run `./scripts/vendor-shared.sh` and commit the updated vendor trees with the shared change.

Setting up this repository does not install, link, or enable any plugin in your Herdr setup. Installing a plugin is a manual step.

## Plugins

- `telegram-notify` — sends a Telegram message when a coding agent finishes unseen work.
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
