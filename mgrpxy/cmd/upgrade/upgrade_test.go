// SPDX-FileCopyrightText: 2027 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package upgrade

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/uyuni-project/uyuni-tools/mgrpxy/shared/podman"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/testutils/flagstests"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

func TestParamsParsing(t *testing.T) {
	args := []string{"--skip-system-id-refresh"}

	args = append(args, flagstests.SCCFlagTestArgs...)
	args = append(args, flagstests.ImageProxyFlagsTestArgs...)
	args = append(args, flagstests.PodmanFlagsTestArgs...)

	// Test function asserting that the args are properly parsed
	tester := func(_ *types.GlobalFlags, flags *podman.PodmanProxyFlags,
		_ *cobra.Command, _ []string,
	) error {
		testutils.AssertTrue(t, "Error parsing --skip-system-id-refresh", flags.SkipSystemIDRefresh)
		flagstests.AssertSCCFlag(t, &flags.SCC)
		flagstests.AssertPodmanInstallFlags(t, &flags.Podman)
		flagstests.AssertProxyImageFlags(t, &flags.ProxyImageFlags)
		return nil
	}

	globalFlags := types.GlobalFlags{}
	cmd := newCmd(&globalFlags, tester)

	testutils.AssertHasAllFlags(t, cmd, args)

	cmd.SetArgs(args)
	testutils.AssertNoError(t, "command failed with error", cmd.Execute())
}
