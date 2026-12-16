# Install a Plugin in Herdr

This guide shows you how to add a plugin from this repository to your Herdr setup and prepare its configuration. Installing a plugin is a manual step; developing or cloning this repository does not install, link, or enable any plugin.

## Prerequisites

- Herdr 0.9.5 or newer.
- The repository is published at `Anton-beep/my-herdr-plugins`, because the install command fetches the plugin's GitHub subdirectory.
- Go 1.27.5 or newer is available so Herdr can run the manifest build command.
- Ansible and the local `ansible/.vault_pass` file are available for the configuration step.

## Steps

1. Install the plugin from its subdirectory in the repository:

   ```bash
   herdr plugin install Anton-beep/my-herdr-plugins/plugins/telegram-notify
   ```

   Herdr treats `plugins/telegram-notify` as the plugin root, runs the manifest build command `go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify`, and registers the `pane.agent_status_changed` event hook that runs `./bin/telegram-notify`.

2. Render the plugin's credentials before expecting notifications. Follow [Configure Telegram Notify Credentials](configure-telegram-notify.md) to fill the Ansible Vault values and run the playbook. The plugin reads `config.json` from the directory Herdr assigns to it, and fails each event with an error until valid credentials exist.

3. Verify the plugin config directory if needed without printing its contents:

   ```bash
   herdr plugin config-dir my-herdr-plugins.telegram-notify
   ```

   The rendered `config.json` lives in that directory with mode `0600`.

4. Trigger a notification by letting a coding agent finish work that Herdr reports as `done`. The plugin ignores `working`, `blocked`, `idle`, and `unknown` events. Changes to `config.json` take effect on the next event without restarting Herdr.

For more than one plugin, repeat the install command with each plugin's subdirectory, for example `Anton-beep/my-herdr-plugins/plugins/<name>`. See the [Configuration Reference](../reference/configuration.md) for exact manifest fields, environment variables, and config keys.
