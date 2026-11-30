// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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
	kbRoot   string
	cfg      config.Config
	verdicts map[string]refVerdict
	noHist   map[string]bool
}

// NewRefStaleness builds the classifier for one ledger.
func NewRefStaleness(kbRoot string, cfg config.Config) *RefStaleness {
	return &RefStaleness{
		kbRoot:   resolve.EvalRoot(kbRoot),
		cfg:      cfg,
		verdicts: map[string]refVerdict{},
		noHist:   map[string]bool{},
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
		raw := strings.TrimRight(m, ".,;:!?")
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
	if s.historyHas(root, ref, "-S"+sym, u.Path) {
		return refVerdict{refDead, "symbol existed in " + u.Path + " history and is gone"}
	}
	return unknown("no history proof")
}

func (s *RefStaleness) pathVerdict(root, path, ref string) refVerdict {
	unknown := func(reason string) refVerdict { return refVerdict{refUnknown, reason} }
	if _, ok := resolve.SafeJoin(root, path); !ok {
		return unknown("unsafe path")
	}
	if s.pathExists(root, path, ref) {
		return refVerdict{refVerified, "exists"}
	}
	if s.historyHas(root, ref, "", path) {
		return refVerdict{refDead, "existed in history and is gone"}
	}
	return unknown("no history proof")
}

// pathExists reports the file present at ref (or in the working tree
// when no ref applies), through the same resolver contracts use.
func (s *RefStaleness) pathExists(root, path, ref string) bool {
	reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{
		ExtDir: filepath.Join(s.kbRoot, "extensions"),
		Ref:    ref,
	})
	return reg.Resolve(root, resolve.KindFile, path).Resolved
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
	no := err != nil || strings.TrimSpace(string(out)) == "true"
	s.noHist[root] = no
	return no
}

// scanReferenceStaleness runs the classifier over walked documents
// and emits one advisory per document holding dead references.
func scanReferenceStaleness(kbRoot string, rawDocs []corpusDoc, cfg config.Config, allowExternal bool) []report.Finding {
	s := NewRefStaleness(kbRoot, cfg)
	var out []report.Finding
	for _, d := range rawDocs {
		_, dead, _, names := s.Classify(d.content)
		if dead == 0 {
			continue
		}
		out = append(out, advFinding("PYLON071", d.rel,
			fmt.Sprintf("%d stale reference(s): %s", dead, strings.Join(names, "; "))))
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
		changed = stagedMarkdownFiles(kbRoot)
		if len(changed) == 0 {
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
		if strings.HasPrefix(rel, "._") || !strings.Contains(rel, "/") {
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
		if dead == 0 {
			return nil
		}
		out = append(out, advFinding("PYLON071", rel,
			fmt.Sprintf("%d stale reference(s): %s", dead, strings.Join(names, "; "))))
		return nil
	})
	return out
}
