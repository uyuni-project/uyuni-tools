// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"errors"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestSupportDumpCreateErrors(t *testing.T) {
	missingDir := path.Join(t.TempDir(), "nonexistent")
	const container = "uyuni-server"

	tests := []struct {
		name         string
		expectedPath string
		fn           func(string) (string, error)
	}{
		{
			name:         "createLogDump",
			expectedPath: path.Join(missingDir, "logs"),
			fn:           createLogDump,
		},
		{
			name:         "createSystemdDump",
			expectedPath: path.Join(missingDir, "systemd-conf"),
			fn:           createSystemdDump,
		},
		{
			name:         "runPodmanInspectCommand",
			expectedPath: path.Join(missingDir, "inspect-"+container),
			fn: func(dir string) (string, error) {
				return runPodmanInspectCommand(dir, container)
			},
		},
		{
			name:         "fetchBoundFileCommand",
			expectedPath: path.Join(missingDir, "bound-files-"+container),
			fn: func(dir string) (string, error) {
				return fetchBoundFileCommand(dir, container)
			},
		},
		{
			name:         "runJournalCtlCommand",
			expectedPath: path.Join(missingDir, "journalctl-"+container),
			fn: func(dir string) (string, error) {
				return runJournalCtlCommand(dir, container)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.fn(missingDir)
			if err == nil {
				t.Fatalf("expected error when creating file in missing directory, got nil")
			}
			testutils.AssertEquals(t, "Expected empty path on error", "", got)
			if !strings.Contains(err.Error(), tc.expectedPath) {
				t.Errorf("expected error %q to contain %q", err.Error(), tc.expectedPath)
			}
		})
	}
}

func TestSupportDumpSuccess(t *testing.T) {
	origRunCmdOutput := runCmdOutput
	defer func() { runCmdOutput = origRunCmdOutput }()

	boundSource := path.Join(t.TempDir(), "bound.conf")
	if err := os.WriteFile(boundSource, []byte("bound-content\n"), 0o600); err != nil {
		t.Fatalf("failed to write bound source file: %v", err)
	}

	runCmdOutput = func(_ zerolog.Level, command string, _ ...string) ([]byte, error) {
		switch command {
		case "cat":
			return []byte("log-line\n"), nil
		case "systemctl":
			return []byte("unit-content\n"), nil
		case "podman":
			return []byte(boundSource), nil
		case "journalctl":
			return []byte("journal-line\n"), nil
		default:
			return nil, errors.New("unexpected command")
		}
	}

	dir := t.TempDir()
	const container = "uyuni-server"

	logPath, err := createLogDump(dir)
	testutils.AssertNoError(t, "createLogDump should succeed", err)
	testutils.AssertEquals(t, "Unexpected log dump path", path.Join(dir, "logs"), logPath)

	systemdPath, err := createSystemdDump(dir)
	testutils.AssertNoError(t, "createSystemdDump should succeed", err)
	testutils.AssertEquals(t, "Unexpected systemd dump path", path.Join(dir, "systemd-conf"), systemdPath)

	inspectPath, err := runPodmanInspectCommand(dir, container)
	testutils.AssertNoError(t, "runPodmanInspectCommand should succeed", err)
	testutils.AssertEquals(t, "Unexpected inspect dump path", path.Join(dir, "inspect-"+container), inspectPath)

	boundPath, err := fetchBoundFileCommand(dir, container)
	testutils.AssertNoError(t, "fetchBoundFileCommand should succeed", err)
	testutils.AssertEquals(t, "Unexpected bound files dump path", path.Join(dir, "bound-files-"+container), boundPath)
	boundContent, readErr := os.ReadFile(boundPath)
	testutils.AssertNoError(t, "failed to read bound files dump", readErr)
	if !strings.Contains(string(boundContent), "bound-content\n") {
		t.Errorf("expected bound files dump %q to contain bound-content", string(boundContent))
	}

	journalPath, err := runJournalCtlCommand(dir, container)
	testutils.AssertNoError(t, "runJournalCtlCommand should succeed", err)
	testutils.AssertEquals(t, "Unexpected journalctl dump path", path.Join(dir, "journalctl-"+container), journalPath)
	journalContent, readErr := os.ReadFile(journalPath)
	testutils.AssertNoError(t, "failed to read journalctl dump", readErr)
	testutils.AssertEquals(t, "Unexpected journalctl content", "====journalctl====\njournal-line\n", string(journalContent))
}

func TestSupportDumpCmdErrors(t *testing.T) {
	origRunCmdOutput := runCmdOutput
	defer func() { runCmdOutput = origRunCmdOutput }()

	runCmdOutput = func(_ zerolog.Level, _ string, _ ...string) ([]byte, error) {
		return nil, errors.New("command failed")
	}

	dir := t.TempDir()
	const container = "uyuni-server"

	if _, err := createLogDump(dir); err == nil {
		t.Errorf("expected createLogDump to fail when command fails")
	}
	if _, err := createSystemdDump(dir); err == nil {
		t.Errorf("expected createSystemdDump to fail when command fails")
	}
	if _, err := runPodmanInspectCommand(dir, container); err == nil {
		t.Errorf("expected runPodmanInspectCommand to fail when command fails")
	}
	if _, err := fetchBoundFileCommand(dir, container); err == nil {
		t.Errorf("expected fetchBoundFileCommand to fail when command fails")
	}
	if _, err := runJournalCtlCommand(dir, container); err == nil {
		t.Errorf("expected runJournalCtlCommand to fail when command fails")
	}
}
