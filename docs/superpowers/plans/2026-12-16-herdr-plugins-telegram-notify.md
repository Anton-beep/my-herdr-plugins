# Herdr Plugins and Telegram Notify Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Initialize the Herdr plugins monorepo and build the first plugin, a Go `telegram-notify` Herdr plugin with Ansible Vault-backed config rendering.

**Architecture:** Each plugin is a self-contained directory under `plugins/<name>/` with its own Go module, `cmd/` and `internal/` packages, tests, and Herdr manifest. Root-level Ansible files encrypt Telegram credentials in a vault and render the plugin's JSON config into Herdr's plugin config directory.

**Tech Stack:** Go 1.27 standard library, Herdr 0.9.5 plugin manifests/events, Ansible core 2.22 and Ansible Vault.

**Spec:** `docs/superpowers/specs/2026-12-16-herdr-plugins-telegram-notify-design.md`

## Global Constraints

- Work in `/home/usr/1progr/1MY/my-herdr-plugins`; target is Linux/WSL2, though the manifest declares `platforms = ["linux", "macos"]`.
- Plugin manifest: id `my-herdr-plugins.telegram-notify`, name `Telegram Notify`, version `0.1.0`, `min_herdr_version = "0.9.5"`.
- Go module path: `github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify`; no third-party Go dependencies.
- Notify only on agent status `done` (case-insensitive after trimming); ignore all other statuses.
- Message format: `✅ <agent> finished`, optional second line `<workspace> · <tab>`, using the fallbacks defined in Task 3.
- Config JSON keys: `telegram_bot_token`, `telegram_chat_id`; loaded from `$HERDR_PLUGIN_CONFIG_DIR/config.json`.
- Telegram request: `POST <base>/bot<token>/sendMessage`, JSON body with `chat_id`, `text`, `disable_web_page_preview: true`; timeout 10 seconds; never expose the token in errors.
- Do not create a GitHub remote, push, install/link the plugin, or modify the user's real Herdr configuration.
- Vault password: locally generated random value in gitignored `ansible/.vault_pass` (mode `0600`). Never commit it, a plaintext token, or decrypted vault content.
- Committed Ansible vault starts with empty placeholder values; the playbook must fail before calling Herdr when either credential is empty.
- All Ansible verification uses a temporary config directory via a fake `herdr_bin`, never real `herdr`.
- Commit with the configured repository Git identity only; no agent/placeholder identity and no co-author trailers.

## Review Focus

- Non-`done` events, including missing/malformed context JSON, must exit successfully with no Telegram request; malformed event JSON must fail clearly. Tests in `internal/notify` and `cmd/telegram-notify`.
- Telegram transport failures and non-2xx responses must return bounded, readable errors that never include the token-bearing URL; tests in `internal/telegram`.
- Missing `HERDR_PLUGIN_CONFIG_DIR`/config file, malformed config JSON, and empty/whitespace token or chat ID must fail before any network call; tests in `internal/config` and `cmd/telegram-notify`.
- Missing or whitespace-only agent/label fields must fall back to `display_agent`, `agent`, context agent, `Agent`, then workspace/tab labels or IDs, omitting the location line only when both are absent; tests in `internal/herdr`.
- Empty vault credentials must stop `ansible-playbook` before it calls `herdr plugin config-dir`; the render test must verify JSON content, file mode `0600`, and directory mode `0700` in a temp path only.

---

### Task 1: Initialize repository and plugin manifest scaffold

**Files:**
- Create: `.gitignore`
- Create: `plugins/telegram-notify/herdr-plugin.toml`
- Create: `plugins/telegram-notify/bin/.gitkeep`
- Create: `plugins/telegram-notify/go.mod`
- Existing: design and plan docs under `docs/superpowers/`

**Interfaces:**
- Produces: plugin manifest with build command `go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify` and event hook `pane.agent_status_changed` running `./bin/telegram-notify`.

- [ ] **Step 1: Initialize Git on `main` and add `.gitignore`**

```bash
git init -b main
```

Write `.gitignore`:

```gitignore
# Local plugin build outputs
plugins/*/bin/*
!plugins/*/bin/.gitkeep

# Local Ansible secrets and retry artifacts
ansible/.vault_pass
ansible/.vault_pass.txt
ansible/*.retry
*.retry
```

- [ ] **Step 2: Create the manifest, bin placeholder, and Go module**

Write `plugins/telegram-notify/herdr-plugin.toml`:

```toml
id = "my-herdr-plugins.telegram-notify"
name = "Telegram Notify"
version = "0.1.0"
min_herdr_version = "0.9.5"
description = "Notify Telegram when an agent finishes unseen work."
platforms = ["linux", "macos"]

[[build]]
command = ["go", "build", "-trimpath", "-o", "bin/telegram-notify", "./cmd/telegram-notify"]

[[events]]
on = "pane.agent_status_changed"
command = ["./bin/telegram-notify"]
```

Create the empty `plugins/telegram-notify/bin/.gitkeep`, then initialize the module:

```bash
cd plugins/telegram-notify
go mod init github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify
cd ../..
```

- [ ] **Step 3: Verify manifest and ignores**

```bash
python3 - <<'PY'
import tomllib
m = tomllib.load(open("plugins/telegram-notify/herdr-plugin.toml", "rb"))
assert m["id"] == "my-herdr-plugins.telegram-notify"
assert m["name"] == "Telegram Notify"
assert m["version"] == "0.1.0"
assert m["min_herdr_version"] == "0.9.5"
assert m["platforms"] == ["linux", "macos"]
assert m["build"][0]["command"] == ["go", "build", "-trimpath", "-o", "bin/telegram-notify", "./cmd/telegram-notify"]
assert m["events"] == [{"on": "pane.agent_status_changed", "command": ["./bin/telegram-notify"]}]
PY
git check-ignore plugins/telegram-notify/bin/telegram-notify
! git check-ignore -q plugins/telegram-notify/bin/.gitkeep
```

Expected: Python passes, first `git check-ignore` prints the binary path and exits 0, and the negated second check succeeds because `.gitkeep` is not ignored.

- [ ] **Step 4: Commit docs and scaffold separately**

```bash
git add -- docs/superpowers/specs/2026-12-16-herdr-plugins-telegram-notify-design.md docs/superpowers/plans/2026-12-16-herdr-plugins-telegram-notify.md
git commit -m "docs: add design and implementation plan for herdr plugins" -- docs/superpowers/
git add .gitignore plugins/telegram-notify/herdr-plugin.toml plugins/telegram-notify/bin/.gitkeep plugins/telegram-notify/go.mod
git commit -m "chore: scaffold telegram-notify herdr plugin"
```

Expected: two commits exist on `main`; no remote is configured.

---

### Task 2: Config loader

**Files:**
- Create: `plugins/telegram-notify/internal/config/config.go`
- Test: `plugins/telegram-notify/internal/config/config_test.go`

**Interfaces:**
- Produces:
  ```go
  package config
  type Config struct {
      TelegramBotToken string `json:"telegram_bot_token"`
      TelegramChatID   string `json:"telegram_chat_id"`
  }
  func Load(path string) (Config, error)
  ```

- [ ] **Step 1: Write failing tests**

In `config_test.go` (`package config`) cover:

- `TestLoadValidTrimsValues`: valid JSON with whitespace around token/chat ID returns trimmed `Config`, nil error.
- `TestLoadRejectsMissingOrEmptyCredentials`: valid JSON cases missing token, missing chat ID, whitespace-only token, whitespace-only chat ID each return an error whose text includes the missing field name.
- `TestLoadErrorDoesNotContainSecret`: JSON containing `"telegram_bot_token": "super-secret-token"` with empty chat ID returns an error that does not contain `super-secret-token`.
- `TestLoadMissingFileAndMalformedJSON`: missing path and `{` both return errors.

- [ ] **Step 2: Run tests to verify failure**

Run from `plugins/telegram-notify`: `go test ./internal/config`
Expected: FAIL because `Load` and `Config` are undefined.

- [ ] **Step 3: Implement `Load`**

Use `os.ReadFile`, `encoding/json.Unmarshal`, and `strings.TrimSpace`; return errors naming the config path and missing field. Do not include credential values in errors.

- [ ] **Step 4: Run tests and vet**

Run from `plugins/telegram-notify`:
```bash
go test ./internal/config
go vet ./internal/config
```
Expected: PASS and no vet output.

- [ ] **Step 5: Commit**

```bash
git add plugins/telegram-notify/internal/config/config.go plugins/telegram-notify/internal/config/config_test.go
git commit -m "feat: add telegram-notify config loader"
```

---

### Task 3: Herdr event parsing and message formatting

**Files:**
- Create: `plugins/telegram-notify/internal/herdr/herdr.go`
- Test: `plugins/telegram-notify/internal/herdr/herdr_test.go`

**Interfaces:**
- Produces:
  ```go
  package herdr
  type Event struct {
      Event string    `json:"event"`
      Data  EventData `json:"data"`
  }
  type EventData struct {
      Type         string `json:"type"`
      PaneID       string `json:"pane_id"`
      WorkspaceID  string `json:"workspace_id"`
      AgentStatus  string `json:"agent_status"`
      Agent        string `json:"agent"`
      DisplayAgent string `json:"display_agent"`
      Title        string `json:"title"`
  }
  type Context struct {
      WorkspaceLabel    string `json:"workspace_label"`
      TabLabel          string `json:"tab_label"`
      WorkspaceID       string `json:"workspace_id"`
      TabID             string `json:"tab_id"`
      FocusedPaneID     string `json:"focused_pane_id"`
      FocusedPaneAgent  string `json:"focused_pane_agent"`
      FocusedPaneStatus string `json:"focused_pane_status"`
  }
  func ParseEvent(raw string) (Event, error)
  func ParseContext(raw string) (Context, error)
  func ShouldNotify(event Event) bool
  func FormatMessage(event Event, ctx Context) string
  ```

- [ ] **Step 1: Write failing tests**

In `herdr_test.go` (`package herdr`) cover:

- `TestParseEvent`: decodes an example event with `data.agent_status`, `pane_id`, `workspace_id`, `agent`, `display_agent`, `title`; invalid JSON and empty string return errors.
- `TestParseContext`: decodes labels/IDs and ignores unknown fields; invalid JSON returns an error.
- `TestShouldNotify`: true for `done`, `" done "`, `"DONE"`; false for empty, `idle`, `working`, `blocked`, `unknown`.
- `TestFormatMessage`:
  - full data: `display_agent: "Pi"`, `workspace_label: "project"`, `tab_label: "agent"` → `"✅ Pi finished\nproject · agent"`.
  - agent fallback: blank `display_agent` uses trimmed `data.agent`; blank data agent uses `focused_pane_agent`; all blank uses `"Agent"`.
  - location fallback: blank workspace label uses `workspace_id`; blank tab label uses `tab_id`; only available parts are joined with `" · "`; no workspace or tab fields omits the second line.

- [ ] **Step 2: Run tests to verify failure**

Run from `plugins/telegram-notify`: `go test ./internal/herdr`
Expected: FAIL because the package API is undefined.

- [ ] **Step 3: Implement parsing, filtering, and formatting**

Use `encoding/json` and `strings.TrimSpace`. Formatting picks the first trimmed non-empty agent among `data.display_agent`, `data.agent`, `context.focused_pane_agent`, then `Agent`; location parts pick `workspace_label`/`workspace_id` and `tab_label`/`tab_id`, join non-empty parts with ` · `, and omit the second line when there are none.

- [ ] **Step 4: Run tests and vet**

```bash
go test ./internal/herdr
go vet ./internal/herdr
```
Expected: PASS, no vet output.

- [ ] **Step 5: Commit**

```bash
git add plugins/telegram-notify/internal/herdr/herdr.go plugins/telegram-notify/internal/herdr/herdr_test.go
git commit -m "feat: parse herdr events and format completion messages"
```

---

### Task 4: Telegram Bot API client

**Files:**
- Create: `plugins/telegram-notify/internal/telegram/client.go`
- Test: `plugins/telegram-notify/internal/telegram/client_test.go`

**Interfaces:**
- Produces:
  ```go
  package telegram
  type Client struct {
      BaseURL    string
      HTTPClient *http.Client
  }
  func NewClient() *Client
  func (c *Client) SendMessage(ctx context.Context, token, chatID, text string) error
  ```
- `NewClient` returns base `https://api.telegram.org` and an `http.Client` with a 10-second timeout.

- [ ] **Step 1: Write failing tests**

In `client_test.go` (`package telegram`) cover:

- `TestNewClientDefaults`: base URL is `https://api.telegram.org`, timeout is `10 * time.Second`.
- `TestSendMessagePostsJSON`: `httptest.NewServer` asserts `POST /botsecret-token/sendMessage`, `Content-Type: application/json`, and JSON body keys `chat_id`, `text`, `disable_web_page_preview` equal to `chatID`, message text, and `true`; returns 200 `{"ok":true}`; `SendMessage` returns nil.
- `TestSendMessageNon2xxError`: server returns 400 with `{"ok":false,"description":"Bad Request: chat not found"}`; error is non-nil and contains `400` and `Bad Request: chat not found`.
- `TestSendMessageCapsErrorBody`: server returns 500 with `strings.Repeat("x", 10000) + "TAIL-MARKER"`; error does not contain `TAIL-MARKER` and has length below 5000.
- `TestSendMessageRedactsTransportError`: use a custom `RoundTripper` returning `errors.New("connection refused")`; error is non-nil and does not contain `super-secret-token`.

- [ ] **Step 2: Run tests to verify failure**

Run from `plugins/telegram-notify`: `go test ./internal/telegram`
Expected: FAIL because the client API is undefined.

- [ ] **Step 3: Implement `Client` and `SendMessage`**

Build the request with `http.NewRequestWithContext`; default base/client when fields are empty; POST JSON with `disable_web_page_preview: true`; read at most 4096 bytes of response body for error text. If `client.Do` fails, unwrap `*url.Error` and return its `.Err` message so the token-bearing URL is not included. Return a non-nil error for non-2xx statuses; close response bodies.

- [ ] **Step 4: Run tests and vet**

```bash
go test ./internal/telegram
go vet ./internal/telegram
```
Expected: PASS, no vet output.

- [ ] **Step 5: Commit**

```bash
git add plugins/telegram-notify/internal/telegram/client.go plugins/telegram-notify/internal/telegram/client_test.go
git commit -m "feat: add telegram bot api client"
```

---

### Task 5: Notification orchestration

**Files:**
- Create: `plugins/telegram-notify/internal/notify/notify.go`
- Test: `plugins/telegram-notify/internal/notify/notify_test.go`

**Interfaces:**
- Produces:
  ```go
  package notify
  type Sender interface {
      SendMessage(ctx context.Context, token, chatID, text string) error
  }
  func Handle(ctx context.Context, cfg config.Config, eventJSON, contextJSON string, sender Sender) (bool, error)
  ```
- Consumes: `herdr.ParseEvent`, `herdr.ParseContext`, `herdr.ShouldNotify`, `herdr.FormatMessage` from Task 3 and `config.Config` from Task 2.

- [ ] **Step 1: Write failing tests**

In `notify_test.go` (`package notify`) use a recording `Sender` stub and cover:

- `TestHandleSendsForDone`: done event with context labels calls sender once with config token/chat ID and `"✅ Pi finished\nproject · agent"`; returns `sent=true`, `err=nil`.
- `TestHandleIgnoresNonDone`: statuses `idle`, `working`, `blocked`, `unknown` with context JSON `not json` return `sent=false`, `err=nil`, and zero sender calls.
- `TestHandleRejectsMalformedEvent`: event JSON `{` returns `sent=false` and an error; sender not called.
- `TestHandleRejectsMalformedContextForDone`: done event with context JSON `{` returns `sent=false` and an error; sender not called.
- `TestHandlePropagatesSenderError`: sender returns `errors.New("boom")`; returns `sent=false` and an error containing `boom`.

- [ ] **Step 2: Run tests to verify failure**

Run from `plugins/telegram-notify`: `go test ./internal/notify`
Expected: FAIL because `Handle` is undefined.

- [ ] **Step 3: Implement `Handle`**

Parse the event first; if `ShouldNotify` is false return `(false, nil)` without parsing context. For `done`, parse context, format the message, call `sender.SendMessage`, and return `(true, nil)` on success or `(false, wrappedErr)` on failure.

- [ ] **Step 4: Run tests and vet**

```bash
go test ./internal/notify
go vet ./internal/notify
```
Expected: PASS, no vet output.

- [ ] **Step 5: Commit**

```bash
git add plugins/telegram-notify/internal/notify/notify.go plugins/telegram-notify/internal/notify/notify_test.go
git commit -m "feat: add telegram notify event handler"
```

---

### Task 6: CLI entrypoint and plugin README

**Files:**
- Create: `plugins/telegram-notify/cmd/telegram-notify/main.go`
- Test: `plugins/telegram-notify/cmd/telegram-notify/main_test.go`
- Create: `plugins/telegram-notify/README.md`

**Interfaces:**
- Consumes: `config.Load`, `notify.Handle`, `telegram.NewClient`.
- Produces: `func run() error` in `package main`; `main` logs `telegram-notify: <err>` to stderr and exits 1 on error, otherwise exits 0.

- [ ] **Step 1: Write failing tests**

In `main_test.go` (`package main`) cover:

- `TestRunRequiresConfigDir`: `t.Setenv("HERDR_PLUGIN_CONFIG_DIR", "")` returns an error mentioning `HERDR_PLUGIN_CONFIG_DIR`.
- `TestRunIgnoresNonDoneEvent`: create a temp dir with valid `config.json` (test values), set config dir, event JSON with `agent_status: "idle"`, context JSON `not json`; `run()` returns nil (no sender/network path).
- `TestRunRejectsMalformedEvent`: valid temp config plus event JSON `{` returns an error.
- `TestRunMissingConfigFile`: empty temp config dir plus a valid done event returns an error mentioning `config.json`.

- [ ] **Step 2: Run tests to verify failure**

Run from `plugins/telegram-notify`: `go test ./cmd/telegram-notify`
Expected: FAIL because `run` is undefined.

- [ ] **Step 3: Implement `run` and `main`**

`run` reads `HERDR_PLUGIN_CONFIG_DIR`, returns an error when empty, loads `filepath.Join(dir, "config.json")`, calls `notify.Handle(context.Background(), cfg, os.Getenv("HERDR_PLUGIN_EVENT_JSON"), os.Getenv("HERDR_PLUGIN_CONTEXT_JSON"), telegram.NewClient())`, and returns its error. `main` sets `log.SetFlags(0)`, `log.SetPrefix("telegram-notify: ")`, logs returned errors, and exits 1 on failure.

- [ ] **Step 4: Write plugin README**

Include: what triggers a message (`done` only), the rendered `config.json` location (`$HERDR_PLUGIN_CONFIG_DIR/config.json`), manual dev test/build commands, and the Ansible rendering command pointer.

- [ ] **Step 5: Run tests, vet, and build/smoke check**

From `plugins/telegram-notify`:
```bash
go test ./...
go vet ./...
go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify
tmp="$(mktemp -d)"
printf '{"telegram_bot_token":"x","telegram_chat_id":"y"}' > "$tmp/config.json"
HERDR_PLUGIN_CONFIG_DIR="$tmp" \
HERDR_PLUGIN_EVENT_JSON='{"event":"pane_agent_status_changed","data":{"type":"pane_agent_status_changed","agent_status":"idle"}}' \
HERDR_PLUGIN_CONTEXT_JSON='not json' \
./bin/telegram-notify
rm -rf "$tmp" bin/telegram-notify
```
Expected: tests/vet PASS, build succeeds, smoke command exits 0 without network, built binary is removed.

- [ ] **Step 6: Commit**

```bash
git add plugins/telegram-notify/cmd/telegram-notify/main.go plugins/telegram-notify/cmd/telegram-notify/main_test.go plugins/telegram-notify/README.md
git commit -m "feat: add telegram-notify plugin entrypoint and readme"
```

---

### Task 7: Ansible Vault secrets and config rendering

**Files:**
- Create: `ansible/ansible.cfg`
- Create: `ansible/inventory.yml`
- Create: `ansible/playbook.yml`
- Create: `ansible/templates/telegram-notify-config.json.j2`
- Create encrypted: `ansible/group_vars/all/vault.yml`
- Create gitignored: `ansible/.vault_pass` (mode `0600`)

**Interfaces:**
- Produces: playbook variable `herdr_bin` (default `herdr`) and encrypted vault vars `vault_telegram_bot_token`, `vault_telegram_chat_id`; rendered output path is `<stdout of "{{ herdr_bin }} plugin config-dir my-herdr-plugins.telegram-notify" | trim>/config.json`.

- [ ] **Step 1: Create Ansible files**

Write `ansible/ansible.cfg`:

```ini
[defaults]
inventory = inventory.yml
vault_password_file = .vault_pass
```

Write `ansible/inventory.yml`:

```yaml
all:
  hosts:
    localhost:
      ansible_connection: local
```

Write `ansible/playbook.yml`:

```yaml
---
- name: Render Herdr plugin configs on localhost
  hosts: localhost
  connection: local
  gather_facts: false
  vars:
    herdr_bin: herdr
  tasks:
    - name: Require Telegram credentials in Ansible Vault
      ansible.builtin.assert:
        that:
          - vault_telegram_bot_token | default('') | length > 0
          - vault_telegram_chat_id | default('') | length > 0
        fail_msg: >-
          Set vault_telegram_bot_token and vault_telegram_chat_id in
          ansible/group_vars/all/vault.yml with:
          ansible-vault edit group_vars/all/vault.yml
      tags: [telegram-notify]

    - name: Locate telegram-notify plugin config directory
      ansible.builtin.command:
        cmd: "{{ herdr_bin }} plugin config-dir my-herdr-plugins.telegram-notify"
      register: telegram_notify_config_dir
      changed_when: false
      tags: [telegram-notify]

    - name: Ensure telegram-notify config directory exists
      ansible.builtin.file:
        path: "{{ telegram_notify_config_dir.stdout | trim }}"
        state: directory
        mode: "0700"
      tags: [telegram-notify]

    - name: Render telegram-notify config
      ansible.builtin.template:
        src: telegram-notify-config.json.j2
        dest: "{{ telegram_notify_config_dir.stdout | trim }}/config.json"
        mode: "0600"
      tags: [telegram-notify]
```

Write `ansible/templates/telegram-notify-config.json.j2`:

```jinja
{{ {
  "telegram_bot_token": vault_telegram_bot_token,
  "telegram_chat_id": vault_telegram_chat_id
} | to_nice_json }}
```

- [ ] **Step 2: Generate the local vault password and encrypt placeholders**

Create `ansible/.vault_pass` with mode `0600` using `python3 -c 'import secrets; print(secrets.token_urlsafe(48))'`; never print or stage it. Write plaintext placeholders with `umask 077`:

```yaml
---
vault_telegram_bot_token: ""
vault_telegram_chat_id: ""
```

to `ansible/group_vars/all/vault.yml`, then from `ansible/` run:

```bash
ansible-vault encrypt --vault-password-file .vault_pass group_vars/all/vault.yml
```

- [ ] **Step 3: Verify vault hygiene**

```bash
test "$(stat -c %a ansible/.vault_pass)" = "600"
head -1 ansible/group_vars/all/vault.yml
git check-ignore ansible/.vault_pass
```
Expected: `600`; header starts `$ANSIBLE_VAULT;` (AES256); `git check-ignore` prints `ansible/.vault_pass` and exits 0. Ensure the plaintext placeholder content is no longer present in `vault.yml`.

- [ ] **Step 4: Syntax check and render test into a temp directory**

```bash
(cd ansible && ansible-playbook --syntax-check playbook.yml)
tmp="$(mktemp -d)"
mkdir -p "$tmp/config"
cat > "$tmp/fake-herdr" <<EOF
#!/bin/sh
[ "\$1" = "plugin" ] && [ "\$2" = "config-dir" ] && [ "\$3" = "my-herdr-plugins.telegram-notify" ] || exit 9
printf '%s\n' "$tmp/config"
EOF
chmod +x "$tmp/fake-herdr"
(cd ansible && ansible-playbook playbook.yml \
  -e herdr_bin="$tmp/fake-herdr" \
  -e vault_telegram_bot_token=test-token \
  -e vault_telegram_chat_id=12345)
python3 - "$tmp/config/config.json" <<'PY'
import json, os, sys
p = sys.argv[1]
assert json.load(open(p)) == {"telegram_bot_token": "test-token", "telegram_chat_id": "12345"}
assert os.stat(p).st_mode & 0o777 == 0o600
assert os.stat(os.path.dirname(p)).st_mode & 0o777 == 0o700
PY
```

Expected: syntax check passes; playbook reports changed for directory/template and creates the JSON config with exact keys and modes `0600`/`0700`.

- [ ] **Step 5: Verify empty vault fails before calling Herdr**

```bash
marker="$tmp/herdr-called"
cat > "$tmp/fake-herdr-marker" <<EOF
#!/bin/sh
touch "$marker"
exit 0
EOF
chmod +x "$tmp/fake-herdr-marker"
set +e
output="$(cd ansible && ansible-playbook playbook.yml -e herdr_bin="$tmp/fake-herdr-marker" 2>&1)"
status=$?
set -e
test "$status" -ne 0
printf '%s' "$output" | grep -q "Set vault_telegram_bot_token"
test ! -e "$marker"
rm -rf "$tmp"
```

Expected: playbook fails at the assert, mentions setting vault vars, and never creates `$marker`.

- [ ] **Step 6: Commit Ansible files without the password**

```bash
git add ansible/ansible.cfg ansible/inventory.yml ansible/playbook.yml ansible/templates/telegram-notify-config.json.j2 ansible/group_vars/all/vault.yml
git status --short
git commit -m "feat: render telegram-notify config with ansible vault"
```

Expected: `.vault_pass` is never staged; only the five intended files are committed.

---

### Task 8: Root README, AGENTS.md, and final verification

**Files:**
- Create: `README.md`
- Create: `AGENTS.md`

**Interfaces:**
- Consumes all prior work.

- [ ] **Step 1: Write minimal root README**

Include: repo purpose, plugin list linking to `plugins/telegram-notify/README.md`, the manual install command after publishing (`herdr plugin install Anton-beep/my-herdr-plugins/plugins/telegram-notify`), vault editing with `ansible-vault edit group_vars/all/vault.yml`, config rendering with `ansible-playbook playbook.yml` from `ansible/`, the gitignored `.vault_pass` note, and Go/Ansible development commands. State that the repo setup does not install the plugin automatically.

- [ ] **Step 2: Write minimal AGENTS.md**

Include: layout of self-contained plugins under `plugins/<name>/`; Go standard library preference, tests and vet; secrets only in Ansible Vault and never commit `.vault_pass`/rendered configs; Ansible tests must use temp dirs/fake `herdr_bin`; do not install/link plugins or modify the user's Herdr setup unless explicitly asked; adding a plugin needs manifest, build command, README, and tests.

- [ ] **Step 3: Commit root docs**

```bash
git add README.md AGENTS.md
git commit -m "docs: add repository readme and agent guide"
```

- [ ] **Step 4: Run complete verification**

```bash
cd plugins/telegram-notify
go test ./...
go vet ./...
go build -trimpath -o /tmp/telegram-notify-final ./cmd/telegram-notify
rm -f /tmp/telegram-notify-final
cd ../../ansible
ansible-playbook --syntax-check playbook.yml
cd ..
git status --short
git ls-files ansible/group_vars/all/vault.yml
git ls-files | grep -E 'ansible/\.vault_pass|config\.json' || true
head -1 ansible/group_vars/all/vault.yml
stat -c %a ansible/.vault_pass
git remote -v
git log --oneline
```

Expected: Go tests/vet/build pass; Ansible syntax check passes; `git status` is clean; `vault.yml` is tracked and encrypted (first line starts `$ANSIBLE_VAULT;`); no `.vault_pass` or rendered `config.json` tracked; `.vault_pass` mode is 600; no remote is configured (empty `git remote -v`). Never run the playbook with the real `herdr` binary.
