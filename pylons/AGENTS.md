# Pylons - Deterministic Architecture Record

Pylons stores shared architectural context, domain knowledge, and decisions. Keep documentation accurate or delete it. Source Code is Truth.

## Zones

| Zone | Holds |
|---|---|
| `manifests/` | `pylons.yaml` (the knob surface: closed keys, unknown keys fail) plus generated `rules.json`, `packages.json`, `vocabulary.json`, `ratchet.json`, `baseline.json`. Never hand-edit the generated files. |
| `plans/` | Active and archived plans (`plans/archive/`). Accepted plans carry typed `contract:` entries checked against code. |
| `quirks/` | One trap per document: Symptom, Cause, Resolution. Bodies are append-only under the history law. |
| `decisions/` | Architecture decision records (`decisions/proposals/` for drafts). Superseded decisions are deleted in the successor's change; no archive. |
| `conventions/` | Enforced team conventions; `enforced` ones must carry `enforced_by:`. |
| `domain/` | Entity documents (`domain/entities/`) and machine state charts; the map the engine links and checks. |
| `packages/` | Package manifests: what each component does, `depends_on:`, protected globs, exposes. |
| `investigations/`, `proposals/`, `references/`, `tickets/`, `prompts/`, `skills/` | Working records and reusable material; each zone indexes itself in its `AGENTS.md`. An audit folder appears when the first audit lands. |
| `templates/` | Scaffold sources for `pylon new` and `pylon import`. |
| `protocols/` | Agent protocols rendered by `pylon protocol` (`agent`, `reflect`). |
| `extensions/` | Local resolver extensions; `_`-prefixed subfolders are scratch. |
| `pylons-docs/` | Product reference for authors: pylons.yaml, parity spec, CI boundary, adopting guide. |

## Path Schemes

Pylons documents reference files with URI schemes, never machine paths.

| Scheme | Names | Behavior |
|---|---|---|
| `repo://<alias>/<path>` | Any file inside a project registered in `manifests/pylons.yaml` | Resolved against the project's base branch (`ref:` in `manifests/pylons.yaml` or package frontmatter, else `main`). |
| `repo://<alias>@<branch>/<path>` | In-flight code on a named branch | Naming only, never resolved against base branch. |
| `pylon://<path>` | Any Pylons document | Resolved relative to the Pylons root; a missing document fires `PYLON012`. |

## Rules

1. **Check before coding.** Run `pylon check <paths...>`, add `--plan <plan>` when you work that plan, or scan `plans/` for overlapping contracts.
2. **Use templates.** Scaffold new documents with `pylon new` or from `templates/`. Preserve frontmatter fields.
3. **Define typed contracts.** Contract entries require `kind` and `id`. Core kinds: `file`, `glob`, `symbol`, `route`, `cli`, `event`, `schema`, `tla`, `lean`. Enabled extensions in `manifests/pylons.yaml` add language kinds (`go-symbol`, `rust-item`, `ts-export`, `py-symbol`, `php-symbol`, `wp-hook`); `js-export`, and more; `pylon extensions schema` lists what your ledger enables.
4. **Keep decisions immutable in meaning.** A direction change means a new decision with `supersedes:` naming the old one, and the old file deleted in that same change. Controlled-language reflow is legal: every old word must survive, in order; deletions and reordering fire `PYLON074`.
5. **Keep quirks append-only.** Append new observations at the end. Sentence splits, link wraps, and new sections may carry the old words forward; removing or reordering them fires `PYLON075`.
6. **Change statuses with the command.** `pylon status <doc> <new-status>` validates the transition against the vocabulary and moves documents the vocabulary places elsewhere; hand-editing `status:` risks an illegal edge.
7. **Use Simplified Technical English (ASD-STE100).** Write direct technical English. Limit procedural sentences to 20 words and descriptive sentences to 25 words. Use active voice and present tense.
8. **Use closed vocabularies.** Frontmatter `status:` accepts only the values listed in `manifests/vocabulary.json`.
9. **Honor check grades.** `FORCED` (exit 1) stops work. `ADVISORY` (exit 0) informs and lets work proceed.
10. **Underscore directories are not content.** Any directory whose name starts with `_` (for example `extensions/_examples/`) is example or scratch space; the CLI never lints, indexes, lists, or dispatches anything under it.

## CLI Commands

- `pylon lint [--changed] [--doc-only] [--fix] [--update-baseline] [--allow-external-extensions] [--format=human|json|sarif]` - judge the ledger, or the staged docs, against every rule. Advisories exit 0; FORCED findings exit 1.
- `pylon contract <plan> [--format=human|json|sarif]` - resolve one plan's typed contracts against real code.
- `pylon check <paths...> [--plan <plan>] [--stop-block] [--format=human|json|sarif]` - ground-check specific paths before editing them. `--plan` holds that active plan as yours.
- `pylon brief [--budget <lines>] [--format=human|json]` - one-line orientation: root, projects, extensions, doc count.
- `pylon context <paths...> [--plan <plan>] [--preamble] [--format=human|json]` - load the docs and contracts that surround given paths.
- `pylon context --diff-since <ref> [--manifest]` - list surfaces whose code moved since a ref but whose docs did not.
- `pylon context --graph <package> [--depth N]` - compare a package's actual import graph against its declared `depends_on`.
- `pylon context --slice <plan> [--format=human|json]` - render the slice of the map one plan touches.
- `pylon staleness [--package <pkg>] [--fix]` - find documents past their zone's age gate.
- `pylon status <doc-path> <new-status> [--format=human|json]` - apply a legal status transition; moves documents the vocabulary places elsewhere.
- `pylon machine export <entity> --format tla [--out <path>]` - export a domain machine's state chart as a deterministic TLA+ skeleton.
- `pylon review plan <path>` - judge one plan's structure and contract entries.
- `pylon review postmortem [path] [--check-sources]` - judge quirk postmortems and verify their cited sources.
- `pylon review staleness [--package <pkg>] [--fix]` - the staleness pass as a review lens.
- `pylon review ratchet [--update]` - block when advisory counts rise above the recorded baseline.
- `pylon review rework [--window <period>] [--package <pkg>]` - measure fix and refactor churn over feat-changed paths.
- `pylon review trends [--window <period>] [--package <pkg>]` - reconstruct rule counts over ledger history.
- `pylon review history [--base <ref>]` - enforce the history rules (`PYLON074`, `PYLON075`, `PYLON076`) over a commit range.
- `pylon review merge-danger --body <file|-> [--base <ref>]` - validate a PR body's declared merge door against the derived blast radius.
- `pylon review release-surface --pinned-releases <dir> [--base <ref>]` - compare pinned release surfaces against HEAD.
- `pylon review gate-surface [--base <ref>]` - flag edits to the gates themselves.
- `pylon review annotations --from <file|-> [--path-prefix <p>]` - convert findings into GitHub check annotations for CI.
- `pylon harvest pr --diff <patch|-> [--metadata <json>]` - extract symbol and quirk candidates from a merged PR's diff.
- `pylon sync [--detached]` - fetch origin in the background and fast-forward when the tree is clean.
- `pylon review-brief <plan> [--stdout] [--base <ref>] [--validate <file> | --validate-resolutions <file>]` - generate a reviewer packet for a plan.
- `pylon protocol [list|<name>] [--template <path>]` - render an agent protocol (`reflect` is the hygiene pass; `agent` is the session loop).
- `pylon reflect [--template <path>]` - run the hygiene reflection protocol.
- `pylon extensions [list|schema]` - list enabled language extensions and their contract kinds.
- `pylon map [--type <t>] [--package <p>] [--tag <t>] [--status <s>] [--folder <dir>] [--query <q>] [--limit <n>] [--all]` - find documents by zone, status, or query.
- `pylon search <query> [--limit <n>] [--all]` - full-text query over the indexed ledger.
- `pylon gate pre-commit|pre-push` - the commit and push gates, callable directly; the shipped hooks exec these.
- `pylon gate code-pre-commit [--project <alias>]` - the code-repo gate: checks staged paths in a mapped repository against the ledger.
- `pylon manifest [rules|packages|product] [--check]` - write or verify the generated manifest schemas.
- `pylon doctor [--fix]` - health-check the ledger and its wiring.
- `pylon receipt [--last N] [--command <name>]` - print the serve-time audit trail, if the ledger opted in.
- `pylon self-update --from <dir> [--dry-run] [--force]` - apply a staged release, protecting user edits.
- `pylon self-update --rollback [--dry-run]` - restore the previous release from its backup.
- `pylon explain <rule_id>` - print one rule's semantics and fix hint.
- `pylon import <file.md>... [--type <t>] [--name <kebab>] [--profile okf] [--write]` - ingest outside documents as typed ledger drafts.
- `pylon install [--force]` - wire the gate hooks into this ledger's git repository.
- `pylon install --project <alias> [--force]` - wire a mapped code repository to this ledger: shim, local `core.hooksPath`, and `git config pylons.root`.
- `pylon init [dir]` - scaffold a fresh pylon.
- `pylon new <type> <name> [--title <t>] [--number]` - create a typed document from the ledger's own template.

## Exit codes

0 clean or advisory-only, 1 blocking findings, 2 usage error, 3 no ledger root.

Read the contents of @AGENTS.project.md
