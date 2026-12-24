// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"fmt"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/podman"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

func TestHasDebugPorts(t *testing.T) {
	data := map[string]bool{
		`[Service]
ExecStart=/bin/sh -c '/usr/bin/podman run \
        --name uyuni-server \
        --hostname uyuni-server.mgr.internal \
        --rm --cap-add NET_RAW \
        -p 80:80 \
        -p 8003:8003 \
        -p 4505:4505`: true,
		`[Service]
ExecStart=/bin/sh -c '/usr/bin/podman run \
        --name uyuni-server \
        --hostname uyuni-server.mgr.internal \
        --rm --cap-add NET_RAW \
        -p 80:80 \
        -p 4505:4505`: false,
	}

	for definition, expected := range data {
		actual := hasDebugPorts([]byte(definition))
		testutils.AssertEquals(t, "Unexpected result for "+definition, expected, actual)
	}
}

func TestGetMirrorPath(t *testing.T) {
	data := map[string]string{
		`[Service]
ExecStart=/bin/sh -c '/usr/bin/podman run \
        --name uyuni-server \
        --hostname uyuni-server.mgr.internal \
        --rm --cap-add NET_RAW \
        -p 80:80 \
        -p 4505:4505`: "",
		`[Service]
ExecStart=/bin/sh -c '/usr/bin/podman run \
        --name uyuni-server \
        --hostname uyuni-server.mgr.internal \
        --rm --cap-add NET_RAW \
		-v   /path/to/mirror:/mirror \
        -p 80:80 \
        -p 4505:4505`: "/path/to/mirror",
		`[Service]
ExecStart=/bin/sh -c '/usr/bin/podman run \
        --name uyuni-server \
        --hostname uyuni-server.mgr.internal \
		--rm --cap-add NET_RAW -v /path/to/mirror:/mirror \
        -p 80:80 \
        -p 4505:4505`: "/path/to/mirror",
	}

	for definition, expected := range data {
		actual := getMirrorPath([]byte(definition))
		testutils.AssertEquals(t, "Unexpected result for "+definition, expected, actual)
	}
}

func TestRunPgsqlVersionUpgrade(t *testing.T) {
	cases := []struct {
		registry      string
		image         types.ImageFlags
		upgradeImage  types.ImageFlags
		expectedImage string
	}{
		// Default Uyuni case with global tag set
		{
			"registry.opensuse.org",
			types.ImageFlags{
				Name: "uyuni/server",
				Registry: types.Registry{
					Host: "registry.opensuse.org",
				},
				Tag:        "2025.08",
				PullPolicy: "ifnotpresent",
			},
			types.ImageFlags{
				Name: "uyuni/server-database-migration",
			},
			"registry.opensuse.org/uyuni/server-database-migration:2025.08",
		},
		// own registry case with a special image for the main server but not upgrade
		{
			"registry.example.com/product",
			types.ImageFlags{
				Name: "registry.example.com/product/server",
				Registry: types.Registry{
					Host: "registry.opensuse.org/uyuni",
				},
				Tag:        "fix-123",
				PullPolicy: "always",
			},
			types.ImageFlags{
				Name: "registry.example.com/product/server-database-migration",
				Tag:  "4.5.2",
			},
			"registry.example.com/product/server-database-migration:4.5.2",
		},
	}

	expectedAuthfile := "authfile to pass"
	for i, testCase := range cases {
		prepareImage = func(authFile string, image string, pullPolicy string, _ bool) (string, error) {
			// test that the image computation
			testutils.AssertEquals(t, "auth file not passed down", expectedAuthfile, authFile)
			testutils.AssertEquals(t, fmt.Sprintf("case %d: wrong image", i), testCase.expectedImage, image)
			testutils.AssertEquals(t, fmt.Sprintf("case %d: wrong pull policy", i), testCase.image.PullPolicy, pullPolicy)
			return image, nil
		}
		runContainer = func(_ string, image string, _ []types.VolumeMount, _ []string, _ []string) error {
			testutils.AssertEquals(t, fmt.Sprintf("case %d: wrong image used for container", i), testCase.expectedImage, image)
			return nil
		}
		_ = RunPgsqlVersionUpgrade(expectedAuthfile, testCase.image, testCase.upgradeImage, []types.VolumeMount{})
	}
}

func TestEnsureServicesRunning(t *testing.T) {
	cases := []struct {
		name              string
		installedServices []string
		runningServices   []string
		expectedError     string
	}{
		{
			name:              "both services running",
			installedServices: []string{podman.ServerService, podman.DBService},
			runningServices:   []string{podman.ServerService, podman.DBService},
			expectedError:     "",
		},
		{
			name:              "server stopped",
			installedServices: []string{podman.ServerService, podman.DBService},
			runningServices:   []string{podman.DBService},
			expectedError:     "cannot upgrade because the following services are not running: uyuni-server. Run 'mgradm start' and try again",
		},
		{
			name:              "db stopped",
			installedServices: []string{podman.ServerService, podman.DBService},
			runningServices:   []string{podman.ServerService},
			expectedError:     "cannot upgrade because the following services are not running: uyuni-db. Run 'mgradm start' and try again",
		},
		{
			name:              "both services stopped",
			installedServices: []string{podman.ServerService, podman.DBService},
			runningServices:   []string{},
			expectedError:     "cannot upgrade because the following services are not running: uyuni-server, uyuni-db. Run 'mgradm start' and try again",
		},
		{
			name:              "external database",
			installedServices: []string{podman.ServerService},
			runningServices:   []string{podman.ServerService},
			expectedError:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			systemd := podman.NewSystemdWithDriver(&testutils.FakeSystemdDriver{
				Installed: tc.installedServices,
				Running:   tc.runningServices,
			})
			err := ensureServicesRunning(systemd)
			if tc.expectedError == "" {
				testutils.AssertNoError(t, "unexpected error", err)
			} else {
				testutils.AssertError(t, tc.expectedError, err)
			}
		})
	}
}
