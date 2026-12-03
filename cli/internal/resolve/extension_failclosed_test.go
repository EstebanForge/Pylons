// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package resolve

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExternalExtensionFailClosed(t *testing.T) {
	t.Run("missing binary for configured extension", func(t *testing.T) {
		dir := t.TempDir()
		reg := NewRegistryWithOptions(RegistryOptions{
			Extensions:    []string{"kotlin"},
			ExtDir:        dir,
			AllowExternal: true,
		})
		v := reg.Resolve(dir, "kotlin-symbol", "Foo")
		if v.Resolved {
			t.Fatal("expected Resolved=false when extension binary is missing")
		}
		if !strings.Contains(v.Detail, "pylon-ext-kotlin not found") {
			t.Fatalf("Detail = %q, want missing binary message", v.Detail)
		}
	})

	t.Run("truncated stdout over maxExtStdoutBytes", func(t *testing.T) {
		dir := t.TempDir()
		extDir := filepath.Join(dir, "extensions")
		if err := os.MkdirAll(extDir, 0o755); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(extDir, "pylon-ext-big")
		// Emit valid JSON followed by padding past maxExtStdoutBytes (64 KiB).
		// One printf of a static string, no pipeline: the engine's 5s
		// fail-closed deadline must not race process startup under load.
		padding := strings.Repeat("x", 72*1024)
		script := "#!/bin/sh\nprintf '%s' '{\"resolved\":true,\"detail\":\"ok\"}" + padding + "'\n"
		if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		reg := NewRegistryWithOptions(RegistryOptions{
			Extensions:    []string{"big"},
			ExtDir:        extDir,
			AllowExternal: true,
		})
		v := reg.Resolve(dir, "big-symbol", "Foo")
		if v.Resolved {
			t.Fatal("expected Resolved=false on truncated extension stdout")
		}
		if !strings.Contains(v.Detail, "exceeded") {
			t.Fatalf("Detail = %q, want stdout exceeded message", v.Detail)
		}
	})

	t.Run("extension error field forces unresolved", func(t *testing.T) {
		dir := t.TempDir()
		extDir := filepath.Join(dir, "extensions")
		if err := os.MkdirAll(extDir, 0o755); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(extDir, "pylon-ext-err")
		script := "#!/bin/sh\nprintf '{\"resolved\":true,\"detail\":\"\",\"error\":\"parser crashed\"}\\n'\n"
		if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		reg := NewRegistryWithOptions(RegistryOptions{
			Extensions:    []string{"err"},
			ExtDir:        extDir,
			AllowExternal: true,
		})
		v := reg.Resolve(dir, "err-symbol", "Foo")
		if v.Resolved {
			t.Fatal("expected Resolved=false when extension returns error field")
		}
		if !strings.Contains(v.Detail, "parser crashed") {
			t.Fatalf("Detail = %q, want parser crashed", v.Detail)
		}
	})
}
