# Telegram Notify

`telegram-notify` is the repository's Telegram notification plugin (`my-herdr-plugins.telegram-notify`, version `0.5.0`). It sends an outbound Telegram `sendMessage` request when an agent reports the `done` status, meaning the agent finished unseen work, or the `blocked` status, meaning it is waiting at a recognized approval or question dialog that needs input, and remains in that status with the same `state_change_seq` after a 5-minute delay. Each notification includes the available task details: project directory, optional agent name, latest user prompt, latest assistant message, and for blocked agents a cleaned terminal excerpt of the approval or question UI. When the agent was spawned by `trigger-action`, the message also includes the triggering alert and, for `done`, the agent's recent terminal output. It targets Herdr `0.9.5+` on Linux and macOS.

## Install in Herdr

Installing a plugin is a manual step.

Prerequisites:

- Herdr `0.9.5` or newer.
- Go `1.27.5` or newer.
- The repository is published at `Anton-beep/my-herdr-plugins`.

```bash
herdr plugin install Anton-beep/my-herdr-plugins/plugins/telegram-notify
```

### Update

After changes are pushed to the repository, update the installed plugin:

```bash
herdr plugin update my-herdr-plugins.telegram-notify
```

New invocations use the updated installation; no Herdr reload is required.

## Configure with Ansible Vault

Credentials are stored encrypted in Ansible Vault and rendered by the playbook into the plugin config directory.

### Ansible Vault variables

The playbook runs from `ansible/` using `ansible/ansible.cfg`. The gitignored `ansible/.vault_pass` file must exist locally with mode `0600`.

| Variable | Source | Required | Description |
|----------|--------|----------|-------------|
| `vault_telegram_bot_token` | `ansible/group_vars/all/vault.yml` (encrypted) | Yes | Telegram bot token. |
| `vault_telegram_chat_id` | `ansible/group_vars/all/vault.yml` (encrypted) | Yes | Telegram chat id, kept as a string so negative group ids work. |

### Ansible variables

Non-secret variables live in `ansible/group_vars/all/vars.yml`.

| Variable | Source | Required | Default | Description |
|----------|--------|----------|---------|-------------|
| `herdr_bin` | `ansible/group_vars/all/vars.yml` | No | `herdr` | Herdr executable used by the playbook. |
| `herdr_agent_origin_dir` | `ansible/group_vars/all/vars.yml` | No | `$XDG_STATE_HOME/my-herdr-plugins/agent-origins` (or `$HOME/.local/state/my-herdr-plugins/agent-origins`) | Shared directory where `trigger-action` writes agent origin records and `telegram-notify` reads them. The playbook creates it with mode `0700`. |

Override `herdr_bin` with `-e herdr_bin=...` for temporary test executables.

### Fill the vault credentials

From the `ansible/` directory:

```bash
cd ansible
ansible-vault edit group_vars/all/vault.yml
```

Set both `vault_telegram_bot_token` and `vault_telegram_chat_id` to non-empty string values.

### Render the plugin config

From `ansible/`:

```bash
ansible-playbook playbook.yml
```

The rendered `config.json` has mode `0600` in a directory with mode `0700`, and the shared `herdr_agent_origin_dir` directory is created with mode `0700`. No Herdr restart is needed after rendering or rotating credentials.

## Runtime config

The plugin reads `<HERDR_PLUGIN_CONFIG_DIR>/config.json` on every event invocation:

```json
{
  "telegram_bot_token": "...",
  "telegram_chat_id": "...",
  "agent_origin_dir": "/home/user/.local/state/my-herdr-plugins/agent-origins"
}
```

`agent_origin_dir` is optional; when empty or absent, origin lookup and output enrichment are disabled and the base finished/blocked message is sent with task details when available. Changes take effect on the next event without restarting Herdr. On `done` and `blocked` events, the plugin reads live agent state through `HERDR_BIN_PATH` (or `herdr` on `PATH`). On `done` events with an origin record, it also reads agent output through `herdr agent read` and sends the trigger and output with the notification; see the [Configuration Reference](../reference/configuration.md) for exact message, output, and error rules.

## Notification content

The first line is `✅ <agent> finished` or `⚠️ <agent> blocked`; the optional second line is `<workspace> · <tab>`. After the final state check, the plugin adds optional `Project:`, `Name:`, `Task:`, `Reply:` (for `done`) or `Last message:` (for `blocked`), and `Screen:` lines, then appends the ADR-0012 `Trigger:` block and, for triggered `done` agents, `Agent output:`. `Task` and `Last message` come from the [agent transcript](../glossary.md) when Herdr reports a pi `path` session; otherwise, and always for blocked agents, the plugin reads a cleaned [terminal snapshot](../glossary.md) through `herdr agent read`. All detail reads are fail-soft and truncated so the complete message stays within Telegram's limit via chunk splitting. See the [Configuration Reference](../reference/configuration.md#message-format) for exact fallbacks and limits, [ADR-0012](../decisions/0012-report-triggered-agent-origin-in-telegram.md) for trigger-origin reporting, and [ADR-0013](../decisions/0013-include-task-details-in-telegram-notifications.md) for the detail decision.

## Related pages

- [Rotate Telegram Credentials](../runbooks/rotate-telegram-credentials.md)
- [Configuration Reference](../reference/configuration.md)
- [Domain Model](../explanation/domain-model.md)
- [Request Lifecycle](../explanation/request-lifecycle.md)
- [ADR-0011: Notify on blocked status](../decisions/0011-notify-on-blocked-status.md)
- [ADR-0012: Report triggered agent origin and output in Telegram](../decisions/0012-report-triggered-agent-origin-in-telegram.md)
- [ADR-0013: Include task and message details in Telegram notifications](../decisions/0013-include-task-details-in-telegram-notifications.md)
- [ADR-0004: Notify on Herdr done status only](../decisions/0004-notify-on-herdr-done-status-only.md)
- [ADR-0010: Delay done notifications by five minutes](../decisions/0010-delay-done-notifications.md)
- [ADR-0005: Manage secrets with Ansible Vault and rendered config](../decisions/0005-manage-secrets-with-ansible-vault.md)
- Plugin source README: `plugins/telegram-notify/README.md`
