// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/estebanforge/pylons/cli/internal/resolve"
	"gopkg.in/yaml.v3"
)

// pylon import adopts existing markdown into the ledger: it grafts
// the type template's frontmatter onto a verbatim body. Dry-run is
// the default because scaffolding writes ledger state; --write
// applies. Valid frontmatter skips, unparseable frontmatter refuses,
// and nothing valid is ever guessed. --profile okf maps Open
// Knowledge Format records instead: the records are adopted, the
// format's permissiveness is not.
func cmdImport(kbRoot string, apply bool, docType, name, profile string, sources []string) int {
	if len(sources) == 0 {
		fmt.Fprintln(os.Stderr, "pylon: import requires at least one markdown file")
		return 2
	}
	if profile == "" {
		if spec := newDocSpec(docType); spec == nil {
			names := make([]string, 0, len(newDocTypes))
			for _, d := range newDocTypes {
				names = append(names, d.typ)
			}
			fmt.Fprintf(os.Stderr, "pylon: unknown document type %q; valid types: %s\n", docType, strings.Join(names, ", "))
			return 2
		}
	} else if docType != "" && newDocSpec(docType) == nil {
		names := make([]string, 0, len(newDocTypes))
		for _, d := range newDocTypes {
			names = append(names, d.typ)
		}
		fmt.Fprintf(os.Stderr, "pylon: unknown document type %q; valid types: %s\n", docType, strings.Join(names, ", "))
		return 2
	}
	if name != "" {
		if len(sources) > 1 {
			fmt.Fprintln(os.Stderr, "pylon: --name applies to a single source file")
			return 2
		}
		if !isSlugName(name) {
			fmt.Fprintln(os.Stderr, "pylon: the --name must be kebab-case (lowercase letters, digits, dashes)")
			return 2
		}
	}
	failures := 0
	for _, src := range sources {
		data, err := os.ReadFile(src)
		if err != nil {
			fmt.Printf("unreadable %s: %v\n", src, err)
			failures++
			continue
		}
		body := string(data)
		if profile == "okf" {
			okfm, ok := okfMap(body, docType)
			if !ok {
				fmt.Printf("refused %s (%s)\n", src, okfm.reason)
				failures++
				continue
			}
			body = okfm.rest
			spec := newDocSpec(okfm.typ)
			base := name
			if base == "" {
				base = strings.TrimSuffix(filepath.Base(src), ".md")
			}
			if spec.dated {
				base = importToday() + "-" + base
			}
			if spec.typ == "plan" && !hasPlanPrefix(base) {
				fmt.Printf("refused %s (plan names need a feature-, refactor-, chore-, docs-, or perf- prefix; pass --name)\n", src)
				failures++
				continue
			}
			title := okfm.title
			if title == "" || !isPlainTitle(title) {
				title = headingTitle(body)
			}
			if title == "" || !isPlainTitle(title) {
				title = humanizeName(base)
			}
			rel := spec.dir + "/" + base + ".md"
			if !apply {
				fmt.Printf("would write %s (okf %s -> %s, %s) from %s\n", rel, okfm.rawType, spec.typ, okfStatusPart(okfm.rawStatus, okfm.status), src)
				continue
			}
			if err := importWriteDoc(kbRoot, src, rel, spec, title, okfm.status, okfm.extra, okfm.block+body, base); err != nil {
				fmt.Printf("%s", err.Error())
				failures++
				continue
			}
			fmt.Printf("wrote %s (okf %s -> %s, %s)\n", rel, okfm.rawType, spec.typ, okfStatusPart(okfm.rawStatus, okfm.status))
			continue
		}
		if strings.HasPrefix(body, "---\n") {
			var meta resolve.DocMeta
			if resolve.ParseDocMeta(body, &meta) && meta.Title != "" && meta.Type != "" {
				fmt.Printf("skipped %s (already carries frontmatter)\n", src)
			} else {
				fmt.Printf("refused %s (unparseable frontmatter block; fix it or strip it)\n", src)
				failures++
			}
			continue
		}
		spec := newDocSpec(docType)
		base := name
		if base == "" {
			base = strings.TrimSuffix(filepath.Base(src), ".md")
		}
		if spec.dated {
			base = importToday() + "-" + base
		}
		if spec.typ == "plan" && !hasPlanPrefix(base) {
			fmt.Printf("refused %s (plan names need a feature-, refactor-, chore-, docs-, or perf- prefix; pass --name)\n", src)
			failures++
			continue
		}
		title := headingTitle(body)
		if title == "" || !isPlainTitle(title) {
			title = humanizeName(base)
		}
		rel := spec.dir + "/" + base + ".md"
		if !apply {
			fmt.Printf("would write %s (%s, %s) from %s\n", rel, spec.typ, spec.status, src)
			continue
		}
		if err := importWriteDoc(kbRoot, src, rel, spec, title, "", nil, body, base); err != nil {
			fmt.Printf("%s", err.Error())
			failures++
			continue
		}
		fmt.Printf("wrote %s (%s, %s)\n", rel, spec.typ, spec.status)
	}
	if !apply {
		fmt.Println("dry run; rerun with --write to apply")
		return 0
	}
	if failures > 0 {
		return 1
	}
	return 0
}

// okfStatusPart renders the status half of the import line. A status
// that lands unchanged shows once, so active never reads as a mapping.
func okfStatusPart(rawStatus, finalStatus string) string {
	if rawStatus == "" || rawStatus == finalStatus {
		return finalStatus
	}
	return rawStatus + " -> " + finalStatus
}

// newDocSpec returns the newDocTypes entry for a type name, or nil.
func newDocSpec(typ string) *newDocType {
	for i := range newDocTypes {
		if newDocTypes[i].typ == typ {
			return &newDocTypes[i]
		}
	}
	return nil
}

// importWriteDoc grafts the template frontmatter and writes the
// target. Returned errors are pre-rendered import-refusal lines.
func importWriteDoc(kbRoot, src, rel string, spec *newDocType, title, status string, extra []string, body, base string) error {
	tmpl, err := readAnnotationInput(filepath.Join(kbRoot, "templates", spec.template+".md"))
	if err != nil {
		return fmt.Errorf("refused %s (the %s template is unreadable: %v)\n", src, spec.typ, err)
	}
	out, err := importGraft(string(tmpl), body, spec, title, status, extra, false)
	if err != nil {
		return fmt.Errorf("refused %s (the %s template is malformed: %v)\n", src, spec.typ, err)
	}
	target := filepath.Join(kbRoot, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %v\n", filepath.Dir(rel), err)
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("refused %s (%s already exists; nothing was overwritten)\n", src, rel)
		}
		return fmt.Errorf("cannot write %s: %v\n", rel, err)
	}
	if _, err := f.WriteString(out); err != nil {
		f.Close()
		return fmt.Errorf("cannot write %s: %v\n", rel, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("cannot write %s: %v\n", rel, err)
	}
	return nil
}

// okfTypeMap is the fixed OKF 0.2 type table. Unknown values land as
// reference with the original recorded in the body block.
var okfTypeMap = map[string]string{
	"concept":   "domain-entity",
	"decision":  "decision",
	"plan":      "plan",
	"reference": "reference",
}

// okfMapped carries one source's mapping result. reason is set when
// ok is false; block is the fenced counterpart-less-keys record.
type okfMapped struct {
	typ, title, status, rawType, rawStatus string
	extra                                  []string
	block, rest, reason                    string
	leftovers                              yaml.Node
	ok                                     bool
}

// record and recordNode collect a counterpart-less key: the value
// node goes into the block verbatim, so dates, versions, and quoting
// survive the round trip.
func (m *okfMapped) record(key string, val *yaml.Node) {
	m.recordNode(key, val)
}

// okfMap parses an OKF frontmatter block onto the ledger schema. The
// type table picks the ledger type (--type overrides it), draft maps
// to proposed only where the target zone allows that status, any
// other declared status falls to the type default and is recorded,
// description and tags pass through where the type knows them, and
// every key with no ledger counterpart is returned in the fenced
// block as the original yaml nodes, so provenance stays verbatim.
// Nothing is invented and nothing drops silently.
func okfMap(body, typeOverride string) (okfMapped, bool) {
	var m okfMapped
	if !strings.HasPrefix(body, "---\n") {
		m.reason = "an OKF document carries a frontmatter block; drop --profile okf to adopt bare markdown"
		return m, false
	}
	rest := body[4:]
	end := -1
	off := 0
	for {
		nl := strings.IndexByte(rest[off:], '\n')
		if nl < 0 {
			break
		}
		if strings.TrimRight(rest[off:off+nl], " \t") == "---" {
			end = off
			break
		}
		off += nl + 1
	}
	if end < 0 {
		m.reason = "the OKF frontmatter block never closes"
		return m, false
	}
	fm := rest[:end]
	m.rest = strings.TrimLeft(rest[end+4:], "\n")
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(fm), &root); err != nil {
		m.reason = "the OKF frontmatter block is unparseable YAML"
		return m, false
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		m.reason = "the OKF frontmatter must be a yaml mapping"
		return m, false
	}
	type pair struct {
		key string
		val *yaml.Node
	}
	rawType := ""
	var pairs []pair
	top := root.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		kn, vn := top.Content[i], top.Content[i+1]
		if kn.Value == "type" {
			if vn.Kind == yaml.ScalarNode {
				rawType = vn.Value
				continue
			}
			m.reason = "the OKF frontmatter needs a string type key"
			return m, false
		}
		pairs = append(pairs, pair{kn.Value, vn})
	}
	if rawType == "" {
		m.reason = "the OKF frontmatter needs a string type key"
		return m, false
	}
	m.rawType = rawType
	if typeOverride != "" {
		m.typ = typeOverride
		if rawType != typeOverride {
			m.record("type", &yaml.Node{Kind: yaml.ScalarNode, Value: rawType, Tag: "!!str"})
		}
	} else if mapped, known := okfTypeMap[rawType]; known {
		m.typ = mapped
	} else {
		m.typ = "reference"
		m.record("type", &yaml.Node{Kind: yaml.ScalarNode, Value: rawType, Tag: "!!str"})
	}
	spec := newDocSpec(m.typ)
	for _, p := range pairs {
		switch p.key {
		case "status":
			if p.val.Kind != yaml.ScalarNode {
				m.recordNode(p.key, p.val)
				continue
			}
			m.rawStatus = p.val.Value
			if m.rawStatus == "draft" && strings.Contains(spec.dir, "proposals") {
				m.status = "proposed"
			} else if m.rawStatus != spec.status {
				m.status = spec.status
				m.recordNode(p.key, p.val)
			}
		case "title":
			if s, isStr := scalarText(p.val); isStr && s != "" {
				m.title = s
			} else {
				m.recordNode(p.key, p.val)
			}
		case "description":
			if s, isStr := scalarText(p.val); isStr {
				m.extra = append(m.extra, okfFmLines("description", s)...)
			} else {
				m.recordNode(p.key, p.val)
			}
		case "tags":
			if p.val.Kind == yaml.SequenceNode {
				m.extra = append(m.extra, okfFmLines("tags", nodeStrings(p.val))...)
			} else {
				m.recordNode(p.key, p.val)
			}
		case "sources":
			if !typeKnowsKey(spec.typ, "sources") {
				m.recordNode(p.key, p.val)
				continue
			}
			kept := []string{}
			full := false
			if p.val.Kind == yaml.SequenceNode {
				for _, entry := range p.val.Content {
					res, fields := sourceResource(entry)
					if res == "" || fields {
						full = true
						continue
					}
					kept = append(kept, res)
				}
			} else {
				full = true
			}
			if len(kept) > 0 {
				m.extra = append(m.extra, okfFmLines("sources", kept)...)
			}
			if full {
				m.recordNode(p.key, p.val)
			}
		default:
			m.recordNode(p.key, p.val)
		}
	}
	m.block = okfBlock(&m.leftovers)
	m.status = m.resolveStatus(spec)
	m.ok = true
	return m, true
}

// record and recordNode collect a counterpart-less key: the value
// node goes into the block verbatim, so dates, versions, and quoting
// survive the round trip.
func (m *okfMapped) recordNode(key string, val *yaml.Node) {
	if m.leftovers.Kind == 0 {
		m.leftovers = yaml.Node{Kind: yaml.MappingNode}
	}
	kn := &yaml.Node{Kind: yaml.ScalarNode, Value: key, Tag: "!!str"}
	m.leftovers.Content = append(m.leftovers.Content, kn, val)
}

// resolveStatus settles the written status: the mapping result when
// one applied, else the type's default.
func (m *okfMapped) resolveStatus(spec *newDocType) string {
	if m.status != "" {
		return m.status
	}
	return spec.status
}

// scalarText reads a plain scalar value from a node.
func scalarText(n *yaml.Node) (string, bool) {
	if n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return "", false
	}
	return n.Value, true
}

// nodeStrings decodes a sequence of scalar nodes.
func nodeStrings(n *yaml.Node) []string {
	out := make([]string, 0, len(n.Content))
	for _, item := range n.Content {
		if s, ok := scalarText(item); ok {
			out = append(out, s)
		}
	}
	return out
}

// sourceResource reads a sources entry: the resource value plus
// whether the entry carries anything else, which sends the whole
// original list to the recorded block.
func sourceResource(entry *yaml.Node) (resource string, more bool) {
	if entry.Kind != yaml.MappingNode {
		return "", true
	}
	for i := 0; i+1 < len(entry.Content); i += 2 {
		if entry.Content[i].Value == "resource" {
			if s, ok := scalarText(entry.Content[i+1]); ok {
				resource = s
			} else {
				more = true
			}
			continue
		}
		more = true
	}
	return resource, more
}

// typeKnowsKey reports whether the type's frontmatter schema carries
// a key; an unknown key would advise on every import, so the value
// goes to the recorded block instead.
func typeKnowsKey(typ, key string) bool {
	for _, k := range resolve.TemplateKeys[typ] {
		if k == key {
			return true
		}
	}
	return false
}

// okfFmLines renders one frontmatter key through the yaml encoder, so
// quoting and list shapes stay valid whatever the source carried.
func okfFmLines(key string, val any) []string {
	b, err := yaml.Marshal(map[string]any{key: val})
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// okfBlock renders the counterpart-less keys as one fenced yaml block
// for the top of the body: recorded, never trusted, never dropped.
// The fence widens when a recorded value would close it early.
func okfBlock(top *yaml.Node) string {
	if len(top.Content) == 0 {
		return ""
	}
	b, err := yaml.Marshal(top)
	if err != nil {
		return ""
	}
	fence := "```"
	if strings.Contains(string(b), fence) {
		fence = "````"
	}
	return "OKF keys without a ledger counterpart:\n\n" + fence + "yaml\n" + string(b) + fence + "\n\n"
}

// importGraft keeps the template's frontmatter block and swaps its
// body for the imported document, so fillNewFrontMatter can fill the
// mechanical keys over exactly the schema the template declares.
func importGraft(template, body string, spec *newDocType, title, status string, extra []string, placeholders bool) (string, error) {
	rest := template[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", newMissingKeyError
	}
	fm := rest[:end]
	if len(extra) > 0 {
		fm = replaceExtraKeys(fm, extra)
	}
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return fillNewFrontMatter("---\n"+fm+"\n---\n"+body, spec, title, status, placeholders)
}

// replaceExtraKeys drops the template's own lines for any key the
// importer supplies, continuation lines included, then appends the
// supplied lines: a written document carries one of each key.
func replaceExtraKeys(fm string, extra []string) string {
	supplied := map[string]bool{}
	for _, line := range extra {
		if k, _, ok := topKey(line); ok {
			supplied[k] = true
		}
	}
	var kept []string
	inDropped := false
	for line := range strings.SplitSeq(fm, "\n") {
		if k, _, isTop := topKey(line); isTop {
			inDropped = supplied[k]
		}
		if !inDropped {
			kept = append(kept, line)
		}
	}
	return strings.Join(append(kept, extra...), "\n")
}

func importToday() string {
	return time.Now().Format("2006-01-02")
}

func headingTitle(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(line[2:])
		}
	}
	return ""
}

func hasPlanPrefix(name string) bool {
	for _, p := range newPlanPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
