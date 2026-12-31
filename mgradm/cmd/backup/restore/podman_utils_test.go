// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uyuni-project/uyuni-tools/mgradm/cmd/backup/shared"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

// fakePodman puts a podman script first in the PATH and returns the path to the file logging its calls.
// The script pretends the uyuni network exists or not and does nothing for all other commands.
func fakePodman(t *testing.T, networkExists bool) string {
	t.Helper()

	binDir := t.TempDir()
	callsLog := filepath.Join(binDir, "calls.log")
	existsCode := 1
	if networkExists {
		existsCode = 0
	}
	script := fmt.Sprintf(`#!/bin/sh
echo "$*" >>"%s"
if [ "$1 $2" = "network exists" ]; then
	exit %d
fi
`, callsLog, existsCode)
	if err := os.WriteFile(filepath.Join(binDir, "podman"), []byte(script), 0700); err != nil {
		t.Fatalf("failed to write fake podman: %s", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return callsLog
}

// Without a podman configuration backup the default network is used: a dry run must not touch the existing one.
func TestRestorePodmanConfigDefaultNetworkDryRun(t *testing.T) {
	tests := []struct {
		name          string
		networkExists bool
		force         bool
		expectError   bool
	}{
		{name: "existing network, forced", networkExists: true, force: true},
		{name: "existing network, not forced", networkExists: true, expectError: true},
		{name: "missing network, forced", force: true},
		{name: "missing network, not forced"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			callsLog := fakePodman(t, test.networkExists)
			flags := &shared.Flagpole{DryRun: true, ForceRestore: test.force}

			// The empty input directory has no podman configuration backup
			err := restorePodmanConfig(t.TempDir(), flags)
			testutils.AssertEquals(t, "Unexpected error state", test.expectError, err != nil)

			calls := testutils.ReadFile(t, callsLog)
			testutils.AssertStringContains(t, "Fake podman not used", calls, "network exists uyuni")
			for _, command := range []string{"network rm", "network create"} {
				testutils.AssertTrue(t, fmt.Sprintf("Dry run called podman %s:\n%s", command, calls),
					!strings.Contains(calls, command))
			}
		})
	}
}
