# 09 Architecture Decisions

Architecture decisions are recorded as immutable Architecture Decision Records in [docs/decisions/](../../decisions/index.md). Each ADR follows the MADR template and records context, decision drivers, options considered, the decision, and consequences. When a decision is superseded, a new ADR is created and the old ADR's status is updated to `Superseded by ADR-XXXX`. When a new ADR only extends part of an accepted decision, the old ADR's status is updated to `Accepted; extended by ADR-XXXX`.

## Decision log

| ID | Title | Status | Date | Summary |
|----|-------|--------|------|---------|
| [0001](../../decisions/0001-use-zensical-for-documentation.md) | Use Zensical for documentation | Accepted | 2026-12-16 | Build the docs site on Zensical, the maintained successor to Material for MkDocs, reading `mkdocs.yml` and native `awesome-nav`. |
| [0002](../../decisions/0002-adopt-diataxis-and-arc42.md) | Adopt Diátaxis and arc42 structure | Accepted | 2026-12-16 | Organize guides by Diátaxis and architecture by arc42 with MADR ADRs and Mermaid diagrams. |
| [0003](../../decisions/0003-use-go-standard-library-and-per-plugin-modules.md) | Use Go standard library and per-plugin modules | Superseded by [0008](../../decisions/0008-use-one-root-go-module.md) | 2026-12-16 | Each plugin used an independent Go module using only the standard library; replaced by the single root module in ADR-0008. |
| [0004](../../decisions/0004-notify-on-herdr-done-status-only.md) | Notify on Herdr done status only | Superseded by [0010](../../decisions/0010-delay-done-notifications.md) and [0011](../../decisions/0011-notify-on-blocked-status.md) | 2026-12-16 | Trigger on `pane.agent_status_changed`; originally sent only for `done`, later delayed by ADR-0010 and extended to `blocked` by ADR-0011. |
| [0005](../../decisions/0005-manage-secrets-with-ansible-vault.md) | Manage secrets with Ansible Vault and rendered config | Accepted | 2026-12-16 | Store Telegram credentials encrypted and render `config.json` locally via Ansible. |
| [0006](../../decisions/0006-supervise-trigger-action-with-systemd-user-service.md) | Supervise trigger-action with a systemd user service | Accepted | 2026-12-17 | Run the trigger-action engine in a Linux systemd user service started by a Herdr startup hook and stopped by a Herdr socket watchdog. |
| [0007](../../decisions/0007-share-go-code-through-vendored-shared-module.md) | Share Go helpers through a vendored shared module | Superseded by [0008](../../decisions/0008-use-one-root-go-module.md) | 2026-12-17 | Put shared helpers in a root Go module and commit `go mod vendor` copies into each plugin so subdirectory checkouts build standalone; superseded when the full checkout was verified. |
| [0008](../../decisions/0008-use-one-root-go-module.md) | Use one root Go module for plugins and shared helpers | Accepted | 2026-12-17 | Keep separate plugin manifests under one repository-root Go module and import `shared/` packages directly with no duplicated files. |
| [0009](../../decisions/0009-observe-trigger-action-with-snapshot-and-tui-panel.md) | Observe trigger-action with a runtime snapshot and TUI panel | Accepted | 2026-12-17 | Add a read-only `0600` runtime snapshot written by the service, observer-based outcome recording, and a Bubble Tea TUI panel opened from a manifest pane with a limited TUI dependency exception. |
| [0010](../../decisions/0010-delay-done-notifications.md) | Delay done notifications by five minutes | Accepted; extended by [0011](../../decisions/0011-notify-on-blocked-status.md) | 2026-12-17 | Wait 5 minutes in the hook process, recheck `herdr agent get` for unchanged `done` + `state_change_seq`, then send; extended by ADR-0011 to also notify on `blocked`. |
| [0011](../../decisions/0011-notify-on-blocked-status.md) | Notify on blocked status | Accepted | 2026-12-18 | Extend the delayed `done` flow to `blocked`, sending `⚠️ <agent> blocked` only if still blocked with unchanged `state_change_seq` after 5 minutes. |

See the [Architecture Decisions index](../../decisions/index.md) for the full ADR files.
