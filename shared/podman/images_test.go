// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

func TestGetRpmImageName(t *testing.T) {
	data := []struct {
		name         string
		wantRPMImage string
		wantTag      string
		image        string
	}{
		{
			name:         "registry without tag",
			wantRPMImage: "suse-multi-linux-manager-5.1-x86_64-server-postgresql",
			wantTag:      "latest",
			image:        "registry.suse.com/suse/multi-linux-manager/5.1/x86_64/server-postgresql",
		},
		{
			name:         "registry with latest tag",
			wantRPMImage: "suse-multi-linux-manager-5.1-x86_64-server-postgresql",
			wantTag:      "latest",
			image:        "registry.suse.com/suse/multi-linux-manager/5.1/x86_64/server-postgresql:latest",
		},
		{
			name:         "http registry with version tag",
			wantRPMImage: "suse-multi-linux-manager-5.1-x86_64-server-postgresql",
			wantTag:      "5.1.0",
			image:        "http://registry.suse.com/suse/multi-linux-manager/5.1/x86_64/server-postgresql:5.1.0",
		},
		{
			name:         "https registry with version tag",
			wantRPMImage: "suse-multi-linux-manager-5.1-x86_64-server-postgresql",
			wantTag:      "5.1.0",
			image:        "https://registry.suse.com/suse/multi-linux-manager/5.1/x86_64/server-postgresql:5.1.0",
		},
		{
			name:         "docker registry with version tag",
			wantRPMImage: "suse-multi-linux-manager-5.1-x86_64-server-postgresql",
			wantTag:      "5.1.0",
			image:        "docker://registry.suse.com/suse/multi-linux-manager/5.1/x86_64/server-postgresql:5.1.0",
		},
		{
			name:         "oci registry without tag",
			wantRPMImage: "suse-multi-linux-manager-5.1-x86_64-server-postgresql",
			wantTag:      "latest",
			image:        "oci://registry.suse.com/suse/multi-linux-manager/5.1/x86_64/server-postgresql",
		},
	}

	for _, tt := range data {
		t.Run(tt.name, func(t *testing.T) {
			rpmImageResult, tagResult := GetRpmImageName(tt.image)

			testutils.AssertEquals(t, "unexpected RPM image", tt.wantRPMImage, rpmImageResult)
			testutils.AssertEquals(t, "unexpected tag", tt.wantTag, tagResult)
		})
	}
}

func TestMatchingMetadata(t *testing.T) {
	jsonData := []byte(`{
  "image": {
    "name": "multi-linux-manager-5.1-x86_64-server",
    "tags": [   "5.1.0-beta1",   "5.1.0-beta1.12.55",   "latest" ] ,
    "file": "multi-linux-manager-5.1-x86_64-server-5.1.0-beta1.x86_64-12.55.tar"
  }
}
`)

	data := []struct {
		name           string
		expectedResult string
		rpmImage       string
		tag            string
	}{
		{
			name: "matching beta build tag",
			expectedResult: "/usr/share/suse-docker-images/native/" +
				"multi-linux-manager-5.1-x86_64-server-5.1.0-beta1.x86_64-12.55.tar",
			rpmImage: "multi-linux-manager-5.1-x86_64-server",
			tag:      "5.1.0-beta1.12.55",
		},
		{
			name: "matching latest tag",
			expectedResult: "/usr/share/suse-docker-images/native/" +
				"multi-linux-manager-5.1-x86_64-server-5.1.0-beta1.x86_64-12.55.tar",
			rpmImage: "multi-linux-manager-5.1-x86_64-server",
			tag:      "latest",
		},
		{
			name:           "missing tag",
			expectedResult: "",
			rpmImage:       "multi-linux-manager-5.1-x86_64-server",
			tag:            "missing_tag",
		},
		{
			name:           "missing image and missing tag",
			expectedResult: "",
			rpmImage:       "missing_image",
			tag:            "missing_tag",
		},
		{
			name:           "missing image with latest tag",
			expectedResult: "",
			rpmImage:       "missing_image",
			tag:            "latest",
		},
	}

	for _, tt := range data {
		t.Run(tt.name, func(t *testing.T) {
			testResult, err := BuildRpmImagePath(jsonData, tt.rpmImage, tt.tag)
			testutils.AssertNoError(t, "BuildRpmImagePath failed", err)
			testutils.AssertEquals(t, "unexpected RPM image path", tt.expectedResult, testResult)
		})
	}

	jsonDataInvalidWithTypo := []byte(`{
		"image: {
			"name": "suse-manager-5.0-x86_64-proxy-tftpd",
			"tags": ["latest", "5.0.0-beta1", "5.0.0-beta1.59.128"],
			"file": "suse-manager-5.0-x86_64-proxy-tftpd-latest.x86_64-59.128.tar"
		}
	}`)

	_, err := BuildRpmImagePath(jsonDataInvalidWithTypo, "", "")
	testutils.AssertError(t, "cannot unmarshal image RPM metadata", err)
}

func TestPrepareImage(t *testing.T) {
	tempDir := t.TempDir()

	origRpmDir := rpmImageDir
	rpmImageDir = filepath.Join(tempDir, "rpms")
	_ = os.MkdirAll(rpmImageDir, 0755)
	defer func() { rpmImageDir = origRpmDir }()

	tests := []struct {
		name          string
		image         string
		pullPolicy    string
		pullEnabled   bool
		expectedImage string
		expectError   bool
		expectedMsg   string
	}{
		//testing just the error
		{
			name:          "test without tag",
			image:         "registry.suse.com/suse/multi-linux-manager/5.1/x86_64/server-postgresql",
			pullPolicy:    "IfNotPresent",
			pullEnabled:   true,
			expectedImage: "",
			expectError:   true,
			expectedMsg:   "Cannot prepare image %s because tag is missing",
		},
		{
			name:          "test without registry",
			image:         "suse/multi-linux-manager/5.1/x86_64/server-postgresql:5.1.0",
			pullPolicy:    "IfNotPresent",
			pullEnabled:   true,
			expectedImage: "",
			expectError:   true,
			expectedMsg:   "Cannot prepare image %s because registry is missing",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := PrepareImage("", tc.image, tc.pullPolicy, tc.pullEnabled)

			if tc.expectError {
				testutils.AssertError(t, fmt.Sprintf(tc.expectedMsg, tc.image), err)
				return
			}

			assertSuccess(t, res, tc.expectedImage, err)
		})
	}
}

func assertSuccess(t *testing.T, gotResult string, expectedResult string, err error) {
	testutils.AssertNoError(t, "Unexpected error", err)

	if expectedResult != "" {
		testutils.AssertEquals(t, "unexpected result", expectedResult, gotResult)
		return
	}

	testutils.AssertTrue(t, "Expected a valid image path, got empty string", gotResult != "")
}

func TestGetRpmImagePath(t *testing.T) {
	tempDir := t.TempDir()
	origRpmDir := rpmImageDir
	defer func() { rpmImageDir = origRpmDir }()

	rpmImageDir = filepath.Join(tempDir, "missing")
	testutils.AssertEquals(
		t,
		"expected empty path when rpmImageDir does not exist",
		"",
		GetRpmImagePath("registry.suse.com/suse/multi-linux-manager/5.1/x86_64/server:latest"),
	)

	rpmImageDir = filepath.Join(tempDir, "native") + string(os.PathSeparator)
	err := os.MkdirAll(rpmImageDir, 0755)
	testutils.AssertNoError(t, "failed to create temp rpmImageDir", err)

	// Non-metadata file should be ignored.
	err = os.WriteFile(filepath.Join(rpmImageDir, "README.txt"), []byte("ignore"), 0644)
	testutils.AssertNoError(t, "failed to write non-metadata file", err)

	otherMeta := `{
  "image": {
    "name": "suse-multi-linux-manager-5.1-x86_64-proxy",
    "tags": ["latest"],
    "file": "proxy.tar"
  }
}`
	err = os.WriteFile(filepath.Join(rpmImageDir, "proxy.metadata"), []byte(otherMeta), 0644)
	testutils.AssertNoError(t, "failed to write non-matching metadata file", err)

	serverMeta := `{
  "image": {
    "name": "suse-multi-linux-manager-5.1-x86_64-server",
    "tags": ["5.1.0", "latest"],
    "file": "server-5.1.0.tar"
  }
}`
	err = os.WriteFile(filepath.Join(rpmImageDir, "server.metadata"), []byte(serverMeta), 0644)
	testutils.AssertNoError(t, "failed to write matching metadata file", err)

	got := GetRpmImagePath("registry.suse.com/suse/multi-linux-manager/5.1/x86_64/server:5.1.0")
	want := filepath.Join(rpmImageDir, "server-5.1.0.tar")
	testutils.AssertEquals(t, "unexpected RPM image path", want, got)

	gotMissing := GetRpmImagePath("registry.suse.com/suse/multi-linux-manager/5.1/x86_64/unknown:1.0.0")
	testutils.AssertEquals(t, "expected empty path for unknown image", "", gotMissing)
}

func TestShowAvailableTagError(t *testing.T) {
	binDir := t.TempDir()
	fakePodman := filepath.Join(binDir, "podman")
	err := os.WriteFile(fakePodman, []byte("#!/bin/sh\necho 'search failed' >&2\nexit 1\n"), 0755)
	testutils.AssertNoError(t, "failed to write fake podman script", err)

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	image := types.ImageFlags{
		Name: "uyuni/server",
		Tag:  "2025.01",
	}
	err = ShowAvailableTag("registry.example.com", image, "")
	testutils.AssertTrue(t, "expected ShowAvailableTag to return an error", err != nil)
	testutils.AssertTrue(
		t,
		fmt.Sprintf("expected error to contain formatted image name, got: %v", err),
		strings.Contains(err.Error(), "cannot find any tag for image registry.example.com/uyuni/server:2025.01"),
	)
}
