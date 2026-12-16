# Herdr Plugins

A personal monorepo of self-contained Herdr plugins. Each plugin lives in its own directory under `plugins/<name>/` with its own Go module, manifest, build command, tests, and README.

Setting up this repository does not install, link, or enable any plugin in your Herdr setup. Installing a plugin is a manual step.

## Plugins

- `telegram-notify` — sends a Telegram message when a coding agent has finished unseen work and remained done for 5 minutes.

After the repository is published, install the plugin with:

```bash
herdr plugin install Anton-beep/my-herdr-plugins/plugins/telegram-notify
```

## Documentation

```bash
uv run --with-requirements docs/requirements.txt zensical serve
```
