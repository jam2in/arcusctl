package cluster

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/go-zookeeper/zk"
	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/ssh"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

const scaleInRerunHint = "completed steps are not rolled back; " +
	"fix the cause and rerun the same command to continue"

func ScaleIn(serviceCode string, nodeAddresses, groupNames []string, purge bool) error {
	meta, topo, edition, err := loadCluster(serviceCode)
	if err != nil {
		return err
	}

	plan, err := planScaleIn(topo, edition, nodeAddresses, groupNames)
	if err != nil {
		return err
	}
	if len(plan.Targets) == 0 {
		fmt.Printf(
			"Nothing to do. Already removed from Arcus cluster %q: %s.\n",
			serviceCode, strings.Join(plan.AlreadyRemoved, ", "),
		)
		return nil
	}

	printScaleInPlan(topo, edition, plan, purge)
	if !internal.Confirm("Proceed with scale-in? (y/N): ") {
		fmt.Println("Aborted.")
		return nil
	}

	if err := stopRemovedServers(topo, meta.NodeVersions, plan); err != nil {
		return fmt.Errorf("%w\n%s", err, scaleInRerunHint)
	}
	if err := waitRemovedLeftCluster(topo, edition, plan); err != nil {
		return fmt.Errorf("%w\n%s", err, scaleInRerunHint)
	}
	if err := unregisterRemovedZNodes(topo, edition, plan); err != nil {
		return fmt.Errorf("%w\n%s", err, scaleInRerunHint)
	}
	if err := recordRemovedTargets(topo, plan); err != nil {
		return fmt.Errorf("%w\n%s", err, scaleInRerunHint)
	}
	if purge {
		if err := purgeUnusedInstallations(topo, meta.NodeVersions, plan); err != nil {
			return err
		}
	}

	fmt.Printf("Arcus cluster %q scaled in.\n", serviceCode)
	return nil
}

func printScaleInPlan(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	plan scaleInPlan,
	purge bool,
) {
	servers := scaleInServers(plan.Targets)
	fmt.Printf(
		"Arcus cluster %q will be scaled in (edition: %s, cache nodes: %d -> %d)\n\n",
		topo.ServiceCode, edition, len(topo.Servers), len(topo.Servers)-len(servers),
	)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	if edition == topology.EnterpriseEdition {
		fmt.Fprint(w, "GROUP\tROLE\t")
	}
	fmt.Fprintln(w, "ADDRESS\tACTION")
	for _, server := range servers {
		if edition == topology.EnterpriseEdition {
			role := plan.CacheList.Nodes[server.Address].Role
			fmt.Fprintf(w, "%s\t%s\t", server.Group.Name, orDash(role))
		}

		action := "remove"
		if plan.Unreachable[server.Host()] {
			action += " (unreachable)"
		}
		fmt.Fprintf(w, "%s\t%s\n", server.Address, action)
	}
	w.Flush()

	fmt.Println()
	if len(plan.AlreadyRemoved) > 0 {
		fmt.Printf("Already removed, skipping %s.\n", strings.Join(plan.AlreadyRemoved, ", "))
	}
	for _, server := range servers {
		_, listed := plan.CacheList.Nodes[server.Address]
		switch {
		case plan.Unreachable[server.Host()]:
			fmt.Printf(
				"Warning: %s cannot be reached over SSH; %s is removed without being "+
					"stopped or cleaned up.\n"+
					"         When %s is back, stop the cache node "+
					"and remove its files there manually.\n",
				server.Host(), server.Address, server.Host(),
			)
		case !listed:
			fmt.Printf(
				"Note: %s is not in cache_list; it is removed as not serving.\n",
				server.Address,
			)
		}
	}
	fmt.Println("Attention: removal redistributes keys and causes cache misses.")
	if edition == topology.EnterpriseEdition {
		fmt.Println("The masters in cache_list are stopped after the other cache nodes.")
	}
	if purge {
		fmt.Println(
			"--purge will delete installation directories that no remaining cache node " +
				"or other cluster uses.",
		)
	}
	fmt.Println()
}

func stopRemovedServers(
	topo *topology.ClusterTopology,
	versions map[string]string,
	plan scaleInPlan,
) error {
	var others, masters []topology.CacheServer
	for _, server := range scaleInServers(plan.Targets) {
		if plan.Unreachable[server.Host()] {
			continue
		}
		if plan.CacheList.Nodes[server.Address].Role == "master" {
			masters = append(masters, server)
		} else {
			others = append(others, server)
		}
	}

	// A master stopped before its slave fails over to the slave.
	for _, servers := range [][]topology.CacheServer{others, masters} {
		for _, server := range servers {
			if err := stopServerIfRunning(server, topo.Path, versions[server.Address]); err != nil {
				return err
			}
		}
		for _, server := range servers {
			if err := waitServerExited(server, topo.Path, versions[server.Address]); err != nil {
				return err
			}
		}
	}
	return nil
}

func stopServerIfRunning(server topology.CacheServer, basePath, version string) error {
	pidFile := pidFilePath(server.Address, basePath, version)

	// A crashed cache node leaves its pid file behind, and the pid in it may
	// now belong to another process; kill only a cache node still running.
	running, err := processRunning(server.Host(), pidFile)
	if err != nil {
		return err
	}
	if !running {
		fmt.Printf("  %s: not running, skipping stop\n", server.Address)
		return nil
	}
	return stopServer(server, basePath, version)
}

func waitServerExited(server topology.CacheServer, basePath, version string) error {
	pidFile := pidFilePath(server.Address, basePath, version)
	return waitUntil(server.Address+" to exit", processExitTimeout, func() (string, error) {
		running, err := processRunning(server.Host(), pidFile)
		if err != nil {
			return "", err
		}
		if running {
			return "process still running", nil
		}
		return "", nil
	})
}

func waitRemovedLeftCluster(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	plan scaleInPlan,
) error {
	conn, err := internal.ConnectZooKeeper(topo.ZooKeeper)
	if err != nil {
		return err
	}
	defer conn.Close()

	return waitUntil("removed cache nodes to leave the cluster", nodeReadyTimeout, func() (string, error) {
		list, err := readCacheListWith(conn, topo, edition)
		if err != nil {
			return err.Error(), nil
		}
		for _, server := range scaleInServers(plan.Targets) {
			if _, listed := list.Nodes[server.Address]; listed {
				return server.Address + " still in cache_list", nil
			}
		}
		if edition != topology.EnterpriseEdition {
			return "", nil
		}
		for _, target := range plan.Targets {
			groupPath := groupListPath(topo, edition, target.Name)
			members, _, err := conn.Children(groupPath)
			if err != nil && !errors.Is(err, zk.ErrNoNode) {
				return fmt.Sprintf("read %s: %v", groupPath, err), nil
			}
			if len(members) > 0 {
				return target.Name + " still has members in group_list", nil
			}
		}
		return "", nil
	})
}

func recordRemovedTargets(topo *topology.ClusterTopology, plan scaleInPlan) error {
	for _, target := range plan.Targets {
		removed := addressesOf(target.Servers)

		// topology.yml first: topology.yml never lists a cache node without its version.
		stored, err := store.LoadClusterTopology(topo.ServiceCode)
		if err != nil {
			return fmt.Errorf("load stored topology of %q: %w", topo.ServiceCode, err)
		}
		if err := store.SaveClusterTopology(topo.ServiceCode, topologyWithout(stored, removed)); err != nil {
			return fmt.Errorf("save stored topology of %q: %w", topo.ServiceCode, err)
		}

		meta, err := store.LoadClusterMeta(topo.ServiceCode)
		if err == nil {
			for _, address := range removed {
				delete(meta.NodeVersions, address)
			}
			err = store.SaveClusterMeta(meta)
		}
		if err != nil {
			return fmt.Errorf(
				"topology.yml is updated, but meta.yml still lists %s; "+
					"remove them from node_versions manually: %w",
				strings.Join(removed, ", "), err,
			)
		}

		fmt.Printf("%s removed.\n", target.Name)
	}

	return nil
}

func purgeUnusedInstallations(
	topo *topology.ClusterTopology,
	versions map[string]string,
	plan scaleInPlan,
) error {
	removing := scaleInServers(plan.Targets)
	remaining := topologyWithout(topo, addressesOf(removing))
	leaving := &topology.ClusterTopology{Path: topo.Path, Servers: removing}

	for _, host := range distinctHosts(removing) {
		if plan.Unreachable[host] {
			continue
		}
		inUse := currentInstallPathOnHost(remaining, versions, host)
		for _, installPath := range currentInstallPathOnHost(leaving, versions, host) {
			if slices.Contains(inUse, installPath) {
				fmt.Printf("Skip removing %s on %s: used by a remaining cache node\n", installPath, host)
				continue
			}
			other, err := sharingCluster(topo.ServiceCode, installPath, host)
			if err != nil {
				return err
			}
			if other != "" {
				fmt.Printf(
					"Skip removing %s on %s: install path is shared with cluster %q\n",
					installPath, host, other,
				)
				continue
			}

			fmt.Printf("Removing %s on %s...\n", installPath, host)
			if err := ssh.Run(host, "rm -rf -- "+ssh.Quote(installPath)); err != nil {
				return fmt.Errorf(
					"the cache nodes are removed, but removing %s on %s failed;\n"+
						"rerunning does not retry this step, so remove it manually "+
						"unless another cluster uses it: %w",
					installPath, host, err,
				)
			}
		}
	}

	return nil
}
