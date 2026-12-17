# ADR-0003: Use Go standard library and per-plugin modules

- **Date:** 2026-12-16
- **Status:** Superseded by [ADR-0007](0007-share-go-code-through-vendored-shared-module.md)
- **Deciders:** Repository owner

## Context

Herdr installs a plugin from a GitHub subdirectory, treating that directory as the plugin root. It runs the manifest's build command in that root and launches runtime commands from it. The repository therefore needs plugins whose build and runtime do not depend on files outside their own directory, while remaining simple to build and test with the available Go 1.27.5 toolchain.

The first plugin needs config loading, JSON parsing, message formatting, and a single outbound HTTP POST. These are all covered by the Go standard library. The repository currently contains one plugin, but it is structured as a monorepo for future independently installable plugins.

## Decision Drivers

- Each plugin must build from its own subdirectory checkout with no references to repository-root files.
- Minimal dependency and supply-chain surface for a personal plugin that handles bot credentials.
- Conventional Go project layout (`cmd/`, `internal/`, colocated tests).
- Little duplication acceptable while plugin count is small.
- Easy verification with `go test ./...`, `go vet ./...`, and a reproducible build command.

## Options Considered

### Option A: Per-plugin Go modules using the standard library

Each plugin has its own `go.mod` under `plugins/<name>/`, a thin `cmd/<name>/main.go`, internal packages, and zero third-party dependencies. Pros: independent installation, no shared-module coupling, small dependency surface, standard tooling (`go test`, `go vet`, `go build`). Cons: repeated module boilerplate per plugin.

### Option B: Root Go module with shared internal packages

One root `go.mod` and a shared `internal/` directory used by all plugin manifests. Pros: shared helpers, less boilerplate. Cons: Herdr's plugin root is the manifest subdirectory, so build commands would depend on parent files and plugins become coupled, breaking independent install/update.

### Option C: Per-plugin Go modules with third-party libraries

Use third-party libraries for config parsing, HTTP clients, or Telegram integration. Pros: potentially less custom code. Cons: adds dependency management and supply-chain risk for a small feature set already covered by the standard library; requires explicit request under repository conventions.

## Decision

We choose **Option A** because it guarantees that each plugin builds and runs as a self-contained Herdr checkout, keeps the dependency surface to the Go standard library, and costs only modest module boilerplate.

## Consequences

**Positive:**
- Herdr can install and build any plugin from its own subdirectory without repository-root files.
- No third-party Go dependencies or module download requirements for builds.
- Behavior is straightforward to test with standard Go tooling.
- Plugins can evolve and release independently.

**Negative / Trade-offs:**
- `go.mod` and build configuration are duplicated in every plugin.
- Helpers such as config loading or Telegram clients cannot be shared across plugins yet.
- Choosing third-party dependencies in the future requires an explicit decision and likely a new ADR.

**Neutral:**
- Module paths follow `github.com/Anton-beep/my-herdr-plugins/plugins/<name>`; no remote needs to exist for local builds.
- Built binaries go to each plugin's gitignored `bin/` directory.

## References

- <https://go.dev/doc/modules/layout>
- `plugins/telegram-notify/go.mod`
- [Add a New Plugin](../how-to/add-a-plugin.md)
- [Conventions](../reference/conventions.md)
