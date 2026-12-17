# Local Development Runbook

This runbook covers starting, stopping, resetting, and verifying the local development environment. The plugins have no daemon to start; local development means building and testing the Go code, checking the Ansible playbook, and optionally serving the documentation site.

## Start

1. Run Go checks from the repository root and build both plugin binaries from their directories:

   ```bash
   go test ./...
   go vet ./...
   cd plugins/telegram-notify
   go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify
   cd ../trigger-action
   go build -trimpath -o bin/trigger-action ./cmd/trigger-action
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

### Shared code changes

All plugins and shared helpers live in the single repository-root Go module. Edit packages under `shared/` directly and run `go test ./...` and `go vet ./...` from the repository root or the affected package directories. No vendor refresh or separate module update is needed, and plugin directories must not contain nested `go.mod` files or copied shared source.

## Stop

- Stop the documentation server with `Ctrl+C` in its terminal.
- The `telegram-notify` binary is short-lived and exits after each event; there is no plugin process to stop.
- Remove local build binaries if desired:

  ```bash
  rm -f plugins/telegram-notify/bin/telegram-notify plugins/trigger-action/bin/trigger-action
  ```

## Reset

Remove local build output and temporary docs build output without touching tracked files, the vault password, or real Herdr configuration:

```bash
rm -f plugins/telegram-notify/bin/telegram-notify plugins/trigger-action/bin/trigger-action
rm -rf site/
```

Remote temporary config directories used for smoke checks are safe to delete with `rm -rf "$tmp"` once their test finishes. Do not delete `ansible/.vault_pass` or modify files in the real Herdr config directory.

## Verify

Run the full local verification set from the repository root:

```bash
go test ./...
go vet ./...
cd plugins/telegram-notify
go test ./...
go vet ./...
go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify
cd ../trigger-action
go test ./...
go vet ./...
go build -trimpath -o bin/trigger-action ./cmd/trigger-action
cd ../../ansible
ansible-playbook --syntax-check playbook.yml
cd ..
uv run --with-requirements docs/requirements.txt zensical build --strict
rm -f plugins/telegram-notify/bin/telegram-notify plugins/trigger-action/bin/trigger-action
rm -rf site/
```

Expected results:

- All repository Go tests pass and `go vet` prints nothing.
- Both plugin test suites pass from their directories, and both binaries build.
- Plugin verification from `plugins/<name>/` works inside a full repository checkout layout, matching Herdr's managed checkout where the repository root and `shared/` are present.
- The Ansible syntax check succeeds.
- The Zensical strict build succeeds; `site/` is created only as local build output and is removed or left uncommitted.

## Safe Ansible verification

Never run the playbook against the real Herdr config directory for testing. Use a temporary config directory and a fake `herdr_bin` as shown in [Configure Telegram Notify Credentials](../how-to/configure-telegram-notify.md#safe-verification-of-playbook-changes).
