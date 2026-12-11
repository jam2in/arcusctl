package cluster

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func ScaleOut(serviceCode string, inputPath string) error {
	meta, topo, edition, err := loadCluster(serviceCode)
	if err != nil {
		return err
	}

	plan, err := planScaleOut(topo, meta, edition, inputPath)
	if err != nil {
		return err
	}
	if len(plan.Targets) == 0 {
		fmt.Printf(
			"Nothing to do. Already in Arcus cluster %q: %s.\n",
			serviceCode, strings.Join(plan.AlreadyAdded, ", "),
		)
		return nil
	}

	if err := printScaleOutPlan(topo, edition, plan); err != nil {
		return err
	}
	if !internal.Confirm("Proceed with scale-out? (y/N): ") {
		fmt.Println("Aborted.")
		return nil
	}

	if err := installScaleOutArchives(scaleOutServers(plan.Targets), topo.Path, plan.Version, edition); err != nil {
		return fmt.Errorf("prepare scale-out binaries: %w", err)
	}

	for _, target := range plan.Targets {
		if err := joinScaleOutTarget(topo, edition, plan.Version, target); err != nil {
			return fmt.Errorf(
				"add %s: %w\nfix the cause before rerunning with the same YAML file",
				target.Name, err,
			)
		}
		if err := recordAddedTarget(topo, plan.Version, target); err != nil {
			return err
		}
		fmt.Printf("%s added.\n", target.Name)
	}

	fmt.Printf("Arcus cluster %q scaled out.\n", serviceCode)
	return nil
}

func planScaleOut(
	topo *topology.ClusterTopology,
	meta *store.ClusterMeta,
	edition topology.ClusterEdition,
	inputPath string,
) (scaleOutPlan, error) {
	input, err := topology.LoadClusterScaleOut(inputPath)
	if err != nil {
		return scaleOutPlan{}, fmt.Errorf("load scale-out input %q: %w", inputPath, err)
	}
	if err := input.Validate(); err != nil {
		return scaleOutPlan{}, fmt.Errorf("invalid scale-out input %q: %w", inputPath, err)
	}

	inputEdition, err := input.Edition()
	if err != nil {
		return scaleOutPlan{}, err
	}
	if inputEdition != edition {
		return scaleOutPlan{}, fmt.Errorf(
			"cache nodes in %q are for the %s edition but Arcus cluster %q is %s; "+
				"changing the edition is not supported",
			inputPath, inputEdition, topo.ServiceCode, edition,
		)
	}

	plan, err := selectScaleOutTargets(topo, edition, input.Servers)
	if err != nil {
		return scaleOutPlan{}, err
	}

	plan.Version, err = currentClusterVersion(meta, topo)
	if err != nil {
		return scaleOutPlan{}, err
	}
	return plan, nil
}

func printScaleOutPlan(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	plan scaleOutPlan,
) error {
	servers := scaleOutServers(plan.Targets)
	before := len(topo.Servers)
	fmt.Printf(
		"Arcus cluster %q will be scaled out "+
			"(edition: %s, cache nodes: %d -> %d, version: %s)\n\n",
		topo.ServiceCode, edition, before, before+len(servers), plan.Version,
	)

	installPath := memcachedInstallPath(topo.Path, plan.Version)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	if edition == topology.EnterpriseEdition {
		fmt.Fprint(w, "GROUP\tROLE\t")
	}
	fmt.Fprintln(w, "ADDRESS\tDIRECTORY\tACTION")
	for _, server := range servers {
		if edition == topology.EnterpriseEdition {
			fmt.Fprintf(w, "%s\t%s\t", server.Group.Name, server.Group.Role)
		}
		fmt.Fprintf(w, "%s\t%s\tadd\n", server.Address, installPath)
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("print scale-out plan: %w", err)
	}

	fmt.Println()
	if len(plan.AlreadyAdded) > 0 {
		fmt.Printf("Already added, skipping %s.\n\n", strings.Join(plan.AlreadyAdded, ", "))
	}
	fmt.Println(
		"Attention: adding cache nodes redistributes keys and can cause cache " +
			"misses. Targets are added without a wait between them.",
	)
	fmt.Println()

	return nil
}

func installScaleOutArchives(
	servers []topology.CacheServer,
	topoPath string,
	version string,
	edition topology.ClusterEdition,
) error {
	localTarPath, err := ensureDownloaded(version, edition)
	if err != nil {
		return err
	}

	_, err = installServers(servers, topoPath, version, localTarPath, edition)
	return err
}

func joinScaleOutTarget(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	version string,
	target scaleOutTarget,
) error {
	if err := registerJoiningZNodes(topo, edition, target); err != nil {
		return err
	}
	if err := startScaleOutTarget(topo, edition, version, target); err != nil {
		return err
	}
	return waitScaleOutTargetReady(topo, edition, target)
}

func startScaleOutTarget(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	version string,
	target scaleOutTarget,
) error {
	for _, server := range target.Servers {
		if err := startServerIfNotRunning(topo, version, server); err != nil {
			return err
		}
		// The start command returns before the cache node joins cache_list. Let the
		// master join first so the slave cannot win the initial master election.
		if server.IsMaster() && len(target.Servers) > 1 {
			if err := waitServersJoined(topo, edition, []topology.CacheServer{server}); err != nil {
				return fmt.Errorf("wait for master %s to join: %w", server.Address, err)
			}
		}
	}
	return nil
}

func startServerIfNotRunning(
	topo *topology.ClusterTopology,
	version string,
	server topology.CacheServer,
) error {
	pidFile := pidFilePath(server.Address, topo.Path, version)
	running, err := processRunning(server.Host(), pidFile)
	if err != nil {
		return err
	}
	if running {
		// A previous attempt may have started this node before a later step failed.
		fmt.Printf("  %s: process already running, checking readiness\n", server.Address)
		return nil
	}
	return startServer(server, topo, version)
}

func waitServersJoined(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	servers []topology.CacheServer,
) error {
	const description = "new cache nodes to join cache_list"
	return waitUntil(description, nodeReadyTimeout, func() (string, error) {
		list, err := readCacheList(topo, edition)
		if err != nil {
			return err.Error(), nil
		}
		return notJoinedReason(list, servers), nil
	})
}

func waitScaleOutTargetReady(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	target scaleOutTarget,
) error {
	if err := waitServersJoined(topo, edition, target.Servers); err != nil {
		return err
	}

	if len(target.Servers) == 1 {
		return nil
	}

	master, slave := target.Servers[0], target.Servers[1]
	if slave.IsMaster() {
		master, slave = slave, master
	}
	return waitGroupRoles("replication sync", replicationSyncTimeout, master, slave)
}

func recordAddedTarget(
	topo *topology.ClusterTopology,
	version string,
	target scaleOutTarget,
) error {
	notRecorded := func(err error) error {
		return fmt.Errorf(
			"%s joined Arcus cluster %q, but saving it failed: %w\n"+
				"check 'arcusctl cluster status %s', fix the cause and "+
				"rerun scale-out with the same YAML file",
			target.Name, topo.ServiceCode, err, topo.ServiceCode,
		)
	}

	// meta.yml first: topology.yml never lists a cache node without its version.
	meta, err := store.LoadClusterMeta(topo.ServiceCode)
	if err != nil {
		return notRecorded(fmt.Errorf("load stored meta of %q: %w", topo.ServiceCode, err))
	}
	for _, server := range target.Servers {
		meta.NodeVersions[server.Address] = version
	}
	if err := store.SaveClusterMeta(meta); err != nil {
		return notRecorded(fmt.Errorf("save stored meta of %q: %w", topo.ServiceCode, err))
	}

	stored, err := store.LoadClusterTopology(topo.ServiceCode)
	if err != nil {
		return notRecorded(fmt.Errorf("load stored topology of %q: %w", topo.ServiceCode, err))
	}
	stored.Servers = append(stored.Servers, target.Servers...)
	if err := store.SaveClusterTopology(topo.ServiceCode, stored); err != nil {
		return notRecorded(fmt.Errorf("save stored topology of %q: %w", topo.ServiceCode, err))
	}

	topo.Servers = append(topo.Servers, target.Servers...)
	return nil
}
