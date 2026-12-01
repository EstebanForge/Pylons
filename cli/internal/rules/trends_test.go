// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestReviewTrends(t *testing.T) {
	kb := t.TempDir()
	mustWriteFile(t, filepath.Join(kb, "manifests/pylons.yaml"), "version: 1\n")
	// Commit 1: a plan with 2 advisories (missing wrong_if? no, wrong_if is FORCED;
	// use PYLON040 unproven stable contracts for advisory burn-down).
	mustWriteFile(t, filepath.Join(kb, "plans/p1.md"), "---\ntitle: P1\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/a.go::A\n      wrong_if: \"breaks\"\n    - kind: symbol\n      id: repo://app/a.go::B\n      wrong_if: \"breaks\"\ntags: [plans]\n---\n\n# P1\n")
	shell("git", "-C", kb, "init", "-q")
	shell("git", "-C", kb, "add", ".")
	shell("git", "-C", kb, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "feat: add unproven contracts")

	// Commit 2: prove one contract -> advisory count drops by 1 (burn-down).
	mustWriteFile(t, filepath.Join(kb, "plans/p1.md"), "---\ntitle: P1\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/a.go::A\n      wrong_if: \"breaks\"\n      verified_by: a_test.go::TestA\n    - kind: symbol\n      id: repo://app/a.go::B\n      wrong_if: \"breaks\"\ntags: [plans]\n---\n\n# P1\n")
	shell("git", "-C", kb, "add", ".")
	shell("git", "-C", kb, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "fix: prove contract A")

	rep1, err := ReviewTrends(kb, "", "30d")
	if err != nil {
		t.Fatalf("ReviewTrends: %v", err)
	}
	if len(rep1.Commits) != 2 {
		t.Fatalf("expected 2 commits, got %d", len(rep1.Commits))
	}
	if rep1.Commits[0].ByRule["PYLON040"] != 2 {
		t.Fatalf("commit 0 PYLON040 = %d, want 2", rep1.Commits[0].ByRule["PYLON040"])
	}
	if rep1.Commits[1].ByRule["PYLON040"] != 1 {
		t.Fatalf("commit 1 PYLON040 = %d, want 1", rep1.Commits[1].ByRule["PYLON040"])
	}
	if rep1.Commits[1].RatchetDelta != -1 {
		t.Fatalf("commit 1 RatchetDelta = %d, want -1", rep1.Commits[1].RatchetDelta)
	}

	// Byte-stable JSON across repeated runs.
	rep2, err := ReviewTrends(kb, "", "30d")
	if err != nil {
		t.Fatalf("ReviewTrends second run: %v", err)
	}
	b1, err := json.Marshal(rep1)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := json.Marshal(rep2)
	if err != nil {
		t.Fatal(err)
	}
	if string(b1) != string(b2) {
		t.Fatalf("non-deterministic JSON:\n%s\nvs\n%s", b1, b2)
	}
}

func TestExtractTarRejectsTraversal(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, name := range []string{"../escape.txt", "/abs.txt", "safe.txt"} {
		body := []byte("x")
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}

	parent := t.TempDir()
	dst := filepath.Join(parent, "out")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := extractTar(buf.Bytes(), dst); err != nil {
		t.Fatalf("extractTar: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "escape.txt")); !os.IsNotExist(err) {
		t.Fatal("traversal entry must not be extracted")
	}
	if _, err := os.Stat(filepath.Join(dst, "abs.txt")); !os.IsNotExist(err) {
		t.Fatal("absolute entry must not be extracted")
	}
	if _, err := os.Stat(filepath.Join(dst, "safe.txt")); err != nil {
		t.Fatalf("safe entry missing: %v", err)
	}
}
