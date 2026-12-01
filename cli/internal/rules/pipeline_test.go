// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/report"
)

func TestUnifiedCheckPipelineParity(t *testing.T) {
	kb := t.TempDir()
	mustWriteFile(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\nexclude:\n  - plans/ignored.md\n")
	mustWriteFile(t, filepath.Join(kb, "plans", "AGENTS.md"), "# Plans\n")
	mustWriteFile(t, filepath.Join(kb, "plans", "bad-plan.md"), "---\ntitle: Bad Plan\ntype: plan\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\ntags: [plans]\n---\n\n# Bad Plan\n")
	mustWriteFile(t, filepath.Join(kb, "plans", "ignored.md"), "---\ntitle: Ignored\ntype: plan\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: []\ntags: [plans]\n---\n\n# Ignored\n")

	gitRun := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", kb}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	gitRun("init", "-q", "-b", "main")
	gitRun("config", "user.email", "t@example.com")
	gitRun("config", "user.name", "t")
	gitRun("add", "-Af", ".")

	// Parity 1: ScopeStagedIndex matches Lint(ChangedOnly: true) + ApplyBaseline + Remediate.
	stagedRes := Evaluate(kb, CheckRequest{
		Scope: ScopeStagedIndex,
		Lint:  LintOptions{HasCode: true, ChangedOnly: true},
	})
	rawStaged := Lint(kb, LintOptions{HasCode: true, ChangedOnly: true})
	keptStaged, _, _ := ApplyBaseline(kb, rawStaged)
	Remediate(keptStaged)

	assertFindingParity(t, stagedRes.Findings, keptStaged)
	wantStagedExit := 0
	if report.HasBlocking(keptStaged) {
		wantStagedExit = 1
	}
	if stagedRes.ExitCode != wantStagedExit {
		t.Fatalf("staged exit code = %d, want %d", stagedRes.ExitCode, wantStagedExit)
	}

	// Parity 2: ScopeCorpus matches Lint(ChangedOnly: false) + ApplyBaseline + Remediate.
	corpusRes := Evaluate(kb, CheckRequest{
		Scope: ScopeCorpus,
		Lint:  LintOptions{HasCode: true, ChangedOnly: false},
	})
	rawCorpus := Lint(kb, LintOptions{HasCode: true, ChangedOnly: false})
	keptCorpus, _, _ := ApplyBaseline(kb, rawCorpus)
	Remediate(keptCorpus)

	assertFindingParity(t, corpusRes.Findings, keptCorpus)
	wantCorpusExit := 0
	if report.HasBlocking(keptCorpus) {
		wantCorpusExit = 1
	}
	if corpusRes.ExitCode != wantCorpusExit {
		t.Fatalf("corpus exit code = %d, want %d", corpusRes.ExitCode, wantCorpusExit)
	}

	// Gate mode with plan review + exclude filtering: ignored.md stays excluded.
	gateRes := Evaluate(kb, CheckRequest{
		Scope:             ScopeStagedIndex,
		Lint:              LintOptions{HasCode: true, ChangedOnly: true},
		IncludePlanReview: true,
		IncludePostmortem: true,
		IncludeHistory:    true,
	})
	if gateRes.ExitCode != 1 {
		t.Fatalf("expected gate mode exit code 1, got %d", gateRes.ExitCode)
	}
	for _, f := range gateRes.Findings {
		if f.File == "plans/ignored.md" {
			t.Fatalf("excluded file leaked into unified pipeline: %+v", f)
		}
	}
}

func assertFindingParity(t *testing.T, got, want []report.Finding) {
	t.Helper()
	sig := func(fs []report.Finding) []string {
		var out []string
		for _, f := range fs {
			out = append(out, f.RuleID+"|"+string(f.Grade)+"|"+f.File)
		}
		slices.Sort(out)
		return out
	}
	gs := sig(got)
	ws := sig(want)
	if !slices.Equal(gs, ws) {
		t.Fatalf("finding parity mismatch:\ngot:  %v\nwant: %v", gs, ws)
	}
}
