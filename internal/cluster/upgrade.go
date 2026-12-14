package cluster

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

var versionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*(-E)?$`)

const enterpriseVersionSuffix = "-E"

func Upgrade(
	serviceCode string,
	version string,
	nodeAddresses []string,
	groupNames []string,
	all bool,
) error {
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("invalid version %q; use a form like 1.16.1 or 0.12.1-E", version)
	}

	meta, topo, edition, err := loadCluster(serviceCode)
	if err != nil {
		return err
	}
	if versionEdition(version) != edition {
		return fmt.Errorf(
			"version %s is for the %s edition but Arcus cluster %q is %s; "+
				"changing the edition is not supported",
			version, versionEdition(version), serviceCode, edition,
		)
	}

	targets, err := selectUpgradeTargets(topo, edition, nodeAddresses, groupNames, all)
	if err != nil {
		return err
	}

	fmt.Printf("Checking the running version of %d cache node(s)...\n", len(targets))
	probes := probeCacheServers(targets)
	steps, err := planUpgrade(serviceCode, probes, version)
	if err != nil {
		return err
	}

	var reversed []string
	if edition == topology.EnterpriseEdition {
		reversed = findReversedGroups(steps)
	}

	printUpgradePlan(os.Stdout, serviceCode, edition, version, steps, reversed)

	// Nodes already running the target version may still be recorded with an
	// older one, e.g. after a failed run; record what is running now.
	// meta.yaml is written only after the operator agrees, unless there is
	// nothing else to ask about.
	changing := stepsChangingVersion(steps)
	if len(changing) == 0 && len(reversed) == 0 {
		if err := syncMetaForAlreadyUpgradedNodes(meta, steps, version); err != nil {
			return err
		}
		fmt.Printf("All target cache nodes already run %s. Nothing to change.\n", version)
		return nil
	}

	fmt.Println()
	if !internal.Confirm("Proceed with upgrade? (y/N): ") {
		fmt.Println("Aborted.")
		return nil
	}

	if err := syncMetaForAlreadyUpgradedNodes(meta, steps, version); err != nil {
		return err
	}

	if err := installTargetVersion(changing, topo.Path, version, edition); err != nil {
		return err
	}

	run := &upgrader{
		topo:     topo,
		edition:  edition,
		meta:     meta,
		version:  version,
		reversed: reversed,
	}
	if err := run.upgradeAll(steps); err != nil {
		run.printStopped(os.Stdout, changing, err)
		return err
	}

	fmt.Printf("Arcus cluster %q changed to %s.\n", serviceCode, version)
	return nil
}

func versionEdition(version string) topology.ClusterEdition {
	if strings.HasSuffix(version, enterpriseVersionSuffix) {
		return topology.EnterpriseEdition
	}
	return topology.CommunityEdition
}

func installTargetVersion(
	changing []upgradeStep,
	basePath string,
	version string,
	edition topology.ClusterEdition,
) error {
	if len(changing) == 0 {
		return nil
	}

	localTarPath, err := ensureDownloaded(version, edition)
	if err != nil {
		return err
	}

	servers := make([]topology.CacheServer, len(changing))
	for i, step := range changing {
		servers[i] = step.Server
	}
	if _, err := installServers(servers, basePath, version, localTarPath, edition); err != nil {
		fmt.Println("\nNo cache node was changed. Fix the cause and run the same command again.")
		return err
	}
	return nil
}

func syncMetaForAlreadyUpgradedNodes(
	meta *store.ClusterMeta,
	steps []upgradeStep,
	version string,
) error {
	changed := false
	for _, step := range steps {
		address := step.Server.Address
		if !step.changesVersion() && meta.NodeVersions[address] != version {
			fmt.Printf("%s already runs %s; recording it in meta.yaml (was %s).\n",
				address, version, meta.NodeVersions[address])
			meta.NodeVersions[address] = version
			changed = true
		}
	}

	if !changed {
		return nil
	}
	if err := store.SaveClusterMeta(meta); err != nil {
		return fmt.Errorf("record running versions in meta.yaml: %w", err)
	}
	return nil
}

func selectUpgradeTargets(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	nodeAddresses []string,
	groupNames []string,
	all bool,
) ([]topology.CacheServer, error) {
	if edition == topology.CommunityEdition {
		if len(groupNames) > 0 {
			return nil, fmt.Errorf("--group is not allowed for community cluster")
		}
		if all {
			return topo.Servers, nil
		}
		return pickCacheServers(topo.Servers, nodeAddresses)
	}

	// Enterprise Edition
	if len(nodeAddresses) > 0 {
		return nil, fmt.Errorf("--node is not allowed for enterprise cluster")
	}
	if all {
		groupNames = orderedGroupNames(topo.Servers)
	}
	return pickGroupServers(topo.Servers, groupNames)
}

func pickCacheServers(
	servers []topology.CacheServer,
	addresses []string,
) ([]topology.CacheServer, error) {
	var picked []topology.CacheServer
	seen := map[string]struct{}{}
	for _, address := range addresses {
		if _, ok := seen[address]; ok {
			return nil, fmt.Errorf("--node %q is specified more than once", address)
		}
		seen[address] = struct{}{}

		server, err := pickCacheServer(servers, address)
		if err != nil {
			return nil, err
		}
		picked = append(picked, *server)
	}
	return picked, nil
}

func pickGroupServers(
	servers []topology.CacheServer,
	groupNames []string,
) ([]topology.CacheServer, error) {
	var picked []topology.CacheServer
	seen := map[string]struct{}{}
	for _, name := range groupNames {
		if _, ok := seen[name]; ok {
			return nil, fmt.Errorf("--group %q is specified more than once", name)
		}
		seen[name] = struct{}{}

		group := serversInGroup(servers, name)
		if len(group) == 0 {
			return nil, fmt.Errorf("group %q not found in cluster", name)
		}
		picked = append(picked, masterFirst(group)...)
	}
	return picked, nil
}

func orderedGroupNames(servers []topology.CacheServer) []string {
	var names []string
	seen := map[string]struct{}{}
	for _, server := range servers {
		if _, ok := seen[server.Group.Name]; ok {
			continue
		}
		seen[server.Group.Name] = struct{}{}
		names = append(names, server.Group.Name)
	}
	return names
}
