# 02 Constraints

## Technical constraints

| Constraint | Details |
|------------|---------|
| Herdr platform | Plugin manifests and event hooks target Herdr `0.9.5` or newer. Herdr installs a GitHub subdirectory as the plugin root, runs build commands there, and launches runtime commands from it. |
| Herdr event contract | `pane.agent_status_changed` is the supported event hook. Herdr injects `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_EVENT_JSON`, `HERDR_PLUGIN_CONTEXT_JSON`, and `HERDR_BIN_PATH` into event-hook commands. |
| Plugin config discovery | `herdr plugin config-dir <plugin-id>` prints and creates the plugin config directory; its path is not hard-coded in the playbook. |
| Live agent state | `herdr agent get <pane_id>` returns the agent's `agent_status` and `state_change_seq`, used by the plugin before and after the 5-minute delay. |
| Notification timing | A `done` completion waits 5 minutes and is sent only if the agent is still `done` with the same `state_change_seq`; the delay is fixed in code. |
| Supported platforms | The first plugin manifest declares `platforms = ["linux", "macos"]`; Windows is out of scope for now. |
| Go version and dependencies | Module `github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify` targets Go `1.27.5` and uses only the standard library. |
| Ansible tooling | Ansible core `2.22.1`; commands run from `ansible/`; secrets are encrypted with Ansible Vault; a local vault password lives in gitignored `ansible/.vault_pass`. |
| Development environment | Current development environment is Linux/WSL2. |
| Documentation tooling | Zensical reads `mkdocs.yml` and `docs/.nav.yml`; build output goes to `site/` and is never committed. Python `3.11+` is required and `uv` manages the docs environment. Material for MkDocs reaches end of life on `2027-05-05` and is not used. |

## Organizational constraints

| Constraint | Details |
|------------|---------|
| Repository scope | Personal monorepo; each plugin is self-contained and independently installable. There is no shared Go helper module yet. |
| Manual installation | Installing, linking, or enabling plugins and changing the user's Herdr configuration are manual actions that happen only when explicitly requested. |
| No remote or CI | The repository initially has no GitHub remote, no CI configuration, and no license file. Publishing and GitHub installation are separate future steps. |
| Ansible verification rule | Ansible tests and verification use temporary config directories and a fake `herdr_bin`; they never use the real `herdr` binary or the user's real config directory during development. |
| Git identity | Commits use the repository-configured Git identity; no agent or placeholder identity and no co-author trailers. |

## Legal and security constraints

| Constraint | Details |
|------------|---------|
| Secret handling | Bot tokens, chat ids, decrypted vault content, `ansible/.vault_pass`, and rendered `config.json` files must never be committed. |
| Non-goals | No Telegram polling, command handling, replies, other Bot API methods, retries, message queues, durable state, background daemons, detached workers, or notifications for statuses other than `done`. |
| Token redaction | The Telegram token-bearing request URL must not appear in logs or error output. |
| Message content | Notifications include only the agent label and workspace/tab labels; they do not include source code or prompts. |

!!! warning "TODO"
    License choice, data-retention requirements, and any regulatory constraints have not been decided. Record them here before distributing the plugins beyond personal use.
