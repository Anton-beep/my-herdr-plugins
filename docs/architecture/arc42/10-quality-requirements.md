# 10 Quality Requirements

## Quality tree

| Quality attribute | Concern | Verification approach |
|-------------------|---------|-----------------------|
| Security | Credentials stay encrypted at rest and absent from version control, logs, and error output. | Manual secret scan (`git grep`/`git status`), code review, and unit tests asserting token redaction and config errors omit secret values. |
| Functional correctness | Notifications fire only for `done` status with correct agent/location fallbacks. | Colocated tests in `internal/herdr`, `internal/notify`, and `cmd/telegram-notify`. |
| Reliability | Invalid configuration or malformed payloads fail clearly before any network call; non-`done` events exit cleanly. | Entrypoint/config/notify tests, HTTP client tests, and manual non-done smoke check. |
| Operability | Errors are readable in Herdr's plugin command log, and credential rotation needs no restart. | Error message checks in tests; playbook render verification; documented rotation runbook. |
| Maintainability | Plugin code is small, standard-library-only, and independently installable; docs and decisions stay current. | `go test ./...`, `go vet ./...`, `go build`, plugin isolation review, and Zensical strict build. |
| Portability | Plugin builds and runs on Linux and macOS as declared in the manifest. | Go standard library only; manifest platform check; local build on development platform (Linux/WSL2). |
| Independence | Plugins install and build from their own directories without repository-root references. | Manifest build command uses relative paths inside plugin root; review of new plugins. |

## Quality scenarios

| ID | Scenario | Expected outcome |
|----|----------|------------------|
| QS-1 | Agent reports `done` with full display name, workspace label, and tab label. | Telegram receives `✅ <display_agent> finished` on line 1 and `<workspace> · <tab>` on line 2. |
| QS-2 | Agent reports `idle`, `working`, `blocked`, or `unknown`, with malformed context JSON. | Hook exits `0`, makes no Telegram request, and does not parse context. |
| QS-3 | `config.json` is missing or a credential is empty. | Hook exits `1` with a stderr message naming the path or field, makes no network request, and never prints credential values. |
| QS-4 | Telegram returns a non-2xx response or cannot be reached. | Hook exits `1` with status/response detail or underlying transport error; the token-bearing URL is absent from output. |
| QS-5 | Vault credentials are empty when running the playbook. | Playbook fails at the assertion before invoking `herdr plugin config-dir`. |
| QS-6 | Vault credentials are valid and `herdr_bin` points at a temporary fake in a render test. | Temporary directory is created with mode `0700`; `config.json` is written with mode `0600` and the two expected string keys. |
| QS-7 | Credentials change in the vault while Herdr is running. | Re-running the playbook updates `config.json`; the next event uses the new values without restarting Herdr. |
| QS-8 | A plugin is installed from its GitHub subdirectory. | Its build command succeeds from the plugin root alone, with no references outside that directory. |

## Quantitative quality targets

No latency, uptime, or notification-delivery SLOs are formally defined for this personal, best-effort plugin. The Telegram HTTP request has a hard 10-second timeout, and error response body reads are capped at 4096 bytes.

!!! warning "TODO"
    Define quantitative availability and latency targets if the plugins move beyond personal use, or if retries/queues are introduced.
