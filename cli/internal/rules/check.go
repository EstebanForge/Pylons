// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/report"
	"github.com/estebanforge/pylons/cli/internal/resolve"
)

type normalizedTarget struct {
	alias string
	path  string
}

// Check intersects target paths against active plans and package protected globs.
func Check(kbRoot string, targets []string) []report.Finding {
	findings, _ := CheckFor(kbRoot, "", targets)
	return findings
}

// CheckFor is Check with planArg held as the caller's own plan: the contract.editing and contract.unstable sets of that plan are its declared work and do not stop the caller. Every other plan, every protected glob, and every ripple still reports.
func CheckFor(kbRoot, planArg string, targets []string) ([]report.Finding, error) {
	kbRoot = resolve.EvalRoot(kbRoot)
	ownPlan, err := ownPlanPath(kbRoot, planArg)
	if err != nil {
		return nil, err
	}
	cfg, cfgErr := config.Load(kbRoot)
	var findings []report.Finding
	if cfgErr != nil {
		findings = append(findings, errFinding("PYLON001", "manifests/pylons.yaml", 1, "invalid manifests/pylons.yaml: "+cfgErr.Error()))
	}
	normTargets := make([]normalizedTarget, 0, len(targets))
	for _, t := range targets {
		normTargets = append(normTargets, normalizeCheckTarget(kbRoot, t, cfg))
	}

	_ = filepath.WalkDir(kbRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if isRootSkippedDir(kbRoot, p) || strings.HasPrefix(d.Name(), "_") || isNestedLedgerDir(kbRoot, p) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(d.Name()) != ".md" {
			return nil
		}
		rel, err := filepath.Rel(kbRoot, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if strings.Contains(rel, "/archive/") || strings.HasPrefix(rel, "templates/") {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		content := string(data)

		var pf resolve.PlanFrontMatter
		pfParsed := resolve.ParsePlanFrontMatter(content, &pf) && pf.Type == "plan"
		if pfParsed {
			if pf.Status != "accepted" && pf.Status != "in-progress" {
				pfParsed = false
			}
		} else if strings.HasPrefix(content, "---\n") {
			// A plan doc whose plan frontmatter cannot parse must
			// fail loudly: silently dropping it would skip the
			// collision walk and ripple for this document.
			var probe resolve.DocMeta
			if resolve.ParseDocMeta(content, &probe) && probe.Type == "plan" {
				findings = append(findings, errFinding("PYLON001", rel, 1, "plan frontmatter cannot parse; collisions and ripple are skipped for this document"))
			}
		}
		if pfParsed && rel != ownPlan {
			for _, nt := range normTargets {
				for _, raw := range pf.Contract.Editing {
					if gs, ok := extractGlobString(raw); ok && globMatchesTarget(gs, nt, pf.Components) {
						findings = append(findings, report.Finding{
							RuleID:   "PYLON-CHECK-EDITING",
							Severity: report.SeverityError,
							Grade:    report.GradeForced,
							File:     rel,
							Message:  "target " + nt.path + " collides with active contract.editing glob " + gs,
						})
					}
				}
				for _, raw := range pf.Contract.Unstable {
					if gs, ok := extractGlobString(raw); ok && globMatchesTarget(gs, nt, pf.Components) {
						findings = append(findings, report.Finding{
							RuleID:   "PYLON-CHECK-UNSTABLE",
							Severity: report.SeverityError,
							Grade:    report.GradeForced,
							File:     rel,
							Message:  "target " + nt.path + " touches unstable glob " + gs,
						})
					}
				}
			}
		}

		var pkg resolve.PackageFrontMatter
		if resolve.ParsePackageFrontMatter(content, &pkg) && pkg.Type == "package" {
			// The alias filter exists only when the doc declares which
			// aliases it speaks for; a components-less package covers
			// every alias its globs match.
			var comps []string
			if len(pkg.Components) > 0 {
				comps = pkg.Components
				if pkg.Package != "" && !slices.Contains(comps, pkg.Package) {
					comps = append([]string{pkg.Package}, comps...)
				}
			}
			for _, raw := range pkg.Protected {
				m, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				glob, _ := m["glob"].(string)
				owner, _ := m["owner"].(string)
				reason, _ := m["reason"].(string)
				if glob == "" || owner == "" {
					continue
				}
				for _, nt := range normTargets {
					if globMatchesTarget(glob, nt, comps) {
						sev := report.SeverityError
						grade := report.GradeForced
						if ProtectedOwnerSeverity(owner) == "advisory" {
							sev = report.SeverityAdvisory
							grade = report.GradeAdvisory
						}
						findings = append(findings, report.Finding{
							RuleID:   "PYLON029",
							Severity: sev,
							Grade:    grade,
							File:     rel,
							Message:  "target " + nt.path + " is protected (" + owner + "): " + reason,
						})
					}
				}
			}
		}
		return nil
	})
	findings = append(findings, rippleFindings(kbRoot, cfg, normTargets)...)
	return findings, nil
}

// ownPlanPath validates a --plan argument and returns it relative to the ledger root, the form the collision walk compares.
func ownPlanPath(kbRoot, planArg string) (string, error) {
	if planArg == "" {
		return "", nil
	}
	abs := planArg
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(kbRoot, planArg)
	}
	content, err := readManifest(abs)
	if err != nil {
		return "", fmt.Errorf("%s: no such document under the ledger root", planArg)
	}
	rel, err := filepath.Rel(kbRoot, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s: outside the ledger root", planArg)
	}
	rel = filepath.ToSlash(rel)
	var pf resolve.PlanFrontMatter
	if !resolve.ParsePlanFrontMatter(content, &pf) || pf.Type != "plan" {
		return "", fmt.Errorf("%s: not a plan document", rel)
	}
	if pf.Status != "accepted" && pf.Status != "in-progress" {
		return "", fmt.Errorf("%s: not an active plan (status %s)", rel, pf.Status)
	}
	return rel, nil
}

func normalizeCheckTarget(kbRoot, raw string, cfg config.Config) normalizedTarget {
	if u, ok := resolve.ParseURI(raw); ok && u.Scheme == "repo" {
		return normalizedTarget{alias: u.Alias, path: filepath.ToSlash(filepath.Clean(u.Path))}
	}
	// A relative KB root must still match absolute targets: make the
	// root absolute before comparing paths. Plain relative targets
	// stay ledger-relative by design; only repo:// and absolute
	// targets carry project attribution.
	if !filepath.IsAbs(kbRoot) {
		if abs, err := filepath.Abs(kbRoot); err == nil {
			kbRoot = abs
		}
	}
	if filepath.IsAbs(raw) {
		if alias, rel := attributeToProject(kbRoot, raw, cfg); alias != "" {
			return normalizedTarget{alias: alias, path: rel}
		}
	}
	// A relative target attributes through the caller's working directory
	// when that directory sits inside a registered project: the natural
	// reading of `pylon check src/x.go` inside a checkout is that checkout.
	// Without this, bare contract.editing globs such as `src/**` scope to
	// no component and fire across every project.
	if wd, err := os.Getwd(); err == nil {
		if alias, rel := attributeToProject(kbRoot, filepath.Join(wd, raw), cfg); alias != "" {
			return normalizedTarget{alias: alias, path: rel}
		}
	}
	clean := filepath.ToSlash(filepath.Clean(strings.TrimPrefix(raw, "/")))
	return normalizedTarget{path: clean}
}

// attributeToProject maps one absolute path onto the project alias
// whose checkout contains it (deepest root wins, alias breaks ties so
// nested-checkout attribution never flips run to run). Both sides
// resolve through symlinks: a checkout registered via a symlinked path
// and a query through the realpath name one directory.
// ResolveExisting keeps not-yet-written files inside the match: a guard
// must fire on the file an agent is about to create. No lexical Clean
// before resolution: Clean collapses .. through a symlink and
// misattributes paths the OS resolves elsewhere. An empty alias means
// no project maps the path.
func attributeToProject(kbRoot, raw string, cfg config.Config) (string, string) {
	if !filepath.IsAbs(kbRoot) {
		if abs, err := filepath.Abs(kbRoot); err == nil {
			kbRoot = abs
		}
	}
	absTarget := resolve.ResolveExisting(raw)
	type match struct {
		alias string
		rel   string
	}
	var matches []match
	for _, alias := range slices.Sorted(maps.Keys(cfg.Projects)) {
		projPath := resolve.EvalRoot(cfg.ProjectPath(kbRoot, alias))
		if projPath == "" {
			continue
		}
		if rel, err := filepath.Rel(projPath, absTarget); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			matches = append(matches, match{alias: alias, rel: filepath.ToSlash(rel)})
		}
	}
	if len(matches) == 0 {
		return "", ""
	}
	best := matches[0]
	for _, m := range matches[1:] {
		if len(m.rel) < len(best.rel) || (len(m.rel) == len(best.rel) && m.alias < best.alias) {
			best = m
		}
	}
	return best.alias, best.rel
}

func extractGlobString(raw any) (string, bool) {
	switch v := raw.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return "", false
		}
		return v, true
	case map[string]any:
		id, _ := v["id"].(string)
		if strings.TrimSpace(id) == "" {
			return "", false
		}
		return id, true
	default:
		return "", false
	}
}

func globMatchesTarget(pattern string, nt normalizedTarget, components []string) bool {
	if u, ok := resolve.ParseURI(pattern); ok && u.Scheme == "repo" {
		if nt.alias != "" && nt.alias != u.Alias {
			return false
		}
		return resolve.MatchGlob(u.Path, nt.path)
	}
	if nt.alias != "" && len(components) > 0 {
		matchedComp := false
		for _, c := range components {
			if c == nt.alias {
				matchedComp = true
				break
			}
		}
		if !matchedComp {
			return false
		}
	}
	return resolve.MatchGlob(pattern, nt.path)
}

// ResolveCheckTarget exposes check-target path resolution for query
// expansion: a raw path maps to its owning project alias. Plain
// relative paths carry no attribution, mirroring normalizeCheckTarget.
func ResolveCheckTarget(kbRoot, raw string, cfg config.Config) (alias, rel string, ok bool) {
	t := normalizeCheckTarget(kbRoot, raw, cfg)
	return t.alias, t.path, t.alias != ""
}

// TargetProject attributes one absolute path to the project alias whose
// checkout contains it; an empty alias means no project maps the path.
// The code-repo gate uses it to name staged paths nothing maps.
func TargetProject(cfg config.Config, kbRoot, absPath string) string {
	alias, _ := attributeToProject(kbRoot, absPath, cfg)
	return alias
}
