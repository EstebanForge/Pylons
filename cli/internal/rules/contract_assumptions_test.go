// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/report"
)

func TestContractAssumptionsGrammarAndProvenance(t *testing.T) {
	kb := t.TempDir()
	repo := t.TempDir()
	mustWriteFile(t, filepath.Join(kb, "manifests/pylons.yaml"), "version: 1\nprojects:\n  app:\n    path: "+repo+"\n    ref: main\n")
	mustWriteFile(t, filepath.Join(repo, "svc.go"), "package app\nfunc Run() {}\n")
	mustWriteFile(t, filepath.Join(repo, "svc_test.go"), "package app\nfunc TestRun() {}\n")

	// Empty string in assumptions: must fail FORCED with PYLON080.
	mustWriteFile(t, filepath.Join(kb, "plans/bad-empty.md"), "---\ntitle: Bad Empty\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.go::Run\n      wrong_if: \"breaks\"\n      verified_by: svc_test.go::TestRun\n      assumptions:\n        - \"\"\n---\n\n# Bad\n")
	// Non-string/non-list in assumptions: must fail FORCED with PYLON080.
	mustWriteFile(t, filepath.Join(kb, "plans/bad-type.md"), "---\ntitle: Bad Type\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.go::Run\n      wrong_if: \"breaks\"\n      verified_by: svc_test.go::TestRun\n      assumptions: 123\n---\n\n# Bad Type\n")
	// Malformed repo:// ref in assumptions: must fail FORCED with PYLON080.
	mustWriteFile(t, filepath.Join(kb, "plans/bad-uri.md"), "---\ntitle: Bad URI\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.go::Run\n      wrong_if: \"breaks\"\n      verified_by: svc_test.go::TestRun\n      assumptions:\n        - \"repo://\"\n---\n\n# Bad URI\n")
	// assumptions: without verified_by or falsified_by must emit ADVISORY PYLON081.
	mustWriteFile(t, filepath.Join(kb, "plans/no-proof.md"), "---\ntitle: No Proof\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.go::Run\n      wrong_if: \"breaks\"\n      assumptions:\n        - \"Go 1.27\"\n---\n\n# No Proof\n")
	// Valid prose + ref with proof pointer (including prose containing "::"): no PYLON080 or PYLON081.
	mustWriteFile(t, filepath.Join(kb, "plans/ok.md"), "---\ntitle: OK\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.go::Run\n      wrong_if: \"breaks\"\n      verified_by: svc_test.go::TestRun\n      assumptions:\n        - \"Go 1.27\"\n        - \"std::sync\"\n        - \"Use std::sync in Rust\"\n        - repo://app/svc.go\n---\n\n# OK\n")

	findings := Lint(kb, LintOptions{HasCode: true})
	byFile := map[string][]report.Finding{}
	for _, f := range findings {
		byFile[f.File] = append(byFile[f.File], f)
	}
	for _, f := range []string{"plans/bad-empty.md", "plans/bad-type.md", "plans/bad-uri.md"} {
		if !hasFindingRuleGrade(byFile[f], "PYLON080", report.GradeForced) {
			t.Fatalf("%s: expected FORCED PYLON080, got %+v", f, byFile[f])
		}
	}
	if !hasFindingRuleGrade(byFile["plans/no-proof.md"], "PYLON081", report.GradeAdvisory) {
		t.Fatalf("plans/no-proof.md: expected ADVISORY PYLON081, got %+v", byFile["plans/no-proof.md"])
	}
	for _, f := range byFile["plans/ok.md"] {
		if f.RuleID == "PYLON080" || f.RuleID == "PYLON081" {
			t.Fatalf("plans/ok.md: unexpected assumption finding %+v", f)
		}
	}
}

func TestContractAssumptionsStalenessAndStrictProofs(t *testing.T) {
	kb := t.TempDir()
	repo := t.TempDir()
	mustWriteFile(t, filepath.Join(repo, "svc.go"), "package app\nfunc Run() {}\n")
	mustWriteFile(t, filepath.Join(repo, "svc_test.go"), "package app\nfunc TestRun() {}\n")
	mustWriteFile(t, filepath.Join(repo, "flags.yaml"), "feature: true\n")
	shell("git", "-C", repo, "init", "-q")
	shell("git", "-C", repo, "add", ".")
	shell("git", "-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init")
	// Move/remove flags.yaml so git history proves it existed and is now dead.
	shell("git", "-C", repo, "rm", "-q", "flags.yaml")
	shell("git", "-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "remove flags")

	mustWriteFile(t, filepath.Join(kb, "manifests/pylons.yaml"), "version: 1\nprojects:\n  app:\n    path: "+repo+"\n    ref: HEAD\n")
	mustWriteFile(t, filepath.Join(kb, "plans/stale-assumption.md"), "---\ntitle: Stale Assumption\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.go::Run\n      wrong_if: \"breaks\"\n      verified_by: svc_test.go::TestRun\n      assumptions:\n        - repo://app/flags.yaml\n        - \"prose assumption never graded\"\n---\n\n# Stale\n")
	mustWriteFile(t, filepath.Join(kb, "plans/live-assumption.md"), "---\ntitle: Live Assumption\ntype: plan\nstatus: accepted\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/svc.go::Run\n      wrong_if: \"breaks\"\n      verified_by: svc_test.go::TestRun\n      assumptions:\n        - repo://app/svc.go\n        - \"prose assumption\"\n---\n\n# Live\n")

	// review staleness --all emits ADVISORY PYLON082 on dead assumption, silent on live/prose.
	fs := ReviewReferenceStaleness(kb, true)
	var staleFindings []report.Finding
	for _, f := range fs {
		if f.RuleID == "PYLON082" {
			staleFindings = append(staleFindings, f)
		}
	}
	if len(staleFindings) != 1 || staleFindings[0].File != "plans/stale-assumption.md" || staleFindings[0].Grade != report.GradeAdvisory {
		t.Fatalf("expected 1 ADVISORY PYLON082 on stale-assumption.md, got %+v", staleFindings)
	}
	if !strings.Contains(staleFindings[0].Message, "repo://app/svc.go::Run") || !strings.Contains(staleFindings[0].Message, "repo://app/flags.yaml") {
		t.Fatalf("PYLON082 message must name contract and assumption, got %q", staleFindings[0].Message)
	}

	// Under strict_proofs on changed documents, PYLON082 promotes to FORCED in lint.
	shell("git", "-C", kb, "init", "-q")
	shell("git", "-C", kb, "add", "plans/stale-assumption.md", "plans/live-assumption.md")
	lintFS := Lint(kb, LintOptions{HasCode: true, ChangedOnly: true, StrictProofs: true})
	if !hasFindingRuleGrade(lintFS, "PYLON082", report.GradeForced) {
		t.Fatalf("expected FORCED PYLON082 under StrictProofs, got %+v", lintFS)
	}

	// Shallow clone never grades dead.
	shallowRepo := t.TempDir()
	shell("git", "clone", "--depth", "1", "file://"+repo, shallowRepo)
	mustWriteFile(t, filepath.Join(kb, "manifests/pylons.yaml"), "version: 1\nprojects:\n  app:\n    path: "+shallowRepo+"\n    ref: HEAD\n")
	shallowFS := ReviewReferenceStaleness(kb, true)
	for _, f := range shallowFS {
		if f.RuleID == "PYLON082" {
			t.Fatalf("shallow clone must never emit PYLON082, got %+v", f)
		}
	}
}

func hasFindingRuleGrade(fs []report.Finding, id, grade string) bool {
	for _, f := range fs {
		if f.RuleID == id && f.Grade == grade {
			return true
		}
	}
	return false
}
