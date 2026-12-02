// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/report"
	"github.com/estebanforge/pylons/cli/internal/resolve"
)

var (
	// Branch grammar matches ParseURI: no slashes in branch names.
	branchMentionRe = regexp.MustCompile(`repo://([a-zA-Z0-9._-]+)@([a-zA-Z0-9._-]+)/`)
	quirkGuards     = map[string]bool{
		"lint-rule":     true,
		"convention":    true,
		"test":          true,
		"accepted-risk": true,
	}
)

func scanPlanAndQuirkRules(kbRoot string, docs []corpusDoc, cfg config.Config, opts LintOptions) []report.Finding {
	var out []report.Finding
	for _, d := range docs {
		if strings.Contains(d.rel, "/archive/") {
			continue
		}
		if opts.HasCode {
			out = append(out, checkStaleBranchMentions(kbRoot, d, cfg)...)
		}

		var pf resolve.PlanFrontMatter
		if resolve.ParsePlanFrontMatter(d.content, &pf) && pf.Type == "plan" {
			out = append(out, checkPlanEvidenceAndFalsifiers(kbRoot, d.rel, pf, cfg, opts)...)
			out = append(out, checkSlicePlan(pf, d.rel)...)
			out = append(out, checkScenarioCoverage(pf, d.rel)...)
		} else if strings.HasPrefix(d.content, "---\n") {
			// A plan doc whose plan frontmatter cannot parse must
			// fail loudly: silently dropping it would skip every
			// plan rule, collision check, and ripple.
			var probe resolve.DocMeta
			if resolve.ParseDocMeta(d.content, &probe) && probe.Type == "plan" {
				out = append(out, errFinding("PYLON001", d.rel, 1, "plan frontmatter cannot parse; plan rules, collisions, and ripple are skipped for this document"))
			}
		}

		var pkg resolve.PackageFrontMatter
		if resolve.ParsePackageFrontMatter(d.content, &pkg) && pkg.Type == "package" {
			out = append(out, checkPackageExtended(kbRoot, d.rel, pkg, cfg, opts)...)
		}

		if strings.HasPrefix(d.rel, "quirks/") {
			out = append(out, checkQuirkRules(d, opts.HeadTS)...)
			out = append(out, checkQuirkGuardPointer(kbRoot, d, cfg, opts)...)
		}
		if d.meta.Type == "convention" || strings.HasPrefix(d.rel, "conventions/") {
			out = append(out, checkConventionEnforcedBy(kbRoot, d, cfg, opts)...)
		}
	}
	return out
}

func checkPlanEvidenceAndFalsifiers(kbRoot, rel string, pf resolve.PlanFrontMatter, cfg config.Config, opts LintOptions) []report.Finding {
	var out []report.Finding
	if pf.Status == "accepted" && len(pf.Ticket) == 0 {
		out = append(out, errFinding("PYLON016", rel, 1, "accepted plan must cite at least one ticket: entry"))
	}

	// Validate assumptions: grammar across all contract entries regardless of status.
	for _, entry := range pf.Contract.Stable {
		out = append(out, checkContractAssumptionsGrammar(rel, entry)...)
	}
	for _, raw := range append(append([]any{}, pf.Contract.Editing...), pf.Contract.Unstable...) {
		if m, ok := raw.(map[string]any); ok {
			out = append(out, checkContractAssumptionsGrammar(rel, m)...)
		}
	}

	if pf.Status == "accepted" || pf.Status == "in-progress" {
		for _, entry := range pf.Contract.Stable {
			wrongIf, _ := entry["wrong_if"].(string)
			if strings.TrimSpace(wrongIf) == "" {
				id, _ := entry["id"].(string)
				out = append(out, errFinding("PYLON014", rel, 1, "contract.stable entry "+id+" missing wrong_if: falsifier"))
			}
			// external: true declares a text-only contract; the vocabulary
			// promises it skips code checks, matching PYLON003 resolution.
			externalOnly, _ := entry["external"].(bool)
			if provableContractKind(entry) && !hasProofPointer(entry) && !externalOnly {
				id, _ := entry["id"].(string)
				out = append(out, advFinding("PYLON040", rel, "contract.stable entry "+id+" carries no verified_by: or falsified_by: proof pointer"))
			}
			if items, ok := parseAssumptionsList(entry["assumptions"]); ok && len(items) > 0 && !hasProofPointer(entry) {
				id, _ := entry["id"].(string)
				out = append(out, advFinding("PYLON081", rel, "contract.stable entry "+id+" declares assumptions: without a verified_by: or falsified_by: proof pointer"))
			}
			if opts.HasCode {
				for _, field := range []string{"verified_by", "falsified_by"} {
					if ref, _ := entry[field].(string); strings.TrimSpace(ref) != "" {
						id, _ := entry["id"].(string)
						// A repo:// test ref names its own project; a bare
						// file::symbol falls back to the contract's project.
						targetID := id
						if u, ok := resolve.ParseURI(ref); ok && u.Scheme == "repo" {
							targetID = ref
						}
						_, projRoot, _, baseRef, _ := resolveProjectTarget(kbRoot, targetID, pf.Components, cfg)
						if projRoot != "" {
							reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{Ref: baseRef})
							// A fragment-less pointer names a file; a ::symbol
							// pointer names a symbol; formal suffixes override.
							kind := resolve.KindFile
							if strings.Contains(ref, "::") {
								kind = resolve.KindSymbol
							}
							if fk, isFormal := formalProofKind(ref); isFormal {
								kind = fk
							}
							if v := reg.Resolve(projRoot, kind, ref); !v.Resolved {
								out = append(out, errFinding("PYLON035", rel, 1, field+" target did not resolve: "+ref))
							}
						}
					}
				}
			}
		}

		if opts.HasCode {
			for _, list := range [][]any{pf.Contract.Editing, pf.Contract.Unstable} {
				for _, raw := range list {
					g, ok := extractGlobString(raw)
					if !ok {
						continue
					}
					_, projRoot, _, baseRef, _ := resolveProjectTarget(kbRoot, g, pf.Components, cfg)
					if projRoot != "" {
						reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{Ref: baseRef})
						if v := reg.Resolve(projRoot, resolve.KindGlob, g); !v.Resolved {
							out = append(out, errFinding("PYLON032", rel, 1, "inert contract glob matches zero files: "+g))
						}
					}
				}
			}
		}
	}

	if pf.Status == "in-progress" && !pf.Artifact.NonEmpty() {
		slug := strings.TrimSuffix(filepath.Base(rel), ".md")
		if !hasMatchingBranch(kbRoot, slug, pf.Components, cfg) {
			out = append(out, report.Finding{
				RuleID:   "PYLON027",
				Severity: report.SeverityAdvisory,
				Grade:    report.GradeAdvisory,
				File:     rel,
				Line:     1,
				Message:  "in-progress plan has no artifact: and no matching branch in registered projects",
			})
		}
	}
	return out
}

// provableKinds are the contract kinds whose proof is a test in the
// mapped repo; language-prefixed external kinds (go-symbol, ts-export)
// count by their suffix after the last dash, so two-dash kinds split
// correctly.
var provableKinds = map[string]bool{
	"symbol": true, "route": true, "cli": true, "event": true, "schema": true,
	// Built-in extension kinds: ts-export, js-export, rust-item.
	"export": true, "item": true,
}

// provableContractKind reports whether the entry's kind belongs to the
// provable set, ignoring a language-extension prefix.
func provableContractKind(entry map[string]any) bool {
	kind, _ := entry["kind"].(string)
	if dash := strings.LastIndex(kind, "-"); dash >= 0 {
		return provableKinds[kind[dash+1:]]
	}
	return provableKinds[kind]
}

// hasProofPointer reports whether the entry names a proving or
// falsifying test. Resolution of the pointer itself is PYLON035.
func hasProofPointer(entry map[string]any) bool {
	for _, field := range []string{"verified_by", "falsified_by"} {
		if ref, _ := entry[field].(string); strings.TrimSpace(ref) != "" {
			return true
		}
	}
	return false
}

func checkContractAssumptionsGrammar(rel string, entry map[string]any) []report.Finding {
	raw, exists := entry["assumptions"]
	if !exists || raw == nil {
		return nil
	}
	id, _ := entry["id"].(string)
	items, ok := parseAssumptionsList(raw)
	if !ok {
		return []report.Finding{errFinding("PYLON080", rel, 1, "contract "+id+" assumptions: must be a list of non-empty ref or prose strings")}
	}
	var out []report.Finding
	for _, item := range items {
		if !validAssumptionItem(item) {
			out = append(out, errFinding("PYLON080", rel, 1, fmt.Sprintf("contract %s assumptions: entry %q must be a valid repo://, path::symbol, pylon:// ref or non-empty prose", id, item)))
		}
	}
	return out
}

func parseAssumptionsList(raw any) ([]string, bool) {
	if raw == nil {
		return nil, false
	}
	seq, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(seq))
	for _, item := range seq {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func validAssumptionItem(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, "repo://") || strings.HasPrefix(trimmed, "pylon://") {
		refPart, sym, hasSym := strings.Cut(trimmed, "::")
		if hasSym && strings.TrimSpace(sym) == "" {
			return false
		}
		_, ok := resolve.ParseURI(refPart)
		return ok
	}
	if strings.Contains(trimmed, "::") && !strings.ContainsAny(trimmed, " \t") {
		filePart, symPart, _ := strings.Cut(trimmed, "::")
		if strings.ContainsAny(filePart, "/.") {
			return strings.TrimSpace(filePart) != "" && strings.TrimSpace(symPart) != ""
		}
	}
	return true
}

func checkPackageExtended(kbRoot, rel string, pkg resolve.PackageFrontMatter, cfg config.Config, opts LintOptions) []report.Finding {
	if !opts.HasCode {
		return nil
	}
	var out []report.Finding
	extDir := filepath.Join(kbRoot, "extensions")
	for _, entry := range pkg.Exposes {
		if !isBoolTrue(entry["pending"]) {
			continue
		}
		kindStr, _ := entry["kind"].(string)
		idStr, _ := entry["id"].(string)
		_, projRoot, exts, baseRef, _ := resolveProjectTarget(kbRoot, idStr, []string{pkg.Package}, cfg)
		if projRoot == "" {
			continue
		}
		if pkg.Ref != "" {
			baseRef = pkg.Ref
		}
		reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{
			Extensions:    exts,
			ExtDir:        extDir,
			Ref:           baseRef,
			AllowExternal: opts.AllowExternal,
		})
		if v := reg.Resolve(projRoot, resolve.Kind(kindStr), idStr); v.Resolved {
			out = append(out, report.Finding{
				RuleID:   "PYLON024",
				Severity: report.SeverityAdvisory,
				Grade:    report.GradeAdvisory,
				File:     rel,
				Line:     1,
				Message:  "pending exposes entry already resolves in code; remove pending: true (" + idStr + ")",
			})
		}
	}
	return out
}

func checkQuirkRules(d corpusDoc, headTS int64) []report.Finding {
	// Zone entry guides live in quirks/ as references, not as quirks;
	// the 30-day guard clock would only age them into noise.
	switch filepath.Base(d.rel) {
	case "AGENTS.md", "README.md":
		return nil
	}
	var out []report.Finding
	guard := strings.TrimSpace(d.meta.Guard)
	if guard != "" && !quirkGuards[guard] {
		out = append(out, errFinding("PYLON028", d.rel, 1, "invalid quirk guard: "+guard+" (use lint-rule|convention|test|accepted-risk)"))
	} else if guard == "" && (d.meta.Status == "" || d.meta.Status == "active") {
		if created, err := time.Parse("2006-01-02", strings.TrimSpace(d.meta.Created)); err == nil {
			if headTS != 0 && headTS-created.Unix() > 30*24*3600 {
				out = append(out, report.Finding{
					RuleID:   "PYLON028",
					Severity: report.SeverityAdvisory,
					Grade:    report.GradeAdvisory,
					File:     d.rel,
					Line:     1,
					Message:  fmt.Sprintf("active quirk created %s has no guard: after 30 days", d.meta.Created),
				})
			}
		}
	}

	var qm struct {
		Contracts []map[string]any `yaml:"contracts"`
	}
	if parseYAMLFrontMatter(d.content, &qm) {
		for _, c := range qm.Contracts {
			k, _ := c["kind"].(string)
			id, _ := c["id"].(string)
			if strings.TrimSpace(k) == "" || strings.TrimSpace(id) == "" {
				out = append(out, errFinding("PYLON036", d.rel, 1, "quirk contracts: entry requires non-empty kind and id"))
			}
		}
	}
	return out
}

// checkerFlags lists shipped `pylon check` flags that enforce a
// convention on their own; PYLON077 accepts an artifact naming one.
// Engine-internal on purpose: it is the enforcement grammar of the CLI,
// not ledger frontmatter vocabulary, so it stays out of vocabulary.json.
var checkerFlags = []string{"--stop-block"}

// namesCheckerFlag reports whether the artifact names a checker flag
// from the closed set above in an evidence shape: the whole trimmed
// artifact is the flag, or the flag directly follows a `check` token
// (the invocation). Bare mentions in prose do not count, so "we
// considered --stop-block but chose review" stays unevidenced.
func namesCheckerFlag(artifact string) bool {
	a := strings.TrimSpace(artifact)
	for _, f := range checkerFlags {
		if a == f {
			return true
		}
	}
	tokens := strings.FieldsFunc(a, func(r rune) bool {
		return unicode.IsSpace(r) || r == ';' || r == ',' || r == '.' || r == ':' || r == '(' || r == ')'
	})
	for i, t := range tokens {
		if i > 0 && tokens[i-1] == "check" {
			for _, f := range checkerFlags {
				if t == f {
					return true
				}
			}
		}
	}
	return false
}

func checkConventionEnforcedBy(kbRoot string, d corpusDoc, cfg config.Config, opts LintOptions) []report.Finding {
	switch filepath.Base(d.rel) {
	case "AGENTS.md", "README.md":
		return nil
	}
	if d.meta.Status != "enforced" {
		return nil
	}
	var cm struct {
		EnforcedBy []string `yaml:"enforced_by"`
		Artifact   string   `yaml:"artifact"`
	}
	parseYAMLFrontMatter(d.content, &cm)

	var pointers []string
	for _, raw := range cm.EnforcedBy {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			pointers = append(pointers, trimmed)
		}
	}
	if len(pointers) == 0 {
		// An artifact naming a shipped catalog rule or checker flag is
		// enforcement the engine itself carries; it needs no source pointer.
		a := strings.TrimSpace(cm.Artifact)
		if _, ok := Catalog[a]; ok || namesCheckerFlag(a) {
			return nil
		}
		return []report.Finding{errFinding("PYLON077", d.rel, 1, "convention with status: enforced requires at least one enforced_by: repo:// URI")}
	}

	var out []report.Finding
	extDir := filepath.Join(kbRoot, "extensions")
	for _, p := range pointers {
		u, ok := resolve.ParseURI(p)
		if !ok || u.Scheme != "repo" {
			out = append(out, errFinding("PYLON077", d.rel, 1, "convention enforced_by: entry must be a repo:// URI: "+p))
			continue
		}
		if !opts.HasCode {
			continue
		}
		_, projRoot, exts, baseRef, reason := resolveProjectTarget(kbRoot, p, nil, cfg)
		if reason != "" || projRoot == "" {
			if reason == "" {
				reason = "no matching project root"
			}
			out = append(out, errFinding("PYLON077", d.rel, 1, "unresolvable enforced_by: "+p+" ("+reason+")"))
			continue
		}
		reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{
			Extensions:    exts,
			ExtDir:        extDir,
			Ref:           baseRef,
			AllowExternal: opts.AllowExternal,
		})
		if v := reg.Resolve(projRoot, resolve.KindFile, p); !v.Resolved {
			out = append(out, errFinding("PYLON077", d.rel, 1, "unresolved enforced_by: file pointer "+p+" ("+v.Detail+")"))
		}
	}
	return out
}

func checkQuirkGuardPointer(kbRoot string, d corpusDoc, cfg config.Config, opts LintOptions) []report.Finding {
	switch filepath.Base(d.rel) {
	case "AGENTS.md", "README.md":
		return nil
	}
	if d.meta.Status != "" && d.meta.Status != "active" {
		return nil
	}
	created, err := time.Parse("2006-01-02", strings.TrimSpace(d.meta.Created))
	if err != nil || opts.HeadTS == 0 || opts.HeadTS-created.Unix() <= 30*24*3600 {
		return nil
	}
	guard := strings.TrimSpace(d.meta.Guard)
	if guard == "" || guard == "accepted-risk" || !quirkGuards[guard] {
		return nil
	}

	var qg struct {
		Guardrail  string   `yaml:"guardrail"`
		VerifiedBy string   `yaml:"verified_by"`
		Links      []string `yaml:"links"`
	}
	parseYAMLFrontMatter(d.content, &qg)

	switch guard {
	case "test", "lint-rule":
		ptr := strings.TrimSpace(qg.VerifiedBy)
		if ptr == "" {
			ptr = strings.TrimSpace(qg.Guardrail)
		}
		if ptr == "" {
			return []report.Finding{errFinding("PYLON078", d.rel, 1, "active quirk with guard: "+guard+" requires a non-empty guardrail: or verified_by: pointer after 30 days")}
		}
		if !opts.HasCode {
			return nil
		}
		_, projRoot, exts, baseRef, reason := resolveProjectTarget(kbRoot, ptr, nil, cfg)
		if reason != "" || projRoot == "" {
			if reason == "" {
				reason = "no matching project root"
			}
			return []report.Finding{errFinding("PYLON078", d.rel, 1, "unresolvable quirk "+guard+" pointer "+ptr+" ("+reason+")")}
		}
		reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{
			Extensions:    exts,
			ExtDir:        filepath.Join(kbRoot, "extensions"),
			Ref:           baseRef,
			AllowExternal: opts.AllowExternal,
		})
		kind := resolve.KindFile
		if strings.Contains(ptr, "::") {
			kind = resolve.KindSymbol
		}
		if v := reg.Resolve(projRoot, kind, ptr); !v.Resolved {
			return []report.Finding{errFinding("PYLON078", d.rel, 1, "unresolved quirk "+guard+" pointer "+ptr+" ("+v.Detail+")")}
		}
	case "convention":
		var targets []string
		for _, raw := range qg.Links {
			t := strings.TrimSpace(raw)
			if strings.HasPrefix(t, "pylon://conventions/") {
				targets = append(targets, t)
			}
		}
		if g := strings.TrimSpace(qg.Guardrail); strings.HasPrefix(g, "pylon://conventions/") {
			targets = append(targets, g)
		}
		if len(targets) == 0 {
			return []report.Finding{errFinding("PYLON078", d.rel, 1, "active quirk with guard: convention requires a pylon://conventions/ target in links: or guardrail: after 30 days")}
		}
		var out []report.Finding
		for _, target := range targets {
			u, ok := resolve.ParseURI(target)
			if !ok || u.Scheme != "pylon" {
				out = append(out, errFinding("PYLON078", d.rel, 1, "invalid convention URI: "+target))
				continue
			}
			relPath := filepath.Clean(strings.TrimPrefix(u.Path, "/"))
			if strings.HasPrefix(relPath, "..") || filepath.IsAbs(relPath) {
				out = append(out, errFinding("PYLON078", d.rel, 1, "invalid convention URI path: "+target))
				continue
			}
			if _, statErr := os.Stat(filepath.Join(kbRoot, relPath)); statErr != nil {
				out = append(out, errFinding("PYLON078", d.rel, 1, "unresolved quirk convention target: "+target))
			}
		}
		return out
	}
	return nil
}

func checkStaleBranchMentions(kbRoot string, d corpusDoc, cfg config.Config) []report.Finding {
	var out []report.Finding
	for _, m := range branchMentionRe.FindAllStringSubmatch(d.content, -1) {
		alias, branch := m[1], m[2]
		projRoot := cfg.ProjectPath(kbRoot, alias)
		if projRoot == "" {
			continue
		}
		_, err := resolve.GitRun(projRoot, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
		if err != nil {
			out = append(out, report.Finding{
				RuleID:   "PYLON037",
				Severity: report.SeverityAdvisory,
				Grade:    report.GradeAdvisory,
				File:     d.rel,
				Line:     1,
				Message:  fmt.Sprintf("branch %s in repo://%s@%s not found locally", branch, alias, branch),
			})
		}
	}
	return out
}

func hasMatchingBranch(kbRoot, slug string, components []string, cfg config.Config) bool {
	for _, c := range components {
		projRoot := cfg.ProjectPath(kbRoot, c)
		if projRoot == "" {
			continue
		}
		out, err := resolve.GitRun(projRoot, nil, "branch", "--list", "*"+slug+"*")
		if err == nil && strings.TrimSpace(string(out)) != "" {
			return true
		}
	}
	return false
}
