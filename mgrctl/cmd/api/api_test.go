// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

func TestNewCommand(t *testing.T) {
	var globalflags types.GlobalFlags
	cmd := NewCommand(&globalflags)
	testutils.AssertTrue(t, "Unexpected nil command", cmd != nil)
	for _, name := range []string{"get", "post"} {
		sub, _, err := cmd.Find([]string{name})
		testutils.AssertNoError(t, "Failed to find subcommand "+name+": ", err)
		testutils.AssertError(t, "requires at least 1 arg", sub.Args(sub, []string{}))
		testutils.AssertNoError(t, "Expected 1 arg to be valid for "+name+": ", sub.Args(sub, []string{"user/list"}))
	}
}

func TestBuildGetPath(t *testing.T) {
	cases := []struct {
		name     string
		path     string
		options  []string
		expected string
		wantErr  bool
	}{
		{
			name:     "no parameters omits question mark",
			path:     "user/list",
			options:  nil,
			expected: "user/list",
		},
		{
			name:     "single key=value parameter",
			path:     "user/getDetails",
			options:  []string{"login=test"},
			expected: "user/getDetails?login=test",
		},
		{
			name:     "multiple parameters are URL-escaped",
			path:     "system/search",
			options:  []string{"name=web server", "filter=a&b=c"},
			expected: "system/search?filter=a%26b%3Dc&name=web+server",
		},
		{
			name:    "parameter without equals returns error",
			path:    "user/getDetails",
			options: []string{"login"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actual, err := buildGetPath(tc.path, tc.options)
			if tc.wantErr {
				testutils.AssertError(t, "expected key=value", err)
				return
			}
			testutils.AssertNoError(t, "Unexpected error: ", err)
			testutils.AssertEquals(t, "Unexpected path", tc.expected, actual)
		})
	}
}

func TestParsePostData(t *testing.T) {
	cases := []struct {
		name     string
		options  []string
		expected map[string]interface{}
		wantErr  bool
	}{
		{
			name:     "zero parameters returns nil",
			options:  nil,
			expected: nil,
		},
		{
			name:     "single JSON object",
			options:  []string{`{"login":"test","id":42}`},
			expected: map[string]interface{}{"login": "test", "id": float64(42)},
		},
		{
			name:     "single key=value parameter",
			options:  []string{"login=test"},
			expected: map[string]interface{}{"login": "test"},
		},
		{
			name:     "multiple key=value parameters including equals in value",
			options:  []string{"login=test", "firstName=F", "token=a=b"},
			expected: map[string]interface{}{"login": "test", "firstName": "F", "token": "a=b"},
		},
		{
			name:    "single non-JSON parameter without equals returns error",
			options: []string{"invalid"},
			wantErr: true,
		},
		{
			name:    "multiple parameters with missing equals returns error",
			options: []string{"login=test", "invalid"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actual, err := parsePostData(tc.options)
			if tc.wantErr {
				testutils.AssertError(t, "expected key=value", err)
				return
			}
			testutils.AssertNoError(t, "Unexpected error: ", err)
			testutils.AssertEquals(t, "Unexpected post data", tc.expected, actual)
		})
	}
}

func TestRunGetAndRunPostInvalidParams(t *testing.T) {
	var globalFlags types.GlobalFlags
	var flags apiFlags
	cmd := &cobra.Command{}

	err := runGet(&globalFlags, &flags, cmd, []string{"user/getDetails", "badparam"})
	testutils.AssertError(t, "expected key=value", err)

	err = runPost(&globalFlags, &flags, cmd, []string{"user/create", "badparam"})
	testutils.AssertError(t, "expected key=value", err)
}
