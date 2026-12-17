# 06 Runtime View

## Scenario 1: Agent finishes unseen work (`done`)

Herdr emits `pane.agent_status_changed` with `data.agent_status` equal to `done`. The event hook runs the compiled plugin, which sends one Telegram message.

```mermaid
sequenceDiagram
    participant H as Herdr runtime
    participant M as main.go
    participant C as internal/config
    participant N as internal/notify
    participant G as internal/herdr
    participant T as internal/telegram
    participant A as Telegram Bot API
    H->>M: Execute ./bin/telegram-notify with env vars
    M->>C: Load($HERDR_PLUGIN_CONFIG_DIR/config.json)
    C-->>M: Trimmed non-empty credentials
    M->>N: Handle(ctx, cfg, eventJSON, contextJSON, client)
    N->>G: ParseEvent(eventJSON)
    G-->>N: Event
    N->>G: ShouldNotify(event)
    G-->>N: true
    N->>G: ParseContext(contextJSON)
    G-->>N: Context
    N->>G: FormatMessage(event, context)
    G-->>N: "✅ <agent> finished" plus optional location line
    N->>T: SendMessage(token, chatID, message)
    T->>A: POST /bot<token>/sendMessage (10s timeout)
    A-->>T: 200 OK
    T-->>N: nil
    N-->>M: true, nil
    M-->>H: Exit 0
```

The message includes a second line only when workspace or tab information is available. Exact fallback rules are in the [Configuration Reference](../../reference/configuration.md).

## Scenario 2: Agent status is not `done`

Herdr invokes the hook for any `pane.agent_status_changed` event, including `working`, `blocked`, `idle`, and `unknown`. The plugin loads config, parses the event, and exits successfully without parsing the context or calling Telegram.

```mermaid
sequenceDiagram
    participant H as Herdr runtime
    participant M as main.go
    participant N as internal/notify
    participant G as internal/herdr
    H->>M: Execute hook with non-done status
    M->>M: Load config.json
    M->>N: Handle(...)
    N->>G: ParseEvent(eventJSON)
    G-->>N: Event
    N->>G: ShouldNotify(event)
    G-->>N: false
    N-->>M: false, nil
    M-->>H: Exit 0; no context parse, no HTTP request
```

An invalid or missing config still fails before this gate, because configuration is loaded first. Malformed context JSON is ignored for non-`done` events.

## Scenario 3: Credentials rendered from Ansible Vault

The operator edits encrypted credentials and runs the playbook from `ansible/`. The playbook validates the credentials before invoking Herdr and writes the rendered JSON config.

```mermaid
sequenceDiagram
    participant O as Operator
    participant V as Ansible Vault vars
    participant P as Ansible playbook
    participant H as herdr CLI
    participant F as Plugin config directory
    O->>V: ansible-vault edit group_vars/all/vault.yml
    O->>P: ansible-playbook playbook.yml
    P->>V: Read/decrypt credentials
    P->>P: Assert both values non-empty
    alt Empty credential
        P-->>O: Fail with ansible-vault edit instruction
    else Valid credentials
        P->>H: herdr plugin config-dir my-herdr-plugins.telegram-notify
        H-->>P: Config directory path
        P->>F: Ensure directory mode 0700
        P->>F: Render config.json mode 0600
        P-->>O: Success
    end
```

## Scenario 4: Herdr startup hook starts the trigger-action service

Herdr runs the startup hook after the default session socket is ready and again after a live handoff. The hook writes the stable launcher and restarts the systemd user unit, which starts `trigger-action serve`.

```mermaid
sequenceDiagram
    participant H as Herdr default session
    participant E as ensure-service
    participant F as State directory
    participant S as systemd --user
    participant L as run-service.sh
    participant A as serve
    H->>E: ./bin/trigger-action ensure-service with plugin env
    E->>E: Require CONFIG_DIR, STATE_DIR, ROOT, BIN_PATH, SOCKET_PATH
    E->>F: Write run-service.sh atomically mode 0700
    E->>S: systemctl --user restart herdr-trigger-action-plugin.service (15s timeout)
    S->>S: Stop previous active unit instance if any
    S->>L: ExecStart launcher
    L->>L: Export captured env vars; omit HERDR_ENV
    L->>A: exec <plugin root>/bin/trigger-action serve
    A->>A: Load config.json, prompt templates, dedupe state
    A->>A: Start Grafana HTTP trigger and watchdog
    S-->>E: Restart command finished
    E-->>H: Exit 0; failure is reported if systemctl fails
    loop Every 5 seconds
        A->>H: Ping over HERDR_SOCKET_PATH (2s timeout)
        H-->>A: pong
    end
```

`ensure-service` performs no existence checks on the unit or service state. If the unit is missing or `systemctl` fails, the hook returns an error and exits `1` with systemctl output capped at 4096 bytes. The unit's `Restart=on-failure` and `RestartSec=2` cause systemd to retry a failed `serve` start, but not a clean exit `0` after Herdr disappears.

## Scenario 5: Grafana webhook to engine to `spawn_agent`

Grafana sends a signed alert webhook. The trigger verifies the signature, parses firing alerts into normalized events, and the engine processes the batch serially before returning an HTTP status.

```mermaid
sequenceDiagram
    participant G as Grafana
    participant T as grafana.Trigger
    participant V as grafana.Verifier
    participant P as grafana.ParseEvents
    participant E as engine.Engine
    participant D as dedupe.Store
    participant R as router.Router
    participant A as spawn_agent
    participant C as herdr.Client
    participant H as Herdr default session
    G->>T: POST webhook_path with signed body
    T->>T: Check path, POST method, 1 MiB body limit
    T->>V: Verify(headers, raw body)
    alt Missing, malformed, stale, or mismatched signature
        V-->>T: error
        T-->>G: 401 unauthorized
    else Signature valid
        V-->>T: nil
        T->>P: ParseEvents(body)
        alt Invalid JSON or firing alert missing fingerprint/startsAt
            P-->>T: error
            T-->>G: 400 bad request
        else No firing alerts
            P-->>T: empty events
            T-->>G: 200 OK
        else Firing alerts
            P-->>T: normalized firing events
            T->>E: HandleEvents(request ctx, events)
            E->>E: Lock engine mutex
            loop Preparation for every event in alert order
                E->>D: Seen(key)
                alt Duplicate key
                    D-->>E: true; refresh timestamp and persist
                    E->>E: Skip event
                else New key
                    D-->>E: false
                    E->>R: Route(event)
                    alt No route matches
                        R-->>E: no invocation
                        E->>E: Log event; no dedupe entry
                    else Route matches
                        R-->>E: Invocation(action, params)
                        E->>A: Prepare(request)
                        A->>A: Render workspace, cwd, agent_kind, agent_name, prompt
                        A->>A: Validate cwd exists and agent name pattern
                        alt Preparation fails
                            A-->>E: error
                            Note over E,T: Preparation error aborts the batch before execution
                            E-->>T: error before any action executes
                            T-->>G: 500 internal server error
                        else Prepared
                            A-->>E: prepared action
                        end
                    end
                end
            end
            loop Execution in alert order, stop at first failure
                E->>E: Derive 90s action context from detached base context
                E->>A: Execute(actionCtx, prepared)
                A->>C: agent list
                C->>H: herdr agent list
                H-->>C: JSON result
                A->>C: workspace list
                C->>H: herdr workspace list
                H-->>C: JSON result
                opt No exact workspace label match
                    A->>C: workspace create --cwd --label --no-focus
                    C->>H: herdr workspace create
                    H-->>C: new workspace id
                end
                A->>C: tab create --workspace --cwd --no-focus
                C->>H: herdr tab create
                H-->>C: root pane id
                A->>C: agent start name --kind --pane
                C->>H: herdr agent start
                A->>C: agent prompt name prompt
                C->>H: herdr agent prompt (single argv, no shell)
                alt Herdr server_not_running
                    C-->>A: ErrServerNotRunning
                    A-->>E: error
                    E-->>T: error
                    T-->>G: 503 service unavailable; no dedupe entry for event
                else Other action failure
                    A-->>E: error
                    E-->>T: error
                    T-->>G: 500 internal server error; no dedupe entry for event
                else Action succeeded
                    A-->>E: nil
                    E->>D: Record(key)
                    D-->>E: persisted
                end
            end
            E->>E: Unlock engine mutex
            E-->>T: nil
            T-->>G: 200 OK
        end
    end
```

The duplicate branch accepts the webhook with `200` and refreshes the dedupe timestamp so an alert that keeps firing and repeating stays suppressed while active. No route matched is also accepted with `200` and records nothing. Preparation failures abort the whole batch before any action runs. Execution failures stop the batch; earlier successful alerts remain recorded in dedupe, while the failed alert and later alerts are retried by Grafana. The HTTP handler waits for the action result even though action contexts derive from the service base context rather than the request context.

## Scenario 6: Watchdog shutdown and error handling

While running, the watchdog pings the default Herdr Unix socket immediately and then every 5 seconds with a 2-second timeout. Four consecutive failures mean the server is gone and initiate graceful shutdown with exit status `0`.

```mermaid
sequenceDiagram
    participant W as service.Watchdog
    participant H as Herdr default session
    participant S as serve
    participant T as grafana.Trigger
    participant A as action context
    loop Until shutdown
        W->>H: Raw ping over HERDR_SOCKET_PATH (2s timeout)
        alt pong received
            H-->>W: result.type = pong
            W->>W: Reset consecutive failure count
        else ping failed
            H--x W: dial/read error or timeout
            W->>W: Increment failure count
        end
    end
    alt Four consecutive failures
        W-->>S: ErrHerdrGone (herdr server unavailable)
        S->>S: Cancel run context
        S->>T: Shut down HTTP server
        T->>T: Stop accepting; drain in-flight handlers up to 15s
        S->>A: Cancel remaining action contexts
        S-->>S: Exit 0
    else SIGTERM or SIGINT
        S->>S: Cancel run context
        S->>T: Shut down HTTP server
        T->>T: Drain in-flight handlers up to 15s
        S->>A: Cancel remaining action contexts
        S-->>S: Exit 0
    else Trigger listen error or unexpected watchdog error
        S->>S: Wrap error and return
        S-->>S: Exit 1; systemd Restart=on-failure retries after 2s
    end
```

## Error paths

| Failure | Where it surfaces | Result |
|---------|-------------------|--------|
| Missing `HERDR_PLUGIN_CONFIG_DIR` | `telegram-notify` `main.go` | stderr `telegram-notify: HERDR_PLUGIN_CONFIG_DIR is not set`, exit `1`. |
| Missing/malformed `config.json` or empty Telegram credential | `telegram-notify` `internal/config` | stderr error naming the path/field, exit `1`, no network call. |
| Malformed event JSON | `telegram-notify` `internal/herdr.ParseEvent` | stderr parse error, exit `1`, no network call. |
| Malformed context JSON on `done` | `telegram-notify` `internal/herdr.ParseContext` | stderr parse error, exit `1`, no network call. |
| Telegram non-2xx response | `telegram-notify` `internal/telegram` | stderr error with HTTP status and capped response body, exit `1`. |
| Telegram transport failure | `telegram-notify` `internal/telegram` | stderr error without the token-bearing URL, exit `1`. |
| Playbook with empty vault values | Ansible assert tasks | Playbook fails before running `herdr plugin config-dir` for the affected plugin. |
| Missing subcommand, unknown subcommand, or extra arguments | `trigger-action` `main.go` | Stderr usage or unknown subcommand error, exit `1`. |
| `ensure-service` missing any required hook variable | `trigger-action` `main.go` | Stderr error naming the missing variable, no launcher written, exit `1`. |
| `ensure-service` launcher write or `systemctl --user restart` failure/timeout | `trigger-action` `internal/service` | Stderr error naming launcher path or unit with systemctl output capped at 4096 bytes, exit `1`. |
| `serve` missing `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, or `HERDR_SOCKET_PATH` | `trigger-action` `main.go` | Stderr error naming the missing variable, exit `1`. |
| Invalid config, unknown action, invalid route params, missing/invalid prompt file, or corrupt dedupe state | `trigger-action` startup wiring | Stderr error wrapping the cause and naming the config, action, prompt, or state path as applicable, exit `1`; systemd retries after 2 seconds. |
| Grafana request wrong path, wrong method, body too large, bad signature, or invalid payload | `trigger-action` `internal/grafana` | `404`, `405` with `Allow: POST`, `413`, `401`, or `400`; no action runs. |
| Action preparation failure for any firing alert in a batch | `trigger-action` `internal/engine` / `spawnagent` | No action in the batch executes; HTTP `500`; no dedupe entries recorded for that batch. |
| Herdr CLI `server_not_running` during action | `trigger-action` `internal/herdr` to `grafana.Trigger` | HTTP `503`; failed alert records no dedupe entry so retry can succeed. |
| Other action or dedupe persistence failure | `trigger-action` engine or action | HTTP `500`; failed alert records no dedupe entry; earlier successful alerts remain recorded. |
| Herdr socket unavailable for 4 consecutive pings (about 20 seconds) | `trigger-action` watchdog to `serve` | HTTP server drains up to 15 seconds, remaining actions canceled, exit `0`; systemd does not restart on success. |
| Trigger listen error or unexpected watchdog error | `trigger-action` `main.go` | Stderr error, exit `1`; systemd retries after 2 seconds. |
