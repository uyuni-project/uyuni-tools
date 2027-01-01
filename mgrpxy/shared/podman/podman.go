// SPDX-FileCopyrightText: 2027 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package podman

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/uyuni-project/uyuni-tools/mgrpxy/shared/templates"
	"github.com/uyuni-project/uyuni-tools/mgrpxy/shared/utils"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
	"github.com/uyuni-project/uyuni-tools/shared/podman"
	"github.com/uyuni-project/uyuni-tools/shared/types"
	shared_utils "github.com/uyuni-project/uyuni-tools/shared/utils"
	"gopkg.in/yaml.v2"
)

const (
	SystemIDEvent         = "suse/systemid/generate"
	SystemIDEventResponse = "suse/systemid/generated"
	SystemIDSecret        = "uyuni-proxy-systemid"
	defaultApacheConf     = "/etc/uyuni/proxy/apache.conf"
	defaultSquidConf      = "/etc/uyuni/proxy/squid.conf"
	defaultSSHConf        = "/etc/uyuni/proxy/ssh.conf"
	defaultSaltBrokerConf = "/etc/uyuni/proxy/salt-broker.conf"
	ServiceHTTPd          = "uyuni-proxy-httpd"
	ServiceSSH            = "uyuni-proxy-ssh"
	ServiceSquid          = "uyuni-proxy-squid"
	ServiceSaltBroker     = "uyuni-proxy-salt-broker"
	ServiceTFTFd          = "uyuni-proxy-tftpd"
)

var contextRunner = shared_utils.NewRunnerWithContext
var newRunner = shared_utils.NewRunner
var systemdGenerator func(shared_utils.Template, string, string, string) error = generateSystemdFile
var createSecret = podman.CreateSecret

// PodmanProxyFlags are the flags used by podman proxy install and upgrade command.
type PodmanProxyFlags struct {
	utils.ProxyImageFlags `mapstructure:",squash"`
	Podman                podman.PodmanFlags
	SkipSystemIDRefresh   bool
}

// AddSystemIDFlag adds the system ID option shared by install and upgrade.
func AddSystemIDFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("skip-system-id-refresh", false,
		L("Use the system ID from httpd.yaml instead of requesting one through Salt"))
}

// ReadSystemIDFlag reads the nested key created from the hyphenated flag.
func (flags *PodmanProxyFlags) ReadSystemIDFlag(v *viper.Viper) {
	flags.SkipSystemIDRefresh = v.GetBool("skip.system.id.refresh")
}

// GenerateSystemdService generates all the systemd files required by proxy.
func GenerateSystemdService(
	systemd podman.Systemd,
	httpdImage string,
	saltBrokerImage string,
	squidImage string,
	sshImage string,
	tftpdImage string,
	flags *PodmanProxyFlags,
	ipv6Enabled bool,
	httpProxyConfig string,
) error {
	ports := shared_utils.GetProxyPorts()

	// Pod
	dataPod := templates.PodTemplateData{
		Ports:         ports,
		HTTPProxyFile: httpProxyConfig,
		Network:       podman.UyuniNetwork,
		IPV6Enabled:   ipv6Enabled,
	}
	podEnv := fmt.Sprintf(`Environment="PODMAN_EXTRA_ARGS=%s"`, strings.Join(flags.Podman.Args, " "))
	if err := systemdGenerator(dataPod, "pod", "", podEnv); err != nil {
		return err
	}

	// Httpd
	{
		dataHttpd := templates.HttpdTemplateData{
			Volumes:       shared_utils.ProxyHttpdVolumes,
			HTTPProxyFile: httpProxyConfig,
		}
		// A stale secret would override httpd.yaml even if the Salt lookup was skipped.
		if !flags.SkipSystemIDRefresh && podman.HasSecret(SystemIDSecret) {
			dataHttpd.SystemIDSecret = SystemIDSecret
		}
		if podman.HasSecret(podman.CASecret) {
			dataHttpd.CaSecret = podman.CASecret
		}
		if podman.HasSecret(podman.ProxySSLCertSecret) {
			dataHttpd.CertSecret = podman.ProxySSLCertSecret
		}
		if podman.HasSecret(podman.ProxySSLKeySecret) {
			dataHttpd.KeySecret = podman.ProxySSLKeySecret
		}

		additionHttpdTuningSettings := ""
		additionHTTPConfPath, err := getPathOrDefault(flags.Tuning.Httpd, defaultApacheConf)
		if err != nil {
			return err
		}

		if additionHTTPConfPath != "" {
			additionHttpdTuningSettings = fmt.Sprintf(
				`Environment=HTTPD_EXTRA_CONF=-v%s:/etc/apache2/conf.d/zz_apache_tuning.conf:ro`,
				additionHTTPConfPath,
			)
		}
		if err := systemdGenerator(dataHttpd, "httpd", httpdImage, additionHttpdTuningSettings); err != nil {
			return err
		}
	}
	// Salt broker
	{
		dataSaltBroker := templates.SaltBrokerTemplateData{
			HTTPProxyFile: httpProxyConfig,
		}
		additionSaltBrokerTuningSettings := ""
		additionSaltBrokerConfPath, err := getPathOrDefault(flags.Tuning.Salt, defaultSaltBrokerConf)
		if err != nil {
			return err
		}
		if additionSaltBrokerConfPath != "" {
			additionSaltBrokerTuningSettings = fmt.Sprintf(
				`Environment=SALT_BROKER_EXTRA_CONF=-v%s:/etc/salt/broker.d/50-tuning.conf:ro`,
				additionSaltBrokerConfPath,
			)
		}
		if err := systemdGenerator(dataSaltBroker, "salt-broker", saltBrokerImage,
			additionSaltBrokerTuningSettings,
		); err != nil {
			return err
		}
	}
	// Squid
	{
		dataSquid := templates.SquidTemplateData{
			Volumes:       shared_utils.ProxySquidVolumes,
			HTTPProxyFile: httpProxyConfig,
		}
		additionSquidTuningSettings := ""
		additionSquidConfPath, err := getPathOrDefault(flags.Tuning.Squid, defaultSquidConf)
		if err != nil {
			return err
		}
		if additionSquidConfPath != "" {
			additionSquidTuningSettings = fmt.Sprintf(
				`Environment=SQUID_EXTRA_CONF=-v%s:/etc/squid/conf.d/squid_tuning.conf:ro`,
				additionSquidConfPath,
			)
		}
		if err := systemdGenerator(dataSquid, "squid", squidImage, additionSquidTuningSettings); err != nil {
			return err
		}
	}
	// SSH
	{
		dataSSH := templates.SSHTemplateData{
			HTTPProxyFile: httpProxyConfig,
		}
		additionSSHTuningSettings := ""
		additionSSHConfPath, err := getPathOrDefault(flags.Tuning.SSH, defaultSSHConf)
		if err != nil {
			return err
		}
		if additionSSHConfPath != "" {
			additionSSHTuningSettings = fmt.Sprintf(
				`Environment=SSH_EXTRA_CONF=-v%s:/etc/ssh/sshd_config.d/10-tuning.conf:ro`,
				additionSSHConfPath,
			)
		}
		if err := systemdGenerator(dataSSH, "ssh", sshImage, additionSSHTuningSettings); err != nil {
			return err
		}
	}
	// Tftpd
	{
		dataTftpd := templates.TFTPDTemplateData{
			Volumes:       shared_utils.ProxyTftpdVolumes,
			HTTPProxyFile: httpProxyConfig,
		}
		if podman.HasSecret(podman.CASecret) {
			dataTftpd.CaSecret = podman.CASecret
		}
		if err := systemdGenerator(dataTftpd, "tftpd", tftpdImage, ""); err != nil {
			return err
		}
	}
	return systemd.ReloadDaemon(false)
}

func getPathOrDefault(flag string, defaultPath string) (string, error) {
	result := ""
	if flag != "" {
		var err error
		result, err = filepath.Abs(flag)
		if err != nil {
			return "", err
		}
	} else if shared_utils.FileExists(defaultPath) {
		result = defaultPath
	}

	return result, nil
}

func generateSystemdFile(template shared_utils.Template, service string, image string, config string) error {
	name := fmt.Sprintf("uyuni-proxy-%s.service", service)

	const systemdPath = "/etc/systemd/system"
	path := path.Join(systemdPath, name)
	if err := shared_utils.WriteTemplateToFile(template, path, 0644, true); err != nil {
		return shared_utils.Errorf(err, L("failed to generate systemd file '%s'"), path)
	}

	if image != "" {
		configBody := fmt.Sprintf("Environment=UYUNI_IMAGE=%s", image)
		if err := podman.GenerateSystemdConfFile(
			"uyuni-proxy-"+service, podman.GeneratedConf, configBody, true,
		); err != nil {
			return shared_utils.Errorf(err, L("cannot generate systemd conf file"))
		}
	}

	if config != "" {
		if err := podman.GenerateSystemdConfFile("uyuni-proxy-"+service, podman.CustomConf, config, false); err != nil {
			return shared_utils.Errorf(err, L("cannot generate systemd conf user configuration file"))
		}
	}
	return nil
}

// GetHTTPProxyConfig returns the HTTP proxy configuration file to mount in containers if any.
func GetHTTPProxyConfig() string {
	const httpProxyConfigPath = "/etc/sysconfig/proxy"

	// Only SUSE distros seem to have such a file for HTTP proxy settings
	if shared_utils.FileExists(httpProxyConfigPath) {
		return httpProxyConfigPath
	}
	return ""
}

// GetContainerImage returns a proxy image URL.
func GetContainerImage(authFile string, flags *utils.ProxyImageFlags, name string) (string, error) {
	image := flags.GetContainerImage(name)

	preparedImage, err := podman.PrepareImage(authFile, image, flags.PullPolicy, true)
	if err != nil {
		return "", err
	}

	return preparedImage, nil
}

// UnpackConfig uncompress the config.tar.gz containing proxy configuration.
func UnpackConfig(configPath string) error {
	// Create dir if it doesn't exist & check perms
	if err := os.MkdirAll(proxyConfigDir, 0755); err != nil {
		return err
	}

	if err := os.Chmod(proxyConfigDir, 0755); err != nil {
		return err
	}

	if err := checkPermissions(proxyConfigDir, 0005|0050|0500); err != nil {
		return err
	}

	// Extract the tarball, if provided
	if configPath != "" {
		log.Info().Msgf(L("Setting up proxy with configuration %s"), configPath)
		if err := extractConfig(configPath, proxyConfigDir); err != nil {
			return shared_utils.Errorf(err, L("failed to extract proxy config from %s file"), configPath)
		}
	} else {
		log.Info().Msg(L("No tarball provided. Will check existing configuration files."))
	}

	return validateInstallYamlFiles(proxyConfigDir)
}

// maxConfigFileSize is the maximum size of a file in the configuration archive (10MB).
const maxConfigFileSize = 10 * 1024 * 1024

// extractConfig verifies the content of the configuration tarball and extracts it to dstPath.
func extractConfig(tarballPath string, dstPath string) error {
	if err := verifyConfigArchive(tarballPath); err != nil {
		return err
	}

	_, err := newRunner("tar", "--extract", "--no-same-owner", "--file", tarballPath, "--directory", dstPath).
		Log(zerolog.DebugLevel).Exec()
	return err
}

// verifyConfigArchive checks that the gzip-compressed tarball only contains directories and plain text files.
//
// Symbolic and hard links, devices, FIFOs, binary files and entries escaping the extraction directory are refused.
func verifyConfigArchive(tarballPath string) error {
	file, err := os.Open(tarballPath)
	if err != nil {
		return err
	}
	defer file.Close()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return shared_utils.Errorf(err, L("failed to read %s as a gzip archive"), tarballPath)
	}
	defer gzipReader.Close()

	tarReader := tar.NewReader(gzipReader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return shared_utils.Errorf(err, L("failed to read the content of %s"), tarballPath)
		}

		if err := checkEntryName(header.Name); err != nil {
			return err
		}

		switch header.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
			if err := checkPlainText(header.Name, tarReader); err != nil {
				return err
			}
		default:
			return fmt.Errorf(L("unexpected entry %s in the archive: only plain text files are allowed"), header.Name)
		}
	}
}

// checkEntryName ensures an archive entry name is relative and doesn't escape the extraction directory.
func checkEntryName(name string) error {
	if strings.HasPrefix(name, "/") {
		return fmt.Errorf(L("unexpected absolute path %s in the archive"), name)
	}
	if slices.Contains(strings.Split(name, "/"), "..") {
		return fmt.Errorf(L("unexpected path %s in the archive"), name)
	}
	return nil
}

// checkPlainText ensures the reader content is valid UTF-8 text without NUL bytes.
func checkPlainText(name string, reader io.Reader) error {
	content, err := io.ReadAll(io.LimitReader(reader, maxConfigFileSize+1))
	if err != nil {
		return shared_utils.Errorf(err, L("failed to read %s from the archive"), name)
	}
	if len(content) > maxConfigFileSize {
		return fmt.Errorf(L("file %s in the archive is too big"), name)
	}
	if bytes.IndexByte(content, 0) >= 0 || !utf8.Valid(content) {
		return fmt.Errorf(L("file %s in the archive is not a plain text file"), name)
	}
	return nil
}

// checkPermissions checks if a directory or file has a required permissions.
func checkPermissions(path string, requiredMode os.FileMode) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode()&requiredMode != requiredMode {
		if info.IsDir() {
			return fmt.Errorf(L("%s directory has no required permissions. Check your umask settings"), path)
		}
		return fmt.Errorf(L("%s file has no required permissions. Check your umask settings"), path)
	}
	return nil
}

// validateYamlFiles validates if the required configuration files.
func validateInstallYamlFiles(dir string) error {
	yamlFiles := []string{"httpd.yaml", "ssh.yaml", "config.yaml"}

	for _, file := range yamlFiles {
		filePath := path.Join(dir, file)
		_, err := os.Stat(filePath)
		if err != nil {
			return fmt.Errorf(L("missing required configuration file: %s"), filePath)
		}
		if file == "config.yaml" {
			if err := os.Chmod(filePath, 0644); err != nil {
				return err
			}

			if err := checkPermissions(filePath, 0004|0040|0400); err != nil {
				return err
			}
		}
	}
	return nil
}

// Upgrade will upgrade the proxy podman deploy.
func Upgrade(
	systemd podman.Systemd, _ *types.GlobalFlags, flags *PodmanProxyFlags,
	_ *cobra.Command, _ []string,
) error {
	if _, err := exec.LookPath("podman"); err != nil {
		return errors.New(L("install podman before running this command"))
	}
	if err := systemd.StopService(podman.ProxyService); err != nil {
		return err
	}

	if err := ExtractSecrets(); err != nil {
		return err
	}

	hostData, err := podman.InspectHost()
	if err != nil {
		return err
	}

	// On hosts without Salt, upgrades normally keep the existing secret.
	if hostData.HasSaltMinion || flags.SkipSystemIDRefresh {
		SetupSystemID(hostData, flags)
	}

	authFile, cleaner, err := podman.PodmanLogin(hostData, flags.Registry, flags.SCC)
	if err != nil {
		return err
	}
	defer cleaner()

	httpdImage, err := GetContainerImage(authFile, &flags.ProxyImageFlags, "httpd")
	if err != nil {
		log.Warn().Msgf(L("cannot find httpd image: it will no be upgraded"))
	}
	saltBrokerImage, err := GetContainerImage(authFile, &flags.ProxyImageFlags, "salt-broker")
	if err != nil {
		log.Warn().Msgf(L("cannot find salt-broker image: it will no be upgraded"))
	}
	squidImage, err := GetContainerImage(authFile, &flags.ProxyImageFlags, "squid")
	if err != nil {
		log.Warn().Msgf(L("cannot find squid image: it will no be upgraded"))
	}
	sshImage, err := GetContainerImage(authFile, &flags.ProxyImageFlags, "ssh")
	if err != nil {
		log.Warn().Msgf(L("cannot find ssh image: it will no be upgraded"))
	}
	tftpdImage, err := GetContainerImage(authFile, &flags.ProxyImageFlags, "tftpd")
	if err != nil {
		log.Warn().Msgf(L("cannot find tftpd image: it will no be upgraded"))
	}

	ipv6Enabled := podman.HasIpv6Enabled(podman.UyuniNetwork)

	log.Info().Msg(L("Generating systemd services"))
	httpProxyConfig := GetHTTPProxyConfig()

	// Setup the systemd service configuration options
	err = GenerateSystemdService(systemd, httpdImage, saltBrokerImage, squidImage, sshImage, tftpdImage, flags,
		ipv6Enabled, httpProxyConfig)
	if err != nil {
		return err
	}

	return StartPod(systemd)
}

// Start the proxy services.
func StartPod(systemd podman.Systemd) error {
	ret := systemd.IsServiceRunning(podman.ProxyService)
	if ret {
		return systemd.RestartService(podman.ProxyService)
	}
	if err := systemd.EnableService(podman.ProxyService); err != nil {
		return err
	}
	return systemd.StartService(podman.ProxyService)
}

func getSystemIDEvent() ([]byte, error) {
	// Start the event listener in the background
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	eventListenerCmd := contextRunner(
		ctx,
		"venv-salt-call",
		"state.event",
		"tagmatch="+SystemIDEventResponse,
		"count=1",
		"--out=quiet",
	)
	var out bytes.Buffer

	log.Debug().Msg("Starting event listener")
	if err := eventListenerCmd.Std(&out).Start(); err != nil {
		return nil, err
	}

	// Allow event listener to start
	time.Sleep(time.Second)

	// Trigger the even
	fireEventCmd := newRunner(
		"venv-salt-call",
		"event.send",
		SystemIDEvent,
	)
	log.Debug().Msg("Asking for up to date systemid")
	if _, err := fireEventCmd.Exec(); err != nil {
		return nil, err
	}

	// Wait for the event listener to finish, we are waiting for one event at most 10s
	err := eventListenerCmd.Wait()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return out.Bytes(), nil
}

func parseSystemIDEvent(event []byte) (string, error) {
	found := bytes.HasPrefix(event, []byte(SystemIDEventResponse))
	if !found {
		return "", errors.New(L("Not a system id event"))
	}
	jsonData := map[string]string{}
	err := json.Unmarshal(event[len(SystemIDEventResponse):], &jsonData)
	if err != nil {
		return "", err
	}
	data, ok := jsonData["data"]
	if !ok {
		return "", errors.New(L("System id not found in returned event"))
	}
	return data, nil
}

// SetupSystemID removes the old system ID and refreshes it through Salt when requested.
func SetupSystemID(host *podman.HostInspectData, flags *PodmanProxyFlags) {
	podman.DeleteSecret(SystemIDSecret, false)
	if flags.SkipSystemIDRefresh || !host.HasSaltMinion {
		return
	}
	if err := GetSystemID(); err != nil {
		log.Warn().Err(err).Msg(L("Unable to fetch up to date systemid, using one from the provided configuration file"))
	}
}

func GetSystemID() error {
	event, err := getSystemIDEvent()
	if err != nil {
		return err
	}

	systemid, err := parseSystemIDEvent(event)
	if err != nil {
		return err
	}
	log.Trace().Msgf("SystemID: %s", systemid)

	return createSecret(SystemIDSecret, systemid)
}

var proxyConfigDir = "/etc/uyuni/proxy"

// ExtractSecrets extracts certificates from YAML files and creates podman secrets.
func ExtractSecrets() error {
	if err := extractCASecret(path.Join(proxyConfigDir, "config.yaml")); err != nil {
		return err
	}
	return extractHttpdSecrets(path.Join(proxyConfigDir, "httpd.yaml"))
}

func extractCASecret(configPath string) error {
	config, err := loadYaml(configPath)
	if err != nil || config == nil {
		return err
	}

	updated, err := extractKeyToSecret(config, "ca_crt", podman.CASecret)
	if err != nil {
		return err
	}

	if updated {
		return saveYaml(configPath, config)
	}
	return nil
}

func extractHttpdSecrets(httpdPath string) error {
	config, err := loadYaml(httpdPath)
	if err != nil || config == nil {
		return err
	}

	httpd, ok := config["httpd"]
	if !ok {
		return nil
	}

	httpdMap := ensureStringMap(httpd)
	if httpdMap == nil {
		return nil
	}
	config["httpd"] = httpdMap

	updated1, err := extractKeyToSecret(httpdMap, "server_crt", podman.ProxySSLCertSecret)
	if err != nil {
		return err
	}
	updated2, err := extractKeyToSecret(httpdMap, "server_key", podman.ProxySSLKeySecret)
	if err != nil {
		return err
	}

	if updated1 || updated2 {
		return saveYaml(httpdPath, config)
	}
	return nil
}

func loadYaml(filePath string) (map[string]interface{}, error) {
	if !shared_utils.FileExists(filePath) {
		return nil, nil
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, shared_utils.Errorf(err, L("failed to read %s"), filePath)
	}
	var config map[string]interface{}
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, shared_utils.Errorf(err, L("failed to unmarshal %s"), filePath)
	}
	return config, nil
}

func saveYaml(filePath string, config map[string]interface{}) error {
	newData, err := yaml.Marshal(config)
	if err != nil {
		return shared_utils.Errorf(err, L("failed to marshal %s"), filePath)
	}
	if err := os.WriteFile(filePath, newData, 0644); err != nil {
		return shared_utils.Errorf(err, L("failed to write %s"), filePath)
	}
	return nil
}

func extractKeyToSecret(m map[string]interface{}, key string, secretName string) (bool, error) {
	if val, ok := m[key].(string); ok && val != "" {
		if err := createSecret(secretName, val); err != nil {
			return false, shared_utils.Errorf(err, L("failed to create %s secret"), secretName)
		}
		delete(m, key)
		return true, nil
	}
	return false, nil
}

func ensureStringMap(data interface{}) map[string]interface{} {
	if m, ok := data.(map[string]interface{}); ok {
		return m
	} else if m, ok := data.(map[interface{}]interface{}); ok {
		res := make(map[string]interface{})
		for k, v := range m {
			res[fmt.Sprintf("%v", k)] = v
		}
		return res
	}
	return nil
}
