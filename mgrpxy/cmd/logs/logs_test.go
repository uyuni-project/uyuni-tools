// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package logs

import (
	"os/exec"
	"testing"

	"github.com/spf13/cobra"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

func TestParamsParsing(t *testing.T) {
	args := []string{
		"--follow",
		"--timestamps",
		"--tail=20",
		"--since", "3h",
		"container1", "container2",
	}

	// Test function asserting that the args are properly parsed
	tester := func(_ *types.GlobalFlags, flags *logsFlags,
		_ *cobra.Command, _ []string,
	) error {
		testutils.AssertTrue(t, "Error parsing --follow", flags.Follow)
		testutils.AssertTrue(t, "Error parsing --timestamps", flags.Timestamps)
		testutils.AssertEquals(t, "Error parsing --tail", 20, flags.Tail)
		testutils.AssertEquals(t, "Error parsing --since", "3h", flags.Since)
		testutils.AssertEquals(t, "Error parsing containers", []string{"container1", "container2"}, flags.Containers)
		return nil
	}

	globalFlags := types.GlobalFlags{}
	cmd := newCmd(&globalFlags, tester)

	testutils.AssertHasAllFlags(t, cmd, args)

	cmd.SetArgs(args)
	testutils.AssertNoError(t, "command failed: ", cmd.Execute())
}

func TestGetNames(t *testing.T) {
	tests := []struct {
		name      string
		cmd       *exec.Cmd
		separator string
		prefix    string
		expected  []string
	}{
		{
			name:      "empty output without prefix",
			cmd:       exec.Command("printf", ""),
			separator: " ",
			prefix:    "",
			expected:  nil,
		},
		{
			name:      "whitespace-only output without prefix",
			cmd:       exec.Command("printf", "   \n\t "),
			separator: "\n",
			prefix:    "",
			expected:  nil,
		},
		{
			name:      "empty output with prefix",
			cmd:       exec.Command("printf", ""),
			separator: "\n",
			prefix:    "uyuni",
			expected:  nil,
		},
		{
			name:      "non-empty output without prefix",
			cmd:       exec.Command("printf", "httpd squid ssh\n"),
			separator: " ",
			prefix:    "",
			expected:  []string{"httpd", "squid", "ssh"},
		},
		{
			name:      "non-empty output with prefix",
			cmd:       exec.Command("printf", "uyuni-proxy-httpd\nother-container\nuyuni-proxy-ssh\n"),
			separator: "\n",
			prefix:    "uyuni",
			expected:  []string{"uyuni-proxy-httpd", "uyuni-proxy-ssh"},
		},
		{
			name:      "command error returns nil",
			cmd:       exec.Command("false"),
			separator: " ",
			prefix:    "",
			expected:  nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := getNames(tc.cmd, tc.separator, tc.prefix)
			testutils.AssertEquals(t, "unexpected names", tc.expected, got)
		})
	}
}
