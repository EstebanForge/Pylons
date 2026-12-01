# Pylons Roadmap

**Rule for agents and maintainers:** this file lists unshipped work only. When an item here ships, delete it from this file in the same change and record it at the top of `docs/CHANGELOG.md` in the source repository. Do not mark items done in place; shipped work lives in the changelog, not here.

Features carry no order. Pull any feature forward when demand asks; list position implies no sequence.

Pylons operates as an automated governance and review engine; `pylon` is its CLI.

## Determinism Design Constraint

All features, rules, and commands in Pylons and the `pylon` CLI must be 100% deterministic. Enforcement relies strictly on AST parsing, static YAML schemas, git commit timestamps, and exact set intersections. No non-deterministic model calls or probabilistic heuristics run inside the engine. This guarantees identical, reproducible execution across local pre-commit hooks, developer CLIs, and CI automation.

## Future Directions

### enforcement-hardening

Agreed 2026-11-23 and deferred. Nothing here is scheduled. Every gate runs on one clone, and git lets the client skip each one: `--no-verify`, `PYLON_HOOKS_OPTIONAL=1` with no binary, an unset `core.hooksPath`, and plumbing commits. The items below close what a local gate can close and add the server check for the rest. Each item carries its design, its tests, and its known limits, so work can start without new research. Code paths are left out on purpose; read the engine first. Dependencies sit under **Needs** and are the only ordering.

#### code-repo-gate
- **Problem**: A mapped code repository has no gate of its own. `pylon check` is advice that a session can skip, and the pylon lives in another repository.
- **Design, CI**: Run `pylon check` over the changed paths of a pull request in the code repository, with the ledger beside it. This path cannot be skipped.
- **Design, local**: `pylon install --project <alias>` writes a shim into that repository, sets its local `core.hooksPath`, and reuses the hooks-path conflict error and the chain line. A `gate code-pre-commit --project <alias>` stage turns staged paths into `repo://` targets and runs `check`.
- **Pointer**: `git config --local pylons.root <path>` in the code repository. It is not committed. No pointer means warn and pass. A pointer without a binary fails closed.
- **Not in scope**: A global `core.hooksPath` or `init.templateDir` dispatcher. It takes over hooks that belong to other tools.
- **Needs**: The server boundary gives the CI path its workflow.

#### enforced-by-pointer
- **Problem**: A convention can carry `status: enforced`, but no rule asks for proof that something enforces it.
- **Design**: A frontmatter key `enforced_by:` on conventions. It holds a list of `repo://` URIs. One `FORCED` rule fires when `status: enforced` has no pointer, or when a pointer does not resolve. Reuse the `file` contract resolver. Register the key in the frontmatter keys of the vocabulary and in the convention template, or the unknown-key rule fires.
- **Tests**: Fail first on a missing key and on a dead pointer. Pass on a pointer that resolves.
- **Not in scope**: Running the rule files. They run in the CI of the code repository. The ledger proves that the file exists.
- **Needs**: Nothing.

### guardrails-proof-and-recovery

Agreed 2026-11-26 and deferred. Nothing here is scheduled. These items extend static guardrails, contract proof strictness, audit observability, and rollback recovery inside Pylons' deterministic offline boundary (complements `enforcement-hardening` above, which already covers `server-boundary`, `no-verify-guard`, `bypass-marker`, `history-aware-rules`, `enforced-by-pointer`, and `code-repo-gate`). Code paths are left out on purpose; read the engine first.

#### quirk-guard-pointer
- **Problem**: `PYLON028` checks that `guard:` on an active quirk over 30 days old is one of `lint-rule`, `convention`, `test`, or `accepted-risk`. A quirk can claim `guard: test` or `guard: lint-rule` without pointing to a real test or rule, so the guard rots into an unverified claim.
- **Design**: Extend `PYLON028` (or add a companion `FORCED` rule) so `guard: test` and `guard: lint-rule` require a non-empty `guardrail:` (or `verified_by:`) pointer that resolves against tracked project sources via the `file` or `symbol` contract resolver. Require `guard: convention` to resolve a `pylon://conventions/` target. Keep `guard: accepted-risk` pointer-free, with an optional `links:` entry to an accepted decision. Update `manifests/rules.json` and `manifests/vocabulary.json` if new keys or rules are added.
- **Tests**: Fail first on an active quirk over 30 days old with `guard: test` and an empty or dead pointer, and on `guard: convention` without a resolving convention link. Pass when the pointer resolves or `guard: accepted-risk` is set.
- **Not in scope**: Running the referenced test or lint rule from `pylon`. The code repository CI runs it.
- **Needs**: Nothing.

#### contract-assumptions
- **Problem**: A stable contract carries `verified_by:` or `falsified_by:`, but the proof stands on unstated ground. A test proves the promise only while the dependency pin, the config, and the touched code stay still. When that ground moves, the proof dies without a trace, and PYLON040 never asks again because the pointer still resolves.
- **Design, key**: Add `assumptions:` to contract entries in plans, beside `verified_by:` and `falsified_by:`. Each entry is a ref the engine resolves (`repo://`, `path::symbol`, `pylon://`) or a non-empty prose string for ground that has no address: a dependency pin, a locale, a feature flag. Register the key in `manifests/vocabulary.json` for the plan type and add an example to the plan template, or the unknown-key rule fires.
- **Design, rules**: Two new rules with the next free IDs. A grammar rule, `FORCED`: every entry is a resolvable ref or a non-empty prose string; anything else fails closed as a frontmatter finding. A provenance rule, `ADVISORY`: `assumptions:` on a contract entry with no proof pointer means the assumptions describe a proof that does not exist.
- **Design, staleness**: The reference pass grades assumption refs like every other ref: `verified`, `dead` (git history proves it existed and the tree no longer has it), or `unknown`. A ref that grades `dead` on an assumption emits a third rule, `ADVISORY`, naming the contract, the assumption, and the fix: re-prove the claim or re-point the assumption. The rule rides the existing surfaces: gate lint on changed documents, `review staleness` on the staged set, `--all` on the corpus. Under `strict_proofs` (strict-contract-proof), the dead-assumption rule joins the promotion set to `FORCED`.
- **Choice**: Prose entries are allowed although nothing can grade them. Refusing them pushes assumptions into the body text, where no pass reads them and nothing notices when the ground moves. Recorded and ungraded beats unrecorded. Refs exist for every assumption that has an address.
- **Tests**: Fail first on an empty string entry and on an entry that is neither ref nor prose. Advisory on `assumptions:` beside a contract with no pointer. The staleness pass grades a moved assumption target `dead` and emits the advisory; a `verified` target stays silent; prose entries never enter grading; shallow clones never grade dead. `manifest rules` regeneration stays byte-stable after the catalog change.
- **False blocks**: A rename grades the old path `dead` until the contract names the new path. That is the trigger working: the reviewer re-points the assumption or re-proves the claim. The rule shares one grade path with the reference pass, so it adds no new false-positive class.
- **Known limits**: The engine proves a ref exists, never that its meaning still matches. `config/flags.yaml` alive does not prove the flag kept its behavior; the reviewer owns that judgment. Prose assumptions are claims the engine records and cannot check.
- **Not in scope**: Running the proof (the QA suite owns it), parsing prose into machine checks, environment tracking, and any stored verification state. A changed assumption is computed at check time, never written back.
- **Needs**: Nothing. The ref parser, the reference pass, and the rule catalog exist.

#### ledger-trend-export
- **Problem**: `pylon review ratchet` checks current advisory counts against a snapshot, and `pylon review utility` reads local `.git/` injection telemetry, but teams have no deterministic way to inspect rule hit rates, ratchet burn-down, or rework trends across commits or CI runs.
- **Design**: Add `pylon review trends [--window <period>] [--package <pkg>] [--format human|json]`. Walk git commits in the requested window by commit timestamp, compute per-rule finding counts, ratchet deltas, and `rework` ratios, and include `utility` citation/injection counts when present. Emit deterministic `human` and `json` output with no daemon or external store.
- **Tests**: Table tests over a fixture git repo with multiple commits showing advisory burn-down, rising rule counts, and byte-stable JSON output across repeated runs.
- **Not in scope**: Runtime application logs, traces, metrics, live alerting, or hosted dashboards.
- **Needs**: Nothing.

#### self-update-rollback
- **Problem**: `pylon self-update` backs up replaced and removed product files under `_pylons-backup`, but has no restore command if a release breaks a workflow or introduces a regression.
- **Design**: Write a backup manifest inside `_pylons-backup` (previous version, binary path, and backed-up relative file paths and SHA-256 hashes) during `self-update`. Add `pylon self-update --rollback [--dry-run]` to verify the backup manifest, restore backed-up product files, delete files newly added by the failed update, and atomically restore the previous `pylon` binary. Refuse fail-closed (exit 2) when `_pylons-backup` or its manifest is missing or corrupt.
- **Tests**: Fail first when no backup exists. Pass on round-trip `self-update` followed by `self-update --rollback`, proving restored files, dropped-file recovery, and binary hash match pre-update state, and `--dry-run` leaves disk untouched.
- **Not in scope**: Production deployment, database migration, or feature-flag rollback.
- **Needs**: Nothing.

#### merge-danger-rollback-note
- **Problem**: `PYLON047` (`pylon review merge-danger`) requires a `one-way` door to carry a breaking release marker or a `Data migration:` note, but does not require a recovery or rollback plan when a change is hard to reverse.
- **Design**: Extend `pylon review merge-danger` so a `one-way` door also requires a non-empty `Rollback:` (or `Recovery:`) line in the PR body naming the revert procedure, forward-fix strategy, or `pylon://` runbook link. Gate behind a `manifests/pylons.yaml` flag or `--require-rollback-note` if backward compatibility with existing PR templates is needed, and update `USAGE.md` and `conv.merge-danger-line`.
- **Tests**: Fail first on a `one-way` PR body with `Data migration:` but no `Rollback:` line when enabled; pass when `Rollback:` is non-empty; leave `two-way` PRs unaffected.
- **Not in scope**: Automated execution of rollback scripts or runbooks.
- **Needs**: Nothing.

### runtime-enforcement-and-recall

Agreed 2026-11-27 and deferred. Nothing here is scheduled. These items extend the ledger past the git gate into the moment a session acts: command-time enforcement for quirk rules and staleness judged by references instead of dates. They complement `enforcement-hardening` and `guardrails-proof-and-recovery` above. Code paths are left out on purpose; read the engine first.

#### enforced-quirks
- **Problem**: A quirk can claim a guard, and `pylon context` injects quirks as advice, but nothing in the ledger stops a command at the moment it runs. "Never force-push" informs. It does not enforce. The git gates cover commits and pushes only.
- **Design, rules**: Quirk frontmatter gains an `enforce:` list. Each entry is a map with `action: ask|deny`, `surface: command|read|write`, and a glob `pattern`. Examples: deny the command `git push --force*`, ask before `write` on `migrations/**`, deny `read` on `.env*`. The key must be registered for the quirk type in the frontmatter registry and mirrored in the payload template, or the unknown-key rule fires. One new rule (next free ID) validates the grammar: known action, known surface, non-empty pattern, globs only (`*`, `**`, no shell metacharacters, no `;` inside the pattern). Parse failures fail closed as frontmatter findings.
- **Design, matcher**: A pure deterministic matcher: pattern list plus one command string or one path, decision out (`allow|ask|deny`) plus the quirk and rule that decided. Command parsing: split chains on `&&`, `||`, `;`, and `|` outside quotes; recurse one level into `bash -c`, `sh -c`, and `eval` single-string arguments; strip variable-assignment prefixes and the wrappers `sudo`, `env`, `nohup`, `timeout`, `nice`, `xargs`; match the binary by basename so `/usr/bin/git` is `git`. A pattern matches the full command string or the binary token. Quoted arguments are argument text, never re-split as commands. Path matching reuses the existing glob helper against the target path.
- **Design, stage**: `gate enforce` reads the active quirks of the ledger and decides one call: `--command <raw>` or `--path <p> --mode read|write`. Exit 0 allow, 4 ask, 1 deny. It prints one JSON line with the decision, the quirk, the rule, and the matched pattern, so a host adapter can render the reason. `ask` waits for the human through the host harness; the engine never prompts.
- **Design, adapters**: Ship thin per-harness hook scripts that call the stage. No daemon, no server, no resident process. A harness without hooks gets no enforcement; the git gates still run.
- **Protection**: A quirk carrying `enforce:` is append-only and its `enforce:` list cannot be loosened in place; the same protection class as the accepted-decision immutability work (history-aware-rules). The gate-surface rule treats such quirks as protected ledger surface. `guard:` accepts a new value `enforce` exactly when the quirk carries a non-empty `enforce:` list; `quirk-guard-pointer` then asks no external pointer for it.
- **Baseline**: The grammar rule never enters the baseline. Enforcement decisions are events, not standing debt. Add the rule ID to the baseline-exempt set beside the secret and gate-surface rules.
- **Tests**: Fail first on an `enforce:` entry with an unknown action and on a pattern containing `;`. Matcher table: the bare forbidden command; the same command under `sudo`, `env`, `timeout`, and `bash -c`; the command as a chained tail on `&&`, `||`, and `|`; a path-prefixed binary; a quoted commit message that contains the pattern text (must not fire); an ordinary command the pattern does not name (must pass). One end-to-end test drives the disguised-call table through an adapter script.
- **False blocks**: Globs are the quirk author's duty; `git push*` denies every push. Quirks are reviewable documents, and every deny names the quirk that decided, so a wrong pattern is one edit and one review away.
- **Known limits**: The matcher sees the command string only. Variables expanded at run time, a script that runs the forbidden thing inside, shell functions, and aliases are invisible. It does not claim them. The `read` and `write` surfaces depend on the host harness passing the target path; the command surface is the dependable one.
- **Not in scope**: A resident daemon, an MCP enforcement server, intercepting harness internals, executing anything.
- **Needs**: Nothing. The matcher and the stage stand alone; adapters are thin and can land one harness at a time.

### verification-and-engine-hardening

Agreed 2026-12-01 and deferred. Nothing here is scheduled. These items strengthen Pylons' static verification guarantees and internal engine reliability without breaking its zero-model-call, zero-network, single-binary spine. They complement `strict-contract-proof`, `contract-assumptions`, `ledger-trend-export`, and `object-in-transit` above. Code paths are left out on purpose; read the engine first.

#### proof-coverage-ratchet
- **Problem**: `ratchet.json` tracks advisory debt counts, but teams have no deterministic metric for what share of `contract.stable` surfaces and `machines:` lifecycles actually carry resolving `verified_by:`/`falsified_by:` (or formal `tla`/`lean`) pointers.
- **Design**: Compute deterministic proof-coverage ratios (`proven_contracts / total_stable_contracts`, `proven_machines / total_machines`, and `formal_proofs / total_contracts`) in `pylon review ratchet` (and include them in `ledger-trend-export` when it ships). Add an optional `min_proof_coverage` threshold (or ratchet-no-regression flag) in `manifests/pylons.yaml` that fails `FORCED` when coverage drops below the configured floor.
- **Tests**: Fail first when a new `contract.stable` entry or `machines:` lifecycle lands without a proof pointer while the coverage floor is active; pass when coverage meets or exceeds the floor. Verify byte-stable JSON output.
- **Not in scope**: Measuring code line/branch test coverage (repo CI owns test coverage).
- **Needs**: Nothing; integrates with `strict-contract-proof` and `ledger-trend-export`.

#### deterministic-simulation-tests
- **Problem**: `pylon` has time-dependent rules (such as the 30-day quirk guard window in `PYLON028` and staleness windows) and multi-step git/filesystem state transitions (`gate pre-commit`, `gate pre-push`, `self-update`, `reflect`) currently covered only by static, hand-written fixtures.
- **Design**: Inject a `Clock` interface (`Now() time.Time`) across `cli/internal/rules/` and `cli/internal/resolve/` instead of calling `time.Now()` directly. Add a seeded simulation test harness in `cli/` driven by a deterministic PRNG (`PYLON_SIM_SEED`) that generates synthetic git-history timelines, file-rename storms, partial-staging states, and quirk-aging sequences, asserting invariants and exact replayability from any failing seed.
- **Tests**: Verify that replaying the same `PYLON_SIM_SEED` produces identical findings and exit codes, and that clock-advancing simulations trigger `PYLON028` at exact day boundaries.
- **Not in scope**: Simulating target application runtimes or network I/O.
- **Needs**: Nothing.

#### unified-check-pipeline
- **Problem**: `pylon lint`, `pylon gate pre-commit`, `pylon gate pre-push`, and `pylon review` share rule catalogs, but input validation, scope resolution, and runner wiring can still diverge across subcommands, letting a bug or bypass affect one gate while passing another.
- **Design**: Consolidate `lint`, `gate pre-commit`, `gate pre-push`, and `review` onto one shared evaluation pipeline in `cli/internal/rules/` that takes a single resolved target scope (staged index, commit range, working tree, or full corpus) and runs identical config loading, strict frontmatter parsing, rule evaluation, and baseline filtering.
- **Tests**: Parity tests asserting that running `lint` and `gate` over the exact same resolved file set produces identical finding IDs, grades, and exit codes.
- **Not in scope**: Changing per-command CLI flags or output formats (`human`, `json`, `sarif`).
- **Needs**: Coordinates with `object-in-transit` for index vs working-tree preconditions.

## Explicitly Not Adopted

- **Hosted context runtime.** The agent harness owns sessions. No external portal dependency.
- **Model harness layer.** Model choice stays at the agent level, not inside Pylons.
- **Proprietary session store.** All captured context lands in git under the KB root. Reviewable, blameable, durable.
- **Auto-commit.** Every capture produces a candidate patch. A human or an approved agent skill commits it. The engine never writes to `main` directly.
- **Multi-agent dispatcher daemon.** No heavy background daemon or multi-process hook router. Local operation requires only lightweight detached fetch operations.
- **Rule-engine execution.** `pylon` does not run `ast-grep`, `conftest`, or other rule engines, and does not execute rule files from a repository. The ledger proves that a rule file exists. The CI of the code repository runs it.
- **Formal-prover or runtime-simulator execution.** `pylon` does not embed or invoke TLC, Lean (`lake`), or target-app simulation runners. It verifies `machines:` graph soundness, exports spec skeletons, and proves `tla`/`lean` proof pointers exist; repo CI executes the proofs.

Directions, not commitments. Scope and order shift with the platform.
