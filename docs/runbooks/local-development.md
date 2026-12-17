# Local Development Runbook

This runbook covers starting, stopping, resetting, and verifying the local development environment. The plugins have no daemon to start; local development means building and testing the Go code, checking the Ansible playbook, and optionally serving the documentation site.

## Start

1. Run shared module and plugin checks and builds from their directories:

   ```bash
   cd shared
   go test ./...
   go vet ./...
   cd ../plugins/telegram-notify
   go test ./...
   go vet ./...
   go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify
   cd ../trigger-action
   go test ./...
   go vet ./...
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

### Shared module changes

After editing code under `shared/`, refresh the committed vendor trees from the repository root:

```bash
./scripts/vendor-shared.sh
```

Run the shared and plugin checks again, then commit `shared/` together with the updated `plugins/*/vendor/` trees. Never run `go mod tidy` or `go mod vendor` inside an installed plugin checkout that does not contain the parent repository's `shared/` directory; build, test, and vet use the committed `vendor/` tree without it.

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
cd shared
go test ./...
go vet ./...
cd ../plugins/telegram-notify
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

- Shared module tests pass and `go vet` prints nothing.
- Both plugin test suites pass, `go vet` prints nothing, and both binaries build.
- A plugin directory copied alone without `shared/` still passes `go test ./...`, `go vet ./...`, and its manifest build command using the committed `vendor/` tree.
- The Ansible syntax check succeeds.
- The Zensical strict build succeeds; `site/` is created only as local build output and is removed or left uncommitted.

## Safe Ansible verification

Never run the playbook against the real Herdr config directory for testing. Use a temporary config directory and a fake `herdr_bin` as shown in [Configure Telegram Notify Credentials](../how-to/configure-telegram-notify.md#safe-verification-of-playbook-changes).
