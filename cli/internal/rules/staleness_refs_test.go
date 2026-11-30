// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/config"
)

// stalenessProject builds a git project whose worktree and history
// discriminate every verdict: live paths and symbols verify, deleted
// paths and removed symbols have history proof and grade dead, and
// never-existing names have no proof and stay unknown.
func stalenessProject(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	commit := func(msg string) {
		cmd := exec.Command("git", "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-m", msg)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git commit: %v: %s", err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	run("init", "-q", "-b", "main")
	write := func(rel, body string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/live.php", "<?php\nfunction live_fn() {}\nfunction removed_fn() {}\n")
	write("src/gone.php", "<?php\nfunction gone_helper() {}\n")
	run("add", "-A")
	commit("c1: live with removed_fn and gone.php")
	write("src/live.php", "<?php\nfunction live_fn() {}\n")
	run("rm", "-q", "src/gone.php")
	run("add", "-A")
	commit("c2: remove gone.php and removed_fn")
}

// stalenessLedger wires a ledger to the project and writes the probe
// document naming every verdict shape.
func stalenessLedger(t *testing.T, root, projPath string, docs map[string]string) string {
	t.Helper()
	ledger := filepath.Join(root, "ledger")
	if err := os.MkdirAll(filepath.Join(ledger, "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "version: 1\nschemes: []\nprojects:\n  proj:\n    path: " + projPath + "\n"
	if err := os.MkdirAll(filepath.Join(ledger, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, body := range docs {
		if rel == "manifests/pylons.yaml" {
			continue
		}
		p := filepath.Join(ledger, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return ledger
}

func mustLoadCfg(t *testing.T, ledger string) config.Config {
	t.Helper()
	cfg, err := config.Load(ledger)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	return cfg
}

func TestReviewReferenceStalenessClassifiesVerdicts(t *testing.T) {
	root := t.TempDir()
	stalenessProject(t, filepath.Join(root, "proj"))
	probe := "---\ntitle: Probe\ntype: reference\nstatus: active\n---\n\n# Probe\n\n- repo://proj/src/live.php\n- repo://proj/src/gone.php\n- repo://proj/src/typo.php\n- repo://proj/src/live.php::live_fn\n- repo://proj/src/live.php::removed_fn\n- repo://proj/src/live.php::ghost_fn\n- repo://proj/src/gone.php::gone_helper\n"
	ledger := stalenessLedger(t, root, "../proj", map[string]string{
		"references/probe.md": probe,
	})
	findings := ReviewReferenceStaleness(ledger, true)
	if n := len(findings); n != 1 {
		t.Fatalf("one advisory per document with dead refs, got %d: %+v", n, findings)
	}
	f := findings[0]
	if f.RuleID != "PYLON071" || f.Grade != "ADVISORY" || f.File != "references/probe.md" {
		t.Fatalf("wrong finding shape: %+v", f)
	}
	for _, want := range []string{"src/gone.php", "removed_fn"} {
		if !strings.Contains(f.Message, want) {
			t.Fatalf("finding must name %q: %s", want, f.Message)
		}
	}
	for _, absent := range []string{"typo", "ghost_fn", "live_fn"} {
		if strings.Contains(f.Message, absent) {
			t.Fatalf("finding must not name %q (only dead refs): %s", absent, f.Message)
		}
	}
	// Verdict counts feed the corpus census: 2 verified, 3 dead, 2 unknown.
	s := NewRefStaleness(ledger, mustLoadCfg(t, ledger))
	v, d, u, _ := s.Classify(probe)
	if v != 2 || d != 3 || u != 2 {
		t.Fatalf("verdict counts 2/3/2, got %d/%d/%d", v, d, u)
	}
	// A document with no repo:// references counts nothing.
	v, d, u, dead := s.Classify("# plain\n\nno references here\n")
	if v != 0 || d != 0 || u != 0 || len(dead) != 0 {
		t.Fatalf("plain document must classify nothing, got %d/%d/%d %v", v, d, u, dead)
	}
}

func TestReviewReferenceStalenessShallowCloneNeverDead(t *testing.T) {
	root := t.TempDir()
	stalenessProject(t, filepath.Join(root, "proj"))
	// A shallow clone has no history proof: gone.php is absent from the
	// tree and unprovable, so the grade falls to unknown, never dead.
	// git ignores --depth on plain local-path clones; file:// forces
	// the shallow pack so the fixture really has no history.
	cmd := exec.Command("git", "clone", "-q", "--depth", "1",
		"file://"+filepath.Join(root, "proj"), filepath.Join(root, "shallow"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("shallow clone: %v: %s", err, out)
	}
	probe := "---\ntitle: Shallow\ntype: reference\nstatus: active\n---\n\n# Shallow\n\n- repo://shallow/src/gone.php\n"
	ledger := stalenessLedger(t, root, "../proj", map[string]string{
		"references/shallow.md": probe,
	})
	cfg := "version: 1\nschemes: []\nprojects:\n  proj:\n    path: ../proj\n  shallow:\n    path: ../shallow\n"
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if findings := ReviewReferenceStaleness(ledger, true); len(findings) != 0 {
		t.Fatalf("shallow history is unprovable: no dead finding, got %+v", findings)
	}
}

func TestLintRunsReferenceStalenessOnChangedDocs(t *testing.T) {
	root := t.TempDir()
	stalenessProject(t, filepath.Join(root, "proj"))
	probe := "---\ntitle: Probe\ntype: reference\nstatus: active\n---\n\n# Probe\n\n- repo://proj/src/gone.php\n"
	ledger := stalenessLedger(t, root, "../proj", map[string]string{
		"references/probe.md": probe,
	})
	// Full lint does not run the reference pass.
	for _, f := range Lint(ledger, LintOptions{}) {
		if f.RuleID == "PYLON071" {
			t.Fatalf("full lint must not run the reference pass: %+v", f)
		}
	}
	// The gate mode lints staged files, and the pass rides there.
	stager := exec.Command("git", "init", "-q", "-b", "main")
	stager.Dir = ledger
	if out, err := stager.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	adder := exec.Command("git", "add", "-Af", "references/probe.md")
	adder.Dir = ledger
	if out, err := adder.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, out)
	}
	found := false
	for _, f := range Lint(ledger, LintOptions{ChangedOnly: true}) {
		if f.RuleID == "PYLON071" {
			found = true
		}
	}
	if !found {
		t.Fatal("changed-document lint must flag the dead reference")
	}
}

// stalenessDirProject builds a project whose directories, wrappers,
// and oversized files discriminate the hard verdict shapes: a live
// directory verifies, a deleted directory dies on history proof, a
// symbol prefix of a live symbol stays unknown, and a file past the
// read cap proves nothing either way.
func stalenessDirProject(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	commit := func(msg string) {
		cmd := exec.Command("git", "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-m", msg)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git commit: %v: %s", err, out)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run("init", "-q", "-b", "main")
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("handlers/h.php", "<?php\nfunction h() {}\n")
	write("gone/g.php", "<?php\nfunction g() {}\n")
	write("live.php", "<?php\nfunction live_fn() {}\n")
	write("gone.php", "<?php\nfunction gone_thing() {}\n")
	pad := strings.Repeat("<?php // pad\n", 350000)
	write("big.php", pad+"<?php\nfunction big_fn() {}\n")
	run("add", "-A")
	commit("c1: everything lives")
	run("rm", "-q", "-r", "gone")
	run("rm", "-q", "gone.php")
	run("add", "-A")
	commit("c2: delete the gone directory and file")
}

func TestReferenceStalenessDirectoryRefs(t *testing.T) {
	root := t.TempDir()
	stalenessDirProject(t, filepath.Join(root, "proj"))
	probe := "---\ntitle: Dirs\ntype: reference\nstatus: active\n---\n\n# Dirs\n\n- repo://proj/handlers\n- repo://proj/gone\n- repo://proj/never\n"
	ledger := stalenessLedger(t, root, "../proj", map[string]string{
		"references/dirs.md": probe,
	})
	s := NewRefStaleness(ledger, mustLoadCfg(t, ledger))
	v, d, u, _ := s.Classify(probe)
	if v != 1 || d != 1 || u != 1 {
		t.Fatalf("directory verdicts 1/1/1, got %d/%d/%d", v, d, u)
	}
}

func TestReferenceStalenessSymbolProofUsesWordBoundary(t *testing.T) {
	root := t.TempDir()
	stalenessDirProject(t, filepath.Join(root, "proj"))
	probe := "---\ntitle: Prefix\ntype: reference\nstatus: active\n---\n\n# Prefix\n\n- repo://proj/live.php::live\n"
	ledger := stalenessLedger(t, root, "../proj", map[string]string{
		"references/prefix.md": probe,
	})
	s := NewRefStaleness(ledger, mustLoadCfg(t, ledger))
	_, d, u, _ := s.Classify(probe)
	if d != 0 || u != 1 {
		t.Fatalf("a prefix of a live symbol is a typo, not a death: dead=%d unknown=%d", d, u)
	}
}

func TestReferenceStalenessRefPinnedTree(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	stalenessProject(t, proj)
	// The worktree deletes a file the pinned ref still carries, and
	// adds one the ref never saw: the pin judges the ref tree.
	if out, err := exec.Command("git", "-C", proj, "rm", "-q", "src/live.php").CombinedOutput(); err != nil {
		t.Fatalf("worktree rm: %v: %s", err, out)
	}
	ledger := stalenessLedger(t, root, "../proj", map[string]string{
		"references/pinned.md": "---\ntitle: Pinned\ntype: reference\nstatus: active\n---\n\n# Pinned\n\n- repo://proj/src/live.php\n",
	})
	cfg := "version: 1\nschemes: []\nprojects:\n  proj:\n    path: ../proj\n    ref: main\n"
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewRefStaleness(ledger, mustLoadCfg(t, ledger))
	v, d, _, _ := s.Classify("---\nx\n---\n\n- repo://proj/src/live.php\n")
	if v != 1 || d != 0 {
		t.Fatalf("a file present at the pinned ref verifies: verified=%d dead=%d", v, d)
	}
}

func TestReferenceStalenessSkipsArchiveAndNonLintZones(t *testing.T) {
	root := t.TempDir()
	stalenessDirProject(t, filepath.Join(root, "proj"))
	ledger := stalenessLedger(t, root, "../proj", map[string]string{
		"references/archive/hist.md": "---\ntitle: H\ntype: reference\nstatus: active\n---\n\n- repo://proj/gone.php\n",
		"prompts/note.md":            "- repo://proj/gone.php\n",
		"skills/s.md":                "- repo://proj/gone.php\n",
	})
	if findings := ReviewReferenceStaleness(ledger, true); len(findings) != 0 {
		t.Fatalf("archive and non-lint zones carry census, not findings: %+v", findings)
	}
}

func TestReferenceStalenessTrimsMarkdownWrappers(t *testing.T) {
	root := t.TempDir()
	stalenessDirProject(t, filepath.Join(root, "proj"))
	probe := "---\ntitle: W\ntype: reference\nstatus: active\n---\n\n# W\n\nSee **repo://proj/gone.php** for the old flow.\n"
	ledger := stalenessLedger(t, root, "../proj", map[string]string{
		"references/w.md": probe,
	})
	s := NewRefStaleness(ledger, mustLoadCfg(t, ledger))
	_, d, _, names := s.Classify(probe)
	if d != 1 || len(names) != 1 || !strings.Contains(names[0], "repo://proj/gone.php") {
		t.Fatalf("a bold-wrapped dead reference must still die, got dead=%d %v", d, names)
	}
}

func TestReferenceStalenessOversizedFileSymbolUnknown(t *testing.T) {
	root := t.TempDir()
	stalenessDirProject(t, filepath.Join(root, "proj"))
	probe := "---\ntitle: Big\ntype: reference\nstatus: active\n---\n\n# Big\n\n- repo://proj/big.php::big_fn\n"
	ledger := stalenessLedger(t, root, "../proj", map[string]string{
		"references/big.md": probe,
	})
	s := NewRefStaleness(ledger, mustLoadCfg(t, ledger))
	_, d, u, _ := s.Classify(probe)
	if d != 0 || u != 1 {
		t.Fatalf("a symbol past the read cap proves nothing: dead=%d unknown=%d", d, u)
	}
}

func TestLintChangedSetIsLedgerRelative(t *testing.T) {
	root := t.TempDir()
	stalenessProject(t, filepath.Join(root, "proj"))
	repo := filepath.Join(root, "repo")
	ledger := filepath.Join(repo, "ledger")
	if err := os.MkdirAll(filepath.Join(ledger, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "version: 1\nschemes: []\nprojects:\n  proj:\n    path: ../../proj\n"
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := "---\ntitle: Sub\ntype: reference\nstatus: active\n---\n\n- repo://proj/src/gone.php\n"
	if err := os.MkdirAll(filepath.Join(ledger, "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ledger, "references", "sub.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(dir string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run(repo, "init", "-q", "-b", "main")
	run(repo, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "--allow-empty", "-m", "c0")
	run(repo, "add", "-Af", "ledger")
	found := false
	for _, f := range Lint(ledger, LintOptions{ChangedOnly: true}) {
		if f.RuleID == "PYLON071" {
			found = true
		}
	}
	if !found {
		t.Fatal("a ledger inside a repo subdirectory must still see its staged documents")
	}
}
