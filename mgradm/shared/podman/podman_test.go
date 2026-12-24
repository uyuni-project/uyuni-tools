// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/podman"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
	"github.com/uyuni-project/uyuni-tools/shared/utils"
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

func TestServerEnvironmentFromInstallation(t *testing.T) {
	envfile := filepath.Join(t.TempDir(), "server.env")
	content := "TZ=Europe/Berlin\nMANAGER_DB_NAME=susemanager\nMIRROR_PATH=/mirror\n"
	testutils.WriteFile(t, envfile, content)

	values := &utils.InspectData{}
	values.Fqdn = "uyuni.example.com"
	values.DBName = "uyuni"
	values.DBHost = "localhost"
	values.DBPort = 5433

	data := serverEnvironmentFromInstallation(envfile, values)

	// The file wins and the missing values come from the inspection
	testutils.AssertEquals(t, "wrong TZ", "Europe/Berlin", data.TZ)
	testutils.AssertEquals(t, "wrong DB name", "susemanager", data.DB.Name)
	testutils.AssertTrue(t, "mirror should be preserved", data.HasMirror)
	testutils.AssertEquals(t, "wrong hostname", "uyuni.example.com", data.Fqdn)
	testutils.AssertEquals(t, "wrong DB host", "db", data.DB.Host)
	testutils.AssertEquals(t, "wrong DB port", 5433, data.DB.Port)
}

func TestGetDBHost(t *testing.T) {
	data := map[string]string{
		"":                   "db",
		"localhost":          "db",
		"db":                 "db",
		"db.example.com":     "db.example.com",
		"external-db.domain": "external-db.domain",
	}

	for inspected, expected := range data {
		values := &utils.InspectData{}
		values.DBHost = inspected
		testutils.AssertEquals(t, "Unexpected host for '"+inspected+"'", expected, getDBHost(values))
	}
}

func TestRunPgsqlVersionUpgrade(t *testing.T) {
	cases := []struct {
		name          string
		registry      string
		image         types.ImageFlags
		upgradeImage  types.ImageFlags
		expectedImage string
	}{
		{
			name:     "default Uyuni image",
			registry: "registry.opensuse.org",
			image: types.ImageFlags{
				Name: "uyuni/server",
				Registry: types.Registry{
					Host: "registry.opensuse.org",
				},
				Tag:        "2025.08",
				PullPolicy: "ifnotpresent",
			},
			upgradeImage: types.ImageFlags{
				Name: "uyuni/server-database-migration",
			},
			expectedImage: "registry.opensuse.org/uyuni/server-database-migration:2025.08",
		},
		{
			name:     "upgrade image configured",
			registry: "registry.example.com/product",
			image: types.ImageFlags{
				Name: "registry.example.com/product/server",
				Registry: types.Registry{
					Host: "registry.opensuse.org/uyuni",
				},
				Tag:        "fix-123",
				PullPolicy: "always",
			},
			upgradeImage: types.ImageFlags{
				Name: "registry.example.com/product/server-database-migration",
				Tag:  "4.5.2",
			},
			expectedImage: "registry.example.com/product/server-database-migration:4.5.2",
		},
	}

	expectedAuthfile := "authfile to pass"
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			prepareImage = func(authFile string, image string, pullPolicy string, _ bool) (string, error) {
				// test that the image computation
				testutils.AssertEquals(t, "auth file not passed down", expectedAuthfile, authFile)
				testutils.AssertEquals(t, "wrong image", testCase.expectedImage, image)
				testutils.AssertEquals(t, "wrong pull policy", testCase.image.PullPolicy, pullPolicy)
				return image, nil
			}
			runContainer = func(_ string, image string, _ []types.VolumeMount, _ []string, _ []string) error {
				testutils.AssertEquals(t, "wrong image used for container", testCase.expectedImage, image)
				return nil
			}
			_ = RunPgsqlVersionUpgrade(expectedAuthfile, testCase.image, testCase.upgradeImage, []types.VolumeMount{})
		})
	}
}

func TestGetUpgradeFQDN(t *testing.T) {
	origValidator := isValidFQDN
	defer func() { isValidFQDN = origValidator }()

	cases := []struct {
		name        string
		fqdn        string
		validateErr error
	}{
		{name: "valid FQDN from rhn.conf", fqdn: "uyuni.example.com"},
		{name: "empty FQDN", fqdn: "", validateErr: errors.New("not a valid FQDN")},
		{name: "unresolvable FQDN", fqdn: "unknown.example.com", validateErr: errors.New("cannot resolve")},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			validated := ""
			isValidFQDN = func(fqdn string) error {
				validated = fqdn
				return testCase.validateErr
			}

			inspected := &utils.InspectData{}
			inspected.Fqdn = testCase.fqdn
			fqdn, err := getUpgradeFQDN(inspected)

			// The FQDN to validate and return is the one from the inspected data, not the host's.
			testutils.AssertEquals(t, "wrong FQDN validated", testCase.fqdn, validated)

			if testCase.validateErr != nil {
				testutils.AssertTrue(t, "expected an error", err != nil)
				testutils.AssertEquals(t, "no FQDN should be returned on error", "", fqdn)
			} else {
				testutils.AssertTrue(t, "unexpected error", err == nil)
				testutils.AssertEquals(t, "wrong FQDN returned", testCase.fqdn, fqdn)
			}
		})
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
