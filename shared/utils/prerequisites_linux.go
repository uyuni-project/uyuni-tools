//go:build linux
// +build linux

// SPDX-FileCopyrightText: 2026 SUSE LLC
// SPDX-FileCopyrightText: 2026 Jay Prakash katara <katarajayprakash@icloud.com>
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"syscall"

	"github.com/rs/zerolog/log"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
)

// CheckStorage checks if the given path has at least requiredMinGB free space.
func CheckStorage(path string, requiredMinGB uint64) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		log.Error().Err(err).Msgf(L("failed to check storage for %s"), path)
	}

	freeSpace := stat.Bavail * uint64(stat.Bsize)
	requiredSpace := requiredMinGB * 1024 * 1024 * 1024

	if freeSpace < requiredSpace {
		log.Error().Msgf(
			L("insufficient storage in %[1]s: requires at least %[2]d GB, but only %.2[3]f GB available"),
			path,
			requiredMinGB,
			float64(freeSpace)/(1024*1024*1024),
		)
	}
}

// CheckMemory checks if the system has at least requiredMinGB memory.
func CheckMemory(requiredMinGB uint64) {
	var info syscall.Sysinfo_t
	if err := syscall.Sysinfo(&info); err != nil {
		log.Error().Err(err).Msg(L("failed to read system memory"))
	}

	totalRAM := uint64(info.Totalram) * uint64(info.Unit)
	requiredRAM := requiredMinGB * 1024 * 1024 * 1024

	if totalRAM < requiredRAM {
		log.Error().Msgf(
			L("insufficient memory: requires at least %[1]d GB, but system has %.2[2]f GB"),
			requiredMinGB,
			float64(totalRAM)/(1024*1024*1024),
		)
	}
}
