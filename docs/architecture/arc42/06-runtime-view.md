# 06 Runtime View

## Scenario 1: Agent finishes unseen work (`done`) or is blocked (`blocked`) and remains in that status

Herdr emits `pane.agent_status_changed` with `data.agent_status` equal to `done` or `blocked`. The event hook runs the compiled plugin, which checks live agent state, waits 5 minutes, rechecks state, gathers fail-soft task/message/screen details from the pi transcript and terminal fallback, optionally enriches the message with the pane's shared origin record and recent agent output, and sends one or more Telegram message chunks only if the same status is still unchanged. The message first line is `✅ <agent> finished` for `done` or `⚠️ <agent> blocked` for `blocked`.

```mermaid
sequenceDiagram
    participant H as Herdr runtime
    participant M as main.go
    participant C as internal/config
    participant N as internal/notify
    participant R as internal/herdrcli
    participant F as Pi session JSONL
    participant O as shared/agentorigin
    participant U as shared/agentoutput
    participant T as shared/telegram
    participant A as Telegram Bot API
    H->>M: Execute ./bin/telegram-notify with env vars
    M->>C: Load($HERDR_PLUGIN_CONFIG_DIR/config.json)
    C-->>M: Trimmed non-empty credentials
    M->>N: Handler.Handle(ctx, cfg, eventJSON, contextJSON)
    N->>N: ParseEvent, ShouldNotify -> true
    N->>N: Require pane_id, ParseContext
    N->>R: AgentState(ctx, pane_id)
    R->>H: herdr agent get <pane_id>
    H-->>R: agent_status done or blocked, state_change_seq 7
    R-->>N: AgentState{Status: done or blocked, StateChangeSeq: 7}
    N->>N: Sleep 5 minutes
    N->>R: AgentState(ctx, pane_id)
    R->>H: herdr agent get <pane_id>
    H-->>R: agent_status done or blocked, state_change_seq 7
    R-->>N: AgentState{Status: done or blocked, StateChangeSeq: 7, Cwd, Name, Session}
    N->>N: Status still matches event status and state_change_seq unchanged
    N->>F: Read transcript tail when agent_session.kind is path
    F-->>N: Task and Last message or error (ignored)
    alt Status is blocked or no transcript assistant text
        N->>R: AgentScreen(ctx, pane_id)
        R->>H: herdr agent read <pane_id> --source recent-unwrapped --lines 80 --format text
        H-->>R: recent terminal text
        R-->>N: screen or error (ignored)
    end
    N->>N: Build base message with optional details and UTF-16 limits
    N->>O: Get(pane_id) when agent_origin_dir is configured
    O-->>N: Origin or absent/error
    N->>U: Read(pane_id, 200) when origin found and status is done
    U->>H: herdr agent read <pane_id> --source recent-unwrapped --lines 200 --format text
    H-->>U: Recent terminal output
    U-->>N: Output or error
    N->>N: Enrich message with trigger/output and split into chunks
    N->>T: SendMessage(token, chatID, chunk)
    T->>A: POST /bot<token>/sendMessage (10s timeout)
    A-->>T: 200 OK
    T-->>N: nil
    N->>O: Delete(pane_id) after successful done send
    N-->>M: true, nil
    M-->>H: Exit 0
```

If the initial read returns a status that differs from the event status or `agent_not_found`, the plugin skips the wait and exits `0`. If the second read returns a status that differs from the event status, `agent_not_found`, or a different `state_change_seq`, the plugin exits `0` without gathering details, looking up origins, or calling Telegram. The message includes a second line only when workspace or tab information is available, followed by optional `Project:`, `Name:`, `Task:`, `Reply:` or `Last message:`, and `Screen:` lines; exact fallback rules and UTF-16 truncation limits are in the [Configuration Reference](../../reference/configuration.md#message-format) and [Agent detail sources](../../reference/configuration.md#agent-detail-sources). Transcript and terminal detail read failures are ignored, so the base notification is still sent. With `agent_origin_dir` configured, a found origin appends the trigger block and, for `done`, the trimmed `herdr agent read` output; `blocked` keeps the origin, and origin lookup, output-read, or delete failures are logged and fall back to the base or trigger-only message. Long messages are sent as multiple `SendMessage` calls, each at most 4096 UTF-16 code units.

## Scenario 2: Agent status is neither `done` nor `blocked`

Herdr invokes the hook for any `pane.agent_status_changed` event, including `working`, `idle`, and `unknown`, as well as any other non-accepted status. The plugin loads config, parses the event, and exits successfully without parsing context, querying Herdr agent state, waiting, or calling Telegram.

```mermaid
sequenceDiagram
    participant H as Herdr runtime
    participant M as main.go
    participant N as internal/notify
    participant G as internal/herdr
    H->>M: Execute hook with non-accepted status
    M->>M: Load config.json
    M->>N: Handler.Handle(...)
    N->>G: ParseEvent(eventJSON)
    G-->>N: Event
    N->>G: ShouldNotify(event)
    G-->>N: false
    N-->>M: false, nil
    M-->>H: Exit 0; no context parse, agent query, wait, or HTTP request
```

An invalid or missing config still fails before this gate, because configuration is loaded first. Malformed context JSON is ignored for non-accepted events.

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
    participant N as snapshot.Store
    H->>E: ./bin/trigger-action ensure-service with plugin env
    E->>E: Require CONFIG_DIR, STATE_DIR, ROOT, BIN_PATH, SOCKET_PATH
    E->>F: Write run-service.sh atomically mode 0700
    E->>S: systemctl --user restart herdr-trigger-action-plugin.service (15s timeout)
    S->>S: Stop previous active unit instance if any
    S->>L: ExecStart launcher
    L->>L: Export captured env vars; omit HERDR_ENV
    L->>A: exec <plugin root>/bin/trigger-action serve
    A->>A: Load config.json, prompt templates, validate routes, open dedupe state
    A->>N: snapshot.Open(runtime_state.json path, trigger descriptor, routes)
    N->>F: Read previous runtime_state.json best-effort
    alt Previous snapshot valid
        N->>N: Inherit last_triggered_at by trigger id; reset routes, recent events, timestamps
    else Missing or corrupt previous snapshot
        N-->>A: Log warning; continue with fresh snapshot
    end
    N->>F: Write runtime_state.json atomically mode 0600
    A->>N: Start heartbeat goroutine
    A->>A: Start Grafana HTTP trigger and watchdog
    S-->>E: Restart command finished
    E-->>H: Exit 0; failure is reported if systemctl fails
    loop Every 5 seconds
        N->>F: Update heartbeat_at and rewrite runtime_state.json
    end
    loop Every 5 seconds
        A->>H: Ping over HERDR_SOCKET_PATH (2s timeout)
        H-->>A: pong
    end
```

`ensure-service` performs no existence checks on the unit or service state. If the unit is missing or `systemctl` fails, the hook returns an error and exits `1` with systemctl output capped at 4096 bytes. The unit's `Restart=on-failure` and `RestartSec=2` cause systemd to retry a failed `serve` start, but not a clean exit `0` after Herdr disappears.

The snapshot store is constructed after config, prompt, router, and dedupe validation succeeds; a missing or corrupt previous snapshot only logs a warning and starts fresh. Startup writes the initial snapshot, and later writes occur on trigger activity, event outcomes, and every 5-second heartbeat. During shutdown `serve` closes the heartbeat goroutine without requiring a final snapshot write, because the panel infers staleness from heartbeat age. Snapshot write failures are logged and swallowed, leaving the in-memory snapshot authoritative for later retries.

## Scenario 5: Grafana webhook to engine to `spawn_agent`

Grafana sends a signed alert webhook. The trigger verifies the signature, parses firing alerts into normalized events, and the engine processes the batch serially before returning an HTTP status. For a route selecting the no-op `ignore` action, preparation and execution return without side effects, the dedupe key is still recorded, and no Herdr CLI calls occur.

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

The trigger handler wrapper records `last_triggered_at` when the trigger hands a non-empty firing batch to the engine; resolved-only or ignored payloads do not set it. Observer callbacks record each event outcome with route/action attribution where the event reached a route selection, but observer and snapshot write failures are logged and swallowed so they never change HTTP status codes, dedupe entries, or action results; see Scenario 6.

## Scenario 6: Trigger activity and event outcomes through the observer

The service wraps the engine handler with `snapshot.Store.Handler`, so a non-empty event batch updates the trigger's `last_triggered_at` before the engine runs and each observed event outcome appends to the bounded recent-event ring. A nil observer disables callbacks without changing engine behavior.

```mermaid
sequenceDiagram
    participant T as Grafana trigger
    participant W as Store.Handler wrapper
    participant P as snapshot.Store
    participant E as engine.Engine
    participant D as dedupe.Store
    participant R as router.Router
    participant A as Action
    T->>W: handle(ctx, events)
    alt Empty batch
        W->>E: HandleEvents(ctx, events)
    else Non-empty batch
        W->>P: RecordTriggerActivity(triggerID)
        P->>P: Set last_triggered_at, persist; log and retain in memory on write failure
        W->>E: HandleEvents(ctx with trigger ID, events)
    end
    loop For each event in batch
        E->>D: Seen(key)
        alt Duplicate (stored or earlier in batch)
            E->>P: ObserveEvent(outcome=duplicate, no route/action)
            P->>P: Append recent event, trim to newest 20, persist
        else Dedupe check fails before routing
            E->>P: ObserveEvent(outcome=failed, error, no route/action)
            P->>P: Append recent event, trim to newest 20, persist
            E-->>W: error; later events not observed
        else No route matches
            E->>P: ObserveEvent(outcome=unmatched, no route/action)
            P->>P: Append recent event, trim to newest 20, persist
        else Route matches
            E->>R: Route(event) returns Invocation(RouteIndex, Action, Params)
            E->>A: Prepare(request)
            alt Preparation or missing action fails
                E->>P: ObserveEvent(outcome=failed, route index, action, error)
                E-->>W: error; no speculative records for prepared-but-unexecuted events
            else Prepared
                Note over E: All events prepared before any execution
            end
        end
    end
    loop For each prepared action in order
        E->>A: Execute(actionCtx, prepared)
        alt Execution or dedupe Record fails
            E->>P: ObserveEvent(outcome=failed, route index, action, error)
            E-->>W: error; stop batch
        else Succeeded
            E->>D: Record(key)
            E->>P: ObserveEvent(outcome=succeeded, route index, action)
            P->>P: Append recent event, trim to newest 20, persist
        end
    end
```

Observer/store failures are logged and swallowed by the engine; engine return values, dedupe entries, and action results do not change. Events that never reach an outcome are not recorded with speculative route or action data. The wrapper attaches the trigger ID to the engine context so duplicate and unmatched outcomes attribute to the active trigger instead of falling back to the event source.

## Scenario 7: Watchdog shutdown and error handling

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

## Scenario 8: Trigger TUI panel polling, refresh, staleness, and error after valid

`trigger-action panel` validates `HERDR_PLUGIN_STATE_DIR`, constructs the model with the snapshot file reader, detects the color profile and dark background, and runs the Bubble Tea program on the alternate screen. The model polls every second and on `r`; it derives `running` when `now - heartbeat_at <= 15s`, `offline/stale` after that, and `snapshot error` when no valid snapshot is loaded or the latest load failed.

```mermaid
sequenceDiagram
    participant U as Operator
    participant M as panel.Model
    participant R as snapshot.ReadFile
    participant F as runtime_state.json
    U->>M: Open triggers pane / trigger-action panel
    M->>R: ReadFile(path)
    alt Valid version 1 snapshot
        R-->>M: Snapshot
        M->>M: Store snapshot, lastValidAt; clear loadErr; render tabs
    else Missing or invalid snapshot (first load)
        R-->>M: error
        M->>M: Render no-snapshot or snapshot-error frame with path
    end
    loop Every 1 second and on r
        M->>R: ReadFile(path)
        alt Valid snapshot
            R-->>M: Snapshot
            M->>M: Update snapshot and lastValidAt; clear banner
            M->>M: Header running if heartbeat age <= 15s, else offline/stale
        else Error after a valid snapshot
            R-->>M: error (missing, corrupt, or unsupported version)
            M->>M: Retain last snapshot; set loadErr; show banner with last valid age; keep polling
        else Error with no valid snapshot
            R-->>M: error
            M->>M: Keep explicit error frame; keep polling
        end
    end
    U->>M: q / Ctrl+C (or SIGINT/SIGTERM)
    M-->>U: Restore terminal, exit 0
```

The panel never writes the snapshot or reads `config.json`; it only displays what the running service last wrote. A valid load after an error clears the banner, and a stale heartbeat keeps the last snapshot visible with an `offline/stale` badge. Errors are wrapped and capped at 512 bytes for display.

## Error paths

| Failure | Where it surfaces | Result |
|---------|-------------------|--------|
| Missing `HERDR_PLUGIN_CONFIG_DIR` | `telegram-notify` `main.go` | stderr `telegram-notify: HERDR_PLUGIN_CONFIG_DIR is not set`, exit `1`. |
| Missing/malformed `config.json`, empty Telegram credential, or non-absolute `agent_origin_dir` | `telegram-notify` `internal/config` | stderr error naming the path/field, exit `1`, no network call. |
| Malformed event JSON | `telegram-notify` `internal/herdr.ParseEvent` | stderr parse error, exit `1`, no network call. |
| Missing `pane_id` on `done` or `blocked` | `telegram-notify` `internal/notify.Handle` | stderr error mentioning `pane_id`, exit `1`, no state query or network call. |
| Malformed context JSON on `done` or `blocked` | `telegram-notify` `internal/herdr.ParseContext` | stderr parse error, exit `1`, no state query or network call. |
| `done` or `blocked` event skipped (live status differs, changed, superseded, or agent not found) | `telegram-notify` `internal/notify.Handle` | exit `0` with no output and no Telegram request. |
| Herdr agent state query failure | `telegram-notify` `internal/herdrcli` | stderr error naming `herdr agent get`, exit `1`, no Telegram request. |
| Transcript or terminal screen detail read failure | `telegram-notify` `internal/notify` | Detail lines omitted; the base notification still sends and exits `0` when Telegram succeeds. |
| Telegram non-2xx response | `telegram-notify` `shared/telegram` | stderr error with HTTP status and capped response body, exit `1`. |
| Telegram transport failure | `telegram-notify` `shared/telegram` | stderr error without the token-bearing URL, exit `1`. |
| Origin lookup, `herdr agent read`, or origin delete failure | `telegram-notify` `internal/notify`, `shared/agentorigin`, `shared/agentoutput` | Warning on stderr prefixed `telegram-notify: `; notification still sends with fallback content and exits `0` unless Telegram also fails. |
| Playbook with empty vault values | Ansible assert tasks | Playbook fails before running `herdr plugin config-dir` for the affected plugin. |
| Missing subcommand, unknown subcommand, or extra arguments | `trigger-action` `main.go` | Stderr usage or unknown subcommand error, exit `1`. |
| `ensure-service` missing any required hook variable | `trigger-action` `main.go` | Stderr error naming the missing variable, no launcher written, exit `1`. |
| `ensure-service` launcher write or `systemctl --user restart` failure/timeout | `trigger-action` `internal/service` | Stderr error naming launcher path or unit with systemctl output capped at 4096 bytes, exit `1`. |
| `serve` missing `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`, or `HERDR_SOCKET_PATH` | `trigger-action` `main.go` | Stderr error naming the missing variable, exit `1`. |
| Invalid config, unknown action, invalid route params, missing/invalid prompt file, or corrupt dedupe state | `trigger-action` startup wiring | Stderr error wrapping the cause and naming the config, action, prompt, or state path as applicable, exit `1`; systemd retries after 2 seconds. |
| Grafana request wrong path, wrong method, body too large, bad signature, or invalid payload | `trigger-action` `internal/grafana` | `404`, `405` with `Allow: POST`, `413`, `401`, or `400`; no action runs. |
| Action preparation failure for any firing alert in a batch | `trigger-action` `internal/engine` / `spawnagent` | No action in the batch executes; HTTP `500`; no dedupe entries recorded for that batch. |
| `spawn_agent` origin-record write failure | `trigger-action` `internal/action/spawnagent` | Logs warning (`record agent origin: ...`), returns success; dedupe records the alert and the agent continues; Telegram report falls back to base message. |
| Herdr CLI `server_not_running` during action | `trigger-action` `internal/herdr` to `grafana.Trigger` | HTTP `503`; failed alert records no dedupe entry so retry can succeed. |
| Other action or dedupe persistence failure | `trigger-action` engine or action | HTTP `500`; failed alert records no dedupe entry; earlier successful alerts remain recorded. |
| Herdr socket unavailable for 4 consecutive pings (about 20 seconds) | `trigger-action` watchdog to `serve` | HTTP server drains up to 15 seconds, remaining actions canceled, exit `0`; systemd does not restart on success. |
| Trigger listen error or unexpected watchdog error | `trigger-action` `main.go` | Stderr error, exit `1`; systemd retries after 2 seconds. |
| Previous snapshot missing or corrupt at service startup | `trigger-action` `internal/snapshot.Open` | Warning logged (`load previous runtime snapshot: ...`); service starts with fresh routes, events, timestamps, and heartbeat; `last_triggered_at` is not inherited. |
| Snapshot write failure at startup, heartbeat, activity, or outcome recording | `trigger-action` `internal/snapshot` | Error logged (`write runtime snapshot: ...`, `record trigger activity ...`, or `observe event outcome: ...`) and swallowed; in-memory snapshot stays authoritative and later writes retry; webhook status codes, dedupe, and action results are unchanged. |
| `panel` missing `HERDR_PLUGIN_STATE_DIR` or passed extra arguments | `trigger-action` `main.go` | Stderr `panel: ...` error, exit `1`, before the TUI starts. |
| `panel` clean quit (`q`/Ctrl+C) or `SIGINT`/`SIGTERM` | `trigger-action` `panel.go` | Terminal restored, exit `0`; unexpected Bubble Tea program errors wrap with `panel: ` and exit `1`. |
| Missing snapshot when panel starts or while no valid snapshot has loaded | `trigger-action` `internal/panel` | `no runtime snapshot yet` frame with path and start/restart hint; panel keeps polling and stays running. |
| Corrupt or unsupported-version snapshot with no valid snapshot loaded | `trigger-action` `internal/panel` / `snapshot.ReadFile` | `snapshot error` frame with path and error (unknown version names got/expected version); panel stays running and keeps polling. |
| Corrupt, missing, or unsupported snapshot after a valid load | `trigger-action` `internal/panel` | Last valid snapshot remains visible with a persistent error banner and `last valid` age; header badge becomes `snapshot error`; polling continues and a later valid load clears the banner. |
