# Decisions

This section contains the Architecture Decision Records (ADRs) for Herdr Plugins. Each ADR is a short, numbered record of one significant decision, following the MADR template. Look here when you need to understand why a technical choice was made or what alternatives were rejected.

ADRs are immutable once accepted. To change a decision, create a new numbered ADR, mark the old one as superseded, and add the new record to the table below. When a new ADR only extends part of an accepted decision, keep the old status accepted and annotate it `Accepted; extended by ADR-XXXX`. Architectural decisions are also indexed from [09 Architecture Decisions](../architecture/arc42/09-architecture-decisions.md).

## ADR index

| ID | Title | Status | Date |
|----|-------|--------|------|
| 0001 | [Use Zensical for documentation](0001-use-zensical-for-documentation.md) | Accepted | 2026-12-16 |
| 0002 | [Adopt Diátaxis and arc42 structure](0002-adopt-diataxis-and-arc42.md) | Accepted | 2026-12-16 |
| 0003 | [Use Go standard library and per-plugin modules](0003-use-go-standard-library-and-per-plugin-modules.md) | Superseded by [0008](0008-use-one-root-go-module.md) | 2026-12-16 |
| 0004 | [Notify on Herdr done status only](0004-notify-on-herdr-done-status-only.md) | Superseded by [0010](0010-delay-done-notifications.md) and [0011](0011-notify-on-blocked-status.md) | 2026-12-16 |
| 0005 | [Manage secrets with Ansible Vault](0005-manage-secrets-with-ansible-vault.md) | Accepted | 2026-12-16 |
| 0006 | [Supervise trigger-action with a systemd user service](0006-supervise-trigger-action-with-systemd-user-service.md) | Accepted | 2026-12-17 |
| 0007 | [Share Go helpers through a vendored shared module](0007-share-go-code-through-vendored-shared-module.md) | Superseded by [0008](0008-use-one-root-go-module.md) | 2026-12-17 |
| 0008 | [Use one root Go module for plugins and shared helpers](0008-use-one-root-go-module.md) | Accepted | 2026-12-17 |
| 0009 | [Observe trigger-action with a runtime snapshot and TUI panel](0009-observe-trigger-action-with-snapshot-and-tui-panel.md) | Accepted | 2026-12-17 |
| 0010 | [Delay done notifications by five minutes](0010-delay-done-notifications.md) | Accepted; extended by [0011](0011-notify-on-blocked-status.md) | 2026-12-17 |
| 0011 | [Notify on blocked status](0011-notify-on-blocked-status.md) | Accepted; extended by [0012](0012-report-triggered-agent-origin-in-telegram.md) and [0013](0013-include-task-details-in-telegram-notifications.md) | 2026-12-18 |
| 0012 | [Report triggered agent origin and output in Telegram](0012-report-triggered-agent-origin-in-telegram.md) | Accepted; extended by [0013](0013-include-task-details-in-telegram-notifications.md) | 2026-12-18 |
| 0013 | [Include task and message details in Telegram notifications](0013-include-task-details-in-telegram-notifications.md) | Accepted | 2026-12-18 |
