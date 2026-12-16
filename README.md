# Herdr Plugins

A personal monorepo of self-contained Herdr plugins. Each plugin lives in its
own directory under `plugins/<name>/` with its own Go module, manifest, build
command, tests, and README.

Setting up this repository does not install, link, or enable any plugin in your
Herdr setup. Installing a plugin is a manual step.

## Plugins

- [`telegram-notify`](plugins/telegram-notify/README.md) — sends a Telegram
  message when a coding agent finishes unseen work.

After the repository is published, install the plugin with:

```bash
herdr plugin install Anton-beep/my-herdr-plugins/plugins/telegram-notify
```

## Configuration

Plugin credentials are stored only in the Ansible Vault-encrypted
`ansible/group_vars/all/vault.yml` and rendered into the plugin's
`config.json` by Ansible.

Run these commands from `ansible/`:

```bash
# Fill vault_telegram_bot_token and vault_telegram_chat_id
ansible-vault edit group_vars/all/vault.yml

# Render the plugin config into Herdr's plugin config directory
ansible-playbook playbook.yml
```

The vault password is kept in the gitignored `ansible/.vault_pass` file. Never
commit it, a plaintext token, or a rendered `config.json`.

## Development

Run Go checks from the plugin directory:

```bash
cd plugins/telegram-notify
go test ./...
go vet ./...
go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify
```

Check the Ansible playbook from `ansible/` without applying it:

```bash
cd ansible
ansible-playbook --syntax-check playbook.yml
```
