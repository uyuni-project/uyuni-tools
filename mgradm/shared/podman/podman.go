// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/uyuni-project/uyuni-tools/mgradm/shared/coco"
	"github.com/uyuni-project/uyuni-tools/mgradm/shared/hub"
	"github.com/uyuni-project/uyuni-tools/mgradm/shared/pgsql"
	"github.com/uyuni-project/uyuni-tools/mgradm/shared/saline"
	"github.com/uyuni-project/uyuni-tools/mgradm/shared/templates"
	"github.com/uyuni-project/uyuni-tools/mgradm/shared/tftp"
	adm_utils "github.com/uyuni-project/uyuni-tools/mgradm/shared/utils"
	"github.com/uyuni-project/uyuni-tools/shared"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
	"github.com/uyuni-project/uyuni-tools/shared/podman"
	"github.com/uyuni-project/uyuni-tools/shared/ssl"
	"github.com/uyuni-project/uyuni-tools/shared/types"
	"github.com/uyuni-project/uyuni-tools/shared/utils"
)

var systemd podman.Systemd = podman.NewSystemd()

// GetContainerTimezone returns the timezone of the running server container,
// falling back to the systemd configuration and finally the host timezone when it cannot be determined.
func GetContainerTimezone() string {
	// If the container is running, read the TZ environment variable from it.
	cnx := shared.NewConnection("podman", podman.ServerContainerName, "")
	if out, err := cnx.Exec("sh", "-c", "echo \"$TZ\""); err == nil {
		if tz := strings.TrimSpace(string(out)); tz != "" {
			return tz
		}
	}

	// Otherwise read it from the server.env environment file referenced by the systemd service.
	log.Debug().Msg("Failed to get the timezone from the container, looking for it in the server environment file")
	if tz := timezoneFromEnvironmentFile(); tz != "" {
		return tz
	}

	log.Debug().Msg("Failed to get the timezone from the configuration, getting the host one")
	return utils.GetLocalTimezone()
}

// timezoneFromEnvironmentFile returns the value of the TZ variable set in the server.env environment
// file, or an empty string when it cannot be found.
func timezoneFromEnvironmentFile() string {
	return podman.EnvVarFromEnvironmentFile(podman.GetServerEnvironmentFile(), "TZ")
}

// ApplyNewCertificates restarts the server and database containers so that they pick up the new
// SSL certificates from the podman secrets, then re-adds the CA to the host trusted certificates.
func ApplyNewCertificates(fqdn string) error {
	log.Info().Msg(L("Restarting the services to apply the new certificates"))
	if systemd.HasService(podman.DBService) {
		if err := systemd.RestartService(podman.DBService); err != nil {
			return err
		}
	}
	startAttempt := time.Now()
	if err := systemd.RestartService(podman.ServerService); err != nil {
		return err
	}

	cnx := shared.NewConnection("podman", podman.ServerContainerName, "")
	if err := cnx.WaitForContainer(startAttempt); err != nil {
		podman.ShowServiceLogs(podman.ServerService, startAttempt)
		return utils.Error(err, L("server container failed to start"))
	}
	if err := updateServerCATrust(cnx); err != nil {
		return err
	}
	if err := cnx.CopyCaCertificate(fqdn); err != nil {
		return utils.Error(err, L("failed to add SSL CA certificate to host trusted certificates"))
	}
	return nil
}

// updateServerCATrust refreshes the CA trust store inside the server container and propagates the
// changed CA bundle to the database.
func updateServerCATrust(cnx *shared.Connection) error {
	commands := [][]string{
		{"/usr/sbin/update-ca-certificates"},
		{"/usr/bin/rhn-ssl-dbstore", "--ca-cert", ssl.CAContainerPath},
	}
	for _, command := range commands {
		log.Info().Msgf(L("Running %s in the server container"), command[0])
		if _, err := cnx.Exec(command[0], command[1:]...); err != nil {
			return utils.Errorf(err, L("failed to run %s in the server container"), command[0])
		}
	}
	return nil
}

// getExposedPorts returns the port exposed.
func getExposedPorts(debug bool) []types.PortMap {
	ports := utils.GetServerPorts(debug)
	ports = append(ports, utils.TCPPodmanPorts...)
	return ports
}

// GenerateServerEnvironmentFile generates envvars used for initial installation.
func GenerateServerEnvironmentFile(flags adm_utils.InstallationFlags, fqdn string, hasMirror bool) error {
	confDir := podman.GetServiceConfFolder(podman.ServerService)
	if err := os.MkdirAll(confDir, 0755); err != nil {
		return utils.Errorf(err, L("failed to create %s folder"), confDir)
	}
	envfile := filepath.Join(confDir, podman.ServerEnvironmentFile)

	data := templates.PodmanServiceEnvironmentTemplateData{
		TZ:        flags.TZ,
		Fqdn:      fqdn,
		Email:     flags.Email,
		EmailFrom: flags.EmailFrom,
		DB:        &flags.DB,
		ReportDB:  &flags.ReportDB,
		Debug:     flags.Debug.Java,
		Org:       flags.Organization,
		Admin:     &flags.Admin,
		HasMirror: hasMirror,
	}
	if err := utils.WriteTemplateToFile(data, envfile, 0400, true); err != nil {
		return utils.Errorf(err, L("failed to generate server environment file"))
	}

	return nil
}

// serverEnvironmentFromFile reads the values to preserve from the server environment file.
func serverEnvironmentFromFile(envfile string) templates.PodmanServiceEnvironmentTemplateData {
	db := podman.DBFlagsFromEnvironmentFile(envfile)
	return templates.PodmanServiceEnvironmentTemplateData{
		TZ:        podman.EnvVarFromEnvironmentFile(envfile, "TZ"),
		HasMirror: podman.EnvVarFromEnvironmentFile(envfile, "MIRROR_PATH") != "",
		Fqdn:      podman.EnvVarFromEnvironmentFile(envfile, "UYUNI_HOSTNAME"),
		Debug:     podman.EnvVarFromEnvironmentFile(envfile, "DEBUG_JAVA") == "true",
		DB:        &db,
	}
}

// serverEnvironmentFromInstallation returns the server environment of the current installation:
// the values of the environment file, completed with the inspected ones for those missing.
func serverEnvironmentFromInstallation(
	envfile string, inspectedValues *utils.InspectData,
) templates.PodmanServiceEnvironmentTemplateData {
	data := serverEnvironmentFromFile(envfile)
	if data.TZ == "" {
		data.TZ = GetContainerTimezone()
	}
	if data.Fqdn == "" {
		data.Fqdn = inspectedValues.Fqdn
	}
	if data.DB.Name == "" {
		data.DB.Name = inspectedValues.DBName
	}
	if data.DB.Host == "" {
		data.DB.Host = getDBHost(inspectedValues)
	}
	if data.DB.Port == 0 {
		data.DB.Port = inspectedValues.DBPort
	}
	return data
}

func writeServerEnvironmentFile(envfile string, data templates.PodmanServiceEnvironmentTemplateData) error {
	if data.DB != nil && data.DB.Name == "" {
		data.DB = nil
	}
	if err := os.MkdirAll(filepath.Dir(envfile), 0755); err != nil {
		return utils.Errorf(err, L("failed to create %s folder"), filepath.Dir(envfile))
	}
	if err := utils.WriteTemplateToFile(data, envfile, 0400, true); err != nil {
		return utils.Errorf(err, L("failed to generate server environment file"))
	}
	return nil
}

// Generate new server environmentfile with only things useful for upgrade scenario.
// Currently only debug, the timezone, the hostname, the mirror path and the database settings.
func GenerateUpgradeServerEnvironmentFile() error {
	envfile := podman.GetServerEnvironmentFile()
	return writeServerEnvironmentFile(envfile, serverEnvironmentFromFile(envfile))
}

// GenerateServerSystemdService creates the server systemd service file.
func GenerateServerSystemdService(mirrorPath string, debug bool) error {
	args := podman.GetCommonParams()

	volumes := utils.ServerVolumeMounts
	if mirrorPath != "" {
		volumes = append(volumes, types.VolumeMount{MountPath: "/mirror", Name: mirrorPath})
	}

	ports := getExposedPorts(debug)
	if _, err := exec.LookPath("csp-billing-adapter"); err == nil {
		ports = append(ports, utils.NewPortMap(18888))
		args = append(args, "-e ISPAYG=1")
	}

	data := templates.PodmanServiceTemplateData{
		Volumes:       volumes,
		NamePrefix:    "uyuni",
		Args:          strings.Join(args, " "),
		Ports:         ports,
		Network:       podman.UyuniNetwork,
		CaSecret:      podman.CASecret,
		CaPath:        ssl.CAContainerPath,
		CertSecret:    podman.SSLCertSecret,
		CertPath:      ssl.ServerCertPath,
		KeySecret:     podman.SSLKeySecret,
		KeyPath:       ssl.ServerCertKeyPath,
		DBCaSecret:    podman.DBCASecret,
		DBCaPath:      ssl.DBCAContainerPath,
		ServerEnvFile: podman.GetServiceConfPath("uyuni-server", podman.ServerEnvironmentFile),
	}
	if podman.HasSecret(podman.SCCUserSecret) {
		data.SCCUserSecret = podman.SCCUserSecret
		data.SCCPassSecret = podman.SCCPassSecret
	}

	if podman.HasSecret(podman.AdminUserSecret) {
		data.AdminUserSecret = podman.AdminUserSecret
		data.AdminPassSecret = podman.AdminPassSecret
	}

	if podman.HasSecret(podman.DBUserSecret) {
		data.DBUserSecret = podman.DBUserSecret
		data.DBPassSecret = podman.DBPassSecret
	}

	if podman.HasSecret(podman.ReportDBUserSecret) {
		data.ReportDBUserSecret = podman.ReportDBUserSecret
		data.ReportDBPassSecret = podman.ReportDBPassSecret
	}

	if err := utils.WriteTemplateToFile(data, podman.GetServicePath("uyuni-server"), 0444, true); err != nil {
		return utils.Errorf(err, L("failed to generate systemd service unit file"))
	}

	return nil
}

// GenerateSystemdService creates a server systemd file.
func GenerateSystemdService(
	systemd podman.Systemd,
	image string,
	flags adm_utils.InstallationFlags,
	podmanArgs []string,
	mirrorPath string,
) error {
	err := podman.SetupNetwork(false)
	if err != nil {
		return utils.Errorf(err, L("cannot setup network"))
	}

	// Add the SCC and admin credentials as secrets
	if err := podman.CreateCredentialsSecrets(
		podman.AdminUserSecret, flags.Admin.Login, podman.AdminPassSecret, flags.Admin.Password,
	); err != nil {
		return err
	}

	if flags.SCC.User != "" {
		if err := podman.CreateCredentialsSecrets(
			podman.SCCUserSecret, flags.SCC.User, podman.SCCPassSecret, flags.SCC.Password,
		); err != nil {
			return err
		}
	}

	log.Info().Msg(L("Enabling system service"))
	if err := GenerateServerSystemdService(mirrorPath, flags.Debug.Java); err != nil {
		return err
	}

	if err := podman.GenerateSystemdConfFile(podman.ServerService, podman.GeneratedConf,
		"Environment=UYUNI_IMAGE="+image, true,
	); err != nil {
		return utils.Errorf(err, L("cannot generate systemd conf file"))
	}

	config := fmt.Sprintf("Environment=\"PODMAN_EXTRA_ARGS=%s\"", strings.Join(podmanArgs, " "))
	if !utils.FileExists(podman.GetServiceConfPath(podman.ServerService, podman.CustomConf)) {
		if err := podman.GenerateSystemdConfFile(podman.ServerService, podman.CustomConf, config, false); err != nil {
			return utils.Errorf(err, L("cannot generate systemd user configuration file"))
		}
	}
	return systemd.ReloadDaemon(false)
}

func RunSSLMigration(
	preparedImage string,
	sshAuthSocket string,
	sshConfigPath string,
	sshKnownhostsPath string,
	sourceFqdn string,
	user string,
) (*utils.InspectResult, error) {
	scriptDir, cleaner, err := utils.TempDir()
	defer cleaner()
	if err != nil {
		return nil, err
	}

	t := templates.SSLMigrateScriptTemplateData{
		Volumes:    utils.SSLMigrationVolumeMounts,
		SourceFqdn: sourceFqdn,
		User:       user,
	}

	scriptBuilder := new(strings.Builder)
	if err := t.Render(scriptBuilder); err != nil {
		return nil, utils.Error(err, L("failed to generate SSL migration script"))
	}

	script := scriptBuilder.String()

	extraArgs := []string{
		"--security-opt", "label=disable",
		"-e", "SSH_AUTH_SOCK",
		"-v", filepath.Dir(sshAuthSocket) + ":" + filepath.Dir(sshAuthSocket),
		"-v", scriptDir + ":/var/lib/uyuni-tools/",
	}

	if sshConfigPath != "" {
		extraArgs = append(extraArgs, "-v", sshConfigPath+":/tmp/ssh_config")
	}

	if sshKnownhostsPath != "" {
		extraArgs = append(extraArgs, "-v", sshKnownhostsPath+":/etc/ssh/ssh_known_hosts")
	}

	log.Info().Msgf(L("Migrating SSL certificates from the source server %s"), sourceFqdn)
	if err := podman.RunContainer("uyuni-ssl-migration", preparedImage, utils.SSLMigrationVolumeMounts, extraArgs,
		[]string{"bash", "-e", "-c", script}); err != nil {
		return nil, utils.Errorf(err, L("cannot run uyuni SSL migration container"))
	}

	// now that everything is migrated, we need to fix SELinux permission
	if err := restoreSELinuxContext(utils.SSLMigrationVolumeMounts); err != nil {
		return nil, err
	}

	dataPath := path.Join(scriptDir, "data")
	data, err := os.ReadFile(dataPath)
	if err != nil {
		log.Fatal().Err(err).Msgf(L("Failed to read file %s"), dataPath)
	}

	extractedData, err := utils.ReadInspectData[utils.InspectResult](data)

	if err != nil {
		return nil, utils.Errorf(err, L("cannot read extracted data"))
	}

	return extractedData, nil
}

func restoreSELinuxContext(volumes []types.VolumeMount) error {
	if utils.IsInstalled("restorecon") {
		for _, volumeMount := range volumes {
			mountPoint, err := GetMountPoint(volumeMount.Name)
			if err != nil {
				return utils.Errorf(err, L("cannot inspect volume %s"), volumeMount)
			}
			if err := utils.RunCmdStdMapping(zerolog.DebugLevel, "restorecon", "-F", "-r", "-v", mountPoint); err != nil {
				return utils.Errorf(err, L("cannot restore %s SELinux permissions"), mountPoint)
			}
		}
	}
	return nil
}

var prepareImage = podman.PrepareImage
var runContainer = podman.RunContainer

// RunPgsqlVersionUpgrade perform a PostgreSQL major upgrade.
func RunPgsqlVersionUpgrade(
	authFile string,
	image types.ImageFlags,
	upgradeImage types.ImageFlags,
	volumeMounts []types.VolumeMount,
) error {
	pgsqlVersionUpgradeContainer := "uyuni-upgrade-pgsql"
	extraArgs := []string{
		"--security-opt", "label=disable",
		"--tmpfs", "/tmp:rw,mode=1777",
	}

	if podman.HasSecret(podman.DBCASecret) {
		extraArgs = append(extraArgs,
			"--secret", fmt.Sprintf("%s,type=mount,target=%s", podman.DBCASecret, ssl.DBCAContainerPath),
		)
	}

	if podman.HasSecret(podman.DBSSLKeySecret) {
		extraArgs = append(extraArgs,
			"--secret", fmt.Sprintf("%s,type=mount,uid=999,mode=0400,target=%s", podman.DBSSLKeySecret, ssl.DBCertKeyPath),
		)
	}
	if podman.HasSecret(podman.DBSSLCertSecret) {
		extraArgs = append(extraArgs,
			"--secret", fmt.Sprintf("%s,type=mount,target=%s", podman.DBSSLCertSecret, ssl.DBCertPath),
		)
	}

	upgradeImageURL, err := utils.ComputeImage(image.Registry.Host, image.Tag, upgradeImage)
	if err != nil {
		return utils.Errorf(err, L("failed to compute image URL"))
	}

	preparedImage, err := prepareImage(authFile, upgradeImageURL, image.PullPolicy, true)
	if err != nil {
		return err
	}

	log.Info().Msgf(L("Using database upgrade image %s"), preparedImage)

	return runContainer(pgsqlVersionUpgradeContainer, preparedImage, volumeMounts, extraArgs,
		[]string{})
}

// preparePgsqlBackupPath returns the directory the current PostgreSQL data
// directory is moved to before a major upgrade. An existing directory is
// refused: mv would move the data inside it and the upgrade container would
// then be given a source path that no longer holds the data.
func preparePgsqlBackupPath(pgsqlMountpoint string) (string, error) {
	backupPath := path.Join(pgsqlMountpoint, "..", "_data_old")
	if _, err := os.Stat(backupPath); err == nil {
		return "", fmt.Errorf(L("%[1]s already exists, move it away before upgrading"), backupPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", utils.Errorf(err, L("cannot check %s"), backupPath)
	}
	return backupPath, nil
}

// Upgrade will upgrade server to the image given as attribute.
func Upgrade(
	systemd podman.Systemd,
	authFile string,
	image types.ImageFlags,
	upgradeImage types.ImageFlags,
	cocoFlags adm_utils.CocoFlags,
	hubXmlrpcFlags adm_utils.HubXmlrpcFlags,
	salineFlags adm_utils.SalineFlags,
	pgsqlFlags types.PgsqlFlags,
	tftpdFlags adm_utils.TFTPDFlags,
) error {
	// Calling cloudguestregistryauth only makes sense if using the cloud provider registry.
	// This check assumes users won't use custom registries that are not the cloud provider one on a cloud image.
	if !strings.HasPrefix(image.Registry.Host, "registry.suse.com") {
		if err := CallCloudGuestRegistryAuth(); err != nil {
			return err
		}
	}

	// Prepare Uyuni network, migration container needs to run in the same network as resulting image
	err := podman.SetupNetwork(false)
	if err != nil {
		return utils.Errorf(err, L("cannot setup network"))
	}

	preparedServerImage, preparedPgsqlImage, err := podman.PrepareImages(authFile, image, pgsqlFlags)
	if err != nil {
		return utils.Errorf(err, L("cannot prepare images"))
	}

	inspectedValues, err := prepareHost(preparedServerImage, preparedPgsqlImage)
	if err != nil {
		return err
	}

	fqdn, err := getUpgradeFQDN(inspectedValues)
	if err != nil {
		return err
	}

	if err := createDBSecrets(inspectedValues); err != nil {
		return err
	}
	envfile := podman.GetServerEnvironmentFile()
	env := serverEnvironmentFromInstallation(envfile, inspectedValues)
	if err := writeServerEnvironmentFile(envfile, env); err != nil {
		return err
	}

	oldPgVersion, _ := strconv.Atoi(inspectedValues.ContainerInspectData.PgVersion)
	newPgVersion, _ := strconv.Atoi(inspectedValues.DBInspectData.PgVersion)

	// The backup directory is checked before the services are stopped: when a
	// previous major upgrade left its data around, the upgrade has to be
	// refused while the services are still running.
	var pgsqlMountpoint, backupPath string
	if newPgVersion > oldPgVersion {
		pgsqlMountpoint, err = podman.GetVolumeMountPoint(utils.VarPgsqlDataVolumeMount.Name)
		if err != nil {
			return utils.Errorf(err, L("cannot find volume %s"), utils.VarPgsqlDataVolumeMount.Name)
		}

		backupPath, err = preparePgsqlBackupPath(pgsqlMountpoint)
		if err != nil {
			return err
		}
	}

	hasTFTP := systemd.ServiceIsEnabled(podman.TFTPService)
	if systemd.HasService(podman.ServerService) {
		if !hasTFTP {
			hasTFTP = serverExposesTFTP(systemd)
		}
		if err := systemd.StopService(podman.ServerService); err != nil {
			return utils.Errorf(err, L("cannot stop service"))
		}
		defer func() {
			err = systemd.StartService(podman.ServerService)
		}()
	}
	if systemd.HasService(podman.DBService) {
		if err := systemd.StopService(podman.DBService); err != nil {
			return utils.Errorf(err, L("cannot stop service"))
		}
		defer func() {
			err = systemd.StartService(podman.DBService)
		}()
	}

	if newPgVersion > oldPgVersion {
		log.Info().Msgf(L("Initiating PostgreSQL upgrade from version %[1]d to %[2]d"), oldPgVersion, newPgVersion)

		targetPath := path.Join(pgsqlMountpoint, "..", "_data")
		upgradeVolumeMounts := []types.VolumeMount{
			{
				MountPath: "/migration/target",
				Name:      targetPath,
			},
			utils.EtcTLSTmpVolumeMount,
		}

		if err := utils.RunCmdStdMapping(zerolog.DebugLevel, "mv", targetPath, backupPath); err != nil {
			return utils.Errorf(err, L("cannot move %s"), targetPath)
		}

		if strings.HasPrefix(inspectedValues.ContainerInspectData.SuseManagerRelease, "5.0") {
			upgradeVolumeMounts = append(upgradeVolumeMounts, types.VolumeMount{
				MountPath: "/migration/source",
				Name:      path.Join(backupPath, "data"),
			})
		} else {
			upgradeVolumeMounts = append(upgradeVolumeMounts, types.VolumeMount{
				MountPath: "/migration/source",
				Name:      backupPath,
			})
		}

		if err := utils.RunCmdStdMapping(zerolog.DebugLevel, "mkdir", "-p", targetPath); err != nil {
			return utils.Errorf(err, L("cannot mkdir %s"), targetPath)
		}

		log.Warn().Msg(L("Data will be copied during this process. Please ensure sufficient disk space is available."))
		if err := RunPgsqlVersionUpgrade(authFile, image, upgradeImage, upgradeVolumeMounts); err != nil {
			return utils.Errorf(err, L("cannot run PostgreSQL version upgrade script"))
		}
	} else if newPgVersion == oldPgVersion {
		log.Info().Msg(L("Upgrading without changing PostgreSQL version"))
	} else {
		return fmt.Errorf(
			L("trying to downgrade PostgreSQL from %[1]d to %[2]d"),
			oldPgVersion, newPgVersion,
		)
	}

	if inspectedValues.DBHost == "localhost" ||
		inspectedValues.ReportDBHost == "localhost" {
		log.Info().Msgf(L("Configuring split PostgreSQL container"))

		if err := PrepareSSLCertificates(preparedServerImage, &adm_utils.InstallSSLFlags{}, env.TZ, fqdn); err != nil {
			return err
		}
	}

	if err := configureDBContainer(
		preparedServerImage, preparedPgsqlImage, systemd, *env.DB, env.TZ); err != nil {
		return utils.Errorf(err, L("cannot configure db container"))
	}

	if err := pgsql.Upgrade(preparedPgsqlImage, systemd, env.TZ); err != nil {
		return err
	}

	if err := podman.CleanSystemdConfFile(podman.ServerService); err != nil {
		return err
	}

	if err := podman.GenerateSystemdConfFile(podman.ServerService, podman.GeneratedConf,
		"Environment=UYUNI_IMAGE="+preparedServerImage, true,
	); err != nil {
		return err
	}

	if err := systemd.ReloadDaemon(false); err != nil {
		return err
	}

	if err := UpdateServerSystemdService(); err != nil {
		return err
	}

	if err := systemd.ReloadDaemon(false); err != nil {
		return err
	}

	log.Info().Msg(L("Waiting for server to start. This include service setup operations and can take a very long time."))
	log.Info().Msg(L("Use `journalctl -f -u uyuni-server` for tracking progress"))
	cnx := shared.NewConnection("podman", podman.ServerContainerName, "")
	startAttempt := time.Now()
	if err := systemd.StartService(podman.ServerService); err != nil {
		return utils.Error(err, L("cannot start service"))
	}

	if err := cnx.WaitForHealthcheck(startAttempt); err != nil {
		podman.ShowServiceLogs(podman.ServerService, startAttempt)
		return utils.Error(err, L("server container failed to start"))
	}

	return errors.Join(
		coco.Upgrade(systemd, authFile, cocoFlags, image),
		hub.Upgrade(systemd, authFile, image, hubXmlrpcFlags),
		saline.Upgrade(systemd, authFile, image, salineFlags, env.TZ),
		tftp.Upgrade(systemd, authFile, image, tftpdFlags, fqdn, hasTFTP),
		systemd.ReloadDaemon(false),
	)
}

var isValidFQDN = utils.IsValidFQDN

// getUpgradeFQDN returns the FQDN read from the existing installation (rhn.conf) after checking it is valid.
func getUpgradeFQDN(inspectedValues *utils.InspectData) (string, error) {
	fqdn := inspectedValues.Fqdn
	if err := isValidFQDN(fqdn); err != nil {
		return "", err
	}
	return fqdn, nil
}

func serverExposesTFTP(systemd podman.Systemd) bool {
	def, err := systemd.GetServiceDefinition(podman.ServerService)
	if err != nil {
		log.Error().Err(err).Msg(L("Failed to read server service definition to look for TFTP port"))
		return false
	}
	return strings.Contains(def, "-p 69:69/udp")
}

func WaitForSystemStart(
	systemd podman.Systemd,
	cnx *shared.Connection,
) error {
	log.Info().Msg(L("Waiting for the server to start…"))
	startAttempt := time.Now()
	if err := systemd.EnableServiceAtBoot(podman.ServerService); err != nil {
		return utils.Error(err, L("cannot enable service"))
	}
	if err := systemd.StartService(podman.ServerService); err != nil {
		return utils.Error(err, L("cannot start service"))
	}

	if err := cnx.WaitForHealthcheck(startAttempt); err != nil {
		podman.ShowServiceLogs(podman.ServerService, startAttempt)
		return utils.Error(err, L("server container failed to start"))
	}
	return nil
}

var runCmdOutput = utils.RunCmdOutput

func hasDebugPorts(definition []byte) bool {
	return regexp.MustCompile(`-p 8003:8003`).Match(definition)
}

func getMirrorPath(definition []byte) string {
	mirrorPath := ""
	finder := regexp.MustCompile(`-v +([^:]+):/mirror[[:space:]]`)
	submatches := finder.FindStringSubmatch(string(definition))
	if len(submatches) == 2 {
		mirrorPath = submatches[1]
	}
	return mirrorPath
}

// UpdateServerSystemdService refreshes the server systemd service file.
func UpdateServerSystemdService() error {
	out, err := runCmdOutput(zerolog.DebugLevel, "systemctl", "cat", podman.ServerService)
	if err != nil {
		return utils.Errorf(err, "failed to get %s systemd service definition", podman.ServerService)
	}

	return GenerateServerSystemdService(getMirrorPath(out), hasDebugPorts(out))
}

// RunSplitContainerSettings migrate to separate postgres container.
func RunSplitContainerSettings(serverImage string, dbHost string, reportDBHost string) error {
	data := templates.SplitContainerSettingsScriptTemplateData{
		DBHost:       dbHost,
		ReportDBHost: reportDBHost,
	}

	scriptBuilder := new(strings.Builder)
	if err := data.Render(scriptBuilder); err != nil {
		return utils.Error(err, L("failed to generate postgresql migration script"))
	}

	podmanArgs := []string{
		"--security-opt", "label=disable",
	}
	return podman.RunContainer("uyuni-db-migrate", serverImage, utils.DatabaseMigrationVolumeMounts, podmanArgs,
		[]string{"bash", "-e", "-c", scriptBuilder.String()})
}

// CallCloudGuestRegistryAuth calls cloudguestregistryauth if it is available.
func CallCloudGuestRegistryAuth() error {
	cloudguestregistryauth := "cloudguestregistryauth"

	path, err := exec.LookPath(cloudguestregistryauth)
	if err == nil {
		if err := utils.RunCmdStdMapping(zerolog.DebugLevel, path); err != nil && isPAYG() {
			// Not being registered against the cloud registry is  not an error on BYOS.
			return err
		} else if err != nil {
			log.Info().Msg(L("The above error is only relevant if using a public cloud provider registry"))
		}
	}
	// silently ignore error if it is missing
	return nil
}

func isPAYG() bool {
	flavorCheckPath := "/usr/bin/instance-flavor-check"
	if utils.FileExists(flavorCheckPath) {
		out, _ := utils.RunCmdOutput(zerolog.DebugLevel, flavorCheckPath)
		return strings.TrimSpace(string(out)) == "PAYG"
	}
	return false
}

// GetMountPoint return folder where a given volume is mounted.
func GetMountPoint(volumeName string) (string, error) {
	args := []string{"volume", "inspect", "--format", "{{.Mountpoint}}", volumeName}
	mountPoint, err := utils.RunCmdOutput(zerolog.DebugLevel, "podman", args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(mountPoint), "\n"), nil
}

// GetSSHAuthSocket returns the SSH_AUTH_SOCK environment variable value.
func GetSSHAuthSocket() string {
	path := os.Getenv("SSH_AUTH_SOCK")
	if len(path) == 0 {
		log.Fatal().Msg(L("SSH_AUTH_SOCK is not defined, start an SSH agent and try again"))
	}
	return path
}

// GetSSHPaths returns the user SSH config and known_hosts paths.
func GetSSHPaths() (string, string) {
	// Find ssh config to mount it in the container
	homedir, err := os.UserHomeDir()
	if err != nil {
		log.Fatal().Msg(L("Failed to find home directory to look for SSH config"))
	}
	sshConfigPath := filepath.Join(homedir, ".ssh", "config")
	sshKnownhostsPath := filepath.Join(homedir, ".ssh", "known_hosts")

	if !utils.FileExists(sshConfigPath) {
		sshConfigPath = ""
	}

	if !utils.FileExists(sshKnownhostsPath) {
		sshKnownhostsPath = ""
	}

	return sshConfigPath, sshKnownhostsPath
}

func prepareHost(
	preparedServerImage string,
	preparedPgsqlImage string,
) (*utils.InspectData, error) {
	inspectedValues, err := podman.Inspect(preparedServerImage, preparedPgsqlImage)
	if err != nil {
		return nil, utils.Errorf(err, L("cannot inspect podman values"))
	}

	return inspectedValues, adm_utils.SanityCheck(inspectedValues)
}

// createDBSecrets creates the database secrets from the inspected values when missing.
func createDBSecrets(inspectedValues *utils.InspectData) error {
	if err := podman.CreateCredentialsSecretsIfMissing(
		podman.DBUserSecret, inspectedValues.DBUser,
		podman.DBPassSecret, inspectedValues.DBPassword,
	); err != nil {
		return err
	}
	return podman.CreateCredentialsSecretsIfMissing(
		podman.ReportDBUserSecret, inspectedValues.ReportDBUser,
		podman.ReportDBPassSecret, inspectedValues.ReportDBPassword,
	)
}

// getDBHost returns the database host, db for a native installation running it on localhost.
func getDBHost(inspectedValues *utils.InspectData) string {
	if host := inspectedValues.DBHost; host != "" && host != "localhost" {
		return host
	}
	return "db"
}

func configureDBContainer(
	serverImage string,
	pgsqlImage string,
	systemd podman.Systemd,
	db types.DBFlags,
	tz string,
) error {
	if err := RunSplitContainerSettings(serverImage, "db", "reportdb"); err != nil {
		return utils.Errorf(err, L("PostgreSQL migration failure"))
	}

	if db.IsLocal() {
		if !podman.HasSecret(podman.DBAdminUserSecret) && !podman.HasSecret(podman.DBAdminPassSecret) {
			// The admin password is not needed for external databases
			if err := podman.CreateCredentialsSecrets(
				podman.DBAdminUserSecret, podman.DBRuntimeUser,
				podman.DBAdminPassSecret, utils.GetRandomBase64(30),
			); err != nil {
				return err
			}
		} else {
			log.Info().Msgf(
				L("Secrets %[1]s and %[2]s, already exists"), podman.DBAdminUserSecret, podman.DBAdminPassSecret)
		}

		// Run the DB container setup if the user doesn't set a custom host name for it.
		if err := pgsql.SetupPgsql(systemd, pgsqlImage, tz); err != nil {
			return err
		}
	} else {
		log.Info().Msgf(
			L("Skipped database container setup to use external database %s"),
			db.Host,
		)
	}
	return nil
}
