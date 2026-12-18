# Plugins

This section is the home for information about this repository's Herdr plugins. Each plugin page covers what the plugin does, how to install it in Herdr, and how to configure it, including Ansible Vault variables, the playbook rendering workflow, and the runtime config file it produces.

| Plugin | Description |
|--------|-------------|
| [Telegram Notify](telegram-notify.md) | Sends a Telegram message when a coding agent finishes unseen work (`done`) or is blocked (`blocked`) and remains in that status for 5 minutes, enriched with task, latest-message, and blocked-screen details plus trigger origin and recent output for agents spawned by `trigger-action`. Includes installation and Ansible Vault configuration. |
| [Trigger Action](trigger-action.md) | Receives signed Grafana alert webhooks, matches firing alerts against ordered routes, spawns coding agents in configured Herdr workspaces with templated prompts, and records trigger origin for `telegram-notify`. Includes installation, Ansible Vault configuration, Grafana contact point setup, service startup, and panel use. |

## Adding a plugin

To create a new independently installable plugin in this monorepo, see [Add a New Plugin](../how-to/add-a-plugin.md). The general configuration reference for all plugin environment variables, manifest fields, and Ansible variables is in the [Configuration Reference](../reference/configuration.md).
