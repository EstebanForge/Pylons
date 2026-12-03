// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"bytes"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/estebanforge/pylons/cli/internal/report"
	"github.com/estebanforge/pylons/cli/internal/resolve"
	"gopkg.in/yaml.v3"
)

type historyDiffEntry struct {
	status  string
	oldPath string
	newPath string
}

// HistoryRulesIndex evaluates history-aware rules between HEAD and the
// git index so unstaged working-tree edits (such as lint --fix) are ignored.
func HistoryRulesIndex(kbRoot string) []report.Finding {
	if _, err := resolve.GitRun(kbRoot, nil, "rev-parse", "--verify", "HEAD"); err != nil {
		// Unborn HEAD has no prior state to compare against.
		return nil
	}
	out, err := resolve.GitRun(kbRoot, nil, "diff", "--cached", "--name-status", "-z", "-M", "--relative")
	if err != nil {
		return []report.Finding{errFinding("PYLON001", "manifests/pylons.yaml", 1,
			"history rules failed to inspect staged index: "+err.Error())}
	}
	entries := parseNameStatusZ(out)
	return evaluateHistoryEntries(
		entries,
		func(rel string) (string, error) { return gitBlobText(kbRoot, "HEAD:./"+rel) },
		func(rel string) (string, error) { return gitBlobText(kbRoot, ":./"+rel) },
	)
}

// HistoryRulesRange evaluates history-aware rules between base and HEAD
// for CI checks.
func HistoryRulesRange(kbRoot, base string) []report.Finding {
	if strings.TrimSpace(base) == "" {
		base = "origin/main"
	}
	if _, err := resolve.GitRun(kbRoot, nil, "rev-parse", "--verify", base); err != nil {
		return []report.Finding{advisoryFinding("PYLON063", "manifests/pylons.yaml", 1,
			"the history check could not run: base "+base+" is unreadable; pin --base to a reachable ref")}
	}
	out, err := resolve.GitRun(kbRoot, nil, "diff", "--name-status", "-z", "-M", "--relative", base+"...HEAD")
	if err != nil {
		return []report.Finding{errFinding("PYLON001", "manifests/pylons.yaml", 1,
			"history rules failed to inspect range "+base+"...HEAD: "+err.Error())}
	}
	entries := parseNameStatusZ(out)
	return evaluateHistoryEntries(
		entries,
		func(rel string) (string, error) { return gitBlobText(kbRoot, base+":./"+rel) },
		func(rel string) (string, error) { return gitBlobText(kbRoot, "HEAD:./"+rel) },
	)
}

func gitBlobText(kbRoot, spec string) (string, error) {
	out, err := resolve.GitRun(kbRoot, nil, "show", spec)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func parseNameStatusZ(raw []byte) []historyDiffEntry {
	parts := bytes.Split(raw, []byte{0})
	var entries []historyDiffEntry
	for i := 0; i < len(parts); i++ {
		status := string(parts[i])
		if status == "" {
			continue
		}
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			if i+2 >= len(parts) {
				break
			}
			entries = append(entries, historyDiffEntry{
				status:  status,
				oldPath: filepath.ToSlash(string(parts[i+1])),
				newPath: filepath.ToSlash(string(parts[i+2])),
			})
			i += 2
			continue
		}
		if i+1 >= len(parts) {
			break
		}
		p := filepath.ToSlash(string(parts[i+1]))
		entries = append(entries, historyDiffEntry{
			status:  status,
			oldPath: p,
			newPath: p,
		})
		i++
	}
	return entries
}

func isHistoryTrackedMarkdown(rel string) bool {
	if !strings.HasSuffix(rel, ".md") || strings.HasPrefix(rel, "templates/") {
		return false
	}
	base := filepath.Base(rel)
	if base == "README.md" || base == "AGENTS.md" {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if strings.HasPrefix(seg, "_") {
			return false
		}
	}
	return true
}

func evaluateHistoryEntries(entries []historyDiffEntry, readOld, readNew func(string) (string, error)) []report.Finding {
	var findings []report.Finding
	// Supersedes refs declared by decisions added in the same diff. A
	// successor that names its predecessor sanctions deleting it: the
	// tree keeps only the live truth, git keeps the history.
	var successorRefs []string
	for _, e := range entries {
		if e.status != "A" {
			continue
		}
		if zone, _, _ := strings.Cut(e.newPath, "/"); zone != "decisions" || !isHistoryTrackedMarkdown(e.newPath) {
			continue
		}
		content, err := readNew(e.newPath)
		if err != nil {
			continue
		}
		var meta resolve.DocMeta
		if resolve.ParseDocMeta(content, &meta) {
			successorRefs = append(successorRefs, meta.Supersedes...)
		}
	}
	for _, e := range entries {
		if e.status == "A" || strings.HasPrefix(e.status, "C") {
			continue
		}
		if !isHistoryTrackedMarkdown(e.oldPath) {
			continue
		}
		oldContent, err := readOld(e.oldPath)
		if err != nil {
			findings = append(findings, errFinding("PYLON001", e.oldPath, 1,
				"history rules failed to read prior revision: "+err.Error()))
			continue
		}
		var oldMeta resolve.DocMeta
		okOld := resolve.ParseDocMeta(oldContent, &oldMeta)
		oldZone, _, _ := strings.Cut(e.oldPath, "/")

		if e.status == "D" {
			if okOld && oldZone == "decisions" && oldMeta.Status == "accepted" && !supersedesSanctions(e.oldPath, successorRefs) {
				findings = append(findings, errFinding("PYLON074", e.oldPath, 1,
					"accepted decision was deleted without a superseding decision in the same change; add the successor with supersedes: naming this file"))
			}
			if oldZone == "quirks" {
				findings = append(findings, errFinding("PYLON075", e.oldPath, 1,
					"quirk was deleted; quirks are append-only"))
			}
			continue
		}

		if e.status != "M" && !strings.HasPrefix(e.status, "R") {
			continue
		}
		if !isHistoryTrackedMarkdown(e.newPath) {
			continue
		}
		newContent, err := readNew(e.newPath)
		if err != nil {
			findings = append(findings, errFinding("PYLON001", e.newPath, 1,
				"history rules failed to read staged/current revision: "+err.Error()))
			continue
		}
		var newMeta resolve.DocMeta
		okNew := resolve.ParseDocMeta(newContent, &newMeta)
		newZone, _, _ := strings.Cut(e.newPath, "/")

		if okOld && oldZone == "decisions" && oldMeta.Status == "accepted" {
			if !decisionEditAllowed(e.oldPath, e.newPath, oldContent, newContent) {
				findings = append(findings, errFinding("PYLON074", e.newPath, 1,
					"accepted decision was edited in place; only status and updated may change, plus insert-only body reflow"))
			}
		}

		if oldZone == "quirks" && !quirkAppendOnly(oldContent, newContent) {
			findings = append(findings, errFinding("PYLON075", e.newPath, 1,
				"quirk body was rewritten or truncated; quirks are append-only"))
		}

		if okOld && okNew && oldZone == newZone && oldMeta.Status != "" && newMeta.Status != "" && oldMeta.Status != newMeta.Status {
			if zoneEdges, known := statusTransitions[newZone]; known {
				// A HEAD status outside the zone's closed set predates the
				// vocabulary; moving it to a legal status is a repair, not a
				// transition, and must not be unmaskable debt.
				if !isLegacyRepair(newZone, oldMeta.Status, newMeta.Status) && !slices.Contains(zoneEdges[oldMeta.Status], newMeta.Status) {
					findings = append(findings, errFinding("PYLON076", e.newPath, 1,
						"invalid status transition "+oldMeta.Status+" -> "+newMeta.Status+" for "+newZone+"/"))
				}
			}
		}
	}
	return findings
}

// isLegacyRepair reports whether a status change repairs a HEAD status
// that predates the zone's closed set: any move to a legal status is
// allowed because no transition edge can exist for an illegal status.
func isLegacyRepair(zone, from, to string) bool {
	return slices.Contains(allowedStatuses[zone], to) && !slices.Contains(allowedStatuses[zone], from)
}

func decisionEditAllowed(oldPath, newPath, oldContent, newContent string) bool {
	if oldPath != newPath {
		return false
	}
	oldBody := strings.TrimRight(resolve.WithoutFrontMatter(oldContent), "\r\n")
	newBody := strings.TrimRight(resolve.WithoutFrontMatter(newContent), "\r\n")
	if oldBody != newBody && !insertOnlyBody(oldBody, newBody) {
		return false
	}
	oldMap, okOld := parseRawFrontMatterMap(oldContent)
	newMap, okNew := parseRawFrontMatterMap(newContent)
	if !okOld || !okNew {
		return false
	}
	delete(oldMap, "status")
	delete(oldMap, "updated")
	delete(newMap, "status")
	delete(newMap, "updated")
	// Keys the current vocabulary no longer declares are dead weight the
	// engine stopped reading (retired keys, legacy exports). Dropping
	// them is a schema repair, not a content edit; editing a known key
	// stays blocked.
	known := map[string]bool{}
	for _, key := range resolve.TemplateKeys["decision"] {
		known[key] = true
	}
	for _, m := range []map[string]any{oldMap, newMap} {
		for key := range m {
			if !known[key] {
				delete(m, key)
			}
		}
	}
	return reflect.DeepEqual(oldMap, newMap)
}

// supersedesSanctions reports whether any successor supersedes ref
// names the deleted decision. Refs may be zone-relative paths, bare
// file names, or slugs without the .md suffix, mirroring the resolution
// order the supersedes link check accepts.
func supersedesSanctions(oldRel string, refs []string) bool {
	oldRel = filepath.ToSlash(oldRel)
	oldStem := strings.TrimSuffix(oldRel, ".md")
	zone, _, _ := strings.Cut(oldRel, "/")
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		ref = strings.TrimSuffix(filepath.ToSlash(ref), ".md")
		if ref == oldRel || ref == oldStem {
			return true
		}
		if filepath.ToSlash(filepath.Join(zone, ref)) == oldStem {
			return true
		}
	}
	return false
}

func parseRawFrontMatterMap(content string) (map[string]any, bool) {
	inner := resolve.ExtractFrontMatter(content)
	if inner == "" {
		return nil, false
	}
	m := map[string]any{}
	if err := yaml.Unmarshal([]byte(inner), &m); err != nil {
		return nil, false
	}
	return m, true
}

func quirkAppendOnly(oldContent, newContent string) bool {
	oldTrim := strings.TrimRight(resolve.WithoutFrontMatter(oldContent), " \t\r\n")
	newTrim := strings.TrimRight(resolve.WithoutFrontMatter(newContent), " \t\r\n")
	if strings.HasPrefix(newTrim, oldTrim) {
		if oldTrim == "" || len(newTrim) == len(oldTrim) {
			return true
		}
		if addsHiddenComment(oldTrim, newTrim) {
			return false
		}
		next := newTrim[len(oldTrim)]
		return next == '\n' || next == '\r'
	}
	return insertOnlyBody(oldTrim, newTrim)
}

// addsHiddenComment reports whether the new text introduces an HTML
// comment the old text lacked: a rewrite can hide the original body
// inside one while every word still survives in order.
func addsHiddenComment(oldBody, newBody string) bool {
	return strings.Contains(newBody, "<!--") && !strings.Contains(oldBody, "<!--")
}

// insertOnlyBody reports whether the old body survives intact inside
// the new one: every old word still appears, in order, ignoring case
// and whitespace. Reflow, sentence splits, link wraps, and appended
// sections are legal; deleting or moving existing words is not. This
// is what keeps the history law meaningful under controlled-language
// repairs: the original observation can never be erased or reordered,
// only carried forward. Known limits, accepted by design: punctuation
// and single-symbol edits are invisible (a flipped comparison
// operator passes), and contradicting text prepended before the
// intact body passes too — both stay visible in any diff. Hiding old
// text in an HTML comment the old body lacked is refused.
func insertOnlyBody(oldBody, newBody string) bool {
	if addsHiddenComment(oldBody, newBody) {
		return false
	}
	newWords := wordTokens(newBody)
	i := 0
	for _, w := range wordTokens(oldBody) {
		for i < len(newWords) && newWords[i] != w {
			i++
		}
		if i == len(newWords) {
			return false
		}
		i++
	}
	return true
}

func wordTokens(body string) []string {
	return tokenRe.FindAllString(strings.ToLower(body), -1)
}

var tokenRe = regexp.MustCompile(`[\p{L}\p{N}_]+`)
