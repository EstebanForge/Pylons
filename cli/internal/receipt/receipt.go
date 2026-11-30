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
	"io"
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

// Append writes one line, scrubbing credential shapes out of every
// string field before marshaling: scrubbing the marshaled JSON could
// eat a delimiting quote (a value starting with sk-ant- loses its
// opening quote) or miss a key behind a JSON escape. Fail open: a
// read-only filesystem or a corrupt receipt never blocks the serve
// it records. Appends and rotation serialize on an advisory lock so
// parallel serves cannot lose or tear lines.
func Append(kbRoot string, e Entry) {
	e.Ts = time.Now().UTC().Format(time.RFC3339)
	e = scrubEntry(e)
	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	dir := filepath.Join(kbRoot, "_pylon")
	path := filepath.Join(dir, "receipt.jsonl")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		// A committed symlink or a non-regular file would turn the
		// trail into someone else's file; refuse silently.
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	if err := lockFile(f); err != nil {
		return
	}
	defer func() { _ = unlockFile(f) }()
	prev, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return
	}
	if _, err := f.WriteString(string(line) + "\n"); err != nil {
		// Roll the partial write back so the next append cannot glue
		// onto a torn line.
		_ = f.Truncate(prev)
		return
	}
	rotate(f, path)
}

// scrubEntry scrubs every string field with the findings scanner.
// Provider and assignment shapes only: a flag-style secret passed as
// separate argv elements (--token <value>) stays, the same gap the
// PYLON060 scanner accepts.
func scrubEntry(e Entry) Entry {
	scrub := func(in []string) []string {
		if in == nil {
			return nil
		}
		out := make([]string, len(in))
		for i, v := range in {
			out[i] = rules.ScrubSecrets(v)
		}
		return out
	}
	e.Command = rules.ScrubSecrets(e.Command)
	e.Query = rules.ScrubSecrets(e.Query)
	e.Argv = scrub(e.Argv)
	e.Sections = scrub(e.Sections)
	e.BudgetCuts = scrub(e.BudgetCuts)
	e.Paths = scrub(e.Paths)
	e.Targets = scrub(e.Targets)
	e.Quirks = scrub(e.Quirks)
	return e
}

// rotate keeps the newest LineCap lines and drops the oldest, writing
// through a temp file + rename so a crash cannot truncate the trail.
// The caller holds the receipt lock. A corrupt file rotates by its
// raw lines; evidence is never repaired by the writer.
func rotate(f *os.File, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) <= LineCap {
		return
	}
	kept := lines[len(lines)-LineCap:]
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(kept, "\n")+"\n"), 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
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
		if l == "" {
			continue
		}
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
