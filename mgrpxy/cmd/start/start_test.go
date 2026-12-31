// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package start

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

func TestStartRejectsRemotePodman(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	testutils.WriteFile(t, filepath.Join(bin, "podman"), "")

	for _, backend := range []string{"podman-remote", "podman --remote"} {
		cmd := NewCommand(&types.GlobalFlags{})
		if strings.Contains(cmd.Flag("backend").Usage, backend) {
			t.Errorf("unexpected %q in --backend help", backend)
		}
		cmd.SetArgs([]string{"--backend", backend})
		testutils.AssertError(t, "no supported backend found", cmd.Execute())
	}
}

func TestParamsParsing(t *testing.T) {
	args := []string{
		"--backend", "kubectl",
	}

	// Test function asserting that the args are properly parsed
	tester := func(_ *types.GlobalFlags, flags *startFlags, _ *cobra.Command, _ []string) error {
		testutils.AssertEquals(t, "Error parsing --backend", "kubectl", flags.Backend)
		return nil
	}

	globalFlags := types.GlobalFlags{}
	cmd := newCmd(&globalFlags, tester)

	testutils.AssertHasAllFlags(t, cmd, args)

	cmd.SetArgs(args)
	testutils.AssertNoError(t, "command failed: ", cmd.Execute())
}
