# 09 Architecture Decisions

Architecture decisions are recorded as immutable Architecture Decision Records in [docs/decisions/](../../decisions/index.md). Each ADR follows the MADR template and records context, decision drivers, options considered, the decision, and consequences. When a decision is superseded, a new ADR is created and the old ADR's status is updated to `Superseded by ADR-XXXX`.

## Decision log

| ID | Title | Status | Date | Summary |
|----|-------|--------|------|---------|
| [0001](../../decisions/0001-use-zensical-for-documentation.md) | Use Zensical for documentation | Accepted | 2026-12-16 | Build the docs site on Zensical, the maintained successor to Material for MkDocs, reading `mkdocs.yml` and native `awesome-nav`. |
| [0002](../../decisions/0002-adopt-diataxis-and-arc42.md) | Adopt Diátaxis and arc42 structure | Accepted | 2026-12-16 | Organize guides by Diátaxis and architecture by arc42 with MADR ADRs and Mermaid diagrams. |
| [0003](../../decisions/0003-use-go-standard-library-and-per-plugin-modules.md) | Use Go standard library and per-plugin modules | Accepted | 2026-12-16 | Each plugin is an independent Go module using only the standard library. |
| [0004](../../decisions/0004-notify-on-herdr-done-status-only.md) | Notify on Herdr done status only | Accepted | 2026-12-16 | Trigger on `pane.agent_status_changed` and send only when `data.agent_status` is `done`. |
| [0005](../../decisions/0005-manage-secrets-with-ansible-vault.md) | Manage secrets with Ansible Vault and rendered config | Accepted | 2026-12-16 | Store Telegram credentials encrypted and render `config.json` locally via Ansible. |
| [0006](../../decisions/0006-supervise-trigger-action-with-systemd-user-service.md) | Supervise trigger-action with a systemd user service | Accepted | 2026-12-17 | Run the trigger-action engine in a Linux systemd user service started by a Herdr startup hook and stopped by a Herdr socket watchdog. |

See the [Architecture Decisions index](../../decisions/index.md) for the full ADR files.
