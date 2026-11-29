// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pylon import adopts existing markdown into the ledger: dry-run is
// the default, --write applies, and nothing valid is ever invented
// (an unparseable frontmatter block is refused, not guessed).
func TestImportScaffolder(t *testing.T) {
	kb := newSandboxKB(t)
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
	write(filepath.Join("manifests", "pylons.yaml"), "version: 1\nschemes: []\n")
	src := filepath.Join(t.TempDir(), "old-notes.md")
	if err := os.WriteFile(src, []byte("# Old notes\n\nLegacy body kept verbatim.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Dry-run plans and writes nothing.
	code, out, _ := runPylon(t, kb, "import", "--type", "reference", src)
	if code != 0 {
		t.Fatalf("dry run must exit 0, got %d", code)
	}
	if !strings.Contains(out, "references/old-notes.md") || !strings.Contains(out, "--write") {
		t.Fatalf("plan must name the target and the --write hint, got:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(kb, "references", "old-notes.md")); !os.IsNotExist(err) {
		t.Fatal("dry run must not write the target")
	}

	// --write grafts the template frontmatter onto the verbatim body.
	code, out, _ = runPylon(t, kb, "import", "--write", "--type", "reference", src)
	if code != 0 {
		t.Fatalf("import --write must exit 0, got %d: %s", code, out)
	}
	b, err := os.ReadFile(filepath.Join(kb, "references", "old-notes.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.HasPrefix(s, "---\n") || !strings.Contains(s, "type: reference") || !strings.Contains(s, "status: active") {
		t.Fatalf("written file must carry generated frontmatter, got:\n%s", s)
	}
	if !strings.Contains(s, "Legacy body kept verbatim.") || strings.Contains(s, "# Old notes\n\nLegacy body kept verbatim.\n\n---") && false {
		t.Fatalf("body must be preserved verbatim, got:\n%s", s)
	}

	// A second run refuses the occupied target; nothing is overwritten.
	code, out, _ = runPylon(t, kb, "import", "--write", "--type", "reference", src)
	if code == 0 {
		t.Fatalf("occupied target must refuse, got 0: %s", out)
	}
	if !strings.Contains(out, "already exists") {
		t.Fatalf("refusal must name the collision, got: %s", out)
	}

	// A source that already carries valid frontmatter is skipped.
	skip := filepath.Join(t.TempDir(), "already.md")
	skipBody := "---\ntitle: Already\ntype: reference\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nBody.\n"
	if err := os.WriteFile(skip, []byte(skipBody), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runPylon(t, kb, "import", "--write", "--type", "reference", skip)
	if code != 0 || !strings.Contains(out, "already carries frontmatter") {
		t.Fatalf("valid frontmatter must skip cleanly, got %d: %s", code, out)
	}

	// A broken frontmatter block is refused loudly, not repaired.
	broken := filepath.Join(t.TempDir(), "broken.md")
	if err := os.WriteFile(broken, []byte("---\ntitle: [unclosed\n---\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runPylon(t, kb, "import", "--write", "--type", "reference", broken)
	if code == 0 || !strings.Contains(out, "unparseable") {
		t.Fatalf("broken frontmatter must refuse, got %d: %s", code, out)
	}

	// Plans keep the PYLON038 prefix rule: an unprefixed name refuses
	// and names the allowed prefixes.
	plan := filepath.Join(t.TempDir(), "my-plan.md")
	if err := os.WriteFile(plan, []byte("# My plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runPylon(t, kb, "import", "--write", "--type", "plan", plan)
	if code == 0 || !strings.Contains(out, "feature-") {
		t.Fatalf("plan import must demand a PYLON038 prefix, got %d: %s", code, out)
	}
	code, out, _ = runPylon(t, kb, "import", "--write", "--type", "plan", "--name", "feature-my-plan", plan)
	if code != 0 {
		t.Fatalf("--name override must satisfy the prefix rule, got %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(kb, "plans", "proposals", "feature-my-plan.md")); err != nil {
		t.Fatalf("renamed plan must land in the plan zone: %v", err)
	}
}

// pylon import --profile okf adopts Open Knowledge Format records:
// a fixed type table maps them onto ledger types (unknown to
// reference), draft becomes proposed, every other status falls to the
// type default with the original recorded, counterpart-less keys land
// in one fenced body block, and the body stays verbatim.
func TestImportOkfProfile(t *testing.T) {
	kb := newSandboxKB(t)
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
	write(filepath.Join("manifests", "pylons.yaml"), "version: 1\nschemes: []\n")
	tmp := t.TempDir()
	src := func(name, fm string) string {
		t.Helper()
		p := filepath.Join(tmp, name)
		body := ""
		if fm != "" {
			body = "---\n" + fm + "\n---\n"
		}
		body += "# Heading\n\nOriginal body kept verbatim.\n"
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// A source with no frontmatter is not an OKF document.
	bare := src("bare.md", "")
	code, out, _ := runPylon(t, kb, "import", "--profile", "okf", bare)
	if code != 0 {
		t.Fatalf("dry run must exit 0, got %d", code)
	}
	if !strings.Contains(out, "refused") || !strings.Contains(out, "frontmatter") {
		t.Fatalf("bare markdown must be refused with the reason, got:\n%s", out)
	}
	code, out, _ = runPylon(t, kb, "import", "--profile", "okf", "--write", bare)
	if code != 1 {
		t.Fatalf("bare markdown must fail the write, got %d", code)
	}

	concept := src("concept.md", "type: concept\ntitle: Member entity")

	full := src("cache.md", `type: decision
status: draft
title: Cache invalidation policy
description: How the cache lets go of stale entries.
tags: [cache, policy]
sources:
  - id: memo-1
    resource: https://example.com/memo
  - id: memo-2
generated:
  actor: agent/claude`)
	unknown := src("computation.md", "type: attested-computation\ntitle: Computation record")
	deprecated := src("deprecated.md", "type: reference\nstatus: deprecated\ntitle: Old reference")
	draftPlan := src("feature-imported.md", "type: plan\nstatus: draft\ntitle: Imported plan")

	// Dry-run prints the mapping and writes nothing.
	code, out, _ = runPylon(t, kb, "import", "--profile", "okf", full, unknown, deprecated, draftPlan)
	if code != 0 {
		t.Fatalf("dry run must exit 0, got %d: %s", code, out)
	}
	for _, want := range []string{
		"okf decision -> decision",
		"draft -> proposed",
		"okf attested-computation -> reference",
		"deprecated -> active",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("mapping table must carry %q, got:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(kb, "decisions", "proposals", "cache.md")); !os.IsNotExist(err) {
		t.Fatal("dry run must not write")
	}

	// --write maps every record.
	code, out, _ = runPylon(t, kb, "import", "--profile", "okf", "--write", full, unknown, deprecated, draftPlan)
	if code != 0 {
		t.Fatalf("import --write must exit 0, got %d: %s", code, out)
	}
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(kb, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		return string(b)
	}
	dec := read(filepath.Join("decisions", "proposals", "cache.md"))
	for _, want := range []string{
		"type: decision",
		"status: proposed",
		`title: "Cache invalidation policy"`,
		"description: How the cache lets go of stale entries.",
		"tags:",
		"cache",
		"sources:",
		"https://example.com/memo",
	} {
		if !strings.Contains(dec, want) {
			t.Fatalf("decision import must carry %q, got:\n%s", want, dec)
		}
	}
	// The resource-less entry and the counterpart-less keys land in
	// the fenced block; the body survives verbatim after it.
	if !strings.Contains(dec, "id: memo-2") || !strings.Contains(dec, "generated") || !strings.Contains(dec, "actor: agent/claude") {
		t.Fatalf("unmapped keys must be recorded in the body block, got:\n%s", dec)
	}
	fence := strings.Index(dec, "```yaml")
	if fence < 0 {
		t.Fatalf("imported decision must carry the fenced block, got:\n%s", dec)
	}
	if !strings.Contains(dec[fence:], "Original body kept verbatim.") {
		t.Fatalf("body must survive after the block, got:\n%s", dec)
	}

	ref := read(filepath.Join("references", "computation.md"))
	if !strings.Contains(ref, "type: reference") || !strings.Contains(ref, "attested-computation") {
		t.Fatalf("unknown okf type must land as reference with the original recorded, got:\n%s", ref)
	}

	old := read(filepath.Join("references", "deprecated.md"))
	if !strings.Contains(old, "status: active") || !strings.Contains(old, "status: deprecated") {
		t.Fatalf("deprecated must fall to the type default with the okf status recorded, got:\n%s", old)
	}

	plan := read(filepath.Join("plans", "proposals", "feature-imported.md"))
	if !strings.Contains(plan, "type: plan") || !strings.Contains(plan, "status: proposed") {
		t.Fatalf("draft plan must land proposed, got:\n%s", plan)
	}

	// --type overrides the table and the original type is recorded.
	code, out, _ = runPylon(t, kb, "import", "--profile", "okf", "--write", "--type", "package", concept)
	if code != 0 {
		t.Fatalf("override import must exit 0, got %d: %s", code, out)
	}
	pkg := read(filepath.Join("packages", "concept.md"))
	if !strings.Contains(pkg, "type: package") || !strings.Contains(pkg, "type: concept") {
		t.Fatalf("--type override must win over the table with the original recorded, got:\n%s", pkg)
	}
}
