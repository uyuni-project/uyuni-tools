// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"os"
	"path"
	"testing"

	"github.com/uyuni-project/uyuni-tools/mgradm/cmd/backup/shared"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestGatherVolumesToRestoreSkipDatabase(t *testing.T) {
	source := t.TempDir()
	volumeDir := path.Join(source, "volumes")
	testutils.AssertNoError(t, "failed to create the volumes directory", os.Mkdir(volumeDir, 0700))
	for _, name := range []string{"etc-rhn.tar", "etc-rhn.tar.sha256sum", "var-pgsql.tar", "var-pgsql.tar.sha256sum"} {
		testutils.AssertNoError(t, "failed to create "+name, os.WriteFile(path.Join(volumeDir, name), nil, 0600))
	}

	etcRhn := path.Join(volumeDir, "etc-rhn.tar")
	varPgsql := path.Join(volumeDir, "var-pgsql.tar")

	tests := []struct {
		name         string
		skipDatabase bool
		expected     []string
	}{
		{name: "database skipped", skipDatabase: true, expected: []string{etcRhn}},
		{name: "database included", skipDatabase: false, expected: []string{etcRhn, varPgsql}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// ForceRestore makes the result independent of the volumes existing on the test machine.
			flags := &shared.Flagpole{SkipDatabase: test.skipDatabase, ForceRestore: true}

			actual, err := gatherVolumesToRestore(source, flags)
			testutils.AssertNoError(t, "unexpected error", err)
			testutils.AssertEquals(t, "unexpected volumes to restore", test.expected, actual)
		})
	}
}
