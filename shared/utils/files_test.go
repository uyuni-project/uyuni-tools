// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestReadFile(t *testing.T) {
	tempDir := t.TempDir()
	existingFile := filepath.Join(tempDir, "test.txt")
	expected := "hello world"
	if err := os.WriteFile(existingFile, []byte(expected), 0o600); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	content, err := ReadFile(existingFile)
	testutils.AssertNoError(t, "Unexpected error reading existing file", err)
	testutils.AssertEquals(t, "Unexpected file content", expected, string(content))

	_, err = ReadFile(filepath.Join(tempDir, "missing.txt"))
	testutils.AssertTrue(t, "Expected an error for missing file", err != nil)
	testutils.AssertTrue(t, "Expected os.ErrNotExist", errors.Is(err, os.ErrNotExist))
}

func TestGetFileBoolean(t *testing.T) {
	tempDir := t.TempDir()

	cases := []struct {
		name     string
		content  string
		expected bool
	}{
		{name: "zero", content: "0\n", expected: false},
		{name: "zero with spaces", content: " 0 ", expected: false},
		{name: "one", content: "1\n", expected: true},
		{name: "empty", content: "", expected: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(tempDir, tc.name)
			if err := os.WriteFile(file, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("failed to write test file: %v", err)
			}
			val, err := GetFileBoolean(file)
			testutils.AssertNoError(t, "Unexpected error", err)
			testutils.AssertEquals(t, "Unexpected boolean value", tc.expected, val)
		})
	}

	_, err := GetFileBoolean(filepath.Join(tempDir, "missing"))
	testutils.AssertTrue(t, "Expected an error for missing file", err != nil)
	testutils.AssertTrue(t, "Expected os.ErrNotExist", errors.Is(err, os.ErrNotExist))
}
