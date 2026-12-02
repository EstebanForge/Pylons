// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"reflect"
	"testing"
)

// ParseBytes rejects unknown keys by checking a hand-written list. The
// list and the Config struct must stay in sync, or a new knob either
// fails every ledger or silently does nothing.
func TestKnownConfigKeysMatchStruct(t *testing.T) {
	known := map[string]bool{}
	for _, key := range knownConfigKeys() {
		known[key] = true
	}
	want := map[string]bool{}
	typ := reflect.TypeOf(Config{})
	for i := 0; i < typ.NumField(); i++ {
		tag := typ.Field(i).Tag.Get("yaml")
		if tag == "" || tag == "-" {
			continue
		}
		want[tag] = true
	}
	for key := range want {
		if !known[key] {
			t.Errorf("Config field %q missing from the known-key list; a ledger using it now fails to load", key)
		}
	}
	for key := range known {
		if !want[key] {
			t.Errorf("known-key list carries %q but no Config field declares it", key)
		}
	}
}
