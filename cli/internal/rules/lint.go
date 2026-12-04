// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/report"
	"github.com/estebanforge/pylons/cli/internal/resolve"
)

// LintOptions controls corpus lint passes.
type LintOptions struct {
	HasCode       bool
	Fix           bool
	ChangedOnly   bool
	AllowExternal bool
	// HeadTS is the HEAD commit time (unix seconds) that anchors every
	// day-window verdict; 0 means no anchor (non-git ledger), so the
	// windows stay silent instead of judging against the wall clock.
	HeadTS       int64
	StrictProofs bool
}

var (
	mdLinkRe      = regexp.MustCompile(`\[[^\]]+\]\(([^)#\s]+)(?:#[^)]*)?\)`)
	inlineCodeRe  = regexp.MustCompile("`[^`]+`")
	machinePathRe = regexp.MustCompile(`(?:^|[\s(])(/(?:Users|home|var|etc|opt|tmp)/[^\s)]+|~/[^\s)]+|[A-Za-z]:\\[^\s)]+)`)
)

// isRootSkippedDir skips non-KB top-level directories without skipping nested folders of the same name.
// isNestedLedgerDir reports whether dirPath (a child of the ledger
// being walked) holds its own ledger manifest, making it a separate
// ledger: parent-ledger walks never enter it. The ledger root itself
// holds the manifest and is never a nested ledger.
func isNestedLedgerDir(kbRoot, dirPath string) bool {
	rel, err := filepath.Rel(kbRoot, dirPath)
	if err != nil || filepath.ToSlash(rel) == "." {
		return false
	}
	info, err := os.Stat(filepath.Join(dirPath, "manifests", "pylons.yaml"))
	return err == nil && info.Mode().IsRegular()
}

func isRootSkippedDir(kbRoot, dirPath string) bool {
	rel, err := filepath.Rel(kbRoot, dirPath)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || strings.Contains(rel, "/") {
		return filepath.Base(dirPath) == ".git"
	}
	switch rel {
	case ".git", ".github", "cli", "bin", "templates", "manifests", "protocols", "extensions", "pylons-docs":
		return true
	default:
		return false
	}
}

// Lint runs deterministic checks across all markdown files in kbRoot.
func Lint(kbRoot string, opts LintOptions) []report.Finding {
	kbRoot = resolve.EvalRoot(kbRoot)
	opts = resolveHeadTS(kbRoot, opts)
	// Every PYLON064 surface (lint, both gates) flows through here, so
	// the ledger's own templates extend the key registry once per run.
	_ = resolve.LoadLedgerTemplates(kbRoot)
	cfg, err := config.Load(kbRoot)
	if err != nil {
		return []report.Finding{{
			RuleID:   "PYLON001",
			Severity: report.SeverityError,
			Grade:    report.GradeForced,
			File:     "manifests/pylons.yaml",
			Message:  "invalid manifests/pylons.yaml: " + err.Error(),
		}}
	}

	var changedSet map[string]bool
	if opts.ChangedOnly {
		var stagedErr error
		changedSet, stagedErr = stagedMarkdownFiles(kbRoot)
		if stagedErr != nil {
			return []report.Finding{{
				RuleID:   "PYLON001",
				Severity: report.SeverityError,
				Grade:    report.GradeForced,
				File:     "manifests/pylons.yaml",
				Message:  "failed to read staged git files: " + stagedErr.Error(),
			}}
		}
	}

	var findings []report.Finding
	var docs []corpusDoc
	var rawDocs []corpusDoc
	var junk []string
	_ = filepath.WalkDir(kbRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			rel, relErr := filepath.Rel(kbRoot, p)
			if relErr != nil || rel == "." {
				rel = kbRoot
			}
			findings = append(findings, errFinding("PYLON001", filepath.ToSlash(rel), 1, "unreadable path: "+err.Error()))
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
		// Excluded paths are outside the engine entirely: never
		// linted, never graph docs.
		excluded := false
		for _, pat := range cfg.Exclude {
			if resolve.MatchGlob(pat, rel) {
				excluded = true
				break
			}
		}
		if excluded {
			return nil
		}
		if strings.HasPrefix(d.Name(), "._") {
			junk = append(junk, rel)
			return nil
		}
		// lstat type: a doc symlink pointing outside the KB is never read.
		if !d.Type().IsRegular() {
			return nil
		}
		if changedSet != nil && !changedSet[rel] {
			return nil
		}
		// Root-level docs and prompts/skills skip strict frontmatter/STE scans.
		if !strings.Contains(rel, "/") || strings.HasPrefix(rel, "prompts/") || strings.HasPrefix(rel, "skills/") {
			return nil
		}

		content, readErr := readBounded(p)
		if readErr != nil {
			findings = append(findings, errFinding("PYLON001", rel, 1, "unreadable document: "+readErr.Error()))
			return nil
		}
		if opts.Fix {
			if moved, rebased := tryFixFolderMismatch(kbRoot, rel, content); moved != "" {
				rel = moved
				content = rebased
				p = filepath.Join(kbRoot, filepath.FromSlash(rel))
			}
			if fixed, changed := fixBrokenRelativeLinks(kbRoot, rel, content); changed {
				if err := os.WriteFile(p, []byte(fixed), 0o644); err == nil {
					content = fixed
				}
			}
		}
		findings = append(findings, lintDoc(kbRoot, rel, content, cfg, opts)...)
		// Raw content rides along even when frontmatter fails strict
		// parsing: the secret scan reads bodies, not metadata.
		rawDocs = append(rawDocs, corpusDoc{rel: rel, content: content})
		var meta resolve.DocMeta
		if resolve.ParseDocMeta(content, &meta) {
			docs = append(docs, corpusDoc{rel: rel, content: content, meta: meta})
		}
		return nil
	})

	if len(junk) > 0 {
		covered := IgnoredByGit(kbRoot, junk)
		for _, j := range junk {
			if !covered[j] {
				findings = append(findings, errFinding("PYLON001", j, 1, "AppleDouble junk not covered by .gitignore; add ._ to .gitignore"))
			}
		}
	}

	if !opts.ChangedOnly {
		findings = append(findings, scanGraphRules(kbRoot, docs)...)
	} else {
		findings = append(findings, scanReferenceStaleness(kbRoot, rawDocs, cfg)...)
	}
	findings = append(findings, scanPlanAndQuirkRules(kbRoot, docs, cfg, opts)...)
	findings = append(findings, scanLifecycleRules(kbRoot, docs, cfg, opts.HasCode, opts.HeadTS)...)
	findings = append(findings, scanContractClaims(docs)...)
	findings = append(findings, scanAliasClaims(docs)...)
	if !opts.ChangedOnly {
		findings = append(findings, scanInvalidationSweep(docs)...)
	}
	findings = append(findings, scanMachineDeclarations(docs)...)
	findings = append(findings, scanSecrets(rawDocs)...)
	if opts.HasCode {
		findings = append(findings, lintImportBoundaries(kbRoot, cfg, changedSet)...)
	}
	if opts.HasCode {
		findings = append(findings, scanMachineFormalProofs(kbRoot, cfg, docs, opts.AllowExternal)...)
	}
	if opts.HasCode {
		findings = append(findings, lintParity(kbRoot, cfg, opts.AllowExternal)...)
	}
	if opts.StrictProofs || cfg.StrictProofs {
		findings = append(findings, scanMachineStrictProofs(docs)...)
		promoteStrictProofFindings(findings)
	}
	return findings
}

func promoteStrictProofFindings(findings []report.Finding) {
	for i := range findings {
		switch findings[i].RuleID {
		case "PYLON040", "PYLON045", "PYLON046", "PYLON082":
			findings[i].Grade = report.GradeForced
			findings[i].Severity = "error"
		}
	}
}

func scanMachineStrictProofs(docs []corpusDoc) []report.Finding {
	var out []report.Finding
	for _, d := range docs {
		if d.meta.Type != "domain-entity" || len(d.meta.Machines) == 0 {
			continue
		}
		for _, m := range d.meta.Machines {
			if len(m.VerifiedBy) == 0 && len(m.FalsifiedBy) == 0 {
				out = append(out, errFinding("PYLON040", d.rel, 1,
					"machine "+m.Machine+" carries no verified_by: or falsified_by: proof pointer"))
			}
		}
	}
	return out
}

func scanMachineFormalProofs(kbRoot string, cfg config.Config, docs []corpusDoc, allowExternal bool) []report.Finding {
	var out []report.Finding
	extDir := filepath.Join(kbRoot, "extensions")
	for _, d := range docs {
		if d.meta.Type != "domain-entity" || len(d.meta.Machines) == 0 {
			continue
		}
		for _, m := range d.meta.Machines {
			for _, field := range []struct {
				name string
				vals resolve.StringOrList
			}{
				{"verified_by", m.VerifiedBy},
				{"falsified_by", m.FalsifiedBy},
			} {
				for _, ref := range field.vals {
					kind, isFormal := formalProofKind(ref)
					if !isFormal {
						continue
					}
					_, projRoot, exts, baseRef, _ := resolveProjectTarget(kbRoot, ref, d.meta.Components, cfg)
					if projRoot == "" {
						out = append(out, errFinding("PYLON035", d.rel, 1,
							"machine "+m.Machine+": "+field.name+" target did not resolve: "+ref))
						continue
					}
					reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{
						Extensions:    exts,
						ExtDir:        extDir,
						Ref:           baseRef,
						AllowExternal: allowExternal,
					})
					if v := reg.Resolve(projRoot, kind, ref); !v.Resolved {
						out = append(out, errFinding("PYLON035", d.rel, 1,
							"machine "+m.Machine+": "+field.name+" target did not resolve: "+ref))
					}
				}
			}
		}
	}
	return out
}

func formalProofKind(ref string) (resolve.Kind, bool) {
	filePart, _, ok := strings.Cut(strings.TrimSpace(ref), "::")
	if !ok {
		return "", false
	}
	low := strings.ToLower(filePart)
	switch {
	case strings.HasSuffix(low, ".tla"):
		return resolve.KindTLA, true
	case strings.HasSuffix(low, ".lean"):
		return resolve.KindLean, true
	default:
		return "", false
	}
}

// maxDocBytes caps one corpus read; a runaway doc cannot exhaust memory.
const maxDocBytes = 4 * 1024 * 1024

// scanContractClaims keeps one owner per contract id. Package exposes
// entries are the map's ownership surface: a second non-pending claim
// on the same kind+id makes resolution ambiguous, the same class of
// defect as duplicate machine transitions.
func scanContractClaims(docs []corpusDoc) []report.Finding {
	type claim struct {
		file string
	}
	seen := map[string]claim{}
	var out []report.Finding
	for _, d := range docs {
		if strings.Contains(d.rel, "/archive/") {
			continue
		}
		var pkg resolve.PackageFrontMatter
		if !resolve.ParsePackageFrontMatter(d.content, &pkg) || pkg.Type != "package" {
			continue
		}
		for _, entry := range pkg.Exposes {
			if isBoolTrue(entry["pending"]) {
				continue
			}
			kindStr, _ := entry["kind"].(string)
			idStr, _ := entry["id"].(string)
			if kindStr == "" || idStr == "" {
				continue
			}
			key := kindStr + " " + idStr
			first, dup := seen[key]
			if !dup {
				seen[key] = claim{file: d.rel}
				continue
			}
			out = append(out, errFinding("PYLON067", d.rel, 1, "contract claim "+key+" duplicated; first claim: "+first.file))
		}
	}
	return out
}

// scanAliasClaims keeps one owner per entity surface form. The canonical
// name and the declared aliases are the identity surface agents search
// by; a second live claimant makes the name ambiguous the same way a
// duplicated contract id does. Claims key case-insensitively, archived
// entity docs are history, and only entity docs claim the name space.
func scanAliasClaims(docs []corpusDoc) []report.Finding {
	type claim struct{ file string }
	seen := map[string]claim{}
	var out []report.Finding
	for _, d := range docs {
		// The same dead set the invalidation sweep uses: history stops
		// owning its name, so a successor claims the form without a
		// FORCED collision against a renamed-out predecessor.
		if strings.Contains(d.rel, "/archive/") || d.meta.Status == "superseded" {
			continue
		}
		if d.meta.Type != "domain-entity" {
			continue
		}
		forms := append([]string{d.meta.Title}, d.meta.Aliases...)
		for _, form := range forms {
			form = strings.TrimSpace(form)
			if form == "" {
				continue
			}
			key := strings.ToLower(form)
			first, dup := seen[key]
			if !dup {
				seen[key] = claim{file: d.rel}
				continue
			}
			// A doc repeating its own canonical name in its alias list
			// restates one claim, not a second owner.
			if first.file == d.rel {
				continue
			}
			out = append(out, errFinding("PYLON068", d.rel, 1, "entity name \""+form+"\" also claimed by "+first.file))
		}
	}
	return out
}

// scanInvalidationSweep walks explicit edges one hop. A live record
// still linking to, or depending on, a dead record (superseded status,
// superseded by another document, or archived) keeps serving the dead
// premise to every agent that follows the edge. Prose mentions are not
// edges, and transitive closure stays out: one dead premise would flood
// the chain and hide the doc to fix first.
func scanInvalidationSweep(docs []corpusDoc) []report.Finding {
	// pylon is the only scheme the engine resolves; declared schemes
	// are grammar-check-only by the pylons.yaml contract, so a legacy
	// URI must never become a sweep edge.
	ledgerScheme := map[string]bool{"pylon": true}
	deadRel := map[string]string{}
	byRel := map[string]corpusDoc{}
	stemRels := map[string][]string{}
	pkgNameRels := map[string][]string{}
	live := map[string]bool{}
	for _, d := range docs {
		byRel[d.rel] = d
		stemRels[strings.TrimSuffix(filepath.Base(d.rel), ".md")] = append(stemRels[strings.TrimSuffix(filepath.Base(d.rel), ".md")], d.rel)
		var fm resolve.PackageFrontMatter
		if resolve.ParsePackageFrontMatter(d.content, &fm) && fm.Type == "package" {
			name := fm.Package
			if name == "" {
				name = strings.TrimSuffix(filepath.Base(d.rel), ".md")
			}
			pkgNameRels[name] = append(pkgNameRels[name], d.rel)
		}
		switch {
		case strings.Contains(d.rel, "/archive/"):
			deadRel[d.rel] = "archived"
		case d.meta.Status == "superseded":
			deadRel[d.rel] = "status superseded"
		default:
			live[d.rel] = true
		}
	}
	// A package name with both a live and an archived holder resolves
	// to the live one: the archived copy is history, and archive-then-
	// recreate is the normal lifecycle, not a dead premise.
	pkgLive := map[string]string{}
	pkgDead := map[string]string{}
	for name, rels := range pkgNameRels {
		for _, rel := range rels {
			if live[rel] {
				pkgLive[name] = rel
				break
			}
		}
		if _, hasLive := pkgLive[name]; !hasLive {
			pkgDead[name] = rels[0]
		}
	}
	// resolveRef maps one frontmatter reference (a links entry, a
	// supersedes filename, a scheme URI) onto the
	// corpus path it names. Only ledger schemes (declared plus pylon)
	// resolve; fragments and queries strip; candidates: doc-dir
	// relative, the doc's archive sibling, the parent directory (a
	// pre-archive-move spelling), ledger-root relative, then the bare
	// stem when it names exactly one doc.
	resolveRef := func(ref, fromRel string) (string, bool) {
		p := strings.TrimSpace(ref)
		if p == "" {
			return "", false
		}
		if i := strings.Index(p, "://"); i >= 0 {
			if !ledgerScheme[strings.ToLower(p[:i])] {
				return "", false
			}
			p = p[i+3:]
		}
		if i := strings.IndexAny(p, "#?"); i >= 0 {
			p = p[:i]
		}
		p = strings.TrimPrefix(p, "/")
		if p == "" {
			return "", false
		}
		fromDir := filepath.ToSlash(filepath.Dir(fromRel))
		cands := []string{
			filepath.ToSlash(filepath.Join(fromDir, p)),
			filepath.ToSlash(filepath.Join(fromDir, "archive", p)),
			filepath.ToSlash(filepath.Join(filepath.Dir(fromDir), p)),
			filepath.ToSlash(p),
		}
		// The path's own .md spelling beats any stem guess: an
		// extensionless path stays a path even when its last segment
		// names other docs.
		for _, base := range []string{
			filepath.ToSlash(filepath.Join(fromDir, p)),
			filepath.ToSlash(filepath.Join(fromDir, "archive", p)),
			filepath.ToSlash(filepath.Join(filepath.Dir(fromDir), p)),
			filepath.ToSlash(p),
		} {
			cands = append(cands, base+".md")
		}
		// A bare token (no slash, no suffix) may name a doc by stem,
		// but only when exactly one doc holds that stem.
		if !strings.Contains(p, "/") && !strings.HasSuffix(p, ".md") && len(stemRels[p]) == 1 {
			cands = append(cands, stemRels[p][0])
		}
		for _, c := range cands {
			if _, ok := byRel[c]; ok {
				return c, true
			}
		}
		return "", false
	}
	var out []report.Finding
	for _, d := range docs {
		if !live[d.rel] {
			continue
		}
		var held []string
		heldSeen := map[string]bool{}
		hold := func(name, rel string) {
			if heldSeen[rel] {
				return
			}
			heldSeen[rel] = true
			held = append(held, name+" ("+deadRel[rel]+")")
		}
		for _, l := range d.meta.Links {
			if rel, ok := resolveRef(l, d.rel); ok {
				if _, dead := deadRel[rel]; dead {
					hold(rel, rel)
				}
			}
		}
		var fm resolve.PackageFrontMatter
		if resolve.ParsePackageFrontMatter(d.content, &fm) && fm.Type == "package" {
			for _, dep := range fm.DependsOn {
				dep = strings.TrimSpace(dep)
				if _, isLive := pkgLive[dep]; isLive {
					continue
				}
				if rel, isDead := pkgDead[dep]; isDead {
					if _, dead := deadRel[rel]; dead {
						hold(dep, rel)
					}
				}
			}
		}
		if len(held) > 0 {
			out = append(out, advisoryFinding("PYLON069", d.rel, 1, "still holds dead premise: "+strings.Join(held, "; ")))
		}
	}
	// supersededSet is the computed inverse of the supersedes graph: a
	// doc is superseded when a LIVE doc names it in supersedes (a dead
	// successor that was itself reverted must not kill its reinstated
	// predecessor), and a doc never supersedes itself. The inverse is
	// derived, never stored in frontmatter.
	supersededSet := map[string]string{}
	for _, d := range docs {
		if !live[d.rel] {
			continue
		}
		for _, e := range d.meta.Supersedes {
			rel, resolved := resolveRef(e, d.rel)
			if resolved && rel != d.rel {
				supersededSet[rel] = d.rel
			}
		}
	}
	for _, d := range docs {
		if successor, isSuperseded := supersededSet[d.rel]; isSuperseded && !strings.Contains(d.rel, "/archive/") {
			if d.meta.Type == "decision" {
				out = append(out, advisoryFinding("PYLON066", d.rel, 1,
					"superseded by "+successor+" but still lives in the tree; delete it in the successor's change, git keeps the history"))
				continue
			}
			out = append(out, advisoryFinding("PYLON066", d.rel, 1, "superseded by "+successor+" but still lives outside an archive folder; recall keeps serving the dead conclusion"))
		}
	}
	return out
}

func readBounded(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxDocBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxDocBytes {
		return "", fmt.Errorf("document exceeds %d bytes", maxDocBytes)
	}
	return string(data), nil
}

func stagedMarkdownFiles(kbRoot string) (map[string]bool, error) {
	// --relative keeps paths ledger-relative: a ledger inside a repo
	// subdirectory otherwise matches nothing staged.
	out, err := resolve.GitRun(kbRoot, nil, "diff", "--cached", "--name-only", "--diff-filter=ACMR", "--relative")
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		line = filepath.ToSlash(strings.TrimSpace(line))
		if strings.HasSuffix(line, ".md") {
			set[line] = true
		}
	}
	return set, nil
}

func tryFixFolderMismatch(kbRoot, rel, content string) (string, string) {
	var meta resolve.DocMeta
	if !resolve.ParseDocMeta(content, &meta) {
		return "", content
	}
	rootZone, _, _ := strings.Cut(rel, "/")
	switch {
	case rootZone == "plans" && (meta.Status == "shipped" || meta.Status == "abandoned"):
	case rootZone == "tickets" && (meta.Status == "done" || meta.Status == "wontfix"):
	default:
		return "", content
	}
	dstRel := archiveToZone(kbRoot, rel, rootZone)
	if dstRel == "" {
		return "", content
	}
	rebased := rebaseRelativeLinksOnMove(kbRoot, rel, dstRel, content)
	if rebased != content {
		dst := filepath.Join(kbRoot, filepath.FromSlash(dstRel))
		if err := os.WriteFile(dst, []byte(rebased), 0o644); err == nil {
			return dstRel, rebased
		}
	}
	return dstRel, content
}

func archiveToZone(kbRoot, rel, rootZone string) string {
	if strings.Contains(rel, "/archive/") {
		return ""
	}
	dstRel := filepath.ToSlash(filepath.Join(rootZone, "archive", filepath.Base(rel)))
	src := filepath.Join(kbRoot, filepath.FromSlash(rel))
	dst := filepath.Join(kbRoot, filepath.FromSlash(dstRel))
	if _, err := os.Stat(dst); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
			if err := os.Rename(src, dst); err == nil {
				return dstRel
			}
		}
	}
	return ""
}

func lintDoc(kbRoot, rel, content string, cfg config.Config, opts LintOptions) []report.Finding {
	var out []report.Finding
	var meta resolve.DocMeta
	if !resolve.ParseDocMeta(content, &meta) || strings.TrimSpace(meta.Title) == "" || strings.TrimSpace(meta.Type) == "" {
		msg := "missing or invalid frontmatter (requires title and type)"
		if len(meta.ParseErrors) > 0 {
			msg = "invalid frontmatter: " + meta.ParseErrors[0]
		}
		out = append(out, errFinding("PYLON001", rel, 1, msg))
		return out
	}
	if len(meta.Unknown) > 0 {
		out = append(out, advisoryFinding("PYLON064", rel, 1,
			"unknown frontmatter keys for type "+meta.Type+": "+strings.Join(meta.Unknown, ", ")))
	}

	// Zone entry guides (AGENTS.md / README.md) are reference docs, not zone lifecycle items.
	base := filepath.Base(rel)
	if base == "README.md" || base == "AGENTS.md" {
		return out
	}

	rootZone, _, _ := strings.Cut(rel, "/")
	if allowed, knownRoot := allowedStatuses[rootZone]; knownRoot {
		if !slices.Contains(allowed, meta.Status) {
			out = append(out, errFinding("PYLON008", rel, 1, "unknown status "+meta.Status+" for "+rootZone+"/"))
		} else if !statusMatchesFolder(rootZone, rel, meta.Status) {
			out = append(out, errFinding("PYLON007", rel, 1, "status "+meta.Status+" does not match folder "+rel))
		}
	}

	if rootZone == "plans" && meta.Status == "shipped" && !meta.Artifact.NonEmpty() {
		out = append(out, errFinding("PYLON009", rel, 1, "shipped plan must declare artifact:"))
	}

	if rootZone == "decisions" && meta.Status == "accepted" {
		prefix := cfg.DecisionPrefixOrDefault()
		nameRe := regexp.MustCompile(`^` + prefix + `\d{4}-.+\.md$`)
		if !nameRe.MatchString(filepath.Base(rel)) {
			out = append(out, errFinding("PYLON010", rel, 1, "accepted decision must be named "+prefix+"NNNN-slug.md"))
		}
	}

	body := resolve.WithoutFrontMatter(content)
	out = append(out, checkMarkdownLinks(cfg.Schemes, kbRoot, rel, body)...)
	out = append(out, checkMachinePaths(rel, body)...)
	out = append(out, checkSTE100(rel, body)...)

	if opts.HasCode {
		out = append(out, checkContracts(kbRoot, rel, content, cfg, opts.AllowExternal)...)
	}
	return out
}

var allowedStatuses = map[string][]string{
	"proposals":      {"proposed"},
	"plans":          {"proposed", "accepted", "in-progress", "paused", "shipped", "abandoned"},
	"conventions":    {"proposed", "accepted", "enforced", "superseded"},
	"decisions":      {"proposed", "accepted"},
	"investigations": {"active", "resolved", "abandoned", "superseded", "withdrawn", "retired"},
	"packages":       {"active", "deprecated", "retired"},
	"references":     {"active", "superseded", "retired"},
	"quirks":         {"active"},
	"domain":         {"proposed", "accepted", "changed"},
	"tickets":        {"open", "in-progress", "blocked", "done", "wontfix"},
}

func statusMatchesFolder(rootZone, rel, status string) bool {
	inArchive := strings.Contains(rel, "/archive/")
	inProposals := rootZone == "proposals" || strings.Contains(rel, "/proposals/")
	switch rootZone {
	case "plans":
		switch status {
		case "proposed":
			return inProposals
		case "shipped", "abandoned":
			return inArchive
		default:
			return !inArchive && !inProposals
		}
	case "decisions":
		switch status {
		case "proposed":
			return inProposals
		default:
			return !inArchive && !inProposals
		}
	case "conventions":
		switch status {
		case "proposed":
			return inProposals
		case "superseded":
			return inArchive
		default:
			return !inArchive && !inProposals
		}
	case "investigations":
		switch status {
		case "resolved", "abandoned", "superseded", "withdrawn", "retired":
			return inArchive
		default:
			return !inArchive
		}
	case "packages":
		if status == "retired" {
			return inArchive
		}
		return !inArchive
	case "tickets":
		if status == "done" || status == "wontfix" {
			return inArchive
		}
		return !inArchive
	default:
		return true
	}
}

func checkMarkdownLinks(schemes []string, kbRoot, rel, body string) []report.Finding {
	var out []report.Finding
	dir := filepath.Dir(filepath.Join(kbRoot, filepath.FromSlash(rel)))
	inFence := false
	for idx, line := range strings.Split(body, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, m := range mdLinkRe.FindAllStringSubmatch(line, -1) {
			target := m[1]
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			if scheme, rest, ok := strings.Cut(target, "://"); ok {
				if !slices.Contains(schemes, scheme) && scheme != "pylon" {
					continue
				}
				// The ledger's own scheme is engine-owned: the path
				// must be well formed AND the document must exist under
				// the ledger root, so renamed entities break loudly
				// instead of rotting silently. Extra declared schemes
				// stay grammar-only: their resolution semantics are
				// the ledger's, not the engine's.
				if !wellFormedURIPath(rest) {
					out = append(out, errFinding("PYLON012", rel, idx+1, "malformed "+scheme+" link: "+target))
					continue
				}
				if scheme != "pylon" {
					continue
				}
				if _, err := os.Stat(filepath.Join(kbRoot, filepath.FromSlash(rest))); err != nil {
					out = append(out, errFinding("PYLON012", rel, idx+1, "broken pylon:// link: "+target))
				}
				continue
			}
			resolved := filepath.Clean(filepath.Join(dir, filepath.FromSlash(target)))
			if _, err := os.Stat(resolved); err != nil {
				out = append(out, errFinding("PYLON012", rel, idx+1, "broken internal link: "+target))
			}
		}
	}
	return out
}

// wellFormedURIPath judges the path half of scheme://path: non-empty,
// no leading slash, and no .. traversal segment.
func wellFormedURIPath(rest string) bool {
	if rest == "" || strings.HasPrefix(rest, "/") {
		return false
	}
	for _, seg := range strings.Split(rest, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func checkMachinePaths(rel, body string) []report.Finding {
	var out []report.Finding
	inFence := false
	for idx, line := range strings.Split(body, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		stripped := inlineCodeRe.ReplaceAllString(line, " ")
		if m := machinePathRe.FindStringSubmatch(stripped); len(m) > 1 {
			out = append(out, errFinding("PYLON033", rel, idx+1, "raw machine path "+m[1]+" (use repo:// or pylon://)"))
		}
	}
	return out
}

// sizingTailRe matches the structured effort annotation ledgers append
// to task bullets ("- dev 4 + qa 0 + review 1 = **5**"). It is sizing
// data, not prose, so the sentence counter must not see it.
var sizingTailRe = regexp.MustCompile(`(?:^|\s)(?:dev|qa|review)\s+\d+(?:\s*\+\s*(?:dev|qa|review)\s+\d+)+\s*=\s*\S+$`)

func hasLetterOrDigit(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// nonSymbolTokens keeps only tokens that carry a letter or a digit, so
// separators like "+" and "=" never inflate the word count.
func nonSymbolTokens(sentence string) []string {
	fields := strings.Fields(sentence)
	kept := fields[:0]
	for _, w := range fields {
		if hasLetterOrDigit(w) {
			kept = append(kept, w)
		}
	}
	return kept
}

func checkSTE100(rel, body string) []report.Finding {
	var out []report.Finding
	inFence := false
	for idx, line := range strings.Split(body, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") {
			inFence = !inFence
			continue
		}
		if inFence || trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "|") || strings.HasPrefix(trim, "<!--") {
			continue
		}
		limit := 25
		if isProceduralLine(trim) {
			limit = 20
		}
		cleaned := sizingTailRe.ReplaceAllString(inlineCodeRe.ReplaceAllString(trim, "code"), "")
		for _, sentence := range strings.Split(cleaned, ". ") {
			words := nonSymbolTokens(sentence)
			if len(words) > limit {
				// The preview keeps raw tokens so the message, and
				// therefore every baseline key built from it, stays
				// stable across counter changes.
				head := strings.Fields(sentence)
				if len(head) > 8 {
					head = head[:8]
				}
				out = append(out, advisoryFinding("PYLON006", rel, idx+1, "sentence exceeds "+strconv.Itoa(limit)+" words under ASD-STE100: "+strings.Join(head, " ")))
				break
			}
		}
	}
	return out
}

func isProceduralLine(trim string) bool {
	if strings.HasPrefix(trim, "- ") || strings.HasPrefix(trim, "* ") {
		return true
	}
	dot := strings.Index(trim, ". ")
	if dot <= 0 || dot > 4 {
		return false
	}
	for _, r := range trim[:dot] {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func checkContracts(kbRoot, rel, content string, cfg config.Config, allowExternal bool) []report.Finding {
	var out []report.Finding
	extDir := filepath.Join(kbRoot, "extensions")

	var pf resolve.PlanFrontMatter
	if resolve.ParsePlanFrontMatter(content, &pf) && len(pf.Contract.Stable) > 0 {
		for _, entry := range pf.Contract.Stable {
			if isBoolTrue(entry["external"]) {
				continue
			}
			kindStr, _ := entry["kind"].(string)
			idStr, _ := entry["id"].(string)
			projAlias, projRoot, exts, ref, reason := resolveProjectTarget(kbRoot, idStr, pf.Components, cfg)
			if projRoot == "" {
				if reason != "" {
					out = append(out, errFinding("PYLON003", rel, 1, "unresolved contract "+kindStr+" "+idStr+": "+reason))
				}
				continue
			}
			_ = projAlias
			reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{
				Extensions:    exts,
				ExtDir:        extDir,
				Ref:           ref,
				AllowExternal: allowExternal,
			})
			v := reg.Resolve(projRoot, resolve.Kind(kindStr), idStr)
			if !v.Resolved {
				out = append(out, errFinding("PYLON003", rel, 1, "unresolved contract "+kindStr+" "+idStr+": "+v.Detail))
			}
		}
	}

	var pkg resolve.PackageFrontMatter
	if resolve.ParsePackageFrontMatter(content, &pkg) && pkg.Type == "package" && len(pkg.Exposes) > 0 {
		for _, entry := range pkg.Exposes {
			if isBoolTrue(entry["pending"]) || isBoolTrue(entry["external"]) {
				continue
			}
			kindStr, _ := entry["kind"].(string)
			idStr, _ := entry["id"].(string)
			_, projRoot, exts, ref, reason := resolveProjectTarget(kbRoot, idStr, []string{pkg.Package}, cfg)
			if projRoot == "" {
				if reason != "" {
					out = append(out, errFinding("PYLON003", rel, 1, "unresolved exposes "+kindStr+" "+idStr+": "+reason))
				}
				continue
			}
			if pkg.Ref != "" {
				ref = pkg.Ref
			}
			reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{
				Extensions:    exts,
				ExtDir:        extDir,
				Ref:           ref,
				AllowExternal: allowExternal,
			})
			v := reg.Resolve(projRoot, resolve.Kind(kindStr), idStr)
			if !v.Resolved {
				out = append(out, errFinding("PYLON003", rel, 1, "unresolved exposes "+kindStr+" "+idStr+": "+v.Detail))
			}
		}
	}
	return out
}

func resolveProjectTarget(kbRoot, id string, components []string, cfg config.Config) (alias, root string, exts []string, ref, reason string) {
	if strings.Contains(id, "://") {
		u, ok := resolve.ParseURI(id)
		if !ok || u.Scheme != "repo" {
			return "", "", nil, "", "invalid repo:// URI"
		}
		p := cfg.ProjectPath(kbRoot, u.Alias)
		if p == "" {
			return u.Alias, "", nil, "", "unregistered project alias " + u.Alias
		}
		if _, err := os.Stat(p); err != nil {
			return u.Alias, "", nil, "", "project checkout missing at " + p
		}
		return u.Alias, p, cfg.ProjectExtensions(u.Alias), cfg.ProjectRef(u.Alias), ""
	}
	for _, comp := range components {
		if p := cfg.ProjectPath(kbRoot, comp); p != "" {
			if _, err := os.Stat(p); err != nil {
				return comp, "", nil, "", "project checkout missing at " + p
			}
			return comp, p, cfg.ProjectExtensions(comp), cfg.ProjectRef(comp), ""
		}
	}
	// Unmatched contracts must not skip silently: a typo in components:
	// would otherwise disable the whole contract.
	if len(components) > 0 {
		return "", "", nil, "", "components do not map to a registered project"
	}
	return "", "", nil, "", "no project: use repo:// or set components:"
}

func isBoolTrue(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

// IgnoredByGit returns the subset of rels covered by the repository's
// ignore rules, per `git check-ignore`. Paths outside a git repository or
// with no matching rule are reported as not ignored.
func IgnoredByGit(kbRoot string, rels []string) map[string]bool {
	if len(rels) == 0 {
		return nil
	}
	out, err := resolve.GitRun(kbRoot, strings.NewReader(strings.Join(rels, "\n")), "check-ignore", "--stdin")
	ignored := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		line = filepath.ToSlash(strings.TrimSpace(line))
		if line != "" {
			ignored[line] = true
		}
	}
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			return nil
		}
	}
	return ignored
}

func advFinding(ruleID, file string, msg string) report.Finding {
	return report.Finding{
		RuleID:   ruleID,
		Severity: report.SeverityAdvisory,
		Grade:    report.GradeAdvisory,
		File:     file,
		Line:     1,
		Message:  msg,
	}
}

func errFinding(ruleID, file string, line int, msg string) report.Finding {
	return report.Finding{
		RuleID:   ruleID,
		Severity: report.SeverityError,
		Grade:    report.GradeForced,
		File:     file,
		Line:     line,
		Message:  msg,
	}
}

// advisoryFinding mirrors errFinding at advisory grade.
func advisoryFinding(ruleID, file string, line int, msg string) report.Finding {
	return report.Finding{
		RuleID:   ruleID,
		Severity: report.SeverityAdvisory,
		Grade:    report.GradeAdvisory,
		File:     file,
		Line:     line,
		Message:  msg,
	}
}

// headCommitTS returns the HEAD commit time (unix seconds) for the
// ledger's git repo, or 0 when the ledger is not a git repo. It is the
// only clock every day-window verdict may read, so a FORCED result
// never depends on when the command ran.
func headCommitTS(kbRoot string) int64 {
	out, err := resolve.GitRun(kbRoot, nil, "show", "-s", "--format=%ct", "HEAD")
	if err != nil {
		return 0
	}
	ts, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0
	}
	return ts
}

// HeadCommitTS is the exported anchor query for CLI review commands
// that run outside Lint: the same clock every window verdict reads.
func HeadCommitTS(kbRoot string) int64 { return headCommitTS(kbRoot) }

// resolveHeadTS fills in an unset anchor from the ledger's git repo so
// gate, CLI, and ratchet callers share one source of truth.
func resolveHeadTS(kbRoot string, opts LintOptions) LintOptions {
	if opts.HeadTS == 0 {
		opts.HeadTS = headCommitTS(kbRoot)
	}
	return opts
}
