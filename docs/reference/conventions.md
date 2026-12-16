# Conventions

This reference records the coding, packaging, secrets, and documentation conventions used across the repository.

## Repository layout

| Path | Rule |
|------|------|
| `plugins/<name>/` | One self-contained plugin per kebab-case directory. Its own Go module, manifest, source, tests, and README. |
| `ansible/` | Vault-encrypted credentials, inventory, configuration, playbook, and config templates. Ansible commands run from this directory. |
| `docs/` | Markdown documentation source. Build output is never committed. |
| `mkdocs.yml` | Zensical site configuration at the repository root. |
| Root `README.md` and `AGENTS.md` | Shared repository documentation. |

## Go conventions

- Standard library preferred; third-party dependencies are added only when explicitly requested.
- Module path pattern: `github.com/Anton-beep/my-herdr-plugins/plugins/<name>`.
- Command entrypoints live in `cmd/<name>/main.go` and stay thin: read the environment, load config, invoke an internal handler, and report errors.
- Reusable logic lives under `internal/<concept>/` packages with focused responsibilities.
- Tests are colocated with the code they cover in `*_test.go` files.
- Error messages wrap causes with `%w` where appropriate, name the config path or operation, and never echo credential values or token-bearing URLs.
- Plugin checks run from the plugin directory: `go test ./...`, `go vet ./...`, and `go build -trimpath -o bin/<name> ./cmd/<name>`.
- Built binaries under `plugins/*/bin/` are gitignored; `.gitkeep` files keep the directories present.

## Plugin packaging conventions

- A new plugin requires `herdr-plugin.toml`, a `README.md`, and tests for its behavior.
- The manifest `id` follows `my-herdr-plugins.<plugin-name>`; the directory name is kebab-case.
- The manifest declares `id`, `name`, `version`, `min_herdr_version`, `description`, `platforms`, build command, and event hooks.
- Build and runtime commands use paths relative to the plugin root and never reference files outside the plugin directory, because Herdr installs the plugin subdirectory as its own checkout.
- Plugins are independently installable and do not share a Go module or helper package.
- Installation, linking, and changes to the user's Herdr configuration are manual steps and happen only when explicitly requested.

## Versioning

- Plugins use Semantic Versioning (SemVer 2.0.0) with the format `MAJOR.MINOR.PATCH` (<https://semver.org/>).
- The source of truth is the manifest `version` field in `plugins/<name>/herdr-plugin.toml`. Every change to a plugin's code, manifest, or behavior bumps that version.
- New plugins start at `0.1.0`. While the version is below `1.0.0`, bump `MINOR` for features or behavior changes and `PATCH` for fixes. Reserve `MAJOR` increments for incompatible changes after `1.0.0`, and move to `1.0.0` when the plugin's behavior and config contract are considered stable.
- Documentation that quotes a plugin's version (for example `docs/plugins/<plugin>.md` and `docs/reference/configuration.md`) is updated in the same change as the manifest version bump.

## Secrets and Ansible conventions

- Credentials exist only as Ansible Vault-encrypted values in `ansible/group_vars/all/vault.yml`, edited with `ansible-vault edit`.
- `ansible/.vault_pass`, `ansible/.vault_pass.txt`, plaintext tokens, decrypted vault content, and rendered `config.json` files are never committed.
- Ansible playbooks query the config directory through the Herdr CLI (`herdr plugin config-dir <plugin-id>`) rather than hard-coding a path.
- Rendered config directories use mode `0700`; rendered `config.json` files use mode `0600`.
- Ansible verification uses temporary config directories and a fake `herdr_bin`, never the real Herdr binary or the user's real config directory.

## Documentation conventions

- Documentation is docs-as-code: Markdown files live in `docs/`, are versioned with the code, and change in the same commit as related code changes.
- Every page belongs to exactly one Diátaxis type: Tutorial (`docs/tutorials/`), How-to (`docs/how-to/`), Reference (`docs/reference/`), or Explanation (`docs/explanation/`). Plugin-specific installation and Ansible Vault configuration guides live together under `docs/plugins/`.
- Architecture documentation follows arc42 with one file per numbered section under `docs/architecture/arc42/`.
- Architecture decisions follow the MADR template and live under `docs/decisions/` with sequential `XXXX-kebab-case-title.md` filenames. Accepted ADRs are immutable; a superseding decision gets a new ADR and updates the old status.
- Diagrams are Mermaid fenced blocks inside Markdown; binary diagram images are not committed.
- Navigation is defined in `docs/.nav.yml` and per-directory `.nav.yml` files. `nav:` in `mkdocs.yml` is ignored by `awesome-nav` and is not used.
- Every directory listed in `docs/.nav.yml` has an `index.md`, and every `index.md` lists and links to all pages in its directory.
- New domain terms and acronyms are added to `docs/glossary.md` before being used in pages.
- Unfinished sections use the `!!! warning "TODO"` admonition instead of empty headings or placeholder prose.
- Documentation tooling uses `uv run --with-requirements docs/requirements.txt zensical ...`; `pip` steps and dependencies on `mkdocs`, `mkdocs-material`, or `mkdocs-awesome-nav` are not used.

## Writing style

- New lines begin only when a new paragraph begins or a different kind of information is introduced; sentences are not split across lines.
- Prose follows the Google developer documentation style for wording, capitalization, and terminology.
- Callout boxes use Markdown admonitions rather than raw blockquotes.
