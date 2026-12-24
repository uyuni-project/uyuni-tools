// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rs/zerolog/log"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
	sharedPodman "github.com/uyuni-project/uyuni-tools/shared/podman"
)

var replicatedServerServices = []string{
	sharedPodman.ServerAttestationService,
	sharedPodman.HubXmlrpcService,
	sharedPodman.SalineService,
}

var coreServerServices = []string{
	sharedPodman.ServerService,
	sharedPodman.DBService,
}

func enabledOptionalServices(systemd sharedPodman.Systemd) []string {
	services := []string{}
	if systemd.ServiceIsEnabled(sharedPodman.TFTPService) {
		services = append(services, sharedPodman.TFTPService)
	}
	for _, service := range replicatedServerServices {
		for i := 0; i < systemd.CurrentReplicaCount(service); i++ {
			services = append(services, fmt.Sprintf("%s@%d", service, i))
		}
	}
	return services
}

// ServerServicesEnabled reports whether the server is configured to start automatically at boot.
func ServerServicesEnabled(systemd sharedPodman.Systemd) bool {
	return systemd.ServiceIsEnabled(sharedPodman.ServerService)
}

// EnableServices enables automatic startup of the core server services without starting them.
// Optional services and replicas disabled by DisableServices need to be configured again explicitly.
func EnableServices(systemd sharedPodman.Systemd) error {
	if !systemd.HasService(sharedPodman.ServerService) {
		return errors.New(L("no installed server detected"))
	}

	errs := []error{}
	for _, service := range coreServerServices {
		if systemd.HasService(service) {
			errs = append(errs, systemd.EnableServiceAtBoot(service))
		}
	}
	return errors.Join(errs...)
}

// DisableServices disables automatic startup of all currently enabled server services without stopping them.
func DisableServices(systemd sharedPodman.Systemd) error {
	if !systemd.HasService(sharedPodman.ServerService) {
		return errors.New(L("no installed server detected"))
	}

	services := enabledOptionalServices(systemd)
	for _, service := range coreServerServices {
		if systemd.HasService(service) {
			services = append(services, service)
		}
	}

	errs := []error{}
	for _, service := range services {
		errs = append(errs, systemd.DisableServiceAtBoot(service))
	}
	return errors.Join(errs...)
}

// WarnIfServicesDisabled warns that the server stack will not start automatically at boot.
func WarnIfServicesDisabled(systemd sharedPodman.Systemd) {
	if !ServerServicesEnabled(systemd) {
		log.Warn().Msg(L("Server services are disabled and will not start automatically at boot"))
	}
}

// checkUpgradeServices verifies that the services needed to inspect the installed server are running.
func checkUpgradeServices(systemd sharedPodman.Systemd) error {
	if !systemd.HasService(sharedPodman.ServerService) {
		return errors.New(L("no installed server detected"))
	}

	stopped := []string{}
	for _, service := range coreServerServices {
		// The database service is missing for external databases or before the database container split.
		if systemd.HasService(service) && !systemd.IsServiceRunning(service) {
			stopped = append(stopped, service)
		}
	}
	if len(stopped) > 0 {
		return fmt.Errorf(
			L("cannot upgrade, the following services are not running: %s. Run 'mgradm start' and try again"),
			strings.Join(stopped, ", "),
		)
	}
	return nil
}
