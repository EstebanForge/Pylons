// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/estebanforge/pylons/cli/internal/resolve"
)

// ExportMachineTLA emits a deterministic TLA+ skeleton for all machines
// declared on an entity document.
func ExportMachineTLA(kbRoot, entityArg string) (string, error) {
	path, err := resolveEntityDocPath(kbRoot, entityArg)
	if err != nil {
		return "", err
	}
	raw, err := readBounded(path)
	if err != nil {
		return "", err
	}
	var meta resolve.DocMeta
	if !resolve.ParseDocMeta(raw, &meta) || len(meta.Machines) == 0 {
		return "", fmt.Errorf("%s declares no machines:", entityArg)
	}
	var out strings.Builder
	for i, m := range meta.Machines {
		if i > 0 {
			out.WriteString("\n")
		}
		out.WriteString(renderMachineTLAModule(m))
	}
	return out.String(), nil
}

func resolveEntityDocPath(kbRoot, entityArg string) (string, error) {
	candidates := []string{
		entityArg,
		filepath.Join(kbRoot, entityArg),
		filepath.Join(kbRoot, "domain", entityArg),
		filepath.Join(kbRoot, "domain", entityArg+".md"),
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("entity document not found: %s", entityArg)
}

func renderMachineTLAModule(m resolve.MachineDecl) string {
	modName := tlaIdent(m.Machine)
	if modName == "" {
		modName = "Machine"
	}
	var b strings.Builder
	b.WriteString("---- MODULE " + modName + " ----\n")
	b.WriteString("EXTENDS Sequences\n\n")
	b.WriteString("VARIABLES state\n\n")
	b.WriteString("States == " + tlaStringSet(m.States) + "\n")
	initStates := m.Initial
	if len(initStates) == 0 {
		initStates = m.States
	}
	b.WriteString("Init == state \\in " + tlaStringSet(initStates) + "\n\n")
	if len(m.Transitions) == 0 {
		b.WriteString("Next == FALSE\n\n")
	} else {
		var stepNames []string
		for _, t := range m.Transitions {
			step := "Step_" + tlaIdent(t.From) + "_" + tlaIdent(t.Event) + "_" + tlaIdent(t.To)
			stepNames = append(stepNames, step)
			b.WriteString(fmt.Sprintf("%s == /\\ state = %q\n%s    /\\ state' = %q\n\n",
				step, t.From, strings.Repeat(" ", len(step)), t.To))
		}
		b.WriteString("Next == " + strings.Join(stepNames, " \\/ ") + "\n\n")
	}
	b.WriteString("TypeOK == state \\in States\n")
	b.WriteString("Spec == Init /\\ [][Next]_state\n")
	b.WriteString("====\n")
	return b.String()
}

func tlaStringSet(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	return "{" + strings.Join(quoted, ", ") + "}"
}

func tlaIdent(s string) string {
	var b strings.Builder
	capNext := true
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			capNext = true
			continue
		}
		if capNext {
			b.WriteRune(unicode.ToUpper(r))
			capNext = false
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
