// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/report"
	"github.com/estebanforge/pylons/cli/internal/resolve"
)

// repoRefRe matches repo:// URIs in raw document text: frontmatter
// links and body mentions share one grammar. The character classes
// stop at whitespace, quotes, and brackets, so quoted list entries
// and markdown links terminate the match cleanly.
var repoRefRe = regexp.MustCompile(`repo://[A-Za-z0-9][A-Za-z0-9._@-]*(?:/[^\s"'` + "`" + `<>()\[\]{}\\]+)?`)

// refVerdict grades one named reference: 0 unknown, 1 verified, 2 dead.
type refVerdict struct {
	grade  int
	reason string
}

const (
	refUnknown  = 0
	refVerified = 1
	refDead     = 2
)

// RefStaleness classifies the repo:// references a document names
// against the registered project checkouts. One instance memoizes
// verdicts per process run, so a corpus walk pays git only for
// references it has not seen.
type RefStaleness struct {
	kbRoot    string
	cfg       config.Config
	verdicts  map[string]refVerdict
	noHist    map[string]bool
	validRefs map[string]bool
	budget    int
}

// proofBudget caps the git proof steps one classifier instance may
// spend, so a corpus walk stays bounded. Walk order is lexical, so
// which references reach the budget is deterministic; spent-out
// references grade unknown, never dead.
const proofBudget = 512

func (s *RefStaleness) spend() bool {
	if s.budget <= 0 {
		return false
	}
	s.budget--
	return true
}

// NewRefStaleness builds the classifier for one ledger.
func NewRefStaleness(kbRoot string, cfg config.Config) *RefStaleness {
	return &RefStaleness{
		kbRoot:    resolve.EvalRoot(kbRoot),
		cfg:       cfg,
		verdicts:  map[string]refVerdict{},
		noHist:    map[string]bool{},
		validRefs: map[string]bool{},
		budget:    proofBudget,
	}
}

// Classify counts the verified, dead, and unknown repo:// references
// in one document and names the dead ones in collection order.
func (s *RefStaleness) Classify(content string) (verified, dead, unknown int, deadNames []string) {
	if !strings.Contains(content, "repo://") {
		return 0, 0, 0, nil
	}
	seen := map[string]bool{}
	for _, m := range repoRefRe.FindAllString(content, -1) {
		raw := strings.TrimRight(m, ".,;:!?*~")
		if seen[raw] {
			continue
		}
		seen[raw] = true
		refPart, sym, _ := strings.Cut(raw, "::")
		v := s.classifyOne(refPart, sym)
		switch v.grade {
		case refVerified:
			verified++
		case refDead:
			dead++
			deadNames = append(deadNames, raw+" ("+v.reason+")")
		default:
			unknown++
		}
	}
	return verified, dead, unknown, deadNames
}

func (s *RefStaleness) classifyOne(refPart, sym string) refVerdict {
	key := refPart + "\x00" + sym
	if v, ok := s.verdicts[key]; ok {
		return v
	}
	v := s.classifyFresh(refPart, sym)
	s.verdicts[key] = v
	return v
}

func (s *RefStaleness) classifyFresh(refPart, sym string) refVerdict {
	unknown := func(reason string) refVerdict { return refVerdict{refUnknown, reason} }
	u, ok := resolve.ParseURI(refPart)
	if !ok {
		// Grammar is PYLON037's domain; staleness stays silent on
		// references another rule already flags.
		return unknown("invalid repo URI")
	}
	root := s.cfg.ProjectPath(s.kbRoot, u.Alias)
	if root == "" {
		return unknown("unregistered project alias " + u.Alias)
	}
	if _, err := os.Stat(root); err != nil {
		return unknown("project checkout missing at " + root)
	}
	// The URI's pinned branch wins; else the manifest ref; else the
	// working tree the user is about to commit.
	ref := u.Branch
	if ref == "" {
		ref = s.cfg.ProjectRef(u.Alias)
	}
	if sym == "" {
		return s.pathVerdict(root, u.Path, ref)
	}
	fv := s.pathVerdict(root, u.Path, ref)
	if fv.grade != refVerified {
		// The file the symbol lives in is gone or unprovable, so the
		// symbol inherits that grade without a second search.
		return fv
	}
	reg := s.registry(root, u.Alias, ref)
	sv := reg.Resolve(root, resolve.KindSymbol, u.Path+"::"+sym)
	if sv.Resolved {
		return refVerdict{refVerified, "symbol found in " + u.Path}
	}
	// A file past the read cap is truncated before the word-boundary
	// match, so silence there is not evidence of absence.
	if s.fileOverCap(root, u.Path, ref) {
		return unknown("file exceeds the read cap")
	}
	if s.symbolExisted(root, ref, u.Path, sym) {
		return refVerdict{refDead, "symbol existed in " + u.Path + " history and is gone"}
	}
	return unknown("no history proof")
}

// symbolProofCommits bounds the history walk proving a symbol existed:
// each candidate blob is read and matched with the same word-boundary
// rule the verified check uses, newest commit first. Precision over
// recall: a symbol removed long ago may exhaust the walk to unknown.
const symbolProofCommits = 20

func (s *RefStaleness) symbolExisted(root, ref, path, sym string) bool {
	if s.noHistory(root) {
		return false
	}
	args := []string{"log", "--format=%H"}
	if ref != "" {
		args = append(args, ref)
	}
	args = append(args, "--", path)
	if !s.spend() {
		return false
	}
	out, err := resolve.GitRun(root, nil, args...)
	if err != nil {
		return false
	}
	n := 0
	for _, h := range strings.Fields(string(out)) {
		if n >= symbolProofCommits || !s.spend() {
			return false
		}
		n++
		szOut, err := resolve.GitRun(root, nil, "cat-file", "-s", h+":./"+path)
		if err != nil || blobOverCap(szOut) {
			continue
		}
		blob, err := resolve.GitRun(root, nil, "show", h+":./"+path)
		if err != nil {
			continue
		}
		if resolve.SymbolPresent(blob, sym) {
			return true
		}
	}
	return false
}

// blobOverCap reads a cat-file -s size; a parse failure counts as
// over-cap so unprovable blobs skip instead of loading blindly.
func blobOverCap(out []byte) bool {
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	return err != nil || n > resolve.MaxProjectFileBytes()
}

// fileOverCap reports the read cap hiding the symbol's file, both in
// the working tree and at a pinned ref.
func (s *RefStaleness) fileOverCap(root, path, ref string) bool {
	if !s.spend() {
		return false
	}
	if ref != "" {
		out, err := resolve.GitRun(root, nil, "cat-file", "-s", ref+":./"+path)
		return err == nil && blobOverCap(out)
	}
	target, ok := resolve.SafeJoin(root, path)
	if !ok {
		return false
	}
	info, err := os.Lstat(target)
	return err == nil && info.Size() > int64(resolve.MaxProjectFileBytes())
}

func (s *RefStaleness) pathVerdict(root, path, ref string) refVerdict {
	unknown := func(reason string) refVerdict { return refVerdict{refUnknown, reason} }
	if _, ok := resolve.SafeJoin(root, path); !ok {
		return unknown("unsafe path")
	}
	if ref != "" && !s.refValid(root, ref) {
		return unknown("invalid ref " + ref)
	}
	if s.pathExists(root, path, ref) {
		return refVerdict{refVerified, "exists"}
	}
	if s.historyHas(root, ref, "", path) {
		return refVerdict{refDead, "existed in history and is gone"}
	}
	return unknown("no history proof")
}

// pathExists reports the name present in every form: any directory
// entry in the working tree, or any object (blob or tree) at the
// pinned ref. A directory is a legitimate reference, so absence must
// be total before history can call the name dead.
func (s *RefStaleness) pathExists(root, path, ref string) bool {
	if !s.spend() {
		return false
	}
	if ref != "" {
		_, err := resolve.GitRun(root, nil, "cat-file", "-e", ref+":./"+path)
		return err == nil
	}
	target, ok := resolve.SafeJoin(root, path)
	if !ok {
		return false
	}
	_, err := os.Lstat(target)
	return err == nil
}

// refValid memoizes that a ref resolves, so a typo'd pin reads as
// unknown instead of silently judging the wrong tree.
func (s *RefStaleness) refValid(root, ref string) bool {
	key := root + "\x00" + ref
	if v, ok := s.validRefs[key]; ok {
		return v
	}
	if !s.spend() {
		return false
	}
	_, err := resolve.GitRun(root, nil, "rev-parse", "--verify", ref+"^{commit}")
	s.validRefs[key] = err == nil
	return err == nil
}

// registry builds the resolver registry one reference resolves
// through, matching the project's enabled extensions so the symbol
// check behaves like contract resolution.
func (s *RefStaleness) registry(root, alias, ref string) *resolve.Registry {
	return resolve.NewRegistryWithOptions(resolve.RegistryOptions{
		Extensions: s.cfg.ProjectExtensions(alias),
		ExtDir:     filepath.Join(s.kbRoot, "extensions"),
		Ref:        ref,
	})
}

// historyHas reports git history naming the path (optionally carrying
// the symbol's text). Shallow clones and non-repositories carry no
// provable history, so they never produce a dead grade.
func (s *RefStaleness) historyHas(root, ref, extra, path string) bool {
	if s.noHistory(root) {
		return false
	}
	args := []string{"log", "-1", "--format=%H"}
	if ref != "" {
		args = append(args, ref)
	}
	if extra != "" {
		args = append(args, extra)
	}
	args = append(args, "--", path)
	if !s.spend() {
		return false
	}
	out, err := resolve.GitRun(root, nil, args...)
	return err == nil && len(strings.TrimSpace(string(out))) > 0
}

// noHistory memoizes per project root: a shallow clone or a plain
// directory cannot prove that anything existed.
func (s *RefStaleness) noHistory(root string) bool {
	if v, ok := s.noHist[root]; ok {
		return v
	}
	out, err := resolve.GitRun(root, nil, "rev-parse", "--is-shallow-repository")
	// Only a definitive "false" proves history; older git echoing the
	// flag back must fail closed the same way an error does.
	no := err != nil || strings.TrimSpace(string(out)) != "false"
	s.noHist[root] = no
	return no
}

// stalenessFindingEligible reports whether a walked document can
// carry a PYLON071 advisory. Archive is history and the prompts and
// skills zones never enter the lint corpus, so their dead references
// stay census data, never findings.
func stalenessFindingEligible(rel string) bool {
	return !strings.Contains(rel, "/archive/") &&
		!strings.HasPrefix(rel, "prompts/") &&
		!strings.HasPrefix(rel, "skills/")
}

// scanReferenceStaleness runs the classifier over walked documents
// and emits one advisory per document holding dead references.
func scanReferenceStaleness(kbRoot string, rawDocs []corpusDoc, cfg config.Config) []report.Finding {
	s := NewRefStaleness(kbRoot, cfg)
	var out []report.Finding
	for _, d := range rawDocs {
		if !stalenessFindingEligible(d.rel) {
			continue
		}
		_, dead, _, names := s.Classify(d.content)
		if dead > 0 {
			out = append(out, advFinding("PYLON071", d.rel,
				fmt.Sprintf("%d stale reference(s): %s", dead, strings.Join(names, "; "))))
		}
		out = append(out, scanPlanAssumptionStaleness(kbRoot, d.rel, d.content, s)...)
	}
	return out
}

// ReviewReferenceStaleness classifies the whole corpus (all=true) or
// the staged set, emitting one advisory per document with dead
// references. Findings are advisory: unknown grades never fire.
func ReviewReferenceStaleness(kbRoot string, all bool) []report.Finding {
	kbRoot = resolve.EvalRoot(kbRoot)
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
	var changed map[string]bool
	if !all {
		var stagedErr error
		changed, stagedErr = stagedMarkdownFiles(kbRoot)
		if stagedErr != nil {
			return []report.Finding{{
				RuleID:   "PYLON001",
				Severity: report.SeverityError,
				Grade:    report.GradeForced,
				File:     "manifests/pylons.yaml",
				Message:  "failed to read staged git files: " + stagedErr.Error(),
			}}
		}
		if len(changed) == 0 {
			fmt.Fprintln(os.Stderr, "no staged documents; pass --all for the full corpus")
			return nil
		}
	}
	s := NewRefStaleness(kbRoot, cfg)
	var out []report.Finding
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
		if filepath.Ext(d.Name()) != ".md" || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(kbRoot, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "._") || !strings.Contains(rel, "/") || !stalenessFindingEligible(rel) {
			return nil
		}
		for _, pat := range cfg.Exclude {
			if resolve.MatchGlob(pat, rel) {
				return nil
			}
		}
		if changed != nil && !changed[rel] {
			return nil
		}
		content, readErr := readBounded(p)
		if readErr != nil {
			return nil
		}
		_, dead, _, names := s.Classify(content)
		if dead > 0 {
			out = append(out, advFinding("PYLON071", rel,
				fmt.Sprintf("%d stale reference(s): %s", dead, strings.Join(names, "; "))))
		}
		out = append(out, scanPlanAssumptionStaleness(kbRoot, rel, content, s)...)
		return nil
	})
	if cfg.StrictProofs {
		promoteStrictProofFindings(out)
	}
	return out
}

func scanPlanAssumptionStaleness(kbRoot, rel, content string, s *RefStaleness) []report.Finding {
	var pf resolve.PlanFrontMatter
	if !resolve.ParsePlanFrontMatter(content, &pf) || pf.Type != "plan" {
		return nil
	}
	var entries []map[string]any
	entries = append(entries, pf.Contract.Stable...)
	for _, raw := range append(append([]any{}, pf.Contract.Editing...), pf.Contract.Unstable...) {
		if m, ok := raw.(map[string]any); ok {
			entries = append(entries, m)
		}
	}
	var out []report.Finding
	for _, entry := range entries {
		items, ok := parseAssumptionsList(entry["assumptions"])
		if !ok || len(items) == 0 {
			continue
		}
		contractID, _ := entry["id"].(string)
		if contractID == "" {
			contractID = "(unnamed)"
		}
		for _, raw := range items {
			a := strings.TrimSpace(raw)
			if a == "" {
				continue
			}
			var v refVerdict
			switch {
			case strings.HasPrefix(a, "repo://"):
				refPart, sym, _ := strings.Cut(a, "::")
				v = s.classifyOne(refPart, sym)
			case strings.HasPrefix(a, "pylon://"):
				refPart, _, _ := strings.Cut(a, "::")
				if u, ok := resolve.ParseURI(refPart); ok && u.Path != "" {
					v = s.pathVerdict(kbRoot, u.Path, "")
				}
			case strings.Contains(a, "::") && !strings.ContainsAny(a, " \t"):
				filePart, _, _ := strings.Cut(a, "::")
				if strings.ContainsAny(filePart, "/.") {
					_, projRoot, _, baseRef, _ := resolveProjectTarget(kbRoot, contractID, pf.Components, s.cfg)
					if projRoot != "" {
						v = s.pathVerdict(projRoot, filePart, baseRef)
					}
				}
			default:
				continue
			}
			if v.grade == refDead {
				out = append(out, advFinding("PYLON082", rel,
					fmt.Sprintf("contract %s assumption %s is stale (%s); re-prove the claim or re-point the assumption", contractID, a, v.reason)))
			}
		}
	}
	return out
}
