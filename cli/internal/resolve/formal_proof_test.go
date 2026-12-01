// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package resolve

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveTLAAndLean(t *testing.T) {
	proj := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		p := filepath.Join(proj, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("specs/Order.tla", "---- MODULE Order ----\nVARIABLES state\nTypeOK == state \\in {\"draft\", \"paid\"}\nInv(x) == x # \"\"\nTHEOREM Safety == Spec => []TypeOK\n====\n")
	mustWrite("proofs/Order.lean", "theorem inv_preserved : True := by trivial\nprivate lemma helper_ok : True := by trivial\ndef stateCount : Nat := 2\n")

	reg := NewRegistryWithOptions(RegistryOptions{})
	if !reg.SupportsKind(KindTLA) || !reg.SupportsKind(KindLean) {
		t.Fatal("registry must support tla and lean core kinds")
	}

	cases := []struct {
		name string
		kind Kind
		id   string
		want bool
	}{
		{"tla invariant", KindTLA, "specs/Order.tla::TypeOK", true},
		{"tla parameterized operator", KindTLA, "specs/Order.tla::Inv", true},
		{"tla theorem", KindTLA, "specs/Order.tla::Safety", true},
		{"tla repo uri", KindTLA, "repo://app/specs/Order.tla::TypeOK", true},
		{"tla missing invariant", KindTLA, "specs/Order.tla::MissingInv", false},
		{"tla missing file", KindTLA, "specs/Missing.tla::TypeOK", false},
		{"tla wrong extension", KindTLA, "proofs/Order.lean::inv_preserved", false},
		{"lean theorem", KindLean, "proofs/Order.lean::inv_preserved", true},
		{"lean private lemma", KindLean, "proofs/Order.lean::helper_ok", true},
		{"lean def", KindLean, "proofs/Order.lean::stateCount", true},
		{"lean repo uri", KindLean, "repo://app/proofs/Order.lean::inv_preserved", true},
		{"lean missing theorem", KindLean, "proofs/Order.lean::missing_thm", false},
		{"lean missing file", KindLean, "proofs/Missing.lean::inv_preserved", false},
		{"lean wrong extension", KindLean, "specs/Order.tla::TypeOK", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := reg.Resolve(proj, tc.kind, tc.id)
			if v.Resolved != tc.want {
				t.Fatalf("Resolve(%s, %q) = %+v, want resolved=%v", tc.kind, tc.id, v, tc.want)
			}
		})
	}
}
