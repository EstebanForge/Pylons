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

## Explicitly Not Adopted

- **Hosted context runtime.** The agent harness owns sessions. No external portal dependency.
- **Model harness layer.** Model choice stays at the agent level, not inside Pylons.
- **Proprietary session store.** All captured context lands in git under the KB root. Reviewable, blameable, durable.
- **Auto-commit.** Every capture produces a candidate patch. A human or an approved agent skill commits it. The engine never writes to `main` directly.
- **Multi-agent dispatcher daemon.** No heavy background daemon or multi-process hook router. Local operation requires only lightweight detached fetch operations.
- **Rule-engine execution.** `pylon` does not run `ast-grep`, `conftest`, or other rule engines, and does not execute rule files from a repository. The ledger proves that a rule file exists. The CI of the code repository runs it.
- **Formal-prover or runtime-simulator execution.** `pylon` does not embed or invoke TLC, Lean (`lake`), or target-app simulation runners. It verifies `machines:` graph soundness, exports spec skeletons, and proves `tla`/`lean` proof pointers exist; repo CI executes the proofs.
- **Command-time shell enforcement.** `pylon` does not parse shell command strings to stop a command at run time. The matcher duplicates agent-harness permission systems, cannot see variables, functions, or aliases, and builds more than it can guarantee. `guard:` documents the rule; the harness enforces it.
- **Clock injection or seeded simulation harnesses.** Every time-window verdict reads the HEAD commit time, so findings depend only on the commit. No `Clock` interface and no `PYLON_SIM_SEED` replay harness.
- **Clone-local telemetry.** No injection or citation counters in the git dir: two clones of the same commit must produce identical verdicts and reports, and read commands never write.
- **Policy flags on argv.** Policy lives in `manifests/pylons.yaml` only, so the gate, CI, and a local run cannot disagree about the same commit. Flags set scope and format, never verdicts.

Directions, not commitments. Scope and order shift with the platform.
