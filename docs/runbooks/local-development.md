# Local Development Runbook

This runbook covers starting, stopping, resetting, and verifying the local development environment. The plugin has no daemon to start; local development means building and testing the Go binary, checking the Ansible playbook, and optionally serving the documentation site.

## Start

1. Run plugin checks and build from the plugin directory:

   ```bash
   cd plugins/telegram-notify
   go test ./...
   go vet ./...
   go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify
   ```

2. Check the Ansible playbook syntax from `ansible/`:

   ```bash
   cd ../../ansible
   ansible-playbook --syntax-check playbook.yml
   ```

3. Start the documentation server from the repository root:

   ```bash
   cd ..
   uv run --with-requirements docs/requirements.txt zensical serve
   ```

   The site is served at <http://localhost:8000>. The server runs in the foreground.

## Stop

- Stop the documentation server with `Ctrl+C` in its terminal.
- The plugin binary is short-lived and exits after each event; there is no plugin process to stop.
- Remove the local build binary if desired:

  ```bash
  rm -f plugins/telegram-notify/bin/telegram-notify
  ```

## Reset

Remove local build output and temporary docs build output without touching tracked files, the vault password, or real Herdr configuration:

```bash
rm -f plugins/telegram-notify/bin/telegram-notify
rm -rf site/
```

Remote temporary config directories used for smoke checks are safe to delete with `rm -rf "$tmp"` once their test finishes. Do not delete `ansible/.vault_pass` or modify files in the real Herdr config directory.

## Verify

Run the full local verification set from the repository root:

```bash
cd plugins/telegram-notify
go test ./...
go vet ./...
go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify
cd ../../ansible
ansible-playbook --syntax-check playbook.yml
cd ..
uv run --with-requirements docs/requirements.txt zensical build --strict
rm -rf site/
```

Expected results:

- Go tests pass and `go vet` prints nothing.
- The plugin binary builds at `plugins/telegram-notify/bin/telegram-notify`.
- The Ansible syntax check succeeds.
- The Zensical strict build succeeds; `site/` is created only as local build output and is removed or left uncommitted.

## Safe Ansible verification

Never run the playbook against the real Herdr config directory for testing. Use a temporary config directory and a fake `herdr_bin` as shown in [Configure Telegram Notify Credentials](../how-to/configure-telegram-notify.md#safe-verification-of-playbook-changes).
