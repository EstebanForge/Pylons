// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"maps"
	"slices"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/report"
	"github.com/estebanforge/pylons/cli/internal/resolve"
)

// CheckScope selects which target set Evaluate inspects.
type CheckScope string

const (
	ScopeCorpus      CheckScope = "corpus"
	ScopeStagedIndex CheckScope = "staged-index"
	ScopeWorkingTree CheckScope = "working-tree"
	ScopeCommitRange CheckScope = "commit-range"
)

// CheckRequest configures a single unified rule evaluation pass.
type CheckRequest struct {
	Scope             CheckScope
	BaseRef           string
	Lint              LintOptions
	IncludePlanReview bool
	IncludePostmortem bool
	IncludeHistory    bool
	TargetFiles       []string
}

// CheckResult holds the baselined, remediated findings and exit code.
type CheckResult struct {
	Findings []report.Finding
	Accepted int
	Stale    int
	ExitCode int
}

// Evaluate runs config loading, corpus/staged lint, optional plan/postmortem/history
// reviews, baseline filtering, and remediation through one shared pipeline.
func Evaluate(kbRoot string, req CheckRequest) CheckResult {
	var exclude []string
	if cfg, err := config.Load(kbRoot); err == nil {
		exclude = cfg.Exclude
	}

	var lintFindings []report.Finding
	lintOpts := req.Lint
	if req.Scope == ScopeStagedIndex {
		lintOpts.ChangedOnly = true
	}

	if req.Scope != ScopeCommitRange {
		lintFindings = Lint(kbRoot, lintOpts)
	}
	kept, accepted, stale := ApplyBaseline(kbRoot, lintFindings)

	var reviewFindings []report.Finding
	if req.Scope == ScopeStagedIndex && (req.IncludePlanReview || req.IncludePostmortem) {
		targets := req.TargetFiles
		if targets == nil {
			if staged, err := stagedMarkdownFiles(kbRoot); err == nil {
				targets = slices.Sorted(maps.Keys(staged))
			}
		}
		for _, f := range targets {
			if isPathExcluded(exclude, f) {
				continue
			}
			if req.IncludePlanReview && PlanReviewPath(f) {
				pf, _, _ := ApplyBaseline(kbRoot, ReviewPlan(kbRoot, f))
				reviewFindings = append(reviewFindings, pf...)
			}
			if req.IncludePostmortem && QuirkReviewPath(f) {
				qf, _, _ := ApplyBaseline(kbRoot, ReviewPostmortem(kbRoot, f, lintOpts.HasCode))
				reviewFindings = append(reviewFindings, qf...)
			}
		}
	} else if req.Scope == ScopeCorpus && req.IncludePostmortem {
		qf, _, _ := ApplyBaseline(kbRoot, filterExcludedFindings(ReviewPostmortem(kbRoot, "", lintOpts.HasCode), exclude))
		reviewFindings = append(reviewFindings, qf...)
	}

	if req.IncludeHistory {
		switch req.Scope {
		case ScopeStagedIndex:
			hf, _, _ := ApplyBaseline(kbRoot, filterExcludedFindings(HistoryRulesIndex(kbRoot), exclude))
			reviewFindings = append(reviewFindings, hf...)
		case ScopeCommitRange:
			hf, _, _ := ApplyBaseline(kbRoot, filterExcludedFindings(HistoryRulesRange(kbRoot, req.BaseRef), exclude))
			reviewFindings = append(reviewFindings, hf...)
		}
	}

	kept = append(kept, reviewFindings...)
	Remediate(kept)
	exitCode := 0
	if report.HasBlocking(kept) {
		exitCode = 1
	}
	return CheckResult{
		Findings: kept,
		Accepted: accepted,
		Stale:    stale,
		ExitCode: exitCode,
	}
}

func isPathExcluded(exclude []string, rel string) bool {
	for _, pat := range exclude {
		if resolve.MatchGlob(pat, rel) {
			return true
		}
	}
	return false
}

func filterExcludedFindings(findings []report.Finding, exclude []string) []report.Finding {
	if len(exclude) == 0 {
		return findings
	}
	var out []report.Finding
	for _, f := range findings {
		if isPathExcluded(exclude, f.File) {
			continue
		}
		out = append(out, f)
	}
	return out
}
