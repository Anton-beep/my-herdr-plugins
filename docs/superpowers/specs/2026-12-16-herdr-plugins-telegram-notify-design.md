# Herdr plugins repo: Telegram notify first plugin

Date: 2026-12-16

## Intent and why

Create a personal monorepo for Herdr plugins that can be installed one at a
time. The first plugin is a Go integration with a Telegram bot that sends a
message when a coding agent finishes work that the user has not seen yet.

The repository also owns the small amount of configuration needed to run its
plugins. Secrets such as the Telegram bot token must not appear in plaintext in
the repository. Ansible Vault stores them encrypted, and an Ansible playbook
renders the plugin's local config file when needed.

The plugin is authored and tested in this repository but is not linked,
installed, or enabled in the user's current Herdr setup. The user will install
it later.

## Goals

- Initialize a local git repository on `main` with a clean first commit, using
  the repository's configured Git identity. Do not create or push to a GitHub
  remote.
- Keep the root documentation small: a `README.md` and an `AGENTS.md`.
- Make each plugin a self-contained directory that Herdr can install from a
  GitHub subdirectory, for example:
  `herdr plugin install Anton-beep/my-herdr-plugins/plugins/telegram-notify`.
- Write `telegram-notify` in Go with a conventional project layout
  (`cmd/telegram-notify/`, `internal/`, module file, tests) and no third-party
  dependencies.
- Notify Telegram only when Herdr reports an agent status of `done`.
- Include useful context in the Telegram message: the agent name and the
  workspace/tab it finished in.
- Store `telegram_bot_token` and `telegram_chat_id` in an Ansible
  Vault-encrypted vars file.
- Provide an Ansible playbook that renders the plugin's JSON config into the
  directory Herdr assigns to the plugin.
- Generate a random local vault password in gitignored
  `ansible/.vault_pass` (mode `0600`) to encrypt placeholder vault values.
  The user fills the real values later with `ansible-vault edit`.
- Verify Go code with tests, `go vet`, and a build. Verify Ansible with a
  syntax check and a render test into a temporary directory, never the real
  Herdr config directory.

## Non-goals

- No Telegram bot polling, command handling, replies, or other Bot API methods;
  only outbound `sendMessage`.
- No notifications for `blocked`, `idle`, `working`, or `unknown` statuses.
- No plugin actions, keybindings, toggles, panes, link handlers, startup hooks,
  durable plugin state, retries, or message queues.
- No shared Go helper module across plugins yet; each plugin remains
  independently installable.
- No Windows support in this first manifest (`linux` and `macos` only).
- No CI configuration, license file, or GitHub repository creation.
- No plugin installation, linking, or changes to the user's Herdr configuration.

## Anti-goals

- Committing a real bot token, chat ID, decrypted vault content, or the vault
  password.
- Making a plugin build reference files outside its plugin directory, which
  would break Herdr's install checkout.
- Running Ansible against the real Herdr config directory during development
  or testing.
- Logging the Telegram token, including through request URLs in error output.

## Constraints

- Current environment: Linux/WSL2, Herdr 0.9.5, Go 1.27.5, Ansible core
  2.22.1. Git identity is the repository-configured identity.
- Herdr plugins are directories containing `herdr-plugin.toml` and argv
  commands. Herdr installs a GitHub subdirectory as the plugin root, runs build
  commands in that root, and launches runtime commands from it. Plugin manifests
  require `id`, `name`, `version`, and `min_herdr_version`.
- Herdr injects `HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_EVENT_JSON`, and
  `HERDR_PLUGIN_CONTEXT_JSON` into event-hook commands.
- `pane.agent_status_changed` is a supported plugin event-hook event. Its event
  JSON has `data.agent_status`, `data.pane_id`, `data.workspace_id`, and optional
  `data.agent`, `data.display_agent`, and `data.title`.
- Herdr's `done` status means the agent is idle and its completion has not been
  marked seen. A completion in the active viewed tab is marked seen and becomes
  `idle`, so reacting only to `done` avoids notifying while the user is already
  looking at the result.
- `herdr plugin config-dir <plugin-id>` prints and creates the plugin config
  directory. The path is under the Herdr config directory's `plugins/config/`
  area, so the playbook should ask the CLI rather than hard-code a path.
- Type-Safe Secrets: the local vault password is generated randomly and kept
  only in `ansible/.vault_pass`; vault values start empty until the user fills
  them.

## Approaches considered

### Repository/plugin layout

Chosen: a monorepo where each plugin is self-contained under
`plugins/<plugin-name>/` with its own `go.mod`, `cmd/`, `internal/`, tests, and
`herdr-plugin.toml`. Root-level files hold shared documentation and Ansible
configuration.

This matches Herdr's GitHub install model: the plugin root is the manifest
subdirectory, build commands run there, and each plugin can be installed,
updated, and released independently. The cost is a little duplicate module
boilerplate per plugin, which is small and acceptable.

Rejected: one root Go module with shared `internal/` packages and manifests in
subdirectories. That shares helpers more easily, but Herdr treats the manifest
subdirectory as the plugin root, so commands cannot cleanly depend on a parent
module and plugins become coupled.

Rejected: a single plugin directory that contains all future commands. That
does not meet the goal of several independently installable plugins.

### Notification trigger

Chosen: declare a Herdr manifest event hook on `pane.agent_status_changed` and
let the Go binary inspect the injected event and context JSON. It exits
successfully without sending for any status other than `done`. No Herdr CLI or
socket calls are needed at runtime.

This is event-driven, matches the documented meaning of `done`, and naturally
skips completions already viewed in the active tab. It also keeps the plugin
small and testable with sample payloads.

Rejected: polling `herdr agent list` from a background process. It needs a
supervised daemon or startup lifecycle, adds latency, and has to track seen
state itself.

Rejected: notifying on both `done` and `blocked`. The user asked for finished
unseen work; `blocked` is a different condition and out of scope.

### Secrets and config rendering

Chosen: keep encrypted secrets in
`ansible/group_vars/all/vault.yml`, use a localhost Ansible playbook to query
`herdr plugin config-dir`, and render a JSON config file with mode `0600` into
that directory. The plugin reads `config.json` from `HERDR_PLUGIN_CONFIG_DIR`.
A random password in gitignored `ansible/.vault_pass` encrypts the committed
vault file.

Rejected: a manually copied `.env` or config file containing the token. It
puts secret handling on the user and does not use Ansible to render configs.

Rejected: putting the token directly in environment variables or Herdr's main
config. Those values would be plaintext and harder to keep out of version
control.

## Design

### Repository layout

```text
.
├── .gitignore
├── AGENTS.md
├── README.md
├── ansible/
│   ├── ansible.cfg
│   ├── inventory.yml
│   ├── playbook.yml
│   ├── group_vars/all/vault.yml       # encrypted placeholders
│   └── templates/telegram-notify-config.json.j2
└── plugins/
    └── telegram-notify/
        ├── herdr-plugin.toml
        ├── README.md
        ├── go.mod
        ├── bin/.gitkeep
        ├── cmd/telegram-notify/main.go
        └── internal/
            ├── config/
            ├── herdr/
            ├── notify/
            └── telegram/
```

The design and implementation plan documents live under `docs/superpowers/` as
process artifacts.

### Plugin manifest and build

Plugin id: `my-herdr-plugins.telegram-notify`.

Manifest fields:

- `id = "my-herdr-plugins.telegram-notify"`
- `name = "Telegram Notify"`
- `version = "0.1.0"`
- `min_herdr_version = "0.9.5"`
- `description = "Notify Telegram when an agent finishes unseen work."`
- `platforms = ["linux", "macos"]`
- One `[[build]]` command:
  `["go", "build", "-trimpath", "-o", "bin/telegram-notify", "./cmd/telegram-notify"]`
- One `[[events]]` hook with `on = "pane.agent_status_changed"` and
  `command = ["./bin/telegram-notify"]`.

`bin/.gitkeep` keeps the output directory present in checkouts. Built binaries
are gitignored. The plugin's Go module path is
`github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify`, matching the
local repository owner/name; no remote needs to exist for local builds.

### Go packages

`cmd/telegram-notify/main.go` is a thin entrypoint. It reads
`HERDR_PLUGIN_CONFIG_DIR` to load `<config dir>/config.json`, reads
`HERDR_PLUGIN_EVENT_JSON` and `HERDR_PLUGIN_CONTEXT_JSON`, runs the notification
handler, and writes concise errors to stderr. A non-`done` event exits `0`
without sending. Missing/invalid config or a failed send exits non-zero so
Herdr records the failure in its plugin command log.

`internal/config` defines the JSON config shape:

```json
{
  "telegram_bot_token": "...",
  "telegram_chat_id": "..."
}
```

`Load(path)` decodes the file, trims whitespace, and rejects either value being
empty. Chat IDs stay strings so negative group IDs and numeric IDs both work.

`internal/herdr` parses the event and context payloads:

- Event: `event` plus `data` fields `type`, `pane_id`, `workspace_id`,
  `agent_status`, `agent`, `display_agent`, and `title`.
- Context: `workspace_label`, `tab_label`, `workspace_id`, `tab_id`,
  `focused_pane_id`, `focused_pane_agent`, `focused_pane_status`, and any other
  fields present are ignored.

It exposes a `ShouldNotify` check for an agent status of `done` (case-insensitive
after trimming) and a message formatter:

- Agent label: first non-empty trimmed value among `data.display_agent`,
  `data.agent`, `context.focused_pane_agent`, otherwise `Agent`.
- Location: first non-empty among `context.workspace_label` and
  `context.workspace_id`, and first non-empty among `context.tab_label` and
  `context.tab_id`; join available parts with ` · `.
- Message: `✅ <agent> finished`, with a second line `<location>` when a
  location is available.

`internal/notify` contains a small handler that decodes the payloads, returns
without calling the sender when the event is not `done`, formats the message,
and calls a `Sender` interface for `done`. This makes the event gating testable
without HTTP.

`internal/telegram` implements the Bot API client using the standard library's
`net/http` and JSON encoder. It has a configurable base URL (default
`https://api.telegram.org`) and an HTTP client with a bounded timeout (10
seconds). `SendMessage` sends a `POST` to
`<base>/bot<token>/sendMessage` with JSON body:

```json
{
  "chat_id": "123456789",
  "text": "...",
  "disable_web_page_preview": true
}
```

It treats non-2xx responses as errors that include the HTTP status and a capped
response body, and wraps transport errors without exposing the request URL,
because the URL contains the bot token.

No third-party Go libraries are needed: config loading, JSON parsing, message
formatting, and one HTTP POST are covered by the standard library.

### Ansible setup

`ansible/ansible.cfg` sets `inventory = inventory.yml` and
`vault_password_file = .vault_pass`; commands are run from the `ansible/`
directory. `inventory.yml` defines a local `localhost` host with
`ansible_connection: local`.

`group_vars/all/vault.yml` contains encrypted placeholder keys
`vault_telegram_bot_token` and `vault_telegram_chat_id`, both initially empty.
The local random password is stored only in gitignored `ansible/.vault_pass`
(mode `0600`). The playbook asserts both values are non-empty before rendering
and fails with the `ansible-vault edit group_vars/all/vault.yml` instruction if
they are not.

`playbook.yml` targets localhost with `gather_facts: false` and exposes
`herdr_bin: herdr` as a variable so tests can substitute a fake executable. It
has tasks tagged `telegram-notify`:

1. Assert the vault credentials are filled.
2. Run `{{ herdr_bin }} plugin config-dir my-herdr-plugins.telegram-notify` with
   `changed_when: false`, registering the printed path.
3. Ensure that directory exists with mode `0700`.
4. Render `templates/telegram-notify-config.json.j2` to `config.json` inside it
   with mode `0600`, using Ansible's JSON filters/template rendering so the
   output contains exactly `telegram_bot_token` and `telegram_chat_id` as strings.

The plugin reads config at each event invocation, so no restart or handler is
required after rendering.

### Documentation and repository hygiene

`README.md` stays brief: what the repo is, the plugin list, install command for
the Telegram plugin, vault editing and config rendering commands, development
test command, and the fact that installing the plugin is a manual step.

`AGENTS.md` stays brief: repository purpose/layout, plugin authoring
conventions, secrets rule, command to run tests, and an explicit warning not to
link/install plugins or edit the user's Herdr setup unless asked.

`.gitignore` excludes local Go build outputs under `plugins/*/bin/*` (while
keeping `.gitkeep`), `ansible/.vault_pass`, `ansible/.vault_pass.txt`, and
Ansible retry files.

Git initialization creates `main`, stages the repository contents, and commits
with the configured identity. No agent or placeholder identity is used, and no
co-author trailers are added.

### Verification

- Go: `go test ./...`, `go vet ./...`, and
  `go build -o /tmp/telegram-notify ./cmd/telegram-notify` from the plugin
  directory.
- Plugin manifest: parse TOML and verify required fields, platforms, build
  command, and event name.
- Ansible: `ansible-playbook --syntax-check playbook.yml` and a full render run
  with `herdr_bin` pointed at a temporary fake executable that prints a temp
  directory, plus temporary extra-vars overriding the empty vault values. Check
  rendered JSON content and file mode. Never run the real playbook against the
  real Herdr config directory.
- Security check: confirm `git status`/`git grep` do not include the vault
  password or plaintext token, and that tests cover token redaction in
  transport errors.
- Live Herdr event delivery is not tested because the plugin must not be
  installed or linked in the user's setup.

## What is left to the builder

- Implement the Go packages test-first and keep `main` thin.
- Choose exact wording for README/AGENTS/plugin README within the outline above.
- Generate the vault password and encrypted placeholder vault, taking care not
  to print or commit the password.
- Run the verification steps and report any limitation (especially that live
  Herdr delivery remains unverified by design).
