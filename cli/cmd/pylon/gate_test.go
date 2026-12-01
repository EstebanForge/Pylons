// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gateKB(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "quirks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifests", "pylons.yaml"), []byte("version: 1\nextensions: [go]\nprojects:\n  svc:\n    path: svc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "svc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "svc", "main.go"), []byte("package svc\n\nfunc Run() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// README links cure the orphan rule for the fixture docs.
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# KB\n\nSee [the quirk](quirks/q.md) and [the plan](plans/proposals/feature-p.md).\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "quirks", "q.md"), []byte("---\ntitle: q\ntype: quirk\nstatus: active\npackage: p\nguard: test\nsources: []\nai_authored_contributed: no\nvolume_pressure: none\n---\n\n## Symptom\n\ns\n\n## Cause\n\nc\n\n## Resolution\n\nr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A package doc gives packages.json real content, so mutating the
	// doc makes the committed manifest stale.
	if err := os.WriteFile(filepath.Join(dir, "packages", "svc.md"), []byte("---\ntitle: Svc\ntype: package\nstatus: active\npackage: svc\nrepo: repo://svc\ntier: core\ncreated: 2026-11-01\nupdated: 2026-11-20\nowners: [o]\ncomponents: [svc]\ndepends_on: []\nexposes:\n  - kind: go-symbol\n    id: repo://svc/main.go::Run\ndescription: d\ntags: [p]\n---\n\n# Svc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	gitRun("init", "-q", "-b", "main")
	gitRun("config", "user.email", "t@example.com")
	gitRun("config", "user.name", "t")
	gitRun("add", "-Af", ".")
	gitRun("commit", "-qm", "kb")
	// Regenerate the manifests so the committed ones are fresh.
	if code := run([]string{"manifest", "rules", "--pylons", dir}); code != 0 {
		t.Fatalf("manifest rules: %d", code)
	}
	if code := run([]string{"manifest", "packages", "--pylons", dir}); code != 0 {
		t.Fatalf("manifest packages: %d", code)
	}
	if code := run([]string{"manifest", "vocabulary", "--pylons", dir}); code != 0 {
		t.Fatalf("manifest vocabulary: %d", code)
	}
	gitRun("add", "-Af", ".")
	gitRun("commit", "-qm", "manifests")
	return dir
}

func TestGateDispatchRequiresStage(t *testing.T) {
	dir := gateKB(t)
	if code := run([]string{"gate", "--pylons", dir}); code != 2 {
		t.Fatalf("gate without a stage must exit 2, got %d", code)
	}
	if code := run([]string{"gate", "nonsense", "--pylons", dir}); code != 2 {
		t.Fatalf("gate with an unknown stage must exit 2, got %d", code)
	}
}

func TestGatePrePushCleanPasses(t *testing.T) {
	dir := gateKB(t)
	if code := run([]string{"gate", "pre-push", "--pylons", dir}); code != 0 {
		t.Fatalf("a clean gate pre-push must exit 0, got %d", code)
	}
}

func TestGatePrePushBlocksOnStaleManifest(t *testing.T) {
	dir := gateKB(t)
	// A package-doc mutation makes the committed packages.json stale.
	if err := os.WriteFile(filepath.Join(dir, "packages", "svc.md"), []byte("---\ntitle: Svc\ntype: package\nstatus: deprecated\npackage: svc\nrepo: repo://svc\ntier: service\ncreated: 2026-11-01\nupdated: 2026-11-21\nowners: [o]\ncomponents: [svc]\ndepends_on: []\nexposes:\n  - kind: go-symbol\n    id: repo://svc/main.go::Run\ndescription: d\ntags: [p]\n---\n\n# Svc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"gate", "pre-push", "--pylons", dir}); code != 1 {
		t.Fatalf("a stale manifest must block the push gate, got %d", code)
	}
}

func TestGatePreCommitAutoStagesManifests(t *testing.T) {
	dir := gateKB(t)
	if err := os.WriteFile(filepath.Join(dir, "quirks", "q.md"), []byte("---\ntitle: q2\ntype: quirk\nstatus: active\npackage: p\nguard: test\nsources: []\nai_authored_contributed: no\nvolume_pressure: none\n---\n\n## Symptom\n\ns\n\n## Cause\n\nc\n\n## Resolution\n\nr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Mutating the package doc drifts packages.json.
	if err := os.WriteFile(filepath.Join(dir, "packages", "svc.md"), []byte("---\ntitle: Svc\ntype: package\nstatus: deprecated\npackage: svc\nrepo: repo://svc\ntier: service\ncreated: 2026-11-01\nupdated: 2026-11-21\nowners: [o]\ncomponents: [svc]\ndepends_on: []\nexposes:\n  - kind: go-symbol\n    id: repo://svc/main.go::Run\ndescription: d\ntags: [p]\n---\n\n# Svc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "plans", "proposals"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plans", "proposals", "feature-p.md"), []byte("---\ntitle: p\ntype: plan\nstatus: proposed\ncreated: 2026-11-01\nupdated: 2026-11-20\nowners: [o]\nticket: [T-1]\nlinks: []\ndescription: d\ntags: [p]\n---\n\n# P\n\n## Problem\n\np\n\n## External contract (code-checked)\n\nNone.\n\n## Design\n\nd\n\n## Milestones\n\nm\n\n## Open questions\n\nNone.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := exec.Command("git", "-C", dir, "add", "-Af", ".")
	if out, err := g.CombinedOutput(); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if code := run([]string{"gate", "pre-commit", "--pylons", dir}); code != 0 {
		t.Fatalf("pre-commit must pass and auto-stage, got %d", code)
	}
	out, err := exec.Command("git", "-C", dir, "diff", "--cached", "--name-only").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "manifests/packages.json") {
		t.Fatalf("the drifted manifest must be auto-staged, staged=%s", string(out))
	}
}

func runPylonStdin(t *testing.T, dir, stdin string, args ...string) (int, string, string) {
	t.Helper()
	pwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(pwd, "..", "..", "..", "pylons", "bin", "pylon")
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatal(err)
		}
		code = exitErr.ExitCode()
	}
	return code, stdout.String(), stderr.String()
}

func TestGatePreCommitBlocksPartiallyStagedMarkdown(t *testing.T) {
	dir := gateKB(t)
	quirkPath := filepath.Join(dir, "quirks", "q.md")
	stagedBody := "---\ntitle: q-staged\ntype: quirk\nstatus: active\npackage: p\nguard: test\nsources: []\nai_authored_contributed: no\nvolume_pressure: none\n---\n\n## Symptom\n\ns\n\n## Cause\n\nc\n\n## Resolution\n\nr\n"
	if err := os.WriteFile(quirkPath, []byte(stagedBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "add", "quirks/q.md").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	// Leave a newer edit unstaged in the working tree.
	unstagedBody := strings.Replace(stagedBody, "title: q-staged", "title: q-unstaged", 1)
	if err := os.WriteFile(quirkPath, []byte(unstagedBody), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runPylonStdin(t, dir, "", "gate", "pre-commit", "--pylons", dir)
	if code != 1 {
		t.Fatalf("partially staged markdown must block pre-commit, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "PYLON073") || !strings.Contains(stdout, "quirks/q.md") {
		t.Fatalf("expected PYLON073 mentioning quirks/q.md, got stdout=%s stderr=%s", stdout, stderr)
	}

	// Staging the remaining edit clears the block.
	if out, err := exec.Command("git", "-C", dir, "add", "quirks/q.md").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	if code, stdout, stderr := runPylonStdin(t, dir, "", "gate", "pre-commit", "--pylons", dir); code != 0 {
		t.Fatalf("fully staged markdown must pass pre-commit, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
}

func TestGatePreCommitBlocksUntrackedPackageDoc(t *testing.T) {
	dir := gateKB(t)
	extraPath := filepath.Join(dir, "packages", "extra.md")
	extraDoc := "---\ntitle: Extra\ntype: package\nstatus: active\npackage: extra\nrepo: repo://svc\ntier: core\ncreated: 2026-11-01\nupdated: 2026-11-20\nowners: [o]\ncomponents: [extra]\ndepends_on: []\nexposes: []\ndescription: d\ntags: [p]\n---\n\n# Extra\n"
	if err := os.WriteFile(extraPath, []byte(extraDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runPylonStdin(t, dir, "", "gate", "pre-commit", "--pylons", dir)
	if code != 1 {
		t.Fatalf("untracked package doc must block pre-commit, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "PYLON073") || !strings.Contains(stdout, "packages/extra.md") {
		t.Fatalf("expected PYLON073 mentioning packages/extra.md, got stdout=%s stderr=%s", stdout, stderr)
	}

	if out, err := exec.Command("git", "-C", dir, "add", "packages/extra.md").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	if code, stdout, stderr := runPylonStdin(t, dir, "", "gate", "pre-commit", "--pylons", dir); code != 0 {
		t.Fatalf("staged package doc must pass pre-commit, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
}

func TestGatePreCommitBlocksUnstagedPylonsYAML(t *testing.T) {
	dir := gateKB(t)
	cfgPath := filepath.Join(dir, "manifests", "pylons.yaml")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, append(raw, []byte("\n# unstaged comment\n")...), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runPylonStdin(t, dir, "", "gate", "pre-commit", "--pylons", dir)
	if code != 1 {
		t.Fatalf("unstaged manifests/pylons.yaml must block pre-commit, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "PYLON073") || !strings.Contains(stdout, "manifests/pylons.yaml") {
		t.Fatalf("expected PYLON073 mentioning manifests/pylons.yaml, got stdout=%s stderr=%s", stdout, stderr)
	}
}

func TestGatePrePushBlocksWrongRefTreeAndDirtyTree(t *testing.T) {
	dir := gateKB(t)
	gitRun := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	mainSHA := gitRun("rev-parse", "HEAD")
	gitRun("checkout", "-q", "-b", "other")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# KB\n\nSee [the quirk](quirks/q.md), [the plan](plans/proposals/feature-p.md), and branch.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun("add", "README.md")
	gitRun("commit", "-qm", "other")
	otherSHA := gitRun("rev-parse", "HEAD")
	gitRun("checkout", "-q", "main")

	// Pushing a ref whose tree differs from HEAD must fail.
	refLine := "refs/heads/other " + otherSHA + " refs/heads/other " + strings.Repeat("0", 40) + "\n"
	code, stdout, stderr := runPylonStdin(t, dir, refLine, "gate", "pre-push", "--pylons", dir)
	if code != 1 {
		t.Fatalf("pushing non-HEAD tree must block pre-push, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "PYLON073") {
		t.Fatalf("expected PYLON073 for mismatched tree, got stdout=%s stderr=%s", stdout, stderr)
	}

	// Delete pushes are skipped.
	deleteLine := "(delete) " + strings.Repeat("0", 40) + " refs/heads/other " + otherSHA + "\n"
	if code, stdout, stderr := runPylonStdin(t, dir, deleteLine, "gate", "pre-push", "--pylons", dir); code != 0 {
		t.Fatalf("delete push must pass pre-push, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}

	// Pushing HEAD on a clean tree must pass.
	headLine := "refs/heads/main " + mainSHA + " refs/heads/main " + strings.Repeat("0", 40) + "\n"
	if code, stdout, stderr := runPylonStdin(t, dir, headLine, "gate", "pre-push", "--pylons", dir); code != 0 {
		t.Fatalf("pushing clean HEAD must pass pre-push, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}

	// Malformed ref line fails closed.
	if code, stdout, stderr := runPylonStdin(t, dir, "bad-line\n", "gate", "pre-push", "--pylons", dir); code != 1 || !strings.Contains(stdout, "PYLON073") {
		t.Fatalf("malformed pre-push ref line must fail with PYLON073, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}

	// Pushing HEAD when tracked tree has uncommitted changes must fail.
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runPylonStdin(t, dir, headLine, "gate", "pre-push", "--pylons", dir)
	if code != 1 {
		t.Fatalf("pushing with dirty tracked tree must block pre-push, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "PYLON073") {
		t.Fatalf("expected PYLON073 for dirty tracked tree, got stdout=%s stderr=%s", stdout, stderr)
	}
}

func TestGatePreCommitSubdirLedgerRelativePaths(t *testing.T) {
	repo := t.TempDir()
	kb := filepath.Join(repo, "pylons")
	for _, sub := range []string{"manifests", "quirks", "packages"} {
		if err := os.MkdirAll(filepath.Join(kb, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(kb, "manifests", "pylons.yaml"), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kb, "README.md"), []byte("# KB\n\nSee [q](quirks/q.md).\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	qDoc := "---\ntitle: q\ntype: quirk\nstatus: active\npackage: p\nguard: test\nsources: []\nai_authored_contributed: no\nvolume_pressure: none\n---\n\n## Symptom\n\ns\n\n## Cause\n\nc\n\n## Resolution\n\nr\n"
	if err := os.WriteFile(filepath.Join(kb, "quirks", "q.md"), []byte(qDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun := func(args ...string) {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	gitRun("init", "-q", "-b", "main")
	gitRun("config", "user.email", "t@example.com")
	gitRun("config", "user.name", "t")
	gitRun("add", "-Af", ".")
	gitRun("commit", "-qm", "init")
	if code, _, _ := runPylonStdin(t, kb, "", "manifest", "rules", "--pylons", kb); code != 0 {
		t.Fatal("manifest rules failed")
	}
	if code, _, _ := runPylonStdin(t, kb, "", "manifest", "packages", "--pylons", kb); code != 0 {
		t.Fatal("manifest packages failed")
	}
	gitRun("add", "-Af", ".")
	gitRun("commit", "-qm", "manifests")

	// Staged markdown deleted in working tree must be caught with ledger-relative path.
	if err := os.WriteFile(filepath.Join(kb, "quirks", "q.md"), []byte(strings.Replace(qDoc, "title: q", "title: q2", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun("add", "pylons/quirks/q.md")
	if err := os.Remove(filepath.Join(kb, "quirks", "q.md")); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runPylonStdin(t, kb, "", "gate", "pre-commit", "--pylons", kb)
	if code != 1 || !strings.Contains(stdout, "PYLON073") || !strings.Contains(stdout, "quirks/q.md") {
		t.Fatalf("subdir deleted staged markdown must block with PYLON073, got %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
}
