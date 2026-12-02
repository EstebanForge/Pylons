// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/report"
)

func leanFinding(t *testing.T, findings []report.Finding, ruleID string) report.Finding {
	t.Helper()
	for _, f := range findings {
		if f.RuleID == ruleID {
			return f
		}
	}
	t.Fatalf("expected %s finding, got %+v", ruleID, findings)
	return report.Finding{}
}

func leanKB(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "app")
	kb := filepath.Join(root, "kb")
	mustWriteFile(t, filepath.Join(repo, "main.go"), "package app\nfunc Run() {}\n")
	mustWriteFile(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\nparity:\n  version: 1\n  profiles:\n    go:\n      use: builtin:go\nprojects:\n  app:\n    path: ../app\n")
	for rel, body := range files {
		mustWriteFile(t, filepath.Join(kb, rel), body)
	}
	return kb
}

// Regrade: prose-style corpus rules inform, they never halt.

func TestLeanRegradesAdvisory(t *testing.T) {
	long := strings.Repeat("word ", 30) + "end."
	kb := leanKB(t, map[string]string{
		"domain/entities/order.md":   "---\ntitle: \"Order\"\ntype: domain-entity\nslug: dom.a.order\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\ndescription: An order.\ntags: [domain]\n---\n\n## Definition\n\nAn order.\n",
		"quirks/unlinked-orphan.md":  "---\ntitle: \"Orphan Quirk\"\ntype: quirk\nslug: q.a.orphan\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nguard: accepted-risk\ndescription: d\ntags: [quirks]\n---\n\n## Symptom\n\nThe Order flow breaks.\n\n## Cause\n\n" + long + "\n\n## Resolution\n\nDone.\n",
		"conventions/token-check.md": "---\ntitle: TokenCheck\ntype: convention\nslug: conv.a.token\nlevel: MUST\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\napplies_to: [all]\nsupersedes: []\nartifact: \"reviewed\"\nanti_patterns: []\ndescription: d\ntags: [conventions]\n---\n\n## Rule\n\nR.\n\n## Rationale\n\nW.\n",
	})
	// The quirk is the only document; nothing links to it (orphan), its
	// body mentions the domain term unlinked, and it carries one long
	// sentence plus an out-of-vocabulary token field.

	findings := Lint(kb, LintOptions{HasCode: true, HeadTS: 0})

	for _, ruleID := range []string{"PYLON004", "PYLON005", "PYLON006"} {
		f := leanFinding(t, findings, ruleID)
		if f.Grade != report.GradeAdvisory {
			t.Errorf("%s grade = %s, want ADVISORY", ruleID, f.Grade)
		}
	}
}

func TestLeanPostmortemTokenAdvisory(t *testing.T) {
	kb := leanKB(t, map[string]string{
		"quirks/tokens.md": "---\ntitle: \"Tokens\"\ntype: quirk\nslug: q.a.tokens\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nguard: test\nai_authored_contributed: maybe\nvolume_pressure: sometimes\ndescription: d\ntags: [quirks]\n---\n\n## Symptom\n\nS.\n\n## Cause\n\nC.\n\n## Resolution\n\nR.\n",
	})
	// Point the corpus at a code root so pointer checks have something
	// to resolve; HeadTS keeps the quirk inside its 30-day window.

	findings := Lint(kb, LintOptions{HasCode: true, HeadTS: 1767225600})
	f := leanFinding(t, findings, "PYLON041")
	if f.Grade != report.GradeAdvisory {
		t.Fatalf("PYLON041 grade = %s, want ADVISORY", f.Grade)
	}
}

// Clock anchoring: time-window verdicts come from the HEAD commit time,
// never the wall clock. A ledger outside git has no anchor, so the
// windows stay silent instead of judging against today's date.

func TestLeanGuardWindowsUseHeadTime(t *testing.T) {
	// 1767225600 = 2026-01-01T00:00:00Z.
	young := leanKB(t, map[string]string{
		"quirks/young.md": "---\ntitle: \"Young\"\ntype: quirk\nslug: q.a.young\nstatus: active\ncreated: 2025-12-15\nupdated: 2025-12-15\ndescription: d\ntags: [quirks]\n---\n\n## Symptom\n\nS.\n\n## Cause\n\nC.\n\n## Resolution\n\nR.\n",
	})
	// 2026-01-01 HEAD: the quirk is 17 days old, so the 30-day window
	// stays silent even though the wall clock is far past it.

	findings := Lint(young, LintOptions{HasCode: true, HeadTS: 1767225600})
	for _, f := range findings {
		if f.RuleID == "PYLON028" && strings.Contains(f.Message, "no guard") {
			t.Fatalf("028 window fired against the wall clock, not HeadTS: %+v", f)
		}
	}

	old := leanKB(t, map[string]string{
		"quirks/old.md": "---\ntitle: \"Old\"\ntype: quirk\nslug: q.a.old\nstatus: active\ncreated: 2025-06-01\nupdated: 2025-06-01\ndescription: d\ntags: [quirks]\n---\n\n## Symptom\n\nS.\n\n## Cause\n\nC.\n\n## Resolution\n\nR.\n",
	})
	findings = Lint(old, LintOptions{HasCode: true, HeadTS: 1780000000})
	found := false
	for _, f := range findings {
		if f.RuleID == "PYLON028" && strings.Contains(f.Message, "no guard") {
			found = true
		}
	}
	if !found {
		t.Fatal("028 window did not fire for a quirk older than the HEAD anchor")
	}

	// No anchor (non-git ledger): no time-window verdicts at all.
	findings = Lint(old, LintOptions{HasCode: true, HeadTS: 0})
	for _, f := range findings {
		if f.RuleID == "PYLON028" && strings.Contains(f.Message, "no guard") {
			t.Fatalf("028 fired without a HEAD anchor: %+v", f)
		}
	}
}

func TestLeanQuirkGuardPointerUsesHeadTime(t *testing.T) {
	old := leanKB(t, map[string]string{
		"quirks/guardless.md": "---\ntitle: \"Guardless\"\ntype: quirk\nslug: q.a.guardless\nstatus: active\ncreated: 2025-06-01\nupdated: 2025-06-01\nguard: test\ndescription: d\ntags: [quirks]\n---\n\n## Symptom\n\nS.\n\n## Cause\n\nC.\n\n## Resolution\n\nR.\n",
	})
	findings := Lint(old, LintOptions{HasCode: true, HeadTS: 0})
	for _, f := range findings {
		if f.RuleID == "PYLON078" {
			t.Fatalf("078 fired without a HEAD anchor: %+v", f)
		}
	}
	findings = Lint(old, LintOptions{HasCode: true, HeadTS: 1780000000})
	found := false
	for _, f := range findings {
		if f.RuleID == "PYLON078" {
			found = true
		}
	}
	if !found {
		t.Fatal("078 did not fire past the HEAD-anchored window")
	}
}

// Parity default-in: declaring machines is the opt-in; no flag gates it.

func TestLeanParityRunsByDefault(t *testing.T) {
	kb := leanKB(t, map[string]string{
		"domain/entities/app.md": "---\ntitle: \"App\"\ntype: domain-entity\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\ndescription: d\ntags: [domain]\nmachines:\n  - machine: lifecycle\n    states_symbol: \"repo://app/state.go::Status\"\n    states: [draft, live]\n    initial: [draft]\n    terminal: [live]\n---\n\n## Definition\n\nAn app.\n",
	})
	mustWriteFile(t, filepath.Join(filepath.Dir(kb), "app", "state.go"), "package app\n\nconst (\n\tPending Status = \"pending\"\n\tPicked  Status = \"picked\"\n\tShipped Status = \"shipped\"\n)\n\ntype Status string\n")
	findings := Lint(kb, LintOptions{HasCode: true, HeadTS: 0})
	leanFinding(t, findings, "PYLON050")
}

// superseded_by retires: the inverse of supersedes is computed, never
// stored.

func TestLeanSupersededInverseComputed(t *testing.T) {
	kb := leanKB(t, map[string]string{
		"decisions/old-choice.md": "---\ntitle: \"Old Choice\"\ntype: decision\nstatus: superseded\ncreated: 2026-01-01\nupdated: 2026-02-01\n---\n\nWe chose X.\n",
		"decisions/new-choice.md": "---\ntitle: \"New Choice\"\ntype: decision\nstatus: accepted\ncreated: 2026-02-01\nupdated: 2026-02-01\nsupersedes: [decisions/old-choice.md]\n---\n\nWe chose Y.\n",
	})
	findings := Lint(kb, LintOptions{HasCode: true, HeadTS: 0})

	// The stored inverse is gone; writing it is now an unknown key.
	kb2 := leanKB(t, map[string]string{
		"decisions/old-choice.md": "---\ntitle: \"Old Choice\"\ntype: decision\nstatus: superseded\ncreated: 2026-01-01\nupdated: 2026-02-01\nsuperseded_by: [decisions/new-choice.md]\n---\n\nWe chose X.\n",
		"decisions/new-choice.md": "---\ntitle: \"New Choice\"\ntype: decision\nstatus: accepted\ncreated: 2026-02-01\nupdated: 2026-02-01\nsupersedes: [decisions/old-choice.md]\n---\n\nWe chose Y.\n",
	})
	findings2 := Lint(kb2, LintOptions{HasCode: true, HeadTS: 0})
	unknown := false
	for _, f := range findings2 {
		if f.RuleID == "PYLON064" && strings.Contains(f.Message, "superseded_by") {
			unknown = true
		}
	}
	if !unknown {
		t.Fatalf("superseded_by did not flag as an unknown key: %+v", findings2)
	}

	// PYLON070 pair matching is retired.
	for _, fs := range [][]report.Finding{findings, findings2} {
		for _, f := range fs {
			if f.RuleID == "PYLON070" {
				t.Fatalf("PYLON070 still fires: %+v", f)
			}
		}
	}
}

func TestLeanSupersededOutsideArchiveComputed(t *testing.T) {
	// Old doc never names its successor and carries no stored key; the
	// successor's supersedes makes it superseded, so recall hygiene
	// (PYLON066) fires on the unarchived old doc.
	kb := leanKB(t, map[string]string{
		"decisions/stale.md": "---\ntitle: \"Stale\"\ntype: decision\nstatus: superseded\ncreated: 2026-01-01\nupdated: 2026-02-01\n---\n\nOld.\n",
		"decisions/fresh.md": "---\ntitle: \"Fresh\"\ntype: decision\nstatus: accepted\ncreated: 2026-02-01\nupdated: 2026-02-01\nsupersedes: [decisions/stale.md]\n---\n\nNew.\n",
	})
	findings := Lint(kb, LintOptions{HasCode: true, HeadTS: 0})
	found := false
	for _, f := range findings {
		if f.RuleID == "PYLON066" && f.File == "decisions/stale.md" {
			found = true
		}
	}
	if !found {
		t.Fatalf("PYLON066 did not fire on the computed superseded set: %+v", findings)
	}

	// Archived: silent.
	kb2 := leanKB(t, map[string]string{
		"decisions/archive/stale.md": "---\ntitle: \"Stale\"\ntype: decision\nstatus: superseded\ncreated: 2026-01-01\nupdated: 2026-02-01\n---\n\nOld.\n",
		"decisions/fresh.md":         "---\ntitle: \"Fresh\"\ntype: decision\nstatus: accepted\ncreated: 2026-02-01\nupdated: 2026-02-01\nsupersedes: [decisions/archive/stale.md]\n---\n\nNew.\n",
	})
	for _, f := range Lint(kb2, LintOptions{HasCode: true, HeadTS: 0}) {
		if f.RuleID == "PYLON066" {
			t.Fatalf("PYLON066 fired on an archived superseded doc: %+v", f)
		}
	}
}

// min_proof_coverage retires: the ratchet reports coverage, it does not
// enforce a tunable floor.

func TestLeanProofFloorRetired(t *testing.T) {
	kb := leanKB(t, map[string]string{
		"manifests/pylons.yaml": "version: 1\nmin_proof_coverage: 0.9\nprojects:\n  app:\n    path: ../app\n",
	})
	findings := Lint(kb, LintOptions{HasCode: true, HeadTS: 0})
	for _, f := range findings {
		if f.RuleID == "PYLON001" && strings.Contains(f.Message, "min_proof_coverage") {
			return
		}
		if f.RuleID == "PYLON079" {
			t.Fatalf("PYLON079 still fires: %+v", f)
		}
	}
	t.Fatal("min_proof_coverage is still an accepted pylons.yaml key")
}

// PYLON034 retires: doctor owns zone entry docs.

func TestLeanFolderEntryRetired(t *testing.T) {
	kb := leanKB(t, map[string]string{
		"quirks/plain.md": "---\ntitle: \"Plain\"\ntype: quirk\nslug: q.a.plain\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nguard: accepted-risk\ndescription: d\ntags: [quirks]\n---\n\n## Symptom\n\nS.\n\n## Cause\n\nC.\n\n## Resolution\n\nR.\n",
	})
	for _, f := range Lint(kb, LintOptions{HasCode: true, HeadTS: 0}) {
		if f.RuleID == "PYLON034" {
			t.Fatalf("PYLON034 still fires: %+v", f)
		}
	}
}
