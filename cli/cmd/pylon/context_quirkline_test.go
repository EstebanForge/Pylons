// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// quirkLineLedger builds a temp ledger with one tracked project
// (alias alpha, path proj) and n top-level quirk docs whose sources
// name repo://alpha/src/x.go.
func quirkLineLedger(t *testing.T, root string, quirks int) string {
	t.Helper()
	ledger := filepath.Join(root, "ledger")
	for _, dir := range []string{"manifests", "packages", "references", "quirks", "proj/src"} {
		if err := os.MkdirAll(filepath.Join(ledger, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "version: 1\nschemes: []\nprojects:\n  alpha:\n    path: proj\n"
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < quirks; i++ {
		name := filepath.Join("quirks", fmt.Sprintf("trap-%d.md", i))
		body := "---\ntitle: \"Q\"\ntype: quirk\nstatus: active\nsources: [repo://alpha/src/x.go]\ncreated: 2026-12-04\nupdated: 2026-12-04\n---\n\n## Symptom\ns\n\n## Cause\nc\n\n## Resolution\nr\n"
		if err := os.WriteFile(filepath.Join(ledger, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	doc := "---\ntitle: Kept\ntype: package\nstatus: active\n---\n\n# Kept\n"
	if err := os.WriteFile(filepath.Join(ledger, "packages", "kept.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	// The quirk source names this file; a path target must exist to
	// carry project attribution.
	if err := os.WriteFile(filepath.Join(ledger, "proj", "src", "x.go"), []byte("package src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return ledger
}

func TestContextEmptyGuardrailsNamesQuirks(t *testing.T) {
	root := t.TempDir()
	ledger := quirkLineLedger(t, root, 2)
	code, stdout, stderr := runPylon(t, ledger, "context", "references/alpha.md")
	if code != 0 {
		t.Fatalf("context exit 0, got %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "2 active quirks; none matched these targets (no repo:// attribution?); see pylon search") {
		t.Fatalf("empty guardrails must name the active quirks, got:\n%s", stdout)
	}
	if strings.Contains(stdout, "Quirk guardrails") {
		t.Fatalf("no quirk matched, guardrails section must stay absent:\n%s", stdout)
	}
}

func TestContextMatchedQuirkSkipsLine(t *testing.T) {
	root := t.TempDir()
	ledger := quirkLineLedger(t, root, 2)
	code, stdout, stderr := runPylon(t, ledger, "context", filepath.Join(ledger, "proj", "src", "x.go"))
	if code != 0 {
		t.Fatalf("context exit 0, got %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "=== Quirk guardrails (2) ===") {
		t.Fatalf("attributed target must render guardrails, got:\n%s", stdout)
	}
	if strings.Contains(stdout, "none matched") {
		t.Fatalf("guardrails matched, empty-case line must stay absent:\n%s", stdout)
	}
}

func TestContextNoQuirksNoLine(t *testing.T) {
	root := t.TempDir()
	ledger := quirkLineLedger(t, root, 0)
	code, stdout, stderr := runPylon(t, ledger, "context", "references/alpha.md")
	if code != 0 {
		t.Fatalf("context exit 0, got %d: %s", code, stderr)
	}
	if strings.Contains(stdout, "active quirks") {
		t.Fatalf("zero quirks must print nothing, got:\n%s", stdout)
	}
}

func TestContextJSONOmitsQuirkLine(t *testing.T) {
	root := t.TempDir()
	ledger := quirkLineLedger(t, root, 2)
	code, stdout, stderr := runPylon(t, ledger, "context", "--format", "json", "references/alpha.md")
	if code != 0 {
		t.Fatalf("context exit 0, got %d: %s", code, stderr)
	}
	if strings.Contains(stdout, "active quirks") {
		t.Fatalf("quirk line is human-only, got:\n%s", stdout)
	}
}
