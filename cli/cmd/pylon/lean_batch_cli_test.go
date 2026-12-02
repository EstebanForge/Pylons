// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// leanCLILedger builds a minimal ledger whose only finding is an
// advisory, so exit codes distinguish grade handling from finding
// presence.
func leanCLILedger(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "manifests", "pylons.yaml"), "version: 1\n")
	writeTestFile(t, filepath.Join(dir, "quirks", "AGENTS.md"), "---\ntitle: Quirks\ntype: reference\nstatus: active\n---\n\nIndex of integration traps.\n")
	writeTestFile(t, filepath.Join(dir, "quirks", "plain.md"), "---\ntitle: \"Plain\"\ntype: quirk\nslug: q.a.plain\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nguard: accepted-risk\ndescription: d\ntags: [quirks]\n---\n\n## Symptom\n\nS.\n\n## Cause\n\n"+strings.Repeat("word ", 30)+"\n\n## Resolution\n\nR.\n")
	writeTestFile(t, filepath.Join(dir, "plans", "AGENTS.md"), "---\ntitle: Plans\ntype: reference\nstatus: active\n---\n\nIndex of plans.\n")
	return dir
}

// The two-grade spine: advisories inform, only FORCED findings fail
// the run, and the old --ci escalation flag is gone entirely.
func TestLintCIAdvisoryExitZero(t *testing.T) {
	dir := leanCLILedger(t)
	if code, _, _ := runPylonStdin(t, dir, "", "lint", "--pylons", dir); code != 0 {
		t.Fatalf("lint exit = %d with advisory-only findings; want 0", code)
	}
	if code, _, _ := runPylonStdin(t, dir, "", "lint", "--ci", "--pylons", dir); code != 2 {
		t.Fatalf("lint --ci exit = %d; want 2 (flag removed)", code)
	}
}

// Excised surfaces refuse as usage errors.
func TestLeanExcisedCommandsRefuse(t *testing.T) {
	dir := leanCLILedger(t)
	for _, args := range [][]string{
		{"review", "utility", "--pylons", dir},
		{"review", "retro", "--findings", "-", "--pylons", dir},
		{"aroma", "search", "--pylons", dir},
	} {
		if code, _, _ := runPylonStdin(t, dir, "", args...); code != 2 {
			t.Errorf("pylon %v exit = %d; want 2 (command removed)", args, code)
		}
	}
}

// Policy flags retire: policy lives in manifests/pylons.yaml only.
func TestLeanPolicyFlagsRefuse(t *testing.T) {
	dir := leanCLILedger(t)
	for _, args := range [][]string{
		{"lint", "--parity", "--pylons", dir},
		{"lint", "--strict-proofs", "--pylons", dir},
		{"review", "merge-danger", "--require-rollback-note", "--pylons", dir},
	} {
		if code, _, _ := runPylonStdin(t, dir, "", args...); code != 2 {
			t.Errorf("pylon %v exit = %d; want 2 (flag removed)", args, code)
		}
	}
}

// The ratchet graduates into pre-push: a committed ratchet.json blocks
// an advisory-count rise, and its absence changes nothing.
func TestGatePrePushRunsRatchet(t *testing.T) {
	dir := leanCLILedger(t)
	for _, m := range []string{"rules", "packages", "vocabulary"} {
		if code, _, stderr := runPylonStdin(t, dir, "", "manifest", m, "--pylons", dir); code != 0 {
			t.Fatalf("manifest %s exit = %d: %s", m, code, stderr)
		}
	}
	runPylonStdin(t, dir, "", "review", "ratchet", "--update", "--pylons", dir)

	// Add one more advisory without updating the baseline: a rise.
	writeTestFile(t, filepath.Join(dir, "quirks", "long.md"), "---\ntitle: \"Long\"\ntype: quirk\nslug: q.a.long\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nguard: accepted-risk\ndescription: d\ntags: [quirks]\n---\n\n## Symptom\n\nS.\n\n## Cause\n\n"+strings.Repeat("word ", 30)+"\n\n## Resolution\n\nR.\n")

	code, stdout, stderr := runPylonStdin(t, dir, "", "gate", "pre-push", "--pylons", dir)
	if code != 1 || !strings.Contains(stdout+stderr, "ratchet") {
		t.Fatalf("gate pre-push exit = %d; want 1 on ratchet regression (out: %s %s)", code, stdout, stderr)
	}

	// Fresh corpus state again: the extra advisory is within a refreshed
	// baseline, so the gate passes.
	runPylonStdin(t, dir, "", "review", "ratchet", "--update", "--pylons", dir)
	if code, _, _ := runPylonStdin(t, dir, "", "gate", "pre-push", "--pylons", dir); code != 0 {
		t.Fatalf("gate pre-push exit = %d after ratchet refresh; want 0", code)
	}
}
