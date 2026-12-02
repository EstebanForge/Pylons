// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// codeGateKB builds a ledger that maps app to a separate code repo and
// declares an accepted plan whose contract.editing covers repo://app/src/a.go.
// The ledger carries a copy of the built binary at bin/pylon, as a real
// install would.
func codeGateKB(t *testing.T) (ledger, code string) {
	t.Helper()
	pwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	ledger = t.TempDir()
	codeDir := t.TempDir()
	for _, dir := range [][]string{{ledger, "manifests"}, {ledger, "plans"}, {codeDir, "src"}} {
		if err := os.MkdirAll(filepath.Join(dir...), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	yaml := fmt.Sprintf("version: 1\nprojects:\n  app:\n    path: %s\n", codeDir)
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := "---\ntitle: \"Ship a\"\ntype: plan\nstatus: accepted\ncreated: 2026-12-02\nupdated: 2026-12-02\nowners:\n  - Pylons\ncontract:\n  stable: []\n  unstable: []\n  editing:\n    - repo://app/src/a.go\n---\n\n# Ship a\n"
	if err := os.WriteFile(filepath.Join(ledger, "plans", "ship.md"), []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(pwd, "..", "..", "..", "pylons", "bin", "pylon"))
	if err != nil {
		t.Fatalf("read built binary (build before go test): %v", err)
	}
	if err := os.MkdirAll(filepath.Join(ledger, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ledger, "bin", "pylon"), src, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", codeDir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	return ledger, codeDir
}

func stageCodeFile(t *testing.T, code, rel, content string) {
	t.Helper()
	path := filepath.Join(code, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", code, "add", rel).CombinedOutput(); err != nil {
		t.Fatalf("git add %s: %v: %s", rel, err, out)
	}
}

func setCodePointer(t *testing.T, code, ledger string) {
	t.Helper()
	if out, err := exec.Command("git", "-C", code, "config", "--local", "pylons.root", ledger).CombinedOutput(); err != nil {
		t.Fatalf("set pointer: %v: %s", err, out)
	}
}

func TestGateCodePreCommitNoPointerWarnsAndPasses(t *testing.T) {
	_, code := codeGateKB(t)
	stageCodeFile(t, code, "src/a.go", "package a\n")

	codeN, stdout, stderr := runPylonStdin(t, code, "", "gate", "code-pre-commit")
	if codeN != 0 {
		t.Fatalf("no pointer must warn and pass, got exit %d (stdout: %s, stderr: %s)", codeN, stdout, stderr)
	}
	if !strings.Contains(stderr, "pylons.root") {
		t.Fatalf("expected a pointer warning on stderr, got: %s", stderr)
	}
}

func TestGateCodePreCommitMissingBinaryFailsClosed(t *testing.T) {
	ledger, code := codeGateKB(t)
	setCodePointer(t, code, ledger)
	if err := os.Remove(filepath.Join(ledger, "bin", "pylon")); err != nil {
		t.Fatal(err)
	}
	stageCodeFile(t, code, "src/a.go", "package a\n")

	codeN, _, stderr := runPylonStdin(t, code, "", "gate", "code-pre-commit")
	if codeN == 0 {
		t.Fatalf("pointer without a binary must fail closed, got exit 0 (stderr: %s)", stderr)
	}
}

func TestGateCodePreCommitBlocksEditingGlobCollision(t *testing.T) {
	ledger, code := codeGateKB(t)
	setCodePointer(t, code, ledger)
	stageCodeFile(t, code, "src/a.go", "package a\n")

	codeN, stdout, _ := runPylonStdin(t, code, "", "gate", "code-pre-commit")
	if codeN != 1 {
		t.Fatalf("staged path inside contract.editing must block, got exit %d", codeN)
	}
	if !strings.Contains(stdout, "PYLON-CHECK-EDITING") {
		t.Fatalf("expected PYLON-CHECK-EDITING finding, got: %s", stdout)
	}
}

func TestGateCodePreCommitCleanTreePasses(t *testing.T) {
	ledger, code := codeGateKB(t)
	setCodePointer(t, code, ledger)

	if codeN, _, _ := runPylonStdin(t, code, "", "gate", "code-pre-commit"); codeN != 0 {
		t.Fatalf("nothing staged must pass, got exit %d", codeN)
	}
}

func TestGateCodePreCommitUnattributedPathWarnsAndPasses(t *testing.T) {
	// A ledger that maps only a subdirectory of the checkout leaves
	// staged paths outside that subdirectory unattributed.
	ledger, code := codeGateKB(t)
	yaml := fmt.Sprintf("version: 1\nprojects:\n  app:\n    path: %s\n", filepath.Join(code, "src"))
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	setCodePointer(t, code, ledger)
	stageCodeFile(t, code, "lib/util.go", "package util\n")

	codeN, _, stderr := runPylonStdin(t, code, "", "gate", "code-pre-commit")
	if codeN != 0 {
		t.Fatalf("a path no project maps must warn and pass, got exit %d", codeN)
	}
	if !strings.Contains(stderr, "lib/util.go") {
		t.Fatalf("expected the unattributed path named on stderr, got: %s", stderr)
	}
}

func TestGateCodePreCommitUnknownAliasFailsClosed(t *testing.T) {
	ledger, code := codeGateKB(t)
	setCodePointer(t, code, ledger)
	stageCodeFile(t, code, "src/a.go", "package a\n")

	if codeN, _, stderr := runPylonStdin(t, code, "", "gate", "code-pre-commit", "--project", "ghost"); codeN != 2 {
		t.Fatalf("an alias the ledger dropped must fail closed, got exit %d (stderr: %s)", codeN, stderr)
	}
}

func TestGateCodePreCommitStagedRenameChecksOldPath(t *testing.T) {
	ledger, code := codeGateKB(t)
	setCodePointer(t, code, ledger)
	stageCodeFile(t, code, "src/a.go", "package a\n")
	if out, err := exec.Command("git", "-C", code, "commit", "-q", "-m", "seed").CombinedOutput(); err != nil {
		t.Fatalf("seed commit: %v: %s", err, out)
	}
	// Rename the protected path out of its glob: the old path must
	// still be checked, or the protected surface escapes silently.
	if out, err := exec.Command("git", "-C", code, "mv", "src/a.go", "src/renamed.go").CombinedOutput(); err != nil {
		t.Fatalf("git mv: %v: %s", err, out)
	}

	if codeN, stdout, _ := runPylonStdin(t, code, "", "gate", "code-pre-commit"); codeN != 1 {
		t.Fatalf("a rename out of contract.editing must block on the old path, got exit %d (stdout: %s)", codeN, stdout)
	}
}
