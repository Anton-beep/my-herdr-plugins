# Rotate Telegram Credentials

This runbook describes how to rotate the Telegram bot token or chat id for `telegram-notify` and render the updated plugin configuration. No Herdr restart is required because the plugin reads `config.json` on every event invocation.

## Procedure

1. Revoke or replace the old bot token in Telegram's bot management interface as appropriate for the rotation.

2. Open the encrypted vault from the `ansible/` directory:

   ```bash
   cd ansible
   ansible-vault edit group_vars/all/vault.yml
   ```

3. Update `vault_telegram_bot_token` and/or `vault_telegram_chat_id` with the new non-empty values, then save and close the editor.

4. Re-render the plugin config:

   ```bash
   ansible-playbook playbook.yml
   ```

5. Verify the rendered file permissions without printing secrets:

   ```bash
   config_dir="$(herdr plugin config-dir my-herdr-plugins.telegram-notify)"
   stat -c '%a %n' "$config_dir" "$config_dir/config.json"
   ```

   Expect `700` for the directory and `600` for `config.json`.

6. Optionally verify the plugin still ignores non-accepted events (`idle`, `working`, or `unknown`; accepted statuses are `done` and `blocked`) with a temporary config directory and smoke event from the [Local Development Setup](../tutorials/local-dev-setup.md#step-4-run-a-safe-smoke-check).

## Verification checklist

- `ansible-playbook playbook.yml` completes without assertion failures.
- `config.json` exists in the directory printed by `herdr plugin config-dir my-herdr-plugins.telegram-notify`.
- Directory mode is `0700`; `config.json` mode is `0600`.
- No plaintext token, decrypted vault content, or rendered `config.json` appears in `git status`.
- The next real `done` or `blocked` event delivers a Telegram message using the new credentials.

## Rollback

If the new credentials fail, edit `ansible/group_vars/all/vault.yml` again with `ansible-vault edit` to restore the previous non-empty values and re-run `ansible-playbook playbook.yml` from `ansible/`.
