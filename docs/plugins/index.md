# Plugins

This section is the home for information about this repository's Herdr plugins. Each plugin page covers what the plugin does, how to install it in Herdr, and how to configure it, including Ansible Vault variables, the playbook rendering workflow, and the runtime config file it produces.

| Plugin | Description |
|--------|-------------|
| [Telegram Notify](telegram-notify.md) | Sends a Telegram message when a coding agent remains finished and unseen (`done` status) for 5 minutes. Includes installation and Ansible Vault configuration. |

## Adding a plugin

To create a new self-contained plugin in this monorepo, see [Add a New Plugin](../how-to/add-a-plugin.md). The general configuration reference for all plugin environment variables, manifest fields, and Ansible variables is in the [Configuration Reference](../reference/configuration.md).
