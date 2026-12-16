# 07 Deployment View

## Environments

| Environment | Location | Purpose | Components |
|-------------|----------|---------|------------|
| Local development | Linux/WSL2 workstation | Develop, build, and test plugins and documentation. | Go toolchain, Ansible core, `uv` + Zensical, temporary config directories and fake `herdr_bin` for verification. |
| User runtime | Herdr installation on Linux or macOS | Run installed plugins and deliver notifications. | Herdr runtime plus the installed `telegram-notify` plugin checkout and binary; rendered `config.json` in Herdr's plugin config directory. |
| External service | Internet | Receive and deliver Telegram messages. | Telegram Bot API and the user's Telegram chat. |
| Documentation preview | Local workstation | Preview docs at `http://localhost:8000`. | `uv run --with-requirements docs/requirements.txt zensical serve`. |

There are no staging or production servers managed by this repository.

## Deployment artifacts

| Artifact | Produced by | Destination / lifecycle |
|----------|-------------|-------------------------|
| Plugin checkout | Herdr installation from `Anton-beep/my-herdr-plugins/plugins/telegram-notify` (manual, after publishing) | Herdr-managed plugin directory. Not performed by repository development commands. |
| `bin/telegram-notify` | Herdr build command or local `go build -trimpath -o bin/telegram-notify ./cmd/telegram-notify` | Inside the plugin checkout; gitignored build output. |
| `config.json` | `ansible-playbook playbook.yml` from `ansible/` | Directory reported by `herdr plugin config-dir my-herdr-plugins.telegram-notify`, mode `0600`, directory mode `0700`. |
| Static documentation site | `uv run --with-requirements docs/requirements.txt zensical build --strict` | `site/` in the working tree; gitignored and never committed. |

## Deployment flow

```mermaid
graph LR
    subgraph Workstation["Developer workstation"]
        Repo["Git repository checkout"]
        Build["Go build / tests"]
        Ansible["Ansible playbook + vars + Vault vars"]
        Docs["Zensical docs build/serve"]
        Repo --> Build
        Repo --> Ansible
        Repo --> Docs
    end
    subgraph HerdrHost["User Herdr runtime"]
        PluginDir["Plugin checkout<br/>plugins/telegram-notify"]
        Binary["bin/telegram-notify"]
        Config["HERDR_PLUGIN_CONFIG_DIR/config.json"]
        PluginDir --> Binary
        Config --> Binary
    end
    Repo -->|manual plugin install| PluginDir
    Build -.->|same build command| Binary
    Ansible -->|renders via herdr CLI| Config
    Binary -->|HTTPS sendMessage| Telegram["Telegram Bot API"]
```

## Operational notes

- The plugin has no service to start or stop. Herdr launches the binary per matching event, and each run reads `config.json` fresh. A `done` event keeps its event-hook process alive for the 5-minute delay before the final state check and notification.
- Credential rotation consists of editing the vault file and re-running the playbook; no Herdr restart is required.
- Real plugin installation and any change to the user's Herdr configuration remain manual and explicitly requested actions.
- Ansible verification and local development must use temporary config directories and a fake `herdr_bin`.

!!! warning "TODO"
    Publishing to GitHub, plugin release versioning, CI/CD automation, and rollback procedures are not defined yet. Add them here when a remote and release process exist.
