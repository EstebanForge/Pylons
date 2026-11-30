// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package receipt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendRotatesAtCap(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < LineCap+5; i++ {
		Append(dir, Entry{Command: "search", Query: fmt.Sprintf("q%d", i)})
	}
	data, err := os.ReadFile(filepath.Join(dir, "_pylon", "receipt.jsonl"))
	if err != nil {
		t.Fatalf("read receipt: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != LineCap {
		t.Fatalf("rotation keeps %d lines, got %d", LineCap, len(lines))
	}
	// The oldest lines dropped: the first survivor carries q5.
	if !strings.Contains(lines[0], `"query":"q5"`) {
		t.Fatalf("oldest entries must drop first, first survivor: %s", lines[0])
	}
}

func TestAppendScrubbedSecrets(t *testing.T) {
	dir := t.TempDir()
	token := "ghp_" + strings.Repeat("a", 36)
	Append(dir, Entry{Command: "search", Query: "find " + token, Argv: []string{"search", "find", token}})
	data, err := os.ReadFile(filepath.Join(dir, "_pylon", "receipt.jsonl"))
	if err != nil {
		t.Fatalf("read receipt: %v", err)
	}
	if strings.Contains(string(data), token) {
		t.Fatalf("the receipt must not carry a raw credential:\n%s", data)
	}
	if !strings.Contains(string(data), "[redacted]") {
		t.Fatalf("scrubbed hits must read [redacted]:\n%s", data)
	}
}

func TestAppendFailsOpen(t *testing.T) {
	dir := t.TempDir()
	pylon := filepath.Join(dir, "_pylon")
	if err := os.MkdirAll(pylon, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pylon, "receipt.jsonl"), []byte("corrupt garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A corrupt receipt never blocks a serve and never loses new evidence.
	Append(dir, Entry{Command: "doctor"})
	if _, err := os.Stat(pylon); err != nil {
		t.Fatalf("append must not remove the receipt path: %v", err)
	}
	// A read-only directory drops the line silently.
	if err := os.Chmod(pylon, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(pylon, 0o755) })
	Append(dir, Entry{Command: "brief"}) // must not panic or write
}

func TestLineShapeStable(t *testing.T) {
	dir := t.TempDir()
	e := Entry{Command: "brief", Sections: []string{"header", "zones"}, Lines: 2, BudgetCuts: []string{"in-flight"}, Argv: []string{"brief", "--budget", "2"}}
	Append(dir, e)
	Append(dir, e)
	data, err := os.ReadFile(filepath.Join(dir, "_pylon", "receipt.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("two appends, two lines, got %d", len(lines))
	}
	stripped := make([]string, 0, 2)
	for _, l := range lines {
		// Everything but the wall-clock timestamp must be byte-identical.
		stripped = append(stripped, l[strings.Index(l, `","command"`):])
	}
	if stripped[0] != stripped[1] {
		t.Fatalf("line shape must be byte-stable apart from ts:\n%s\n%s", stripped[0], stripped[1])
	}
	if !strings.HasPrefix(lines[0], `{"ts":"`) || !strings.Contains(lines[0], `"command":"brief"`) {
		t.Fatalf("line opens with ts then command: %s", lines[0])
	}
}

func TestPrintFilters(t *testing.T) {
	dir := t.TempDir()
	Append(dir, Entry{Command: "brief"})
	Append(dir, Entry{Command: "search", Query: "billing"})
	Append(dir, Entry{Command: "search", Query: "roster"})
	out := captureStdout(t, func() {
		if code := Print(dir, 10, "search"); code != 0 {
			t.Fatalf("print exit 0, got %d", code)
		}
	})
	if got := strings.Count(out, "\n"); got != 2 {
		t.Fatalf("two search lines, got %d:\n%s", got, out)
	}
	if strings.Contains(out, "brief") {
		t.Fatalf("command filter must drop other commands:\n%s", out)
	}
	out = captureStdout(t, func() {
		if code := Print(dir, 1, ""); code != 0 {
			t.Fatalf("print exit 0, got %d", code)
		}
	})
	if got := strings.Count(out, "\n"); got != 1 {
		t.Fatalf("--last 1 keeps one line, got %d:\n%s", got, out)
	}
	// A missing receipt prints nothing and exits 0.
	out = captureStdout(t, func() {
		if code := Print(t.TempDir(), 10, ""); code != 0 {
			t.Fatalf("missing receipt exits 0, got %d", code)
		}
	})
	if out != "" {
		t.Fatalf("missing receipt prints nothing, got %q", out)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	fn()
	os.Stdout = old
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 1024)
	for {
		n, rerr := r.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if rerr != nil {
			break
		}
	}
	return string(buf)
}
