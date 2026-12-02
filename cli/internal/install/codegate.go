// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package install

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/estebanforge/pylons/cli/internal/config"
	"github.com/estebanforge/pylons/cli/internal/resolve"
)

// CodeHooksDir is the hooks directory the code-repo gate uses,
// distinct from the ledger's .githooks so one repo can carry both.
const CodeHooksDir = ".pylon-githooks"

// aliasRe is the closed alias set the shim can embed safely.
var aliasRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// InstallCodeGate wires the code-repository gate into the checkout a
// ledger project maps: a pre-commit shim under .pylon-githooks,
// core.hooksPath pointing there, and the pylons.root pointer carrying
// the absolute ledger path. The pointer and the hooksPath are git
// config --local values; they stay out of the team tree. A foreign
// core.hooksPath conflicts unless force takes it over. The checkout
// must be the toplevel of its own git repository, or hooks would gate
// the wrong repo.
func InstallCodeGate(kbRoot, alias string, force bool) (Result, error) {
	var res Result

	if abs, err := filepath.Abs(kbRoot); err == nil {
		kbRoot = abs
	}
	cfg, err := config.Load(kbRoot)
	if err != nil {
		return res, fmt.Errorf("manifests/pylons.yaml: %w", err)
	}
	if _, ok := cfg.Projects[alias]; !ok {
		return res, fmt.Errorf("project %q is not in manifests/pylons.yaml", alias)
	}
	if !aliasRe.MatchString(alias) {
		// The shim embeds the alias inside a quoted shell string; an
		// alias outside this closed set could break out of it.
		return res, fmt.Errorf("project alias %q carries characters outside [A-Za-z0-9._-]; rename it before wiring the gate", alias)
	}
	if strings.ContainsAny(kbRoot, "\"$`\\\n") {
		// The shim embeds the ledger root the same way.
		return res, fmt.Errorf("ledger path %q carries characters the shim cannot embed safely; move the ledger", kbRoot)
	}
	checkout := cfg.ProjectPath(kbRoot, alias)
	if checkout == "" {
		return res, fmt.Errorf("project %q carries no path", alias)
	}
	if _, err := os.Stat(checkout); err != nil {
		return res, fmt.Errorf("project %q path %s: %w", alias, checkout, err)
	}
	top, err := gitTopLevel(checkout)
	if err != nil {
		return res, err
	}
	if filepath.Clean(resolve.EvalRoot(top)) != filepath.Clean(resolve.EvalRoot(checkout)) {
		return res, fmt.Errorf("project %q checkout is not at the repository root (%s); hooks would gate the wrong repo", alias, top)
	}

	curBytes, err := resolve.GitRun(top, nil, "config", "--local", "--get", "core.hooksPath")
	currentPath := strings.TrimSpace(string(curBytes))
	ours := filepath.Join(top, CodeHooksDir)
	if err == nil && currentPath != "" && currentPath != ours && !force {
		return res, fmt.Errorf("%w: %s (use pylon install --project %s --force to replace)", ErrHooksPathConflict, currentPath, alias)
	}
	if err == nil && currentPath != "" && currentPath != ours && force {
		res.PreviousHooksPath = currentPath
	}

	if err := os.MkdirAll(filepath.Join(top, CodeHooksDir), 0o755); err != nil {
		return res, err
	}
	shim, err := renderCodeShim(kbRoot, alias)
	if err != nil {
		return res, err
	}
	if err := os.WriteFile(filepath.Join(top, CodeHooksDir, "pre-commit"), []byte(shim), 0o755); err != nil {
		return res, err
	}
	res.WroteHooks = []string{"pre-commit"}

	if _, err := resolve.GitRun(top, nil, "config", "--local", "pylons.root", kbRoot); err != nil {
		return res, fmt.Errorf("set pylons.root: %w", err)
	}
	hooksPath := filepath.Join(top, CodeHooksDir)
	if _, err := resolve.GitRun(top, nil, "config", "--local", "core.hooksPath", hooksPath); err != nil {
		return res, fmt.Errorf("set core.hooksPath: %w", err)
	}
	exclude := filepath.Join(top, ".git", "info", "exclude")
	if err := appendLocalExclude(exclude, CodeHooksDir+"/"); err != nil {
		return res, err
	}
	res.HooksPathSet = true
	return res, nil
}

// appendLocalExclude keeps one marker line in .git/info/exclude, the
// local-only gitignore; fail-open would leave the shim committable, so
// a write error surfaces.
func appendLocalExclude(path, marker string) error {
	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil {
		for _, line := range strings.Split(string(existing), "\n") {
			if strings.TrimSpace(line) == marker {
				return nil
			}
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if len(existing) > 0 && !strings.HasSuffix(string(existing), "\n") {
		if _, err := f.WriteString("\n"); err != nil {
			return err
		}
	}
	_, err = f.WriteString(marker + "\n")
	return err
}

func renderCodeShim(root, alias string) (string, error) {
	tmpl, err := assets.ReadFile("assets/code-pre-commit")
	if err != nil {
		return "", err
	}
	body := string(tmpl)
	body = strings.ReplaceAll(body, "__PYLON_ROOT__", root)
	body = strings.ReplaceAll(body, "__PYLON_ALIAS__", alias)
	return body, nil
}
