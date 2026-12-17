// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

// readTarGz returns the content of the regular files of a tar.gz archive indexed by name.
func readTarGz(t *testing.T, archive string) map[string]string {
	file, err := os.Open(archive)
	testutils.AssertNoError(t, "failed to open "+archive, err)
	defer file.Close()

	gz, err := gzip.NewReader(file)
	testutils.AssertNoError(t, "failed to read gzip stream", err)
	reader := tar.NewReader(gz)

	files := map[string]string{}
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		testutils.AssertNoError(t, "failed to read tar entry", err)
		if header.Typeflag != tar.TypeReg {
			continue
		}
		content, err := io.ReadAll(reader)
		testutils.AssertNoError(t, "failed to read "+header.Name, err)
		files[header.Name] = string(content)
	}
	return files
}

func TestGetSupportConfigFileSaveName(t *testing.T) {
	name := GetSupportConfigFileSaveName()
	testutils.AssertTrue(t, "unexpected file name "+name, regexp.MustCompile(`^scc_.+_\d{8}_\d{4}$`).MatchString(name))
}

func TestCreateSupportConfigTarball(t *testing.T) {
	dataDir := t.TempDir()
	outDir := t.TempDir()
	logFile := path.Join(dataDir, "server.log")
	confFile := path.Join(dataDir, "rhn.conf")
	testutils.WriteFile(t, logFile, "log content")
	testutils.WriteFile(t, confFile, "conf content")

	files := []string{logFile, path.Join(dataDir, "missing.log"), confFile}
	testutils.AssertNoError(t, "failed to create tarball", CreateSupportConfigTarball(outDir, files))

	tarballs, err := filepath.Glob(path.Join(outDir, "scc_*.tar.gz"))
	testutils.AssertNoError(t, "failed to list tarballs", err)
	testutils.AssertEquals(t, "unexpected number of tarballs", 1, len(tarballs))

	// The files are stored in a folder named like the tarball
	folder := strings.TrimSuffix(path.Base(tarballs[0]), ".tar.gz")
	expected := map[string]string{
		path.Join(folder, "server.log"): "log content",
		path.Join(folder, "rhn.conf"):   "conf content",
	}
	testutils.AssertEquals(t, "unexpected tarball content", expected, readTarGz(t, tarballs[0]))
}

func TestCreateSupportConfigTarballInWorkingDirectory(t *testing.T) {
	outDir := t.TempDir()
	cwd, err := os.Getwd()
	testutils.AssertNoError(t, "failed to get working directory", err)
	testutils.AssertNoError(t, "failed to change directory", os.Chdir(outDir))
	t.Cleanup(func() {
		_ = os.Chdir(cwd)
	})

	testutils.AssertNoError(t, "failed to create tarball", CreateSupportConfigTarball(".", []string{}))

	tarballs, err := filepath.Glob(path.Join(outDir, "scc_*.tar.gz"))
	testutils.AssertNoError(t, "failed to list tarballs", err)
	testutils.AssertEquals(t, "tarball not created in the working directory", 1, len(tarballs))
	testutils.AssertEquals(t, "empty tarball should have no file", 0, len(readTarGz(t, tarballs[0])))
}

func TestHostedContainers(t *testing.T) {
	data := `
    /etc/systemd/system/uyuni-server.service
	/etc/systemd/system/uyuni-server-attestation@.service
	`

	expected := []string{`uyuni-server`, `uyuni-server-attestation@`}

	actual := GetContainersFromSystemdFiles(data)

	testutils.AssertEquals(t, "Unexpected containers", expected, actual)
}
