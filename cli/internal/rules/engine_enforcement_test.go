// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageDependenciesKnownAcrossZones(t *testing.T) {
	kb := t.TempDir()
	// A standalone-zone package map defines the foo package.
	mustWriteFile(t, filepath.Join(kb, "packages-standalone", "foo.md"), "---\ntitle: Foo\ntype: package\nstatus: active\npackage: foo\ncomponents: []\ndepends_on: []\ntags: [pkg]\n---\n\n# Foo\n")
	// A core package depending on it must not fire PYLON013.
	mustWriteFile(t, filepath.Join(kb, "packages", "bar.md"), "---\ntitle: Bar\ntype: package\nstatus: active\npackage: bar\ncomponents: []\ndepends_on: [foo]\ntags: [pkg]\n---\n\n# Bar\n")
	// A core package depending on a truly unknown package still fails.
	mustWriteFile(t, filepath.Join(kb, "packages", "baz.md"), "---\ntitle: Baz\ntype: package\nstatus: active\npackage: baz\ncomponents: []\ndepends_on: [nope]\ntags: [pkg]\n---\n\n# Baz\n")
	// Archived package maps define nothing.
	mustWriteFile(t, filepath.Join(kb, "packages", "archive", "ghost.md"), "---\ntitle: Ghost\ntype: package\nstatus: retired\npackage: ghost\ncomponents: []\ndepends_on: []\ntags: [pkg]\n---\n\n# Ghost\n")
	mustWriteFile(t, filepath.Join(kb, "packages", "zap.md"), "---\ntitle: Zap\ntype: package\nstatus: active\npackage: zap\ncomponents: []\ndepends_on: [ghost]\ntags: [pkg]\n---\n\n# Zap\n")

	findings := Lint(kb, LintOptions{})
	var got []string
	for _, f := range findings {
		if f.RuleID == "PYLON013" {
			got = append(got, f.File)
		}
	}
	if len(got) != 2 || !contains(got, "packages/baz.md") || !contains(got, "packages/zap.md") {
		t.Fatalf("expected PYLON013 only on baz and zap, got %v", got)
	}

	// note: on contract entries mirrors exposes: free text; contract
	// entries stay closed otherwise (PYLON001 parse error on unknown keys).
	mustWriteFile(t, filepath.Join(kb, "plans", "noted.md"), "---\ntitle: Noted\ntype: plan\nstatus: proposed\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.go::Run\n      note: \"entry descriptor\"\n      wrong_if: \"breaks\"\n---\n\n# Noted\n")
	for _, f := range Lint(kb, LintOptions{}) {
		if f.RuleID == "PYLON001" && strings.Contains(f.Message, "noted.md") {
			t.Fatalf("note: on a contract entry must parse, got %+v", f)
		}
	}
}

func TestEnforcedByArtifactRuleID(t *testing.T) {
	kb := t.TempDir()
	// artifact naming a real catalog rule enforces the convention.
	mustWriteFile(t, filepath.Join(kb, "conventions", "engine-rule.md"), "---\ntitle: Engine Rule\ntype: convention\nslug: conv.a.engine\nlevel: MUST\nstatus: enforced\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nsupersedes: []\nartifact: PYLON014\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")
	// artifact naming an unknown rule does not.
	mustWriteFile(t, filepath.Join(kb, "conventions", "fake-rule.md"), "---\ntitle: Fake Rule\ntype: convention\nslug: conv.a.fake\nlevel: MUST\nstatus: enforced\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nsupersedes: []\nartifact: PYLON999\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")

	findings := Lint(kb, LintOptions{})
	got := map[string]int{}
	for _, f := range findings {
		if f.RuleID == "PYLON077" {
			got[f.File]++
		}
	}
	if got["conventions/engine-rule.md"] != 0 {
		t.Fatalf("artifact naming a catalog rule must satisfy enforced, got %+v", got)
	}
	if got["conventions/fake-rule.md"] != 1 {
		t.Fatalf("artifact naming an unknown rule must still fire PYLON077, got %v", got)
	}
}
