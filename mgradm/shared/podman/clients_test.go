// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"os"
	"sort"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestParseClientTrustResults(t *testing.T) {
	saltOutput := []byte(`{"m1.example.com":"OK\n","m2.example.com":"MISSING","down.example.com":"OK"}`)
	unreachable := map[string]bool{"down.example.com": true}

	migrated, notMigrated, err := parseClientTrustResults(saltOutput, unreachable)
	testutils.AssertNoError(t, "unexpected error", err)

	sort.Strings(migrated)
	sort.Strings(notMigrated)
	testutils.AssertEquals(t, "wrong migrated minions", []string{"m1.example.com"}, migrated)
	testutils.AssertEquals(t, "wrong not-migrated minions", []string{"m2.example.com"}, notMigrated)
}

func TestParseClientTrustResultsEmpty(t *testing.T) {
	migrated, notMigrated, err := parseClientTrustResults([]byte("  "), nil)
	testutils.AssertNoError(t, "unexpected error", err)
	testutils.AssertEquals(t, "expected no migrated minion", 0, len(migrated))
	testutils.AssertEquals(t, "expected no not-migrated minion", 0, len(notMigrated))
}

func TestIsOnlyCAInBundle(t *testing.T) {
	root1, err := os.ReadFile("../../../shared/ssl/testdata/chain1/root-ca.crt")
	testutils.AssertEquals(t, "failed to read root CA 1", nil, err)
	root2, err := os.ReadFile("../../../shared/ssl/testdata/chain2/RHN-ORG-TRUSTED-SSL-CERT")
	testutils.AssertEquals(t, "failed to read root CA 2", nil, err)
	bothRoots := append(append([]byte{}, root1...), root2...)

	cases := []struct {
		name     string
		bundle   []byte
		rootCA   []byte
		expected bool
	}{
		{"same single CA", root1, root1, true},
		{"different single CA", root1, root2, false},
		{"rotation in progress", bothRoots, root2, false},
		{"empty bundle", []byte{}, root1, false},
	}
	for _, c := range cases {
		actual, err := isOnlyCAInBundle(c.bundle, c.rootCA)
		testutils.AssertEquals(t, c.name+": unexpected error", nil, err)
		testutils.AssertEquals(t, c.name+": wrong result", c.expected, actual)
	}
}
