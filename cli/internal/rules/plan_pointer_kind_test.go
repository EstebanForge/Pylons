// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"path/filepath"
	"testing"
)

func TestPlanVerifiedByFilePointer(t *testing.T) {
	root := t.TempDir()
	kb := filepath.Join(root, "kb")
	repo := filepath.Join(root, "app")
	qa := filepath.Join(root, "qa")
	mustWriteFile(t, filepath.Join(repo, "svc.php"), "<?php class Svc {}\n")
	mustWriteFile(t, filepath.Join(qa, "tests", "routes.pest.php"), "<?php test('routes', function () {});\n")
	mustWriteFile(t, filepath.Join(qa, "tests", "SvcTest.php"), "<?php class SvcTest {}\n")
	mustWriteFile(t, filepath.Join(kb, "manifests", "pylons.yaml"),
		"version: 1\nprojects:\n  app:\n    path: ../app\n  warden:\n    path: ../qa\n")
	mustWriteFile(t, filepath.Join(kb, "plans", "AGENTS.md"), "# Plans\n")

	mustWriteFile(t, filepath.Join(kb, "plans", "feature-file-pointer.md"), "---\ntitle: File\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.php::Svc\n      wrong_if: \"breaks\"\n      verified_by: repo://warden/tests/routes.pest.php\n---\n\n# File\n")
	mustWriteFile(t, filepath.Join(kb, "plans", "feature-symbol-pointer.md"), "---\ntitle: Sym\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.php::Svc\n      wrong_if: \"breaks\"\n      verified_by: repo://warden/tests/SvcTest.php::SvcTest\n---\n\n# Sym\n")
	mustWriteFile(t, filepath.Join(kb, "plans", "feature-dead-pointer.md"), "---\ntitle: Dead\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.php::Svc\n      wrong_if: \"breaks\"\n      verified_by: repo://warden/tests/missing.pest.php\n---\n\n# Dead\n")

	got := map[string]int{}
	for _, f := range Lint(kb, LintOptions{HasCode: true}) {
		if f.RuleID == "PYLON035" {
			got[f.File]++
		}
	}
	if got["plans/feature-file-pointer.md"] != 0 {
		t.Fatalf("fragment-less verified_by must resolve as a file, got %+v", got)
	}
	if got["plans/feature-symbol-pointer.md"] != 0 {
		t.Fatalf("::symbol verified_by must resolve as a symbol, got %+v", got)
	}
	if got["plans/feature-dead-pointer.md"] != 1 {
		t.Fatalf("missing verified_by target must still fire PYLON035, got %+v", got)
	}
}
