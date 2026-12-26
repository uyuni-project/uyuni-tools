// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0
//go:build ptf

package ptf

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/testutils/flagstests"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

func TestParamsParsing(t *testing.T) {
	args := []string{
		"--ptf", "ptf123",
		"--test", "test123",
		"--user", "sccuser",
		"--pullPolicy", "never",
		"--registry", "myoldregistry.com",
		"--registry-host", "myregistry.com",
		"--registry-user", "user",
		"--registry-password", "password",
	}

	args = append(args, flagstests.SCCFlagTestArgs...)

	// Test function asserting that the args are properly parsed
	tester := func(_ *types.GlobalFlags, flags *podmanPTFFlags,
		_ *cobra.Command, _ []string,
	) error {
		flagstests.AssertSCCFlag(t, &flags.UpgradeFlags.SCC)
		testutils.AssertEquals(t, "Error parsing --pullPolicy", "never", flags.UpgradeFlags.PullPolicy)
		testutils.AssertEquals(t, "Error parsing --registry", "myoldregistry.com", flags.UpgradeFlags.Registry.Host)
		testutils.AssertEquals(t, "Error parsing --registry-user", "user", flags.UpgradeFlags.Registry.User)
		testutils.AssertEquals(t, "Error parsing --registry-password", "password", flags.UpgradeFlags.Registry.Password)
		testutils.AssertEquals(t, "Error parsing --ptf", "ptf123", flags.PTFId)
		testutils.AssertEquals(t, "Error parsing --test", "test123", flags.TestID)
		testutils.AssertEquals(t, "Error parsing --user", "sccuser", flags.CustomerID)
		return nil
	}

	globalFlags := types.GlobalFlags{}
	cmd := newCmd(&globalFlags, tester)

	for _, unusedFlag := range []string{"tag", "httpd-image", "httpd-tag", "tuning-httpd"} {
		if cmd.Flags().Lookup(unusedFlag) != nil {
			t.Errorf("support ptf should not register unused flag --%s", unusedFlag)
		}
	}

	testutils.AssertHasAllFlags(t, cmd, args)

	cmd.SetArgs(args)
	testutils.AssertNoError(t, "command failed: ", cmd.Execute())
}
