// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestGetServerPorts(t *testing.T) {
	allPorts := len(WebPorts) + len(SaltPorts) +
		len(TaskoPorts) + len(TomcatPorts) + len(SearchPorts) + len(DBExporterPorts)

	ports := GetServerPorts(false)
	testutils.AssertEquals(t, "Wrong number of ports without debug ones", allPorts-3, len(ports))

	ports = GetServerPorts(true)
	testutils.AssertEquals(t, "Wrong number of ports with debug ones", allPorts, len(ports))
}

func TestNewNodeExporterPortMap(t *testing.T) {
	defaultPort := NewNodeExporterPortMap(0)
	testutils.AssertEquals(t, "Wrong default host port", 9100, defaultPort.Exposed)
	testutils.AssertEquals(t, "Wrong default container port", 9100, defaultPort.Port)

	customPort := NewNodeExporterPortMap(9101)
	testutils.AssertEquals(t, "Wrong custom host port", 9101, customPort.Exposed)
	testutils.AssertEquals(t, "The container port should not change", 9100, customPort.Port)
}
