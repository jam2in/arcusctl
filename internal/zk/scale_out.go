package zk

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

const (
	joinerCheckAttempts = 30
	joinerCheckInterval = time.Second
)

func ScaleOut(ensembleName string, inputPath string) error {
	meta, topo, err := loadStoredEnsemble(ensembleName)
	if err != nil {
		return err
	}

	plan, err := prepareScaleOut(topo, inputPath)
	if err != nil {
		return err
	}
	if len(plan.Targets) == 0 {
		fmt.Printf("Nothing to do. Servers %v are already in ZooKeeper ensemble %q.\n",
			plan.AlreadyAdded, ensembleName)
		return nil
	}

	if err := printScaleOutPlan(topo, meta.Version, plan); err != nil {
		return err
	}
	if !internal.Confirm("Proceed with scale-out? (y/N): ") {
		fmt.Println("Aborted.")
		return nil
	}

	if err := installScaleOutArchives(plan.Targets, topo.Path, meta.Version); err != nil {
		return fmt.Errorf("prepare scale-out binaries: %w", err)
	}

	membership, err := readMembership(topo.Servers)
	if err != nil {
		return err
	}
	if membership.Version != plan.ConfigVersion {
		return fmt.Errorf(
			"ZooKeeper ensemble %q changed after planning (config version %x -> %x); rerun scale-out",
			ensembleName, plan.ConfigVersion, membership.Version,
		)
	}
	if err := checkScaleOutMembership(topo.Servers, membership); err != nil {
		return err
	}

	previousServers := slices.Clone(topo.Servers)
	for _, server := range plan.Targets {
		membership, err = joinScaleOutServer(topo, server, meta.Version, membership)
		if err != nil {
			host, port, _, _ := server.ParseAddress()
			return fmt.Errorf(
				"add myid=%d (%s): %w\nfix the cause before rerunning with the same YAML file",
				server.MyID, net.JoinHostPort(host, port), err,
			)
		}
		if err := recordAddedServer(topo, server, membership); err != nil {
			return err
		}
		fmt.Printf("ZooKeeper server %s (myid=%d) added.\n", server.Host(), server.MyID)
	}

	fmt.Printf("ZooKeeper ensemble %q scaled out.\n", ensembleName)
	printScaleOutServiceCodeNotice(previousServers, topo.Servers)
	return nil
}

func prepareScaleOut(
	topo *topology.ZKTopology,
	inputPath string,
) (scaleOutPlan, error) {
	input, err := topology.LoadZKScaleOut(inputPath)
	if err != nil {
		return scaleOutPlan{}, fmt.Errorf("load scale-out input %q: %w", inputPath, err)
	}
	if err := input.Validate(); err != nil {
		return scaleOutPlan{}, fmt.Errorf("invalid scale-out input %q: %w", inputPath, err)
	}

	membership, err := readMembership(topo.Servers)
	if err != nil {
		return scaleOutPlan{}, err
	}

	return checkScaleOut(topo.Servers, input.Servers, membership)
}

func printScaleOutPlan(
	topo *topology.ZKTopology,
	version string,
	plan scaleOutPlan,
) error {
	fmt.Printf("ZooKeeper ensemble %q will be scaled out (version: %s)\n\n", topo.Name, version)

	installPath := zkInstallPath(topo.Path, version)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "MYID\tHOST\tPORTS\tINSTALL PATH\tACTION")
	for _, server := range plan.Targets {
		host, clientPort, quorumPort, electionPort := server.ParseAddress()
		ports := fmt.Sprintf("%s/%s/%s", clientPort, quorumPort, electionPort)

		fmt.Fprintf(w, "%d\t%s\t%s\t%s\tadd\n", server.MyID, host, ports, installPath)
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("print scale-out plan: %w", err)
	}

	fmt.Println()
	if len(plan.AlreadyAdded) > 0 {
		fmt.Printf("Already added, skipping myid %v.\n\n", plan.AlreadyAdded)
	}

	return nil
}

func installScaleOutArchives(
	servers []topology.ZKServer,
	topoPath string,
	version string,
) error {
	localTarPath, err := ensureDownloaded(version)
	if err != nil {
		return err
	}

	archiveInstalled := map[string]bool{}
	for _, server := range servers {
		host := server.Host()
		if archiveInstalled[host] {
			continue
		}

		fmt.Printf("Preparing ZooKeeper binaries on %s...\n", host)
		if err := installArchive(host, topoPath, version, localTarPath); err != nil {
			return err
		}
		archiveInstalled[host] = true
	}

	return nil
}

func configureJoiner(
	server topology.ZKServer,
	topo *topology.ZKTopology,
	membership membershipSnapshot,
) error {
	config := mergeServerConfig(topo, server.Config)
	server.Config = &config

	dynamicConfig := buildJoinerDynamicConfig(membership, server)
	return configureServer(server, topo, dynamicConfig)
}

func startJoiner(
	server topology.ZKServer,
	topo *topology.ZKTopology,
	version string,
	membership membershipSnapshot,
) error {
	stopped, err := serverStopped(server)
	if err != nil {
		return err
	}
	if !stopped {
		return nil
	}

	if err := configureJoiner(server, topo, membership); err != nil {
		return fmt.Errorf("configure joiner: %w", err)
	}

	return startServer(server, topo.Path, topo.Name, version)
}

func checkJoinerConfig(
	conf confResult,
	myID int,
	dataDir string,
) error {
	if conf.ServerID != myID {
		return fmt.Errorf("conf reports serverId=%d, want %d", conf.ServerID, myID)
	}

	wantDataDir := path.Join(dataDir, "version-2")
	if path.Clean(conf.DataDir) != wantDataDir {
		return fmt.Errorf("conf reports dataDir=%q, want %q", conf.DataDir, wantDataDir)
	}

	return nil
}

func waitForJoinerConf(
	server topology.ZKServer,
	topo *topology.ZKTopology,
) error {
	host, port, _, _ := server.ParseAddress()
	addr := net.JoinHostPort(host, port)

	config := mergeServerConfig(topo, server.Config)
	dataDir := zkNodeDataPath(config.DataDir, server.MyID)

	var lastErr error
	for attempt := range joinerCheckAttempts {
		if attempt > 0 {
			time.Sleep(joinerCheckInterval)
		}

		conf, err := requestConf(addr)
		if err != nil {
			lastErr = err
			continue
		}
		if err := checkJoinerConfig(conf, server.MyID, dataDir); err != nil {
			return fmt.Errorf("check joiner at %s: %w", addr, err)
		}
		return nil
	}

	return fmt.Errorf("read conf from joiner myid=%d at %s: %w", server.MyID, addr, lastErr)
}

func checkJoinerMembership(
	server topology.ZKServer,
	expected membershipSnapshot,
) error {
	actual, err := readMembership([]topology.ZKServer{server})
	if err != nil {
		return fmt.Errorf("read membership from joiner myid=%d: %w", server.MyID, err)
	}

	if actual.Version != expected.Version {
		return fmt.Errorf("joiner myid=%d reports config version %x, want %x",
			server.MyID, actual.Version, expected.Version)
	}
	if !maps.Equal(actual.Members, expected.Members) {
		return fmt.Errorf("joiner myid=%d reports different ensemble membership", server.MyID)
	}

	return nil
}

func addMember(
	topo *topology.ZKTopology,
	server topology.ZKServer,
	version int64,
) (membershipSnapshot, error) {
	fmt.Printf("Adding myid=%d to the ensemble membership...\n", server.MyID)
	reconfigErr := reconfigAdd(topo.Servers, server, version)

	membership, err := waitForMembership(topo.Servers)
	if err == nil {
		added, ok := membership.Members[server.MyID]
		if ok && added.matchesServer(server) && membership.Version > version {
			return membership, nil
		}
	}

	return membershipSnapshot{}, errors.Join(
		fmt.Errorf(
			"cannot confirm whether myid=%d was added to the ensemble membership;\n"+
				"check the ensemble with arcusctl zk status %s",
			server.MyID, topo.Name,
		),
		reconfigErr,
		err,
	)
}

func saveAddedServer(
	ensembleName string,
	server topology.ZKServer,
) error {
	stored, err := store.LoadZKTopology(ensembleName)
	if err != nil {
		return fmt.Errorf("load stored topology of %q: %w", ensembleName, err)
	}

	if err := checkScaleOutConflicts(stored.Servers, []topology.ZKServer{server}); err != nil {
		return err
	}
	if slices.ContainsFunc(stored.Servers, func(s topology.ZKServer) bool {
		return s.MyID == server.MyID
	}) {
		return nil
	}

	stored.Servers = append(stored.Servers, server)
	return store.SaveZKTopology(ensembleName, stored)
}

func joinScaleOutServer(
	topo *topology.ZKTopology,
	server topology.ZKServer,
	version string,
	membership membershipSnapshot,
) (membershipSnapshot, error) {
	if err := startJoiner(server, topo, version, membership); err != nil {
		return membershipSnapshot{}, err
	}
	if err := waitForJoinerConf(server, topo); err != nil {
		return membershipSnapshot{}, err
	}
	if err := checkJoinerMembership(server, membership); err != nil {
		return membershipSnapshot{}, err
	}

	return addMember(topo, server, membership.Version)
}

func recordAddedServer(
	topo *topology.ZKTopology,
	server topology.ZKServer,
	membership membershipSnapshot,
) error {
	servers := append(slices.Clone(topo.Servers), server)
	if err := checkScaleOutMembership(servers, membership); err != nil {
		return fmt.Errorf(
			"myid=%d (%s) joined ensemble %q, but membership verification failed before updating topology.yaml: %w",
			server.MyID, server.Address, topo.Name, err,
		)
	}
	if err := saveAddedServer(topo.Name, server); err != nil {
		return fmt.Errorf(
			"myid=%d (%s) joined the ensemble, but updating topology.yaml failed: %w\n"+
				"check 'arcusctl zk status %s' and fix the cause of the error.\n"+
				"If this server is missing from topology.yaml, manually copy its full entry from the input YAML "+
				"under servers, including any config. Then rerun scale-out with the same YAML file",
			server.MyID, server.Address, err, topo.Name,
		)
	}

	topo.Servers = servers
	return nil
}

func printScaleOutServiceCodeNotice(previous, current []topology.ZKServer) {
	fmt.Printf("\nTo use the new servers, update the ZooKeeper address of Arcus clusters using this ensemble to %s.\n",
		clientAddresses(current))

	zooKeeperByServiceCode, err := loadClusterZooKeepers()
	if err != nil {
		fmt.Printf("Could not check which deployed Arcus clusters use this ensemble: %v\n", err)
		return
	}

	serviceCodes := serviceCodesUsing(zooKeeperByServiceCode, previous)
	if len(serviceCodes) == 0 {
		fmt.Println("No Arcus cluster deployed by arcusctl uses this ensemble.")
		return
	}
	fmt.Println("Arcus clusters deployed by arcusctl that use this ensemble:")
	for _, serviceCode := range serviceCodes {
		fmt.Printf("  - %s\n", serviceCode)
	}
}
