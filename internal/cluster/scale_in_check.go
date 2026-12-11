package cluster

import (
	"fmt"
	"slices"

	"github.com/jam2in/arcusctl/internal/topology"
)

func selectScaleInTargets(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	nodeAddresses []string,
	groupNames []string,
) ([]scaleInTarget, error) {
	servers, err := selectUpgradeTargets(topo, edition, nodeAddresses, groupNames, false)
	if err != nil {
		return nil, err
	}
	if len(servers) == 0 {
		return nil, fmt.Errorf("specify --node or --group")
	}
	if len(servers) == len(topo.Servers) {
		return nil, fmt.Errorf("cannot remove every cache node; use 'arcusctl cluster delete %s' to remove the cluster", topo.ServiceCode)
	}

	if edition == topology.CommunityEdition {
		var targets []scaleInTarget
		for _, server := range servers {
			targets = append(targets, scaleInTarget{Name: server.Address, Servers: []topology.CacheServer{server}})
		}
		return targets, nil
	}

	var targets []scaleInTarget
	for _, name := range groupNames {
		targets = append(targets, scaleInTarget{Name: name, Servers: slaveFirst(serversInGroup(topo.Servers, name))})
	}
	return targets, nil
}

// The pid file path depends on the recorded version; without it the stop check
// would look at the wrong path and pass while the cache node still runs.
func checkRecordedVersions(topo *topology.ClusterTopology, nodeVersions map[string]string) error {
	for _, server := range topo.Servers {
		if version := nodeVersions[server.Address]; !versionPattern.MatchString(version) {
			return fmt.Errorf("invalid version %q recorded for %s in meta.yml; fix meta.yml before scale-in", version, server.Address)
		}
	}
	return nil
}

// liveSlaveFirst orders a group by its roles in cache_list, which differ from
// the topology after a failover. A cache node missing from cache_list goes first.
func liveSlaveFirst(servers []topology.CacheServer, list cacheList) []topology.CacheServer {
	rank := func(server topology.CacheServer) int {
		node, listed := list.Nodes[server.Address]
		switch {
		case !listed:
			return 0
		case node.Role == "master":
			return 2
		default:
			return 1
		}
	}

	ordered := slices.Clone(servers)
	slices.SortStableFunc(ordered, func(a, b topology.CacheServer) int {
		return rank(a) - rank(b)
	})
	return ordered
}

func topologyWithout(topo *topology.ClusterTopology, target scaleInTarget) *topology.ClusterTopology {
	leaving := addressesOf(target.Servers)
	remaining := *topo
	remaining.Servers = slices.DeleteFunc(slices.Clone(topo.Servers), func(server topology.CacheServer) bool {
		return slices.Contains(leaving, server.Address)
	})
	return &remaining
}

func addressesOf(servers []topology.CacheServer) []string {
	var addresses []string
	for _, server := range servers {
		addresses = append(addresses, server.Address)
	}
	return addresses
}
