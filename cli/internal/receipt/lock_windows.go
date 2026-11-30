// Copyright 2026 EstebanForge <esteban at attitude dot cl>
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package receipt

import "os"

// Windows receipts rotate best-effort: no advisory lock, so parallel
// serves there can drop a line under rotation. Fail-open by design.
func lockFile(f *os.File) error   { return nil }
func unlockFile(f *os.File) error { return nil }
