# 11 Risks and Technical Debt

## Risks

| ID | Risk | Likelihood | Impact | Mitigation / status |
|----|------|------------|--------|---------------------|
| R-1 | Loss of `ansible/.vault_pass` makes the encrypted vault unreadable. | Medium | High | Store the password in a secure personal secret manager outside the repository; never commit it. Open. |
| R-2 | Telegram API outage, rate limit, or network failure loses a notification because there is no retry or queue. | Medium | Medium | Accepted trade-off of the best-effort event-driven design; failure is reported in Herdr's plugin command log. Revisit via a new ADR if needed. |
| R-3 | Live Herdr event delivery and the trigger-action startup-hook/systemd lifecycle are unverified because plugins are not installed or linked in the user's setup. | Medium | Medium | Tests cover payload parsing, entrypoints, coordination, and fakes for Herdr/systemd; perform a manual end-to-end check only after explicit installation request. Open. |
| R-4 | Version drift in Herdr (`0.9.5+`), Go (`1.27.5`), Ansible core (`2.22.1`), or the Grafana Alerting webhook payload and Herdr CLI JSON envelopes changes manifest, event, webhook, or CLI behavior. | Medium | Medium | Version requirements are declared in manifests, `go.mod`, and documentation; fixture tests pin envelope decoding; rerun tests and build on upgrades. Open. |
| R-5 | Secret leakage through future logging or error changes. | Low | High | Existing errors omit credentials and unwrap token-bearing URLs; trigger-action logs omit the HMAC secret, supplied signatures, and rendered prompts; tests assert redaction; review changes touching config, Telegram client, or trigger-action auth/logging. Open. |
| R-6 | Vault placeholders are empty until configured, so the playbook fails by design. | High (initial) | Low | Playbook fails before calling Herdr with the `ansible-vault edit` instruction. Expected until user fills credentials. |
| R-7 | Personal, single-maintainer repository without CI or remote can accumulate regressions. | Medium | Medium | Local `go test`, `go vet`, build, Ansible syntax/render checks, and Zensical strict build are documented; CI is future work. Open. |
| R-8 | A `spawn_agent` failure mid-sequence, including `server_not_running`, leaves a partially created workspace, tab, or agent because there is no rollback. | Medium | Medium | Accepted for this personal plugin; the failed alert records no dedupe entry so Grafana retry can run, HTTP `503` signals retryable Herdr unavailability, and the reference documents that a retry may leave partial resources in place. Open. |
| R-9 | Grafana stops retrying after a failed webhook, or an alert arrives while the service is down. | Medium | Medium | `trigger-action` has no durable replay queue; Grafana retries non-2xx responses and earlier successful alerts stay recorded, but a missed alert is not recovered by the plugin. Accepted trade-off; revisit via ADR if durable replay is needed. |
| R-10 | Corrupt or unreadable `grafana_dedupe.json` prevents `serve` from starting. | Low | Medium | Fatal startup error avoids silently losing suppression and spawning duplicate investigations; state is written atomically with mode `0600`; recover by repairing or removing the state file, accepting possible duplicate spawns for still-firing alerts. Open. |
| R-11 | Webhook secret exposure or unauthenticated access if `listen_addr` is bound beyond loopback or the secret leaks. | Low | High | Default listen address is `127.0.0.1:8787`; HMAC-SHA256 verification happens before parsing with constant-time comparison and optional timestamp skew; secret stays in Vault, rendered config is mode `0600`, and Ansible templates use `no_log`. Open. |
| R-12 | The systemd user unit is installed but never enabled or started by Ansible, so a missing unit or skipped restart leaves no webhook listener. | Medium | Medium | The Herdr startup hook `ensure-service` writes the launcher and runs `systemctl --user restart`; failures return systemctl output capped at 4096 bytes; the how-to documents startup and manual restart; live systemd behavior is verified with fakes only. Open. |
| R-13 | Future Herdr versions install only a sparse plugin subdirectory without the repository root, breaking builds that resolve the root `go.mod`. | Low | High | Verified Herdr 0.9.5 retains the full repository checkout under `managed_path`; pin and verify minimum Herdr versions before upgrading; fallback is vendored copies or a combined root plugin. Open. |

## Technical debt

| Item | Description | Rationale / plan |
|------|-------------|------------------|
| Single root module relies on Herdr checkout layout | Plugin builds from `plugins/<name>/` resolve the repository-root `go.mod`; this depends on Herdr managed installations retaining the full repository checkout (verified in Herdr 0.9.5). | Track as risk R-13; revisit if Herdr changes its installation layout, with vendored copies or a combined root plugin as fallback. |
| No CI pipeline | Tests and builds run locally only. | Out of initial scope because no remote exists; add when publishing. |
| No automated live Herdr/systemd integration test | Real event-hook invocation and trigger-action startup-hook/systemd lifecycle are not automated. | Installation, linking, and enabling are manual by policy; unit, entrypoint, and coordination tests cover internals with fakes. |
| Best-effort delivery | `telegram-notify` has no retries, message queue, or durable state; `trigger-action` has persistent dedupe state but no durable replay queue for missed or failed alerts. | Explicit non-goal to avoid delayed/duplicate notifications and replay complexity; document residual risks R-2 and R-9. |
| No rollback for partial Herdr mutations | `spawn_agent` executes workspace, tab, agent, and prompt steps without rollback; a mid-sequence failure can leave partial resources. | Accepted for the personal plugin; document residual risk R-8; add cleanup only if orphans become burdensome. |
| Empty vault placeholders | Committed encrypted vault contains empty placeholder credentials. | Safe default that cannot leak real secrets; requires operator setup via `ansible-vault edit`. |
| Unreleased plugin packaging | No published version tags, changelog, or release process. | Repository is local; add release documentation when publishing. |

!!! warning "TODO"
    Track an explicit owner and review date for each risk if this repository moves to a shared or public team setting.
