// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"testing"
)

// The scaffold ledger ships with the receipt trail off. New
// instances opt in by uncommenting receipts; nothing may flip the
// default silently.
func TestScaffoldDefaultsReceiptsOff(t *testing.T) {
	cfg, err := Load("../../pylons")
	if err != nil {
		t.Fatalf("scaffold config loads: %v", err)
	}
	if cfg.Receipts {
		t.Fatal("the shipped scaffold must keep the receipt trail off")
	}
}
