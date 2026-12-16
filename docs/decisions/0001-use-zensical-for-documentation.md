# ADR-0001: Use Zensical for documentation

- **Date:** 2026-12-16
- **Status:** Accepted
- **Deciders:** Repository owner

## Context

The repository needs a documentation site built from Markdown files versioned with the code. Material for MkDocs has been the common choice for this style of documentation, but it reaches end of life on 2027-05-05, after which it receives critical fixes only. Choosing a generator with a short support horizon would force a migration soon after setup.

Zensical is maintained by the team behind Material for MkDocs. It reads the existing `mkdocs.yml` format, renders Material-style markup such as admonitions, content tabs, code annotations, and Mermaid diagrams, and provides search, dark mode, navigation tabs, and code-copy behavior. It also implements the `awesome-nav` plugin natively, so navigation can live in `docs/.nav.yml` and pick up new pages automatically.

## Decision Drivers

- Maintained successor to Material for MkDocs with a support horizon beyond 2027-05-05.
- Compatibility with the familiar `mkdocs.yml` configuration format and Markdown extensions.
- Built-in support for native `awesome-nav` directory navigation without extra plugins.
- Minimal dependency footprint: no need for `mkdocs`, `mkdocs-material`, or `mkdocs-awesome-nav` packages.
- Simple local preview and strict build commands runnable through `uv`.

## Options Considered

### Option A: Zensical

The maintained successor to Material for MkDocs, using `mkdocs.yml` plus `docs/.nav.yml` for navigation and `zensical` for serve/build. Pros: actively maintained, same Material-style theme and Markdown extensions, native `awesome-nav`, no legacy MkDocs stack. Cons: younger project than MkDocs with a smaller ecosystem.

### Option B: Material for MkDocs

The established MkDocs theme. Pros: mature and widely documented. Cons: reaches end of life on 2027-05-05 and receives critical fixes only thereafter, creating a near-term migration burden; requires separate `mkdocs-material` and `mkdocs-awesome-nav` packages.

### Option C: No static site generator

Keep only root README files and Markdown pages without a navigation or search site. Pros: zero tooling. Cons: no search, no structured navigation, no rendered admonitions/diagrams, and poor discoverability as documentation grows.

## Decision

We choose **Option A** because Zensical is the maintained successor to Material for MkDocs, avoids a migration forced by Material's 2027-05-05 end of life, and natively supports the `mkdocs.yml` configuration and `awesome-nav` navigation this repository needs.

## Consequences

**Positive:**
- Documentation tooling remains maintained past the Material for MkDocs end-of-life date.
- Existing MkDocs/Material syntax, Markdown extensions, and `mkdocs.yml` configuration carry over.
- Navigation lives in `docs/.nav.yml` and new pages appear automatically without listing them in `mkdocs.yml`.
- Dependencies are limited to `zensical` and `pymdown-extensions`, installed through `uv`.

**Negative / Trade-offs:**
- Zensical is newer than MkDocs, so fewer community answers and third-party integrations exist.
- Contributors familiar with `pip install mkdocs-material` workflows must use `uv run --with-requirements docs/requirements.txt zensical ...` instead.

**Neutral:**
- The configuration file remains named `mkdocs.yml` for compatibility and tooling familiarity.
- Python 3.11 or newer is required to run the docs toolchain.

## References

- <https://zensical.org/>
- <https://lukasgeiter.github.io/mkdocs-awesome-nav/>
- <https://www.writethedocs.org/guide/docs-as-code/>
