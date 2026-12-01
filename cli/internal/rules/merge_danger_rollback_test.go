// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/report"
)

func TestMergeDangerRollbackNote(t *testing.T) {
	kb := t.TempDir()
	mustWrite(t, filepath.Join(kb, "manifests/pylons.yaml"), "version: 1\n")

	oneWayNoRollback := filepath.Join(t.TempDir(), "oneway-no-rb.md")
	mustWrite(t, oneWayNoRollback, "Merge danger: one-way | blast radius: schema\n\nData migration: none\n")

	oneWayEmptyRollback := filepath.Join(t.TempDir(), "oneway-empty-rb.md")
	mustWrite(t, oneWayEmptyRollback, "Merge danger: one-way | blast radius: schema\n\nData migration: none\n\nRollback:   \n")

	oneWayMultilineEmpty := filepath.Join(t.TempDir(), "oneway-multiline-empty.md")
	mustWrite(t, oneWayMultilineEmpty, "Merge danger: one-way | blast radius: schema\n\nData migration: none\n\nRollback:\n\n## Notes\n")

	oneWayRollback := filepath.Join(t.TempDir(), "oneway-rb.md")
	mustWrite(t, oneWayRollback, "Merge danger: one-way | blast radius: schema\n\nData migration: none\n\nRollback: revert migration\n")

	oneWayRecovery := filepath.Join(t.TempDir(), "oneway-rec.md")
	mustWrite(t, oneWayRecovery, "Merge danger: one-way | blast radius: schema\n\nData migration: none\n\nRecovery: pylon://plans/recover\n")

	twoWay := filepath.Join(t.TempDir(), "twoway.md")
	mustWrite(t, twoWay, "Merge danger: two-way | blast radius: docs\n")

	// Backward compatible by default when flag and config are unset.
	fs, err := MergeDanger(kb, MergeDangerOptions{Body: oneWayNoRollback})
	if err != nil {
		t.Fatalf("MergeDanger default: %v", err)
	}
	if report.HasBlocking(fs) {
		t.Fatalf("expected no blocking findings without flag/config, got %+v", fs)
	}

	// Enabled via option: missing or empty Rollback/Recovery blocks with PYLON047.
	for _, tc := range []struct {
		name string
		body string
	}{
		{"missing", oneWayNoRollback},
		{"empty", oneWayEmptyRollback},
		{"multiline-empty", oneWayMultilineEmpty},
	} {
		fs, err := MergeDanger(kb, MergeDangerOptions{Body: tc.body, RequireRollbackNote: true})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !hasBlockingRule(fs, "PYLON047") || !strings.Contains(fs[0].Message, "Rollback:") {
			t.Fatalf("%s: expected PYLON047 rollback finding, got %+v", tc.name, fs)
		}
	}

	// Valid Rollback: and Recovery: pass, and two-way is unaffected.
	for _, body := range []string{oneWayRollback, oneWayRecovery, twoWay} {
		fs, err := MergeDanger(kb, MergeDangerOptions{Body: body, RequireRollbackNote: true})
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if report.HasBlocking(fs) {
			t.Fatalf("%s: expected pass, got %+v", body, fs)
		}
	}

	// Enabled via manifests/pylons.yaml (require_rollback_note: true).
	mustWrite(t, filepath.Join(kb, "manifests/pylons.yaml"), "version: 1\nrequire_rollback_note: true\n")
	fs, err = MergeDanger(kb, MergeDangerOptions{Body: oneWayNoRollback})
	if err != nil {
		t.Fatalf("config flag: %v", err)
	}
	if !hasBlockingRule(fs, "PYLON047") {
		t.Fatalf("expected PYLON047 when require_rollback_note: true in pylons.yaml, got %+v", fs)
	}

	// Flag overrides config off.
	mustWrite(t, filepath.Join(kb, "manifests/pylons.yaml"), "version: 1\nrequire_rollback_note: false\n")
	fs, err = MergeDanger(kb, MergeDangerOptions{Body: oneWayNoRollback, RequireRollbackNote: true})
	if err != nil {
		t.Fatalf("flag over config: %v", err)
	}
	if !hasBlockingRule(fs, "PYLON047") {
		t.Fatalf("expected PYLON047 when flag=true and config=false, got %+v", fs)
	}

	// Corrupt pylons.yaml fails closed (notEvaluated) instead of disabling.
	mustWrite(t, filepath.Join(kb, "manifests/pylons.yaml"), "version: [broken\n")
	fs, err = MergeDanger(kb, MergeDangerOptions{Body: oneWayNoRollback})
	if err != nil {
		t.Fatalf("corrupt config: %v", err)
	}
	if len(fs) == 0 || !strings.Contains(fs[0].Message, "MERGE_DANGER_NOT_EVALUATED") {
		t.Fatalf("expected MERGE_DANGER_NOT_EVALUATED on corrupt config, got %+v", fs)
	}
}

func hasBlockingRule(fs []report.Finding, id string) bool {
	for _, f := range fs {
		if f.RuleID == id && f.Severity == report.SeverityError {
			return true
		}
	}
	return false
}
