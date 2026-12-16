# ADR-0002: Adopt Diátaxis and arc42 structure

- **Date:** 2026-12-16
- **Status:** Accepted
- **Deciders:** Repository owner

## Context

The repository needs documentation that serves both people learning the system and people maintaining or extending it. Without a structure, guides mix learning steps with configuration tables and design rationale, making pages hard to use for any single purpose. Architecture knowledge also needs a stable structure so future changes update the right place.

Diátaxis separates documentation into four categories: Tutorials (learning-oriented), How-to guides (task-oriented), Reference (information-oriented), and Explanation (understanding-oriented). arc42 provides eleven numbered sections for a complete architecture description, and MADR-style Architecture Decision Records capture significant decisions with context, options, and consequences. Mermaid diagrams stored as code keep diagrams versioned with the prose.

## Decision Drivers

- Each page should have one clear purpose and audience.
- Configuration data, step-by-step instructions, and rationale should not be mixed in the same file.
- Architecture documentation needs complete, predictable sections that are easy to keep current.
- Significant technical decisions need a durable, immutable log that future contributors can understand.
- Diagrams must be reviewable in version control alongside code.

## Options Considered

### Option A: Diátaxis + arc42 + MADR ADRs + Mermaid

Organize user documentation into `docs/tutorials/`, `docs/how-to/`, `docs/reference/`, and `docs/explanation/`; place architecture under `docs/architecture/arc42/` with one file per numbered section; record decisions under `docs/decisions/` using the MADR template; render diagrams as Mermaid blocks. Pros: clear page types, complete architecture template, decision history, and reviewable diagrams. Cons: more structure and discipline required than a flat documentation folder.

### Option B: Flat documentation folder

A small set of Markdown pages under `docs/` organized only by topic. Pros: low overhead. Cons: pages mix tutorials, reference, and rationale; architecture sections are easy to omit or duplicate; decisions are not recorded.

### Option C: External wiki

Store documentation in a separate wiki outside the repository. Pros: central editing interface. Cons: docs drift from code, review does not happen with changes, and no docs-as-code history.

## Decision

We choose **Option A** because Diátaxis gives each page a single purpose, arc42 provides a complete architecture checklist, and MADR ADRs preserve decision rationale, while all of it remains versioned Markdown with Mermaid diagrams in the repository.

## Consequences

**Positive:**
- Readers can find learning material, task steps, exact reference, and conceptual explanations in predictable places.
- Architecture changes have fixed arc42 sections to update.
- Decisions are immutable and traceable through numbered ADRs.
- Diagrams are text diffs reviewed with the code.

**Negative / Trade-offs:**
- Contributors must decide a page's Diátaxis type before writing and avoid mixing types.
- arc42 sections require maintenance when architecture changes, and unfinished sections need explicit TODO admonitions.

**Neutral:**
- A shared glossary in `docs/glossary.md` defines domain terms across all documentation layers.
- Navigation is configured in `docs/.nav.yml`, with ADRs sorted in ascending numeric order via `docs/decisions/.nav.yml`.

## References

- <https://diataxis.fr/>
- <https://diataxis.fr/map/>
- <https://docs.arc42.org/home/>
- <https://arc42.org/overview>
- <https://adr.github.io/madr/>
- <https://c4model.com/>
- <https://mermaid.js.org/intro/>
