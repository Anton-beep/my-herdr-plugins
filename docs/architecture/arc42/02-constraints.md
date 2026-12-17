# 02 Constraints

## Technical constraints

| Constraint | Details |
|------------|---------|
| Herdr platform | Plugin manifests and event hooks target Herdr `0.9.5` or newer. Herdr clones the repository into a managed checkout and sets the plugin root to the manifest subdirectory; build commands run in that plugin directory and can resolve the repository-root `go.mod` and `shared/` packages. |
| Herdr event contract | `telegram-notify` uses the supported `pane.agent_status_changed` event hook. Herdr injects `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_EVENT_JSON`, and `HERDR_PLUGIN_CONTEXT_JSON` into event-hook commands. |
| Herdr startup hook contract | `trigger-action` uses the manifest startup hook `./bin/trigger-action ensure-service`, which receives `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, `HERDR_PLUGIN_ROOT`, `HERDR_BIN_PATH`, and `HERDR_SOCKET_PATH`. Only the default Herdr session and its socket are supported. |
| Plugin config discovery | `herdr plugin config-dir <plugin-id>` prints and creates the plugin config directory; its path is not hard-coded in the playbook. |
| Supported platforms | The `telegram-notify` manifest declares `platforms = ["linux", "macos"]`; `trigger-action` declares `platforms = ["linux"]` because it deploys a systemd user service. Windows is out of scope for now. |
| Go version and dependencies | The single repository-root module `github.com/Anton-beep/my-herdr-plugins` targets Go `1.27.5` and uses only the standard library. Plugin packages live under `.../plugins/<name>/...` and shared helpers under `.../shared/...`; no nested `go.mod`, `go.sum`, or `vendor/` directories are committed. |
| Ansible tooling | Ansible core `2.22.1`; commands run from `ansible/`; secrets are encrypted with Ansible Vault; rendered configs, copied prompts, and the trigger-action systemd user unit are written with explicit modes; a local vault password lives in gitignored `ansible/.vault_pass`. |
| Development environment | Current development environment is Linux/WSL2. |
| Documentation tooling | Zensical reads `mkdocs.yml` and `docs/.nav.yml`; build output goes to `site/` and is never committed. Python `3.11+` is required and `uv` manages the docs environment. Material for MkDocs reaches end of life on `2027-05-05` and is not used. |

## Organizational constraints

| Constraint | Details |
|------------|---------|
| Repository scope | Personal monorepo; each plugin has its own manifest, config/state identity, and build command, while all Go packages share the repository-root module. Cross-plugin helpers live only under `shared/` and are imported directly. |
| Manual installation | Installing, linking, or enabling plugins and changing the user's Herdr configuration are manual actions that happen only when explicitly requested. |
| No remote or CI | The repository initially has no GitHub remote, no CI configuration, and no license file. Publishing and GitHub installation are separate future steps. |
| Ansible verification rule | Ansible tests and verification use temporary config, state, and systemd directories, a fake `herdr_bin` that prints a temporary config directory, a fake `systemctl` command, and fake Unix sockets; they never use the real `herdr` binary, the user's real Herdr configuration, or real systemd user state during development. |
| Git identity | Commits use the repository-configured Git identity; no agent or placeholder identity and no co-author trailers. |

## Legal and security constraints

| Constraint | Details |
|------------|---------|
| Secret handling | Telegram bot tokens and chat ids, the Grafana webhook HMAC secret, decrypted vault content, `ansible/.vault_pass`, and rendered `config.json` files must never be committed. |
| `telegram-notify` non-goals | No Telegram polling, command handling, replies, other Bot API methods, retries, message queues, durable state, or notifications for statuses other than `done`. |
| `trigger-action` non-goals | No Grafana polling, triggers other than signed Grafana webhooks, resolved-alert handling, durable replay queue for missed or failed alerts, named Herdr sessions, or macOS/launchd and Windows support. |
| Token redaction | `telegram-notify`: the Telegram token-bearing request URL must not appear in logs or error output. `trigger-action`: the Grafana HMAC secret, supplied signatures, and rendered prompts must not appear in logs or error output. |
| Message content | `telegram-notify` notifications include only the agent label and workspace/tab labels; they do not include source code or prompts. `trigger-action` renders prompts from event fields and passes them only to Herdr's `agent prompt` argv; rendered prompts are never logged or committed. |

!!! warning "TODO"
    License choice, data-retention requirements, and any regulatory constraints have not been decided. Record them here before distributing the plugins beyond personal use.
