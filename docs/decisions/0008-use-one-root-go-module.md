# ADR-0008: Use one root Go module for plugins and shared helpers

- **Date:** 2026-12-17
- **Status:** Accepted
- **Deciders:** Repository owner

## Context

ADR-0003 chose per-plugin Go modules with no shared helper package because it assumed Herdr installs a plugin subdirectory as a checkout containing only that subdirectory. ADR-0007 added a root shared module with generated `vendor/` copies inside each plugin to work around that assumed limitation.

Inspecting the actual Herdr 0.9.5 installation on the development machine showed a different layout. Herdr clones the whole repository into `~/.config/herdr/plugins/github-installations/<plugin>-<hash>/<id>/checkout`, records that repository checkout as `managed_path`, and sets `plugin_root` to `.../checkout/plugins/<name>`. Build commands run with `plugin_root` as their working directory, so Go walks upward from `plugins/<name>` and finds a `go.mod` at the repository root. Local `plugin link` paths also point inside the repository where the root exists.

Keeping vendored copies duplicated the shared source files in each plugin and required a refresh script and drift review. The repository owner wants a true single source of truth with no duplicated source files while keeping separate plugin manifests, config directories, state directories, versions, and enable/disable controls.

## Decision Drivers

- Eliminate duplicated source files and generated vendor copies.
- Keep one maintained implementation of shared helpers under `shared/`.
- Keep the two plugins independently listed and installable with separate manifests, ids, config directories, state directories, and enable/disable controls.
- Keep the Go standard library only and avoid remote modules or network downloads at build time.
- Keep plugin manifest build and runtime commands unchanged.

## Options Considered

### Option A: Per-plugin modules with committed vendor copies

The ADR-0007 layout: each plugin has its own `go.mod`, a local `replace` to `shared/`, and a committed `vendor/` tree. Pros: works even if only the plugin directory is present. Cons: copies shared source files into each plugin, requires `scripts/vendor-shared.sh` and drift review.

### Option B: One repository-root Go module with separate plugin directories

A single root `go.mod` declares module `github.com/Anton-beep/my-herdr-plugins`. Both plugin implementations live under `plugins/<name>/` and shared helpers live under `shared/`; import paths are `github.com/Anton-beep/my-herdr-plugins/plugins/<name>/...` and `github.com/Anton-beep/my-herdr-plugins/shared/...`. There are no nested `go.mod` files, no vendor directories, and no copied source. Each plugin keeps its own `herdr-plugin.toml`, `bin/`, `cmd/`, and `internal/` directory. Pros: zero duplicated files, standard Go tooling, separate plugin manifests and controls, unchanged manifest build commands. Cons: relies on Herdr retaining the repository root in its managed checkout; a plugin directory alone cannot be built outside that checkout.

### Option C: One combined root plugin

Add a root `herdr-plugin.toml` and root Go module, declaring both the Telegram event hook and trigger-action startup hook with build commands for both binaries, installed as one plugin from the repository root. Pros: no dependency on parent checkout resolution and no duplicated source. Cons: one plugin id, config directory, state directory, and version; `herdr plugin disable` disables both features; Ansible configuration must merge; per-feature toggles would need new plugin config behavior.

### Option D: Shared source with a sync script copying into plugins

Keep one shared source tree and copy it into each plugin's `internal/shared` with a script. Pros: plugin directories remain standalone. Cons: still duplicates files and requires synchronization.

## Decision

We choose **Option B**. The repository uses one root `go.mod` with module `github.com/Anton-beep/my-herdr-plugins` targeting Go `1.27.5` and the standard library only. Both plugins remain separate Herdr plugins under `plugins/<name>/` with their own manifests, build commands, config directories, state directories, and enable/disable controls, and import shared helpers directly from `shared/`. No nested `go.mod`, `go.sum`, or `vendor/` directory is committed under `plugins/`. Herdr 0.9.5's managed GitHub checkout retains the repository root, so the existing manifest build commands (`go build -trimpath -o bin/<name> ./cmd/<name>`) work from each plugin directory without file copies. This supersedes ADR-0007 and the per-plugin-modules part of ADR-0003; the standard-library-only decision remains in force.

## Consequences

**Positive:**
- Shared helpers have exactly one copy under `shared/`; no vendor duplication or refresh script exists.
- Both plugins keep separate plugin ids, manifests, config directories, state directories, versioning, and enable/disable controls.
- Manifest build commands and runtime commands stay unchanged.
- Existing import paths remain valid because the root module path is the parent of both `plugins/` and `shared/`.
- `go test ./...` and `go vet ./...` work from the repository root and from each plugin directory.

**Negative / Trade-offs:**
- Plugin builds depend on Herdr's managed checkout retaining the repository root. This is verified in Herdr 0.9.5 but would break if a future Herdr version installed only a sparse plugin subdirectory; the fallback is ADR-0007 vendoring or Option C's combined root plugin.
- A plugin directory copied outside the repository cannot build alone, so verification must use a full repository checkout layout.
- All plugins and shared helpers share one module, so root-level `go test ./...` covers everything instead of testing modules independently.

**Neutral:**
- No `go.sum` is needed while the module uses only the standard library.
- Plugin packages remain under `plugins/<name>/internal/...` and shared packages under `shared/...`; behavior and runtime paths are unchanged.

## References

- [ADR-0003: Use Go standard library and per-plugin modules](0003-use-go-standard-library-and-per-plugin-modules.md)
- [ADR-0007: Share Go helpers through a vendored shared module](0007-share-go-code-through-vendored-shared-module.md)
- [Conventions](../reference/conventions.md)
- [Add a New Plugin](../how-to/add-a-plugin.md)
- [Local Development Runbook](../runbooks/local-development.md)
- `go.mod`
- `plugins/telegram-notify/herdr-plugin.toml`
- `plugins/trigger-action/herdr-plugin.toml`
- `shared/`
