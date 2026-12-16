# 10 Quality Requirements

## Quality tree

| Quality attribute | Concern | Verification approach |
|-------------------|---------|-----------------------|
| Security | Credentials stay encrypted at rest and absent from version control, logs, and error output. | Manual secret scan (`git grep`/`git status`), code review, and unit tests asserting token redaction and config errors omit secret values. |
| Functional correctness | Notifications fire only for `done` status that remains unchanged and unseen for 5 minutes, with correct agent/location fallbacks. | Colocated tests in `internal/herdr`, `internal/herdrcli`, `internal/notify`, and `cmd/telegram-notify`. |
| Reliability | Invalid configuration or malformed payloads fail clearly before any network call; non-`done` events exit cleanly. | Entrypoint/config/notify tests, HTTP client tests, and manual non-done smoke check. |
| Operability | Errors are readable in Herdr's plugin command log, and credential rotation needs no restart. | Error message checks in tests; playbook render verification; documented rotation runbook. |
| Maintainability | Plugin code is small, standard-library-only, and independently installable; docs and decisions stay current. | `go test ./...`, `go vet ./...`, `go build`, plugin isolation review, and Zensical strict build. |
| Portability | Plugin builds and runs on Linux and macOS as declared in the manifest. | Go standard library only; manifest platform check; local build on development platform (Linux/WSL2). |
| Independence | Plugins install and build from their own directories without repository-root references. | Manifest build command uses relative paths inside plugin root; review of new plugins. |

## Quality scenarios

| ID | Scenario | Expected outcome |
|----|----------|------------------|
| QS-1 | Agent reports `done` with full display name, workspace label, and tab label, and remains `done` with the same `state_change_seq` after 5 minutes. | Handler waits 5 minutes, sees the same done sequence twice, and Telegram receives `✅ <display_agent> finished` on line 1 and `<workspace> · <tab>` on line 2. |
| QS-2 | Agent reports `idle`, `working`, `blocked`, or `unknown`, with malformed context JSON. | Hook exits `0`, makes no agent query or Telegram request, does not wait, and does not parse context. |
| QS-3 | `config.json` is missing or a credential is empty. | Hook exits `1` with a stderr message naming the path or field, makes no network request, and never prints credential values. |
| QS-4 | Telegram returns a non-2xx response or cannot be reached. | Hook exits `1` with status/response detail or underlying transport error; the token-bearing URL is absent from output. |
| QS-5 | Vault credentials are empty when running the playbook. | Playbook fails at the assertion before invoking `herdr plugin config-dir`. |
| QS-6 | Vault credentials are valid and `herdr_bin` points at a temporary fake in a render test. | Temporary directory is created with mode `0700`; `config.json` is written with mode `0600` and the two expected string keys. |
| QS-7 | Credentials change in the vault while Herdr is running. | Re-running the playbook updates `config.json`; the next event uses the new values without restarting Herdr. |
| QS-8 | A plugin is installed from its GitHub subdirectory. | Its build command succeeds from the plugin root alone, with no references outside that directory. |
| QS-9 | `done` event arrives but the live agent state is already `idle` before the wait. | Hook exits `0` after one agent state read, with no wait and no Telegram request. |
| QS-10 | Agent changes to `idle` or a different `state_change_seq` (or disappears) during the 5-minute wait. | Hook exits `0` after the final read with no Telegram request. |
| QS-11 | `herdr agent get` fails with a non-`agent_not_found` error. | Hook exits `1` with a stderr error naming the agent state read, before any Telegram request. |
| QS-12 | `done` event has no `pane_id`. | Hook exits `1` with a stderr error mentioning `pane_id`, before any agent query or wait. |

## Quantitative quality targets

No latency, uptime, or notification-delivery SLOs are formally defined for this personal, best-effort plugin. The notification delay is a fixed 5 minutes, the Telegram HTTP request has a hard 10-second timeout, and error response body reads are capped at 4096 bytes.

!!! warning "TODO"
    Define quantitative availability and latency targets if the plugins move beyond personal use, or if retries/queues are introduced.
