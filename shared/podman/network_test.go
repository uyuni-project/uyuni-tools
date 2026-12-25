// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"errors"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

func TestGetNetworkContainers(t *testing.T) {
	tests := []struct {
		name      string
		output    string
		err       error
		want      []string
		wantError string
	}{
		{
			name:   "no containers attached",
			output: "\n",
		},
		{
			name:   "multiple containers attached",
			output: "uyuni-proxy-httpd\nuyuni-proxy-squid\n",
			want:   []string{"uyuni-proxy-httpd", "uyuni-proxy-squid"},
		},
		{
			name:      "podman command fails",
			err:       errors.New("podman unavailable"),
			wantError: "failed to list containers attached to uyuni podman network",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldRunner := runner
			defer func() { runner = oldRunner }()

			var command string
			var args []string
			runner = func(gotCommand string, gotArgs ...string) types.Runner {
				command = gotCommand
				args = gotArgs
				return testutils.FakeRunnerGenerator(tt.output, tt.err)(gotCommand, gotArgs...)
			}

			got, err := getNetworkContainers("uyuni")
			if tt.wantError == "" {
				testutils.AssertNoError(t, "Unexpected error", err)
			} else {
				testutils.AssertError(t, tt.wantError, err)
			}
			testutils.AssertEquals(t, "Wrong command", "podman", command)
			testutils.AssertEquals(
				t,
				"Wrong arguments",
				"ps -a --filter network=uyuni --format {{.Names}}",
				strings.Join(args, " "),
			)
			testutils.AssertEquals(t, "Wrong containers", strings.Join(tt.want, ","), strings.Join(got, ","))
		})
	}
}

func TestSetupNetworkAttachedContainers(t *testing.T) {
	tests := []struct {
		name           string
		hostIPv6       bool
		networkExists  bool
		networkIPv6    bool
		psOutput       string
		psErr          error
		wantError      string
		wantRmCalled   bool
		wantCreateArgs string
	}{
		{
			name:          "fails clearly when containers are still attached",
			hostIPv6:      true,
			networkExists: true,
			networkIPv6:   false,
			psOutput:      "uyuni-proxy-httpd\nuyuni-proxy-squid\n",
			wantError: "cannot remove uyuni podman network because containers are still attached to it: " +
				"uyuni-proxy-httpd, uyuni-proxy-squid",
			wantRmCalled: false,
		},
		{
			name:          "fails when listing attached containers fails",
			hostIPv6:      true,
			networkExists: true,
			networkIPv6:   false,
			psErr:         errors.New("boom"),
			wantError:     "failed to list containers attached to uyuni podman network",
			wantRmCalled:  false,
		},
		{
			name:           "removes and recreates network when no containers attached",
			hostIPv6:       true,
			networkExists:  true,
			networkIPv6:    false,
			psOutput:       "",
			wantRmCalled:   true,
			wantCreateArgs: "network create --disable-dns --ipv6 uyuni",
		},
		{
			name:          "reuses existing network with ipv6 without checking containers",
			hostIPv6:      true,
			networkExists: true,
			networkIPv6:   true,
			psErr:         errors.New("should not be called"),
			wantRmCalled:  false,
		},
		{
			name:          "reuses existing ipv4 network when host ipv6 is disabled",
			hostIPv6:      false,
			networkExists: true,
			networkIPv6:   false,
			psErr:         errors.New("should not be called"),
			wantRmCalled:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldRunner := runner
			oldRunCmd := runCmd
			oldRunCmdOutput := runCmdOutput
			oldIsIPv6 := isIpv6EnabledFunc
			oldIsNetPresent := isNetworkPresent
			defer func() {
				runner = oldRunner
				runCmd = oldRunCmd
				runCmdOutput = oldRunCmdOutput
				isIpv6EnabledFunc = oldIsIPv6
				isNetworkPresent = oldIsNetPresent
			}()

			isIpv6EnabledFunc = func() bool { return tt.hostIPv6 }
			isNetworkPresent = func(_ string) bool { return tt.networkExists }
			runner = testutils.FakeRunnerGenerator(tt.psOutput, tt.psErr)

			runCmdOutput = func(_ zerolog.Level, command string, args ...string) ([]byte, error) {
				joined := command + " " + strings.Join(args, " ")
				if strings.Contains(joined, "network inspect") {
					if tt.networkIPv6 {
						return []byte("true\n"), nil
					}
					return []byte("false\n"), nil
				}
				if strings.Contains(joined, "podman info") {
					return []byte("netavark\n"), nil
				}
				return nil, errors.New("unexpected command: " + joined)
			}

			var rmCalled bool
			var createArgs string
			runCmd = func(command string, args ...string) error {
				if command == "podman" && len(args) >= 2 && args[0] == "network" && args[1] == "rm" {
					rmCalled = true
					return nil
				}
				if command == "podman" && len(args) >= 2 && args[0] == "network" && args[1] == "create" {
					createArgs = strings.Join(args, " ")
					return nil
				}
				return errors.New("unexpected runCmd: " + command + " " + strings.Join(args, " "))
			}

			err := SetupNetwork(true)
			if tt.wantError == "" {
				testutils.AssertNoError(t, "Unexpected error", err)
			} else {
				testutils.AssertError(t, tt.wantError, err)
			}
			testutils.AssertEquals(t, "Wrong rm call state", tt.wantRmCalled, rmCalled)
			if tt.wantCreateArgs != "" {
				testutils.AssertEquals(t, "Wrong create args", tt.wantCreateArgs, createArgs)
			}
		})
	}
}
