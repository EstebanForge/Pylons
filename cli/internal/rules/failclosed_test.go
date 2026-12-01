// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/report"
)

func TestLintFailClosedOnIOAndGitErrors(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 0000 permissions require non-root POSIX")
	}

	t.Run("unreadable markdown file produces FORCED PYLON001", func(t *testing.T) {
		kb := t.TempDir()
		if err := os.MkdirAll(filepath.Join(kb, "manifests"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kb, "manifests", "pylons.yaml"), []byte("version: 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(kb, "notes"), 0o755); err != nil {
			t.Fatal(err)
		}
		doc := filepath.Join(kb, "notes", "secret.md")
		if err := os.WriteFile(doc, []byte("---\ntitle: x\n---\n"), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(doc, 0o644) })

		findings := Lint(kb, LintOptions{})
		var found bool
		for _, f := range findings {
			if f.RuleID == "PYLON001" && f.Grade == report.GradeForced && strings.Contains(f.File, "notes/secret.md") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected FORCED PYLON001 for unreadable file, got %+v", findings)
		}
	})

	t.Run("unreadable directory produces FORCED PYLON001", func(t *testing.T) {
		kb := t.TempDir()
		if err := os.MkdirAll(filepath.Join(kb, "manifests"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kb, "manifests", "pylons.yaml"), []byte("version: 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		locked := filepath.Join(kb, "plans")
		if err := os.MkdirAll(locked, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

		findings := Lint(kb, LintOptions{})
		var found bool
		for _, f := range findings {
			if f.RuleID == "PYLON001" && f.Grade == report.GradeForced && strings.Contains(f.File, "plans") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected FORCED PYLON001 for unreadable dir, got %+v", findings)
		}
	})

	t.Run("unreadable baseline produces FORCED PYLON001", func(t *testing.T) {
		kb := t.TempDir()
		if err := os.MkdirAll(filepath.Join(kb, "manifests"), 0o755); err != nil {
			t.Fatal(err)
		}
		base := filepath.Join(kb, "manifests", "baseline.json")
		if err := os.WriteFile(base, []byte("{}\n"), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(base, 0o644) })

		kept, _, _ := ApplyBaseline(kb, nil)
		var found bool
		for _, f := range kept {
			if f.RuleID == "PYLON001" && f.Grade == report.GradeForced && f.File == "manifests/baseline.json" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected FORCED PYLON001 for unreadable baseline.json, got %+v", kept)
		}
	})

	t.Run("changed-only outside git repo fails closed", func(t *testing.T) {
		kb := t.TempDir()
		if err := os.MkdirAll(filepath.Join(kb, "manifests"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kb, "manifests", "pylons.yaml"), []byte("version: 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		findings := Lint(kb, LintOptions{ChangedOnly: true})
		var found bool
		for _, f := range findings {
			if f.RuleID == "PYLON001" && f.Grade == report.GradeForced {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected FORCED PYLON001 when ChangedOnly fails git diff, got %+v", findings)
		}
	})
}
