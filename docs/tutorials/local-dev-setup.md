# Local Development Setup

In this tutorial you will build and test the `telegram-notify` plugin, check the Ansible playbook syntax, and preview this documentation site. You will not install or link the plugin in Herdr, and you will not touch your real Herdr configuration.

## Before you begin

You need the following tools available in your shell:

- Go 1.27.5 or newer.
- Ansible core 2.22.1 or newer for the playbook syntax check.
- `uv` and Python 3.11 or newer for the documentation preview.

The repository's `ansible/.vault_pass` file must already exist in your local checkout so Ansible can decrypt the vault when needed. It is gitignored and never committed.

## Step 1: Inspect the repository

Open a terminal at the repository root and list the top-level directories:

```bash
ls
```

You should see `plugins/`, `ansible/`, `docs/`, `mkdocs.yml`, `README.md`, and `AGENTS.md`. Each plugin lives under `plugins/<name>/`; the first plugin is `plugins/telegram-notify/`.

## Step 2: Run the plugin tests and vet

Move into the plugin directory and run the Go checks:

```bash
cd plugins/telegram-notify
go test ./...
go vet ./...
```

Both commands should complete with no failures or diagnostics. The tests cover config loading, event parsing and message formatting, delayed notification gating, Herdr agent state/metadata and terminal-screen parsing, trigger-origin/output enrichment, pi transcript tail extraction, fail-soft detail fallbacks, Telegram HTTP errors, message splitting, and the command entrypoint.

## Step 3: Build the plugin binary

Build the same binary that Herdr's manifest build command produces:

```bash
go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify
```

The output is `plugins/telegram-notify/bin/telegram-notify`. The binary is gitignored and is not committed.

## Step 4: Run a safe smoke check

The plugin ignores statuses other than `done` and `blocked`. Verify this with a temporary config directory and an `idle` event; no network request is made and the command exits successfully:

```bash
tmp="$(mktemp -d)"
printf '{"telegram_bot_token":"x","telegram_chat_id":"y"}' > "$tmp/config.json"
HERDR_PLUGIN_CONFIG_DIR="$tmp" \
HERDR_PLUGIN_EVENT_JSON='{"event":"pane.agent_status_changed","data":{"type":"pane.agent_status_changed","agent_status":"idle"}}' \
HERDR_PLUGIN_CONTEXT_JSON='not json' \
./bin/telegram-notify
rm -rf "$tmp"
```

The malformed context is intentional: the plugin only parses `HERDR_PLUGIN_CONTEXT_JSON` after it sees a `done` or `blocked` status, so an `idle` event ignores it.

## Step 5: Check the Ansible playbook syntax

Move to the `ansible/` directory and run a syntax check. This does not render credentials or call Herdr:

```bash
cd ../../ansible
ansible-playbook --syntax-check playbook.yml
cd ..
```

The syntax check should succeed. Rendering the real plugin configuration is a separate task covered in [Telegram Notify](../plugins/telegram-notify.md#configure-with-ansible-vault).

## Step 6: Preview the documentation

From the repository root, start the local Zensical server:

```bash
uv run --with-requirements docs/requirements.txt zensical serve
```

Open <http://localhost:8000> in your browser and browse the sections. Press `Ctrl+C` in the terminal to stop the server.

## Next steps

- Follow [Telegram Notify](../plugins/telegram-notify.md#configure-with-ansible-vault) when you are ready to install the plugin and render real plugin credentials.
- Use the [Local Development Runbook](../runbooks/local-development.md) for start, stop, reset, and verification commands.
- Read the [Configuration Reference](../reference/configuration.md) for all environment variables and config keys.
