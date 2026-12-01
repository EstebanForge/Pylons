// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package install

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSelfUpdateRollback(t *testing.T) {
	kb := t.TempDir()
	buildInstalled(t, kb, "1.0.0")

	// Fail closed when no backup exists.
	if _, err := SelfUpdateRollback(kb, false); err == nil {
		t.Fatal("rollback without backup must fail")
	}

	binName := "pylon"
	if runtime.GOOS == "windows" {
		binName = "pylon.exe"
	}
	oldBin := []byte("#!/bin/sh\necho 1.0.0\n")
	write(t, filepath.Join(kb, "bin", binName), string(oldBin))
	if err := os.Chmod(filepath.Join(kb, "bin", binName), 0o755); err != nil {
		t.Fatal(err)
	}
	oldBinHash := sha256Hex(oldBin)

	staged := t.TempDir()
	buildStaged(t, staged, "1.1.0", func(dir string) {
		write(t, filepath.Join(dir, "templates", "manifesto.md"), "manifesto v2\n")
		write(t, filepath.Join(dir, "templates", "added.md"), "added in v2\n")
	})

	res, err := SelfUpdate(kb, staged, false, false)
	if err != nil {
		t.Fatalf("SelfUpdate: %v", err)
	}
	if !res.BinaryNew {
		t.Fatal("expected BinaryNew=true")
	}
	if readInstalled(t, kb, "templates/manifesto.md") != "manifesto v2\n" {
		t.Fatal("expected updated manifesto.md")
	}
	if readInstalled(t, kb, "templates/added.md") != "added in v2\n" {
		t.Fatal("expected added.md")
	}

	// Dry-run rollback must leave disk untouched.
	dryRes, err := SelfUpdateRollback(kb, true)
	if err != nil {
		t.Fatalf("SelfUpdateRollback dry-run: %v", err)
	}
	if !dryRes.DryRun || dryRes.Version != "1.0.0" {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}
	if readInstalled(t, kb, "templates/manifesto.md") != "manifesto v2\n" {
		t.Fatal("dry-run rollback must not modify files")
	}

	// Real rollback restores files, deletes added files, and restores binary.
	rbRes, err := SelfUpdateRollback(kb, false)
	if err != nil {
		t.Fatalf("SelfUpdateRollback: %v", err)
	}
	if rbRes.Version != "1.0.0" || !rbRes.BinaryRestored {
		t.Fatalf("unexpected rollback result: %+v", rbRes)
	}
	if readInstalled(t, kb, "templates/manifesto.md") != "manifesto\n" {
		t.Fatalf("manifesto.md not restored: %q", readInstalled(t, kb, "templates/manifesto.md"))
	}
	requireNoFile(t, kb, "templates/added.md")
	gotBin, err := os.ReadFile(filepath.Join(kb, "bin", binName))
	if err != nil {
		t.Fatalf("read restored binary: %v", err)
	}
	if sha256Hex(gotBin) != oldBinHash {
		t.Fatalf("binary hash mismatch: got %s, want %s", sha256Hex(gotBin), oldBinHash)
	}

	// A second rollback without a new update must fail closed.
	if _, err := SelfUpdateRollback(kb, false); err == nil {
		t.Fatal("repeated rollback without new backup must fail")
	}
}

func TestSelfUpdateRollbackFailsClosedOnCorruptBackup(t *testing.T) {
	kb, staged := t.TempDir(), t.TempDir()
	buildInstalled(t, kb, "1.0.0")
	buildStaged(t, staged, "1.1.0", func(dir string) {
		write(t, filepath.Join(dir, "templates", "manifesto.md"), "manifesto v2\n")
	})
	res, err := SelfUpdate(kb, staged, false, false)
	if err != nil {
		t.Fatalf("SelfUpdate: %v", err)
	}
	// Corrupt the backed-up file.
	write(t, filepath.Join(kb, res.BackupDir, "templates", "manifesto.md"), "corrupted")
	if _, err := SelfUpdateRollback(kb, false); err == nil {
		t.Fatal("rollback with corrupted backup file must fail closed")
	}
}

func TestSelfUpdateRollbackSecurityAndModes(t *testing.T) {
	kb, staged := t.TempDir(), t.TempDir()
	buildInstalled(t, kb, "1.0.0")
	// Add an executable product file and re-pin manifest.
	write(t, filepath.Join(kb, "extensions", "pylon-ext-sample"), "#!/bin/sh\necho v1\n")
	if err := os.Chmod(filepath.Join(kb, "extensions", "pylon-ext-sample"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeProductManifestFor(t, kb, "1.0.0")

	buildStaged(t, staged, "1.1.0", func(dir string) {
		write(t, filepath.Join(dir, "extensions", "pylon-ext-sample"), "#!/bin/sh\necho v2\n")
	})
	if _, err := SelfUpdate(kb, staged, false, false); err != nil {
		t.Fatalf("SelfUpdate: %v", err)
	}

	// Bad latest pointer (path traversal) fails closed.
	latestPath := filepath.Join(kb, "_pylons-backup", "latest")
	origLatest, err := os.ReadFile(latestPath)
	if err != nil {
		t.Fatal(err)
	}
	write(t, latestPath, "../escape\n")
	if _, err := SelfUpdateRollback(kb, false); err == nil {
		t.Fatal("traversal in latest pointer must fail closed")
	}
	write(t, latestPath, string(origLatest))

	// Tampered binary_path in backup.json fails closed.
	bmPath := filepath.Join(kb, "_pylons-backup", "1.0.0", "backup.json")
	origBM, err := os.ReadFile(bmPath)
	if err != nil {
		t.Fatal(err)
	}
	write(t, bmPath, `{"previous_version":"1.0.0","binary_path":"pylons.yaml","backed_up":{"manifests/product.json":"abc"}}`)
	if _, err := SelfUpdateRollback(kb, false); err == nil {
		t.Fatal("tampered binary_path must fail closed")
	}
	write(t, bmPath, string(origBM))

	// Real rollback restores executable mode 0o755.
	if _, err := SelfUpdateRollback(kb, false); err != nil {
		t.Fatalf("SelfUpdateRollback: %v", err)
	}
	info, err := os.Stat(filepath.Join(kb, "extensions", "pylon-ext-sample"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("expected executable mode restored, got %v", info.Mode().Perm())
	}
}
