// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package shared

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/uyuni-project/uyuni-tools/shared/podman"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

type mockRunner struct {
	output []byte
	err    error
}

func (m *mockRunner) Log(_ zerolog.Level) types.Runner  { return m }
func (m *mockRunner) Spinner(_ string) types.Runner     { return m }
func (m *mockRunner) StdMapping() types.Runner          { return m }
func (m *mockRunner) Std(_ *bytes.Buffer) types.Runner  { return m }
func (m *mockRunner) Wait() error                       { return nil }
func (m *mockRunner) InputString(_ string) types.Runner { return m }
func (m *mockRunner) Env(_ []string) types.Runner       { return m }
func (m *mockRunner) Start() error                      { return nil }

func (m *mockRunner) Exec() ([]byte, error) {
	return m.output, m.err
}

func TestPodmanBackend(t *testing.T) {
	for _, tt := range []struct {
		name       string
		backend    string
		standalone bool
		want       []string
	}{
		{"local", "podman", false, []string{"podman"}},
		{"standalone", "podman-remote", true, []string{"podman-remote"}},
		{"fallback", "podman-remote", false, []string{"podman", "--remote"}},
		{"explicit flag", "podman --remote", true, []string{"podman", "--remote"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			testutils.WriteFile(t, filepath.Join(bin, "podman"), "")
			if tt.standalone {
				testutils.WriteFile(t, filepath.Join(bin, "podman-remote"), "")
			}

			var calls [][]string
			SetRunner(func(command string, args ...string) types.Runner {
				calls = append(calls, append([]string{command}, args...))
				return &mockRunner{output: []byte("container-id")}
			})
			t.Cleanup(ResetRunner)

			cnx := NewConnection(tt.backend, "uyuni-server", "")
			_, err := cnx.Exec("echo", "two words")
			testutils.AssertNoError(t, "exec failed", err)
			testutils.AssertEquals(t, "unexpected commands", [][]string{
				append(tt.want, "ps", "-q", "-f", "name=^uyuni-server$"),
				append(tt.want, "exec", "uyuni-server", "echo", "two words"),
			}, calls)
		})
	}
}

func TestDetectRemotePodman(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	testutils.WriteFile(t, filepath.Join(bin, "podman"), "")

	var calls [][]string
	SetRunner(func(command string, args ...string) types.Runner {
		calls = append(calls, append([]string{command}, args...))
		if args[0] == "inspect" {
			return &mockRunner{err: errors.New("no local container")}
		}
		return &mockRunner{output: []byte("container-id")}
	})
	t.Cleanup(ResetRunner)

	cnx := NewConnection("", "uyuni-server", "")
	err := cnx.Copy("a file", "server:/tmp/a file", "root", "root")
	testutils.AssertNoError(t, "copy failed", err)
	testutils.AssertEquals(t, "unexpected commands", [][]string{
		{"podman", "inspect", "uyuni-server", "--format", "{{.Name}}"},
		{"podman", "--remote", "inspect", "uyuni-server", "--format", "{{.Name}}"},
		{"podman", "--remote", "ps", "-q", "-f", "name=^uyuni-server$"},
		{"podman", "--remote", "cp", "a file", "uyuni-server:/tmp/a file"},
		{"podman", "--remote", "exec", "uyuni-server", "chown", "root:root", "/tmp/a file"},
	}, calls)
}

func TestChooseBackendUsesLocalProxyService(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	testutils.WriteFile(t, filepath.Join(bin, "podman"), "")

	// The proxy is stopped, so only its systemd unit is present locally.
	cnx := NewConnection("", podman.ProxyContainerNames[0], "")
	cnx.systemd = podman.NewSystemdWithDriver(&testutils.FakeSystemdDriver{
		Installed: []string{podman.ProxyService},
	})
	SetRunner(func(command string, args ...string) types.Runner {
		if command == "podman" && args[0] == "inspect" {
			return &mockRunner{err: errors.New("no local container")}
		}
		t.Errorf("unexpected remote lookup: %s %v", command, args)
		return &mockRunner{output: []byte("remote-proxy")}
	})
	t.Cleanup(ResetRunner)

	startProxy := func(*types.GlobalFlags, *struct{}, *cobra.Command, []string) error { return nil }
	start, err := chooseBackend(cnx, startProxy, nil)
	testutils.AssertNoError(t, "failed to select the local proxy", err)
	testutils.AssertTrue(t, "expected the Podman start command", start != nil)
}

func TestMissingPodmanRemote(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	cnx := NewConnection("podman-remote", "uyuni-server", "")
	command, err := cnx.GetCommand()
	testutils.AssertError(t, "backend command not found in PATH: podman-remote", err)
	testutils.AssertEquals(t, "unexpected executable", "", command)
}

func TestExecScript(t *testing.T) {
	originalRunner := runner
	defer func() { runner = originalRunner }()

	var capturedCommands [][]string

	runner = func(command string, args ...string) types.Runner {
		capturedCommands = append(capturedCommands, append([]string{command}, args...))
		if command == "podman" {
			// exec command
			if len(args) > 0 && args[0] == "exec" {
				return &mockRunner{output: []byte("script output")}
			}
		}
		return &mockRunner{}
	}

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"
	cnx.podName = "uyuni-server"

	scriptContent := "echo 'hello'"
	out, err := cnx.ExecScript(scriptContent)

	testutils.AssertNoError(t, "ExecScript returned error", err)
	testutils.AssertEquals(t, "script output", "script output", string(out))

	foundCp := false
	foundExec := false
	foundRm := false

	for _, cmd := range capturedCommands {
		if len(cmd) <= 1 {
			// ignore wrong commands, will fail later if it is a problem
			continue
		}
		if cmd[0] == "podman" {
			switch cmd[1] {
			case "cp":
				foundCp = true
				testutils.AssertStringContains(t, "Unexpected cp destination: ", cmd[3], "server:/tmp/script-")
			case "exec":
				// cmd[2] is a container name
				// Check if it is the bash execution
				if cmd[3] == "bash" && strings.Contains(strings.Join(cmd[4:], " "), "/tmp/script-") {
					foundExec = true
				}
				// Check if it is the cleanup
				if cmd[3] == "rm" && strings.Contains(strings.Join(cmd[4:], " "), "-f /tmp/script-") {
					foundRm = true
				}
			}
		}
	}

	testutils.AssertTrue(t, "Did not find copy command", foundCp)
	testutils.AssertTrue(t, "Did not find execution command", foundExec)
	testutils.AssertTrue(t, "Did not find cleanup command", foundRm)
}

func TestHostExec(t *testing.T) {
	originalRunner := runner
	defer func() { runner = originalRunner }()

	var capturedCommand string
	var capturedArgs []string

	runner = func(command string, args ...string) types.Runner {
		capturedCommand = command
		capturedArgs = args
		return &mockRunner{output: []byte("host output")}
	}

	cnx := NewConnection("host", "", "")
	out, err := cnx.Exec("ls", "-la")

	testutils.AssertNoError(t, "Exec returned error", err)
	testutils.AssertEquals(t, "Expected command", "ls", capturedCommand)
	testutils.AssertEquals(t, "Expected args", []string{"-la"}, capturedArgs)
	testutils.AssertEquals(t, "Expected output", "host output", string(out))
}

func TestHostCopy(t *testing.T) {
	originalRunner := runner
	defer func() { runner = originalRunner }()

	var capturedCommand string
	var capturedArgs []string

	runner = func(command string, args ...string) types.Runner {
		capturedCommand = command
		capturedArgs = args
		return &mockRunner{}
	}

	cnx := NewConnection("host", "", "")
	err := cnx.Copy("server:/etc/passwd", "/tmp/passwd", "", "")

	testutils.AssertNoError(t, "Copy returned error", err)
	testutils.AssertEquals(t, "Expected command", "cp", capturedCommand)
	testutils.AssertEquals(t, "Expected args", []string{"/etc/passwd", "/tmp/passwd"}, capturedArgs)
}

func TestHostInferredCopy(t *testing.T) {
	originalRunner := runner
	defer func() { runner = originalRunner }()

	var capturedCommand string
	var capturedArgs []string

	runner = func(command string, args ...string) types.Runner {
		capturedCommand = command
		capturedArgs = args
		return &mockRunner{}
	}

	cnx := NewConnection("host", "", "")
	err := cnx.Copy("server:/home/myfile", "/tmp/", "", "")

	testutils.AssertNoError(t, "Copy returned error", err)
	testutils.AssertEquals(t, "Expected command", "cp", capturedCommand)
	testutils.AssertEquals(t, "Expected args", []string{"/home/myfile", "/tmp/myfile"}, capturedArgs)

	err = cnx.Copy("/tmp/myanotherfile", "server:", "", "")
	testutils.AssertNoError(t, "Copy returned error", err)
	testutils.AssertEquals(t, "Expected args", []string{"/tmp/myanotherfile", "myanotherfile"}, capturedArgs)
}

func TestHostUserExec(t *testing.T) {
	originalRunner := runner
	defer func() { runner = originalRunner }()

	var capturedCommand string
	var capturedArgs []string

	runner = func(command string, args ...string) types.Runner {
		capturedCommand = command
		capturedArgs = args
		return &mockRunner{output: []byte("host output")}
	}

	cnx := NewUserConnection("host", "", "", "postgres")
	out, err := cnx.Exec("ls", "-la")

	testutils.AssertNoError(t, "Exec returned error", err)
	testutils.AssertEquals(t, "Expected command", "su", capturedCommand)

	expectedArgs := []string{"-", "postgres", "-c", "'ls' '-la'"}
	testutils.AssertEquals(t, "Expected args", expectedArgs, capturedArgs)
	testutils.AssertEquals(t, "Expected output", "host output", string(out))
}

func TestPodmanUserExec(t *testing.T) {
	originalRunner := runner
	defer func() { runner = originalRunner }()

	var capturedCommand string
	var capturedArgs []string

	runner = func(command string, args ...string) types.Runner {
		capturedCommand = command
		capturedArgs = args
		return &mockRunner{output: []byte("podman output")}
	}

	cnx := NewUserConnection("podman", "uyuni-server", "", "postgres")
	cnx.command = "podman"
	cnx.podName = "uyuni-server"
	out, err := cnx.Exec("psql", "-c", "SHOW archive_mode;")

	testutils.AssertNoError(t, "Exec returned error", err)
	testutils.AssertEquals(t, "Expected command", "podman", capturedCommand)

	expectedArgs := []string{"exec", "uyuni-server", "su", "-", "postgres", "-c", "'psql' '-c' 'SHOW archive_mode;'"}
	testutils.AssertEquals(t, "Expected args", expectedArgs, capturedArgs)
	testutils.AssertEquals(t, "Expected output", "podman output", string(out))
}

func TestQuoteArgs(t *testing.T) {
	tests := []struct {
		args     []string
		expected string
	}{
		{args: []string{"ls", "-la"}, expected: "'ls' '-la'"},
		{args: []string{"echo", "hello world"}, expected: "'echo' 'hello world'"},
		{args: []string{"psql", "-c", "SHOW archive_mode;"}, expected: "'psql' '-c' 'SHOW archive_mode;'"},
		{args: []string{"sh", "-c", "echo 'hello'"}, expected: "'sh' '-c' 'echo '\\''hello'\\'''"},
	}

	for _, tt := range tests {
		actual := quoteArgs(tt.args)
		testutils.AssertEquals(t, "quoteArgs mismatch", tt.expected, actual)
	}
}

const testHealthcheckConfig = `{"StartPeriod":600000000000,"Interval":10000000000,"Timeout":120000000000,"Retries":1}`

func setRunnerHandler(t *testing.T, handler func(command string, args ...string) ([]byte, error)) {
	t.Helper()
	originalRunner := runner
	t.Cleanup(func() { runner = originalRunner })

	runner = func(command string, args ...string) types.Runner {
		output, err := handler(command, args...)
		return &mockRunner{output: output, err: err}
	}
	podman.SetRunner(runner)
	t.Cleanup(podman.ResetRunner)
}

func setShortWaitTimeouts(t *testing.T) {
	t.Helper()
	appearanceTimeout := containerAppearanceTimeout
	noEventTimeout := containerNoEventTimeout
	pollInterval := healthcheckPollInterval
	progressInterval := healthcheckProgressInterval
	healthyMinWait := healthyMessageMinWait
	containerAppearanceTimeout = 5 * time.Millisecond
	containerNoEventTimeout = 2 * time.Millisecond
	healthcheckPollInterval = time.Millisecond
	t.Cleanup(func() {
		containerAppearanceTimeout = appearanceTimeout
		containerNoEventTimeout = noEventTimeout
		healthcheckPollInterval = pollInterval
		healthcheckProgressInterval = progressInterval
		healthyMessageMinWait = healthyMinWait
	})
}

func testEvent(id string, status string, timeNano int64, exitCode int) string {
	return fmt.Sprintf(`{"ID":%q,"Status":%q,"timeNano":%d,"ContainerExitCode":%d}`,
		id, status, timeNano, exitCode)
}

func testEvents(events ...string) []byte {
	return []byte(strings.Join(events, "\n"))
}

func testInspectOutput(
	state string, running bool, exitCode int, health string, failingStreak int, healthLog string,
) []byte {
	return testInspectOutputWithConfig(testHealthcheckConfig, "", state, running, exitCode,
		health, failingStreak, healthLog)
}

// testInspectOutputWithConfig builds a podman inspect output. startupHealthcheck is the JSON
// of the startup healthcheck configuration, empty for a container without one.
func testInspectOutputWithConfig(
	healthcheck string, startupHealthcheck string, state string, running bool, exitCode int,
	health string, failingStreak int, healthLog string,
) []byte {
	healthJSON := "null"
	if health != "" {
		healthJSON = fmt.Sprintf(`{"Status":%q,"FailingStreak":%d,"Log":[{"ExitCode":0,"Output":%q}]}`,
			health, failingStreak, healthLog)
	}

	startupJSON := ""
	if startupHealthcheck != "" {
		startupJSON = `,"StartupHealthCheck":` + startupHealthcheck
	}

	return []byte(fmt.Sprintf(
		`{"RestartCount":0,"Config":{"Healthcheck":%s%s},`+
			`"State":{"Status":%q,"Running":%t,"ExitCode":%d,`+
			`"StartedAt":"2026-10-23T12:00:00Z","Health":%s}}`,
		healthcheck, startupJSON, state, running, exitCode, healthJSON,
	))
}

func testRunner(
	events []byte, eventsErr error, inspect []byte, inspectErr error,
) func(command string, args ...string) ([]byte, error) {
	return func(command string, args ...string) ([]byte, error) {
		if len(args) == 0 {
			return nil, fmt.Errorf("unexpected command: %s", command)
		}
		switch args[0] {
		case "events":
			return events, eventsErr
		case "inspect":
			return inspect, inspectErr
		default:
			return nil, fmt.Errorf("unexpected command: %s %v", command, args)
		}
	}
}

func TestWaitForHealthcheck(t *testing.T) {
	now := time.Now()
	healthyEvents := testEvents(
		testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0),
		testEvent("container-id", "start", now.Add(2*time.Millisecond).UnixNano(), 0),
	)
	healthyInspect := testInspectOutput("running", true, 0, "healthy", 0, "")

	tests := []struct {
		name       string
		events     []byte
		inspect    []byte
		inspectErr error
		wantErr    string
	}{
		{
			name:    "healthy",
			events:  healthyEvents,
			inspect: healthyInspect,
		},
		{
			name: "multiple starts",
			events: testEvents(
				testEvent("container-id-1", "start", now.Add(time.Millisecond).UnixNano(), 0),
				testEvent("container-id-2", "start", now.Add(2*time.Millisecond).UnixNano(), 0),
			),
			inspect: healthyInspect,
			wantErr: "more than once",
		},
		{
			name: "exited",
			events: testEvents(
				testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0),
				testEvent("container-id", "start", now.Add(2*time.Millisecond).UnixNano(), 0),
				testEvent("container-id", "died", now.Add(3*time.Millisecond).UnixNano(), 42),
			),
			inspectErr: errors.New("no such object"),
			wantErr:    "exit code 42",
		},
		{
			name: "removed before start",
			events: testEvents(
				testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0),
				testEvent("container-id", "remove", now.Add(2*time.Millisecond).UnixNano(), 0),
			),
			inspectErr: errors.New("no such object"),
			wantErr:    "before it started",
		},
		{
			name:    "no healthcheck",
			events:  healthyEvents,
			inspect: testInspectOutput("running", true, 0, "", 0, ""),
			wantErr: "no healthcheck",
		},
		{
			name:    "unhealthy",
			events:  healthyEvents,
			inspect: testInspectOutput("running", true, 0, "unhealthy", 3, "healthcheck failed"),
			wantErr: "healthcheck failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRunnerHandler(t, testRunner(tt.events, nil, tt.inspect, tt.inspectErr))

			cnx := NewConnection("podman", "uyuni-server", "")
			cnx.command = "podman"

			err := cnx.WaitForHealthcheck(now)
			testutils.AssertError(t, tt.wantErr, err)
		})
	}
}

func TestWaitForHealthcheckKubernetesUnsupported(t *testing.T) {
	cnx := NewConnection("kubectl", "uyuni-server", "")
	cnx.command = "kubectl"

	testutils.AssertError(t, "not supported", cnx.WaitForHealthcheck(time.Now()))
}

func TestWaitForHealthcheckStartupPhaseIgnoresRegularTimeout(t *testing.T) {
	setShortWaitTimeouts(t)
	now := time.Now()
	events := testEvents(
		testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0),
		testEvent("container-id", "start", now.Add(2*time.Millisecond).UnixNano(), 0),
	)
	// Regular healthcheck timeout of ~3ms, startup healthcheck unbounded (retries=0).
	healthcheck := `{"StartPeriod":1000000,"Interval":1000000,"Timeout":1000000,"Retries":0}`
	startupHealthcheck := `{"Test":["CMD-SHELL","/usr/bin/startup-check.sh"],"Interval":1000000,"Retries":0}`

	polls := 0
	setRunnerHandler(t, func(_ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "events":
			return events, nil
		case "inspect":
			polls++
			health := "starting"
			if polls > 20 {
				health = "healthy"
			}
			return testInspectOutputWithConfig(
				healthcheck, startupHealthcheck, "running", true, 0, health, 0, "",
			), nil
		default:
			return nil, fmt.Errorf("unexpected command: %v", args)
		}
	})

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	// The startup phase must not be cut off by the regular healthcheck timeout:
	// podman keeps the health on "starting" as long as startup-check.sh keeps
	// failing.
	testutils.AssertNoError(t, "unexpected error: ", cnx.WaitForHealthcheck(now))
	testutils.AssertTrue(t, fmt.Sprintf("expected more than 20 polls, got %d", polls), polls > 20)
}

func TestWaitForHealthcheckStartupTimeout(t *testing.T) {
	setShortWaitTimeouts(t)
	now := time.Now()
	events := testEvents(
		testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0),
		testEvent("container-id", "start", now.Add(2*time.Millisecond).UnixNano(), 0),
	)
	// Startup healthcheck with retries=1 and a 2ms per-failure cycle bounds the
	// startup phase to ~2ms. The regular healthcheck also needs a tiny timeout,
	// as podman uses it for the startup healthcheck exec.
	healthcheck := `{"Interval":1000000,"Timeout":1000000,"Retries":1}`
	startupHealthcheck := `{"Test":["CMD-SHELL","/usr/bin/startup-check.sh"],` +
		`"Interval":1000000,"Timeout":1000000,"Retries":1}`
	inspect := testInspectOutputWithConfig(
		healthcheck, startupHealthcheck, "running", true, 0, "starting", 0, "Initialization in progress",
	)
	setRunnerHandler(t, testRunner(events, nil, inspect, nil))

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	testutils.AssertError(t, "did not become healthy within its healthcheck timeout", cnx.WaitForHealthcheck(now))
}

const testStartupHealthcheck = `{"Test":["CMD-SHELL","/usr/bin/startup-check.sh"],"Interval":1000000,"Retries":0}`

func testStartupEvents(now time.Time) []byte {
	return testEvents(
		testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0),
		testEvent("container-id", "start", now.Add(2*time.Millisecond).UnixNano(), 0),
	)
}

func TestWaitForHealthcheckStartupThenUnhealthy(t *testing.T) {
	setShortWaitTimeouts(t)
	now := time.Now()
	events := testStartupEvents(now)
	healthcheck := `{"StartPeriod":1000000,"Interval":1000000,"Timeout":1000000,"Retries":1}`

	// The startup phase lasts far longer than the regular timeout, then the regular
	// healthcheck reports the container unhealthy: this must be reported as such
	// and not as a timeout.
	polls := 0
	setRunnerHandler(t, func(_ string, args ...string) ([]byte, error) {
		if args[0] == "events" {
			return events, nil
		}
		polls++
		health, streak := "starting", 0
		if polls > 20 {
			health, streak = "unhealthy", 2
		}
		return testInspectOutputWithConfig(
			healthcheck, testStartupHealthcheck, "running", true, 0, health, streak, "login page down",
		), nil
	})

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	err := cnx.WaitForHealthcheck(now)
	testutils.AssertError(t, "is unhealthy (2 consecutive failures): login page down", err)
}

func TestWaitForHealthcheckContainerRemoved(t *testing.T) {
	setShortWaitTimeouts(t)
	now := time.Now()
	events := testStartupEvents(now)

	// The container is stopped and removed (--health-on-failure=stop) while waiting:
	// the error must tell the last known health.
	polls := 0
	setRunnerHandler(t, func(_ string, args ...string) ([]byte, error) {
		if args[0] == "events" {
			return events, nil
		}
		polls++
		if polls > 5 {
			return nil, errors.New(`Error: no such object: "uyuni-server"`)
		}
		return testInspectOutputWithConfig(
			testHealthcheckConfig, testStartupHealthcheck, "running", true, 0, "starting", 1,
			"Initialization in progress",
		), nil
	})

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	err := cnx.WaitForHealthcheck(now)
	testutils.AssertError(t, "no longer available", err)
	testutils.AssertError(t, "last health: starting, 1 consecutive failures", err)
	testutils.AssertError(t, "Initialization in progress", err)
	testutils.AssertError(t, "stopped after failing its healthcheck", err)
}

func TestWaitForHealthcheckLogsProgress(t *testing.T) {
	setShortWaitTimeouts(t)
	healthcheckProgressInterval = time.Millisecond
	healthyMessageMinWait = time.Millisecond

	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })

	now := time.Now()
	events := testStartupEvents(now)
	healthcheck := `{"StartPeriod":1000000,"Interval":1000000,"Timeout":1000000,"Retries":0}`

	polls := 0
	setRunnerHandler(t, func(_ string, args ...string) ([]byte, error) {
		if args[0] == "events" {
			return events, nil
		}
		polls++
		health := "starting"
		if polls > 20 {
			health = "healthy"
		}
		return testInspectOutputWithConfig(
			healthcheck, testStartupHealthcheck, "running", true, 0, health, 0, "Initialization in progress",
		), nil
	})

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	testutils.AssertNoError(t, "unexpected error: ", cnx.WaitForHealthcheck(now))
	output := logs.String()
	testutils.AssertStringContains(t, "expected a progress message", output,
		"Still waiting for uyuni-server to become healthy")
	testutils.AssertStringContains(t, "expected the final healthy message", output,
		"Container uyuni-server is healthy after")
	testutils.AssertStringContains(t, "expected the last healthcheck output", output,
		"last healthcheck output: Initialization in progress")
}

func TestWaitForHealthcheckHost(t *testing.T) {
	cnx := NewConnection("host", "", "")
	cnx.command = "host"

	testutils.AssertNoError(t, "unexpected error for the host backend: ", cnx.WaitForHealthcheck(time.Now()))
}

func TestWaitForHealthcheckNoEventsTimeout(t *testing.T) {
	setShortWaitTimeouts(t)
	setRunnerHandler(t, testRunner(nil, nil, nil, errors.New("no such object")))

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	start := time.Now()
	testutils.AssertError(t, "probably failed to start it", cnx.WaitForHealthcheck(start))
	// The no event timeout must be used instead of the longer appearance timeout.
	elapsed := time.Since(start)
	testutils.AssertTrue(t, fmt.Sprintf("expected the no event timeout to be used, waited %s", elapsed),
		elapsed <= time.Second)
}

func TestWaitForHealthcheckAppearanceTimeout(t *testing.T) {
	setShortWaitTimeouts(t)
	now := time.Now()
	// The container got created but never became inspectable.
	events := testEvents(testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0))
	setRunnerHandler(t, testRunner(events, nil, nil, errors.New("no such object")))

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	testutils.AssertError(t, "did not appear", cnx.WaitForHealthcheck(now))
}

func TestWaitForHealthcheckCreatedButNotStarted(t *testing.T) {
	setShortWaitTimeouts(t)
	now := time.Now()
	createEvent := testEvents(testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0))
	inspect := testInspectOutput("created", false, 0, "starting", 0, "")
	setRunnerHandler(t, testRunner(createEvent, nil, inspect, nil))

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	testutils.AssertError(t, "did not start", cnx.WaitForHealthcheck(now))
}

func TestWaitForHealthcheckEventsUnavailable(t *testing.T) {
	setRunnerHandler(t, testRunner(nil, errors.New("events unavailable"), nil, nil))

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	testutils.AssertError(t, "cannot read the startup events", cnx.WaitForHealthcheck(time.Now()))
}

func TestGetPodNameUsesExactFilter(t *testing.T) {
	var filter string
	setRunnerHandler(t, func(_ string, args ...string) ([]byte, error) {
		if len(args) >= 4 && args[0] == "ps" {
			filter = args[3]
			return []byte("container-id\n"), nil
		}
		return nil, fmt.Errorf("unexpected command: %v", args)
	})

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	_, err := cnx.GetPodName()
	testutils.AssertNoError(t, "GetPodName failed: ", err)
	testutils.AssertEquals(t, "Unexpected pod name filter", "name=^uyuni-server$", filter)
}

func TestWaitForContainer(t *testing.T) {
	now := time.Now()
	runningInspect := testInspectOutput("running", true, 0, "healthy", 0, "")
	healthyEvents := testEvents(
		testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0),
		testEvent("container-id", "start", now.Add(2*time.Millisecond).UnixNano(), 0),
	)

	tests := []struct {
		name       string
		events     []byte
		inspect    []byte
		inspectErr error
		wantErr    string
	}{
		{
			name:    "running",
			events:  healthyEvents,
			inspect: runningInspect,
		},
		{
			name: "old container death ignored on restart",
			events: testEvents(
				testEvent("old-id", "died", now.Add(time.Millisecond).UnixNano(), 0),
				testEvent("old-id", "remove", now.Add(2*time.Millisecond).UnixNano(), 0),
				testEvent("new-id", "create", now.Add(3*time.Millisecond).UnixNano(), 0),
				testEvent("new-id", "start", now.Add(4*time.Millisecond).UnixNano(), 0),
			),
			inspect: runningInspect,
		},
		{
			name: "multiple starts",
			events: testEvents(
				testEvent("container-id-1", "create", now.Add(time.Millisecond).UnixNano(), 0),
				testEvent("container-id-1", "start", now.Add(2*time.Millisecond).UnixNano(), 0),
				testEvent("container-id-2", "create", now.Add(3*time.Millisecond).UnixNano(), 0),
				testEvent("container-id-2", "start", now.Add(4*time.Millisecond).UnixNano(), 0),
			),
			inspect: runningInspect,
			wantErr: "more than once",
		},
		{
			name: "new container died",
			events: testEvents(
				testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0),
				testEvent("container-id", "start", now.Add(2*time.Millisecond).UnixNano(), 0),
				testEvent("container-id", "died", now.Add(3*time.Millisecond).UnixNano(), 42),
			),
			inspectErr: errors.New("no such object"),
			wantErr:    "exit code 42",
		},
		{
			name:    "exited",
			inspect: testInspectOutput("exited", false, 1, "starting", 0, ""),
			wantErr: "not running",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRunnerHandler(t, testRunner(tt.events, nil, tt.inspect, tt.inspectErr))

			cnx := NewConnection("podman", "uyuni-server", "")
			cnx.command = "podman"

			err := cnx.WaitForContainer(now)
			testutils.AssertError(t, tt.wantErr, err)
		})
	}
}

func TestWaitForContainerNoEventsTimeout(t *testing.T) {
	setShortWaitTimeouts(t)
	setRunnerHandler(t, testRunner(nil, nil, nil, errors.New("no such object")))

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	start := time.Now()
	testutils.AssertError(t, "probably failed to start it", cnx.WaitForContainer(start))
	// The no event timeout must be used instead of the longer appearance timeout.
	elapsed := time.Since(start)
	testutils.AssertTrue(t, fmt.Sprintf("expected the no event timeout to be used, waited %s", elapsed),
		elapsed <= time.Second)
}

func TestWaitForContainerAppearanceTimeout(t *testing.T) {
	setShortWaitTimeouts(t)
	now := time.Now()
	// The container got created but never became inspectable.
	events := testEvents(testEvent("container-id", "create", now.Add(time.Millisecond).UnixNano(), 0))
	setRunnerHandler(t, testRunner(events, nil, nil, errors.New("no such object")))

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	testutils.AssertError(t, "did not appear", cnx.WaitForContainer(now))
}

func TestWaitForHealthcheckNoHealthyMessageForShortWait(t *testing.T) {
	setShortWaitTimeouts(t)

	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })

	now := time.Now()
	setRunnerHandler(t, testRunner(testStartupEvents(now), nil,
		testInspectOutput("running", true, 0, "healthy", 0, ""), nil))

	cnx := NewConnection("podman", "uyuni-server", "")
	cnx.command = "podman"

	testutils.AssertNoError(t, "unexpected error: ", cnx.WaitForHealthcheck(now))
	testutils.AssertTrue(t, "unexpected healthy message for a short wait: "+logs.String(),
		!strings.Contains(logs.String(), "is healthy after"))
}
