// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package install

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// codeGateFixture builds a ledger that maps alias app to a separate code
// repository checkout. The ledger needs manifests/pylons.yaml and the
// binary; the code repo needs nothing but git.
func codeGateFixture(t *testing.T) (ledger, code string) {
	t.Helper()
	ledger = t.TempDir()
	code = gitInit(t)
	if err := os.MkdirAll(filepath.Join(ledger, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := "version: 1\nprojects:\n  app:\n    path: " + code + "\n"
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	stubBinary(t, ledger)
	return ledger, code
}

func codeGitConfig(t *testing.T, code, key string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", code, "config", "--local", "--get", key).Output()
	if err != nil {
		t.Fatalf("read %s: %v", key, err)
	}
	return strings.TrimSpace(string(out))
}

func TestInstallCodeGateFreshRepo(t *testing.T) {
	ledger, code := codeGateFixture(t)

	res, err := InstallCodeGate(ledger, "app", false)
	if err != nil {
		t.Fatalf("InstallCodeGate: %v", err)
	}
	if len(res.WroteHooks) != 1 || res.WroteHooks[0] != "pre-commit" {
		t.Fatalf("expected the pre-commit shim written, got %+v", res)
	}

	shimPath := filepath.Join(code, ".pylon-githooks", "pre-commit")
	b, err := os.ReadFile(shimPath)
	if err != nil {
		t.Fatalf("read shim: %v", err)
	}
	shim := string(b)
	if !strings.Contains(shim, "gate code-pre-commit") {
		t.Fatalf("shim does not invoke the code gate: %s", shim)
	}
	if !strings.Contains(shim, "--project \"app\"") {
		t.Fatalf("shim does not pin the project alias: %s", shim)
	}
	if !strings.Contains(shim, filepath.Join(ledger, "bin", "pylon")) {
		t.Fatalf("shim does not embed the ledger binary path: %s", shim)
	}
	if info, err := os.Stat(shimPath); err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("shim is not executable: %v %v", info, err)
	}

	wantHooks := filepath.Join(code, ".pylon-githooks")
	if got := codeGitConfig(t, code, "core.hooksPath"); got != wantHooks {
		t.Fatalf("core.hooksPath = %q, want %q (absolute: linked worktrees resolve a relative path against their own toplevel)", got, wantHooks)
	}
	if got := codeGitConfig(t, code, "pylons.root"); got != ledger {
		t.Fatalf("pylons.root = %q, want %q", got, ledger)
	}
	exb, err := os.ReadFile(filepath.Join(code, ".git", "info", "exclude"))
	if err != nil || !strings.Contains(string(exb), ".pylon-githooks/") {
		t.Fatalf("the shim dir must be excluded from git add via .git/info/exclude: %v %s", err, exb)
	}

	// Re-running is idempotent: the shim is rewritten, no error.
	if _, err := InstallCodeGate(ledger, "app", false); err != nil {
		t.Fatalf("second InstallCodeGate: %v", err)
	}
}

func TestInstallCodeGateForeignHooksPathConflicts(t *testing.T) {
	ledger, code := codeGateFixture(t)
	if out, err := exec.Command("git", "-C", code, "config", "--local", "core.hooksPath", ".own-hooks").CombinedOutput(); err != nil {
		t.Fatalf("set hooksPath: %v: %s", err, out)
	}

	if _, err := InstallCodeGate(ledger, "app", false); !errors.Is(err, ErrHooksPathConflict) {
		t.Fatalf("want ErrHooksPathConflict, got %v", err)
	}
	if got := codeGitConfig(t, code, "core.hooksPath"); got != ".own-hooks" {
		t.Fatalf("conflicting hooksPath must stay untouched, got %q", got)
	}

	res, err := InstallCodeGate(ledger, "app", true)
	if err != nil {
		t.Fatalf("force takeover: %v", err)
	}
	if res.PreviousHooksPath != ".own-hooks" {
		t.Fatalf("PreviousHooksPath = %q, want .own-hooks", res.PreviousHooksPath)
	}
	if got := codeGitConfig(t, code, "core.hooksPath"); got != filepath.Join(code, ".pylon-githooks") {
		t.Fatalf("force must point hooksPath at the shim dir, got %q", got)
	}
}

func TestInstallCodeGateUnknownAliasErrors(t *testing.T) {
	ledger, _ := codeGateFixture(t)
	if _, err := InstallCodeGate(ledger, "nope", false); err == nil {
		t.Fatal("unknown alias must error")
	}
}

func TestInstallCodeGateMissingPathErrors(t *testing.T) {
	ledger, code := codeGateFixture(t)
	if err := os.RemoveAll(code); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallCodeGate(ledger, "app", false); err == nil {
		t.Fatal("a project path that does not exist must error")
	}
}

func TestInstallCodeGateSubdirCheckoutErrors(t *testing.T) {
	ledger, code := codeGateFixture(t)
	// Point the project at a subdirectory of the code repo: hooks would
	// gate the wrong toplevel.
	yaml := "version: 1\nprojects:\n  app:\n    path: " + filepath.Join(code, "sub") + "\n"
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(code, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallCodeGate(ledger, "app", false); err == nil {
		t.Fatal("a checkout that is not the repo toplevel must error")
	}
}

func TestInstallCodeGateUnsafeLedgerPathErrors(t *testing.T) {
	_, code := codeGateFixture(t)
	ledger := t.TempDir() + "/led\"ger"
	if err := os.MkdirAll(filepath.Join(ledger, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := "version: 1\nprojects:\n  app:\n    path: " + code + "\n"
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallCodeGate(ledger, "app", false); err == nil {
		t.Fatal("a ledger path the shim cannot embed safely must error")
	}
}
