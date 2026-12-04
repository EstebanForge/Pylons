// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyStatusRebasesRelativeLinks(t *testing.T) {
	kb := t.TempDir()
	mustWrite(t, filepath.Join(kb, "packages", "pkg-a.md"), "---\ntitle: Pkg A\ntype: package\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\ndescription: d\ntags: []\n---\n\n# Pkg A\n")
	mustWrite(t, filepath.Join(kb, "conventions", "conv-b.md"), "---\ntitle: Conv B\ntype: convention\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\ndescription: d\ntags: []\n---\n\n# Conv B\n")
	mustWrite(t, filepath.Join(kb, "plans", "feature-x.md"), `---
title: Feature X
type: plan
status: in-progress
created: 2026-01-01
updated: 2026-01-01
owners: [Team]
artifact: "PR #12"
links:
  - "../packages/pkg-a.md"
  - "pylon://conventions/conv-b.md"
description: d
tags: []
---

## Design

See [Pkg A](../packages/pkg-a.md#api) and [Conv B](../conventions/conv-b.md).

`+"```"+`
[ignored](../packages/pkg-a.md)
`+"```"+`
`)

	dstRel, findings, err := ApplyStatus(kb, "plans/feature-x.md", "shipped", "D")
	if err != nil {
		t.Fatalf("ApplyStatus error: %v", err)
	}
	if len(findings) > 0 {
		t.Fatalf("unexpected findings: %v", findings)
	}
	if dstRel != "plans/archive/feature-x.md" {
		t.Fatalf("dstRel = %q, want plans/archive/feature-x.md", dstRel)
	}

	gotBytes, err := os.ReadFile(filepath.Join(kb, "plans", "archive", "feature-x.md"))
	if err != nil {
		t.Fatalf("read archived plan: %v", err)
	}
	got := string(gotBytes)
	if !strings.Contains(got, `"../../packages/pkg-a.md"`) {
		t.Errorf("frontmatter link not rebased:\n%s", got)
	}
	if !strings.Contains(got, `"pylon://conventions/conv-b.md"`) {
		t.Errorf("pylon:// link should stay unchanged:\n%s", got)
	}
	if !strings.Contains(got, `[Pkg A](../../packages/pkg-a.md#api)`) {
		t.Errorf("body link with fragment not rebased:\n%s", got)
	}
	if !strings.Contains(got, `[Conv B](../../conventions/conv-b.md)`) {
		t.Errorf("body link not rebased:\n%s", got)
	}
	if !strings.Contains(got, "[ignored](../packages/pkg-a.md)") {
		t.Errorf("fenced code block should not be rewritten:\n%s", got)
	}
}

func TestLintFixRepairsManualArchiveRelativeLinks(t *testing.T) {
	kb := t.TempDir()
	mustWrite(t, filepath.Join(kb, "packages", "pkg-a.md"), "---\ntitle: Pkg A\ntype: package\nstatus: active\ncreated: 2026-01-01\nupdated: 2026-01-01\nowners: [Team]\ndescription: d\ntags: []\n---\n\n# Pkg A\n")
	mustWrite(t, filepath.Join(kb, "plans", "archive", "feature-y.md"), `---
title: Feature Y
type: plan
status: shipped
created: 2026-01-01
updated: 2026-01-01
owners: [Team]
artifact: "PR #14"
links: ["../packages/pkg-a.md"]
description: d
tags: []
---

## Design

See [Pkg A](../packages/pkg-a.md#overview).
`)

	findings := Lint(kb, LintOptions{Fix: true})
	for _, f := range findings {
		if f.RuleID == "PYLON012" {
			t.Fatalf("expected PYLON012 to be fixed by lint --fix, got: %v", f)
		}
	}

	gotBytes, err := os.ReadFile(filepath.Join(kb, "plans", "archive", "feature-y.md"))
	if err != nil {
		t.Fatalf("read fixed plan: %v", err)
	}
	got := string(gotBytes)
	if !strings.Contains(got, `["../../packages/pkg-a.md"]`) {
		t.Errorf("inline frontmatter link not fixed:\n%s", got)
	}
	if !strings.Contains(got, `[Pkg A](../../packages/pkg-a.md#overview)`) {
		t.Errorf("body link not fixed:\n%s", got)
	}
}
