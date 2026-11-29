// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/report"
)

// Invalidation sweep: a live record that still links to, or depends
// on, a dead record (superseded status, superseded_by set, or archived)
// keeps serving a dead premise to every agent that follows the edge.
// One hop only: A linking B never inherits B's dead edges.
func TestLintFlagsDeadPremiseEdges(t *testing.T) {
	kb := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(kb, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	decision := func(title string, links []string) string {
		fm := "---\ntitle: " + title + "\ntype: decision\nstatus: accepted\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\n"
		if len(links) > 0 {
			fm += "links: [" + strings.Join(links, ", ") + "]\n"
		}
		return fm + "tags: []\n---\n\nDecision body.\n"
	}
	pkg := func(name, status string, deps []string) string {
		fm := "---\ntitle: " + name + "\ntype: package\nstatus: " + status + "\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\npackage: " + name + "\n"
		if len(deps) > 0 {
			fm += "depends_on: [" + strings.Join(deps, ", ") + "]\n"
		}
		return fm + "tags: []\n---\n\nPackage body.\n"
	}
	write(filepath.Join("manifests", "pylons.yaml"), "version: 1\nschemes: []\n")
	// Live package depending on a superseded package flags.
	write(filepath.Join("packages", "live-app.md"), pkg("live-app", "active", []string{"dead-lib"}))
	write(filepath.Join("packages", "dead-lib.md"), pkg("dead-lib", "superseded", nil))
	// Live decision linking an archived decision flags.
	write(filepath.Join("decisions", "keeps-going.md"), decision("Keeps going", []string{"decisions/archive/retired.md"}))
	write(filepath.Join("decisions", "archive", "retired.md"), decision("Retired", nil))
	// Two hops: A links B (live), B links dead C. Only B flags.
	write(filepath.Join("decisions", "a-first.md"), decision("A first", []string{"decisions/b-second.md"}))
	write(filepath.Join("decisions", "b-second.md"), decision("B second", []string{"decisions/archive/c-dead.md"}))
	write(filepath.Join("decisions", "archive", "c-dead.md"), decision("C dead", nil))
	// Both docs archived together: silence.
	write(filepath.Join("decisions", "archive", "pair-old.md"), decision("Pair old", []string{"decisions/archive/pair-dep.md"}))
	write(filepath.Join("decisions", "archive", "pair-dep.md"), decision("Pair dep", nil))
	// A dead premise named in prose with no links entry is invisible.
	write(filepath.Join("decisions", "prose-only.md"), decision("Prose only", nil))

	var hits []report.Finding
	for _, f := range Lint(kb, LintOptions{HasCode: false}) {
		if f.RuleID == "PYLON069" {
			hits = append(hits, f)
		}
	}
	byFile := map[string]string{}
	for _, h := range hits {
		if h.Grade != report.GradeAdvisory {
			t.Fatalf("PYLON069 on %s is not advisory: %+v", h.File, h)
		}
		byFile[h.File] = h.Message
	}
	wantHit := map[string]bool{
		filepath.Join("packages", "live-app.md"):     true,
		filepath.Join("decisions", "keeps-going.md"): true,
		filepath.Join("decisions", "b-second.md"):    true,
	}
	if len(hits) != len(wantHit) {
		t.Fatalf("PYLON069 hits = %d (%v), want %d", len(hits), byFile, len(wantHit))
	}
	for rel := range wantHit {
		if _, ok := byFile[rel]; !ok {
			t.Fatalf("PYLON069 missing on %s; got %v", rel, byFile)
		}
	}
	for _, quiet := range []string{
		filepath.Join("decisions", "a-first.md"),
		filepath.Join("decisions", "archive", "pair-old.md"),
		filepath.Join("decisions", "prose-only.md"),
		filepath.Join("decisions", "archive", "retired.md"),
	} {
		if msg, ok := byFile[quiet]; ok {
			t.Fatalf("PYLON069 fired on %s, want silent: %q", quiet, msg)
		}
	}
}

// Supersession pairs name both directions: B carries superseded_by
// naming A, and A's supersedes names B back. A one-sided pair loses
// the replacement chain in one direction.
func TestLintFlagsSupersessionPairMismatch(t *testing.T) {
	kb := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(kb, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join("manifests", "pylons.yaml"), "version: 1\nschemes: []\n")
	// B says superseded_by A; A never names B back: finding on A.
	write(filepath.Join("decisions", "new-way.md"),
		"---\ntitle: New way\ntype: decision\nstatus: accepted\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\nsuperseded_by: [old-way.md]\ntags: []\n---\n\nBody.\n")
	write(filepath.Join("decisions", "old-way.md"),
		"---\ntitle: Old way\ntype: decision\nstatus: superseded\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\ntags: []\n---\n\nBody.\n")
	// Reverse: A supersedes B; B lacks superseded_by: finding on B.
	write(filepath.Join("decisions", "succ-old.md"),
		"---\ntitle: Succ old\ntype: decision\nstatus: superseded\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\nsupersedes: [succ-new.md]\ntags: []\n---\n\nBody.\n")
	write(filepath.Join("decisions", "succ-new.md"),
		"---\ntitle: Succ new\ntype: decision\nstatus: accepted\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\ntags: []\n---\n\nBody.\n")
	// Consistent pair: silence.
	write(filepath.Join("decisions", "pair-new.md"),
		"---\ntitle: Pair new\ntype: decision\nstatus: accepted\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\nsupersedes: [pair-old.md]\ntags: []\n---\n\nBody.\n")
	write(filepath.Join("decisions", "archive", "pair-old.md"),
		"---\ntitle: Pair old\ntype: decision\nstatus: superseded\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\nsuperseded_by: [../pair-new.md]\ntags: []\n---\n\nBody.\n")

	pairHits := map[string]string{}
	for _, f := range Lint(kb, LintOptions{HasCode: false}) {
		if f.RuleID == "PYLON070" {
			pairHits[f.File] = f.Message
		}
	}
	if len(pairHits) != 2 {
		t.Fatalf("PYLON070 hits = %d (%v), want 2", len(pairHits), pairHits)
	}
	if msg, ok := pairHits[filepath.Join("decisions", "old-way.md")]; !ok || !strings.Contains(msg, "new-way.md") {
		t.Fatalf("missing-side finding on old-way.md wrong: %q", msg)
	}
	if msg, ok := pairHits[filepath.Join("decisions", "succ-new.md")]; !ok || !strings.Contains(msg, "succ-old.md") {
		t.Fatalf("missing-side finding on succ-new.md wrong: %q", msg)
	}
	for _, quiet := range []string{filepath.Join("decisions", "pair-new.md"), filepath.Join("decisions", "archive", "pair-old.md")} {
		if msg, ok := pairHits[quiet]; ok {
			t.Fatalf("PYLON070 fired on %s, want silent: %q", quiet, msg)
		}
	}
}

// Resolution edges and live preference: ledger schemes (declared plus
// pylon) resolve, foreign schemes and ambiguous stems do not, fragments
// and queries strip, and a live package outranks its archived twin in
// depends_on resolution.
func TestLintSweepResolutionAndLivePreference(t *testing.T) {
	kb := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(kb, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkg := func(name, status string, deps []string) string {
		fm := "---\ntitle: " + name + "\ntype: package\nstatus: " + status + "\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\npackage: " + name + "\n"
		if len(deps) > 0 {
			fm += "depends_on: [" + strings.Join(deps, ", ") + "]\n"
		}
		return fm + "tags: []\n---\n\nPackage body.\n"
	}
	dec := func(title string, links []string) string {
		fm := "---\ntitle: " + title + "\ntype: decision\nstatus: accepted\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\n"
		if len(links) > 0 {
			fm += "links: [" + strings.Join(links, ", ") + "]\n"
		}
		return fm + "tags: []\n---\n\nDecision body.\n"
	}
	write(filepath.Join("manifests", "pylons.yaml"), "version: 1\nschemes: [legacy]\n")
	// A live twin outranks its archived same-name twin.
	write(filepath.Join("packages", "app.md"), pkg("app", "active", []string{"twin"}))
	write(filepath.Join("packages", "twin.md"), pkg("twin", "active", nil))
	write(filepath.Join("packages", "archive", "twin.md"), pkg("twin", "retired", nil))
	// Scheme, fragment, and duplicate-target edges.
	write(filepath.Join("decisions", "scheme-link.md"), dec("Scheme link", []string{"pylon://decisions/archive/old-dec.md"}))
	write(filepath.Join("decisions", "fragment-link.md"), dec("Fragment link", []string{"decisions/archive/old-dec.md#section"}))
	write(filepath.Join("decisions", "dup-link.md"), dec("Dup link", []string{"decisions/archive/old-dec.md", "pylon://decisions/archive/old-dec.md"}))
	// Foreign schemes and ambiguous stems are not edges. The scheme
	// refs point at the real archive doc, so they would flag without
	// the scheme gate.
	write(filepath.Join("decisions", "https-link.md"), dec("Https link", []string{"https://decisions/archive/old-dec.md"}))
	write(filepath.Join("decisions", "repo-link.md"), dec("Repo link", []string{"repo://decisions/archive/old-dec.md"}))
	write(filepath.Join("decisions", "ambiguous-stem.md"), dec("Ambiguous stem", []string{"twin"}))
	write(filepath.Join("decisions", "wrong-prefix.md"), dec("Wrong prefix", []string{"decisionz/old-dec"}))
	write(filepath.Join("decisions", "archive-extless.md"), dec("Archive extless", []string{"packages/archive/twin"}))
	write(filepath.Join("decisions", "archive", "old-dec.md"), dec("Old dec", nil))
	// Declared schemes are grammar-check-only for every rule: the
	// sweep never resolves them, whatever pylons.yaml declares.
	write(filepath.Join("decisions", "legacy-link.md"), dec("Legacy link", []string{"legacy://decisions/archive/old-dec.md"}))

	hits := map[string]string{}
	for _, f := range Lint(kb, LintOptions{HasCode: false}) {
		if f.RuleID == "PYLON069" {
			hits[f.File] = f.Message
		}
	}
	for _, want := range []string{
		filepath.Join("decisions", "scheme-link.md"),
		filepath.Join("decisions", "fragment-link.md"),
		filepath.Join("decisions", "dup-link.md"),
		filepath.Join("decisions", "archive-extless.md"),
	} {
		msg, ok := hits[want]
		if !ok {
			t.Fatalf("PYLON069 missing on %s; got %v", want, hits)
		}
		if !strings.Contains(msg, "archived") {
			t.Fatalf("PYLON069 on %s lacks the archived reason: %q", want, msg)
		}
	}
	if got := strings.Count(hits[filepath.Join("decisions", "dup-link.md")], "old-dec"); got != 1 {
		t.Fatalf("dup-link message mentions the target %d times, want 1: %q", got, hits[filepath.Join("decisions", "dup-link.md")])
	}
	for _, quiet := range []string{
		filepath.Join("packages", "app.md"),
		filepath.Join("decisions", "https-link.md"),
		filepath.Join("decisions", "repo-link.md"),
		filepath.Join("decisions", "legacy-link.md"),
		filepath.Join("decisions", "wrong-prefix.md"),
		filepath.Join("decisions", "ambiguous-stem.md"),
	} {
		if msg, ok := hits[quiet]; ok {
			t.Fatalf("PYLON069 fired on %s, want silent: %q", quiet, msg)
		}
	}
}

// Moved archives keep their pairs: a superseded_by reference written
// before the doc moved still resolves through the parent directory,
// and an entry that resolves nowhere reads as unknown, never as a
// missing back-link.
func TestLintSweepArchivedPairResolution(t *testing.T) {
	var foundHeir string
	kb := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(kb, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dec := func(title, supersededBy, supersedes string) string {
		fm := "---\ntitle: " + title + "\ntype: decision\nstatus: accepted\ncreated: 2026-11-29\nupdated: 2026-11-29\nowners: [Pylons]\n"
		if supersededBy != "" {
			fm += "superseded_by: [" + supersededBy + "]\n"
		}
		if supersedes != "" {
			fm += "supersedes: [" + supersedes + "]\n"
		}
		return fm + "tags: []\n---\n\nBody.\n"
	}
	write(filepath.Join("manifests", "pylons.yaml"), "version: 1\nschemes: []\n")
	// Pre-move spelling resolves through the parent directory.
	write(filepath.Join("decisions", "successor.md"), dec("Successor", "", "archive/moved.md"))
	write(filepath.Join("decisions", "archive", "moved.md"), dec("Moved", "successor.md", ""))
	// An entry that resolves nowhere is unknown, not a missing side.
	write(filepath.Join("decisions", "claims-gone.md"), dec("Claims gone", "", "archive/gone-ref.md"))
	write(filepath.Join("decisions", "archive", "gone-ref.md"), dec("Gone ref", "vanished.md", ""))
	// Parent-directory discriminator: lone-old's back-link resolves
	// only through the parent candidate, and the successor it names
	// never names it back, so the pair fires on the successor alone.
	write(filepath.Join("decisions", "orphan-heir.md"), dec("Orphan heir", "", ""))
	write(filepath.Join("decisions", "archive", "lone-old.md"), dec("Lone old", "orphan-heir.md", ""))
	// A moved pair whose both sides resolve stays silent.
	write(filepath.Join("decisions", "heir.md"), dec("Heir", "", "archive/heir-old.md"))
	write(filepath.Join("decisions", "archive", "heir-old.md"), dec("Heir old", "heir.md", ""))

	for _, f := range Lint(kb, LintOptions{HasCode: false}) {
		if f.RuleID == "PYLON070" {
			if f.File == filepath.Join("decisions", "orphan-heir.md") {
				foundHeir = f.Message
				continue
			}
			t.Fatalf("PYLON070 fired on %s, want silent: %q", f.File, f.Message)
		}
	}
	if foundHeir == "" {
		t.Fatal("PYLON070 missing on decisions/heir.md: the parent-directory candidate is not discriminated")
	}
	if !strings.Contains(foundHeir, "archive/lone-old.md") {
		t.Fatalf("orphan-heir finding names the wrong counterpart: %q", foundHeir)
	}
}
