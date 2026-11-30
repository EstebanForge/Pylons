// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMapCarriesReferenceVerdicts(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(filepath.Join(proj, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitc := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = proj
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	gitc("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(proj, "src", "gone.php"), []byte("<?php\nfunction gone_helper() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitc("add", "-A")
	gitc("-c", "user.email=t@t", "-c", "user.name=t", "commit", "-m", "c1")
	if err := os.Remove(filepath.Join(proj, "src", "gone.php")); err != nil {
		t.Fatal(err)
	}

	kb := filepath.Join(root, "ledger")
	if err := os.MkdirAll(filepath.Join(kb, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile := func(rel, body string) {
		p := filepath.Join(kb, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("manifests/pylons.yaml", "version: 1\nschemes: []\nprojects:\n  proj:\n    path: ../proj\n")
	writeFile("references/probe.md", "---\ntitle: Probe\ntype: reference\nstatus: active\n---\n\n# Probe\n\n- repo://proj/src/gone.php\n- repo://proj/src/typo.php\n")

	_, out1, _ := runPylon(t, kb, "map", "--all", "--json")
	_, out2, _ := runPylon(t, kb, "map", "--all", "--json")
	if out1 != out2 {
		t.Fatal("verdict fields must be byte-stable across runs")
	}
	// Zero counts stay omitted: this doc verifies nothing, flags one
	// dead path, and leaves one name unprovable.
	for _, want := range []string{`"refs_dead":1`, `"refs_unknown":1`} {
		if !strings.Contains(out1, want) {
			t.Fatalf("map --json must carry %s, got:\n%s", want, out1)
		}
	}
	if strings.Contains(out1, "refs_verified") {
		t.Fatalf("a zero verdict count must stay omitted, got:\n%s", out1)
	}
}
