// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

// Package install wires the Pylons gate hooks into the surrounding git
// repository: hook scripts in .githooks/ and core.hooksPath pointing there.
package install

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/estebanforge/pylons/cli/internal/resolve"
)

//go:embed assets/pre-commit assets/pre-push assets/prepare-commit-msg assets/code-pre-commit
var assets embed.FS

var hookNames = []string{"pre-commit", "pre-push", "prepare-commit-msg"}

// ErrNotGit reports that the target is not inside a git repository.
var ErrNotGit = errors.New("not inside a git repository")

// ErrHooksPathConflict reports an existing core.hooksPath owned by
// another tool; --force is required to replace it.
var ErrHooksPathConflict = errors.New("core.hooksPath already points elsewhere")

// Result reports what EnsureHooks changed.
type Result struct {
	WroteHooks   []string
	SkippedHooks []string
	DriftedHooks []string
	HooksPathSet bool
	BinaryOK     bool
	// PreviousHooksPath carries the core.hooksPath value a --force
	// takeover replaced, so the handover stays reversible.
	PreviousHooksPath string
	// Warnings name setups the operator should know about: legacy
	// .git/hooks scripts benched by core.hooksPath, and the like.
	Warnings []string
}

// EnsureHooks writes missing .githooks scripts into the git toplevel of
// kbRoot, enables core.hooksPath, and checks for bin/pylon. Existing hook
// files are never overwritten unless force is set. The error is non-nil
// when kbRoot is not inside a git repository, when the KB is not at the
// repository root (hooks would gate the wrong repo), or when another
// tool owns core.hooksPath and force is false.
// EnsureGitignore keeps the receipt directory out of the team tree.
// Idempotent and fail-open: install reports the outcome and never
// fails over a gitignore it cannot write.
func EnsureGitignore(kbRoot string) (string, error) {
	path := filepath.Join(kbRoot, ".gitignore")
	const marker = "_pylon/"
	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err == nil {
		for _, line := range strings.Split(string(existing), "\n") {
			if strings.TrimSpace(line) == marker {
				return "", nil
			}
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return "", err
		}
		defer f.Close()
		if len(existing) > 0 && !strings.HasSuffix(string(existing), "\n") {
			if _, err := f.WriteString("\n"); err != nil {
				return "", err
			}
		}
		if _, err := f.WriteString(marker + "\n"); err != nil {
			return "", err
		}
		return "appended _pylon/ to .gitignore", nil
	}
	if err := os.WriteFile(path, []byte(marker+"\n"), 0o644); err != nil {
		return "", err
	}
	return "wrote .gitignore with _pylon/", nil
}

func EnsureHooks(kbRoot string, force bool) (Result, error) {
	var res Result

	// The toplevel comes back absolute; the KB must be compared in kind.
	if abs, err := filepath.Abs(kbRoot); err == nil {
		kbRoot = abs
	}
	top, err := gitTopLevel(kbRoot)
	if err != nil {
		return res, err
	}
	if filepath.Clean(top) != filepath.Clean(kbRoot) {
		return res, fmt.Errorf("KB is not at the repository root (%s); hooks would gate the wrong repo", top)
	}

	curBytes, err := resolve.GitRun(top, nil, "config", "--get", "core.hooksPath")
	currentPath := strings.TrimSpace(string(curBytes))
	if err == nil && currentPath != "" && currentPath != ".githooks" && !force {
		return res, fmt.Errorf("%w: %s (use pylon install --force to replace)", ErrHooksPathConflict, currentPath)
	}
	if err == nil && currentPath != "" && currentPath != ".githooks" && force {
		res.PreviousHooksPath = currentPath
	}

	if err := os.MkdirAll(filepath.Join(top, ".githooks"), 0o755); err != nil {
		return res, err
	}
	for _, name := range hookNames {
		dst := filepath.Join(top, ".githooks", name)
		body, err := assets.ReadFile("assets/" + name)
		if err != nil {
			return res, err
		}
		existing, statErr := os.ReadFile(dst)
		switch {
		case statErr == nil && string(existing) == string(body):
			res.SkippedHooks = append(res.SkippedHooks, name)
		case statErr == nil && !force:
			// Keep a locally modified hook, but flag the drift.
			res.DriftedHooks = append(res.DriftedHooks, name)
		default:
			// A forced overwrite of an existing hook keeps the old copy
			// beside it, so a takeover is reversible.
			if statErr == nil {
				bak := dst + ".bak." + time.Now().Format("20060102-150405")
				if err := os.WriteFile(bak, existing, 0o755); err != nil {
					return res, err
				}
			}
			// Never write through a symlink: replace the link with a
			// real hook file and leave the link target untouched.
			if info, err := os.Lstat(dst); err == nil && info.Mode()&os.ModeSymlink != 0 {
				if err := os.Remove(dst); err != nil {
					return res, err
				}
			}
			if err := os.WriteFile(dst, body, 0o755); err != nil {
				return res, err
			}
			res.WroteHooks = append(res.WroteHooks, name)
		}
		if info, err := os.Stat(dst); err == nil && info.Mode()&0o111 == 0 {
			// Git silently ignores non-executable hooks.
			if err := os.Chmod(dst, 0o755); err != nil {
				return res, err
			}
		}
	}

	want := ".githooks"
	out, err := resolve.GitRun(top, nil, "config", "--get", "core.hooksPath")
	if err != nil || strings.TrimSpace(string(out)) != want {
		if _, err := resolve.GitRun(top, nil, "config", "core.hooksPath", want); err != nil {
			return res, err
		}
		res.HooksPathSet = true
	}

	res.BinaryOK = BinaryPresent(top)

	// core.hooksPath benches any legacy scripts in .git/hooks; the
	// operator must hear about them rather than trust a gate that
	// silently stopped running.
	for _, name := range hookNames {
		if st, err := os.Stat(filepath.Join(top, ".git", "hooks", name)); err == nil && st.Mode().IsRegular() {
			res.Warnings = append(res.Warnings,
				"legacy .git/hooks/"+name+" exists; core.hooksPath .githooks now disables it")
		}
	}
	return res, nil
}

// BinaryPresent reports whether a built CLI exists beside the KB
// (bin/pylon, or bin/pylon.exe on Windows). Install refuses before it
// wires anything when this is false, so gates never hand over to an
// engine that cannot run.
func BinaryPresent(top string) bool {
	for _, name := range []string{"pylon", "pylon.exe"} {
		if st, err := os.Stat(filepath.Join(top, "bin", name)); err == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func gitTopLevel(kbRoot string) (string, error) {
	out, err := resolve.GitRun(kbRoot, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("%s: %w", kbRoot, ErrNotGit)
	}
	return strings.TrimSpace(string(out)), nil
}

// HookState is the pure picture of gate wiring doctor reports on:
// which shipped hooks are absent from .githooks, which were locally
// edited, and what core.hooksPath currently says.
type HookState struct {
	Missing   []string
	Drifted   []string
	HooksPath string
	InGitRepo bool
	RepoRoot  string
}

// CheckHooks inspects gate wiring without writing anything. Outside a
// git repository it reports InGitRepo false and leaves the rest empty;
// hooks are meaningless there.
func CheckHooks(kbRoot string) HookState {
	var st HookState
	top, err := gitTopLevel(kbRoot)
	if err != nil {
		return st
	}
	st.InGitRepo = true
	st.RepoRoot = top
	if cur, err := resolve.GitRun(top, nil, "config", "--get", "core.hooksPath"); err == nil {
		st.HooksPath = strings.TrimSpace(string(cur))
	}
	for _, name := range hookNames {
		dst := filepath.Join(top, ".githooks", name)
		existing, statErr := os.ReadFile(dst)
		want, assetErr := assets.ReadFile("assets/" + name)
		switch {
		case statErr != nil:
			st.Missing = append(st.Missing, name)
		case assetErr == nil && string(existing) != string(want):
			st.Drifted = append(st.Drifted, name)
		}
	}
	return st
}
