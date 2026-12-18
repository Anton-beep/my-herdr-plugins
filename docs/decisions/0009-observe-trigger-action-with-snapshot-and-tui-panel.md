# ADR-0009: Observe trigger-action with a runtime snapshot and TUI panel

- **Date:** 2026-12-17
- **Status:** Accepted
- **Deciders:** Repository owner

## Context

The `trigger-action` plugin verifies signed Grafana webhooks, applies ordered routes, deduplicates firing alerts, and spawns agents in Herdr. Operators can only inspect what it is doing by reading `config.json`, the persisted dedupe state, or journald logs. There is no runtime view of the active triggers, the order and params of the routes the running service loaded, which trigger last fired, or what happened to recent events. Config edits also remain invisible until the service restarts, so reading `config.json` does not reliably show active behavior.

Herdr plugin v1 supports only terminal processes for plugin UI. A manifest can declare `[[panes]]` entrypoints that open terminal panes in Herdr, but it cannot add a native sidebar section next to Spaces and Agents, and this repository does not modify Herdr core or the user's keybindings. The repository also follows ADR-0003 and ADR-0008: production packages use the Go standard library inside one root module, and adding third-party modules requires an explicit exception. The approved feature design chose a full TUI library experience for the panel rather than a read-only ANSI screen or a hand-written terminal input loop.

The observability feature must not open a new listener or authentication surface, must remain useful while the service is stopped or its data file is missing or corrupt, must never expose secrets, prompts, or full event payloads, and must stay testable without a real terminal or installed Herdr pane.

## Decision Drivers

- Read-only observability with no new HTTP endpoint, metrics endpoint, log streaming, or authentication surface.
- Keep the panel useful while the service is starting, stopped, or unreachable, and survive missing, corrupt, or unsupported data without crashing the service or panel.
- Keep sensitive data out of runtime state: no Grafana HMAC secret, signature headers, prompt source or rendered text, full event fields, or unbounded errors.
- Herdr plugin v1 offers only terminal panes, so the panel must run as a manifest pane entrypoint without changing Herdr.
- Deterministic testability of snapshot state, event outcomes, and TUI rendering without opening a real TTY or touching real Herdr or systemd state.
- Keep third-party dependencies limited, pinned, and isolated to the panel while keeping core packages and shared helpers on the Go standard library.

## Options Considered

### Live data source: snapshot file vs HTTP status endpoint vs config/log parsing

- **Service-owned runtime snapshot file:** `trigger-action serve` writes `$HERDR_PLUGIN_STATE_DIR/runtime_state.json` atomically with mode `0600` using `shared/atomicfile`; the panel polls it every second and on `r`. Pros: no new listener or auth surface, works while the service stops, reuses the existing atomic state-file pattern, and can show coherent active routes plus bounded runtime outcomes. Cons: a file schema and versioning contract must be maintained, and the panel must handle stale or corrupt files.
- **Read-only HTTP status endpoint:** the service serves runtime status on a local HTTP route for the panel to poll. Pros: structured live response and explicit error status. Cons: adds an exposure and authentication question for observability only, fails when the service is stopped, and duplicates the snapshot data model.
- **Config plus dedupe and log parsing:** the panel reads `config.json`, `grafana_dedupe.json`, and journald logs. Pros: no new runtime file. Cons: does not show which config the running service loaded, cannot attribute action outcomes reliably, and parses unstructured logs.

### Panel surface: Herdr manifest terminal pane vs native sidebar section vs external page

- **Herdr manifest terminal pane:** add one `[[panes]]` entrypoint `id = "triggers"`, `title = "Trigger Action"`, `placement = "overlay"`, `command = ["./bin/trigger-action", "panel"]`. Herdr opens it as a terminal process, and operators can override placement with `herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers --placement split|tab|zoomed|popup|overlay`. Pros: supported by Herdr plugin v1, needs no Herdr changes, reuses the plugin binary, and lives beside the agents. Cons: it is a terminal UI rather than a native widget, and the operator opens it explicitly.
- **Native Herdr sidebar section:** integrate a plugin-owned sidebar item next to Spaces and Agents. Pros: always visible. Cons: Herdr plugin v1 has no plugin-owned sidebar or non-terminal UI API, and implementing it would require changing Herdr core, which is out of scope.
- **External web page or standalone app:** serve or bundle a separate web UI. Pros: rich browser layout. Cons: adds a network listener, browser session, or extra runtime, works poorly inside the Herdr terminal workflow, and expands the auth surface.

### TUI implementation: Bubble Tea v2 stack vs tview/tcell vs hand-written ANSI

- **Bubble Tea v2 + Lip Gloss v2 + Bubbles v2:** use `charm.land/bubbletea/v2 v2.4.1`, `charm.land/lipgloss/v2 v2.1.1`, `charm.land/bubbles/v2 v2.2.2`, their transitive modules, and `github.com/charmbracelet/colorprofile` for profile detection and output. Bubble Tea provides the alternate screen, keyboard input, resize messages, timer commands, and a deterministic Update/View model; Lip Gloss provides borders, spacing, and theme-adaptive color; Bubbles supplies key bindings and help structure. Pros: pure Go, responsive layout, and straightforward headless testing with injected loader, clock, location, and color profile. Cons: adds an approved third-party dependency stack to the root module.
- **tview/tcell:** proven for k9s-style table applications. Pros: mature terminal widget set. Cons: imperative app composition is harder to test headlessly and still adds a third-party dependency stack.
- **Hand-written ANSI and input loop:** implement terminal control directly. Pros: no third-party modules. Cons: raw-mode input, alternate-screen restoration, resize, and signal handling are error-prone to maintain and harder to test.

### History persistence: last-trigger times plus per-run history vs full reset vs persist everything

- **Persist only `last_triggered_at` by trigger `id` and keep recent outcomes per service run:** on startup, read the previous snapshot best-effort and let each current trigger inherit its `last_triggered_at`; rebuild routes, recent events, service timestamps, and heartbeat fresh. Pros: last-fired times stay meaningful across Herdr restarts and handoffs, while recent events always correspond to the active config and routes. Cons: event history resets on restart; missing or corrupt previous state starts fresh with a warning.
- **Full reset on every service start:** never read the previous snapshot. Pros: simplest lifecycle. Cons: last-fired times disappear on every restart or handoff, making the trigger view much less useful.
- **Persist all runtime history:** carry routes and recent events across restarts. Pros: history survives restarts. Cons: persisted routes and events can contradict the newly loaded config and inflate the state file with stale operational data.

## Decision

We choose a **service-owned runtime snapshot file**, a **Herdr manifest terminal pane**, the **Bubble Tea v2, Lip Gloss v2, and Bubbles v2 stack**, and **last-trigger persistence with per-run event history**.

`trigger-action serve` owns `$HERDR_PLUGIN_STATE_DIR/runtime_state.json` with `version` `1`, mode `0600`, written atomically through `shared/atomicfile`. It constructs the snapshot store after config, prompt, router, and dedupe startup validation succeeds, writes the initial snapshot, updates it on trigger activity, event outcomes, and a 5-second heartbeat, and closes the heartbeat on shutdown without requiring a final write. A missing or corrupt previous snapshot logs a warning and starts fresh; each current trigger inherits `last_triggered_at` from the previous snapshot with the same `id`, while routes, recent events, service timestamps, and heartbeat are rebuilt. `recent_events` is a bounded ring buffer of the newest 20 outcomes for the current service run with `outcome` in `duplicate`, `unmatched`, `succeeded`, or `failed`, optional zero-based `route` and `action` only when the event reached a route-selected outcome, and a single-line UTF-8 error of at most 512 bytes. The snapshot stores only non-secret active route match/params and bounded operational metadata; it never contains the Grafana HMAC secret, signature headers, prompt source content, rendered prompt text, full event fields, or unbounded errors. Snapshot write and observer failures are logged and swallowed, and never change webhook status codes, dedupe records, or action results.

The panel opens from the manifest `[[panes]]` entrypoint `triggers` with placement `overlay` and command `["./bin/trigger-action", "panel"]`. The `panel` subcommand requires only `HERDR_PLUGIN_STATE_DIR`, rejects extra arguments, reads `runtime_state.json` every second and on `r`, and never reads `config.json` or writes state. It renders `Triggers`, `Routes`, and `Events` tabs with a persistent header whose service state is based on `now - heartbeat_at <= 15s` (`running`) versus `offline/stale`, plus explicit `snapshot error` handling. It keeps the last valid snapshot visible with an error banner and last-valid age after a later load failure, shows a clear error frame when no valid snapshot has loaded, and exposes no mutating controls.

The engine accepts an optional `Observer` interface, the router exposes the matched zero-based route index in its invocation, and a trigger-handler wrapper records `last_triggered_at` only when a trigger hands a non-empty event batch to the engine. Resolved-only or ignored payloads do not count. A nil observer preserves existing engine behavior; observer failures never alter engine return values, dedupe entries, or action results, and no speculative route/action record is written for events that do not reach an outcome.

The approved TUI stack is a deliberate exception to the standard-library-only rule of ADR-0003 and ADR-0008. The root `go.mod`/`go.sum` record `charm.land/bubbletea/v2 v2.4.1`, `charm.land/lipgloss/v2 v2.1.1`, `charm.land/bubbles/v2 v2.2.2`, their transitive modules, and `github.com/charmbracelet/colorprofile`, using `charm.land/...` module paths rather than the redirecting `github.com/charmbracelet/...` paths for those three modules. Only `internal/panel` and the panel wiring in `cmd/trigger-action` import the TUI stack; all other plugin packages and `shared/` keep using only the Go standard library plus repository packages. No cgo, nested `go.mod`/`go.sum`, or `vendor/` directory is added. The plugin remains Linux-only and no Ansible or Herdr configuration changes are required.

## Consequences

**Positive:**
- Operators get an at-a-glance, keyboard-driven view of active triggers, routes, and recent outcomes without reading `config.json`, dedupe state, or journald.
- Observability adds no network listener, authentication surface, or Herdr core change; the panel is read-only and follows the plugin pane contract.
- The panel stays useful when the service is offline or the snapshot is missing or corrupt: it shows stale/offline status or an explicit error, keeps the last valid view after a later failure, and keeps polling for recovery.
- Snapshot data excludes secrets, prompts, and full event fields, and bounded error text keeps the panel layout and state file safe.
- Direct snapshot access works while the service is stopped, and deterministic injection of loader, clock, location, profile, and window size keeps model/view tests headless.
- Snapshot write or observer failures cannot change webhook responses, dedupe state, or action results; nil observers leave existing engine behavior unchanged.

**Negative / Trade-offs:**
- The panel adds the approved third-party TUI stack to the root module, which brings upstream maintenance, supply-chain, and version-upgrade responsibility in exchange for a maintained interactive TUI.
- The runtime snapshot is a versioned schema contract shared by service and panel; changing fields or semantics requires coordinated updates and version handling.
- Recent event history resets on every service start, and last-fired times are the only trigger state carried across restarts.
- Only panel model/view and CLI/manifest tests cover the TUI; live terminal behavior in an installed Herdr pane is verified manually.
- The panel shows the active routes loaded at service startup, so config edits do not appear until the service restarts.

**Neutral:**
- Snapshot path is `$HERDR_PLUGIN_STATE_DIR/runtime_state.json`; heartbeat interval is 5 seconds, stale threshold is 15 seconds, panel poll interval is 1 second, recent event capacity is 20, and error cap is 512 bytes.
- Manifest pane fields are `id = "triggers"`, `title = "Trigger Action"`, `placement = "overlay"`, and `command = ["./bin/trigger-action", "panel"]`; operators can override placement when opening the pane.
- Optional `schedule` and `next_check` trigger fields are part of version 1 so a future scheduled trigger can populate them without changing the panel; the current Grafana webhook leaves them empty or null.
- The window-size minimum is `50x10`; wide panes show list and detail side by side, narrower panes stack them, and smaller panes show a "pane too small" hint.

## References

- Approved design: `docs/superpowers/specs/2026-12-17-trigger-action-panel-design.md`
- [Trigger Action Reference](../reference/trigger-action.md)
- [Trigger Action Engine](../explanation/trigger-action-engine.md)
- [Configure Trigger Action](../how-to/configure-trigger-action.md)
- [ADR-0003: Use Go standard library and per-plugin modules](0003-use-go-standard-library-and-per-plugin-modules.md)
- [ADR-0006: Supervise trigger-action with a systemd user service](0006-supervise-trigger-action-with-systemd-user-service.md)
- [ADR-0008: Use one root Go module for plugins and shared helpers](0008-use-one-root-go-module.md)
- `plugins/trigger-action/herdr-plugin.toml`
- `plugins/trigger-action/cmd/trigger-action/panel.go`
- `plugins/trigger-action/internal/snapshot/`
- `plugins/trigger-action/internal/panel/`
- `go.mod`
