# Agent Guide

This repository holds personal Herdr plugins. Each plugin is self-contained under
`plugins/<name>/` and can be installed independently by Herdr.

## Layout

- `plugins/<name>/` — one plugin: `go.mod`, `cmd/`, `internal/`, tests,
  `herdr-plugin.toml`, and `README.md`.
- `ansible/` — Ansible Vault-encrypted credentials and the playbook that renders
  plugin configs into Herdr's plugin config directory.
- Root `README.md` and `AGENTS.md` — shared documentation only.

## Development

- Prefer the Go standard library; avoid third-party dependencies unless asked.
- Keep tests colocated with the code they cover, and run `go test ./...` and
  `go vet ./...` from the plugin directory. Verify a build with
  `go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify`.
- Store secrets only in Ansible Vault (`ansible/group_vars/all/vault.yml`,
  edited with `ansible-vault edit`). Never commit `ansible/.vault_pass`,
  plaintext tokens, decrypted vault content, or rendered `config.json` files.
- Run Ansible commands from `ansible/`. Ansible tests and verification must use
  temporary config directories and a fake `herdr_bin`, never the real `herdr`
  binary or the user's real config directory.
- Do not create a remote, push, install or link plugins, or modify the user's
  Herdr configuration unless explicitly asked.

## Adding a plugin

A new plugin needs a `herdr-plugin.toml` manifest with a build command, a
`README.md`, and tests for its behavior. Keep it independently installable from
its own `plugins/<name>/` directory.
