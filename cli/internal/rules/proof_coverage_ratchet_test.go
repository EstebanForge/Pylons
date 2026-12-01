// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/report"
)

func TestProofCoverageRatchet(t *testing.T) {
	t.Run("rejects_invalid_min_proof_coverage", func(t *testing.T) {
		for _, bad := range []string{"version: 1\nmin_proof_coverage: -0.1\n", "version: 1\nmin_proof_coverage: 1.2\n"} {
			if _, err := config.ParseBytes([]byte(bad)); err == nil {
				t.Fatalf("expected error for invalid min_proof_coverage:\n%s", bad)
			}
		}
	})

	t.Run("enforces_min_proof_coverage_and_writes_byte_stable_ratchet_json", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "app")
		kb := filepath.Join(root, "kb")
		mustWriteFile(t, filepath.Join(repo, "order.go"), "package app\nfunc PayOrder() {}\nfunc ShipOrder() {}\n")
		mustWriteFile(t, filepath.Join(repo, "order_test.go"), "package app\nfunc TestPayOrder() {}\nfunc TestShipOrder() {}\nfunc TestOrderFSM() {}\n")
		mustWriteFile(t, filepath.Join(repo, "spec.tla"), "---- MODULE spec ----\nTypeOK == TRUE\n====\n")
		mustWriteFile(t, filepath.Join(kb, "manifests", "pylons.yaml"), "version: 1\nmin_proof_coverage: 0.75\nprojects:\n  app:\n    path: ../app\n")
		mustWriteFile(t, filepath.Join(kb, "domain", "AGENTS.md"), "# Domain\n")
		mustWriteFile(t, filepath.Join(kb, "domain", "order.md"), "---\ntitle: Order\ntype: domain-entity\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\ncomponents: [app]\nsources: []\nstates: [pending, paid]\nmachines:\n  - machine: lifecycle\n    states: [pending, paid]\n    initial: pending\n    terminal: [paid]\n    transitions:\n      - from: pending\n        to: paid\n        event: pay\n    verified_by: repo://app/spec.tla::TypeOK\ntags: [domain]\n---\n\n# Order\n")
		mustWriteFile(t, filepath.Join(kb, "plans", "AGENTS.md"), "# Plans\n")
		planPath := filepath.Join(kb, "plans", "order.md")
		planMissing := "---\ntitle: Order Plan\ntype: plan\nstatus: in-progress\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/order.go::PayOrder\n      verified_by: repo://app/order_test.go::TestPayOrder\n    - kind: symbol\n      id: repo://app/order.go::ShipOrder\ntags: [plans]\n---\n\n# Order Plan\n"
		mustWriteFile(t, planPath, planMissing)

		// First write baseline ratchet.json.
		if _, err := RunRatchet(kb, RatchetOptions{Update: true}); err != nil {
			t.Fatalf("RunRatchet --update: %v", err)
		}
		firstBytes, err := os.ReadFile(filepath.Join(kb, "manifests", "ratchet.json"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := RunRatchet(kb, RatchetOptions{Update: true}); err != nil {
			t.Fatalf("RunRatchet --update 2nd run: %v", err)
		}
		secondBytes, err := os.ReadFile(filepath.Join(kb, "manifests", "ratchet.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(firstBytes, secondBytes) {
			t.Fatalf("ratchet.json not byte-stable:\n%s\nvs\n%s", firstBytes, secondBytes)
		}

		var rb RatchetBaseline
		if err := json.Unmarshal(firstBytes, &rb); err != nil {
			t.Fatal(err)
		}
		if rb.ProofCoverage == nil {
			t.Fatal("expected proof_coverage in ratchet.json")
		}
		if rb.ProofCoverage.ProvenContracts != 1 || rb.ProofCoverage.TotalStableContracts != 2 || rb.ProofCoverage.ProvenMachines != 1 || rb.ProofCoverage.TotalMachines != 1 || rb.ProofCoverage.FormalProofs != 1 {
			t.Fatalf("unexpected proof_coverage: %+v", rb.ProofCoverage)
		}

		// Check floor fails FORCED (2/3 = 66.7% < 75%).
		findings, err := RunRatchet(kb, RatchetOptions{})
		if err != nil {
			t.Fatalf("RunRatchet: %v", err)
		}
		foundFloor := false
		for _, f := range findings {
			if f.RuleID == "PYLON079" && f.Grade == report.GradeForced {
				foundFloor = true
			}
		}
		if !foundFloor {
			t.Fatalf("expected FORCED PYLON079 when coverage is below floor, got %+v", findings)
		}

		// Add resolving proof to second stable contract -> 3/3 = 100% >= 75%.
		planFull := "---\ntitle: Order Plan\ntype: plan\nstatus: in-progress\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\nticket: [T-1]\ncomponents: [app]\ncontract:\n  stable:\n    - kind: symbol\n      id: repo://app/order.go::PayOrder\n      verified_by: repo://app/order_test.go::TestPayOrder\n    - kind: symbol\n      id: repo://app/order.go::ShipOrder\n      verified_by: repo://app/order_test.go::TestShipOrder\ntags: [plans]\n---\n\n# Order Plan\n"
		mustWriteFile(t, planPath, planFull)
		if _, err := RunRatchet(kb, RatchetOptions{Update: true}); err != nil {
			t.Fatalf("RunRatchet --update after fix: %v", err)
		}
		findings, err = RunRatchet(kb, RatchetOptions{})
		if err != nil {
			t.Fatalf("RunRatchet after fix: %v", err)
		}
		for _, f := range findings {
			if f.RuleID == "PYLON079" {
				t.Fatalf("unexpected PYLON079 after meeting floor: %+v", f)
			}
		}
	})
}
