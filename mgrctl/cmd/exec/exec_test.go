// SPDX-FileCopyrightText: 2026 Shubham Kapoor <165891311+shubhamk0205@users.noreply.github.com>
//
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestRunRemotePodman(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	testutils.WriteFile(t, filepath.Join(bin, "podman"), "")
	shared.SetRunner(testutils.FakeRunnerGenerator("container-id", nil))
	t.Cleanup(shared.ResetRunner)

	originalRunRawCmd := runRawCmd
	t.Cleanup(func() { runRawCmd = originalRunRawCmd })
	var called []string
	runRawCmd = func(command string, args []string) error {
		called = append([]string{command}, args...)
		return nil
	}

	flags := &flagpole{Backend: "podman-remote", Envs: []string{"MSG=hello world"}}
	err := run(nil, flags, nil, []string{`echo "$MSG"`})
	testutils.AssertNoError(t, "exec failed", err)
	testutils.AssertEquals(t, "wrong command", []string{
		"podman", "--remote", "exec", "uyuni-server", "env", "MSG=hello world", "sh", "-c", `echo "$MSG"`,
	}, called)
}

func TestRunReportsStartError(t *testing.T) {
	originalRunRawCmd := runRawCmd
	defer func() { runRawCmd = originalRunRawCmd }()

	runRawCmd = func(_ string, _ []string) error {
		return &startError{err: errors.New("executable file not found in $PATH")}
	}

	err := run(nil, &flagpole{Backend: "host"}, nil, []string{"echo", "hello"})
	testutils.AssertError(t, "cannot execute host: executable file not found in $PATH", err)
}

func TestRunKeepsOutputCleanAfterStart(t *testing.T) {
	originalRunRawCmd := runRawCmd
	defer func() { runRawCmd = originalRunRawCmd }()

	runRawCmd = func(_ string, _ []string) error {
		return errors.New("write error after the command started")
	}

	err := run(nil, &flagpole{Backend: "host"}, nil, []string{"echo", "hello"})
	testutils.AssertNoError(t, "an error after the command started must not be returned", err)
}

func TestRunSuccess(t *testing.T) {
	originalRunRawCmd := runRawCmd
	defer func() { runRawCmd = originalRunRawCmd }()

	var calledCommand string
	var calledArgs []string
	runRawCmd = func(command string, args []string) error {
		calledCommand = command
		calledArgs = args
		return nil
	}

	err := run(nil, &flagpole{Backend: "host"}, nil, []string{"echo", "hello"})
	testutils.AssertNoError(t, "unexpected error", err)
	testutils.AssertEquals(t, "wrong command", "host", calledCommand)
	testutils.AssertEquals(t, "wrong arguments", "exec host sh -c echo hello", strings.Join(calledArgs, " "))
}
