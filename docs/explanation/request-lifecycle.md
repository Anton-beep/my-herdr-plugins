# Request Lifecycle

This page explains how a Herdr agent status change becomes a Telegram message, and why the components are arranged in this order. For exact fields and error codes, see the [Configuration Reference](../reference/configuration.md).

## Overview

Herdr invokes the plugin binary once per matched event. The binary is a short-lived process: it reads environment variables, loads credentials, decides whether the event warrants a notification, optionally calls Telegram, and exits. There is no daemon, queue, or retained state between invocations.

```mermaid
sequenceDiagram
    participant H as Herdr runtime
    participant M as telegram-notify main
    participant C as internal/config
    participant N as internal/notify
    participant T as internal/telegram
    participant A as Telegram Bot API
    H->>M: Run hook with event, context, config-dir env vars
    M->>C: Load(<config dir>/config.json)
    C-->>M: Valid credentials or error
    M->>N: Handle(eventJSON, contextJSON, client)
    N->>N: ParseEvent and ShouldNotify
    alt Agent status is not done
        N-->>M: false, nil
        M-->>H: Exit 0 without network call
    else Agent status is done
        N->>N: ParseContext and FormatMessage
        N->>T: SendMessage(token, chatID, text)
        T->>A: POST /bot<token>/sendMessage
        A-->>T: HTTP response
        alt 2xx response
            T-->>N: nil
            N-->>M: true, nil
            M-->>H: Exit 0
        else Non-2xx or transport error
            T-->>N: Error without token
            N-->>M: false, error
            M-->>H: Error on stderr, exit 1
        end
    end
```

## Stages

### 1. Herdr emits the event and runs the hook

When a pane's agent status changes, Herdr matches its manifest event hook and starts `./bin/telegram-notify` from the plugin root. Herdr injects `HERDR_PLUGIN_EVENT_JSON`, `HERDR_PLUGIN_CONTEXT_JSON`, and `HERDR_PLUGIN_CONFIG_DIR`. The process boundary keeps the plugin isolated from Herdr internals and makes each invocation reproducible from environment variables alone.

### 2. Main loads configuration

The entrypoint requires `HERDR_PLUGIN_CONFIG_DIR` and loads `config.json` before looking at the event. Loading first means invalid or missing credentials fail immediately and consistently, even for events that would not notify. `internal/config` trims both strings, rejects empty values, and keeps credential values out of error messages.

### 3. Event parsing and status gating

`internal/notify.Handle` parses `HERDR_PLUGIN_EVENT_JSON`. A malformed payload is an error because the plugin cannot know whether the event was relevant. Once parsed, `ShouldNotify` compares `data.agent_status` to `done` case-insensitively after trimming whitespace. Every other status returns without parsing the context and without constructing a network request, so an `idle`, `working`, `blocked`, or `unknown` event exits successfully even when `HERDR_PLUGIN_CONTEXT_JSON` is absent or malformed.

### 4. Context parsing and message formatting

Only after the `done` gate does the handler parse the context snapshot. Parsing it lazily avoids failures on irrelevant events and matches the fact that context is only needed to enrich a notification. The formatter applies the fallback chain for the agent label and joins available workspace and tab labels for the optional second line, keeping the message readable even when Herdr omits optional fields.

### 5. Telegram delivery

`internal/telegram.Client` posts JSON to `<base>/bot<token>/sendMessage` with the chat id, message text, and `disable_web_page_preview: true`. The client uses a 10-second timeout and reads at most 4096 bytes of a non-2xx response body for the error message. On transport failure it unwraps `*url.Error` and reports only the underlying error, because the request URL contains the bot token. The token is never logged by the application.

### 6. Error reporting and exit status

A successful send, or an ignored non-`done` event, exits `0` silently. Any failure — missing config directory, unreadable or invalid config, empty credentials, malformed event JSON, malformed context JSON on a `done` event, or Telegram failure — is printed to stderr once with the `telegram-notify: ` prefix and exits `1`. Herdr records that failure in its plugin command log.

## Rationale and trade-offs

The event-driven design avoids polling, background supervision, and client-side seen-state tracking. The trade-off is that delivery is best-effort: the plugin has no retry loop or durable queue, so a transient Telegram outage loses that notification. Retries and queues were deliberately excluded to keep the plugin small and to avoid duplicate or delayed notifications for coding-agent completions. Similarly, config is reread on every invocation rather than cached, which costs one small file read per status change but removes any need to restart Herdr after rotating credentials.
