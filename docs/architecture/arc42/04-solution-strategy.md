# 04 Solution Strategy

## Key decisions

| Concern | Strategy | Rationale | Reference |
|---------|----------|-----------|-----------|
| Repository layout | Monorepo with self-contained plugins under `plugins/<name>/`, each with its own Go module, manifest, build command, tests, and README. | Matches Herdr's GitHub subdirectory install model and keeps plugins independently installable. | [ADR-0003](../../decisions/0003-use-go-standard-library-and-per-plugin-modules.md) |
| Language and dependencies | Go standard library only; conventional `cmd/` and `internal/` layout for each plugin. | Covers config loading, JSON parsing, templating, HTTP serving, and subprocess CLI calls without third-party supply-chain or version risk. | [ADR-0003](../../decisions/0003-use-go-standard-library-and-per-plugin-modules.md) |
| `telegram-notify` trigger | Manifest event hook on `pane.agent_status_changed`; binary gates on `agent_status == done`. | Event-driven design avoids polling, daemons, and seen-state tracking for Telegram notifications, and matches Herdr's unseen-completion semantics. | [ADR-0004](../../decisions/0004-notify-on-herdr-done-status-only.md) |
| `trigger-action` trigger | Manifest startup hook `ensure-service` writes a stable launcher and restarts the systemd user service `herdr-trigger-action-plugin.service`, which runs a long-lived HTTP webhook engine; ordered routes map signed Grafana firing alerts to `spawn_agent`. | Inbound webhooks need a listening endpoint; systemd supervises the service, a Herdr socket watchdog exits it cleanly when the default session ends, and persistent dedupe prevents duplicate investigations. | [ADR-0006](../../decisions/0006-supervise-trigger-action-with-systemd-user-service.md), [Trigger Action Reference](../../reference/trigger-action.md) |
| Config and secrets | Telegram credentials and the Grafana webhook HMAC secret are encrypted in Ansible Vault and rendered by a localhost Ansible playbook to `config.json` with mode `0600` in `0700` directories; prompt files are copied with mode `0600`, and the systemd user unit is rendered with mode `0644`. `telegram-notify` rereads its config each invocation; `trigger-action` loads config and prompt templates once at startup. | Keeps secrets out of version control and away from plaintext env vars; supports rotating Telegram credentials without restarting Herdr, while trigger-action config and prompt changes require a service restart. | [ADR-0005](../../decisions/0005-manage-secrets-with-ansible-vault.md), [ADR-0006](../../decisions/0006-supervise-trigger-action-with-systemd-user-service.md) |
| `telegram-notify` error and token handling | Concise stderr errors prefixed `telegram-notify:`, exit `1` on failures, unwrap `*url.Error`, cap response bodies. | Makes failures visible in Herdr's plugin command log without leaking the bot token. | [Cross-Cutting Concepts](08-crosscutting-concepts.md) |
| `trigger-action` HTTP and error handling | Verify HMAC-SHA256 over the raw body before parsing, map outcomes to `400`/`401`/`404`/`405`/`413`/`500`/`503`, log with the `trigger-action: ` prefix without secrets, signatures, or prompts, and exit `0` on clean shutdown or `1` on startup, listen, or unexpected watchdog errors. | Makes failures visible under systemd/journald, preserves Grafana retry semantics (`server_not_running` returns `503` without recording dedupe), and keeps webhook credentials and prompts out of logs. | [Cross-Cutting Concepts](08-crosscutting-concepts.md), [Trigger Action Reference](../../reference/trigger-action.md) |
| Documentation | Docs-as-code with Zensical, Diátaxis page types, arc42 architecture sections, MADR ADRs, and an awesome-nav navigation tree. | Maintained successor to Material for MkDocs; keeps docs versioned, navigable, and structured for agents and humans. | [ADR-0001](../../decisions/0001-use-zensical-for-documentation.md), [ADR-0002](../../decisions/0002-adopt-diataxis-and-arc42.md) |
| Verification | Colocated Go tests plus `go vet` and build for both plugins; Ansible syntax check and temporary-directory render test with fake `herdr` and `systemctl` commands and fake Unix sockets; Zensical strict build. | Verifies behavior locally without requiring plugin installation or touching real Herdr configuration or systemd user state. | [Quality Requirements](10-quality-requirements.md) |

## Architectural patterns

- **Hexagonal-style separation inside `telegram-notify`:** `internal/notify` orchestrates through a `Sender` interface, while `internal/telegram` provides the HTTP implementation and `internal/herdr` owns payload parsing and message formatting. This keeps event gating testable without network calls.
- **Supervised long-lived engine with injected seams in `trigger-action`:** `internal/engine` serializes routing, preparation, and execution over the router, action registry, dedupe store, and Herdr client; `internal/grafana` serves webhooks; `internal/service` writes the launcher and pings the Herdr socket. `cmd/trigger-action/main.go` wires these parts and coordinates shutdown. This keeps Herdr and systemd interactions testable with fakes.
- **Thin entrypoints:** `cmd/telegram-notify/main.go` reads environment variables, loads config, delegates to `notify.Handle`, and maps errors to stderr and exit status; `cmd/trigger-action/main.go` dispatches `serve` and `ensure-service`, wires components, and owns the serve shutdown coordination loop.
- **Declarative manifests:** Each `herdr-plugin.toml` defines identity, build command, platform constraint, and event or startup hooks so Herdr can install and run the plugin without repository-specific knowledge.
- **Prepare before side effect:** `spawn_agent` validates params, renders templates, checks `cwd`, and validates the agent name before any Herdr call, and the engine prepares every alert in a batch before executing any action.
- **Local configuration rendering:** Ansible encapsulates secret validation, config directory discovery, config rendering, prompt copying, systemd unit installation, and file permissions rather than embedding those concerns in the plugin.

## Technology choices

| Technology | Use |
|------------|-----|
| Go `1.27.5` | Both plugin implementations, standard library only. |
| Herdr `0.9.5+` | Plugin runtime, event and startup hooks, plugin config directory CLI, workspace/tab/agent CLI calls, and default-session Unix socket. |
| Ansible core `2.22.1` + Ansible Vault | Encrypted credential storage, config rendering, prompt copying, and systemd user unit installation. |
| systemd `--user` (Linux) | Supervises `herdr-trigger-action-plugin.service`, restarts it on failure, and collects stderr logs in journald. |
| Telegram Bot API | Outbound message delivery via HTTPS `sendMessage`. |
| Zensical + `pymdown-extensions` | Static documentation site generation with Mermaid, admonitions, tabs, and awesome-nav. |
