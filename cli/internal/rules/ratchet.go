// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/report"
	"github.com/estebanforge/pylons/cli/internal/resolve"
)

// ProofCoverage records deterministic proof-coverage counts and ratios
// across contract.stable surfaces, machines: lifecycles, and formal proofs.
type ProofCoverage struct {
	ProvenContracts      int     `json:"proven_contracts"`
	TotalStableContracts int     `json:"total_stable_contracts"`
	ContractRatio        float64 `json:"contract_ratio"`
	ProvenMachines       int     `json:"proven_machines"`
	TotalMachines        int     `json:"total_machines"`
	MachineRatio         float64 `json:"machine_ratio"`
	FormalProofs         int     `json:"formal_proofs"`
	TotalContracts       int     `json:"total_contracts"`
	FormalRatio          float64 `json:"formal_ratio"`
}

// RatchetBaseline is the committed advisory budget: per-package and
// per-zone advisory counts from a full lint run.
type RatchetBaseline struct {
	Counts        map[string]int `json:"counts"`
	ProofCoverage *ProofCoverage `json:"proof_coverage,omitempty"`
}

// ratchetBaselinePath is the baseline file inside the ledger; a human
// commits the updated baseline after reviewing it.
func ratchetBaselinePath(kbRoot string) string {
	return filepath.Join(kbRoot, "manifests", "ratchet.json")
}

// clockDrivenRules drift without any edit: package staleness
// (PYLON015), audit reaudit dates (PYLON026), plan branches (PYLON027),
// cross-repo import edges (PYLON043), and persisted-state write scans
// (PYLON059), which move with sibling repos the ratchet baseline cannot see
// local checkouts (PYLON027). They would make the ratchet fail with no
// change to the corpus, so they are outside the budget.
var clockDrivenRules = map[string]bool{"PYLON015": true, "PYLON026": true, "PYLON027": true, "PYLON043": true, "PYLON059": true}

// RatchetOptions controls the advisory ratchet run.
type RatchetOptions struct {
	Update        bool
	AllowExternal bool
}

// RunRatchet compares current advisory counts against the committed
// baseline. A count above its baseline is a FORCED regression; --update
// rewrites the baseline as a reviewable candidate.
func RunRatchet(kbRoot string, opts RatchetOptions) ([]report.Finding, error) {
	findings := Lint(kbRoot, LintOptions{HasCode: true, AllowExternal: opts.AllowExternal})
	// A manifest that does not load degrades every scan to a single
	// PYLON001 error; the counts would be empty and --update would
	// clobber a good baseline with it. Fail closed instead.
	for _, f := range findings {
		if f.Severity == report.SeverityError && strings.HasSuffix(f.File, "manifests/pylons.yaml") {
			return nil, fmt.Errorf("manifests/pylons.yaml does not load: %s", f.Message)
		}
	}
	counts := advisoryCounts(findings)
	cfg, cfgErr := config.Load(kbRoot)
	var cov ProofCoverage
	if cfgErr == nil {
		cov = computeProofCoverage(kbRoot, cfg, opts.AllowExternal)
	}

	if opts.Update {
		if err := writeRatchetBaseline(kbRoot, counts, cov); err != nil {
			return nil, err
		}
		fmt.Fprintf(os.Stderr, "ratchet: baseline written with %d advisories across %d groups\n", len(findings), len(counts))
		return nil, nil
	}

	raw, err := os.ReadFile(ratchetBaselinePath(kbRoot))
	if err != nil {
		if os.IsNotExist(err) {
			out := []report.Finding{{
				RuleID:      "PYLON042",
				Severity:    report.SeverityAdvisory,
				Grade:       report.GradeAdvisory,
				File:        "manifests/ratchet.json",
				Line:        1,
				Message:     "no advisory baseline; the ratchet adopts on the first --update",
				Remediation: "Run pylon review ratchet --update to create manifests/ratchet.json, review it, and commit it.",
			}}
			if cfgErr == nil {
				out = append(out, checkProofCoverageFloor(cfg, cov)...)
			}
			return out, nil
		}
		return nil, err
	}
	var baseline RatchetBaseline
	if err := json.Unmarshal(raw, &baseline); err != nil {
		return nil, fmt.Errorf("parse %s: %w", ratchetBaselinePath(kbRoot), err)
	}
	var out []report.Finding
	for _, key := range slices.Sorted(maps.Keys(counts)) {
		base := baseline.Counts[key]
		if counts[key] > base {
			out = append(out, ratchetRegression(key, counts[key], base, findings))
		}
	}
	if cfgErr == nil {
		out = append(out, checkProofCoverageFloor(cfg, cov)...)
	}
	return out, nil
}

func checkProofCoverageFloor(cfg config.Config, cov ProofCoverage) []report.Finding {
	if cfg.MinProofCoverage == nil {
		return nil
	}
	total := cov.TotalStableContracts + cov.TotalMachines
	if total == 0 {
		return nil
	}
	proven := cov.ProvenContracts + cov.ProvenMachines
	ratio := float64(proven) / float64(total)
	if ratio < *cfg.MinProofCoverage {
		return []report.Finding{{
			RuleID:   "PYLON079",
			Severity: report.SeverityError,
			Grade:    report.GradeForced,
			File:     "manifests/ratchet.json",
			Line:     1,
			Message:  fmt.Sprintf("proof coverage %.2f%% (%d/%d) is below min_proof_coverage %.2f%%", ratio*100, proven, total, *cfg.MinProofCoverage*100),
		}}
	}
	return nil
}

func roundRatio4(num, den int) float64 {
	if den <= 0 {
		return 0
	}
	return math.Round(float64(num)/float64(den)*10000) / 10000
}

func computeProofCoverage(kbRoot string, cfg config.Config, allowExternal bool) ProofCoverage {
	var cov ProofCoverage
	extDir := filepath.Join(kbRoot, "extensions")

	resolveProofRef := func(ref string, components []string) (resolved, formal bool) {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return false, false
		}
		_, projRoot, exts, baseRef, reason := resolveProjectTarget(kbRoot, ref, components, cfg)
		if reason != "" || projRoot == "" {
			return false, false
		}
		reg := resolve.NewRegistryWithOptions(resolve.RegistryOptions{
			Extensions:    exts,
			ExtDir:        extDir,
			Ref:           baseRef,
			AllowExternal: allowExternal,
		})
		if fk, isFormal := formalProofKind(ref); isFormal {
			return reg.Resolve(projRoot, fk, ref).Resolved, true
		}
		kind := resolve.KindFile
		if strings.Contains(ref, "::") {
			kind = resolve.KindSymbol
		}
		return reg.Resolve(projRoot, kind, ref).Resolved, false
	}

	_ = filepath.WalkDir(kbRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(kbRoot, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if isRootSkippedDir(kbRoot, p) || strings.HasPrefix(d.Name(), "_") || isNestedLedgerDir(kbRoot, p) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(d.Name()) != ".md" || strings.Contains(rel, "/archive/") || !d.Type().IsRegular() {
			return nil
		}
		for _, pat := range cfg.Exclude {
			if resolve.MatchGlob(pat, rel) {
				return nil
			}
		}
		content, readErr := readBounded(p)
		if readErr != nil {
			return nil
		}

		var pf resolve.PlanFrontMatter
		if resolve.ParsePlanFrontMatter(content, &pf) && pf.Type == "plan" {
			cov.TotalStableContracts += len(pf.Contract.Stable)
			cov.TotalContracts += len(pf.Contract.Stable) + len(pf.Contract.Editing) + len(pf.Contract.Unstable)
			for _, m := range pf.Contract.Stable {
				entryProven := false
				entryFormal := false
				for _, field := range []string{"verified_by", "falsified_by"} {
					ref, _ := m[field].(string)
					res, isFormal := resolveProofRef(ref, pf.Components)
					if res {
						entryProven = true
						if isFormal {
							entryFormal = true
						}
					}
				}
				if entryProven {
					cov.ProvenContracts++
				}
				if entryFormal {
					cov.FormalProofs++
				}
			}
			for _, list := range [][]any{pf.Contract.Editing, pf.Contract.Unstable} {
				for _, raw := range list {
					m, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					for _, field := range []string{"verified_by", "falsified_by"} {
						ref, _ := m[field].(string)
						if res, isFormal := resolveProofRef(ref, pf.Components); res && isFormal {
							cov.FormalProofs++
							break
						}
					}
				}
			}
		}

		var meta resolve.DocMeta
		if resolve.ParseDocMeta(content, &meta) && len(meta.Machines) > 0 {
			for _, m := range meta.Machines {
				cov.TotalMachines++
				machineProven := false
				machineFormal := false
				refs := append([]string{}, m.VerifiedBy...)
				refs = append(refs, m.FalsifiedBy...)
				for _, ref := range refs {
					res, isFormal := resolveProofRef(ref, meta.Components)
					if res {
						machineProven = true
						if isFormal {
							machineFormal = true
						}
					}
				}
				if machineProven {
					cov.ProvenMachines++
				}
				if machineFormal {
					cov.FormalProofs++
				}
			}
		}
		return nil
	})

	cov.ContractRatio = roundRatio4(cov.ProvenContracts, cov.TotalStableContracts)
	cov.MachineRatio = roundRatio4(cov.ProvenMachines, cov.TotalMachines)
	cov.FormalRatio = roundRatio4(cov.FormalProofs, cov.TotalContracts)
	return cov
}

// writeRatchetBaseline stores the baseline atomically so a crash cannot
// leave a truncated file behind.
func writeRatchetBaseline(kbRoot string, counts map[string]int, cov ProofCoverage) error {
	data, err := json.MarshalIndent(RatchetBaseline{Counts: counts, ProofCoverage: &cov}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal ratchet baseline: %w", err)
	}
	data = append(data, '\n')
	path := ratchetBaselinePath(kbRoot)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "ratchet-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ratchetRegression builds the PYLON042 finding, naming the advisory
// files behind the rise so the finding is actionable on its own.
func ratchetRegression(key string, cur, base int, findings []report.Finding) report.Finding {
	var culprits []string
	for _, f := range findings {
		if f.Severity == report.SeverityAdvisory && advisoryKey(f.File) == key {
			culprits = append(culprits, f.File)
		}
	}
	slices.Sort(culprits)
	detail := ""
	if len(culprits) > 0 {
		if len(culprits) > 5 {
			detail = fmt.Sprintf(" (%s and %d more)", strings.Join(culprits[:5], ", "), len(culprits)-5)
		} else {
			detail = fmt.Sprintf(" (%s)", strings.Join(culprits, ", "))
		}
	}
	return report.Finding{
		RuleID:   "PYLON042",
		Severity: report.SeverityError,
		Grade:    report.GradeForced,
		File:     "manifests/ratchet.json",
		Line:     1,
		Message:  fmt.Sprintf("advisory count for %s rose to %d (baseline %d)%s", key, cur, base, detail),
	}
}

// advisoryCounts groups advisory findings by package (packages/<pkg>.md)
// or by zone for everything else, outside the clock-driven rules.
func advisoryCounts(findings []report.Finding) map[string]int {
	counts := make(map[string]int)
	for _, f := range findings {
		if f.Severity != report.SeverityAdvisory || clockDrivenRules[f.RuleID] {
			continue
		}
		counts[advisoryKey(f.File)]++
	}
	return counts
}

// advisoryKey attributes a finding to its owning package or zone.
func advisoryKey(file string) string {
	rel := strings.TrimPrefix(filepath.ToSlash(file), "./")
	if pkg, rest, ok := strings.Cut(rel, "/"); ok && pkg == "packages" && rest != "" && rest != "AGENTS.md" && rest != "README.md" && !strings.Contains(rest, "/") {
		return "package:" + strings.TrimSuffix(rest, ".md")
	}
	zone, _, _ := strings.Cut(rel, "/")
	if zone == rel {
		return "zone:root"
	}
	return "zone:" + zone
}
