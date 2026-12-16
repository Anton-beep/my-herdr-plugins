# 06 Runtime View

## Scenario 1: Agent finishes unseen work (`done`) and remains done

Herdr emits `pane.agent_status_changed` with `data.agent_status` equal to `done`. The event hook runs the compiled plugin, which checks live agent state, waits 5 minutes, rechecks state, and sends one Telegram message only if the same completion is still done and unseen.

```mermaid
sequenceDiagram
    participant H as Herdr runtime
    participant M as main.go
    participant C as internal/config
    participant N as internal/notify
    participant R as internal/herdrcli
    participant T as internal/telegram
    participant A as Telegram Bot API
    H->>M: Execute ./bin/telegram-notify with env vars
    M->>C: Load($HERDR_PLUGIN_CONFIG_DIR/config.json)
    C-->>M: Trimmed non-empty credentials
    M->>N: Handler.Handle(ctx, cfg, eventJSON, contextJSON)
    N->>N: ParseEvent, ShouldNotify -> true
    N->>N: Require pane_id, ParseContext
    N->>R: AgentState(ctx, pane_id)
    R->>H: herdr agent get <pane_id>
    H-->>R: agent_status done, state_change_seq 7
    R-->>N: AgentState{Status: done, StateChangeSeq: 7}
    N->>N: Sleep 5 minutes
    N->>R: AgentState(ctx, pane_id)
    R->>H: herdr agent get <pane_id>
    H-->>R: agent_status done, state_change_seq 7
    R-->>N: AgentState{Status: done, StateChangeSeq: 7}
    N->>N: Status still done and state_change_seq unchanged
    N->>T: SendMessage(token, chatID, formatted message)
    T->>A: POST /bot<token>/sendMessage (10s timeout)
    A-->>T: 200 OK
    T-->>N: nil
    N-->>M: true, nil
    M-->>H: Exit 0
```

If the initial read returns a non-`done` status or `agent_not_found`, the plugin skips the wait and exits `0`. If the second read returns a non-`done` status, `agent_not_found`, or a different `state_change_seq`, the plugin exits `0` without calling Telegram. The message includes a second line only when workspace or tab information is available; exact fallback rules are in the [Configuration Reference](../../reference/configuration.md).

## Scenario 2: Agent status is not `done`

Herdr invokes the hook for any `pane.agent_status_changed` event, including `working`, `blocked`, `idle`, and `unknown`. The plugin loads config, parses the event, and exits successfully without parsing context, querying Herdr agent state, waiting, or calling Telegram.

```mermaid
sequenceDiagram
    participant H as Herdr runtime
    participant M as main.go
    participant N as internal/notify
    participant G as internal/herdr
    H->>M: Execute hook with non-done status
    M->>M: Load config.json
    M->>N: Handler.Handle(...)
    N->>G: ParseEvent(eventJSON)
    G-->>N: Event
    N->>G: ShouldNotify(event)
    G-->>N: false
    N-->>M: false, nil
    M-->>H: Exit 0; no context parse, agent query, wait, or HTTP request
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

## Error paths

| Failure | Where it surfaces | Result |
|---------|-------------------|--------|
| Missing `HERDR_PLUGIN_CONFIG_DIR` | `main.go` | stderr `telegram-notify: HERDR_PLUGIN_CONFIG_DIR is not set`, exit `1`. |
| Missing/malformed `config.json` or empty credential | `internal/config` | stderr error naming the path/field, exit `1`, no network call. |
| Malformed event JSON | `internal/herdr.ParseEvent` | stderr parse error, exit `1`, no network call. |
| Missing `pane_id` on `done` | `internal/notify.Handle` | stderr error mentioning `pane_id`, exit `1`, no state query or network call. |
| Malformed context JSON on `done` | `internal/herdr.ParseContext` | stderr parse error, exit `1`, no state query or network call. |
| `done` completion seen, changed, superseded, or agent not found | `internal/notify.Handle` | exit `0` with no output and no Telegram request. |
| Herdr agent state query failure | `internal/herdrcli` | stderr error naming `herdr agent get`, exit `1`, no Telegram request. |
| Telegram non-2xx response | `internal/telegram` | stderr error with HTTP status and capped response body, exit `1`. |
| Telegram transport failure | `internal/telegram` | stderr error without the token-bearing URL, exit `1`. |
| Playbook with empty vault values | Ansible assert task | Playbook fails before running `herdr plugin config-dir`. |
