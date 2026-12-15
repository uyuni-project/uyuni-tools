// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"os"
	"path"
	"strings"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestIsEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	testutils.AssertTrue(t, "new directory should be empty", IsEmptyDirectory(dir))

	testutils.WriteFile(t, path.Join(dir, "file"), "content")
	testutils.AssertTrue(t, "directory with a file should not be empty", !IsEmptyDirectory(dir))
}

func TestRemoveDirectory(t *testing.T) {
	dir := path.Join(t.TempDir(), "empty")
	testutils.AssertNoError(t, "failed to create directory", os.Mkdir(dir, 0700))

	testutils.AssertNoError(t, "failed to remove empty directory", RemoveDirectory(dir))
	testutils.AssertTrue(t, "directory still exists", !FileExists(dir))
}

func TestRemoveDirectoryErrors(t *testing.T) {
	dir := t.TempDir()
	testutils.WriteFile(t, path.Join(dir, "file"), "content")

	testutils.AssertError(t, "Cannot remove "+dir, RemoveDirectory(dir))
	testutils.AssertTrue(t, "directory with content was removed", FileExists(dir))

	missing := path.Join(dir, "missing")
	testutils.AssertError(t, "Cannot remove "+missing, RemoveDirectory(missing))
}

func TestFileExists(t *testing.T) {
	dir := t.TempDir()
	file := path.Join(dir, "file")
	testutils.WriteFile(t, file, "content")

	testutils.AssertTrue(t, "existing file not found", FileExists(file))
	testutils.AssertTrue(t, "existing directory not found", FileExists(dir))
	testutils.AssertTrue(t, "missing file found", !FileExists(path.Join(dir, "missing")))
}

func TestReadFile(t *testing.T) {
	file := path.Join(t.TempDir(), "file")
	testutils.WriteFile(t, file, "line 1\nline 2\n")

	testutils.AssertEquals(t, "unexpected content", "line 1\nline 2\n", string(ReadFile(file)))
}

func TestGetFileBoolean(t *testing.T) {
	data := []struct {
		content  string
		expected bool
	}{
		{"0", false},
		{"0\n", false},
		{"  0  ", false},
		{"1", true},
		{"1\n", true},
		{"Y", true},
	}

	for _, test := range data {
		file := path.Join(t.TempDir(), "value")
		testutils.WriteFile(t, file, test.content)
		testutils.AssertEquals(t, "unexpected value for "+test.content, test.expected, GetFileBoolean(file))
	}
}

func TestUninstallFile(t *testing.T) {
	dir := t.TempDir()
	file := path.Join(dir, "uyuni-server.service")
	testutils.WriteFile(t, file, "[Unit]")

	UninstallFile(file, true)
	testutils.AssertTrue(t, "dry run removed the file", FileExists(file))

	UninstallFile(file, false)
	testutils.AssertTrue(t, "file was not removed", !FileExists(file))

	// Removing a missing file is not an error
	UninstallFile(file, false)
}

func TestTempDir(t *testing.T) {
	dir, cleaner, err := TempDir()
	testutils.AssertNoError(t, "failed to create temporary directory", err)
	testutils.AssertTrue(t, "unexpected directory name "+dir, strings.HasPrefix(path.Base(dir), "mgradm-"))
	testutils.AssertTrue(t, "temporary directory not created", FileExists(dir))

	testutils.WriteFile(t, path.Join(dir, "file"), "content")
	cleaner()
	testutils.AssertTrue(t, "temporary directory not removed", !FileExists(dir))
}

func TestCopyFile(t *testing.T) {
	dir := t.TempDir()
	src := path.Join(dir, "src")
	// Bigger than the copy buffer to go through several reads
	content := strings.Repeat("0123456789abcdef", 200)
	testutils.WriteFile(t, src, content)

	dst, err := os.Create(path.Join(dir, "dst"))
	testutils.AssertNoError(t, "failed to create destination", err)

	testutils.AssertNoError(t, "failed to copy file", CopyFile(src, dst))
	testutils.AssertNoError(t, "failed to close destination", dst.Close())

	testutils.AssertEquals(t, "unexpected copied content", content, testutils.ReadFile(t, dst.Name()))
}

func TestCopyEmptyFile(t *testing.T) {
	dir := t.TempDir()
	src := path.Join(dir, "src")
	testutils.WriteFile(t, src, "")

	dst, err := os.Create(path.Join(dir, "dst"))
	testutils.AssertNoError(t, "failed to create destination", err)
	defer dst.Close()

	testutils.AssertNoError(t, "failed to copy empty file", CopyFile(src, dst))
	testutils.AssertEquals(t, "unexpected copied content", "", testutils.ReadFile(t, dst.Name()))
}

func TestCopyFileMissingSource(t *testing.T) {
	dir := t.TempDir()
	dst, err := os.Create(path.Join(dir, "dst"))
	testutils.AssertNoError(t, "failed to create destination", err)
	defer dst.Close()

	missing := path.Join(dir, "missing")
	testutils.AssertError(t, "fails to open "+missing, CopyFile(missing, dst))
}
