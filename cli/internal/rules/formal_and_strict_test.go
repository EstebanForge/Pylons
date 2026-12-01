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

func setupStrictAndFormalKB(t *testing.T, strictYAML, entityVerifiedBy, planVerifiedBy string) (kb, app string) {
	t.Helper()
	root := t.TempDir()
	kb = filepath.Join(root, "kb")
	app = filepath.Join(root, "app")
	write := func(base, rel, body string) {
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write(app, "specs/Order.tla", "---- MODULE Order ----\nVARIABLES state\nTypeOK == state \\in {\"draft\", \"paid\"}\n====\n")
	write(app, "proofs/Order.lean", "theorem inv_preserved : True := by trivial\n")
	write(app, "order.go", "package app\nfunc PayOrder() {}\n")

	cfg := "version: 1\n" + strictYAML + "projects:\n  app:\n    path: " + app + "\n"
	write(kb, "manifests/pylons.yaml", cfg)
	write(kb, "packages/app.md", "---\ntitle: \"App\"\ntype: package\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [o]\npackage: app\ntags: [pkg]\n---\n\nApp package.\n")

	entityVB := ""
	if entityVerifiedBy != "" {
		entityVB = "    verified_by: \"" + entityVerifiedBy + "\"\n"
	}
	write(kb, "domain/order.md", "---\ntitle: \"Order\"\ntype: domain-entity\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [o]\nmachines:\n  - machine: order\n    states: [draft, paid]\n    initial: [draft]\n    terminal: [paid]\n    transitions:\n      - {from: draft, event: pay, to: paid}\n"+entityVB+"tags: [domain]\n---\n\nOrder entity.\n")

	planVB := ""
	if planVerifiedBy != "" {
		planVB = "      verified_by: \"" + planVerifiedBy + "\"\n"
	}
	write(kb, "plans/feat-order.md", "---\ntitle: \"Order Plan\"\ntype: plan\nstatus: accepted\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [o]\nticket: [T-1]\ncomponents: [app]\nslice: true\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/order.go::PayOrder\n      wrong_if: \"PayOrder fails\"\n"+planVB+"tags: [plan]\n---\n\nPlan.\n")
	return kb, app
}

func TestStrictProofsPromotion(t *testing.T) {
	t.Run("default false keeps PYLON040 PYLON045 PYLON046 advisory", func(t *testing.T) {
		kb, _ := setupStrictAndFormalKB(t, "", "", "")
		fs := Lint(kb, LintOptions{HasCode: true})
		for _, f := range fs {
			if (f.RuleID == "PYLON040" || f.RuleID == "PYLON045" || f.RuleID == "PYLON046") && f.Grade == report.GradeForced {
				t.Fatalf("expected advisory when strict_proofs is false, got FORCED: %+v", f)
			}
		}
	})

	t.Run("strict_proofs true promotes PYLON040 PYLON045 PYLON046 to FORCED", func(t *testing.T) {
		kb, _ := setupStrictAndFormalKB(t, "strict_proofs: true\n", "", "")
		fs := Lint(kb, LintOptions{HasCode: true})
		seen := map[string]bool{}
		for _, f := range fs {
			if f.RuleID == "PYLON040" || f.RuleID == "PYLON045" || f.RuleID == "PYLON046" {
				if f.Grade != report.GradeForced {
					t.Fatalf("expected FORCED for %s under strict_proofs, got %+v", f.RuleID, f)
				}
				seen[f.RuleID] = true
			}
		}
		for _, id := range []string{"PYLON040", "PYLON045", "PYLON046"} {
			if !seen[id] {
				t.Fatalf("expected %s to fire under strict_proofs, got %+v", id, fs)
			}
		}
	})

	t.Run("LintOptions.StrictProofs overrides config false", func(t *testing.T) {
		kb, _ := setupStrictAndFormalKB(t, "strict_proofs: false\n", "", "")
		fs := Lint(kb, LintOptions{HasCode: true, StrictProofs: true})
		if !hasForcedRule(fs, "PYLON040") || !hasForcedRule(fs, "PYLON045") || !hasForcedRule(fs, "PYLON046") {
			t.Fatalf("expected FORCED PYLON040/045/046 with StrictProofs flag, got %+v", fs)
		}
	})
}

func TestFormalProofContractsAndMachineExport(t *testing.T) {
	t.Run("tla and lean verified_by targets pass when present and fail FORCED when missing", func(t *testing.T) {
		kb, app := setupStrictAndFormalKB(t, "strict_proofs: true\n", "repo://app/specs/Order.tla::TypeOK", "repo://app/proofs/Order.lean::inv_preserved")
		fs := Lint(kb, LintOptions{HasCode: true})
		for _, f := range fs {
			if f.RuleID == "PYLON035" || f.RuleID == "PYLON040" {
				t.Fatalf("expected formal proof pointers to resolve cleanly, got %+v", f)
			}
		}

		// Rename invariant and theorem in app repo -> must fail FORCED PYLON035.
		if err := os.WriteFile(filepath.Join(app, "specs/Order.tla"), []byte("---- MODULE Order ----\nTypeOK_Renamed == TRUE\n====\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, "proofs/Order.lean"), []byte("theorem inv_renamed : True := by trivial\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fs2 := Lint(kb, LintOptions{HasCode: true})
		var p35 []string
		for _, f := range fs2 {
			if f.RuleID == "PYLON035" && f.Grade == report.GradeForced {
				p35 = append(p35, f.File)
			}
		}
		if len(p35) != 2 {
			t.Fatalf("expected 2 FORCED PYLON035 findings (machine + plan), got %v (%+v)", p35, fs2)
		}
	})

	t.Run("ExportMachineTLA is deterministic and byte-stable", func(t *testing.T) {
		kb, _ := setupStrictAndFormalKB(t, "", "", "")
		out1, err := ExportMachineTLA(kb, "domain/order.md")
		if err != nil {
			t.Fatalf("ExportMachineTLA: %v", err)
		}
		out2, err := ExportMachineTLA(kb, "order")
		if err != nil {
			t.Fatalf("ExportMachineTLA by slug: %v", err)
		}
		if out1 != out2 {
			t.Fatalf("ExportMachineTLA not byte-stable:\n%s\n---\n%s", out1, out2)
		}
		for _, want := range []string{"---- MODULE Order ----", "VARIABLES state", "Init ==", "Next ==", "TypeOK ==", "===="} {
			if !strings.Contains(out1, want) {
				t.Fatalf("TLA export missing %q:\n%s", want, out1)
			}
		}
	})
}
