# Add a New Plugin

This guide shows you how to add a new self-contained Herdr plugin to the monorepo so Herdr can install it independently from its own subdirectory.

## Steps

1. Create a directory named after the plugin under `plugins/`:

   ```text
   plugins/<name>/
     herdr-plugin.toml
     README.md
     go.mod
     go.sum
     bin/.gitkeep
     cmd/<name>/main.go
     internal/...
     vendor/...            # when importing packages from shared/
   ```

   Use a kebab-case directory name and keep every file the plugin builds or runs inside this directory.

2. Write `herdr-plugin.toml` with the required manifest fields. Use `my-herdr-plugins.<name>` as the plugin `id`, set a `min_herdr_version`, list the supported platforms, and declare build and event commands using paths relative to the plugin root:

   ```toml
   id = "my-herdr-plugins.<name>"
   name = "<Plugin Name>"
   version = "0.1.0"
   min_herdr_version = "0.9.5"
   description = "<What the plugin does>"
   platforms = ["linux", "macos"]

   [[build]]
   command = ["go", "build", "-trimpath", "-o", "bin/<name>", "./cmd/<name>"]

   [[events]]
   on = "<event.name>"
   command = ["./bin/<name>"]
   ```

3. Initialize a Go module from the plugin directory and use the repository's module path convention:

   ```bash
   cd plugins/<name>
   go mod init github.com/Anton-beep/my-herdr-plugins/plugins/<name>
   ```

   The repository prefers the Go standard library; add third-party dependencies only when a task explicitly calls for them.

   If the plugin imports packages from the shared module under `shared/`, add the requirement and local replace directive to its `go.mod`:

   ```go
   require github.com/Anton-beep/my-herdr-plugins/shared v0.0.0

   replace github.com/Anton-beep/my-herdr-plugins/shared => ../../shared
   ```

   Then run `go mod tidy && go mod vendor` from the plugin directory, or run `./scripts/vendor-shared.sh` from the repository root, and commit `vendor/`. The committed vendor tree lets Herdr build from the plugin subdirectory checkout without the parent repository. Existing shared packages are `configfile`, `atomicfile`, and `executil`; after changing them, rerun the script and commit `shared/` with the updated vendor trees.

4. Write the plugin code with a thin `cmd/<name>/main.go` entrypoint and focused packages under `internal/`. Add colocated `_test.go` files for the behavior you implement.

5. Verify the plugin from its directory:

   ```bash
   go test ./...
   go vet ./...
   go build -trimpath -o bin/<name> ./cmd/<name>
   ```

6. Document the plugin. Add a `README.md` inside the plugin directory, add any needed Diátaxis pages under `docs/`, update the relevant `docs/**/index.md` listings and `docs/.nav.yml`, and add new domain terms to `docs/glossary.md`. If the plugin introduces a significant architectural choice, create a new numbered ADR in `docs/decisions/` and update its index.

7. If the plugin needs secrets, add the encrypted variable keys to `ansible/group_vars/all/vault.yml` using `ansible-vault edit`, and add playbook tasks that render config into the directory reported by `{{ herdr_bin }} plugin config-dir <plugin-id>`. Never commit plaintext credentials or rendered config files.

Do not install or link the new plugin in a real Herdr setup unless the operator explicitly asks for it. See [Conventions](../reference/conventions.md) for the full set of repository rules.
