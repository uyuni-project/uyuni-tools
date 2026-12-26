// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"errors"
	"os"
	"path"
	"strings"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
	"github.com/uyuni-project/uyuni-tools/shared/utils"
)

// RunSupportConfigOnPodmanHost will run supportconfig command on podman machine.
func RunSupportConfigOnPodmanHost(systemd Systemd, dir string) ([]string, error) {
	files, err := utils.RunSupportConfigOnHost()
	if err != nil {
		return files, err
	}
	logDump, err := createLogDump(dir)
	if err != nil {
		log.Warn().Msg(L("No logs file on host to add to the archive"))
	} else {
		files = append(files, logDump)
	}

	systemdDump, err := createSystemdDump(dir)
	if err != nil {
		log.Warn().Msg(L("No systemd file to add to the archive"))
	} else {
		files = append(files, systemdDump)
	}

	containerList, err := hostedContainers(systemd)
	if err != nil {
		return files, err
	}
	if len(containerList) > 0 {
		for _, container := range containerList {
			inspectDump, err := runPodmanInspectCommand(dir, container)
			if err != nil {
				log.Warn().Err(err).Msgf(L("failed to run podman inspect %s"), container)
			}
			files = append(files, inspectDump)

			boundFilesDump, err := fetchBoundFileCommand(dir, container)
			if err != nil {
				log.Warn().Err(err).Msgf(L("failed to fetch the config files bound to container %s"), container)
			}
			files = append(files, boundFilesDump)

			logsDump, err := runJournalCtlCommand(dir, container)
			if err != nil {
				log.Warn().Err(err).Msgf(L("failed to run podman logs %s"), container)
			}
			files = append(files, logsDump)
		}
	}

	return files, nil
}

func createLogDump(dir string) (string, error) {
	logConfigPath := path.Join(dir, "logs")
	logConfig, err := os.Create(logConfigPath)
	if err != nil {
		return "", utils.Errorf(err, L("failed to create %s file"), logConfigPath)
	}
	defer logConfig.Close()

	out, err := runCmdOutput(zerolog.DebugLevel, "cat", utils.GlobalLogPath)
	if err != nil {
		return "", utils.Errorf(err, L("failed to cat %s"), utils.GlobalLogPath)
	}

	_, err = logConfig.WriteString("====cat " + utils.GlobalLogPath + "====\n" + string(out))
	if err != nil {
		return "", err
	}

	return logConfigPath, nil
}

func createSystemdDump(dir string) (string, error) {
	systemdSupportConfigPath := path.Join(dir, "systemd-conf")
	systemdSupportConfig, err := os.Create(systemdSupportConfigPath)
	if err != nil {
		return "", utils.Errorf(err, L("failed to create %s file"), systemdSupportConfigPath)
	}
	defer systemdSupportConfig.Close()

	out, err := runCmdOutput(zerolog.DebugLevel, "systemctl", "cat", "uyuni-*")
	if err != nil {
		return "", utils.Errorf(err, L("failed to run systemctl cat uyuni-*"))
	}

	_, err = systemdSupportConfig.WriteString("====systemctl cat uyuni-*====\n" + string(out))
	if err != nil {
		return "", err
	}

	return systemdSupportConfigPath, nil
}

func runPodmanInspectCommand(dir string, container string) (string, error) {
	podmanInspectPath := path.Join(dir, "inspect-"+container)
	podmanInspectDump, err := os.Create(podmanInspectPath)
	if err != nil {
		return "", utils.Errorf(err, L("failed to create %s file"), podmanInspectPath)
	}
	defer func() {
		if err := podmanInspectDump.Close(); err != nil {
			log.Error().Err(err).Msg(L("failed to close inspect dump file"))
		}
	}()

	out, err := runCmdOutput(zerolog.DebugLevel, "podman", "inspect", container)
	if err != nil {
		return "", utils.Errorf(err, L("failed to run podman inspect %s"), container)
	}

	_, err = podmanInspectDump.WriteString("====podman inspect " + container + "====\n" + string(out))
	if err != nil {
		return "", err
	}
	return podmanInspectPath, nil
}

func fetchBoundFileCommand(dir string, container string) (string, error) {
	boundFilesPath := path.Join(dir, "bound-files-"+container)
	boundFilesDump, err := os.Create(boundFilesPath)
	if err != nil {
		return "", utils.Errorf(err, L("failed to create %s file"), boundFilesPath)
	}
	defer func() {
		if err := boundFilesDump.Close(); err != nil {
			log.Error().Err(err).Msg(L("failed to close bound files"))
		}
	}()

	_, err = boundFilesDump.WriteString("====bound files====" + "\n")
	if err != nil {
		return "", err
	}
	out, err := runCmdOutput(
		zerolog.DebugLevel, "podman", "inspect", container,
		"--format", "{{range .Mounts}}{{if eq .Type \"bind\"}} {{.Source}}{{end}}{{end}}",
	)
	if err != nil {
		return "", utils.Errorf(err, L("failed to run podman inspect %s"), container)
	}
	boundFiles := strings.Split(string(out), " ")

	for _, boundFile := range boundFiles {
		boundFile = strings.TrimSpace(boundFile)
		if len(boundFile) <= 0 {
			continue
		}
		if stat, err := os.Stat(boundFile); err == nil && stat.Mode().IsRegular() {
			_, err = boundFilesDump.WriteString("====" + boundFile + "====" + "\n")
			if allErrors := errors.Join(err, utils.CopyFile(boundFile, boundFilesDump)); allErrors != nil {
				return "", allErrors
			}
		}
	}
	return boundFilesPath, nil
}

func runJournalCtlCommand(dir string, container string) (string, error) {
	journalctlPath := path.Join(dir, "journalctl-"+container)
	journalctlDump, err := os.Create(journalctlPath)
	if err != nil {
		return "", utils.Errorf(err, L("failed create %s file"), journalctlPath)
	}
	defer journalctlDump.Close()

	out, err := runCmdOutput(zerolog.DebugLevel, "journalctl", "-u", container)
	if err != nil {
		return "", utils.Errorf(err, L("failed to run journalctl -u %s"), container)
	}

	_, err = journalctlDump.WriteString("====journalctl====\n" + string(out))
	if err != nil {
		return "", err
	}
	return journalctlPath, nil
}

func getSystemdFileList() ([]byte, error) {
	return utils.RunCmdOutput(
		zerolog.DebugLevel, "find", "/etc/systemd/system", "-maxdepth", "1", "-name", "uyuni-*service",
	)
}

func hostedContainers(systemd Systemd) ([]string, error) {
	systemdFiles, err := getSystemdFileList()
	if err != nil {
		return []string{}, err
	}
	servicesList := getServicesFromSystemdFiles(systemd, string(systemdFiles))

	var containerList []string

	for _, service := range servicesList {
		service = strings.ReplaceAll(service, ".service", "")
		// we can collect container data only from the first instance
		// and assume there's no difference with other instances
		containerList = append(containerList, strings.ReplaceAll(service, "@", "-0"))
	}

	return containerList, nil
}

// getServicesFromSystemdFiles return the uyuni enabled services as string list.
func getServicesFromSystemdFiles(systemd Systemd, systemdFileList string) []string {
	services := strings.ReplaceAll(string(systemdFileList), "/etc/systemd/system/", "")
	services = strings.ReplaceAll(services, ".service", "")
	servicesList := strings.Split(strings.TrimSpace(services), "\n")

	var trimmedServices []string
	for _, service := range servicesList {
		if systemd.ServiceIsEnabled(service) {
			trimmedServices = append(trimmedServices, strings.TrimSpace(service))
		} else {
			log.Debug().Msgf("service %s is not enabled. Do not run any action on the container.", service)
		}
	}
	return trimmedServices
}
