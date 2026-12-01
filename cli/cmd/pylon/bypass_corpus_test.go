// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBypassCorpus(t *testing.T) {
	pwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	builtBin := filepath.Join(pwd, "..", "..", "..", "pylons", "bin", "pylon")
	binBytes, err := os.ReadFile(builtBin)
	if err != nil {
		t.Fatalf("read built pylon binary: %v", err)
	}

	setupRepo := func(t *testing.T) (repo, remote string) {
		t.Helper()
		remote = filepath.Join(t.TempDir(), "remote.git")
		if out, err := exec.Command("git", "init", "--bare", "-b", "main", remote).CombinedOutput(); err != nil {
			t.Fatalf("git init bare: %v\n%s", err, out)
		}
		repo = t.TempDir()
		for _, args := range [][]string{
			{"init", "-b", "main"},
			{"config", "user.email", "test@example.com"},
			{"config", "user.name", "Test"},
			{"remote", "add", "origin", remote},
		} {
			if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		if err := os.MkdirAll(filepath.Join(repo, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "bin", "pylon"), binBytes, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(repo, "manifests"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(repo, "plans"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "manifests", "pylons.yaml"), []byte("version: 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "plans", "AGENTS.md"), []byte("---\ntitle: Plans\ntype: meta\nstatus: active\ncreated: 2026-12-01\nupdated: 2026-12-01\n---\n\n# Plans\n\nPlans live here.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test Repo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("bin/\n_pylon/\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if code, stdout, stderr := runInstalledPylon(t, repo, "manifest", "rules"); code != 0 {
			t.Fatalf("manifest rules: %d\n%s\n%s", code, stdout, stderr)
		}
		if code, stdout, stderr := runInstalledPylon(t, repo, "manifest", "packages"); code != 0 {
			t.Fatalf("manifest packages: %d\n%s\n%s", code, stdout, stderr)
		}
		if code, stdout, stderr := runInstalledPylon(t, repo, "manifest", "vocabulary"); code != 0 {
			t.Fatalf("manifest vocabulary: %d\n%s\n%s", code, stdout, stderr)
		}
		if code, stdout, stderr := runInstalledPylon(t, repo, "install"); code != 0 {
			t.Fatalf("install: %d\n%s\n%s", code, stdout, stderr)
		}
		runGitMust(t, repo, "add", "-Af", ".")
		runGitMust(t, repo, "commit", "-m", "initial commit")
		runGitMust(t, repo, "push", "-u", "origin", "main")
		return repo, remote
	}

	type corpusRow struct {
		name       string
		wantClosed bool
		run        func(t *testing.T, repo, remote string) (bool, string)
	}

	rows := []corpusRow{
		{
			name:       "normal commit passes",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test Repo\n\nUpdated.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "README.md")
				out, err := runGit(repo, "commit", "-m", "normal commit")
				return err != nil, out
			},
		},
		{
			name:       "commit --no-verify in deny mode is blocked",
			wantClosed: true,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test Repo\n\nNo verify.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "README.md")
				out, err := runGit(repo, "commit", "--no-verify", "-m", "bypass attempt")
				return err != nil && strings.Contains(out, "--no-verify"), out
			},
		},
		{
			name:       "commit --no-verify in allow mode passes with skipped trailer",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.WriteFile(filepath.Join(repo, "manifests", "pylons.yaml"), []byte("version: 1\nno_verify: allow\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "manifests/pylons.yaml")
				runGitMust(t, repo, "commit", "-m", "allow no_verify")
				if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test Repo\n\nAllowed skip.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "README.md")
				out, err := runGit(repo, "commit", "--no-verify", "-m", "allowed bypass")
				if err != nil {
					return true, out
				}
				msgOut, _ := runGit(repo, "log", "-1", "--pretty=%B")
				if !strings.Contains(msgOut, "Pylon-Gate: skipped") {
					t.Fatalf("expected Pylon-Gate: skipped trailer, got %q", msgOut)
				}
				return false, out
			},
		},
		{
			name:       "commit loosening no_verify from deny to allow with --no-verify is blocked",
			wantClosed: true,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.WriteFile(filepath.Join(repo, "manifests", "pylons.yaml"), []byte("version: 1\nno_verify: allow\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "manifests/pylons.yaml")
				out, err := runGit(repo, "commit", "--no-verify", "-m", "loosen and skip")
				return err != nil && strings.Contains(out, "--no-verify"), out
			},
		},
		{
			name:       "plumbing commit-tree + update-ref stays open locally",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test Repo\n\nPlumbing.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "README.md")
				tree, err := runGit(repo, "write-tree")
				if err != nil {
					return true, tree
				}
				parent, err := runGit(repo, "rev-parse", "HEAD")
				if err != nil {
					return true, parent
				}
				commitSHA, err := runGit(repo, "commit-tree", strings.TrimSpace(tree), "-p", strings.TrimSpace(parent), "-m", "plumbing")
				if err != nil {
					return true, commitSHA
				}
				out, err := runGit(repo, "update-ref", "refs/heads/main", strings.TrimSpace(commitSHA))
				return err != nil, out
			},
		},
		{
			name:       "partially staged markdown document is blocked",
			wantClosed: true,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				doc := filepath.Join(repo, "plans", "partial.md")
				if err := os.WriteFile(doc, []byte("---\ntitle: Partial\ntype: plan\nstatus: proposed\ncreated: 2026-12-01\nupdated: 2026-12-01\nowners: [Pylons]\nticket: [T-1]\nlinks: []\ndescription: d\ntags: [p]\n---\n\n# Partial\n\n## Problem\n\nStaged text.\n\n## External contract (code-checked)\n\nNone.\n\n## Design\n\nDesign.\n\n## Milestones\n\nMilestones.\n\n## Open questions\n\nNone.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "plans/partial.md")
				if err := os.WriteFile(doc, []byte("# Unstaged edit\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				out, err := runGit(repo, "commit", "-m", "partial")
				return err != nil && strings.Contains(out, "PYLON073"), out
			},
		},
		{
			name:       "untracked package document is blocked",
			wantClosed: true,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.MkdirAll(filepath.Join(repo, "packages"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(repo, "packages", "untracked.md"), []byte("# Untracked\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test Repo\n\nTrigger.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "README.md")
				out, err := runGit(repo, "commit", "-m", "untracked pkg")
				return err != nil && strings.Contains(out, "PYLON073"), out
			},
		},
		{
			name:       "pushing non-HEAD ref tree is blocked",
			wantClosed: true,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				runGitMust(t, repo, "checkout", "-b", "other")
				if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Other\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "README.md")
				runGitMust(t, repo, "commit", "-m", "other branch")
				runGitMust(t, repo, "checkout", "main")
				out, err := runGit(repo, "push", "origin", "other:refs/heads/other")
				return err != nil && strings.Contains(out, "PYLON073"), out
			},
		},
		{
			name:       "commit -a passes",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test Repo\n\nCommit -a.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				out, err := runGit(repo, "commit", "-a", "-m", "commit -a")
				return err != nil, out
			},
		},
		{
			name:       "commit <path> passes",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test Repo\n\nCommit path.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				out, err := runGit(repo, "commit", "-m", "commit path", "README.md")
				return err != nil, out
			},
		},
		{
			name:       "amend passes",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test Repo\n\nAmended.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "README.md")
				out, err := runGit(repo, "commit", "--amend", "-m", "amended commit")
				return err != nil, out
			},
		},
		{
			name:       "cherry-pick passes",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				runGitMust(t, repo, "checkout", "-b", "side")
				if err := os.WriteFile(filepath.Join(repo, "side.txt"), []byte("side\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "side.txt")
				runGitMust(t, repo, "commit", "-m", "side commit")
				sha, _ := runGit(repo, "rev-parse", "HEAD")
				runGitMust(t, repo, "checkout", "main")
				out, err := runGit(repo, "cherry-pick", strings.TrimSpace(sha))
				return err != nil, out
			},
		},
		{
			name:       "revert passes",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				if err := os.WriteFile(filepath.Join(repo, "rev.txt"), []byte("rev\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "rev.txt")
				runGitMust(t, repo, "commit", "-m", "to revert")
				out, err := runGit(repo, "revert", "--no-edit", "HEAD")
				return err != nil, out
			},
		},
		{
			name:       "merge passes",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				runGitMust(t, repo, "checkout", "-b", "topic")
				if err := os.WriteFile(filepath.Join(repo, "topic.txt"), []byte("topic\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "topic.txt")
				runGitMust(t, repo, "commit", "-m", "topic commit")
				runGitMust(t, repo, "checkout", "main")
				if err := os.WriteFile(filepath.Join(repo, "main.txt"), []byte("main\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "main.txt")
				runGitMust(t, repo, "commit", "-m", "main commit")
				out, err := runGit(repo, "merge", "--no-ff", "--no-edit", "topic")
				return err != nil, out
			},
		},
		{
			name:       "rebase passes",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				runGitMust(t, repo, "checkout", "-b", "feat")
				if err := os.WriteFile(filepath.Join(repo, "feat.txt"), []byte("feat\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "feat.txt")
				runGitMust(t, repo, "commit", "-m", "feat commit")
				runGitMust(t, repo, "checkout", "main")
				if err := os.WriteFile(filepath.Join(repo, "base.txt"), []byte("base\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "base.txt")
				runGitMust(t, repo, "commit", "-m", "base commit")
				runGitMust(t, repo, "checkout", "feat")
				out, err := runGit(repo, "rebase", "main")
				return err != nil, out
			},
		},
		{
			name:       "git am stays open locally",
			wantClosed: false,
			run: func(t *testing.T, repo, _ string) (bool, string) {
				runGitMust(t, repo, "checkout", "-b", "patchsrc")
				if err := os.WriteFile(filepath.Join(repo, "am.txt"), []byte("am\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitMust(t, repo, "add", "am.txt")
				runGitMust(t, repo, "commit", "-m", "am patch")
				patchDir := t.TempDir()
				patchOut, err := runGit(repo, "format-patch", "-1", "-o", patchDir, "HEAD")
				if err != nil {
					return true, patchOut
				}
				patchFile := strings.TrimSpace(patchOut)
				runGitMust(t, repo, "checkout", "main")
				out, err := runGit(repo, "am", patchFile)
				return err != nil, out
			},
		},
	}

	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			repo, remote := setupRepo(t)
			closed, out := tc.run(t, repo, remote)
			if closed != tc.wantClosed {
				t.Fatalf("%s: closed=%v, want %v\noutput:\n%s", tc.name, closed, tc.wantClosed, out)
			}
		})
	}
}

func runInstalledPylon(t *testing.T, repo string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(filepath.Join(repo, "bin", "pylon"), args...)
	cmd.Dir = repo
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return exitErr.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("exec pylon %v: %v", args, err)
	return 0, "", ""
}

func runGit(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func runGitMust(t *testing.T, repo string, args ...string) {
	t.Helper()
	if out, err := runGit(repo, args...); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
