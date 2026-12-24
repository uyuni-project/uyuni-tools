// SPDX-FileCopyrightText: 2026 SUSE LLC
// SPDX-FileCopyrightText: 2026 Jay Prakash katara <katarajayprakash@icloud.com>
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"errors"
	"strings"

	"github.com/rs/zerolog"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
	"github.com/uyuni-project/uyuni-tools/shared/types"
	"github.com/uyuni-project/uyuni-tools/shared/utils"
)

// CheckPrerequisites runs all pre-installation sanity checks.
func CheckPrerequisites(minMemoryGB, minStorageGB uint64, ports []types.PortMap, network string) error {
	storageRoot, err := GetPodmanVolumeBasePath()
	if err != nil {
		return err
	}

	// Memory and storage checks only spit out errors in the log but don't fail
	// as this is quite error prone.
	utils.CheckMemory(minMemoryGB)
	utils.CheckStorage(storageRoot, minStorageGB)
	errs := CheckPodmanRunningContainers(network)
	for _, portMap := range ports {
		errs = errors.Join(errs, utils.CheckPort(portMap))
	}
	return errs
}

// CheckPodmanRunningContainers checks if there are running containers on the given network.
func CheckPodmanRunningContainers(network string) error {
	out, err := runner("podman", "ps", "-q", "--filter", "network="+network).
		Log(zerolog.DebugLevel).
		Exec()
	if err != nil {
		return utils.Errorf(err, L("failed to check running podman containers"))
	}

	if len(strings.TrimSpace(string(out))) > 0 {
		return errors.New(
			L("there are running containers on the Uyuni network. Please stop them before installing."),
		)
	}

	return nil
}
