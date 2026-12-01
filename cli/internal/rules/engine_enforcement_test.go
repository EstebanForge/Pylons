// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"path/filepath"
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
