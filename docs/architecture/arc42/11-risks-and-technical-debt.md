# 11 Risks and Technical Debt

## Risks

| ID | Risk | Likelihood | Impact | Mitigation / status |
|----|------|------------|--------|---------------------|
| R-1 | Loss of `ansible/.vault_pass` makes the encrypted vault unreadable. | Medium | High | Store the password in a secure personal secret manager outside the repository; never commit it. Open. |
| R-2 | Telegram API outage, rate limit, or network failure loses a notification because there is no retry or queue. | Medium | Medium | Accepted trade-off of the best-effort event-driven design; failure is reported in Herdr's plugin command log. Revisit via a new ADR if needed. |
| R-3 | Live Herdr event delivery is unverified because plugins are not installed or linked in the user's setup. | Medium | Medium | Tests cover payload parsing and entrypoint behavior; perform a manual end-to-end check only after explicit installation request. Open. |
| R-4 | Version drift in Herdr (`0.9.5+`), Go (`1.27.5`), or Ansible core (`2.22.1`) changes manifest, event, or build behavior. | Medium | Medium | Version requirements are declared in the manifest, `go.mod`, and documentation; rerun tests and build on upgrades. Open. |
| R-5 | Secret leakage through future logging or error changes. | Low | High | Existing errors omit credentials and unwrap token-bearing URLs; tests assert redaction; review changes touching config or Telegram client. Open. |
| R-6 | Vault placeholders are empty until configured, so the playbook fails by design. | High (initial) | Low | Playbook fails before calling Herdr with the `ansible-vault edit` instruction. Expected until user fills credentials. |
| R-7 | Personal, single-maintainer repository without CI or remote can accumulate regressions. | Medium | Medium | Local `go test`, `go vet`, build, Ansible syntax/render checks, and Zensical strict build are documented; CI is future work. Open. |
| R-8 | Each `done` event holds a Herdr-managed plugin command process open for 5 minutes, and a server stop or restart during the wait loses the pending notification. | Medium | Medium | Accepted trade-off in ADR-0006; inspect `herdr plugin log list` for delayed entries and avoid relying on notifications during server shutdowns. Open. |
| R-9 | State recheck depends on Herdr's `herdr agent get` output and `state_change_seq`; future Herdr changes could break parsing or sequence comparison. | Low | Medium | `internal/herdrcli` tests pin the response shape and error mapping; re-run tests on Herdr upgrades and update the minimum version if needed. Open. |

## Technical debt

| Item | Description | Rationale / plan |
|------|-------------|------------------|
| Duplicate module boilerplate per plugin | Every plugin repeats `go.mod`, build setup, and test conventions. | Intentional trade-off for independent installability; revisit only if plugin count grows and Herdr's install model permits sharing. |
| No shared Go helper module | Common config or Telegram helpers cannot be shared across plugins yet. | Matches current one-plugin scope; extract only with an ADR if multiple plugins need the same helpers and packaging still works. |
| No CI pipeline | Tests and builds run locally only. | Out of initial scope because no remote exists; add when publishing. |
| No automated live Herdr integration test | Real event hook invocation in Herdr is not automated. | Installation and linking are manual by policy; unit/entrypoint tests cover payload handling. |
| Best-effort delivery | No retries, message queue, or durable state; a pending 5-minute notification is held only in the event-hook process. | Explicit non-goal to avoid delayed/duplicate notifications and keep the plugin small; document residual risks R-2 and R-8. |
| Empty vault placeholders | Committed encrypted vault contains empty placeholder credentials. | Safe default that cannot leak real secrets; requires operator setup via `ansible-vault edit`. |
| Unreleased plugin packaging | No published version tags, changelog, or release process. | Repository is local; add release documentation when publishing. |

!!! warning "TODO"
    Track an explicit owner and review date for each risk if this repository moves to a shared or public team setting.
