# Agent Guide

This repository holds personal Herdr plugins. Each plugin is self-contained under `plugins/<name>/` and can be installed independently by Herdr.

## Layout

- `plugins/<name>/` — one plugin: `herdr-plugin.toml`, `cmd/`, `internal/`, tests, and `README.md`. Its Go packages belong to the repository-root module; no nested `go.mod`, `go.sum`, or `vendor/`.
- `shared/` — shared Go packages (`configfile`, `atomicfile`, `executil`, `agentorigin`, `agentoutput`, `telegram`) inside the root module.
- `go.mod` — the single Go module `github.com/Anton-beep/my-herdr-plugins` for all plugins and shared packages.
- `ansible/` — Ansible Vault-encrypted credentials and the playbook that renders plugin configs into Herdr's plugin config directory.
- Root `README.md` and `AGENTS.md` — shared documentation only.

## Development

- Prefer the Go standard library; avoid third-party dependencies unless asked.
- Keep tests colocated with the code they cover, and run `go test ./...` and `go vet ./...` from the repository root or from the plugin directory. Verify a build with `go build -trimpath -o bin/<name> ./cmd/<name>`.
- Do not create nested `go.mod` files or vendor copied shared code; shared packages live under `shared/` in the root module and are imported directly.
- Do not create a remote, push, install or link plugins, or modify the user's Herdr configuration unless explicitly asked.

## Ansible

- Keep non-secret variables split by plugin in `ansible/group_vars/all/<plugin>.yml`; shared variables live in `ansible/group_vars/all/vars.yml`.
- Store secrets only in Ansible Vault (`ansible/group_vars/all/vault.yml`, edited with `ansible-vault edit`). Never commit `ansible/.vault_pass`, plaintext tokens, decrypted vault content, or rendered `config.json` files.
- Run Ansible commands from `ansible/`. Verification must use temporary config directories and a fake `herdr_bin`, never the real `herdr` binary or the user's real config directory.
- Add an Ansible variable only when its value is used more than once in templates; if it is used only once, hardcode it in the template. This rule should be ignored for some values which are likely to be changed, even if used only once (for example, ip address and port of a server, username, login, etc.)

## Adding a plugin

A new plugin needs a `herdr-plugin.toml` manifest with a build command, a `README.md`, and tests for its behavior. Keep its manifest, build command, packages, and README under `plugins/<name>/`; all Go packages belong to the repository-root module and import `shared/` directly.

## Versioning

Agents must bump the affected plugin's `version` whenever they change that plugin. For the versioning format and how to choose the bump, see [Versioning](docs/reference/conventions.md#versioning).

## Writing

- Create a new line only when a new paragraph begins or a different kind of information is introduced. Do not insert new lines in the middle of a sentence.

## Documentation System

This repository uses a **docs-as-code** documentation system built with [Zensical](https://zensical.org/). All documentation lives under `docs/` as Markdown files and is versioned with the code.

### Structure overview

| Path | Purpose |
|------|---------|
| `docs/plugins/` | Plugin pages covering installation, Ansible Vault variables, and config rendering |
| `docs/tutorials/` | Learning-oriented guides (Diátaxis: Tutorial) |
| `docs/how-to/` | Task-oriented step-by-step guides (Diátaxis: How-to) |
| `docs/reference/` | Accurate, complete technical reference (Diátaxis: Reference) |
| `docs/explanation/` | Conceptual understanding, design rationale (Diátaxis: Explanation) |
| `docs/architecture/arc42/` | arc42 architecture documentation (11 sections) |
| `docs/architecture/diagrams/` | C4 and other Mermaid diagrams |
| `docs/decisions/` | Architecture Decision Records (ADRs) |
| `docs/runbooks/` | Operational procedures |
| `docs/glossary.md` | Shared ubiquitous language |
| `docs/.nav.yml` | Navigation tree, per directory (new pages are picked up automatically) |
| `mkdocs.yml` | Site configuration, read by Zensical |
| `docs/requirements.txt` | Python packages needed to build the docs, installed by `uv` |

### How to preview the docs locally

```bash
# uv resolves docs/requirements.txt and runs the command — no virtualenv to activate
uv run --with-requirements docs/requirements.txt zensical serve
# Open http://localhost:8000
```

### How to build the static site

```bash
uv run --with-requirements docs/requirements.txt zensical build --strict
# Output is in site/ — do not commit this directory
```

### Reference documentation

The rules below are a summary, not the authority. When a documentation decision is genuinely unclear — a page that fits two Diátaxis types, an arc42 section whose boundary is arguable, a contested ADR — read the primary source before deciding, and write the reasoning down in the page or ADR so the next person does not have to redo it.

| Topic | Source |
|-------|--------|
| Docs-as-code | <https://www.writethedocs.org/guide/docs-as-code/> |
| Diátaxis | <https://diataxis.fr/> · [map](https://diataxis.fr/map/) |
| arc42 | <https://docs.arc42.org/home/> · [template overview](https://arc42.org/overview) |
| ADRs | <https://adr.github.io/> · [MADR](https://adr.github.io/madr/) · [Nygard's original post](https://cognitect.com/blog/2011/11/15/documenting-architecture-decisions) |
| C4 model | <https://c4model.com/> |
| Mermaid | <https://mermaid.js.org/intro/> |
| Zensical | <https://zensical.org/> · [awesome-nav](https://lukasgeiter.github.io/mkdocs-awesome-nav/) |
| Markdown extensions | <https://python-markdown.github.io/extensions/> |
| Prose style | <https://developers.google.com/style> |

### Rules for agents and contributors

1. **Diátaxis discipline.** Before writing a page, decide: is this a Tutorial, How-to, Reference, or Explanation? Put it in the matching folder. Never mix types. When a page genuinely straddles two, read the [Diátaxis map](https://diataxis.fr/map/) before inventing a third category.

2. **One ADR per significant decision.** If you make an architectural choice (framework, pattern, storage engine, protocol, etc.) that future developers should understand, create a new ADR in `docs/decisions/` following the MADR template already used there. Number it sequentially. Update `docs/decisions/index.md`.

3. **Update nav.** When you add a new page, add it to `docs/.nav.yml` in the correct section. A `nav:` block in `mkdocs.yml` is ignored by `awesome-nav`, so a page listed only there never shows up. New ADRs need no entry at all — they appear automatically in numeric order.

4. **Diagrams as code.** All diagrams must be Mermaid fenced blocks inside Markdown. Never commit PNG/SVG binary diagram files.

5. **Keep arc42 current.** When you change the architecture (new component, new integration, new deployment target, changed data flow), update the relevant arc42 section(s) in `docs/architecture/arc42/`.

6. **Glossary first.** When you introduce a domain term or project-specific acronym in any doc, add it to `docs/glossary.md` first, then link to it.

7. **No dead index pages.** Every `index.md` must list and link to all pages in its directory. Update it whenever you add or remove a page in that directory.

8. **TODO blocks.** If you create a page but cannot fill a section, use the following. Never leave empty sections or placeholder text outside of a TODO admonition.
   ```
   !!! warning "TODO"
       Describe what is missing and why.
   ```

9. **uv and Zensical only.** Run every docs command through `uv run --with-requirements docs/requirements.txt …` followed by `zensical`. Do not add `pip install` steps, and do not add `mkdocs`, `mkdocs-material` or `mkdocs-awesome-nav` as dependencies: Material for MkDocs reaches end of life on 2027-05-05 and Zensical replaces it, providing the theme and the `awesome-nav` plugin itself.
