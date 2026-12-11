package ssh

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const exitConnectionFailed = 255

func withOptions(args ...string) []string {
	return append([]string{
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
	}, args...)
}

func Run(host string, command string) error {
	cmd := exec.Command("ssh", withOptions(host, command)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func Copy(localPath string, host string, remotePath string) error {
	dest := fmt.Sprintf("%s:%s", host, remotePath)
	cmd := exec.Command("scp", withOptions(localPath, dest)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func FileExists(host string, remotePath string) (bool, error) {
	cmd := exec.Command("ssh", withOptions(host, fmt.Sprintf("test -f %s", Quote(remotePath)))...)
	err := cmd.Run()
	if err == nil {
		return true, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}

	return false, err
}

// Reachable reports whether ssh can open a session on the host.
// A connection failure is not an error; any other failure of the probe is.
func Reachable(host string) (bool, error) {
	cmd := exec.Command("ssh", withOptions(host, "true")...)
	err := cmd.Run()
	if err == nil {
		return true, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == exitConnectionFailed {
		return false, nil
	}

	return false, fmt.Errorf("check SSH access to %s: %w", host, err)
}

// Quote wraps a value in shell quotes so spaces and special characters
// are treated literally as part of a single argument.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// RunOutput executes a command on a remote host via SSH and returns its output as a string.
func RunOutput(host string, command string) (string, error) {
	cmd := exec.Command("ssh", withOptions(host, command)...)
	cmd.Stderr = os.Stderr

	output, err := cmd.Output()
	if err != nil {
		return string(output), fmt.Errorf("execute command on %s: %w", host, err)
	}
	return string(output), nil
}
