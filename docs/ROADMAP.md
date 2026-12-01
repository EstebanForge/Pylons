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

#### deterministic-simulation-tests
- **Problem**: `pylon` has time-dependent rules (such as the 30-day quirk guard window in `PYLON028` and staleness windows) and multi-step git/filesystem state transitions (`gate pre-commit`, `gate pre-push`, `self-update`, `reflect`) currently covered only by static, hand-written fixtures.
- **Design**: Inject a `Clock` interface (`Now() time.Time`) across `cli/internal/rules/` and `cli/internal/resolve/` instead of calling `time.Now()` directly. Add a seeded simulation test harness in `cli/` driven by a deterministic PRNG (`PYLON_SIM_SEED`) that generates synthetic git-history timelines, file-rename storms, partial-staging states, and quirk-aging sequences, asserting invariants and exact replayability from any failing seed.
- **Tests**: Verify that replaying the same `PYLON_SIM_SEED` produces identical findings and exit codes, and that clock-advancing simulations trigger `PYLON028` at exact day boundaries.
- **Not in scope**: Simulating target application runtimes or network I/O.
- **Needs**: Nothing.

## Explicitly Not Adopted

- **Hosted context runtime.** The agent harness owns sessions. No external portal dependency.
- **Model harness layer.** Model choice stays at the agent level, not inside Pylons.
- **Proprietary session store.** All captured context lands in git under the KB root. Reviewable, blameable, durable.
- **Auto-commit.** Every capture produces a candidate patch. A human or an approved agent skill commits it. The engine never writes to `main` directly.
- **Multi-agent dispatcher daemon.** No heavy background daemon or multi-process hook router. Local operation requires only lightweight detached fetch operations.
- **Rule-engine execution.** `pylon` does not run `ast-grep`, `conftest`, or other rule engines, and does not execute rule files from a repository. The ledger proves that a rule file exists. The CI of the code repository runs it.
- **Formal-prover or runtime-simulator execution.** `pylon` does not embed or invoke TLC, Lean (`lake`), or target-app simulation runners. It verifies `machines:` graph soundness, exports spec skeletons, and proves `tla`/`lean` proof pointers exist; repo CI executes the proofs.

Directions, not commitments. Scope and order shift with the platform.
