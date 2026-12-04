// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	mdLinkTargetRe = regexp.MustCompile(`(\[[^\]]+\]\()([^)\s]+)((?:\s+[^)]*)?\))`)
	fmLinkKeyRe    = regexp.MustCompile(`^(links|supersedes):[ \t]*(.*)$`)
	fmTokenRe      = regexp.MustCompile(`[^\s,\[\]"'#]+(?:#[^\s,\[\]"']+)?`)
)

// rebaseRelativeLinksOnMove rewrites relative file links in frontmatter and
// markdown body when a document moves from oldRel to newRel within kbRoot.
func rebaseRelativeLinksOnMove(kbRoot, oldRel, newRel, content string) string {
	oldDir := filepath.Dir(filepath.FromSlash(oldRel))
	newDir := filepath.Dir(filepath.FromSlash(newRel))
	if oldDir == newDir {
		return content
	}
	out, _ := rewriteDocRelativeLinks(content, func(target string) (string, bool) {
		return rewriteRelativeTarget(target, func(pathPart string) (string, bool) {
			resolved := filepath.Clean(filepath.Join(kbRoot, oldDir, filepath.FromSlash(pathPart)))
			if !isWithinRoot(kbRoot, resolved) || !pathExists(resolved) {
				return "", false
			}
			rebased, err := filepath.Rel(filepath.Join(kbRoot, newDir), resolved)
			if err != nil {
				return "", false
			}
			return filepath.ToSlash(rebased), true
		})
	})
	return out
}

// fixBrokenRelativeLinks repairs broken relative links (e.g. after a manual
// archive move) by checking one or two directory-depth adjustments within kbRoot.
func fixBrokenRelativeLinks(kbRoot, rel, content string) (string, bool) {
	curDir := filepath.Dir(filepath.FromSlash(rel))
	curAbsDir := filepath.Join(kbRoot, curDir)
	return rewriteDocRelativeLinks(content, func(target string) (string, bool) {
		return rewriteRelativeTarget(target, func(pathPart string) (string, bool) {
			resolved := filepath.Clean(filepath.Join(curAbsDir, filepath.FromSlash(pathPart)))
			if isWithinRoot(kbRoot, resolved) && pathExists(resolved) {
				return "", false
			}
			candidates := []string{
				"../" + pathPart,
				"../../" + pathPart,
			}
			if strings.HasPrefix(pathPart, "../") {
				candidates = append(candidates, strings.TrimPrefix(pathPart, "../"))
			}
			if strings.HasPrefix(pathPart, "../../") {
				candidates = append(candidates, strings.TrimPrefix(pathPart, "../../"))
			}
			for _, cand := range candidates {
				candResolved := filepath.Clean(filepath.Join(curAbsDir, filepath.FromSlash(cand)))
				if !isWithinRoot(kbRoot, candResolved) || !pathExists(candResolved) {
					continue
				}
				fixed, err := filepath.Rel(curAbsDir, candResolved)
				if err != nil {
					continue
				}
				return filepath.ToSlash(fixed), true
			}
			return "", false
		})
	})
}

func rewriteRelativeTarget(target string, resolveFn func(pathPart string) (string, bool)) (string, bool) {
	if target == "" || strings.HasPrefix(target, "/") || strings.HasPrefix(target, "#") ||
		strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
		return target, false
	}
	pathPart, frag, hasFrag := strings.Cut(target, "#")
	if pathPart == "" {
		return target, false
	}
	newPath, ok := resolveFn(pathPart)
	if !ok || newPath == pathPart {
		return target, false
	}
	if hasFrag {
		newPath += "#" + frag
	}
	return newPath, true
}

func rewriteDocRelativeLinks(content string, rewriteFn func(string) (string, bool)) (string, bool) {
	changed := false
	fmLoc := frontBlockRe.FindStringIndex(content)
	var fm, body string
	if fmLoc != nil {
		fm = content[:fmLoc[1]]
		body = content[fmLoc[1]:]
		var fmChanged bool
		fm, fmChanged = rewriteFrontmatterLinks(fm, rewriteFn)
		changed = changed || fmChanged
	} else {
		body = content
	}
	body, bodyChanged := rewriteMarkdownBodyLinks(body, rewriteFn)
	changed = changed || bodyChanged
	if !changed {
		return content, false
	}
	return fm + body, true
}

func rewriteFrontmatterLinks(fm string, rewriteFn func(string) (string, bool)) (string, bool) {
	lines := strings.Split(fm, "\n")
	changed := false
	inList := false
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "---" || trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if m := fmLinkKeyRe.FindStringSubmatch(line); m != nil {
			val := strings.TrimSpace(m[2])
			inList = val == "" || strings.HasPrefix(val, "#")
			if !inList {
				updated, ok := rewriteLineTokens(line[len(m[1])+1:], rewriteFn)
				if ok {
					lines[i] = line[:len(m[1])+1] + updated
					changed = true
				}
			}
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			inList = false
			continue
		}
		if inList && strings.HasPrefix(trim, "- ") {
			dashIdx := strings.Index(line, "- ")
			updated, ok := rewriteLineTokens(line[dashIdx+2:], rewriteFn)
			if ok {
				lines[i] = line[:dashIdx+2] + updated
				changed = true
			}
		}
	}
	if !changed {
		return fm, false
	}
	return strings.Join(lines, "\n"), true
}

func rewriteLineTokens(segment string, rewriteFn func(string) (string, bool)) (string, bool) {
	changed := false
	out := fmTokenRe.ReplaceAllStringFunc(segment, func(tok string) string {
		if updated, ok := rewriteFn(tok); ok {
			changed = true
			return updated
		}
		return tok
	})
	return out, changed
}

func rewriteMarkdownBodyLinks(body string, rewriteFn func(string) (string, bool)) (string, bool) {
	lines := strings.Split(body, "\n")
	changed := false
	inFence := false
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		updated := mdLinkTargetRe.ReplaceAllStringFunc(line, func(match string) string {
			m := mdLinkTargetRe.FindStringSubmatch(match)
			if len(m) != 4 {
				return match
			}
			if newTarget, ok := rewriteFn(m[2]); ok {
				changed = true
				return m[1] + newTarget + m[3]
			}
			return match
		})
		lines[i] = updated
	}
	if !changed {
		return body, false
	}
	return strings.Join(lines, "\n"), true
}

func isWithinRoot(kbRoot, target string) bool {
	rel, err := filepath.Rel(kbRoot, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
