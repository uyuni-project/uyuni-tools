// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"regexp"
	"strings"
	"syscall"
	"testing"

	expect "github.com/Netflix/go-expect"
	"github.com/chai2010/gettext-go"
	"github.com/spf13/cobra"
	l10n_utils "github.com/uyuni-project/uyuni-tools/shared/l10n/utils"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

type askTestData struct {
	name            string
	value           string
	expectedMessage string
	min             int
	max             int
	checker         func(string) bool
}

func setupConsole(t *testing.T) (*expect.Console, func()) {
	// Set english locale to not depend on the system one
	gettext.BindLocale(gettext.New("", "", l10n_utils.New("")))
	gettext.SetLanguage("en")

	c, err := expect.NewConsole(expect.WithStdout(os.Stdout))
	testutils.AssertNoError(t, "Failed to create fake console", err)

	origStdin := syscall.Stdin
	origOsStdin := os.Stdin
	origStdout := os.Stdout

	syscall.Stdin = int(c.Tty().Fd())
	os.Stdin = c.Tty()
	os.Stdout = c.Tty()

	return c, func() {
		syscall.Stdin = origStdin
		os.Stdin = origOsStdin
		os.Stdout = origStdout
		c.Close()
	}
}

func TestAskIfMissing(t *testing.T) {
	c, teardown := setupConsole(t)
	defer teardown()

	fChecker := func(v string) bool {
		if !strings.Contains(v, "f") {
			fmt.Println("Has to contain an 'f'")
			return false
		}
		return true
	}

	data := []askTestData{
		{name: "empty value", value: "\n", expectedMessage: "A value is required", min: 1, max: 5},
		{
			name:            "too long value",
			value:           "superlong\n",
			expectedMessage: "Has to be between 1 and 5 characters long",
			min:             1,
			max:             5,
		},
		{name: "too short value", value: "a\n", expectedMessage: "Has to be between 2 and 5 characters long", min: 2, max: 5},
		{
			name:            "checker failure",
			value:           "booh\n",
			expectedMessage: "Has to contain an 'f'",
			min:             0,
			max:             0,
			checker:         fChecker,
		},
	}

	for _, testCase := range data {
		t.Run(testCase.name, func(t *testing.T) {
			go func() {
				sendInput(t, c, "Prompted value:", testCase.value, testCase.expectedMessage)
				// Send a good value
				sendInput(t, c, "Prompted value:", "foo\n", "")
			}()

			var value string
			AskIfMissing(&value, "Prompted value", testCase.min, testCase.max, testCase.checker)
			testutils.AssertEquals(t, "Wrong value read", "foo", value)
		})
	}
}

func TestCheckValidPassword(t *testing.T) {
	c, teardown := setupConsole(t)
	defer teardown()

	data := []askTestData{
		{name: "empty password", value: "\n", expectedMessage: "A value is required", min: 1, max: 5},
		{
			name:            "too long password",
			value:           "superlong\n",
			expectedMessage: "Has to be between 1 and 5 characters long",
			min:             1,
			max:             5,
		},
		{
			name:            "too short password",
			value:           "a\n",
			expectedMessage: "Has to be between 2 and 5 characters long",
			min:             2,
			max:             5,
		},
	}

	for _, testCase := range data {
		t.Run(testCase.name, func(t *testing.T) {
			go func() {
				sendInput(t, c, "Prompted password:", testCase.value, testCase.expectedMessage)
				// Send a good password
				sendInput(t, c, "Prompted password: ", "foo\n", "")
				sendInput(t, c, "Confirm the password: ", "foo\n", "")
			}()

			var value string
			AskPasswordIfMissing(&value, "Prompted password", testCase.min, testCase.max)
			testutils.AssertEquals(t, "Wrong password read", "foo", value)
		})
	}
}

func TestPasswordMismatch(t *testing.T) {
	c, teardown := setupConsole(t)
	defer teardown()

	go func() {
		sendInput(t, c, "Prompted password: ", "password1\n", "")
		sendInput(t, c, "Confirm the password: ", "password2\n", "")

		_, err := c.ExpectString("Two different passwords have been provided")
		testutils.AssertNoError(t, "Expected prompt message error", err)

		// Send a good password
		sendInput(t, c, "Prompted password: ", "foo\n", "")
		sendInput(t, c, "Confirm the password: ", "foo\n", "")
	}()

	var value string
	AskPasswordIfMissing(&value, "Prompted password", 1, 20)
	testutils.AssertEquals(t, "Wrong password read", "foo", value)
}

func sendInput(
	t *testing.T,
	c *expect.Console,
	expectedPrompt string,
	value string,
	expectedMessage string,
) {
	_, err := c.ExpectString(expectedPrompt)
	testutils.AssertNoError(t, "Expected prompt message error", err)
	_, err = c.Send(value)
	testutils.AssertNoError(t, "Failed to send value to fake console", err)
	t.Logf("Value sent: '%s'", value)
	if expectedMessage == "" {
		return
	}

	_, err = c.Expect(expect.Regexp(regexp.MustCompile(expectedMessage)))
	testutils.AssertNoError(t, fmt.Sprintf("Expected '%s' message", expectedMessage), err)
	if expectedMessage == "" {
		return
	}
}

func TestComputePTF(t *testing.T) {
	// Constants
	const (
		defaultPtfID      = "27977"
		defaultUser       = "150158"
		defaultSuffix     = "ptf"
		baseRegistryHost  = "registry.suse.com"
		defaultRegistry50 = "registry.suse.com/suse/manager/5.0/x86_64"
		defaultRegistry51 = "registry.suse.com/suse/multi-linux-manager/5.1/x86_64"
	)

	tests := []struct {
		name                 string
		registry             string
		user                 string
		ptfID                string
		fullImage            string
		suffix               string
		expected             string
		expectedErrorMessage string
	}{
		// Success cases - 5.0 Manager
		{
			name:      "success 5.0 container with 5.0 registry",
			registry:  defaultRegistry50,
			fullImage: defaultRegistry50 + "/proxy-tftpd:5.0.0",
			expected:  "registry.suse.com/a/150158/27977/suse/manager/5.0/x86_64/proxy-tftpd:latest-ptf-27977",
		},
		{
			name:      "success 5.0 rpm container with 5.0 registry",
			registry:  defaultRegistry50,
			fullImage: "localhost/suse/manager/5.0/x86_64/proxy-ssh:5.0.0",
			expected:  "registry.suse.com/a/150158/27977/suse/manager/5.0/x86_64/proxy-ssh:latest-ptf-27977",
		},
		{
			name:      "success 5.0 container and base registry host",
			registry:  baseRegistryHost,
			fullImage: defaultRegistry50 + "/proxy-tftpd:latest",
			expected:  "registry.suse.com/a/150158/27977/suse/manager/5.0/x86_64/proxy-tftpd:latest-ptf-27977",
		},
		{
			name:      "success 5.0 container and custom registry",
			registry:  "mysccregistry.com",
			fullImage: defaultRegistry50 + "/proxy-helm:latest",
			expected:  "mysccregistry.com/a/150158/27977/suse/manager/5.0/x86_64/proxy-helm:latest-ptf-27977",
		},
		{
			name:      "success 5.0 rpm container and custom registry",
			registry:  "mysccregistry.com",
			fullImage: "localhost/suse/manager/5.0/x86_64/proxy-helm:latest",
			expected:  "mysccregistry.com/a/150158/27977/suse/manager/5.0/x86_64/proxy-helm:latest-ptf-27977",
		},

		// Success cases - 5.1 Multi-Linux Manager
		{
			name:      "success 5.1 container with 5.1 registry",
			registry:  defaultRegistry51,
			fullImage: defaultRegistry51 + "/proxy-tftpd:5.1.0",
			expected:  "registry.suse.com/a/150158/27977/suse/multi-linux-manager/5.1/x86_64/proxy-tftpd:latest-ptf-27977",
		},

		// Failure cases
		{
			name:                 "fail invalid image",
			registry:             baseRegistryHost,
			fullImage:            "some.domain.com/not/matching/suse/proxy-helm:latest",
			expectedErrorMessage: "invalid image name: some.domain.com/not/matching/suse/proxy-helm:latest",
		},
		{
			name:      "fail 5.0 container and invalid custom registry",
			registry:  "mysccregistry.com/invalid/path",
			fullImage: defaultRegistry50 + "/proxy-helm:latest",
			expectedErrorMessage: "image path 'suse/manager/5.0/x86_64/proxy-helm:' does not start with registry " +
				"path 'invalid/path'",
		},
		{
			name:      "fail 5.0 container with 5.1 registry",
			registry:  defaultRegistry51,
			fullImage: defaultRegistry50 + "/proxy-salt-broker:5.0.0",
			expectedErrorMessage: "image path 'suse/manager/5.0/x86_64/proxy-salt-broker:' does not start with " +
				"registry path 'suse/multi-linux-manager/5.1/x86_64'",
		},
		{
			name:      "fail 5.1 container with 5.0 registry",
			registry:  defaultRegistry50,
			fullImage: defaultRegistry51 + "/proxy-squid:5.0.0",
			expectedErrorMessage: "image path 'suse/multi-linux-manager/5.1/x86_64/proxy-squid:' does not start with" +
				" registry path 'suse/manager/5.0/x86_64'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ptfID := defaultPtfID
			if tt.ptfID != "" {
				ptfID = tt.ptfID
			}
			user := defaultUser
			if tt.user != "" {
				user = tt.user
			}
			suffix := defaultSuffix
			if tt.suffix != "" {
				suffix = tt.suffix
			}

			actual, err := ComputePTF(tt.registry, user, ptfID, tt.fullImage, suffix)
			testutils.AssertError(t, tt.expectedErrorMessage, err)
			testutils.AssertEquals(t, "ComputePTF mismatch", tt.expected, actual)
		})
	}
}

func TestComputeImage(t *testing.T) {
	tests := []struct {
		name      string
		expected  string
		imageName string
		tag       string
		registry  string
	}{
		{
			name:      "uppercase registry path and image tag",
			expected:  "registry:5000/path/to/image:foo",
			imageName: "REGISTRY:5000/path/to/image:foo",
			tag:       "bar",
			registry:  "",
		},
		{
			name:      "registry path and uppercase tag",
			expected:  "registry:5000/path/to/image:foo",
			imageName: "REGISTRY:5000/path/to/image:foo",
			tag:       "BAR",
			registry:  "",
		},
		{
			name:      "registry path without tag",
			expected:  "registry:5000/path/to/image:bar",
			imageName: "registry:5000/path/to/image",
			tag:       "bar",
			registry:  "",
		},
		{
			name:      "registry path without port with image tag",
			expected:  "registry/path/to/image:foo",
			imageName: "registry/path/to/image:foo",
			tag:       "bar",
			registry:  "",
		},
		{
			name:      "registry path without tag and port",
			expected:  "registry/path/to/image:bar",
			imageName: "registry/path/to/image",
			tag:       "bar",
			registry:  "",
		},
		{
			name:      "image path with custom registry",
			expected:  "registry/path/to/image:bar",
			imageName: "path/to/image",
			tag:       "bar",
			registry:  "registry",
		},
		{
			name:      "image path with uppercase registry and tag",
			expected:  "registry:5000/path/to/image:foo",
			imageName: "path/to/image:foo",
			tag:       "BAR",
			registry:  "REGISTRY:5000",
		},
		{
			name:      "migration image name with tag not overwritten",
			expected:  "registry:5000/path/to/image-migration-14-16:foo",
			imageName: "registry:5000/path/to/image-migration-14-16:foo",
			tag:       "bar",
			registry:  "",
		},
		{
			name:      "migration image with port without tag",
			expected:  "registry:5000/path/to/image-migration-14-16:bar",
			imageName: "registry:5000/path/to/image-migration-14-16",
			tag:       "bar",
			registry:  "",
		},
		{
			name:      "migration image name with tag not overwritten (no port)",
			expected:  "registry/path/to/image-migration-14-16:foo",
			imageName: "registry/path/to/image-migration-14-16:foo",
			tag:       "bar",
			registry:  "",
		},
		{
			name:      "migration image with path without tag",
			expected:  "registry/path/to/image-migration-14-16:bar",
			imageName: "registry/path/to/image-migration-14-16",
			tag:       "bar",
			registry:  "",
		},
		{
			name:      "migration image with custom registry and tag",
			expected:  "registry/path/to/image-migration-14-16:bar",
			imageName: "path/to/image-migration-14-16",
			tag:       "bar",
			registry:  "registry",
		},
		{
			name: "registry parameter with a path",
			expected: "registry.suse.de/suse/sle-15-sp6/update/products/manager50/containerfile/" +
				"suse/manager/5.0/x86_64/server:bar",
			imageName: "suse/manager/5.0/x86_64/server",
			tag:       "bar",
			registry:  "registry.suse.de/suse/sle-15-sp6/update/products/manager50/containerfile",
		},
		{
			name:      "leading slash in image name",
			expected:  "cloud.com/suse/manager/5.0/x86_64/server:5.0.0",
			imageName: "/suse/manager/5.0/x86_64/server",
			tag:       "5.0.0",
			registry:  "cloud.com",
		},
		{
			name:      "ignore registry if name contains fqdn",
			expected:  "cloud.com/my/path/server:5.0.0",
			imageName: "cloud.com/my/path/server:5.0.0",
			tag:       "5.0.0",
			registry:  "registy.suse.com",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			image := types.ImageFlags{
				Name: testCase.imageName,
				Tag:  testCase.tag,
			}

			actual, err := ComputeImage(testCase.registry, "defaulttag", image)
			testutils.AssertNoError(t, "Unexpected error while computing image", err)
			testutils.AssertEquals(t, "Unexpected computed image", testCase.expected, actual)
		})
	}
}

func TestIsWellFormedFQDN(t *testing.T) {
	tests := []struct {
		fqdn  string
		valid bool
	}{
		{fqdn: "manager.mgr.suse.de", valid: true},
		{fqdn: "suma50.suse.de", valid: true},
		{fqdn: "manager", valid: false},
		{fqdn: "suma50", valid: false},
		{fqdn: "test24.example24.com..", valid: false},
		{fqdn: "127.0.0.1", valid: false},
	}

	for _, tt := range tests {
		t.Run(tt.fqdn, func(t *testing.T) {
			testutils.AssertEquals(t, "Validating FQDN "+tt.fqdn, tt.valid, IsWellFormedFQDN(tt.fqdn))
		})
	}
}
func TestComputeImageError(t *testing.T) {
	image := types.ImageFlags{
		Name: "registry:path/to/image:tag:tag",
		Tag:  "bar",
	}

	_, err := ComputeImage("defaultregistry", "defaulttag", image)
	testutils.AssertError(t, "invalid image name: defaultregistry/registry:path/to/image:tag:tag", err)
}

func TestSplitRegistryHostAndPath(t *testing.T) {
	data := []struct {
		input string
		host  string
		path  string
	}{
		{"registry.suse.com", "registry.suse.com", ""},
		{"registry.suse.com/suse", "registry.suse.com", "suse"},
		{"registry.suse.com/suse/multi", "registry.suse.com", "suse/multi"},
		{"docker://registry.suse.com", "registry.suse.com", ""},
		{"docker://registry.suse.com/", "registry.suse.com", ""},
		{"docker://registry.suse.com/suse/multi", "registry.suse.com", "suse/multi"},
	}

	for _, testCase := range data {
		t.Run(testCase.input, func(t *testing.T) {
			resultHost, resultPath := SplitRegistryHostAndPath(testCase.input)
			testutils.AssertEquals(t, "unexpected host", testCase.host, resultHost)
			testutils.AssertEquals(t, "unexpected path", testCase.path, resultPath)
		})
	}
}

func TestConfig(t *testing.T) {
	type fakeFlags struct {
		firstConf  string
		secondConf string
		thirdConf  string
		fourthConf string
	}
	fakeCmd := &cobra.Command{
		Use:  "podman",
		Args: cobra.RangeArgs(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var flags fakeFlags
			flags.firstConf = ""
			flags.secondConf = ""
			flags.thirdConf = ""
			flags.fourthConf = ""
			return CommandHelper(nil, cmd, args, &flags, nil, nil)
		},
	}

	fakeCmd.Flags().String("firstConf", "hardcodedDefault", "")
	fakeCmd.Flags().String("secondConf", "hardcodedDefault", "")
	fakeCmd.Flags().String("thirdConf", "hardcodedDefault", "")
	fakeCmd.Flags().String("fourthConf", "hardcodedDefault", "")

	viper, err := ReadConfig(fakeCmd, "conf_test/firstConfFile.yaml", "conf_test/secondConfFile.yaml")
	testutils.AssertNoError(t, "Unexpected error while reading configuration files", err)

	//This value is not set by conf file, so it should be the hardcoded default value
	testutils.AssertEquals(t, "firstConf mismatch", "hardcodedDefault", viper.Get("firstConf"))
	//This value is set by firstConfFile.yaml
	testutils.AssertEquals(t, "secondConf mismatch", "firstConfFile", viper.Get("secondConf"))
	//This value is as first set by firstConfFile.yaml, but then overwritten by secondConfFile.yaml
	testutils.AssertEquals(t, "thirdConf mismatch", "SecondConfFile", viper.Get("thirdConf"))
	//This value is set by secondConfFile.yaml
	testutils.AssertEquals(t, "fourthconf mismatch", "SecondConfFile", viper.Get("fourthconf"))
}

func TestCompareVersion(t *testing.T) {
	testutils.AssertTrue(t, "2024.07 is not inferior to 2024.13", CompareVersion("2024.07", "2024.13") < 0)
	testutils.AssertTrue(t, "2024.13 is not superior to 2024.07", CompareVersion("2024.13", "2024.07") > 0)
	testutils.AssertTrue(t, "2024.13 is not equal to 2024.13", CompareVersion("2024.13", "2024.13") == 0)

	testutils.AssertEquals(t, "invalid padded version", 5041, getPaddedVersion(versionAsSlice("5.0.4.1"), 4))
	testutils.AssertEquals(t, "invalid padded version", 5100, getPaddedVersion(versionAsSlice("5.1.0"), 4))
	testutils.AssertTrue(t, "5.1.0 is not superior to 5.0.4.1", CompareVersion("5.1.0", "5.0.4.1") > 0)
	testutils.AssertTrue(t, "5.1-rc is not superior to 5.0.4.1", CompareVersion("5.1-rc", "5.0.4.1") > 0)
}

func TestCreatingChecksumFile(t *testing.T) {
	testDir := t.TempDir()
	filepath := path.Join(testDir, "testfile")

	err := os.WriteFile(filepath, []byte("testfiledata"), 0666)
	testutils.AssertNoError(t, "Failed to prepare test data file", err)

	err = CreateChecksum(filepath)
	testutils.AssertNoError(t, "Failed to calculate checksum", err)

	out, err := os.ReadFile(filepath + ".sha256sum")
	testutils.AssertNoError(t, "Failed to read checksum file", err)

	testutils.AssertEquals(t, "Checksum does not match", out,
		[]byte("886d35a29af629be5c45ff24320dd4d48ee8860b25a9a724f8ac88cf15755a22"))
}

func TestValidatingChecksumFile(t *testing.T) {
	testDir := t.TempDir()
	filepath := path.Join(testDir, "testfile")

	err := os.WriteFile(filepath, []byte("testfiledata"), 0666)
	testutils.AssertNoError(t, "Failed to prepare test data file", err)

	err = CreateChecksum(filepath)
	testutils.AssertNoError(t, "Failed to calculate checksum", err)

	err = ValidateChecksum(filepath)
	testutils.AssertNoError(t, "Failed to validate checksum", err)
}

func TestFailedValidation(t *testing.T) {
	testDir := t.TempDir()
	filepath := path.Join(testDir, "testfile")

	err := os.WriteFile(filepath, []byte("testfiledata"), 0666)
	testutils.AssertNoError(t, "Failed to prepare test data file", err)

	err = os.WriteFile(filepath+".sha256sum", []byte("wrongchecksum"), 0666)
	testutils.AssertNoError(t, "Failed to write checksum file", err)

	err = ValidateChecksum(filepath)
	testutils.AssertError(t, "does not match", err)
}

func TestValidationInDifferentDir(t *testing.T) {
	testDir := t.TempDir()
	filepath := path.Join(testDir, "testfile")

	err := os.WriteFile(filepath, []byte("testfiledata"), 0666)
	testutils.AssertNoError(t, "Failed to prepare test data file", err)

	err = CreateChecksum(filepath)
	testutils.AssertNoError(t, "Failed to calculate checksum", err)

	testDir2 := t.TempDir()

	filepath2 := path.Join(testDir2, "testfile")
	fh, err := os.OpenFile(filepath2, os.O_CREATE|os.O_WRONLY, 0666)
	testutils.AssertNoError(t, "Could not create new file", err)
	err = CopyFile(filepath, fh)
	testutils.AssertNoError(t, "Could not copy test file", err)
	err = fh.Close()
	testutils.AssertNoError(t, "Could not close new file", err)

	fh, err = os.OpenFile(filepath2+".sha256sum", os.O_CREATE|os.O_WRONLY, 0666)
	testutils.AssertNoError(t, "Could not create new file", err)
	err = CopyFile(filepath+".sha256sum", fh)
	testutils.AssertNoError(t, "Could not copy test file", err)
	err = fh.Close()
	testutils.AssertNoError(t, "Could not close new file", err)

	err = os.Remove(filepath)
	testutils.AssertNoError(t, "Could not remove original file", err)
	err = os.Remove(filepath + ".sha256sum")
	testutils.AssertNoError(t, "Could not remove original checksum file", err)

	err = ValidateChecksum(filepath2)
	testutils.AssertNoError(t, "Failed to validate checksum", err)
}

func TestValidatingOlderChecksumFile(t *testing.T) {
	testDir := t.TempDir()
	filepath := path.Join(testDir, "testfile")

	err := os.WriteFile(filepath, []byte("testfiledata"), 0666)
	testutils.AssertNoError(t, "Failed to prepare test data file", err)

	err = os.WriteFile(filepath+".sha256sum",
		[]byte("886d35a29af629be5c45ff24320dd4d48ee8860b25a9a724f8ac88cf15755a22 /path/to/testfile"), 0666)
	testutils.AssertNoError(t, "Failed to write test data checksum", err)

	err = ValidateChecksum(filepath)
	testutils.AssertNoError(t, "Failed to validate checksum", err)
}

func TestContainsUpperCase(t *testing.T) {
	data := map[string]bool{
		"":                false,
		"uyuni.example":   false,
		"manager-01_test": false,
		"Uyuni":           true,
		"uyunI":           true,
		"proxyÉ":          true,
		"ñandú":           false,
	}
	for value, expected := range data {
		testutils.AssertEquals(t, "unexpected result for "+value, expected, ContainsUpperCase(value))
	}
}

func TestRandomHexString(t *testing.T) {
	value, err := RandomHexString(4)
	testutils.AssertNoError(t, "failed to generate random string", err)
	testutils.AssertTrue(t, "unexpected value "+value, regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(value))

	other, err := RandomHexString(4)
	testutils.AssertNoError(t, "failed to generate random string", err)
	testutils.AssertTrue(t, "two random strings are equal", value != other)

	for _, size := range []int{0, -1} {
		_, err := RandomHexString(size)
		testutils.AssertError(t, "nBytes must be > 0", err)
	}
}

func TestGetRandomBase64(t *testing.T) {
	value := GetRandomBase64(32)
	decoded, err := base64.StdEncoding.DecodeString(value)
	testutils.AssertNoError(t, "value is not valid base64: "+value, err)
	testutils.AssertEquals(t, "unexpected decoded length", 32, len(decoded))
}

func TestSaveBinaryData(t *testing.T) {
	file := path.Join(t.TempDir(), "data.bin")

	err := SaveBinaryData(file, []int8{0, 1, 127, -128, -1})
	testutils.AssertNoError(t, "failed to save binary data", err)

	content, err := os.ReadFile(file)
	testutils.AssertNoError(t, "failed to read saved data", err)
	testutils.AssertEquals(t, "unexpected bytes", []byte{0x00, 0x01, 0x7f, 0x80, 0xff}, content)
	testutils.AssertEquals(t, "data does not round trip", []int8{0, 1, 127, -128, -1}, testutils.ReadFileAsBinary(t, file))
}

func TestSaveBinaryDataError(t *testing.T) {
	file := path.Join(t.TempDir(), "missing", "data.bin")

	testutils.AssertError(t, "error creating file "+file, SaveBinaryData(file, []int8{1}))
}

func TestDownloadFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/key.asc" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("-----BEGIN PGP PUBLIC KEY BLOCK-----"))
	}))
	defer server.Close()

	file := path.Join(t.TempDir(), "key.asc")
	testutils.AssertNoError(t, "failed to download file", DownloadFile(file, server.URL+"/key.asc"))
	testutils.AssertEquals(t, "unexpected content", "-----BEGIN PGP PUBLIC KEY BLOCK-----", testutils.ReadFile(t, file))

	missing := path.Join(t.TempDir(), "missing.asc")
	testutils.AssertError(t, "bad status: 404", DownloadFile(missing, server.URL+"/missing.asc"))
	testutils.AssertTrue(t, "file written for a failed download", !FileExists(missing))
}

func TestGetURLBodyConnectionError(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()

	_, err := GetURLBody(url)
	testutils.AssertError(t, "error downloading from "+url, err)
}

func TestErrorWrapping(t *testing.T) {
	cause := os.ErrNotExist

	err := Errorf(cause, "cannot read %s", "/etc/uyuni/config.yaml")
	testutils.AssertEquals(t, "unexpected message",
		"cannot read /etc/uyuni/config.yaml: file does not exist", err.Error())
	testutils.AssertTrue(t, "cause is not wrapped", errors.Is(err, os.ErrNotExist))

	err = Error(cause, "cannot read the configuration")
	testutils.AssertTrue(t, "cause is not wrapped", errors.Is(err, os.ErrNotExist))
}
