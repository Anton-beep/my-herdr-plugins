# Configure Telegram Notify Credentials

This guide shows you how to fill the Telegram credentials in Ansible Vault and render the plugin's `config.json` into Herdr's plugin config directory.

## Prerequisites

- Ansible core 2.22.1 or newer is installed.
- The `herdr` CLI is on your `PATH`, or you can pass a different executable through the `herdr_bin` variable.
- The gitignored `ansible/.vault_pass` file is present locally and matches the password used to encrypt the committed vault file.

## Steps

1. Open the encrypted vault from the `ansible/` directory:

   ```bash
   cd ansible
   ansible-vault edit group_vars/all/vault.yml
   ```

2. Set both `vault_telegram_bot_token` and `vault_telegram_chat_id` to non-empty string values, then save and close the editor. The playbook refuses to render while either value is empty.

3. Render the plugin configuration by running the playbook from the same directory:

   ```bash
   ansible-playbook playbook.yml
   ```

   The playbook asserts that both credentials are present, calls `herdr plugin config-dir my-herdr-plugins.telegram-notify` to locate the config directory, creates it with mode `0700`, and writes `config.json` with mode `0600`.

4. Verify that the rendered file exists and has restrictive permissions without printing its contents:

   ```bash
   config_dir="$(herdr plugin config-dir my-herdr-plugins.telegram-notify)"
   stat -c '%a %n' "$config_dir" "$config_dir/config.json"
   ```

   The directory should report `700` and `config.json` should report `600`.

The plugin reads `$HERDR_PLUGIN_CONFIG_DIR/config.json` on every event invocation, so no plugin restart or Herdr reload is needed after the file changes.

## Safe verification of playbook changes

Do not test playbook changes against your real Herdr configuration. Point `herdr_bin` at a temporary fake executable that prints a temporary directory:

```bash
tmp="$(mktemp -d)"
printf '#!/bin/sh\nprintf "%%s\\n" "%s"\n' "$tmp/config" > "$tmp/herdr"
chmod +x "$tmp/herdr"
ansible-playbook playbook.yml -e herdr_bin="$tmp/herdr" \
  -e vault_telegram_bot_token=test-token \
  -e vault_telegram_chat_id=test-chat
rm -rf "$tmp"
```

See the [Configuration Reference](../reference/configuration.md) for the exact config keys, environment variables, and playbook variables.
