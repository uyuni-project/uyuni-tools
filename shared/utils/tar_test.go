// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

const dataDir = "data"
const outDir = "out"

const file1Content = "file1 content"

var filesData = map[string]string{
	"file1":     file1Content,
	"sub/file2": "file2 content",
}

// Prepare test files to include in the tarball.
func setup(t *testing.T) string {
	dir := t.TempDir()

	// Create sub directories for the data and the test
	for _, dirPath := range []string{dataDir, outDir} {
		subDir := path.Join(dir, dirPath)
		err := os.Mkdir(subDir, 0700)
		testutils.AssertNoError(t, "failed to create "+dirPath+" directory", err)
	}

	// Add some content to the data directory
	for name, content := range filesData {
		filePath := path.Dir(name)
		if filePath != "." {
			absDir := path.Join(dir, dataDir, filePath)
			err := os.MkdirAll(absDir, 0700)
			testutils.AssertNoError(t, "failed to create subdirectory "+absDir+" for test", err)
		}
		testutils.WriteFile(t, path.Join(dir, dataDir, name), content)
	}

	return dir
}

func TestWriteTarGz(t *testing.T) {
	tmpDir := setup(t)

	// Create the tarball
	tarballPath := path.Join(tmpDir, "test.tar.gz")
	tarball, err := NewTarGz(tarballPath)
	testutils.AssertNoError(t, "failed to create tarball", err)
	err = tarball.AddFile(path.Join(tmpDir, dataDir, "file1"), "otherfile1")
	testutils.AssertNoError(t, "failed to add file1 to tarball", err)
	err = tarball.AddFile(path.Join(tmpDir, dataDir, "sub/file2"), "sub/file2")
	testutils.AssertNoError(t, "failed to add sub/file2 to tarball", err)
	tarball.Close()

	// Check the tarball using the tar utility
	testDir := path.Join(tmpDir, outDir)
	out, err := exec.Command("tar", "xzf", tarballPath, "-C", testDir).CombinedOutput()
	testutils.AssertNoError(t, "failed to extract generated tarball: "+string(out), err)

	// Ensure we have all expected files
	for _, file := range []string{"otherfile1", "sub/file2"} {
		testutils.AssertTrue(t, "Missing "+file+" in archive", FileExists(path.Join(testDir, file)))
	}

	// Check the content of a file
	testutils.AssertEquals(
		t, "expected otherfile1 content", file1Content, testutils.ReadFile(t, path.Join(testDir, "otherfile1")),
	)
}

func TestWriteTarGzDirectory(t *testing.T) {
	tmpDir := setup(t)

	// Create the tarball
	tarballPath := path.Join(tmpDir, "test-dir.tar.gz")
	tarball, err := NewTarGz(tarballPath)
	testutils.AssertNoError(t, "failed to create tarball", err)
	err = tarball.AddFile(path.Join(tmpDir, dataDir), "collected")
	testutils.AssertNoError(t, "failed to add directory to tarball", err)
	tarball.Close()

	// Check the tarball using the tar utility
	testDir := path.Join(tmpDir, outDir)
	out, err := exec.Command("tar", "xzf", tarballPath, "-C", testDir).CombinedOutput()
	testutils.AssertNoError(t, "failed to extract generated tarball: "+string(out), err)

	// Ensure all files from the source directory are present in the archive path
	for name, content := range filesData {
		outputPath := path.Join(testDir, "collected", name)
		testutils.AssertEquals(t, "expected content for "+outputPath, content, testutils.ReadFile(t, outputPath))
	}
}

func TestWriteTarGzDirectoryDoesNotFollowSymlink(t *testing.T) {
	tmpDir := setup(t)

	dataPath := path.Join(tmpDir, dataDir)
	err := os.Symlink(".", path.Join(dataPath, "loop"))
	testutils.AssertNoError(t, "failed to create test symlink", err)

	tarballPath := path.Join(tmpDir, "test-symlink.tar.gz")
	tarball, err := NewTarGz(tarballPath)
	testutils.AssertNoError(t, "failed to create tarball", err)
	err = tarball.AddFile(dataPath, "collected")
	testutils.AssertNoError(t, "failed to add directory with symlink to tarball", err)
	tarball.Close()

	testDir := path.Join(tmpDir, outDir)
	out, err := exec.Command("tar", "xzf", tarballPath, "-C", testDir).CombinedOutput()
	testutils.AssertNoError(t, "failed to extract generated tarball: "+string(out), err)

	loopPath := path.Join(testDir, "collected", "loop")
	info, err := os.Lstat(loopPath)
	testutils.AssertNoError(t, "failed to stat extracted symlink", err)
	testutils.AssertTrue(t, "expected symlink: "+loopPath, info.Mode()&os.ModeSymlink != 0)

	link, err := os.Readlink(loopPath)
	testutils.AssertNoError(t, "failed to read extracted symlink target", err)
	testutils.AssertEquals(t, "expected symlink target '.'", ".", link)
}

func TestExtractTarGz(t *testing.T) {
	tmpDir := setup(t)

	// Create an archive using the tar tool
	tarballPath := path.Join(tmpDir, "test.tar.gz")
	dataPath := path.Join(tmpDir, dataDir)
	out, err := exec.Command("tar", "czf", tarballPath, "-C", dataPath, ".").CombinedOutput()
	testutils.AssertNoError(t, "failed to create test tar.gz: "+string(out), err)

	// Extract the tarball
	testDir := path.Join(tmpDir, outDir)
	err = ExtractTarGz(tarballPath, testDir)
	testutils.AssertNoError(t, "Failed to extract tar.gz", err)

	// Check the extracted content
	for name, content := range filesData {
		testutils.AssertEquals(t, "expected content for "+name, content, testutils.ReadFile(t, path.Join(testDir, name)))
	}
}

type tarEntry struct {
	name     string
	body     string
	typeflag byte
	linkname string
}

func writeCustomTarGz(t *testing.T, tarballPath string, entries []tarEntry) {
	t.Helper()

	f, err := os.Create(tarballPath)
	testutils.AssertNoError(t, "failed to create tar.gz file", err)
	defer f.Close()

	gw := gzip.NewWriter(f)
	defer gw.Close()

	tw := tar.NewWriter(gw)
	defer tw.Close()

	for _, entry := range entries {
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     entry.name,
			Mode:     0644,
			Size:     int64(len(entry.body)),
			Typeflag: typeflag,
			Linkname: entry.linkname,
		}
		if typeflag == tar.TypeDir {
			hdr.Mode = 0755
			hdr.Size = 0
		}
		err := tw.WriteHeader(hdr)
		testutils.AssertNoError(t, "failed to write tar header for "+entry.name, err)
		if typeflag == tar.TypeReg && len(entry.body) > 0 {
			_, err = tw.Write([]byte(entry.body))
			testutils.AssertNoError(t, "failed to write tar body for "+entry.name, err)
		}
	}
}

func TestExtractTarGzRelativeDstPath(t *testing.T) {
	tmpDir := setup(t)

	origDir, err := os.Getwd()
	testutils.AssertNoError(t, "failed to get working directory", err)
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
	})
	err = os.Chdir(tmpDir)
	testutils.AssertNoError(t, "failed to change working directory", err)

	tarballPath := filepath.Join(tmpDir, "relative.tar.gz")
	writeCustomTarGz(t, tarballPath, []tarEntry{
		{name: "hello.txt", body: "hello relative"},
	})

	err = ExtractTarGz(tarballPath, "./out")
	testutils.AssertNoError(t, "failed to extract to relative dstPath", err)

	got := testutils.ReadFile(t, filepath.Join(tmpDir, outDir, "hello.txt"))
	testutils.AssertEquals(t, "expected extracted content", "hello relative", got)
}

func TestExtractTarGzZipSlipSiblingPrefix(t *testing.T) {
	tmpDir := t.TempDir()
	dstDir := filepath.Join(tmpDir, "foo")
	err := os.MkdirAll(dstDir, 0755)
	testutils.AssertNoError(t, "failed to create dstDir", err)

	tarballPath := filepath.Join(tmpDir, "zipslip.tar.gz")
	writeCustomTarGz(t, tarballPath, []tarEntry{
		{name: "../foobar/evil.txt", body: "pwned"},
		{name: "../../outside.txt", body: "pwned"},
		{name: "safe.txt", body: "safe"},
	})

	err = ExtractTarGz(tarballPath, dstDir)
	testutils.AssertNoError(t, "ExtractTarGz should skip traversal entries without error", err)

	testutils.AssertTrue(t, "safe file should exist", FileExists(filepath.Join(dstDir, "safe.txt")))
	testutils.AssertTrue(
		t,
		"sibling prefix traversal file must not exist",
		!FileExists(filepath.Join(tmpDir, "foobar", "evil.txt")),
	)
	testutils.AssertTrue(
		t,
		"parent traversal file must not exist",
		!FileExists(filepath.Join(tmpDir, "..", "outside.txt")),
	)
}

func TestExtractTarGzNestedWithoutDirHeaders(t *testing.T) {
	tmpDir := t.TempDir()
	dstDir := filepath.Join(tmpDir, "out")
	tarballPath := filepath.Join(tmpDir, "nested.tar.gz")

	writeCustomTarGz(t, tarballPath, []tarEntry{
		{name: "a/b/c/deep.txt", body: "deep content"},
	})

	err := ExtractTarGz(tarballPath, dstDir)
	testutils.AssertNoError(t, "failed to extract nested file without dir headers", err)

	got := testutils.ReadFile(t, filepath.Join(dstDir, "a", "b", "c", "deep.txt"))
	testutils.AssertEquals(t, "expected nested file content", "deep content", got)
}

func TestExtractTarGzSymlinks(t *testing.T) {
	tmpDir := t.TempDir()
	dstDir := filepath.Join(tmpDir, "out")
	tarballPath := filepath.Join(tmpDir, "symlinks.tar.gz")

	writeCustomTarGz(t, tarballPath, []tarEntry{
		{name: "target.txt", body: "target"},
		{name: "sub/goodlink", typeflag: tar.TypeSymlink, linkname: "../target.txt"},
		{name: "abslink", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
		{name: "escapelink", typeflag: tar.TypeSymlink, linkname: "../../outside"},
	})

	err := ExtractTarGz(tarballPath, dstDir)
	testutils.AssertNoError(t, "failed to extract tarball with symlinks", err)

	goodLinkPath := filepath.Join(dstDir, "sub", "goodlink")
	info, err := os.Lstat(goodLinkPath)
	testutils.AssertNoError(t, "expected good symlink to exist", err)
	testutils.AssertTrue(t, "expected symlink mode", info.Mode()&os.ModeSymlink != 0)

	linkTarget, err := os.Readlink(goodLinkPath)
	testutils.AssertNoError(t, "failed to read symlink", err)
	testutils.AssertEquals(t, "expected symlink target", "../target.txt", linkTarget)

	_, err = os.Lstat(filepath.Join(dstDir, "abslink"))
	testutils.AssertTrue(t, "absolute symlink should be skipped", os.IsNotExist(err))

	_, err = os.Lstat(filepath.Join(dstDir, "escapelink"))
	testutils.AssertTrue(t, "escaping symlink should be skipped", os.IsNotExist(err))
}

func TestExtractTarGzManyFiles(t *testing.T) {
	tmpDir := t.TempDir()
	dstDir := filepath.Join(tmpDir, "many")
	tarballPath := filepath.Join(tmpDir, "many.tar.gz")

	const fileCount = 1500
	entries := make([]tarEntry, 0, fileCount)
	for i := 0; i < fileCount; i++ {
		entries = append(entries, tarEntry{
			name: fmt.Sprintf("dir-%d/file-%d.txt", i%10, i),
			body: "x",
		})
	}
	writeCustomTarGz(t, tarballPath, entries)

	err := ExtractTarGz(tarballPath, dstDir)
	testutils.AssertNoError(t, "failed to extract archive with many files", err)

	testutils.AssertTrue(t, "expected last file to exist", FileExists(filepath.Join(dstDir, "dir-9", "file-1499.txt")))
}
