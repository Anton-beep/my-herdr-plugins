# Configure Trigger Action

This guide shows you how to configure the `trigger-action` plugin so Grafana can deliver signed alert webhooks to a local systemd user service that spawns coding agents in Herdr or ignores selected alerts, and so `telegram-notify` can report the spawned agent's trigger origin and output in Telegram. It covers storing the HMAC secret in Ansible Vault, creating prompt files, editing non-secret routes, running the Ansible playbook, configuring the Grafana contact point, starting the service through Herdr, and opening the read-only TUI panel.

## Prerequisites

- Herdr 0.9.5 or newer is installed on Linux and the plugin is installed manually, for example with `herdr plugin install Anton-beep/my-herdr-plugins/plugins/trigger-action`.
- Ansible core 2.22.1 or newer is installed, the `herdr` CLI is on your `PATH` or passed through `herdr_bin`, and the gitignored `ansible/.vault_pass` file matches the committed vault file.
- `openssl` is available to generate the HMAC secret.
- A default Herdr session exists when you start the service; only the default session and its `HERDR_SOCKET_PATH` are supported.

## Steps

1. Create the prompt file referenced by your routes under `ansible/prompts/`. This directory is gitignored, and no real prompt content is committed. The default configuration route references `investigate-generic.md`, so create `ansible/prompts/investigate-generic.md` or change the route's `prompt_file` to a file you create:

   ```bash
   mkdir -p ansible/prompts
   ```

   Write a Go `text/template` body such as `# Investigate {{ .labels.alertname }}` with the event fields you need. The playbook copies each file's basename into `$HERDR_PLUGIN_CONFIG_DIR/prompts/` with directory mode `0700` and file mode `0600`. A missing runtime prompt file fails service startup when a route references it.

2. Store the Grafana webhook HMAC secret in Ansible Vault. From the repository root, generate a value and open the encrypted vault:

   ```bash
   cd ansible
   openssl rand -hex 32
   ansible-vault edit group_vars/all/vault.yml
   ```

   Set `vault_grafana_webhook_hmac_secret` to the generated value and save the file. Do not commit the generated value, `ansible/.vault_pass`, or decrypted vault content.

3. Edit the non-secret variables in `group_vars/all/trigger-action.yml` (relative to `ansible/`) for your machine:

   - `trigger_action_routes` is the ordered route list. Each route has `match`, `action`, and optional `params`. Put specific label-matching routes before a catch-all route (`match: {}` or omitted `match`), because routes are evaluated in order and the first match wins. Use `action: "ignore"` with no params to accept matching alerts without spawning an agent; the default configuration has two ignore routes matching the opal-vpn scan-cardinality alert titles before the catch-all spawn route.
   - `trigger_action_systemd_user_dir` is the systemd user unit directory.
   - `trigger_action_plugin_id` is the plugin id used for config discovery and the launcher path.
   - The shared `herdr_agent_origin_dir` variable in `ansible/group_vars/all/vars.yml` sets the origin-record directory (default `$XDG_STATE_HOME/my-herdr-plugins/agent-origins` or `$HOME/.local/state/my-herdr-plugins/agent-origins`). `trigger-action` records each spawned agent's trigger there and `telegram-notify` reads it.

   Single-use runtime defaults are hardcoded in `ansible/templates/trigger-action-config.json.j2`: `listen_addr` (`10.44.0.12:8787`), `webhook_path` (`/webhooks/grafana`), `grafana.signature_header` (`X-Grafana-Alerting-Signature`), `grafana.timestamp_header` (`""`), and `grafana.timestamp_max_skew_seconds` (`300`). Edit that template to change them. The launcher path is computed in `ansible/templates/herdr-trigger-action-plugin.service.j2`.

   For each `spawn_agent` route, edit `workspace` (the exact Herdr workspace label), `cwd` (an absolute existing directory), `agent_kind`, and `prompt_file` (a filename relative to the runtime prompts directory). The default route uses `opal-vpn`, `/home/usr/1progr/1MY/opal-vpn`, `pi`, and `investigate-generic.md`. The default `cwd` is `/home/usr/1progr/1MY/opal-vpn`; create that directory on the machine running Herdr or edit the route's `cwd` to an existing absolute directory, otherwise the first matching alert fails preparation and returns HTTP 500.

4. Run the playbook from `ansible/` to render everything:

   ```bash
   ansible-playbook playbook.yml
   ```

   To run only the trigger-action tasks, use `ansible-playbook playbook.yml --tags trigger-action`. The playbook asserts that `vault_grafana_webhook_hmac_secret` and `trigger_action_routes` are non-empty, creates the shared `herdr_agent_origin_dir` directory with mode `0700`, calls `herdr plugin config-dir my-herdr-plugins.trigger-action`, writes `config.json` with mode `0600` in the config directory with mode `0700`, creates the runtime prompts directory with mode `0700`, copies prompt files with mode `0600`, renders `$XDG_CONFIG_HOME/systemd/user/herdr-trigger-action-plugin.service` (default `~/.config/systemd/user/herdr-trigger-action-plugin.service`) with mode `0644`, and runs `systemctl --user daemon-reload` when the unit changed. The playbook never enables, starts, or restarts the service.

5. Verify that the rendered files and unit exist without printing the config contents:

   ```bash
   config_dir="$(herdr plugin config-dir my-herdr-plugins.trigger-action)"
   systemd_dir="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
   state_home="${XDG_STATE_HOME:-$HOME/.local/state}"
   origin_dir="$state_home/my-herdr-plugins/agent-origins"
   stat -c '%a %n' "$origin_dir" "$config_dir" "$config_dir/config.json" "$config_dir/prompts" "$systemd_dir" "$systemd_dir/herdr-trigger-action-plugin.service"
   ```

   The shared origin directory, config directory, prompts directory, and systemd user directory should report `700`; `config.json` and copied prompt files should report `600`; the unit file should report `644`.

6. Configure the Grafana webhook contact point:

   1. In Grafana, open **Alerts & IRM** → **Alerting** → **Notification configuration** → **Contact points**.
   2. Add a contact point and select **Webhook** as the integration type.
   3. Set **URL** to `http://10.44.0.12:8787/webhooks/grafana` by default, or use the `listen_addr` and `webhook_path` values configured in `ansible/templates/trigger-action-config.json.j2`. The default `10.44.0.12:8787` binds the EasyTier VPN interface; adjust it and the firewall if Grafana runs elsewhere.
   4. Set the HTTP method to **POST**.
   5. Set **HMAC Signature Secret** to the exact value stored in `vault_grafana_webhook_hmac_secret`.
   6. Set **HMAC Signature Header** to `X-Grafana-Alerting-Signature` by default, or the `grafana.signature_header` value configured in `ansible/templates/trigger-action-config.json.j2`.
   7. Leave **Timestamp Header** empty while `grafana.timestamp_header` is empty in `ansible/templates/trigger-action-config.json.j2`. If you set it in the template, enter the same header name in Grafana; the plugin requires a Unix-seconds timestamp in that header and verifies the HMAC over `timestamp + ":" + body`, rejecting timestamps outside the configured skew.
   8. Save the contact point and route your alerts to it through the notification policy or the alert rule's contact point selection. Only firing alerts are processed; resolved alerts are ignored.

7. Start or restart Herdr so the startup hook runs `./bin/trigger-action ensure-service`. The hook writes `$HERDR_PLUGIN_STATE_DIR/run-service.sh` with mode `0700` and runs `systemctl --user restart herdr-trigger-action-plugin.service`, which starts the service even though the unit is not enabled. After later changes to `config.json`, prompt files, or the unit, either restart Herdr or run the manual restart:

   ```bash
   systemctl --user restart herdr-trigger-action-plugin.service
   ```

   A manual restart works only after the launcher exists from a Herdr startup hook run. `serve` loads config and prompt templates once at startup, so changes require this restart.

8. Inspect the service log and confirm the webhook server started without errors:

   ```bash
   journalctl --user -u herdr-trigger-action-plugin.service -f
   ```

   Log lines use the prefix `trigger-action: `. The service exits with status 0 when the default Herdr socket disappears or when it receives `SIGTERM`/`SIGINT`, and exits with status 1 on startup or runtime errors.

9. Open the read-only TUI panel from Herdr:

   ```bash
   herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers
   ```

   The manifest entrypoint defaults to placement `overlay`. Override placement with `--placement split|tab|zoomed|popup|overlay`, for example:

   ```bash
   herdr plugin pane open --plugin my-herdr-plugins.trigger-action --entrypoint triggers --placement split
   ```

   The panel requires only `HERDR_PLUGIN_STATE_DIR`, which the Herdr plugin pane environment provides. It is read-only: it never reads `config.json`, triggers or cancels actions, edits config, or writes state. It adds no HTTP endpoint or listener and changes no Herdr configuration or keybindings.

   - **Triggers** shows the active trigger (`Grafana webhook`), its endpoint and service state, optional `schedule`/`next_check` fields (`schedule: event-driven — no next check` for the current webhook), and when it last fired.
   - **Routes** shows the active routes in evaluation order with their zero-based route numbers, match criteria, action, and params. The panel displays the config the running service loaded, so config or route edits appear only after the service restarts; prompt content is never stored or displayed.
   - **Events** shows the newest 20 outcomes for the current service run, newest first, with route/action attribution and sanitized error text when present.

   The panel polls the snapshot every second and reloads immediately on `r`. The header shows `● running` while the last heartbeat is at most 15 seconds old and `○ offline/stale` after that. Press `?` to list all keybindings and `esc` to close help.

   Troubleshooting while using the panel:

   - `no runtime snapshot yet`: `serve` has not written `$HERDR_PLUGIN_STATE_DIR/runtime_state.json` yet. Check the service log, fix any startup error, and start or restart the service; the panel keeps polling and clears the frame once a valid snapshot appears.
   - `snapshot error`: the snapshot is missing, corrupt, has an unsupported version, or cannot be read. If a valid snapshot was already loaded, the panel keeps it visible under an error banner with a `last valid` age. Check the service log for `write runtime snapshot` errors and restart the service to rewrite the snapshot; a later valid load clears the banner.
   - `offline/stale` badge: the service stopped or the default Herdr session ended. The last snapshot remains visible; check the service log and restart Herdr or run `systemctl --user restart herdr-trigger-action-plugin.service`.
   - `pane too small`: resize the pane to at least `50x10`; panes 100 columns or wider show list and detail side by side, and narrower panes stack them.

## Safe verification of playbook changes

Do not test playbook changes against your real Herdr configuration or real systemd user state. Use temporary config and state directories, a fake `herdr_bin` that prints a temporary config directory, a fake `systemctl` executable ahead of `PATH`, and a temporary unit destination. The playbook's `trigger_action_systemd_user_dir` variable overrides the unit destination, and `HOME`/`XDG_*` determine the state directory. Remove temporary directories after stopping the test service.

See the [Trigger Action Reference](../reference/trigger-action.md) for the exact config keys, route matching, template fields, prompt resolution, HMAC behavior, status codes, dedupe state, runtime snapshot schema, TUI panel keybindings and failure states, `spawn_agent` and `ignore` actions, and Ansible variables.
