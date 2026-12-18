// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestIsIpv6EnabledFromFiles(t *testing.T) {
	tempDir := t.TempDir()

	zeroFile := filepath.Join(tempDir, "zero")
	if err := os.WriteFile(zeroFile, []byte("0\n"), 0o600); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}
	oneFile := filepath.Join(tempDir, "one")
	if err := os.WriteFile(oneFile, []byte("1\n"), 0o600); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}
	missingFile := filepath.Join(tempDir, "missing")

	cases := []struct {
		name     string
		files    []string
		expected bool
	}{
		{
			name:     "all zero means enabled",
			files:    []string{zeroFile, zeroFile},
			expected: true,
		},
		{
			name:     "missing module param with zero procfs means enabled",
			files:    []string{missingFile, zeroFile},
			expected: true,
		},
		{
			name:     "one file set to 1 means disabled",
			files:    []string{missingFile, oneFile, zeroFile},
			expected: false,
		},
		{
			name:     "all files missing means disabled",
			files:    []string{missingFile, filepath.Join(tempDir, "also_missing")},
			expected: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actual := isIpv6EnabledFromFiles(tc.files)
			testutils.AssertEquals(t, "Unexpected IPv6 enabled state", tc.expected, actual)
		})
	}
}
