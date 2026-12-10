package zk

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/jam2in/arcusctl/internal/ssh"
	"github.com/jam2in/arcusctl/internal/topology"
)

const (
	ruokTimeout         = 3
	ruokCommandTemplate = "echo ruok | nc -v -w %d %s %s 2>&1"
	exitNCFailed        = 1
)

func runRuok(server topology.ZKServer) (string, error) {
	host, clientPort, _, _ := server.ParseAddress()

	cmd := fmt.Sprintf(
		ruokCommandTemplate,
		ruokTimeout,
		ssh.Quote(host),
		ssh.Quote(clientPort),
	)

	return ssh.RunOutput(server.Host(), cmd)
}

func serverStopped(server topology.ZKServer) (bool, error) {
	output, err := runRuok(server)

	// If the command succeeded, it means the ZooKeeper is still running and accepting connections.
	if err == nil {
		return false, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) &&
		exitErr.ExitCode() == exitNCFailed &&
		strings.Contains(output, "Connection refused") {
		return true, nil
	}

	detail := strings.TrimSpace(output)
	if detail != "" {
		return false, fmt.Errorf(
			"cannot check ZooKeeper myid=%d on %s: %s;\n"+
				"check SSH access, nc availability, and network connectivity: %w",
			server.MyID, server.Host(), detail, err,
		)
	}

	return false, fmt.Errorf(
		"cannot check ZooKeeper myid=%d on %s;\n"+
			"check SSH access and network connectivity: %w",
		server.MyID, server.Host(), err,
	)
}
