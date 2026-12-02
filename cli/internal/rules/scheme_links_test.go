// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/report"
)

// Declared schemes are recognized: well-formed links pass, malformed
// ones fire PYLON012. Undeclared schemes stay outside the engine.
func TestDeclaredSchemeLinks(t *testing.T) {
	doc := func(body string) []report.Finding {
		t.Helper()
		return checkMarkdownLinks([]string{"legacy"}, t.TempDir(), "plans/x.md", body)
	}
	if fs := doc("[pkg](legacy://pkg/file.md)"); len(fs) != 0 {
		t.Fatalf("well-formed declared-scheme link must pass, got %v", fs)
	}
	if fs := doc("[pkg](legacy://)"); len(fs) != 1 || fs[0].RuleID != "PYLON012" {
		t.Fatalf("empty declared-scheme path must fire PYLON012, got %v", fs)
	}
	if fs := doc("[pkg](legacy://../escape.md)"); len(fs) != 1 {
		t.Fatalf("traversal in a declared scheme must fire PYLON012, got %v", fs)
	}
	if fs := doc("[pkg](unknown://whatever)"); len(fs) != 0 {
		t.Fatalf("undeclared schemes stay silent, got %v", fs)
	}
}

// The ledger's own scheme resolves against the ledger root whether or
// not the ledger declares extra schemes: a pylon:// link to a missing
// document is exactly the rot PYLON012 exists to catch.
func TestPylonSchemeLinksResolve(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "domain", "entities"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "domain", "entities", "membership.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := func(body string) []report.Finding {
		t.Helper()
		return checkMarkdownLinks(nil, root, "quirks/q.md", body)
	}
	if fs := doc("[Membership](pylon://domain/entities/membership.md)"); len(fs) != 0 {
		t.Fatalf("pylon:// link to an existing ledger document must pass, got %v", fs)
	}
	if fs := doc("[Membership](pylon://domain/entities/membership.md#renewal)"); len(fs) != 0 {
		t.Fatalf("a #fragment must not break the file lookup, got %v", fs)
	}
	if fs := doc("[Membership](pylon://domain/entities/gone.md)"); len(fs) != 1 || fs[0].RuleID != "PYLON012" {
		t.Fatalf("pylon:// link to a missing document must fire PYLON012, got %v", fs)
	}
	if fs := doc("[x](pylon:///abs.md)"); len(fs) != 1 || fs[0].RuleID != "PYLON012" {
		t.Fatalf("leading slash must stay malformed, got %v", fs)
	}
	if fs := doc("[x](pylon://../escape.md)"); len(fs) != 1 || fs[0].RuleID != "PYLON012" {
		t.Fatalf("traversal must stay malformed, got %v", fs)
	}
}
