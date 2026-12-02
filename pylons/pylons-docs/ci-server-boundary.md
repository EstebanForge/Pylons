---
title: "Server boundary and CI enforcement"
type: reference
status: active
created: 2026-12-01
updated: 2026-12-01
owners:
  - Pylons
sources: []
description: "Reference CI workflow, GitHub ruleset JSON, and CODEOWNERS template to close local git-hook bypasses at the server boundary."
tags: [reference, ci, enforcement, security]
---

# Server boundary and CI enforcement

Local git hooks do not travel with a push. A server-side check on pull requests closes local bypasses (`--no-verify`, `PYLON_HOOKS_OPTIONAL=1`, an unset `core.hooksPath`, or plumbing commits).

## Rules for server enforcement

- Never build `pylon` from the branch under review. Download a pinned release binary and verify its SHA-256 checksum.
- Clone the full git history (`fetch-depth: 0`) so range checks (`review gate-surface`, `review history`, `review merge-danger`) can inspect `origin/main...HEAD`.
- Keep agent identities out of the ruleset bypass list.
- `lint` fails on `FORCED` findings only; advisories exit 0. Pair it with `review ratchet` for the advisory budget: new advisories block, accepted debt stays frozen in `ratchet.json`, and `gate pre-push` runs the same check once a budget is committed.

## 1. Example GitHub Actions workflow

Save as `.github/workflows/pylon.yml`. The `gate-surface` rule protects `.github/`, so edits to this workflow require review by ledger owners.

```yaml
name: Pylons Gate

on:
  pull_request:
    branches: [main]

permissions:
  contents: read

jobs:
  pylons:
    runs-on: ubuntu-latest
    env:
      PYLON_VERSION: "vX.Y.Z"
      PYLON_SHA256: "<sha256-of-pylon-linux-amd64>"
      LEDGER_DIR: "pylons" # set to "." when the repo root is the ledger
    steps:
      - name: Checkout full history
        uses: actions/checkout@v4
        with:
          fetch-depth: 0

      - name: Download pinned pylon binary
        run: |
          curl -fsSL -o /tmp/pylon "https://github.com/EstebanForge/Pylons/releases/download/${PYLON_VERSION}/pylon-linux-amd64"
          echo "${PYLON_SHA256}  /tmp/pylon" | sha256sum -c -
          chmod +x /tmp/pylon

      - name: Verify manifests
        run: |
          /tmp/pylon manifest rules --check --pylons "${LEDGER_DIR}"
          /tmp/pylon manifest packages --check --pylons "${LEDGER_DIR}"
          /tmp/pylon manifest vocabulary --check --pylons "${LEDGER_DIR}"

      - name: Lint ledger
        run: /tmp/pylon lint --pylons "${LEDGER_DIR}"

      - name: Review gate surface and history
        run: |
          /tmp/pylon review gate-surface --base "origin/${{ github.base_ref }}" --pylons "${LEDGER_DIR}"
          /tmp/pylon review history --base "origin/${{ github.base_ref }}" --pylons "${LEDGER_DIR}"

      - name: Review merge danger and ratchet
        env:
          PR_BODY: ${{ github.event.pull_request.body }}
        run: |
          printf '%s\n' "$PR_BODY" | /tmp/pylon review merge-danger --body - --base "origin/${{ github.base_ref }}" --pylons "${LEDGER_DIR}"
          /tmp/pylon review ratchet --pylons "${LEDGER_DIR}"
```

## 2. Example GitHub ruleset JSON

Apply this ruleset in GitHub repository settings (or via the REST API). Pin the status check source `integration_id` to GitHub Actions (`15368`) and keep `bypass_actors` empty or limited to human maintainers.

```json
{
  "name": "Protect main (Pylons server boundary)",
  "target": "branch",
  "enforcement": "active",
  "bypass_actors": [],
  "conditions": {
    "ref_name": {
      "include": ["refs/heads/main"],
      "exclude": []
    }
  },
  "rules": [
    { "type": "deletion" },
    { "type": "non_fast_forward" },
    {
      "type": "pull_request",
      "parameters": {
        "required_approving_review_count": 1,
        "dismiss_stale_reviews_on_push": true,
        "require_code_owner_review": true,
        "require_last_push_approval": true,
        "required_review_thread_resolution": true
      }
    },
    {
      "type": "required_status_checks",
      "parameters": {
        "strict_required_status_checks_policy": true,
        "required_status_checks": [
          {
            "context": "pylons",
            "integration_id": 15368
          }
        ]
      }
    }
  ]
}
```

## 3. Example CODEOWNERS

Save as `.github/CODEOWNERS` so changes to any gate surface require ledger-owner approval.

```text
/.github/                  @org/ledger-owners
/.githooks/                @org/ledger-owners
/templates/                @org/ledger-owners
/manifests/pylons.yaml     @org/ledger-owners
/manifests/baseline.json   @org/ledger-owners
/manifests/ratchet.json    @org/ledger-owners
/manifests/vocabulary.json @org/ledger-owners
/manifests/rules.json      @org/ledger-owners
/manifests/packages.json   @org/ledger-owners
/manifests/product.json    @org/ledger-owners
/manifests/extensions.json @org/ledger-owners
/manifests/parity.json     @org/ledger-owners
```

## 4. Code-repository workflow: check the changed paths

The workflow above gates the ledger. This one gates a mapped code repository: it runs `pylon check` over the pull request's changed paths, with the ledger checked out beside the code. A pull request cannot skip it; this is the path local hooks cannot guarantee.

Save in the code repository as `.github/workflows/pylon-code.yml`. `LEDGER_REPO` is the ledger's git URL, `LEDGER_REF` its branch, and `PYLON_ALIAS` the project alias the ledger maps to this checkout.

```yaml
name: Pylons Code Gate

on:
  pull_request:
    branches: [main]

permissions:
  contents: read

jobs:
  check:
    runs-on: ubuntu-latest
    env:
      PYLON_VERSION: "vX.Y.Z"
      PYLON_SHA256: "<sha256-of-pylon-linux-amd64>"
      LEDGER_REPO: "https://github.com/<org>/<ledger>.git"
      LEDGER_REF: "main"
      PYLON_ALIAS: "app"
    steps:
      - name: Checkout full history
        uses: actions/checkout@v4
        with:
          fetch-depth: 0

      - name: Checkout ledger beside the code
        uses: actions/checkout@v4
        with:
          repository: ${{ env.LEDGER_REPO }}
          ref: ${{ env.LEDGER_REF }}
          path: pylons-ledger

      - name: Download pinned pylon binary
        run: |
          curl -fsSL -o /tmp/pylon "https://github.com/EstebanForge/Pylons/releases/download/${PYLON_VERSION}/pylon-linux-amd64"
          echo "${PYLON_SHA256}  /tmp/pylon" | sha256sum -c -
          chmod +x /tmp/pylon

      - name: Check changed paths against the ledger
        run: |
          paths=$(git diff --name-only "origin/${{ github.base_ref }}...HEAD" | sed "s|^|repo://${PYLON_ALIAS}/|" | tr '\n' '\0' | xargs -r -0 /tmp/pylon check --pylons pylons-ledger)
```

The `repo://<alias>/` prefix pins attribution to this checkout's project, so the check cannot depend on how paths resolve on the runner.

## Known limits

GitHub.com has no server-side receive hook, and rulesets do not enforce commit-message trailers. Server checks enforce the merged tree and pull-request state.
