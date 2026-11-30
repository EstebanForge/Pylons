// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func receiptLedger(t *testing.T, root string, receipts bool) string {
	t.Helper()
	ledger := filepath.Join(root, "ledger")
	for _, dir := range []string{"manifests", "packages", "references"} {
		if err := os.MkdirAll(filepath.Join(ledger, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "version: 1\nschemes: []\n"
	if receipts {
		cfg = "version: 1\nschemes: []\nreceipts: true\n"
	}
	if err := os.WriteFile(filepath.Join(ledger, "manifests", "pylons.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := func(rel, title string) {
		body := "---\ntitle: " + title + "\ntype: reference\nstatus: active\n---\n\n# " + title + "\n\nSome prose about " + title + ".\n"
		if err := os.WriteFile(filepath.Join(ledger, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	doc("references/alpha.md", "Alpha")
	doc("references/beta.md", "Beta")
	doc("packages/kept.md", "Kept")
	entry := "---\ntitle: References\ntype: meta\nstatus: active\n---\n\n# References\n\n- [Alpha](references/alpha.md)\n- [Beta](references/beta.md)\n- [Kept](../packages/kept.md)\n"
	if err := os.WriteFile(filepath.Join(ledger, "references", "AGENTS.md"), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
	return ledger
}

func readReceipt(t *testing.T, ledger string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(ledger, "_pylon", "receipt.jsonl"))
	if err != nil {
		t.Fatalf("read receipt: %v", err)
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

func TestReceiptRecordsBriefBudgetCuts(t *testing.T) {
	root := t.TempDir()
	ledger := receiptLedger(t, root, true)
	code, _, stderr := runPylon(t, ledger, "brief", "--budget", "1")
	if code != 0 {
		t.Fatalf("brief exit 0, got %d: %s", code, stderr)
	}
	lines := readReceipt(t, ledger)
	if len(lines) != 1 {
		t.Fatalf("one receipt line per serve, got %d:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for _, want := range []string{`"command":"brief"`, `"sections":["header"]`, `"budget_cuts":["zones"]`, `"lines":1`} {
		if !strings.Contains(lines[0], want) {
			t.Fatalf("brief receipt must carry %s:\n%s", want, lines[0])
		}
	}
}

func TestReceiptRecordsSearchQueryAndPaths(t *testing.T) {
	root := t.TempDir()
	ledger := receiptLedger(t, root, true)
	code, _, stderr := runPylon(t, ledger, "search", "alpha")
	if code != 0 {
		t.Fatalf("search exit 0, got %d: %s", code, stderr)
	}
	lines := readReceipt(t, ledger)
	if len(lines) != 1 || !strings.Contains(lines[0], `"command":"search"`) || !strings.Contains(lines[0], `"query":"alpha"`) {
		t.Fatalf("search receipt carries command and query, got:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[0], "references/alpha.md") {
		t.Fatalf("search receipt names the paths served:\n%s", lines[0])
	}
}

func TestReceiptOffWritesNothing(t *testing.T) {
	root := t.TempDir()
	ledger := receiptLedger(t, root, false)
	code, _, stderr := runPylon(t, ledger, "search", "alpha")
	if code != 0 {
		t.Fatalf("search exit 0, got %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(ledger, "_pylon")); !os.IsNotExist(err) {
		t.Fatalf("receipts off must write nothing, stat err: %v", err)
	}
}

func TestReceiptArgvScrubbed(t *testing.T) {
	root := t.TempDir()
	ledger := receiptLedger(t, root, true)
	token := "ghp_" + strings.Repeat("b", 36)
	code, _, _ := runPylon(t, ledger, "search", "leak", token)
	if code != 0 {
		t.Fatalf("search exit 0, got %d", code)
	}
	data, err := os.ReadFile(filepath.Join(ledger, "_pylon", "receipt.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), token) || !strings.Contains(string(data), "[redacted]") {
		t.Fatalf("argv credentials must scrub before the write:\n%s", data)
	}
}

func TestReceiptCommandFilters(t *testing.T) {
	root := t.TempDir()
	ledger := receiptLedger(t, root, true)
	if code, _, stderr := runPylon(t, ledger, "search", "alpha"); code != 0 {
		t.Fatalf("search exit 0, got %d: %s", code, stderr)
	}
	if code, _, stderr := runPylon(t, ledger, "brief"); code != 0 {
		t.Fatalf("brief exit 0, got %d: %s", code, stderr)
	}
	code, out, stderr := runPylon(t, ledger, "receipt", "--command", "brief")
	if code != 0 {
		t.Fatalf("receipt exit 0, got %d: %s", code, stderr)
	}
	if !strings.Contains(out, `"command":"brief"`) || strings.Contains(out, "search") {
		t.Fatalf("receipt --command filters:\n%s", out)
	}
	code, out, _ = runPylon(t, ledger, "receipt", "--last", "1")
	if code != 0 || strings.Count(out, "\n") != 1 {
		t.Fatalf("receipt --last 1 keeps one line, exit %d:\n%s", code, out)
	}
}

func TestReceiptRecordsDoctorAndBriefJSON(t *testing.T) {
	root := t.TempDir()
	ledger := receiptLedger(t, root, true)
	code, _, stderr := runPylon(t, ledger, "doctor")
	if code != 0 && code != 1 {
		t.Fatalf("doctor ran, got %d: %s", code, stderr)
	}
	lines := readReceipt(t, ledger)
	found := false
	for _, l := range lines {
		if strings.Contains(l, `"command":"doctor"`) && strings.Contains(l, `"infos":`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("doctor receipt carries severity counts:\n%s", strings.Join(lines, "\n"))
	}
	code, _, stderr = runPylon(t, ledger, "brief", "--format", "json")
	if code != 0 {
		t.Fatalf("brief json exit 0, got %d: %s", code, stderr)
	}
	lines = readReceipt(t, ledger)
	last := lines[len(lines)-1]
	if !strings.Contains(last, `"command":"brief"`) || !strings.Contains(last, `"sections":["header","zones"]`) {
		t.Fatalf("brief json receipt names the sections served:\n%s", last)
	}
}
