// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/estebanforge/pylons/cli/internal/report"
)

// Audits merged into investigations: the folder is gone, the document
// type stays. Audit docs live in investigations/ and keep their own
// rules (PYLON018 row statuses, PYLON026 reaudit dates) while the
// investigation checks stop applying to them.
func TestAuditDocsLiveInInvestigations(t *testing.T) {
	kb := t.TempDir()
	mustWrite(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\n")
	mustWrite(t, filepath.Join(kb, "investigations", "2026-01-01-plain.md"), "---\ntitle: \"Inc\"\ntype: investigation\nstatus: active\n---\n\n# Inc\n")
	mustWrite(t, filepath.Join(kb, "investigations", "sec-audit.md"), `---
title: "Sec Audit"
type: audit
status: active
reaudit: 2020-01-01
---

# Sec Audit

| ID | Severity | Finding | Status |
|---|---|---|---|
| F1 | high | Issue | invalid_state |
`)
	findings := Lint(kb, LintOptions{HeadTS: 1800000000})
	for _, f := range findings {
		if f.RuleID == "PYLON030" {
			t.Errorf("audit doc must not be judged by the investigation filename rule: %+v", f)
		}
	}
	var sawRow, sawReaudit bool
	for _, f := range findings {
		switch f.RuleID {
		case "PYLON018":
			sawRow = true
		case "PYLON026":
			sawReaudit = true
		}
	}
	if !sawRow || !sawReaudit {
		t.Errorf("audit rules must fire from investigations/: row=%v reaudit=%v", sawRow, sawReaudit)
	}
}

// Evidence-heavy audits carry arbitrary tables (damage inventories, PATCH
// logs, wave summaries). PYLON018 only judges tables whose header declares
// a Status column, wherever that column sits.
func TestAuditFindingsTableNeedsStatusColumn(t *testing.T) {
	kb := t.TempDir()
	mustWrite(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\n")
	mustWrite(t, filepath.Join(kb, "investigations", "evidence-audit.md"), `---
title: "Damage Audit"
type: audit
status: active
---

# Damage Audit

## Damage inventory

| Site | Person | Row | End date | Cause | Assessment | Detail 1 | Detail 2 | Re-audited |
|---|---|---|---|---|---|---|---|---|
| MSA | p1 | 10 | 2026-04-13 | patch | Revived | x | y | no |

## Findings

| ID | Severity | Finding | Status | Rationale |
|---|---|---|---|---|
| F-001 | high | Overlap | declined | Not caused by the fix |
| F-002 | medium | Gap | open | Tracked |

## Waves

| Wave | Scope | Status |
|---|---|---|
| 1 | Importer | fixed |
`)
	findings := Lint(kb, LintOptions{HeadTS: 1800000000})
	var rows []report.Finding
	for _, f := range findings {
		if f.RuleID == "PYLON018" {
			rows = append(rows, f)
		}
	}
	if len(rows) != 1 {
		t.Fatalf("PYLON018 must fire once for the declined status, got %d: %+v", len(rows), rows)
	}
}

// reaudit: accepts YYYY-MM (month-granularity due) and only flags overdue
// once the due month has fully passed.
func TestReauditMonthGranularity(t *testing.T) {
	kb := t.TempDir()
	mustWrite(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\n")
	mustWrite(t, filepath.Join(kb, "investigations", "month-audit.md"), `---
title: "A"
type: audit
status: active
reaudit: "2027-02"
---

# A
`)
	feb := time.Date(2027, 2, 15, 12, 0, 0, 0, time.UTC).Unix()
	for _, f := range Lint(kb, LintOptions{HeadTS: feb}) {
		if f.RuleID == "PYLON026" {
			t.Errorf("reaudit month still current (2027-02-15), must not fire: %+v", f)
		}
	}
	mar := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC).Unix()
	var overdue bool
	for _, f := range Lint(kb, LintOptions{HeadTS: mar}) {
		if f.RuleID == "PYLON026" {
			overdue = true
		}
	}
	if !overdue {
		t.Errorf("reaudit month passed (2027-03-01), PYLON026 must fire")
	}
}

func TestAuditTerminalStatusesArchiveInInvestigations(t *testing.T) {
	kb := t.TempDir()
	mustWrite(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\n")
	for _, tc := range []struct {
		rel    string
		status string
		wantPY string
	}{
		{"investigations/done-audit.md", "withdrawn", "PYLON007"},
		{"investigations/archive/done-audit.md", "withdrawn", ""},
	} {
		mustWrite(t, filepath.Join(kb, filepath.FromSlash(tc.rel)), "---\ntitle: \"A\"\ntype: audit\nstatus: "+tc.status+"\n---\n\n# A\n")
		findings := Lint(kb, LintOptions{HeadTS: 1800000000})
		var fired bool
		for _, f := range findings {
			if f.RuleID == tc.wantPY {
				fired = true
			}
		}
		if tc.wantPY != "" && !fired {
			t.Errorf("%s: expected %s, got %d findings", tc.rel, tc.wantPY, len(findings))
		}
		if tc.wantPY == "" && fired {
			t.Errorf("%s: unexpected PYLON007", tc.rel)
		}
	}
}
