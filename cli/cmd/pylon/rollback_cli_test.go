// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCLIMergeDangerRequireRollbackNote(t *testing.T) {
	kb := t.TempDir()
	writeTestFile(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\n")

	missing := filepath.Join(t.TempDir(), "missing.md")
	writeTestFile(t, missing, "Merge danger: one-way | blast radius: schema\n\nData migration: none\n")
	if code := run([]string{"review", "merge-danger", "--body", missing, "--require-rollback-note", "--pylons", kb}); code != 1 {
		t.Fatalf("expected exit 1 on missing Rollback:, got %d", code)
	}

	valid := filepath.Join(t.TempDir(), "valid.md")
	writeTestFile(t, valid, "Merge danger: one-way | blast radius: schema\n\nData migration: none\n\nRollback: revert migration\n")
	if code := run([]string{"review", "merge-danger", "--body", valid, "--require-rollback-note", "--pylons", kb}); code != 0 {
		t.Fatalf("expected exit 0 with Rollback:, got %d", code)
	}
}

func TestCLISelfUpdateRollback(t *testing.T) {
	kb := t.TempDir()
	writeTestFile(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\n")
	if code := run([]string{"self-update", "--rollback", "--pylons", kb}); code != 2 {
		t.Fatalf("expected exit 2 when no backup exists, got %d", code)
	}

	// Set up a minimal installed + backup state without backup.json.
	_ = os.MkdirAll(filepath.Join(kb, "bin"), 0o755)
	_ = os.MkdirAll(filepath.Join(kb, "templates"), 0o755)
	writeTestFile(t, filepath.Join(kb, "templates", "a.md"), "v2\n")
	writeTestFile(t, filepath.Join(kb, "_pylons-backup", "latest"), "1.0.0\n")
	writeTestFile(t, filepath.Join(kb, "_pylons-backup", "1.0.0", "templates", "a.md"), "v1\n")
	// Missing backup.json must exit 2.
	if code := run([]string{"self-update", "--rollback", "--pylons", kb}); code != 2 {
		t.Fatalf("expected exit 2 on missing backup.json, got %d", code)
	}
	if code := run([]string{"self-update", "--rollback", "--dry-run", "--pylons", kb}); code != 2 {
		t.Fatalf("expected exit 2 on missing backup.json with --dry-run, got %d", code)
	}
}

func TestCLIReviewTrends(t *testing.T) {
	kb := t.TempDir()
	writeTestFile(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\n")
	if code := run([]string{"review", "trends", "--format=sarif", "--pylons", kb}); code != 2 {
		t.Fatalf("expected exit 2 on sarif format, got %d", code)
	}
	if code := run([]string{"review", "trends", "--window", "bad", "--pylons", kb}); code != 2 {
		t.Fatalf("expected exit 2 on invalid window, got %d", code)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
