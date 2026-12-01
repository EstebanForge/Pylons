// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/report"
	"github.com/estebanforge/pylons/cli/internal/resolve"
)

// TrendCommit captures finding counts and ratchet delta at one commit.
type TrendCommit struct {
	Commit       string         `json:"commit"`
	Timestamp    int64          `json:"timestamp"`
	Subject      string         `json:"subject"`
	Forced       int            `json:"forced"`
	Advisory     int            `json:"advisory"`
	RatchetDelta int            `json:"ratchet_delta"`
	ByRule       map[string]int `json:"by_rule"`
}

// TrendUtilitySummary captures citation and injection totals.
type TrendUtilitySummary struct {
	ScoredDocs      int `json:"scored_docs"`
	TotalCitations  int `json:"total_citations"`
	TotalInjections int `json:"total_injections"`
}

// TrendsReport is the deterministic output of pylon review trends.
type TrendsReport struct {
	Window  string              `json:"window"`
	Package string              `json:"package,omitempty"`
	Commits []TrendCommit       `json:"commits"`
	ByRule  map[string]int      `json:"by_rule"`
	Rework  []ReworkReport      `json:"rework"`
	Utility TrendUtilitySummary `json:"utility"`
}

const maxTrendCommits = 100

// ReviewTrends walks ledger commits in the window by commit timestamp,
// computes per-rule finding counts and ratchet deltas, and attaches
// rework ratios and utility counts when available.
func ReviewTrends(kbRoot, pkgFilter, window string) (TrendsReport, error) {
	if strings.TrimSpace(window) == "" {
		window = "90d"
	}
	days, err := parseReworkWindow(window)
	if err != nil {
		return TrendsReport{}, err
	}
	if _, err := config.Load(kbRoot); err != nil {
		return TrendsReport{}, err
	}

	// Anchor the window to HEAD's commit timestamp so repeated runs on
	// the same repository state produce identical output across days.
	headOut, err := resolve.GitRun(kbRoot, nil, "log", "-1", "--pretty=format:%ct")
	if err != nil {
		return TrendsReport{}, fmt.Errorf("git log head: %w", err)
	}
	headTS, _ := strconv.ParseInt(strings.TrimSpace(string(headOut)), 10, 64)
	sinceTS := headTS - int64(days)*86400
	if sinceTS < 0 {
		sinceTS = 0
	}

	out, err := resolve.GitRun(kbRoot, nil, "log", "--reverse",
		"-n", strconv.Itoa(maxTrendCommits),
		"--since="+strconv.FormatInt(sinceTS, 10),
		"--pretty=format:%H%x01%ct%x01%s")
	if err != nil {
		return TrendsReport{}, fmt.Errorf("git log: %w", err)
	}

	rep := TrendsReport{
		Window:  window,
		Package: pkgFilter,
		Commits: []TrendCommit{},
		ByRule:  map[string]int{},
		Rework:  []ReworkReport{},
	}

	var prevAdvisory int
	lastTS := headTS
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x01", 3)
		if len(parts) < 3 {
			continue
		}
		sha, tsStr, subject := parts[0], parts[1], parts[2]
		ts, _ := strconv.ParseInt(tsStr, 10, 64)
		lastTS = ts

		tc, err := trendForCommit(kbRoot, sha, ts, subject, pkgFilter)
		if err != nil {
			return TrendsReport{}, err
		}
		if len(rep.Commits) > 0 {
			tc.RatchetDelta = tc.Advisory - prevAdvisory
		}
		prevAdvisory = tc.Advisory
		rep.Commits = append(rep.Commits, tc)
	}
	if n := len(rep.Commits); n > 0 {
		rep.ByRule = rep.Commits[n-1].ByRule
	}

	rework, err := ReworkRate(kbRoot, pkgFilter, window)
	if err != nil {
		return TrendsReport{}, err
	}
	if rework != nil {
		rep.Rework = rework
	}

	refTime := time.Unix(lastTS, 0).UTC()
	uRep, err := ReviewUtility(UtilityOptions{KBRoot: kbRoot, Now: refTime})
	if err != nil {
		return TrendsReport{}, fmt.Errorf("utility: %w", err)
	}
	rep.Utility.ScoredDocs = len(uRep.Scored)
	for _, row := range uRep.Scored {
		rep.Utility.TotalCitations += row.Citations
		rep.Utility.TotalInjections += row.Injections
	}
	return rep, nil
}

func trendForCommit(kbRoot, sha string, ts int64, subject, pkgFilter string) (TrendCommit, error) {
	tmpDir, err := os.MkdirTemp("", "pylon-trend-*")
	if err != nil {
		return TrendCommit{}, err
	}
	defer os.RemoveAll(tmpDir)

	tarBytes, err := resolve.GitRun(kbRoot, nil, "archive", "--format=tar", sha)
	if err != nil {
		return TrendCommit{}, fmt.Errorf("git archive %s: %w", sha, err)
	}
	if err := extractTar(tarBytes, tmpDir); err != nil {
		return TrendCommit{}, fmt.Errorf("extract %s: %w", sha, err)
	}

	findings := Lint(tmpDir, LintOptions{HasCode: false})
	findings, _, _ = ApplyBaseline(tmpDir, findings)

	tc := TrendCommit{
		Commit:    sha,
		Timestamp: ts,
		Subject:   subject,
		ByRule:    map[string]int{},
	}
	for _, f := range findings {
		if pkgFilter != "" && f.File != "packages/"+pkgFilter+".md" && !strings.HasPrefix(f.File, "packages/"+pkgFilter+"/") && !strings.Contains(f.File, "/"+pkgFilter+"/") {
			continue
		}
		if f.Grade == report.GradeForced {
			tc.Forced++
		} else {
			tc.Advisory++
		}
		tc.ByRule[f.RuleID]++
	}
	return tc, nil
}

func extractTar(data []byte, dstDir string) error {
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		clean := filepath.Clean(hdr.Name)
		if clean == "." || !filepath.IsLocal(clean) {
			continue
		}
		target := filepath.Join(dstDir, clean)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(f, io.LimitReader(tr, 10<<20))
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
	}
}
