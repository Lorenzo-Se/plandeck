package issuehost

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Runner runs a command and returns its stdout. A command that exits with a non-zero code returns its stdout
// and an *ExitError; a command that is not installed returns an error that wraps exec.ErrNotFound.
type Runner func(name string, args ...string) ([]byte, error)

// ExitError is a command that ran and exited with a non-zero code.
type ExitError struct {
	Code   int
	Stderr string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("exit status %d: %s", e.Code, strings.TrimSpace(e.Stderr))
}

// Exec runs the command on this machine.
func Exec(name string, args ...string) ([]byte, error) {
	return execEnv(nil, name, args...)
}

// execEnv runs the command on this machine with the environment env; nil: this process's environment.
func execEnv(env []string, name string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return stdout.Bytes(), &ExitError{Code: ee.ExitCode(), Stderr: stderr.String()}
	}
	return stdout.Bytes(), err
}
