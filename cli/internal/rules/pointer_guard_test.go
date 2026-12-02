// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnforcedByAndQuirkGuardPointer(t *testing.T) {
	t.Run("enforced_by_missing_and_dead_fail_FORCED_and_valid_passes", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "app")
		kb := filepath.Join(root, "kb")
		mustWriteFile(t, filepath.Join(repo, "rule.go"), "package app\nfunc Check() {}\n")
		mustWriteFile(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\nprojects:\n  app:\n    path: ../app\n")
		mustWriteFile(t, filepath.Join(kb, "conventions", "AGENTS.md"), "# Conventions\n")
		mustWriteFile(t, filepath.Join(kb, "conventions", "missing-pointer.md"), "---\ntitle: Missing\ntype: convention\nslug: conv.a.missing\nlevel: MUST\nstatus: enforced\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nsupersedes: []\nartifact: \"\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")
		mustWriteFile(t, filepath.Join(kb, "conventions", "dead-pointer.md"), "---\ntitle: Dead\ntype: convention\nslug: conv.a.dead\nlevel: MUST\nstatus: enforced\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nenforced_by: [repo://app/missing.go]\nsupersedes: []\nartifact: \"\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")
		mustWriteFile(t, filepath.Join(kb, "conventions", "bad-scheme.md"), "---\ntitle: BadScheme\ntype: convention\nslug: conv.a.scheme\nlevel: MUST\nstatus: enforced\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nenforced_by: [app/rule.go]\nsupersedes: []\nartifact: \"\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")
		mustWriteFile(t, filepath.Join(kb, "conventions", "valid.md"), "---\ntitle: Valid\ntype: convention\nslug: conv.a.valid\nlevel: MUST\nstatus: enforced\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nenforced_by: [repo://app/rule.go]\nsupersedes: []\nartifact: \"\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")
		mustWriteFile(t, filepath.Join(kb, "conventions", "accepted.md"), "---\ntitle: Accepted\ntype: convention\nslug: conv.a.accepted\nlevel: SHOULD\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nsupersedes: []\nartifact: \"\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")

		findings := Lint(kb, LintOptions{HasCode: true, HeadTS: 1767225600 + 40*86400})
		got := map[string]int{}
		for _, f := range findings {
			if f.RuleID == "PYLON031" {
				t.Fatalf("unexpected unknown-key finding: %+v", f)
			}
			if f.RuleID == "PYLON077" {
				got[f.File]++
			}
		}
		if got["conventions/missing-pointer.md"] != 1 || got["conventions/dead-pointer.md"] != 1 || got["conventions/bad-scheme.md"] != 1 {
			t.Fatalf("expected PYLON077 on missing, dead, and bad-scheme conventions, got %v (all: %+v)", got, findings)
		}
		if got["conventions/valid.md"] != 0 || got["conventions/accepted.md"] != 0 {
			t.Fatalf("unexpected PYLON077 on valid/accepted conventions, got %v", got)
		}
	})

	t.Run("quirk_guard_pointer_enforces_test_lint_rule_and_convention_after_30_days", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "app")
		kb := filepath.Join(root, "kb")
		mustWriteFile(t, filepath.Join(repo, "rule_test.go"), "package app\nfunc TestRule() {}\n")
		mustWriteFile(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\nprojects:\n  app:\n    path: ../app\n")
		mustWriteFile(t, filepath.Join(kb, "conventions", "AGENTS.md"), "# Conventions\n")
		mustWriteFile(t, filepath.Join(kb, "conventions", "rule.md"), "---\ntitle: Rule\ntype: convention\nslug: conv.a.rule\nlevel: SHOULD\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nsupersedes: []\nartifact: \"\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")
		mustWriteFile(t, filepath.Join(kb, "quirks", "AGENTS.md"), "# Quirks\n")

		quirkBody := "\n\n## Symptom\n\ns\n\n## Cause\n\nc\n\n## Resolution\n\nr\n"
		mustWriteFile(t, filepath.Join(kb, "quirks", "empty-test.md"), "---\ntitle: Q1\ntype: quirk\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\npackage: \"\"\ndescription: d\nsources: []\ncontracts: []\nguard: test\nguardrail: \"\"\ntags: []\n---"+quirkBody)
		mustWriteFile(t, filepath.Join(kb, "quirks", "dead-test.md"), "---\ntitle: Q2\ntype: quirk\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\npackage: \"\"\ndescription: d\nsources: []\ncontracts: []\nguard: test\nguardrail: repo://app/missing_test.go\ntags: []\n---"+quirkBody)
		mustWriteFile(t, filepath.Join(kb, "quirks", "dead-lint.md"), "---\ntitle: Q3\ntype: quirk\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\npackage: \"\"\ndescription: d\nsources: []\ncontracts: []\nguard: lint-rule\nverified_by: repo://app/rule_test.go::MissingRule\ntags: []\n---"+quirkBody)
		mustWriteFile(t, filepath.Join(kb, "quirks", "missing-conv.md"), "---\ntitle: Q4\ntype: quirk\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\npackage: \"\"\ndescription: d\nsources: []\ncontracts: []\nguard: convention\nguardrail: \"\"\ntags: []\n---"+quirkBody)
		mustWriteFile(t, filepath.Join(kb, "quirks", "dead-conv.md"), "---\ntitle: Q5\ntype: quirk\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\npackage: \"\"\ndescription: d\nsources: []\ncontracts: []\nguard: convention\nlinks: [pylon://conventions/missing.md]\ntags: []\n---"+quirkBody)
		mustWriteFile(t, filepath.Join(kb, "quirks", "valid-test.md"), "---\ntitle: Q6\ntype: quirk\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\npackage: \"\"\ndescription: d\nsources: []\ncontracts: []\nguard: test\nverified_by: repo://app/rule_test.go::TestRule\ntags: []\n---"+quirkBody)
		mustWriteFile(t, filepath.Join(kb, "quirks", "valid-conv.md"), "---\ntitle: Q7\ntype: quirk\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\npackage: \"\"\ndescription: d\nsources: []\ncontracts: []\nguard: convention\nlinks: [pylon://conventions/rule.md]\ntags: []\n---"+quirkBody)
		mustWriteFile(t, filepath.Join(kb, "quirks", "accepted-risk.md"), "---\ntitle: Q8\ntype: quirk\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\npackage: \"\"\ndescription: d\nsources: []\ncontracts: []\nguard: accepted-risk\nguardrail: \"\"\ntags: []\n---"+quirkBody)

		findings := Lint(kb, LintOptions{HasCode: true, HeadTS: 1767225600 + 40*86400})
		got := map[string]int{}
		for _, f := range findings {
			if f.RuleID == "PYLON031" {
				t.Fatalf("unexpected unknown-key finding: %+v", f)
			}
			if f.RuleID == "PYLON078" {
				got[f.File]++
			}
		}
		for _, bad := range []string{"quirks/empty-test.md", "quirks/dead-test.md", "quirks/dead-lint.md", "quirks/missing-conv.md", "quirks/dead-conv.md"} {
			if got[bad] != 1 {
				t.Fatalf("expected 1 PYLON078 on %s, got %d (all: %v)", bad, got[bad], got)
			}
		}
		for _, okFile := range []string{"quirks/valid-test.md", "quirks/valid-conv.md", "quirks/accepted-risk.md"} {
			if got[okFile] != 0 {
				t.Fatalf("unexpected PYLON078 on %s: %d", okFile, got[okFile])
			}
		}
	})
}

func mustWriteFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEnforcedByCheckerFlagArtifact(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "app")
	kb := filepath.Join(root, "kb")
	mustWriteFile(t, filepath.Join(repo, "rule.go"), "package app\nfunc Check() {}\n")
	mustWriteFile(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\nprojects:\n  app:\n    path: ../app\n")
	mustWriteFile(t, filepath.Join(kb, "conventions", "AGENTS.md"), "# Conventions\n")
	mustWriteFile(t, filepath.Join(kb, "conventions", "flag-artifact.md"), "---\ntitle: FlagArtifact\ntype: convention\nslug: conv.a.flag\nlevel: MUST\nstatus: enforced\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nsupersedes: []\nartifact: \"Carried by the pylon check --stop-block flag; shape enforced by docs from day one.\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")
	mustWriteFile(t, filepath.Join(kb, "conventions", "rule-artifact.md"), "---\ntitle: RuleArtifact\ntype: convention\nslug: conv.a.ruleart\nlevel: MUST\nstatus: enforced\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nsupersedes: []\nartifact: \"PYLON021\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")
	mustWriteFile(t, filepath.Join(kb, "conventions", "no-evidence.md"), "---\ntitle: NoEvidence\ntype: convention\nslug: conv.a.noev\nlevel: MUST\nstatus: enforced\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nsupersedes: []\nartifact: \"Enforced by review only.\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n")

	findings := Lint(kb, LintOptions{HasCode: true})
	got := map[string]int{}
	for _, f := range findings {
		if f.RuleID == "PYLON077" {
			got[f.File]++
		}
	}
	if got["conventions/flag-artifact.md"] != 0 {
		t.Fatalf("expected checker-flag artifact to satisfy PYLON077, got %v (all: %+v)", got, findings)
	}
	if got["conventions/rule-artifact.md"] != 0 {
		t.Fatalf("expected catalog-rule artifact to satisfy PYLON077, got %v", got)
	}
	if got["conventions/no-evidence.md"] != 1 {
		t.Fatalf("expected PYLON077 on artifact without rule id or checker flag, got %v", got)
	}
}

func TestCheckerFlagsMatchCLIDispatch(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "cmd", "pylon", "main.go"))
	if err != nil {
		t.Fatalf("read cmd dispatch: %v", err)
	}
	for _, f := range checkerFlags {
		if !strings.Contains(string(src), f) {
			t.Fatalf("checkerFlags entry %s no longer exists in cmd/pylon dispatch; update the closed set", f)
		}
	}
}

func TestNamesCheckerFlagTokenMatching(t *testing.T) {
	cases := []struct {
		artifact string
		want     bool
	}{
		{"Carried by the pylon check --stop-block flag", true},
		{"--stop-block", true},
		{"  --stop-block  ", true},
		{"--stop-block flag", false},
		{"Enforced by review only", false},
		{"we considered --stop-block but chose review", false},
		{"the --stop-blocker flag", false},
	}
	for _, c := range cases {
		if got := namesCheckerFlag(c.artifact); got != c.want {
			t.Errorf("namesCheckerFlag(%q) = %v, want %v", c.artifact, got, c.want)
		}
	}
}
