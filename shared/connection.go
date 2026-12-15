// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package shared

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/pflag"
	"github.com/uyuni-project/uyuni-tools/shared/kubernetes"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
	"github.com/uyuni-project/uyuni-tools/shared/podman"
	"github.com/uyuni-project/uyuni-tools/shared/types"
	"github.com/uyuni-project/uyuni-tools/shared/utils"
)

var runner = utils.NewRunner

// SetRunner allows mocking the runner for tests.
func SetRunner(r func(command string, args ...string) types.Runner) {
	runner = r
}

// ResetRunner resets the runner to the default implementation.
func ResetRunner() {
	runner = utils.NewRunner
}

// Connection contains information about how to connect to the server.
type Connection struct {
	backend          string
	command          string
	podName          string
	kubernetesFilter string
	namespace        string
	container        string
	user             string
	systemd          podman.Systemd
}

// NewConnection creates a new connection object.
// The backend is either the command to use to connect to the container or the empty string.
//
// The empty strings means automatic detection of the backend where the uyuni container is running.
// container is the name of a container to look for when detecting the command.
// kubernetesFilter is a filter parameter to use to match a pod.
func NewConnection(backend string, container string, kubernetesFilter string) *Connection {
	return NewUserConnection(backend, container, kubernetesFilter, "")
}

// NewUserConnection creates a new connection object with a specific user to run commands as.
func NewUserConnection(backend string, container string, kubernetesFilter string, user string) *Connection {
	systemd := podman.NewSystemd()
	cnx := Connection{
		backend: backend, container: container, kubernetesFilter: kubernetesFilter, systemd: systemd, user: user,
	}

	return &cnx
}

// GetCommand validates or guesses the connection backend command.
func (c *Connection) GetCommand() (string, error) {
	var err error
	if c.command == "" {
		switch c.backend {
		case "podman":
			fallthrough
		case "podman-remote":
			fallthrough
		case "kubectl":
			if _, err = exec.LookPath(c.backend); err != nil {
				err = fmt.Errorf(L("backend command not found in PATH: %s"), c.backend)
			}
			c.command = c.backend
		case "host":
			c.command = "host"
		case "":
			hasPodman := false
			hasKubectl := false

			// Check kubectl with a timeout in case the configured cluster is not responding
			_, err = exec.LookPath("kubectl")
			if err == nil {
				hasKubectl = true
				if out, err := runner("kubectl", "--request-timeout=30s", "get", "deploy", c.kubernetesFilter,
					"-A", "-o=jsonpath={.items[*].metadata.name}",
				).Log(zerolog.DebugLevel).Spinner("").Exec(); err != nil {
					log.Info().Msg(L("kubectl not configured to connect to a cluster, ignoring"))
				} else if len(bytes.TrimSpace(out)) != 0 {
					c.command = "kubectl"
					return c.command, err
				}
			}

			// Search for other backends
			bins := []string{"podman", "podman-remote"}
			for _, bin := range bins {
				if _, err = exec.LookPath(bin); err == nil {
					hasPodman = true
					if _, checkErr := runner(bin, "inspect", c.container, "--format", "{{.Name}}").
						Spinner("").Exec(); checkErr == nil {
						c.command = bin
						break
					}
				}
			}
			if c.command == "" {
				// Check for uyuni-server.service or helm release
				if hasPodman && (c.systemd.HasService(podman.ServerService) || c.systemd.HasService(podman.ProxyService)) {
					c.command = "podman"
					return c.command, nil
				} else if hasKubectl {
					clusterInfos, err := kubernetes.CheckCluster()
					if err != nil {
						return c.command, err
					}
					kubeconfig := clusterInfos.GetKubeconfig()
					if kubernetes.HasHelmRelease("uyuni", kubeconfig) || kubernetes.HasHelmRelease("uyuni-proxy", kubeconfig) {
						c.command = "kubectl"
						return c.command, nil
					}
				}
			}
			if c.command == "" {
				err = errors.New(L("uyuni container is not accessible with one of podman, podman-remote or kubectl"))
			}
		default:
			err = fmt.Errorf(L("unsupported backend %s"), c.backend)
		}
	}
	return c.command, err
}

// GetNamespace finds the namespace of the running pod
// appName is the name of the application to look for, if not provided it will be guessed based on the filter.
// filters are additional filters to use to find the pod.
func (c *Connection) GetNamespace(appName string) (string, error) {
	// skip if namespace is already set
	if c.namespace != "" {
		return c.namespace, nil
	}

	command, cmdErr := c.GetCommand()
	if cmdErr != nil {
		return "", cmdErr
	}

	// skip if the command is not resolvable or does not target kubectl
	if command != "kubectl" {
		return c.namespace, nil
	}

	// if no appName is provided, we'll assume it based on its filter
	if appName == "" {
		switch c.kubernetesFilter {
		case kubernetes.ProxyFilter:
			appName = kubernetes.ProxyApp
		case kubernetes.ServerFilter:
			appName = kubernetes.ServerApp
		}

		if appName == "" {
			return "", errors.New(L("coundn't find app name"))
		}
	}

	// retrieving namespace from the first installed object we can find matching the filter.
	// This assumes that the server or proxy has been installed only in one namespace
	// with the current cluster credentials.
	out, err := runner("kubectl", "get", "all", "-A", c.kubernetesFilter, "-o",
		"jsonpath={.items[*].metadata.namespace}").Log(zerolog.DebugLevel).Spinner("").Exec()
	if err != nil {
		return "", utils.Errorf(err, L("failed to guest namespace"))
	}
	c.namespace = strings.TrimSpace(strings.Split(string(out), " ")[0])
	return c.namespace, nil
}

// GetPodName finds the name of the running pod.
func (c *Connection) GetPodName() (string, error) {
	var err error

	if c.podName == "" {
		command, cmdErr := c.GetCommand()
		if cmdErr != nil {
			return "", cmdErr
		}

		switch command {
		case "podman-remote":
			fallthrough
		case "podman":
			// Use an anchored filter: podman matches names as regular expressions,
			// so a plain "name=uyuni-server" also matches "uyuni-server-attestation-0".
			filter := "name=^" + regexp.QuoteMeta(c.container) + "$"
			if out, _ := runner(c.command, "ps", "-q", "-f", filter).
				Log(zerolog.DebugLevel).Spinner("").Exec(); len(bytes.TrimSpace(out)) == 0 {
				err = fmt.Errorf(L("container %s is not running on podman"), c.container)
			} else {
				log.Trace().Msgf("Found container ID '%s'", out)
				c.podName = c.container
			}
		case "kubectl":
			// We try the first item on purpose to make the command fail if not available
			if podName, _ := runner("kubectl", "get", "pod", c.kubernetesFilter, "-A",
				"-o=jsonpath={.items[0].metadata.name}").Log(zerolog.DebugLevel).Spinner("").Exec(); len(podName) == 0 {
				err = fmt.Errorf(L("container labeled %s is not running on kubectl"), c.kubernetesFilter)
			} else {
				c.podName = string(podName[:])
			}
		case "host":
			c.podName = "host"
		}
	}

	return c.podName, err
}

// Exec runs command inside the container within an sh shell.
func (c *Connection) Exec(command string, args ...string) ([]byte, error) {
	if c.podName == "" {
		if _, err := c.GetPodName(); c.podName == "" {
			commandStr := fmt.Sprintf("%s %s", command, strings.Join(args, " "))
			return nil, utils.Errorf(err, L("%s command not executed:"), commandStr)
		}
	}

	cmd, cmdErr := c.GetCommand()
	if cmdErr != nil {
		return nil, cmdErr
	}

	if cmd == "host" {
		if c.user != "" {
			fullCommand := quoteArgs(append([]string{command}, args...))
			return runner("su", "-", c.user, "-c", fullCommand).Log(zerolog.DebugLevel).Spinner("").Exec()
		}
		return runner(command, args...).Log(zerolog.DebugLevel).Spinner("").Exec()
	}

	cmdArgs := []string{"exec", c.podName}
	if cmd == "kubectl" {
		if _, err := c.GetNamespace(""); c.namespace == "" {
			return nil, utils.Errorf(err, L("failed to retrieve namespace "))
		}

		// The container name inside the pod differs from the podman one for the server.
		container := c.container
		if c.kubernetesFilter == kubernetes.ServerFilter {
			container = kubernetes.ServerApp
		} else if container == "" {
			container = "uyuni"
		}

		cmdArgs = append(cmdArgs, "-n", c.namespace, "-c", container, "--")
	}

	shellArgs := append([]string{command}, args...)
	if c.user != "" {
		fullCommand := quoteArgs(shellArgs)
		shellArgs = []string{"su", "-", c.user, "-c", fullCommand}
	}
	cmdArgs = append(cmdArgs, shellArgs...)

	return runner(cmd, cmdArgs...).Log(zerolog.DebugLevel).Spinner("").Exec()
}

func quoteArgs(args []string) string {
	quotedArgs := make([]string, len(args))
	for i, arg := range args {
		quotedArgs[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
	}
	return strings.Join(quotedArgs, " ")
}

// ExecScript runs the provided script inside the container.
func (c *Connection) ExecScript(script string) ([]byte, error) {
	tempFile, err := os.CreateTemp("", "uyuni-tools-script-*.sh")
	if err != nil {
		return nil, utils.Errorf(err, L("failed to create temporary file"))
	}
	defer os.Remove(tempFile.Name())

	if _, err = tempFile.WriteString(script); err != nil {
		return nil, utils.Errorf(err, L("failed to write script to temporary file"))
	}
	tempFile.Close()

	remotePath := fmt.Sprintf("/tmp/script-%d.sh", time.Now().UnixNano())

	// Copy locally created tempfile to container
	if err := c.Copy(tempFile.Name(), "server:"+remotePath, c.user, ""); err != nil {
		return nil, utils.Errorf(err, L("failed to copy script to container"))
	}

	defer func() {
		if _, err := c.Exec("rm", "-f", remotePath); err != nil {
			log.Debug().Err(err).Msgf("failed to remove %s", remotePath)
		}
	}()

	return c.Exec("bash", remotePath)
}

// These are variables to allow shortening them in the tests.
var (
	// containerAppearanceTimeout is how long to wait for a container that at least
	// got created by podman to start.
	containerAppearanceTimeout = 10 * time.Minute
	// containerNoEventTimeout is how long to wait when podman did not report any
	// create or start event at all: the service most likely failed before running
	// the container, so there is no point in waiting for the full timeout.
	containerNoEventTimeout = 1 * time.Minute
	healthcheckPollInterval = 2 * time.Second
	// healthcheckProgressInterval is how often a progress message is logged while
	// waiting for a container that is still starting.
	healthcheckProgressInterval = 1 * time.Minute
	// healthyMessageMinWait is the minimum wait after which the final "healthy"
	// message is logged. Shorter waits are not worth a message.
	healthyMessageMinWait = 10 * time.Second
)

// WaitForContainer waits for the container to be running.
//
// startAttempt is the time at which the container start was requested. It must be
// captured just before systemd.StartService()/RestartService() or the podman run
// command, and is used to detect failed or repeated starts through podman events.
// The kubectl backend keeps its previous exec-based polling.
func (c *Connection) WaitForContainer(startAttempt time.Time) error {
	cmd, err := c.GetCommand()
	if err != nil {
		return err
	}

	switch cmd {
	case "host":
		return nil
	case "kubectl":
		return c.waitForContainerExec(cmd)
	}

	if startAttempt.IsZero() {
		startAttempt = time.Now()
	}
	appearanceDeadline := startAttempt.Add(containerAppearanceTimeout)
	noEventDeadline := startAttempt.Add(containerNoEventTimeout)

	for {
		now := time.Now()

		events, err := podman.GetContainerEvents(cmd, c.container, startAttempt)
		if err != nil {
			return utils.Errorf(err, L("cannot read the startup events of container %s"), c.container)
		}
		start, err := podman.AnalyzeContainerEvents(events)
		if err != nil {
			return utils.Errorf(err, L("container %s failed during startup"), c.container)
		}

		status, statusErr := podman.GetContainerStatus(cmd, c.container)
		if statusErr == nil && status.Running {
			return nil
		}
		if statusErr == nil && status.State != "created" {
			return fmt.Errorf(L("container %[1]s is not running (state: %[2]s, exit code: %[3]d)"),
				c.container, status.State, status.ExitCode)
		}

		// Without any create or start event podman never got to run the container:
		// the service failed, don't wait for the full appearance timeout.
		if statusErr != nil && !start.Created && !start.Started && now.After(noEventDeadline) {
			return utils.Errorf(statusErr,
				L("container %[1]s did not appear within %[2]s, "+
					"the service probably failed to start it; check `journalctl -u %[3]s`"),
				c.container, containerNoEventTimeout, c.container)
		}

		if now.After(appearanceDeadline) {
			if statusErr != nil {
				return utils.Errorf(statusErr, L("container %[1]s did not appear within %[2]s"),
					c.container, containerAppearanceTimeout)
			}
			return fmt.Errorf(L("container %[1]s did not start within %[2]s"),
				c.container, containerAppearanceTimeout)
		}
		time.Sleep(healthcheckPollInterval)
	}
}

func (c *Connection) waitForContainerExec(cmd string) error {
	for i := 0; i < 10; i++ {
		podName, err := c.GetPodName()
		if err != nil {
			log.Debug().Err(err)
			time.Sleep(1 * time.Second)
			continue
		}

		if _, err := runner(cmd, "exec", podName, "--", "true").Spinner("").Exec(); err == nil {
			return nil
		}
		time.Sleep(1 * time.Second)
	}
	return errors.New(L("container didn't start within 10s."))
}

// WaitForHealthcheck waits for the container healthcheck to succeed.
// The container must have a healthcheck configured.
//
// A container with a startup healthcheck (podman --health-startup-cmd, e.g.
// startup-check.sh on the Uyuni server) is waited for until the startup
// healthcheck passes, even if that takes longer than the regular healthcheck
// timeout: podman keeps the health state on "starting" and does not bound the
// startup phase when the startup healthcheck is configured without
// --health-startup-retries.
//
// startAttempt is the time at which the container start was requested. It must be
// captured just before systemd.StartService() or the podman run command, and is used
// to select the podman events belonging to this start attempt.
func (c *Connection) WaitForHealthcheck(startAttempt time.Time) error {
	cmd, err := c.GetCommand()
	if err != nil {
		return err
	}

	switch cmd {
	case "host":
		return nil
	case "kubectl":
		return errors.New(L("waiting for a healthcheck is not supported on the Kubernetes backend"))
	}

	if err := c.WaitForContainer(startAttempt); err != nil {
		return err
	}

	if startAttempt.IsZero() {
		startAttempt = time.Now()
	}

	var firstStart time.Time
	var lastHealth podman.HealthState
	waitStart := time.Now()
	lastProgress := waitStart
	// lastStatus is the last status successfully read: it explains the failure when
	// the container disappears, for instance stopped by --health-on-failure=stop.
	var lastStatus *podman.ContainerStatus

	for {
		now := time.Now()

		events, err := podman.GetContainerEvents(cmd, c.container, startAttempt)
		if err != nil {
			return utils.Errorf(err, L("cannot read the startup events of container %s"), c.container)
		}
		start, err := podman.AnalyzeContainerEvents(events)
		if err != nil {
			return utils.Errorf(err, L("container %s failed during startup"), c.container)
		}
		if !start.FirstStart.IsZero() {
			firstStart = start.FirstStart
		} else if firstStart.IsZero() {
			firstStart = now
		}

		status, statusErr := podman.GetContainerStatus(cmd, c.container)
		if statusErr != nil {
			if lastStatus != nil {
				return utils.Errorf(statusErr,
					L("container %[1]s is no longer available (last health: %[2]s, "+
						"%[3]d consecutive failures, last healthcheck output: %[4]q); "+
						"it was probably stopped after failing its healthcheck"),
					c.container, lastStatus.Health.State, lastStatus.Health.FailingStreak, lastStatus.Health.LastOutput)
			}
			return utils.Errorf(statusErr, L("container %s is no longer available"), c.container)
		}
		lastStatus = &status

		if !status.Running {
			return fmt.Errorf(
				L("container %[1]s is not running (state: %[2]s, exit code: %[3]d, restarts: %[4]d); check `journalctl -u %[5]s`"),
				c.container, status.State, status.ExitCode, status.RestartCount, c.container,
			)
		}

		switch status.Health.State {
		case podman.HealthHealthy:
			// Only report waits that were long enough to be worth a message.
			if waited := time.Since(waitStart); waited >= healthyMessageMinWait {
				log.Info().Msgf(L("Container %[1]s is healthy after %[2]s"),
					c.container, waited.Round(time.Second))
			}
			return nil
		case podman.HealthNone:
			return fmt.Errorf(
				L("container %s has no healthcheck configured; WaitForHealthcheck must only be used with healthchecked containers"),
				c.container,
			)
		case podman.HealthUnhealthy:
			return fmt.Errorf(L("container %[1]s is unhealthy (%[2]d consecutive failures): %[3]s"),
				c.container, status.Health.FailingStreak, status.Health.LastOutput)
		case podman.HealthStarting:
			// Keep waiting while the health is not final: either the startup
			// healthcheck (e.g. startup-check.sh) is still deciding on
			// readiness, or the regular healthcheck is within its start period.
		default:
			return fmt.Errorf(L("container %[1]s has an unexpected health state: %[2]s"), c.container, status.Health.State)
		}

		if status.Health.State != lastHealth {
			log.Info().Msgf(L("Waiting for %[1]s to become healthy (current health: %[2]s)"),
				c.container, status.Health.State)
			lastHealth = status.Health.State
		}
		if now.Sub(lastProgress) >= healthcheckProgressInterval {
			lastProgress = now
			msg := L("Still waiting for %[1]s to become healthy after %[2]s (current health: %[3]s)")
			if status.Health.LastOutput != "" {
				msg += L(", last healthcheck output: ") + status.Health.LastOutput
			}
			log.Info().Msgf(msg, c.container, now.Sub(waitStart).Round(time.Second), status.Health.State)
		}
		if timeout := status.Timeouts.WaitTimeout(status.Health.State); timeout > 0 &&
			!now.Before(firstStart.Add(timeout)) {
			return fmt.Errorf(
				L("container %[1]s did not become healthy within its healthcheck timeout (last health: %[2]s)"),
				c.container, status.Health.State,
			)
		}

		time.Sleep(healthcheckPollInterval)
	}
}

// Copy transfers a file to or from the container.
// Prefix one of src or dst parameters with `server:` to designate the path is in the container
// user and group parameters are used to set the owner of a file transferred in the container.
func (c *Connection) Copy(src string, dst string, user string, group string) error {
	podName, err := c.GetPodName()
	if err != nil {
		return err
	}

	command, err := c.GetCommand()
	if err != nil {
		return err
	}

	var namespace, namespacePrefix = "", ""
	if command == "kubectl" {
		namespace, err = c.GetNamespace("")
		if err != nil {
			return err
		}
		namespacePrefix = namespace + "/"
	}

	srcPath := strings.Replace(src, "server:", "", 1)
	// Assume the same name as the source if we use copy with just "server:"
	// Similarly if we copy to the directory "something/"
	if strings.HasSuffix(dst, ":") || strings.HasSuffix(dst, "/") {
		dst += filepath.Base(srcPath)
	}

	if strings.HasPrefix(command, "podman") && strings.HasPrefix(src, "server:") {
		snapshot, cleanup := c.snapshotFile(srcPath)
		defer cleanup()
		src = "server:" + snapshot
	}

	var commandArgs []string
	extraArgs := []string{}
	srcExpanded := strings.Replace(src, "server:", namespacePrefix+podName+":", 1)
	dstExpanded := strings.Replace(dst, "server:", namespacePrefix+podName+":", 1)

	// Use connection user if not set explicitly
	if user == "" {
		user = c.user
	}

	switch command {
	case "podman-remote":
		fallthrough
	case "podman":
		commandArgs = []string{"cp", srcExpanded, dstExpanded}
	case "kubectl":
		commandArgs = []string{"cp", "-c", "uyuni", "-n", namespace, srcExpanded, dstExpanded}
		extraArgs = []string{"-c", "uyuni", "--"}
	case "host":
		srcExpanded = strings.Replace(src, "server:", "", 1)
		dstExpanded = strings.Replace(dst, "server:", "", 1)
		commandArgs = []string{srcExpanded, dstExpanded}
		command = "cp"
	default:
		return fmt.Errorf(L("unknown container kind: %s"), command)
	}

	if _, err := runner(command, commandArgs...).Log(zerolog.DebugLevel).StdMapping().Exec(); err != nil {
		return err
	}

	// File is already copied over, we need to drop server prefix
	dstPath := strings.Replace(dst, "server:", "", 1)
	if user != "" && (strings.HasPrefix(dst, "server:") || c.backend == "host") {
		owner := user
		if group != "" {
			owner = user + ":" + group
		}

		execArgs := []string{"exec", podName}
		if command == "kubectl" {
			execArgs = append(execArgs, "-n", namespace)
		}
		if c.backend == "host" {
			execArgs = []string{owner, dstPath}
			command = "chown"
		} else {
			execArgs = append(execArgs, extraArgs...)
			execArgs = append(execArgs, "chown", owner, dstPath)
		}

		_, err := runner(command, execArgs...).Log(zerolog.DebugLevel).StdMapping().Exec()
		return err
	}
	return nil
}

// snapshotFile copies a regular file to a temporary directory inside the container.
//
// podman cp fails if the file grows during the transfer since the tar header contains the size
// it had at the beginning.
//
// Returns the path to copy from and the function removing the snapshot.
// The path is the original one for directories and if the snapshot cannot be created.
func (c *Connection) snapshotFile(srcPath string) (string, func()) {
	noCleanup := func() {
		// There is no snapshot to remove.
	}

	// Relative paths are not resolved from the same directory by exec and cp.
	if !path.IsAbs(srcPath) {
		return srcPath, noCleanup
	}

	if _, err := c.Exec("test", "-f", srcPath); err != nil {
		return srcPath, noCleanup
	}

	// podman cp names the file after the target of a symlink when copying to a directory.
	out, err := c.Exec("readlink", "-f", srcPath)
	if err != nil {
		log.Debug().Err(err).Msgf("failed to resolve %s, copying it directly", srcPath)
		return srcPath, noCleanup
	}
	realPath := strings.TrimSuffix(string(out), "\n")

	out, err = c.Exec("mktemp", "-d")
	tmpDir := strings.TrimSpace(string(out))
	if err != nil || tmpDir == "" {
		log.Debug().Err(err).Msgf("failed to create a temporary directory, copying %s directly", srcPath)
		return srcPath, noCleanup
	}

	cleanup := func() {
		if _, err := c.Exec("rm", "-rf", tmpDir); err != nil {
			log.Debug().Err(err).Msgf("failed to remove %s", tmpDir)
		}
	}

	snapshot := path.Join(tmpDir, path.Base(realPath))
	if _, err := c.Exec("cp", "-p", realPath, snapshot); err != nil {
		log.Debug().Err(err).Msgf("failed to create a snapshot, copying %s directly", srcPath)
		cleanup()
		return srcPath, noCleanup
	}
	return snapshot, cleanup
}

// TestExistenceInPod returns true if dstpath exists in the pod.
func (c *Connection) TestExistenceInPod(dstpath string) bool {
	podName, err := c.GetPodName()
	if err != nil {
		log.Fatal().Err(err)
	}
	commandArgs := []string{"exec", podName}

	command, err := c.GetCommand()
	if err != nil {
		log.Fatal().Err(err)
	}

	switch command {
	case "podman":
		commandArgs = append(commandArgs, "test", "-e", dstpath)
	case "kubectl":
		namespace, err := c.GetNamespace("")
		if err != nil {
			log.Fatal().Err(err).Msg(L("failed to detect the namespace"))
		}
		commandArgs = append(commandArgs, "-n", namespace)
		commandArgs = append(commandArgs, "-c", "uyuni", "test", "-e", dstpath)
	case "host":
		return utils.FileExists(dstpath)
	default:
		log.Fatal().Msgf(L("unknown container kind: %s"), command)
	}

	if _, err := runner(command, commandArgs...).Log(zerolog.DebugLevel).Spinner("").Exec(); err != nil {
		return false
	}
	return true
}

// CopyCaCertificate copies the server SSL CA certificate to the host with fqdn as the name of the created file.
func (c *Connection) CopyCaCertificate(fqdn string) error {
	log.Info().Msg(L("Copying the SSL CA certificate to the host"))

	pkiDir := "/etc/pki/trust/anchors/"
	if !utils.FileExists(pkiDir) {
		pkiDir = "/etc/pki/ca-trust/source/anchors" // RedHat
		if !utils.FileExists(pkiDir) {
			pkiDir = "/usr/local/share/ca-certificates" // Debian and Ubuntu
			if !utils.FileExists(pkiDir) {
				pkiDir = "/etc/ssl/certs" // OpenSSL fallback
			}
		}
	}
	hostPath := path.Join(pkiDir, fqdn+".crt")

	const containerCertPath = "server:/etc/pki/trust/anchors/LOCAL-RHN-ORG-TRUSTED-SSL-CERT"
	if err := c.Copy(containerCertPath, hostPath, "root", "root"); err != nil {
		return err
	}

	log.Info().Msg(L("Updating host trusted certificates"))
	if utils.CommandExists("update-ca-certificates") {
		_, err := runner("update-ca-certificates").Log(zerolog.DebugLevel).StdMapping().Exec()
		return err // openSUSE, Debian and Ubuntu
	} else if utils.CommandExists("update-ca-trust") {
		_, err := runner("update-ca-trust").Log(zerolog.DebugLevel).StdMapping().Exec()
		return err // RedHat
	} else if utils.CommandExists("trust") {
		_, err := runner("trust", "anchor", "--store", hostPath).Log(zerolog.DebugLevel).StdMapping().Exec()
		return err // Fallback
	}
	return errors.New(L("Unable to update host trusted certificates."))
}

// ChoosePodmanOrKubernetes selects either the podman or the kubernetes function based on the backend.
//
// This function automatically detects the backend if compiled with kubernetes support
// and the backend flag is not passed.
func ChoosePodmanOrKubernetes[F interface{}](
	flags *pflag.FlagSet,
	podmanFn utils.CommandFunc[F],
	kubernetesFn utils.CommandFunc[F],
) (utils.CommandFunc[F], error) {
	backend := "podman"
	runningBinary := filepath.Base(os.Args[0])
	if runningBinary == "mgrpxy" {
		backend, _ = flags.GetString("backend")
	}

	cnx := NewConnection(backend, podman.ServerContainerName, kubernetes.ServerFilter)
	return chooseBackend(cnx, podmanFn, kubernetesFn)
}

// ChooseProxyPodmanOrKubernetes selects either the podman or the kubernetes function based on the proxy backend.
func ChooseProxyPodmanOrKubernetes[F interface{}](
	flags *pflag.FlagSet,
	podmanFn utils.CommandFunc[F],
	kubernetesFn utils.CommandFunc[F],
) (utils.CommandFunc[F], error) {
	backend, _ := flags.GetString("backend")

	cnx := NewConnection(backend, podman.ProxyContainerNames[0], kubernetes.ProxyFilter)
	return chooseBackend(cnx, podmanFn, kubernetesFn)
}

func chooseBackend[F interface{}](
	cnx *Connection,
	podmanFn utils.CommandFunc[F],
	kubernetesFn utils.CommandFunc[F],
) (utils.CommandFunc[F], error) {
	command, err := cnx.GetCommand()
	if err != nil {
		return nil, errors.New(L("failed to determine suitable backend"))
	}
	switch command {
	case "podman":
		return podmanFn, nil
	case "kubectl":
		return kubernetesFn, nil
	}

	// Should never happen if the commands are the same than those handled in GetCommand()
	return nil, errors.New(L("no supported backend found"))
}

// ChooseObjPodmanOrKubernetes returns an artibraty object depending if podman or the kubernetes is installed.
func ChooseObjPodmanOrKubernetes[T any](systemd podman.Systemd, podmanOption T, kubernetesOption T) (T, error) {
	if systemd.HasService(podman.ServerService) || systemd.HasService(podman.ProxyService) {
		return podmanOption, nil
	} else if utils.IsInstalled("kubectl") && utils.IsInstalled("helm") {
		return kubernetesOption, nil
	}
	var res T
	return res, errors.New(L("failed to determine suitable backend"))
}

// RunSupportConfig will run supportconfig command on given connection.
func (c *Connection) RunSupportConfig(tmpDir string) ([]string, error) {
	var files []string
	const sourceBaseDir = "/var/log"

	containerName, err := c.GetPodName()
	if err != nil {
		return []string{}, err
	}

	// 10000 is what os.MkDirTemp uses
	const maxBatchNameAttempts = 10000
	batchName := ""
	sourceDir := ""
	for i := 0; i < maxBatchNameAttempts; i++ {
		suffix, err := utils.RandomHexString(4) // 8 hex chars
		if err != nil {
			return []string{}, fmt.Errorf(L("failed to generate supportconfig suffix: %w"), err)
		}

		candidateBatchName := "uyuni-server-container-" + suffix
		if !c.TestExistenceInPod(path.Join(sourceBaseDir, "scc_"+candidateBatchName)) {
			batchName = candidateBatchName
			sourceDir = path.Join(sourceBaseDir, "scc_"+candidateBatchName)
			break
		}
	}
	if batchName == "" {
		return []string{},
			fmt.Errorf(L("failed to generate unique supportconfig batch name after %d attempts"), maxBatchNameAttempts)
	}

	// Run supportconfig in the container if it's running
	log.Info().Msgf(L("Running supportconfig in %s"), containerName)
	if _, err = c.Exec("/sbin/supportconfig", "-B", batchName, "-t", sourceBaseDir); err != nil {
		/* do not return here.
		* supportconfig might return some error if some info is not generated
		* but we need to raise an error only if tarball is not generated.
		* In any case, show the error but as a warning and not as a failed run
		 */
		log.Warn().Err(err).Msg(L("Some parts of supportconfig were not successful"))
	}

	targetDir := path.Join(tmpDir, batchName)
	if err := c.Copy("server:"+sourceDir, targetDir, "", ""); err != nil {
		return []string{}, utils.Errorf(err, L("cannot copy support config"))
	}
	files = append(files, targetDir)

	// Remove the generated file in the container
	if _, err := c.Exec("rm", "-r", sourceDir); err != nil {
		return []string{}, utils.Errorf(err, L("failed to remove %s directory in the container"), sourceDir)
	}

	return files, nil
}
