# ADR-0005: Manage secrets with Ansible Vault and rendered config

- **Date:** 2026-12-16
- **Status:** Accepted
- **Deciders:** Repository owner

## Context

The Telegram plugin needs a bot token and chat id to call the Bot API. These credentials must never appear in plaintext in the repository, and the plugin must read them at runtime without the repository hard-coding the user's Herdr config directory. Herdr assigns each plugin a config directory and exposes it through `herdr plugin config-dir <plugin-id>`, and injects that path to hook commands as `HERDR_PLUGIN_CONFIG_DIR`.

The repository already owns a small amount of plugin configuration. It needs a repeatable way to store credentials encrypted and render the plugin's local JSON config file with restrictive permissions.

## Decision Drivers

- No plaintext bot token, chat id, decrypted vault content, or rendered `config.json` in version control.
- Runtime plugin reads a simple config file from the Herdr-assigned config directory.
- Config directory path must come from Herdr rather than being hard-coded.
- Validation fails before touching Herdr if credentials are empty.
- Credential rotation should not require restarting Herdr.
- Verification must not touch the user's real Herdr configuration.

## Options Considered

### Option A: Ansible Vault-encrypted vars rendered by a localhost Ansible playbook

Store `vault_telegram_bot_token` and `vault_telegram_chat_id` in `ansible/group_vars/all/vault.yml` encrypted with Ansible Vault. A localhost playbook asserts non-empty values, runs `herdr plugin config-dir my-herdr-plugins.telegram-notify`, creates the directory with mode `0700`, and renders `config.json` with mode `0600` from a template. The plugin reloads config on every invocation. Pros: secrets encrypted at rest, Herdr owns path discovery, permissions enforced, pluggable verification with fake `herdr_bin`, rotation without restart. Cons: requires Ansible and a local gitignored vault password file.

### Option B: Manually copied `.env` or config file

The user creates `config.json` by hand or copies a template into the plugin config directory. Pros: no Ansible dependency. Cons: manual secret handling prone to mistakes, no validation, no permission enforcement, and no encrypted source of truth in the repository.

### Option C: Plaintext environment variables or Herdr main config

Pass the token and chat id through environment variables or Herdr's main config. Pros: simplest runtime lookup. Cons: values would be plaintext in shell profiles or config files and easier to leak; no encrypted storage or controlled rendering.

## Decision

We choose **Option A** because Ansible Vault keeps credentials encrypted in the repository, the playbook enforces validation and file permissions while asking Herdr for the config directory, and the plugin remains a simple consumer of `$HERDR_PLUGIN_CONFIG_DIR/config.json` that rereads it on every event.

## Consequences

**Positive:**
- Credentials are encrypted at rest and absent from committed files.
- Empty credentials fail the playbook before `herdr plugin config-dir` is invoked.
- Config directory path is discovered through the Herdr CLI and rendered files have strict `0700`/`0600` permissions.
- Credential rotation only requires re-running the playbook; no Herdr restart is needed.
- Playbook tests can use temporary directories and a fake `herdr_bin`.

**Negative / Trade-offs:**
- Contributors need Ansible installed and the local gitignored `ansible/.vault_pass` file to decrypt vault variables.
- Losing the vault password makes the encrypted vault unreadable unless a backup exists.

**Neutral:**
- The committed vault starts with empty placeholder credentials and must be filled with `ansible-vault edit`.
- The plugin contract is a two-key JSON file: `telegram_bot_token` and `telegram_chat_id`.

## References

- <https://docs.ansible.com/ansible/latest/vault_guide/index.html>
- `ansible/playbook.yml`
- `ansible/templates/telegram-notify-config.json.j2`
- [Configure Telegram Notify Credentials](../how-to/configure-telegram-notify.md)
- [Configuration Reference](../reference/configuration.md)
