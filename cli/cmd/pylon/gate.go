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
	"github.com/estebanforge/pylons/cli/internal/install"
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

	res := rules.Evaluate(kbRoot, rules.CheckRequest{
		Scope:             rules.ScopeStagedIndex,
		Lint:              rules.LintOptions{HasCode: true, ChangedOnly: true},
		IncludePlanReview: true,
		IncludePostmortem: true,
		IncludeHistory:    true,
		TargetFiles:       stagedFiles(kbRoot),
	})
	if hasBrokenConfigFinding(res.Findings) {
		fmt.Fprintln(os.Stderr, "pylon: no manifests/pylons.yaml; skipping lint gate")
	} else {
		if err := report.Render(os.Stdout, report.FormatHuman, res.Findings); err != nil {
			return 1
		}
		if res.ExitCode != 0 {
			fmt.Fprintln(os.Stderr, "pylon: gate findings on staged docs; fix before committing")
			return 1
		}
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

	res := rules.Evaluate(kbRoot, rules.CheckRequest{
		Scope:             rules.ScopeCorpus,
		Lint:              rules.LintOptions{HasCode: true},
		IncludePostmortem: true,
	})
	if err := report.Render(os.Stdout, report.FormatHuman, res.Findings); err != nil {
		return 1
	}
	if hasBrokenConfigFinding(res.Findings) {
		fmt.Fprintln(os.Stderr, "pylon: no manifests/pylons.yaml; the KB is broken; fix before pushing")
		return 1
	}
	if res.ExitCode != 0 {
		fmt.Fprintln(os.Stderr, "pylon: corpus gate findings; fix before pushing")
		return 1
	}
	// The advisory ratchet rides pre-push once a budget exists: new
	// advisories block, accepted debt stays frozen in ratchet.json.
	if _, err := os.Stat(filepath.Join(kbRoot, "manifests", "ratchet.json")); err == nil {
		rFindings, err := rules.RunRatchet(kbRoot, rules.RatchetOptions{})
		if err != nil {
			fmt.Fprintf(os.Stderr, "pylon: ratchet: %v\n", err)
			return 1
		}
		for _, f := range rFindings {
			if f.Grade == report.GradeForced {
				fmt.Fprintf(os.Stderr, "pylon: %s: %s\n", f.File, f.Message)
				fmt.Fprintln(os.Stderr, "pylon: ratchet regression; fix the new advisories or re-baseline with review ratchet --update")
				return 1
			}
		}
	}
	return 0
}

func hasBrokenConfigFinding(findings []report.Finding) bool {
	for _, f := range findings {
		if f.File == "manifests/pylons.yaml" && f.Grade == report.GradeForced {
			return true
		}
	}
	return false
}

// lintCorpus is the one lint entry every gate consumer shares: it runs
// the corpus lint, applies the accepted-debt baseline, and remediates
// through rules.Evaluate.
func lintCorpus(kbRoot string, opts rules.LintOptions) ([]report.Finding, int, int) {
	scope := rules.ScopeCorpus
	if opts.ChangedOnly {
		scope = rules.ScopeStagedIndex
	}
	res := rules.Evaluate(kbRoot, rules.CheckRequest{Scope: scope, Lint: opts})
	return res.Findings, res.Accepted, res.Stale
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

// gateCodePreCommit runs inside a mapped code repository: it turns the
// staged paths into check targets and runs the ledger's collision,
// protected-glob, and ripple checks over them. The pylons.root pointer
// carries the ledger; no pointer warns and passes, a pointer without a
// binary fails closed.
func gateCodePreCommit(project string) int {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pylon: code gate: %v\n", err)
		return 2
	}
	rootBytes, rootErr := resolve.GitRun(cwd, nil, "config", "--local", "--get", "pylons.root")
	pointer := strings.TrimSpace(string(rootBytes))
	if rootErr != nil || pointer == "" {
		fmt.Fprintln(os.Stderr, "pylon: code gate: no pylons.root pointer in this repository; nothing to check (wire it with pylon install --project <alias> from the ledger)")
		return 0
	}
	ledger := filepath.Clean(pointer)
	if !install.BinaryPresent(ledger) {
		fmt.Fprintf(os.Stderr, "pylon: code gate cannot run: %s missing (repair the ledger install, or drop the wiring: git config --local --unset pylons.root)\n", filepath.Join(ledger, "bin", "pylon"))
		return 2
	}
	cfg, err := config.Load(ledger)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pylon: code gate cannot run: invalid manifests/pylons.yaml in %s: %v\n", ledger, err)
		return 2
	}
	out, err := resolve.GitRun(cwd, nil, "diff", "--cached", "--name-only", "--no-renames", "-z")
	if err != nil {
		fmt.Fprintf(os.Stderr, "pylon: code gate: staged paths: %v\n", err)
		return 2
	}
	// Hook environment leaks: GIT_INDEX_FILE and friends point at the
	// code repo. The staged diff above needs them; every ledger-side
	// git call below must not.
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		if err := os.Unsetenv(key); err != nil {
			fmt.Fprintf(os.Stderr, "pylon: code gate: %v\n", err)
			return 2
		}
	}
	if project != "" {
		if _, ok := cfg.Projects[project]; !ok {
			fmt.Fprintf(os.Stderr, "pylon: code gate: project %q is not in the ledger's manifests/pylons.yaml; targets would silently match nothing\n", project)
			return 2
		}
	}
	var targets []string
	var unattributed []string
	for _, p := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		if p == "" {
			continue
		}
		if project != "" {
			targets = append(targets, "repo://"+project+"/"+filepath.ToSlash(p))
			continue
		}
		abs := filepath.Join(cwd, p)
		targets = append(targets, abs)
		if rules.TargetProject(cfg, ledger, abs) == "" {
			unattributed = append(unattributed, p)
		}
	}
	if len(targets) == 0 {
		return 0
	}
	for _, p := range unattributed {
		fmt.Fprintf(os.Stderr, "pylon: code gate: %s maps to no project in the ledger; plan and protected checks cannot attribute it\n", p)
	}
	findings, err := rules.CheckFor(ledger, "", targets)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pylon: code gate: %v\n", err)
		return 2
	}
	renderHuman(findings)
	if report.HasBlocking(findings) {
		return 1
	}
	return 0
}
