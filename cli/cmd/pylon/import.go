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
			finalStatus := okfm.status
			if finalStatus == "" {
				finalStatus = spec.status
			}
			if !apply {
				fmt.Printf("would write %s (okf %s -> %s, %s) from %s\n", rel, okfm.rawType, spec.typ, okfStatusPart(okfm.rawStatus, finalStatus), src)
				continue
			}
			if err := importWriteDoc(kbRoot, src, rel, spec, title, okfm.status, okfm.extra, okfm.block+body, base); err != nil {
				fmt.Printf("%s", err.Error())
				failures++
				continue
			}
			fmt.Printf("wrote %s (okf %s -> %s, %s)\n", rel, okfm.rawType, spec.typ, okfStatusPart(okfm.rawStatus, finalStatus))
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

// okfStatusPart renders the status half of the import line: the raw
// status with its mapped result when the record declared one, else
// just the type's default.
func okfStatusPart(rawStatus, finalStatus string) string {
	if rawStatus == "" {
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
	out, err := importGraft(string(tmpl), body, spec, title, status, extra)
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
	ok                                     bool
}

// okfMap parses an OKF frontmatter block onto the ledger schema: the
// type table picks the ledger type (--type overrides it), draft
// becomes proposed, any other status falls to the type default and is
// recorded, sources keep their resource values, description and tags
// pass through, and every key with no ledger counterpart is returned
// in the fenced block. Nothing is invented and nothing drops silently.
func okfMap(body, typeOverride string) (okfMapped, bool) {
	var m okfMapped
	if !strings.HasPrefix(body, "---\n") {
		m.reason = "an OKF document carries a frontmatter block; drop --profile okf to adopt bare markdown"
		return m, false
	}
	rest := body[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		m.reason = "the OKF frontmatter block never closes"
		return m, false
	}
	fm := rest[:end]
	m.rest = rest[end+4:]
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(fm), &raw); err != nil || raw == nil {
		m.reason = "the OKF frontmatter block is unparseable YAML"
		return m, false
	}
	rawType, _ := raw["type"].(string)
	if rawType == "" {
		m.reason = "the OKF frontmatter needs a string type key"
		return m, false
	}
	m.rawType = rawType
	m.rawStatus, _ = raw["status"].(string)
	leftovers := map[string]any{}
	if typeOverride != "" {
		m.typ = typeOverride
		if rawType != typeOverride {
			leftovers["type"] = rawType
		}
	} else if mapped, known := okfTypeMap[rawType]; known {
		m.typ = mapped
	} else {
		m.typ = "reference"
		leftovers["type"] = rawType
	}
	switch m.rawStatus {
	case "draft":
		m.status = "proposed"
	case "":
	default:
		leftovers["status"] = m.rawStatus
	}
	if t, isStr := raw["title"].(string); isStr && t != "" {
		m.title = t
	}
	if s, present := raw["sources"]; present {
		kept := []string{}
		loss := false
		if list, isList := s.([]any); isList {
			for _, e := range list {
				entry, isMap := e.(map[string]any)
				if !isMap {
					loss = true
					continue
				}
				r, hasRes := entry["resource"].(string)
				if !hasRes || r == "" {
					loss = true
					continue
				}
				kept = append(kept, r)
			}
		} else {
			loss = true
		}
		if len(kept) > 0 {
			m.extra = append(m.extra, okfFmLines("sources", kept)...)
		}
		if loss {
			leftovers["sources"] = s
		}
	}
	if d, isStr := raw["description"].(string); isStr {
		m.extra = append(m.extra, okfFmLines("description", d)...)
	} else if _, present := raw["description"]; present {
		leftovers["description"] = raw["description"]
	}
	if _, present := raw["tags"]; present {
		m.extra = append(m.extra, okfFmLines("tags", raw["tags"])...)
	} else if _, present := raw["tags"]; present {
		leftovers["tags"] = raw["tags"]
	}
	delete(raw, "type")
	delete(raw, "status")
	delete(raw, "title")
	delete(raw, "sources")
	delete(raw, "description")
	delete(raw, "tags")
	for k, v := range raw {
		leftovers[k] = v
	}
	m.block = okfBlock(leftovers)
	m.ok = true
	return m, true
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
func okfBlock(leftovers map[string]any) string {
	if len(leftovers) == 0 {
		return ""
	}
	b, err := yaml.Marshal(leftovers)
	if err != nil {
		return ""
	}
	return "OKF keys without a ledger counterpart:\n\n```yaml\n" + string(b) + "```\n\n"
}

// importGraft keeps the template's frontmatter block and swaps its
// body for the imported document, so fillNewFrontMatter can fill the
// mechanical keys over exactly the schema the template declares.
func importGraft(template, body string, spec *newDocType, title, status string, extra []string) (string, error) {
	rest := template[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", newMissingKeyError
	}
	fmTail := ""
	if len(extra) > 0 {
		fmTail = "\n" + strings.Join(extra, "\n")
	}
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return fillNewFrontMatter(template[:4+end]+fmTail+"\n---\n"+body, spec, title, status)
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
