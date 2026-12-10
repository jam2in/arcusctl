package zk

import (
	"fmt"
	"time"

	"github.com/jam2in/arcusctl/internal/ssh"
	"github.com/jam2in/arcusctl/internal/topology"
)

const (
	stopCheckAttempts = 10
	stopCheckInterval = time.Second
)

func Stop(ensembleName string, myID int) error {
	meta, topo, err := loadEnsemble(ensembleName)
	if err != nil {
		return err
	}

	// Stop a specific server if myID is provided
	if myID != 0 {
		server, err := pickServer(topo.Servers, myID)
		if err != nil {
			return err
		}

		if err := stopServer(*server, topo.Path, topo.Name, meta.Version); err != nil {
			return err
		}

		fmt.Printf("ZooKeeper server %s (myid=%d) stopped.\n", server.Host(), server.MyID)
		return nil
	}

	for _, server := range topo.Servers {
		if err := stopServer(server, topo.Path, topo.Name, meta.Version); err != nil {
			return err
		}
	}

	fmt.Printf("ZooKeeper ensemble %q stopped.\n", ensembleName)
	return nil
}

func stopServer(
	server topology.ZKServer,
	topoPath string,
	ensembleName string,
	version string,
) error {
	fmt.Printf("Stopping %s (myid=%d)...\n", server.Host(), server.MyID)

	scriptPath := zkServerScript(topoPath, version)
	configPath := zkConfigPath(topoPath, ensembleName, server.MyID)
	cmd := fmt.Sprintf("%s stop %s", ssh.Quote(scriptPath), ssh.Quote(configPath))
	if err := ssh.Run(server.Host(), cmd); err != nil {
		return fmt.Errorf("stop %s: %w", server.Host(), err)
	}

	return nil
}

func waitUntilStopped(server topology.ZKServer) error {
	for range stopCheckAttempts {
		stopped, err := serverStopped(server)
		if err != nil {
			return err
		}
		if stopped {
			return nil
		}
		time.Sleep(stopCheckInterval)
	}

	return fmt.Errorf(
		"ZooKeeper myid=%d on %s still accepts connections after the stop command;\n"+
			"stop the process on %s manually and rerun the same command",
		server.MyID, server.Host(), server.Host(),
	)
}
