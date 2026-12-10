package zk

import (
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/ssh"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

const (
	scaleInRerunHint = "completed steps are not rolled back; " +
		"fix the cause and rerun the same command to continue"
)

func ScaleIn(ensembleName string, myIDs []int, purge bool) error {
	if err := validateNodeIDs(myIDs); err != nil {
		return err
	}

	meta, topo, err := loadEnsemble(ensembleName)
	if err != nil {
		return err
	}

	plan, err := prepareScaleIn(topo, myIDs)
	if err != nil {
		return err
	}
	if len(plan.Targets) == 0 {
		fmt.Printf("Nothing to do: myid %v are already removed from ZooKeeper ensemble %q.\n",
			plan.AlreadyRemoved, ensembleName)
		return nil
	}

	printScaleInPlan(topo, plan, purge)
	if !internal.Confirm("Proceed with scale-in? (y/N): ") {
		fmt.Println("Aborted.")
		return nil
	}

	if err := removeMembers(topo, plan); err != nil {
		return fmt.Errorf("%w\n%s", err, scaleInRerunHint)
	}
	if err := stopServers(topo, meta.Version, plan); err != nil {
		return fmt.Errorf("%w\n%s", err, scaleInRerunHint)
	}
	if err := cleanupServers(topo, plan, purge); err != nil {
		return fmt.Errorf("%w\n%s", err, scaleInRerunHint)
	}
	if purge {
		if err := removeEmptiedInstallations(topo, meta.Version, plan); err != nil {
			return err
		}
	}

	fmt.Printf("ZooKeeper ensemble %q scaled in.\n", ensembleName)
	printServiceCodeNotice(plan)
	return nil
}

func prepareScaleIn(topo *topology.ZKTopology, myIDs []int) (scaleInPlan, error) {
	membership, err := readMembership(topo.Servers)
	if err != nil {
		return scaleInPlan{}, err
	}
	probes := probeServers(topo.Servers)

	unreachable := map[string]bool{}
	for _, server := range topo.Servers {
		if !slices.Contains(myIDs, server.MyID) {
			continue
		}
		if _, checked := unreachable[server.Host()]; checked {
			continue
		}
		reachable, err := ssh.Reachable(server.Host())
		if err != nil {
			return scaleInPlan{}, err
		}
		unreachable[server.Host()] = !reachable
	}

	return checkScaleIn(topo.Servers, membership, probes, unreachable, myIDs)
}

func printScaleInPlan(topo *topology.ZKTopology, plan scaleInPlan, purge bool) {
	fmt.Printf(
		"ZooKeeper ensemble %q will be scaled in (servers: %d -> %d)\n\n",
		topo.Name, len(topo.Servers), len(topo.Servers)-len(plan.Targets),
	)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "MYID\tHOST\tPORTS\tMODE\tACTION")
	for _, target := range plan.Targets {
		host, clientPort, quorumPort, electionPort := target.Server.ParseAddress()
		ports := fmt.Sprintf("%s/%s/%s", clientPort, quorumPort, electionPort)

		action := "remove"
		if !target.InMembership {
			action = "cleanup"
		}
		if target.Unreachable {
			action += " (unreachable)"
		}

		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", target.Server.MyID, host, ports, target.Mode, action)
	}
	w.Flush()

	fmt.Println()
	for _, target := range plan.Targets {
		switch {
		case target.Unreachable:
			fmt.Printf(
				"Warning: %s cannot be reached over SSH; myid=%d is removed without being stopped or cleaned up.\n"+
					"         When %s is back, stop the server and remove its files there manually.\n",
				target.Server.Host(), target.Server.MyID, target.Server.Host(),
			)
		case target.InMembership && target.Mode == "leader":
			fmt.Printf(
				"Warning: the leader (myid=%d) will be removed; a leader election will occur.\n",
				target.Server.MyID,
			)
		case target.InMembership && target.Mode == "-":
			fmt.Printf(
				"Note: myid=%d did not answer on its client port; it is removed as not serving.\n",
				target.Server.MyID,
			)
		}
	}
	if purge {
		fmt.Println("--purge will delete the configuration and data directories of the removed servers,")
		fmt.Println("and the installation directory on hosts with no server left unless another ensemble uses it.")
	}
	fmt.Println()
}

func removeMembers(topo *topology.ZKTopology, plan scaleInPlan) error {
	if len(plan.Leaving) == 0 {
		return nil
	}

	staying := slices.DeleteFunc(slices.Clone(topo.Servers), func(server topology.ZKServer) bool {
		return slices.ContainsFunc(plan.Targets, func(target scaleInTarget) bool {
			return target.Server.MyID == server.MyID
		})
	})

	fmt.Printf("Removing myid %v from the ensemble membership...\n", plan.Leaving)
	reconfigErr := reconfigRemove(staying, plan.Leaving, plan.ConfigVersion)

	// The reconfig may be committed even when it returns an error,
	// so the membership read afterwards decides the result.
	membership, err := waitForMembership(staying)
	if err != nil {
		return errors.Join(
			fmt.Errorf("cannot confirm whether myid %v left the ensemble membership;\n"+
				"check the ensemble with arcusctl zk status %s", plan.Leaving, topo.Name),
			reconfigErr,
			err,
		)
	}

	var stillMembers []int
	for _, myID := range plan.Leaving {
		if _, ok := membership.Members[myID]; ok {
			stillMembers = append(stillMembers, myID)
		}
	}
	if len(stillMembers) > 0 {
		return errors.Join(
			fmt.Errorf("myid %v are still in the ensemble membership;\n"+
				"check the ensemble with arcusctl zk status %s", stillMembers, topo.Name),
			reconfigErr,
		)
	}

	return nil
}

func stopServers(topo *topology.ZKTopology, version string, plan scaleInPlan) error {
	for _, target := range plan.Targets {
		if target.Unreachable {
			continue
		}
		if err := stopServer(target.Server, topo.Path, topo.Name, version); err != nil {
			return err
		}
	}

	for _, target := range plan.Targets {
		if target.Unreachable {
			continue
		}
		if err := waitUntilStopped(target.Server); err != nil {
			return err
		}
	}

	return nil
}

func cleanupServers(
	topo *topology.ZKTopology,
	plan scaleInPlan,
	purge bool,
) error {
	for _, target := range plan.Targets {
		server := target.Server

		if purge && !target.Unreachable {
			fmt.Printf("Removing files on %s (myid=%d)...\n", server.Host(), server.MyID)
			if err := removeHostFiles(server.Host(), []topology.ZKServer{server}, topo.Path, topo.Name); err != nil {
				return err
			}
		}

		stored, err := store.LoadZKTopology(topo.Name)
		if err != nil {
			return fmt.Errorf("load stored topology of %q: %w", topo.Name, err)
		}
		stored.Servers = slices.DeleteFunc(stored.Servers, func(s topology.ZKServer) bool {
			return s.MyID == server.MyID
		})
		if err := store.SaveZKTopology(topo.Name, stored); err != nil {
			return fmt.Errorf("save stored topology of %q: %w", topo.Name, err)
		}

		fmt.Printf("ZooKeeper server %s (myid=%d) removed.\n", server.Host(), server.MyID)
	}

	return nil
}

func removeEmptiedInstallations(
	topo *topology.ZKTopology,
	version string,
	plan scaleInPlan,
) error {
	emptied := emptiedHosts(topo.Servers, plan.Targets)

	var servers []topology.ZKServer
	var hosts []string

	for _, target := range plan.Targets {
		host := target.Server.Host()
		if !slices.Contains(emptied, host) || target.Unreachable {
			continue
		}

		servers = append(servers, target.Server)
		if !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}

	// FIXME: removeInstallationDirs takes a whole ZKTopology and a separate ensemble name,
	// though it only needs the path and hosts; this builds a partial topology to fit it.
	emptiedTopo := &topology.ZKTopology{
		Name:    topo.Name,
		Path:    topo.Path,
		Servers: servers,
	}
	if err := removeInstallationDirs(topo.Name, emptiedTopo, version); err != nil {
		return fmt.Errorf("the servers are removed, but removing %s failed;\n"+
			"rerunning does not retry this step, so remove it manually on %s unless another ensemble uses it: %w",
			zkInstallPath(topo.Path, version), strings.Join(hosts, ", "), err)
	}

	return nil
}

func printServiceCodeNotice(plan scaleInPlan) {
	var removed []topology.ZKServer
	var addresses []string
	for _, target := range plan.Targets {
		host, clientPort, _, _ := target.Server.ParseAddress()
		removed = append(removed, target.Server)
		addresses = append(addresses, net.JoinHostPort(host, clientPort))
	}

	fmt.Printf("\nUpdate the ZooKeeper address of every Arcus cluster that lists %s.\n",
		strings.Join(addresses, ", "))

	zooKeeperByServiceCode, err := loadClusterZooKeepers()
	if err != nil {
		fmt.Printf("Could not check which deployed Arcus clusters use them: %v\n", err)
		return
	}

	serviceCodes := serviceCodesUsing(zooKeeperByServiceCode, removed)
	if len(serviceCodes) == 0 {
		fmt.Println("No Arcus cluster deployed by arcusctl uses them.")
		return
	}
	fmt.Println("Arcus clusters deployed by arcusctl that use them:")
	for _, serviceCode := range serviceCodes {
		fmt.Printf("  - %s\n", serviceCode)
	}
}

func loadClusterZooKeepers() (map[string]string, error) {
	serviceCodes, err := store.ListCluster()
	if err != nil {
		return nil, fmt.Errorf("list Arcus clusters: %w", err)
	}

	zooKeeperByServiceCode := map[string]string{}
	for _, serviceCode := range serviceCodes {
		clusterTopo, err := store.LoadClusterTopology(serviceCode)
		if err != nil {
			return nil, fmt.Errorf("load topology of Arcus cluster %q: %w", serviceCode, err)
		}
		zooKeeperByServiceCode[serviceCode] = clusterTopo.ZooKeeper
	}

	return zooKeeperByServiceCode, nil
}
