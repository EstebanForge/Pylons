// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/report"
	"github.com/estebanforge/pylons/cli/internal/resolve"
	"github.com/estebanforge/pylons/cli/internal/rules"
	"github.com/estebanforge/pylons/cli/internal/version"
)

const commitStampFile = "pylon-commit-stamp"

// runGate is the engine-owned gate entry the hook shims call. All
// gate logic lives here so hook files stay thin enough to survive
// external tooling that regenerates them.
func runGate(kbRoot, stage string, args ...string) int {
	switch stage {
	case "pre-commit":
		return gatePreCommit(kbRoot)
	case "pre-push":
		return gatePrePush(kbRoot)
	case "prepare-commit-msg":
		return gatePrepareCommitMsg(kbRoot, args)
	default:
		fmt.Fprintln(os.Stderr, "pylon: gate requires 'pre-commit', 'pre-push', or 'prepare-commit-msg'")
		return 2
	}
}

func gatePreCommit(kbRoot string) int {
	if findings, blocked := checkCommitObjectInTransit(kbRoot); blocked {
		renderHuman(findings)
		fmt.Fprintln(os.Stderr, "pylon: unindexed changes in gate inputs; stage or stash them before committing")
		return 1
	}
	// The review loops must skip the same documents lint skips, or an
	// excluded zone becomes a commit blocker that --update-baseline
	// can never record (excluded docs generate no lint findings).
	exclude := loadExclude(kbRoot)
	// Commit-time convenience: auto-stage manifest drift. Push time blocks instead.
	// Only the kinds the generate knob enables take part: a foreign-owned
	// manifest (generate: []) is nobody's drift to sweep into this commit,
	// and diffing a disabled kind with no file on disk is a git fatal.
	var kinds []string
	for _, kind := range []string{"rules", "packages"} {
		if !generatesManifest(kbRoot, kind) {
			continue
		}
		kinds = append(kinds, kind)
		path := filepath.Join(kbRoot, "manifests", kind+".json")
		if kind == "rules" {
			cmdManifestJSON(path, rules.AllRules(), false)
		} else {
			cmdManifestJSON(path, rules.BuildPackagesManifest(kbRoot), false)
		}
	}
	if len(kinds) > 0 {
		var paths []string
		for _, kind := range kinds {
			paths = append(paths, "manifests/"+kind+".json")
		}
		diff := append([]string{"diff", "--exit-code", "--"}, paths...)
		if _, err := gitOut(kbRoot, diff...); err != nil {
			// Non-zero exit means drift; stage it.
			add := append([]string{"add", "--"}, paths...)
			if _, err := gitOut(kbRoot, add...); err != nil {
				fmt.Fprintf(os.Stderr, "pylon: stage manifests: %v\n", err)
			} else {
				fmt.Fprintln(os.Stderr, "pylon: auto-staged regenerated manifests")
			}
		}
	}

	code := lintGate(kbRoot, true)
	if code == 3 {
		fmt.Fprintln(os.Stderr, "pylon: no manifests/pylons.yaml; skipping lint gate")
	} else if code != 0 {
		fmt.Fprintln(os.Stderr, "pylon: lint findings on changed docs; fix before committing")
		return 1
	}

	for _, f := range stagedFiles(kbRoot) {
		if !rules.PlanReviewPath(f) || isExcluded(exclude, f) {
			continue
		}
		// The review rides the same accepted-debt baseline as the lint
		// pass: debt the operator accepted must not resurrect as a
		// commit blocker (see lintCorpus).
		findings := rules.ReviewPlan(kbRoot, f)
		findings, _, _ = rules.ApplyBaseline(kbRoot, findings)
		if report.HasBlocking(findings) {
			renderHuman(findings)
			fmt.Fprintf(os.Stderr, "pylon: plan review findings in %s; fix structure before committing\n", f)
			return 1
		}
	}
	for _, f := range stagedFiles(kbRoot) {
		if !rules.QuirkReviewPath(f) || isExcluded(exclude, f) {
			continue
		}
		findings := rules.ReviewPostmortem(kbRoot, f, true)
		findings, _, _ = rules.ApplyBaseline(kbRoot, findings)
		if report.HasBlocking(findings) {
			renderHuman(findings)
			fmt.Fprintf(os.Stderr, "pylon: postmortem review findings in %s; verify source paths before committing\n", f)
			return 1
		}
	}
	if historyFindings := dropExcluded(rules.HistoryRulesIndex(kbRoot), exclude); report.HasBlocking(historyFindings) {
		renderHuman(historyFindings)
		fmt.Fprintln(os.Stderr, "pylon: history-aware rule findings on staged docs; fix before committing")
		return 1
	}
	if err := writeCommitStamp(kbRoot); err != nil {
		fmt.Fprintf(os.Stderr, "pylon: write commit gate stamp: %v\n", err)
		return 1
	}
	return 0
}

func gatePrepareCommitMsg(kbRoot string, args []string) int {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		fmt.Fprintln(os.Stderr, "pylon: gate prepare-commit-msg requires <msg-file> [<source> [<sha>]]")
		return 2
	}
	msgFile := args[0]
	source := ""
	if len(args) >= 2 {
		source = args[1]
	}
	if source == "merge" || source == "squash" {
		return 0
	}
	if gitDir, err := gitDirPath(kbRoot); err == nil {
		for _, state := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply"} {
			if _, statErr := os.Stat(filepath.Join(gitDir, state)); statErr == nil {
				return 0
			}
		}
		// Clean git revert --no-edit runs prepare-commit-msg with source "message"
		// and MERGE_MSG present before writing REVERT_HEAD.
		if source == "message" {
			if _, statErr := os.Stat(filepath.Join(gitDir, "MERGE_MSG")); statErr == nil {
				return 0
			}
		}
	}
	if consumeValidCommitStamp(kbRoot) {
		return 0
	}
	mode, err := effectiveNoVerifyMode(kbRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pylon: invalid manifests/pylons.yaml: %v\n", err)
		return 1
	}
	if mode == "allow" {
		if _, err := gitOut(kbRoot, "interpret-trailers", "--in-place", "--if-exists", "replace", "--trailer", "Pylon-Gate: skipped", msgFile); err != nil {
			fmt.Fprintf(os.Stderr, "pylon: write Pylon-Gate trailer: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintln(os.Stderr, "pylon: commit gate was skipped or index changed; commit again without --no-verify")
	return 1
}

func gitDirPath(kbRoot string) (string, error) {
	out, err := gitOut(kbRoot, "rev-parse", "--git-dir")
	if err != nil {
		return "", err
	}
	p := strings.TrimSpace(string(out))
	if !filepath.IsAbs(p) {
		p = filepath.Join(kbRoot, p)
	}
	return filepath.Clean(p), nil
}

func writeCommitStamp(kbRoot string) error {
	gitDir, err := gitDirPath(kbRoot)
	if err != nil {
		// Non-git ledger directories have no commit hooks to stamp.
		return nil
	}
	treeOut, err := gitOut(kbRoot, "write-tree")
	if err != nil {
		return err
	}
	payload := strings.TrimSpace(string(treeOut)) + "\n" + version.Version + "\n"
	return os.WriteFile(filepath.Join(gitDir, commitStampFile), []byte(payload), 0o600)
}

func consumeValidCommitStamp(kbRoot string) bool {
	gitDir, err := gitDirPath(kbRoot)
	if err != nil {
		return false
	}
	stampPath := filepath.Join(gitDir, commitStampFile)
	data, err := os.ReadFile(stampPath)
	if err != nil {
		return false
	}
	_ = os.Remove(stampPath)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		return false
	}
	treeOut, err := gitOut(kbRoot, "write-tree")
	if err != nil {
		return false
	}
	return lines[0] == strings.TrimSpace(string(treeOut)) && lines[1] == version.Version
}

// effectiveNoVerifyMode reads no_verify from HEAD and the index; the
// stricter value wins so one commit cannot loosen the key and use it.
func effectiveNoVerifyMode(kbRoot string) (string, error) {
	indexMode, err := readNoVerifyFromGitObject(kbRoot, ":./manifests/pylons.yaml")
	if err != nil {
		return "deny", err
	}
	if _, headErr := gitOut(kbRoot, "rev-parse", "--verify", "--quiet", "HEAD"); headErr != nil {
		return indexMode, nil
	}
	headMode, err := readNoVerifyFromGitObject(kbRoot, "HEAD:./manifests/pylons.yaml")
	if err != nil {
		return "deny", err
	}
	if headMode != "allow" || indexMode != "allow" {
		return "deny", nil
	}
	return "allow", nil
}

func readNoVerifyFromGitObject(kbRoot, spec string) (string, error) {
	out, err := gitOut(kbRoot, "show", spec)
	if err != nil {
		// Absent manifests/pylons.yaml in the ref/index defaults to deny.
		return "deny", nil
	}
	cfg, parseErr := config.ParseBytes(out)
	if parseErr != nil {
		return "deny", parseErr
	}
	return cfg.NoVerifyMode(), nil
}

func gatePrePush(kbRoot string) int {
	if findings, blocked := checkPushObjectInTransit(kbRoot); blocked {
		renderHuman(findings)
		fmt.Fprintln(os.Stderr, "pylon: pushed ref or working tree does not match HEAD; fix before pushing")
		return 1
	}
	fail := false
	if generatesManifest(kbRoot, "vocabulary") && cmdManifestJSON(filepath.Join(kbRoot, "manifests", "vocabulary.json"), rules.BuildVocabularyManifest(), true) != 0 {
		fail = true
	}
	for _, kind := range []string{"rules", "packages"} {
		if !generatesManifest(kbRoot, kind) {
			continue
		}
		path := filepath.Join(kbRoot, "manifests", kind+".json")
		if kind == "rules" {
			if cmdManifestJSON(path, rules.AllRules(), true) != 0 {
				fail = true
			}
		} else if cmdManifestJSON(path, rules.BuildPackagesManifest(kbRoot), true) != 0 {
			fail = true
		}
	}
	if fail {
		fmt.Fprintln(os.Stderr, "pylon: manifests stale with frontmatter; run: bin/pylon manifest rules && bin/pylon manifest packages && bin/pylon manifest vocabulary")
		return 1
	}

	code := lintGate(kbRoot, false)
	if code != 0 {
		if code == 3 {
			fmt.Fprintln(os.Stderr, "pylon: no manifests/pylons.yaml; the KB is broken; fix before pushing")
		} else {
			fmt.Fprintln(os.Stderr, "pylon: corpus lint findings; fix before pushing")
		}
		return 1
	}

	findings := rules.ReviewPostmortem(kbRoot, "", true)
	findings = dropExcluded(findings, loadExclude(kbRoot))
	findings, _, _ = rules.ApplyBaseline(kbRoot, findings)
	if report.HasBlocking(findings) {
		renderHuman(findings)
		fmt.Fprintln(os.Stderr, "pylon: quirk source validation failed; declared code paths missing")
		return 1
	}
	return 0
}

func lintGate(kbRoot string, changedOnly bool) int {
	findings, _, _ := lintCorpus(kbRoot, rules.LintOptions{HasCode: true, ChangedOnly: changedOnly})
	rules.Remediate(findings)
	if err := report.Render(os.Stdout, report.FormatHuman, findings); err != nil {
		return 1
	}
	if report.HasBlocking(findings) {
		return 1
	}
	// Lint exits 3 only through the no-KB-root path, which gate cannot
	// reach; mirror the bash exit contract for broken configs instead.
	for _, f := range findings {
		if f.File == "manifests/pylons.yaml" && f.Grade == report.GradeForced {
			return 3
		}
	}
	return 0
}

// lintCorpus is the one lint entry every gate consumer shares: it runs
// the corpus lint and applies the accepted-debt baseline, so gates and
// the lint command suppress exactly the same findings. Keep lint entry
// points on this helper; a second unbaselined path resurrects accepted
// debt as blocking.
func lintCorpus(kbRoot string, opts rules.LintOptions) ([]report.Finding, int, int) {
	findings := rules.Lint(kbRoot, opts)
	return rules.ApplyBaseline(kbRoot, findings)
}

// loadExclude reads the ledger's exclude globs; a config error leaves
// no filter, which is safe here because the lint stage already turned
// a broken config into a blocking finding before these loops run.
func loadExclude(kbRoot string) []string {
	cfg, err := config.Load(kbRoot)
	if err != nil {
		return nil
	}
	return cfg.Exclude
}

func isExcluded(patterns []string, rel string) bool {
	for _, pat := range patterns {
		if resolve.MatchGlob(pat, rel) {
			return true
		}
	}
	return false
}

// dropExcluded removes findings from documents the ledger excluded;
// the pre-push postmortem pass reviews every quirk in one call, so
// the filter applies to results rather than file selection.
func dropExcluded(findings []report.Finding, patterns []string) []report.Finding {
	if len(patterns) == 0 {
		return findings
	}
	kept := findings[:0]
	for _, f := range findings {
		if !isExcluded(patterns, f.File) {
			kept = append(kept, f)
		}
	}
	return kept
}

func stagedFiles(kbRoot string) []string {
	out, err := gitOut(kbRoot, "diff", "--cached", "--name-only", "--diff-filter=ACMR", "--relative")
	if err != nil && len(out) == 0 {
		return nil
	}
	return splitNonEmptyLines(string(out))
}

func splitNonEmptyLines(s string) []string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func isGitWorkTree(kbRoot string) bool {
	out, err := gitOut(kbRoot, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

func transitFinding(file, msg string) []report.Finding {
	return []report.Finding{{
		RuleID:  "PYLON073",
		Grade:   report.GradeForced,
		File:    file,
		Line:    1,
		Message: msg,
	}}
}

// checkCommitObjectInTransit refuses when staged Markdown bodies,
// manifests/pylons.yaml, or (when generated) packages/ differ from or
// are absent from the git index.
func checkCommitObjectInTransit(kbRoot string) ([]report.Finding, bool) {
	if !isGitWorkTree(kbRoot) {
		return nil, false
	}
	var dirty []string

	var stagedMD []string
	for _, f := range stagedFiles(kbRoot) {
		if strings.HasSuffix(f, ".md") {
			stagedMD = append(stagedMD, f)
		}
	}
	if len(stagedMD) > 0 {
		args := append([]string{"diff", "--name-only", "--relative", "--"}, stagedMD...)
		out, err := gitOut(kbRoot, args...)
		if err != nil {
			return transitFinding(stagedMD[0], fmt.Sprintf("cannot verify index parity for staged markdown: %v", err)), true
		}
		dirty = append(dirty, splitNonEmptyLines(string(out))...)
	}

	cfgRel := "manifests/pylons.yaml"
	out, err := gitOut(kbRoot, "diff", "--name-only", "--relative", "--", cfgRel)
	if err != nil {
		return transitFinding(cfgRel, fmt.Sprintf("cannot verify index parity for %s: %v", cfgRel, err)), true
	}
	dirty = append(dirty, splitNonEmptyLines(string(out))...)
	if _, err := os.Stat(filepath.Join(kbRoot, cfgRel)); err == nil {
		if _, err := gitOut(kbRoot, "ls-files", "--error-unmatch", "--", cfgRel); err != nil {
			dirty = append(dirty, cfgRel)
		}
	}

	if generatesManifest(kbRoot, "packages") {
		out, err := gitOut(kbRoot, "diff", "--name-only", "--relative", "--", "packages/")
		if err != nil {
			return transitFinding("packages/", fmt.Sprintf("cannot verify index parity for packages/: %v", err)), true
		}
		dirty = append(dirty, splitNonEmptyLines(string(out))...)
		if _, err := os.Stat(filepath.Join(kbRoot, "packages")); err == nil {
			out, err := gitOut(kbRoot, "ls-files", "--others", "--exclude-standard", "--", "packages/")
			if err != nil {
				return transitFinding("packages/", fmt.Sprintf("cannot list untracked files in packages/: %v", err)), true
			}
			dirty = append(dirty, splitNonEmptyLines(string(out))...)
		}
	}

	if len(dirty) == 0 {
		return nil, false
	}
	slices.Sort(dirty)
	dirty = slices.Compact(dirty)
	return transitFinding(dirty[0], fmt.Sprintf("unindexed changes in %s; stage them or stash them before committing", strings.Join(dirty, ", "))), true
}

type pushRef struct {
	localRef string
	localSHA string
}

// checkPushObjectInTransit reads git pre-push ref lines from stdin,
// skips delete pushes, and refuses when a pushed ref's tree differs
// from HEAD or the tracked working tree has uncommitted changes.
func checkPushObjectInTransit(kbRoot string) ([]report.Finding, bool) {
	if !isGitWorkTree(kbRoot) {
		return nil, false
	}

	var refInput string
	if stat, err := os.Stdin.Stat(); err == nil && (stat.Mode()&os.ModeCharDevice) == 0 {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			return transitFinding("HEAD", fmt.Sprintf("cannot read pre-push ref lines from stdin: %v", err)), true
		}
		refInput = string(raw)
	}

	var refs []pushRef
	for _, line := range splitNonEmptyLines(refInput) {
		fields := strings.Fields(line)
		if len(fields) != 4 {
			return transitFinding("HEAD", fmt.Sprintf("malformed pre-push ref line %q", line)), true
		}
		localRef, localSHA := fields[0], fields[1]
		if localRef == "(delete)" || strings.Trim(localSHA, "0") == "" {
			continue
		}
		refs = append(refs, pushRef{localRef: localRef, localSHA: localSHA})
	}

	if len(refs) > 0 {
		headOut, err := gitOut(kbRoot, "rev-parse", "--verify", "HEAD^{tree}")
		if err != nil {
			return transitFinding("HEAD", fmt.Sprintf("cannot resolve HEAD tree: %v", err)), true
		}
		headTree := strings.TrimSpace(string(headOut))
		for _, r := range refs {
			localTreeOut, err := gitOut(kbRoot, "rev-parse", "--verify", r.localSHA+"^{tree}")
			if err != nil {
				return transitFinding("HEAD", fmt.Sprintf("cannot resolve pushed ref %s tree (%s): %v", r.localRef, r.localSHA, err)), true
			}
			if strings.TrimSpace(string(localTreeOut)) != headTree {
				return transitFinding("HEAD", fmt.Sprintf("pushed ref %s tree differs from HEAD; push from its own checked-out worktree", r.localRef)), true
			}
		}
	}

	statusOut, err := gitOut(kbRoot, "status", "--porcelain=v1", "-z", "--untracked-files=no")
	if err != nil {
		return transitFinding("HEAD", fmt.Sprintf("cannot inspect tracked working tree: %v", err)), true
	}
	if changed := parsePorcelainZPaths(string(statusOut)); len(changed) > 0 {
		return transitFinding(changed[0], fmt.Sprintf("tracked tree has uncommitted changes (%s); commit or stash them before pushing", strings.Join(changed, ", "))), true
	}
	return nil, false
}

func parsePorcelainZPaths(out string) []string {
	entries := strings.Split(out, "\x00")
	var changed []string
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) <= 3 {
			continue
		}
		changed = append(changed, e[3:])
		if e[0] == 'R' || e[0] == 'C' || e[1] == 'R' || e[1] == 'C' {
			i++
		}
	}
	slices.Sort(changed)
	return slices.Compact(changed)
}

func renderHuman(findings []report.Finding) {
	rules.Remediate(findings)
	_ = report.Render(os.Stdout, report.FormatHuman, findings)
}

// gitOut runs one git command in the KB root and returns stdout.
func gitOut(kbRoot string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", kbRoot}, args...)...)
	return cmd.Output()
}
