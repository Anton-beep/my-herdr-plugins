# Conventions

This reference records the coding, packaging, secrets, and documentation conventions used across the repository.

## Repository layout

| Path | Rule |
|------|------|
| `plugins/<name>/` | One plugin per kebab-case directory: manifest, source packages, tests, and README. Its Go packages belong to the repository-root module; no nested `go.mod`, `go.sum`, or `vendor/`. |
| `shared/` | Shared Go packages (`configfile`, `atomicfile`, `executil`, `agentorigin`, `agentoutput`, `telegram`) inside the root module. |
| `go.mod` | The single root Go module `github.com/Anton-beep/my-herdr-plugins` for all plugin and shared packages. |
| `ansible/` | Vault-encrypted credentials, inventory, configuration, playbook, and config templates. Ansible commands run from this directory. |
| `docs/` | Markdown documentation source. Build output is never committed. |
| `mkdocs.yml` | Zensical site configuration at the repository root. |
| Root `README.md` and `AGENTS.md` | Shared repository documentation. |

## Go conventions

- Standard library preferred; third-party dependencies are added only when explicitly requested.
- Single module path: `github.com/Anton-beep/my-herdr-plugins`, with plugin packages at `.../plugins/<name>/...` and shared packages at `.../shared/...`.
- Command entrypoints live in `cmd/<name>/main.go` and stay thin: read the environment, load config, invoke an internal handler, and report errors.
- Reusable logic lives under `internal/<concept>/` packages with focused responsibilities; helpers reusable across plugins live under `shared/<concept>/`.
- Tests are colocated with the code they cover in `*_test.go` files.
- Package checks run from the repository root (`go test ./...`, `go vet ./...`) or from a plugin or `shared/` directory, where Go resolves the root `go.mod` upward.
- Plugin builds run from the plugin directory: `go build -trimpath -o bin/<name> ./cmd/<name>`.
- Do not add nested `go.mod`, `go.sum`, or `vendor/` directories under `plugins/`; shared helpers exist only under `shared/` in the root module.
- Built binaries under `plugins/*/bin/` are gitignored; `.gitkeep` files keep the directories present.

## Plugin packaging conventions

- A new plugin requires `herdr-plugin.toml`, a `README.md`, and tests for its behavior.
- The manifest `id` follows `my-herdr-plugins.<plugin-name>`; the directory name is kebab-case.
- The manifest declares `id`, `name`, `version`, `min_herdr_version`, `description`, `platforms`, build command, and event hooks.
- Manifest build and runtime commands use paths relative to the plugin root. They rely on Herdr's managed checkout retaining the repository root, so Go resolves the root `go.mod` when the build runs in `plugins/<name>/`.
- Plugins are independently installable and keep separate manifests, ids, config/state directories, versions, and enable/disable controls; they share Go packages directly from the root module's `shared/` directory.
- Installation, linking, and changes to the user's Herdr configuration are manual steps and happen only when explicitly requested.

## Versioning

- Plugins use Semantic Versioning (SemVer 2.0.0) with the format `MAJOR.MINOR.PATCH` (<https://semver.org/>).
- The source of truth is the manifest `version` field in `plugins/<name>/herdr-plugin.toml`. Every change to a plugin's code, manifest, or behavior bumps that version.
- New plugins start at `0.1.0`. While the version is below `1.0.0`, bump `MINOR` for features or behavior changes and `PATCH` for fixes. Reserve `MAJOR` increments for incompatible changes after `1.0.0`, and move to `1.0.0` when the plugin's behavior and config contract are considered stable.
- Documentation that quotes a plugin's version (for example `docs/plugins/<plugin>.md` and `docs/reference/configuration.md`) is updated in the same change as the manifest version bump.

## Secrets and Ansible conventions

- Credentials exist only as Ansible Vault-encrypted values in `ansible/group_vars/all/vault.yml`, edited with `ansible-vault edit`.
- Non-secret Ansible variables are grouped by plugin in `ansible/group_vars/all/<plugin>.yml`; variables shared by all plugins live in `ansible/group_vars/all/vars.yml`; secrets remain in `ansible/group_vars/all/vault.yml`.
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
