# Pylons Roadmap

**Rule for agents and maintainers:** this file lists unshipped work only. When an item here ships, delete it from this file in the same change and record it at the top of `docs/CHANGELOG.md` in the source repository. Do not mark items done in place; shipped work lives in the changelog, not here.

Features carry no order. Pull any feature forward when demand asks; list position implies no sequence.

Pylons operates as an automated governance and review engine; `pylon` is its CLI.

## Determinism Design Constraint

All features, rules, and commands in Pylons and the `pylon` CLI must be 100% deterministic. Enforcement relies strictly on AST parsing, static YAML schemas, git commit timestamps, and exact set intersections. No non-deterministic model calls or probabilistic heuristics run inside the engine. This guarantees identical, reproducible execution across local pre-commit hooks, developer CLIs, and CI automation.

## Future Directions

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
