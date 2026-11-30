// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

// Package receipt is the ledger's account of what it served: one
// JSON line per serve surface, appended at serve time, credential
// shapes scrubbed before the write. Write-only evidence: nothing in
// the engine reads it, so it cannot touch determinism. Where a
// session's self-report and this file disagree, this file wins.
package receipt

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/estebanforge/pylons/cli/internal/rules"
)

// LineCap bounds the receipt; past it the oldest lines drop so the
// file stays bounded. Deterministic: the same serves leave the same
// survivors, newest kept.
const LineCap = 1000

// Entry is one served command. Field order is the JSON key order, so
// lines stay byte-stable apart from ts.
type Entry struct {
	Ts         string   `json:"ts"`
	Command    string   `json:"command"`
	Argv       []string `json:"argv,omitempty"`
	Sections   []string `json:"sections,omitempty"`
	Lines      int      `json:"lines,omitempty"`
	BudgetCuts []string `json:"budget_cuts,omitempty"`
	Query      string   `json:"query,omitempty"`
	Paths      []string `json:"paths,omitempty"`
	Targets    []string `json:"targets,omitempty"`
	Quirks     []string `json:"quirks,omitempty"`
	Errors     int      `json:"errors,omitempty"`
	Warnings   int      `json:"warnings,omitempty"`
	Infos      int      `json:"infos,omitempty"`
	Repairs    int      `json:"repairs,omitempty"`
}

// Append writes one line, scrubbing credential shapes first. Fail
// open: a read-only filesystem or a corrupt receipt never blocks the
// serve it records.
func Append(kbRoot string, e Entry) {
	e.Ts = time.Now().UTC().Format(time.RFC3339)
	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	dir := filepath.Join(kbRoot, "_pylon")
	path := filepath.Join(dir, "receipt.jsonl")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	if _, err := f.WriteString(rules.ScrubSecrets(string(line)) + "\n"); err != nil {
		_ = f.Close()
		return
	}
	_ = f.Close()
	rotate(path)
}

// rotate keeps the newest LineCap lines and drops the oldest. A
// corrupt file rotates by its raw lines; evidence is never repaired
// by the writer.
func rotate(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) <= LineCap {
		return
	}
	kept := lines[len(lines)-LineCap:]
	_ = os.WriteFile(path, []byte(strings.Join(kept, "\n")+"\n"), 0o644)
}

// Print writes filtered receipt lines to stdout as JSONL. A missing
// receipt prints nothing and exits clean: absent evidence is not an
// error.
func Print(kbRoot string, last int, command string) int {
	data, err := os.ReadFile(filepath.Join(kbRoot, "_pylon", "receipt.jsonl"))
	if err != nil {
		return 0
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if command != "" && !strings.Contains(l, `"command":"`+command+`"`) {
			continue
		}
		lines = append(lines, l)
	}
	if last > 0 && len(lines) > last {
		lines = lines[len(lines)-last:]
	}
	for _, l := range lines {
		fmt.Println(l)
	}
	return 0
}
