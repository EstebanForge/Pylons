---
title: "Decisions (ADRs)"
type: reference
status: active
---

# Decisions

This folder holds Architecture Decision Records.

The code says what the app does and stays the source of truth for it. A decision records only the why.

## Rules

- Scaffold proposals in `proposals/` from `../templates/decision.md` (`status: proposed`). A proposal's `supersedes:` entry must name a live doc, so a typo is caught before acceptance (`PYLON019`).
- On acceptance, assign the next sequential number (`DNNNN-<slug>.md`, `PYLON010`) and move to this folder root with `status: accepted`.
- Accepted decisions are immutable while they hold (`PYLON074`).
- To reverse or change direction: write the new decision with `supersedes:` naming the old one, record the dropped approach in its Considered options, then delete the old file. Git keeps the history. Delete the predecessor in the same change that adds its successor; a deletion without a successor in the same change is flagged (`PYLON074`).
- Delete any decision that no longer clears the bar: it must be hard to reverse, surprising without context, or the result of a real trade-off. A dead decision kept in the tree is a dead premise agents will cite against the code.
- No archive folder: superseded decisions do not exist here. Search never serves a dead conclusion (`PYLON066`).
