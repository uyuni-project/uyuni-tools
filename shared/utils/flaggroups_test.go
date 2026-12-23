// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func newGroupedCommand(t *testing.T) *cobra.Command {
	cmd := &cobra.Command{Use: "install", Run: func(_ *cobra.Command, _ []string) {}}
	cmd.Flags().String("fqdn", "", "server FQDN")
	cmd.Flags().String("db-user", "", "database user")
	cmd.Flags().String("db-password", "", "database password")
	cmd.Flags().String("ssl-cert", "", "SSL certificate")

	err := AddFlagHelpGroup(cmd, &Group{ID: "db", Title: "Database Flags"}, &Group{ID: "ssl", Title: "SSL Flags"})
	testutils.AssertNoError(t, "failed to add groups", err)
	return cmd
}

func TestAddFlagHelpGroup(t *testing.T) {
	cmd := newGroupedCommand(t)

	testutils.AssertTrue(t, "db group missing", ContainsGroup(cmd, "db"))
	testutils.AssertTrue(t, "ssl group missing", ContainsGroup(cmd, "ssl"))
	testutils.AssertTrue(t, "unexpected group", !ContainsGroup(cmd, "coco"))

	// Adding a group with an existing ID does not duplicate it
	err := AddFlagHelpGroup(cmd, &Group{ID: "db", Title: "Other Title"})
	testutils.AssertNoError(t, "failed to add groups again", err)
	testutils.AssertEquals(t, "unexpected groups", []Group{
		{ID: "db", Title: "Database Flags"},
		{ID: "ssl", Title: "SSL Flags"},
	}, commandGroups[cmd])
}

func TestGroupsArePerCommand(t *testing.T) {
	cmd := newGroupedCommand(t)
	other := &cobra.Command{Use: "upgrade"}

	testutils.AssertTrue(t, "group leaked to another command", !ContainsGroup(other, "db"))
	testutils.AssertError(t, "no such flag help group: db", AddFlagToHelpGroupID(other, "fqdn", "db"))
	testutils.AssertTrue(t, "db group missing", ContainsGroup(cmd, "db"))
}

func TestAddFlagToHelpGroupID(t *testing.T) {
	cmd := newGroupedCommand(t)

	testutils.AssertNoError(t, "failed to add flag to group", AddFlagToHelpGroupID(cmd, "db-user", "db"))
	testutils.AssertEquals(t, "unexpected annotation",
		[]string{"db"}, cmd.Flags().Lookup("db-user").Annotations[FlagHelpGroupAnnotation])
}

func TestAddFlagToHelpGroupIDErrors(t *testing.T) {
	cmd := newGroupedCommand(t)

	testutils.AssertError(t, "no such flag help group: missing", AddFlagToHelpGroupID(cmd, "db-user", "missing"))
	testutils.AssertError(t, "missing-flag", AddFlagToHelpGroupID(cmd, "missing-flag", "db"))
}

func TestAddFlagsToHelpGroupID(t *testing.T) {
	cmd := newGroupedCommand(t)

	err := AddFlagsToHelpGroupID(cmd, "db", "db-user", "db-password")
	testutils.AssertNoError(t, "failed to add flags to group", err)
	for _, name := range []string{"db-user", "db-password"} {
		testutils.AssertEquals(t, "unexpected annotation for "+name,
			[]string{"db"}, cmd.Flags().Lookup(name).Annotations[FlagHelpGroupAnnotation])
	}

	// The flags before the failing one keep their group
	err = AddFlagsToHelpGroupID(cmd, "ssl", "ssl-cert", "missing-flag", "fqdn")
	testutils.AssertError(t, "missing-flag", err)
	testutils.AssertEquals(t, "unexpected annotation for ssl-cert",
		[]string{"ssl"}, cmd.Flags().Lookup("ssl-cert").Annotations[FlagHelpGroupAnnotation])
	testutils.AssertTrue(t, "fqdn should not be in a group",
		cmd.Flags().Lookup("fqdn").Annotations[FlagHelpGroupAnnotation] == nil)
}

func TestGroupedUsage(t *testing.T) {
	cmd := newGroupedCommand(t)
	testutils.AssertNoError(t, "failed to add db flags", AddFlagsToHelpGroupID(cmd, "db", "db-user", "db-password"))
	testutils.AssertNoError(t, "failed to add ssl flag", AddFlagToHelpGroupID(cmd, "ssl-cert", "ssl"))

	usage := cmd.UsageString()

	generic := strings.Index(usage, "Flags:\n")
	db := strings.Index(usage, "Database Flags:\n")
	ssl := strings.Index(usage, "SSL Flags:\n")
	testutils.AssertTrue(t, "missing sections in usage:\n"+usage, generic >= 0 && db >= 0 && ssl >= 0)
	testutils.AssertTrue(t, "sections in the wrong order:\n"+usage, generic < db && db < ssl)

	section := func(start int, end int) string {
		if end < 0 {
			return usage[start:]
		}
		return usage[start:end]
	}
	testutils.AssertStringContains(t, "fqdn not in the generic flags", section(generic, db), "--fqdn")
	testutils.AssertStringContains(t, "db-user not in the database flags", section(db, ssl), "--db-user")
	testutils.AssertStringContains(t, "db-password not in the database flags", section(db, ssl), "--db-password")
	testutils.AssertStringContains(t, "ssl-cert not in the SSL flags", section(ssl, -1), "--ssl-cert")
	testutils.AssertTrue(t, "db-user also listed in the generic flags",
		!strings.Contains(section(generic, db), "--db-user"))

	// Rendering the usage again gives the same result
	testutils.AssertEquals(t, "usage changed on the second call", usage, cmd.UsageString())
}
