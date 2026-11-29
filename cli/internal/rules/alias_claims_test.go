// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Alias claims: one entity surface form (canonical name or alias) must
// have exactly one live owner. A second claimant, or an alias equal to
// another entity's name, makes search by that name ambiguous about who
// answers, the same defect class as a duplicated contract id.
func TestLintFlagsAliasClaimCollisions(t *testing.T) {
	kb := t.TempDir()
	write := func(rel, title string, aliases []string) {
		t.Helper()
		path := filepath.Join(kb, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		fm := "---\ntitle: " + title + "\ntype: domain-entity\nstatus: active\ncreated: 2026-11-28\nupdated: 2026-11-28\nowners: [Pylons]\ncomponents: []\n"
		if len(aliases) > 0 {
			fm += "aliases: [" + strings.Join(aliases, ", ") + "]\n"
		}
		body := fm + "tags: []\n---\n\nEntity body.\n"
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join("manifests", "pylons.yaml"), "", nil)
	// Replace the config doc with a real one; the helper writes entity docs.
	if err := os.WriteFile(filepath.Join(kb, "manifests", "pylons.yaml"), []byte("version: 1\nschemes: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Two entities sharing one alias: the second claimant flags.
	write(filepath.Join("domain", "entities", "membership.md"), "Membership", []string{"Member"})
	write(filepath.Join("domain", "entities", "person.md"), "Person", []string{"Member"})
	// An alias equal to another live entity's canonical name flags.
	write(filepath.Join("domain", "entities", "roster.md"), "Roster", []string{"Organization"})
	write(filepath.Join("domain", "entities", "organization.md"), "Organization", nil)
	// Case spelling is the same claim.
	write(filepath.Join("domain", "entities", "touchpoint.md"), "Touchpoint", []string{"MEMBERSHIP-LINK"})
	write(filepath.Join("domain", "entities", "outreach.md"), "Outreach", []string{"membership-link"})
	// Same canonical title twice with no aliases flags on the second.
	write(filepath.Join("domain", "entities", "seat.md"), "Seat", nil)
	write(filepath.Join("domain", "entities", "seat-two.md"), "Seat", nil)
	// Quiet cases: own canonical name as alias, distinct aliases,
	// an entity with no alias list beside distinct names.
	write(filepath.Join("domain", "entities", "product.md"), "Product", []string{"Product"})
	write(filepath.Join("domain", "entities", "order.md"), "Order", []string{"Purchase"})
	write(filepath.Join("domain", "entities", "plain.md"), "Plain", nil)

	byFile := map[string][]string{}
	for _, f := range Lint(kb, LintOptions{HasCode: false}) {
		if f.RuleID != "PYLON068" {
			continue
		}
		byFile[f.File] = append(byFile[f.File], f.Message)
	}
	want := map[string]int{
		filepath.Join("domain", "entities", "person.md"):       1,
		filepath.Join("domain", "entities", "roster.md"):       1,
		filepath.Join("domain", "entities", "touchpoint.md"):   1,
		filepath.Join("domain", "entities", "seat.md"):         1,
		filepath.Join("domain", "entities", "membership.md"):   0,
		filepath.Join("domain", "entities", "organization.md"): 0,
		filepath.Join("domain", "entities", "outreach.md"):     0,
		filepath.Join("domain", "entities", "seat-two.md"):     0,
		filepath.Join("domain", "entities", "product.md"):      0,
		filepath.Join("domain", "entities", "order.md"):        0,
		filepath.Join("domain", "entities", "plain.md"):        0,
	}
	for file, n := range want {
		if got := len(byFile[file]); got != n {
			t.Fatalf("%s PYLON068 findings = %d (%v), want %d", file, got, byFile[file], n)
		}
	}
	for _, msg := range byFile[filepath.Join("domain", "entities", "person.md")] {
		if !strings.Contains(msg, "membership.md") {
			t.Fatalf("person finding does not name the first claim: %q", msg)
		}
	}
}

// Archived entity docs are history: a live entity re-using a surface
// form an archived doc once claimed is the normal end of a rename, not
// a collision. And a non-entity doc carrying a matching title never
// claims the entity name space.
func TestLintAliasClaimsSkipArchiveAndNonEntities(t *testing.T) {
	kb := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(kb, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	entity := func(title string, aliases []string) string {
		fm := "---\ntitle: " + title + "\ntype: domain-entity\nstatus: active\ncreated: 2026-11-28\nupdated: 2026-11-28\nowners: [Pylons]\ncomponents: []\n"
		if len(aliases) > 0 {
			fm += "aliases: [" + strings.Join(aliases, ", ") + "]\n"
		}
		return fm + "tags: []\n---\n\nEntity body.\n"
	}
	write(filepath.Join("manifests", "pylons.yaml"), "version: 1\nschemes: []\n")
	write(filepath.Join("domain", "entities", "membership.md"), entity("Membership", nil))
	write(filepath.Join("domain", "entities", "archive", "old-membership.md"), entity("Membership", nil))
	// A package doc titled Membership is not an entity claim.
	write(filepath.Join("packages", "membership.md"), "---\ntitle: Membership\ntype: package\nstatus: active\ncreated: 2026-11-28\nupdated: 2026-11-28\nowners: [Pylons]\npackage: membership\ntags: []\n---\n\nPackage body.\n")

	for _, f := range Lint(kb, LintOptions{HasCode: false}) {
		if f.RuleID == "PYLON068" {
			t.Fatalf("PYLON068 fired on %s, want silent", f.File)
		}
	}
}

// A superseded_by-carrying entity is history even before the archive
// move: it stops owning its name, so the successor claims the form
// without a FORCED collision.
func TestLintAliasClaimsSkipSupersededPredecessor(t *testing.T) {
	kb := t.TempDir()
	write := func(rel, title, supersededBy string) {
		t.Helper()
		path := filepath.Join(kb, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		fm := "---\ntitle: " + title + "\ntype: domain-entity\nstatus: accepted\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\ncomponents: []\n"
		if supersededBy != "" {
			fm += "superseded_by: [" + supersededBy + "]\n"
		}
		body := fm + "tags: []\n---\n\nEntity body.\n"
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join("manifests", "pylons.yaml"), "", "")
	if err := os.WriteFile(filepath.Join(kb, "manifests", "pylons.yaml"), []byte("version: 1\nschemes: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join("domain", "entities", "old-widget.md"), "Widget", "domain/entities/new-widget.md")
	write(filepath.Join("domain", "entities", "new-widget.md"), "Widget", "")

	for _, f := range Lint(kb, LintOptions{HasCode: false}) {
		if f.RuleID == "PYLON068" {
			t.Fatalf("PYLON068 fired on %s, want silent: %q", f.File, f.Message)
		}
	}
}
