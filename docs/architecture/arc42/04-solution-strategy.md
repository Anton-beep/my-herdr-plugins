# 04 Solution Strategy

## Key decisions

| Concern | Strategy | Rationale | Reference |
|---------|----------|-----------|-----------|
| Repository layout | Monorepo with self-contained plugins under `plugins/<name>/`, each with its own Go module, manifest, build command, tests, and README. | Matches Herdr's GitHub subdirectory install model and keeps plugins independently installable. | [ADR-0003](../../decisions/0003-use-go-standard-library-and-per-plugin-modules.md) |
| Language and dependencies | Go standard library only; conventional `cmd/` and `internal/` layout. | Covers config loading, JSON parsing, formatting, and one HTTP POST without third-party supply-chain or version risk. | [ADR-0003](../../decisions/0003-use-go-standard-library-and-per-plugin-modules.md) |
| Notification trigger | Manifest event hook on `pane.agent_status_changed`; binary gates on `agent_status == done`. | Event-driven design avoids polling, daemons, and seen-state tracking, and matches Herdr's unseen-completion semantics. | [ADR-0004](../../decisions/0004-notify-on-herdr-done-status-only.md) |
| Config and secrets | Credentials encrypted in Ansible Vault, rendered by a localhost Ansible playbook to `config.json` with mode `0600` in a `0700` directory. Plugin rereads it each invocation. | Keeps secrets out of version control and away from plaintext env vars; supports rotation without restarting Herdr. | [ADR-0005](../../decisions/0005-manage-secrets-with-ansible-vault.md) |
| Error and token handling | Concise stderr errors prefixed `telegram-notify:`, exit `1` on failures, unwrap `*url.Error`, cap response bodies. | Makes failures visible in Herdr's plugin command log without leaking the bot token. | [Cross-Cutting Concepts](08-crosscutting-concepts.md) |
| Documentation | Docs-as-code with Zensical, Diátaxis page types, arc42 architecture sections, MADR ADRs, and an awesome-nav navigation tree. | Maintained successor to Material for MkDocs; keeps docs versioned, navigable, and structured for agents and humans. | [ADR-0001](../../decisions/0001-use-zensical-for-documentation.md), [ADR-0002](../../decisions/0002-adopt-diataxis-and-arc42.md) |
| Verification | Colocated Go tests plus `go vet` and build; Ansible syntax check and temporary-directory render test with fake `herdr_bin`; Zensical strict build. | Verifies behavior locally without requiring plugin installation or touching real Herdr configuration. | [Quality Requirements](10-quality-requirements.md) |

## Architectural patterns

- **Hexagonal-style separation inside the plugin:** `internal/notify` orchestrates through a `Sender` interface, while `internal/telegram` provides the HTTP implementation and `internal/herdr` owns payload parsing and message formatting. This keeps event gating testable without network calls.
- **Thin entrypoint:** `cmd/telegram-notify/main.go` only reads environment variables, loads config, delegates to `notify.Handle`, and maps errors to stderr and exit status.
- **Declarative manifest:** `herdr-plugin.toml` defines identity, build command, and event hook so Herdr can install and run the plugin without repository-specific knowledge.
- **Local configuration rendering:** Ansible encapsulates secret validation, config directory discovery, and file permissions rather than embedding those concerns in the plugin.

## Technology choices

| Technology | Use |
|------------|-----|
| Go `1.27.5` | Plugin implementation, standard library only. |
| Herdr `0.9.5+` | Plugin runtime, event hooks, plugin config directory CLI. |
| Ansible core `2.22.1` + Ansible Vault | Encrypted credential storage and config rendering. |
| Telegram Bot API | Outbound message delivery via HTTPS `sendMessage`. |
| Zensical + `pymdown-extensions` | Static documentation site generation with Mermaid, admonitions, tabs, and awesome-nav. |
