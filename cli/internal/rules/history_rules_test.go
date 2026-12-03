// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/report"
)

func initHistoryTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runHistoryGit(t, dir, "init", "-b", "main")
	runHistoryGit(t, dir, "config", "user.name", "Test")
	runHistoryGit(t, dir, "config", "user.email", "test@example.com")
	writeHistoryFile(t, dir, "manifests/pylons.yaml", "schema_version: 1\n")
	writeHistoryFile(t, dir, "decisions/ADR-0001-choice.md", "---\ntitle: \"Choice\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nWe chose X.\n")
	writeHistoryFile(t, dir, "decisions/proposed-adr.md", "---\ntitle: \"Proposed\"\nstatus: proposed\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nInitial proposal.\n")
	writeHistoryFile(t, dir, "quirks/q1.md", "---\ntitle: \"Quirk One\"\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nguard: test\n---\n\n## Symptom\n\nOriginal line.\n")
	writeHistoryFile(t, dir, "plans/archive/p1.md", "---\ntitle: \"Shipped Plan\"\nstatus: shipped\ncreated: 2026-01-01\nupdated: 2026-01-01\nartifact: \"repo://app/main.go\"\n---\n\nDone.\n")
	writeHistoryFile(t, dir, "plans/p2.md", "---\ntitle: \"Active Plan\"\nstatus: in-progress\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nWorking.\n")
	writeHistoryFile(t, dir, "proposals/prop1.md", "---\ntitle: \"Prop One\"\nstatus: proposed\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nIdea.\n")
	runHistoryGit(t, dir, "add", ".")
	runHistoryGit(t, dir, "commit", "-m", "initial")
	return dir
}

func runHistoryGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func writeHistoryFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasForcedRule(fs []report.Finding, id string) bool {
	for _, f := range fs {
		if f.RuleID == id && f.Grade == report.GradeForced {
			return true
		}
	}
	return false
}

func TestHistoryRulesAcceptedDecision(t *testing.T) {
	t.Run("in-place body edit triggers PYLON074", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "decisions/ADR-0001-choice.md", "---\ntitle: \"Choice\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nWe chose Y.\n")
		runHistoryGit(t, dir, "add", "decisions/ADR-0001-choice.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON074") {
			t.Fatalf("expected FORCED PYLON074, got %+v", fs)
		}
	})

	t.Run("in-place title edit triggers PYLON074", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "decisions/ADR-0001-choice.md", "---\ntitle: \"Renamed\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-02\n---\n\nWe chose X.\n")
		runHistoryGit(t, dir, "add", "decisions/ADR-0001-choice.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON074") {
			t.Fatalf("expected FORCED PYLON074, got %+v", fs)
		}
	})

	t.Run("superseding delete with successor in same change passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		runHistoryGit(t, dir, "rm", "decisions/ADR-0001-choice.md")
		writeHistoryFile(t, dir, "decisions/ADR-0002-choice.md", "---\ntitle: \"Choice II\"\nstatus: accepted\ncreated: 2026-02-01\nupdated: 2026-02-01\nsupersedes: [decisions/ADR-0001-choice.md]\n---\n\nWe chose Y instead, because X broke.\n")
		runHistoryGit(t, dir, "add", "decisions/ADR-0002-choice.md")

		fs := HistoryRulesIndex(dir)
		if len(fs) != 0 {
			t.Fatalf("expected no findings, got %+v", fs)
		}
	})

	t.Run("superseding delete with slug successor passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		runHistoryGit(t, dir, "rm", "decisions/ADR-0001-choice.md")
		writeHistoryFile(t, dir, "decisions/ADR-0002-choice.md", "---\ntitle: \"Choice II\"\nstatus: accepted\ncreated: 2026-02-01\nupdated: 2026-02-01\nsupersedes: [ADR-0001-choice]\n---\n\nWe chose Y instead, because X broke.\n")
		runHistoryGit(t, dir, "add", "decisions/ADR-0002-choice.md")

		fs := HistoryRulesIndex(dir)
		if len(fs) != 0 {
			t.Fatalf("expected no findings, got %+v", fs)
		}
	})

	t.Run("superseding move to archive fires PYLON074", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		if err := os.MkdirAll(filepath.Join(dir, "decisions", "archive"), 0o755); err != nil {
			t.Fatal(err)
		}
		runHistoryGit(t, dir, "mv", "decisions/ADR-0001-choice.md", "decisions/archive/ADR-0001-choice.md")
		writeHistoryFile(t, dir, "decisions/archive/ADR-0001-choice.md", "---\ntitle: \"Choice\"\nstatus: superseded\ncreated: 2026-01-01\nupdated: 2026-02-01\n---\n\nWe chose X.\n")
		runHistoryGit(t, dir, "add", "decisions/archive/ADR-0001-choice.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON074") {
			t.Fatalf("expected FORCED PYLON074, got %+v", fs)
		}
	})

	t.Run("staged delete of accepted decision triggers PYLON074", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		runHistoryGit(t, dir, "rm", "decisions/ADR-0001-choice.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON074") {
			t.Fatalf("expected FORCED PYLON074 on delete, got %+v", fs)
		}
	})

	t.Run("rename with heavy edit fails closed with PYLON074", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		runHistoryGit(t, dir, "rm", "decisions/ADR-0001-choice.md")
		writeHistoryFile(t, dir, "decisions/archive/ADR-0001-choice.md", "---\ntitle: \"Completely Different\"\nstatus: superseded\ncreated: 2026-01-01\nupdated: 2026-02-01\n---\n\nLine 1.\nLine 2.\nLine 3.\nLine 4.\nLine 5.\nLine 6.\n")
		runHistoryGit(t, dir, "add", "decisions/archive/ADR-0001-choice.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON074") {
			t.Fatalf("expected FORCED PYLON074 on heavy-edit rename, got %+v", fs)
		}
	})

	t.Run("proposed decision edited in place passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "decisions/proposed-adr.md", "---\ntitle: \"Proposed\"\nstatus: proposed\ncreated: 2026-01-01\nupdated: 2026-02-01\n---\n\nRevised proposal.\n")
		runHistoryGit(t, dir, "add", "decisions/proposed-adr.md")

		fs := HistoryRulesIndex(dir)
		if len(fs) != 0 {
			t.Fatalf("expected no findings for proposed decision edit, got %+v", fs)
		}
	})

	t.Run("unstaged working-tree change ignored by index pass", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "decisions/ADR-0001-choice.md", "---\ntitle: \"Choice\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nUnstaged edit.\n")

		fs := HistoryRulesIndex(dir)
		if len(fs) != 0 {
			t.Fatalf("expected no findings when index matches HEAD, got %+v", fs)
		}
	})
}

func TestHistoryRulesQuirkAppendOnly(t *testing.T) {
	t.Run("appending to quirk passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "quirks/q1.md", "---\ntitle: \"Quirk One\"\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-02-01\nguard: test\n---\n\n## Symptom\n\nOriginal line.\n\n## Update\n\nAppended note.\n")
		runHistoryGit(t, dir, "add", "quirks/q1.md")

		fs := HistoryRulesIndex(dir)
		if len(fs) != 0 {
			t.Fatalf("expected no findings for appended quirk, got %+v", fs)
		}
	})

	t.Run("rewriting quirk body triggers PYLON075", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "quirks/q1.md", "---\ntitle: \"Quirk One\"\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-02-01\nguard: test\n---\n\n## Symptom\n\nRewritten line.\n")
		runHistoryGit(t, dir, "add", "quirks/q1.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON075") {
			t.Fatalf("expected FORCED PYLON075, got %+v", fs)
		}
	})

	t.Run("deleting quirk triggers PYLON075", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		runHistoryGit(t, dir, "rm", "quirks/q1.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON075") {
			t.Fatalf("expected FORCED PYLON075 on delete, got %+v", fs)
		}
	})
}

// The history law protects against erasure and reordering, not
// against reflow: a body whose old words all survive, in order, may
// gain link wraps, see-also sections, and sentence splits (STE
// repairs) without firing PYLON074 or PYLON075.
func TestHistoryRulesInsertOnlyReflow(t *testing.T) {
	const quirkOld = "---\ntitle: \"Quirk One\"\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-02-01\nguard: test\n---\n\n## Symptom\n\nThe system deliberately ignores the retry flag, so a cached response can hide the failure from the operator dashboard view entirely during a busy deploy window.\n"
	quirkNewBody := "---\ntitle: \"Quirk One\"\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-02-01\nguard: test\n---\n\n## Symptom\n\nThe system deliberately ignores the retry flag.\nSo a cached response can hide the failure from the operator dashboard view entirely during a busy deploy window.\n"

	// Put the base state at HEAD so the staged diff isolates the change
	// under test instead of the seeded fixture overwrite.
	baseAtHead := func(t *testing.T, dir, rel, content string) {
		t.Helper()
		writeHistoryFile(t, dir, rel, content)
		runHistoryGit(t, dir, "add", rel)
		runHistoryGit(t, dir, "commit", "-m", "base", rel)
	}

	t.Run("sentence split reflow passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		baseAtHead(t, dir, "quirks/q1.md", quirkOld)
		writeHistoryFile(t, dir, "quirks/q1.md", quirkNewBody)
		runHistoryGit(t, dir, "add", "quirks/q1.md")

		fs := HistoryRulesIndex(dir)
		if hasForcedRule(fs, "PYLON075") {
			t.Fatalf("a pure sentence split must not fire PYLON075, got %+v", fs)
		}
	})

	t.Run("appended link section passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		baseAtHead(t, dir, "quirks/q1.md", quirkOld)
		writeHistoryFile(t, dir, "quirks/q1.md", strings.TrimRight(quirkOld, "\n")+"\n\n## Domain model\n\nRelated entity: [Membership](domain/entities/membership.md).\n")
		runHistoryGit(t, dir, "add", "quirks/q1.md")

		fs := HistoryRulesIndex(dir)
		if hasForcedRule(fs, "PYLON075") {
			t.Fatalf("an appended link section must not fire PYLON075, got %+v", fs)
		}
	})

	t.Run("in-place link wrap passes on accepted decisions", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		baseAtHead(t, dir, "decisions/ADR-0001-choice.md", "---\ntitle: \"Choice\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nWe chose X because every Membership needs a stable identifier.\n")
		writeHistoryFile(t, dir, "decisions/ADR-0001-choice.md", "---\ntitle: \"Choice\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-02\n---\n\nWe chose X because every [Membership](domain/entities/membership.md) needs a stable identifier.\n")
		runHistoryGit(t, dir, "add", "decisions/ADR-0001-choice.md")

		fs := HistoryRulesIndex(dir)
		if hasForcedRule(fs, "PYLON074") {
			t.Fatalf("a link wrap with an updated bump must not fire PYLON074, got %+v", fs)
		}
	})

	t.Run("word deletion still fires on quirks", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		baseAtHead(t, dir, "quirks/q1.md", quirkOld)
		writeHistoryFile(t, dir, "quirks/q1.md", strings.Replace(quirkOld, "deliberately ", "", 1))
		runHistoryGit(t, dir, "add", "quirks/q1.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON075") {
			t.Fatalf("a deleted word must still fire PYLON075, got %+v", fs)
		}
	})

	t.Run("word reorder still fires on quirks", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		baseAtHead(t, dir, "quirks/q1.md", quirkOld)
		writeHistoryFile(t, dir, "quirks/q1.md", strings.Replace(quirkOld, "retry flag, so a cached", "cached retry flag, so a", 1))
		runHistoryGit(t, dir, "add", "quirks/q1.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON075") {
			t.Fatalf("a reordered word must still fire PYLON075, got %+v", fs)
		}
	})

	t.Run("comment-wrapped rewrite fires", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		baseAtHead(t, dir, "quirks/q1.md", quirkOld)
		writeHistoryFile(t, dir, "quirks/q1.md", strings.TrimRight(quirkOld, "\n")+"\n\n<!-- replaced: cache is never shared -->\n")
		runHistoryGit(t, dir, "add", "quirks/q1.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON075") {
			t.Fatalf("hiding the body in a new HTML comment must fire PYLON075, got %+v", fs)
		}
	})

	// Pinned known limit: the old words survive in order, so a
	// contradicting prepend passes the insert-only check. Erasure and
	// reordering remain illegal; the prepend stays visible in diffs.
	t.Run("contradicting prepend is permitted and pinned", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		baseAtHead(t, dir, "quirks/q1.md", quirkOld)
		writeHistoryFile(t, dir, "quirks/q1.md", strings.Replace(quirkOld, "## Symptom\n\n", "## Symptom\n\nNever share the cache. ", 1))
		runHistoryGit(t, dir, "add", "quirks/q1.md")

		fs := HistoryRulesIndex(dir)
		if hasForcedRule(fs, "PYLON075") {
			t.Fatalf("insert-only reflow must tolerate the prepend (pinned known limit), got %+v", fs)
		}
	})

	t.Run("word deletion still fires on accepted decisions", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		baseAtHead(t, dir, "decisions/ADR-0001-choice.md", "---\ntitle: \"Choice\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nWe chose X because every Membership needs a stable identifier.\n")
		writeHistoryFile(t, dir, "decisions/ADR-0001-choice.md", "---\ntitle: \"Choice\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-02\n---\n\nWe chose X because Membership needs a stable identifier.\n")
		runHistoryGit(t, dir, "add", "decisions/ADR-0001-choice.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON074") {
			t.Fatalf("a deleted word must still fire PYLON074, got %+v", fs)
		}
	})
}

func TestHistoryRulesStatusTransitions(t *testing.T) {
	t.Run("illegal transition shipped to in-progress triggers PYLON076", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "plans/archive/p1.md", "---\ntitle: \"Shipped Plan\"\nstatus: in-progress\ncreated: 2026-01-01\nupdated: 2026-02-01\nartifact: \"repo://app/main.go\"\n---\n\nDone.\n")
		runHistoryGit(t, dir, "add", "plans/archive/p1.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON076") {
			t.Fatalf("expected FORCED PYLON076, got %+v", fs)
		}
	})

	t.Run("repair from illegal HEAD status to legal status passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "domain/glossary.md", "---\ntitle: \"Glossary\"\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nTerms.\n")
		runHistoryGit(t, dir, "add", ".")
		runHistoryGit(t, dir, "commit", "-m", "import")
		writeHistoryFile(t, dir, "domain/glossary.md", "---\ntitle: \"Glossary\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-06-01\n---\n\nTerms.\n")
		runHistoryGit(t, dir, "add", "domain/glossary.md")

		fs := HistoryRulesIndex(dir)
		if hasForcedRule(fs, "PYLON076") {
			t.Fatalf("expected no PYLON076 for repair from illegal HEAD status, got %+v", fs)
		}
	})

	t.Run("repair from illegal HEAD status to illegal target triggers PYLON076", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "domain/glossary.md", "---\ntitle: \"Glossary\"\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nTerms.\n")
		runHistoryGit(t, dir, "add", ".")
		runHistoryGit(t, dir, "commit", "-m", "import")
		writeHistoryFile(t, dir, "domain/glossary.md", "---\ntitle: \"Glossary\"\nstatus: shipped\ncreated: 2026-01-01\nupdated: 2026-06-01\n---\n\nTerms.\n")
		runHistoryGit(t, dir, "add", "domain/glossary.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON076") {
			t.Fatalf("expected FORCED PYLON076 for illegal target status, got %+v", fs)
		}
	})

	t.Run("legal-to-legal without edge still triggers PYLON076", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "plans/p3.md", "---\ntitle: \"Done Plan\"\nstatus: shipped\ncreated: 2026-01-01\nupdated: 2026-01-01\nartifact: \"repo://app/main.go\"\n---\n\nDone.\n")
		runHistoryGit(t, dir, "add", ".")
		runHistoryGit(t, dir, "commit", "-m", "import")
		writeHistoryFile(t, dir, "plans/p3.md", "---\ntitle: \"Done Plan\"\nstatus: in-progress\ncreated: 2026-01-01\nupdated: 2026-06-01\nartifact: \"repo://app/main.go\"\n---\n\nDone.\n")
		runHistoryGit(t, dir, "add", "plans/p3.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON076") {
			t.Fatalf("expected FORCED PYLON076 for shipped -> in-progress, got %+v", fs)
		}
	})

	t.Run("removing a retired frontmatter key from an accepted decision passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "decisions/ADR-0002-retired.md", "---\ntitle: \"Retired\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\nsuperseded_by: []\n---\n\nWe chose X.\n")
		runHistoryGit(t, dir, "add", ".")
		runHistoryGit(t, dir, "commit", "-m", "import")
		writeHistoryFile(t, dir, "decisions/ADR-0002-retired.md", "---\ntitle: \"Retired\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nWe chose X.\n")
		runHistoryGit(t, dir, "add", "decisions/ADR-0002-retired.md")

		fs := HistoryRulesIndex(dir)
		if hasForcedRule(fs, "PYLON074") {
			t.Fatalf("expected no PYLON074 for retired-key removal, got %+v", fs)
		}
	})

	t.Run("editing a known frontmatter key still triggers PYLON074", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		writeHistoryFile(t, dir, "decisions/ADR-0003-known.md", "---\ntitle: \"Known\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nWe chose X.\n")
		runHistoryGit(t, dir, "add", ".")
		runHistoryGit(t, dir, "commit", "-m", "import")
		writeHistoryFile(t, dir, "decisions/ADR-0003-known.md", "---\ntitle: \"Renamed\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nWe chose X.\n")
		runHistoryGit(t, dir, "add", "decisions/ADR-0003-known.md")

		fs := HistoryRulesIndex(dir)
		if !hasForcedRule(fs, "PYLON074") {
			t.Fatalf("expected FORCED PYLON074 for a known-key edit, got %+v", fs)
		}
	})

	t.Run("valid transition in-progress to shipped passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		runHistoryGit(t, dir, "mv", "plans/p2.md", "plans/archive/p2.md")
		writeHistoryFile(t, dir, "plans/archive/p2.md", "---\ntitle: \"Active Plan\"\nstatus: shipped\ncreated: 2026-01-01\nupdated: 2026-02-01\nartifact: \"repo://app/main.go\"\n---\n\nWorking.\n")
		runHistoryGit(t, dir, "add", "plans/archive/p2.md")

		fs := HistoryRulesIndex(dir)
		if len(fs) != 0 {
			t.Fatalf("expected no findings for valid transition, got %+v", fs)
		}
	})

	t.Run("zone promotion proposals to plans passes", func(t *testing.T) {
		dir := initHistoryTestRepo(t)
		runHistoryGit(t, dir, "mv", "proposals/prop1.md", "plans/prop1.md")
		writeHistoryFile(t, dir, "plans/prop1.md", "---\ntitle: \"Prop One\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-02-01\n---\n\nIdea.\n")
		runHistoryGit(t, dir, "add", "plans/prop1.md")

		fs := HistoryRulesIndex(dir)
		if len(fs) != 0 {
			t.Fatalf("expected no findings for zone promotion, got %+v", fs)
		}
	})
}

func TestHistoryRulesBaselineExemptAndRange(t *testing.T) {
	dir := initHistoryTestRepo(t)
	writeHistoryFile(t, dir, "decisions/ADR-0001-choice.md", "---\ntitle: \"Choice\"\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\n---\n\nWe chose Y.\n")
	runHistoryGit(t, dir, "add", "decisions/ADR-0001-choice.md")
	runHistoryGit(t, dir, "commit", "-m", "bad edit")

	fs := HistoryRulesRange(dir, "HEAD~1")
	if !hasForcedRule(fs, "PYLON074") {
		t.Fatalf("expected FORCED PYLON074 from HistoryRulesRange, got %+v", fs)
	}

	if err := UpdateBaseline(dir, fs); err != nil {
		t.Fatalf("UpdateBaseline: %v", err)
	}
	kept, accepted, _ := ApplyBaseline(dir, fs)
	if accepted != 0 || len(kept) != len(fs) {
		t.Fatalf("history rules must never enter baseline: kept=%d accepted=%d", len(kept), accepted)
	}

	adv := HistoryRulesRange(dir, "no-such-ref")
	if len(adv) != 1 || adv[0].RuleID != "PYLON063" || !strings.Contains(adv[0].Message, "no-such-ref") {
		t.Fatalf("expected PYLON063 advisory on unresolvable base, got %+v", adv)
	}
}
