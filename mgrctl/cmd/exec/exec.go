// SPDX-FileCopyrightText: 2024 SUSE LLC
// SPDX-FileCopyrightText: 2026 Shubham Kapoor <165891311+shubhamk0205@users.noreply.github.com>
//
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/uyuni-project/uyuni-tools/shared"
	"github.com/uyuni-project/uyuni-tools/shared/kubernetes"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
	"github.com/uyuni-project/uyuni-tools/shared/podman"
	"github.com/uyuni-project/uyuni-tools/shared/types"
	"github.com/uyuni-project/uyuni-tools/shared/utils"
)

var runRawCmd = RunRawCmd

type flagpole struct {
	Envs        []string `mapstructure:"env"`
	Interactive bool
	Tty         bool
	Backend     string
}

// NewCommand returns a new cobra.Command for exec.
func NewCommand(globalFlags *types.GlobalFlags) *cobra.Command {
	var flags flagpole

	execCmd := &cobra.Command{
		Use:   "exec '[command-to-run --with-args]'",
		Short: L("Execute commands inside the uyuni containers using 'sh -c'"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return utils.CommandHelper(globalFlags, cmd, args, &flags, nil, run)
		},
	}

	execCmd.Flags().StringSliceP("env", "e", []string{},
		L("environment variables to pass to the command, separated by commas"),
	)
	execCmd.Flags().BoolP("interactive", "i", false, L("Pass stdin to the container"))
	execCmd.Flags().BoolP("tty", "t", false, L("Stdin is a TTY"))

	utils.AddBackendFlag(execCmd)
	return execCmd
}

func run(_ *types.GlobalFlags, flags *flagpole, _ *cobra.Command, args []string) error {
	cnx := shared.NewConnection(flags.Backend, podman.ServerContainerName, kubernetes.ServerFilter)
	podName, err := cnx.GetPodName()
	if err != nil {
		return err
	}

	command, err := cnx.GetCommand()
	if err != nil {
		return err
	}

	commandArgs := cnx.CommandArgs("exec")
	envs := []string{}
	envs = append(envs, flags.Envs...)
	if flags.Interactive {
		commandArgs = append(commandArgs, "-i")
		envs = append(envs, "ENV=/etc/sh.shrc.local")
	}
	if flags.Tty {
		commandArgs = append(commandArgs, "-t")
		envs = append(envs, utils.GetEnvironmentVarsList()...)
	}
	commandArgs = append(commandArgs, podName)

	if command == "kubectl" {
		namespace, err := cnx.GetNamespace("")
		if err != nil {
			return utils.Error(err, L("failed retrieving namespace"))
		}
		if namespace == "" {
			return errors.New(L("failed retrieving namespace"))
		}
		commandArgs = append(commandArgs, "-n", namespace, "-c", "uyuni", "--")
	}

	newEnv := []string{}
	for _, envValue := range envs {
		if !strings.Contains(envValue, "=") {
			if value, set := os.LookupEnv(envValue); set {
				newEnv = append(newEnv, fmt.Sprintf("%s=%s", envValue, value))
			}
		} else {
			newEnv = append(newEnv, envValue)
		}
	}
	if len(newEnv) > 0 {
		commandArgs = append(commandArgs, "env")
		commandArgs = append(commandArgs, newEnv...)
	}
	commandArgs = append(commandArgs, "sh", "-c", strings.Join(args, " "))
	err = runRawCmd(command, commandArgs)
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			log.Info().Err(err).Msg(L("Command failed"))
			os.Exit(exitErr.ExitCode())
		}
		var startErr *startError
		if errors.As(err, &startErr) {
			return utils.Errorf(startErr.err, L("cannot execute %s"), command)
		}
	}
	log.Info().Msg(L("Command returned with exit code 0"))

	return nil
}

// startError is returned by RunRawCmd when the command could not be started.
// Nothing has been written to the output yet in that case.
type startError struct {
	err error
}

func (e *startError) Error() string {
	return e.err.Error()
}

func (e *startError) Unwrap() error {
	return e.err
}

type copyWriter struct {
	Stream io.Writer
}

// Write writes an array of buffer in a stream.
func (l copyWriter) Write(p []byte) (n int, err error) {
	// Filter out kubectl line about terminated exit code
	if !strings.HasPrefix(string(p), "command terminated with exit code") {
		if _, err := l.Stream.Write(p); err != nil {
			return 0, utils.Errorf(err, L("cannot write"))
		}

		n = len(p)
		if n > 0 && p[n-1] == '\n' {
			// Trim CR added by stdlog.
			p = p[0 : n-1]
		}
		log.Debug().Msg(string(p))
	}
	return
}

// RunRawCmd runs a command, mapping stdout and start error, waiting and checking return code.
func RunRawCmd(command string, args []string) error {
	commandStr := fmt.Sprintf("%s %s", command, strings.Join(args, " "))
	log.Info().Msgf(L("Running %s"), commandStr)

	runCmd := exec.Command(command, args...)
	runCmd.Stdin = os.Stdin

	runCmd.Stdout = copyWriter{Stream: os.Stdout}
	runCmd.Stderr = copyWriter{Stream: os.Stderr}

	if err := runCmd.Start(); err != nil {
		log.Debug().Err(err).Msg("error starting command")
		return &startError{err: err}
	}

	return runCmd.Wait()
}
