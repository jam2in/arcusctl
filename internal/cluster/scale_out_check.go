package cluster

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

type scaleOutPlan struct {
	Version      string
	Targets      []scaleTarget
	AlreadyAdded []string
}

func selectScaleOutTargets(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	joining []topology.CacheServer,
) (scaleOutPlan, error) {
	stored := addressesOf(topo.Servers)
	var plan scaleOutPlan
	for _, target := range groupScaleOutTargets(joining, edition) {
		existing := slices.Sorted(slices.Values(
			addressesOf(serversNamed(topo.Servers, edition, target.Name)),
		))
		if slices.Equal(existing, slices.Sorted(slices.Values(addressesOf(target.Servers)))) {
			plan.AlreadyAdded = append(plan.AlreadyAdded, target.Name)
			continue
		}
		if len(existing) > 0 {
			return scaleOutPlan{}, fmt.Errorf(
				"replication group %q already exists with cache nodes %s; "+
					"only new groups can be added",
				target.Name, strings.Join(existing, ", "),
			)
		}
		for _, server := range target.Servers {
			if slices.Contains(stored, server.Address) {
				return scaleOutPlan{}, fmt.Errorf(
					"cache node %s for %s is already in Arcus cluster %q",
					server.Address, target.Name, topo.ServiceCode,
				)
			}
		}
		plan.Targets = append(plan.Targets, target)
	}

	return plan, nil
}

func groupScaleOutTargets(
	joining []topology.CacheServer,
	edition topology.ClusterEdition,
) []scaleTarget {
	var targets []scaleTarget
	if edition == topology.CommunityEdition {
		for _, server := range joining {
			targets = append(targets, scaleTarget{
				Name:    server.Address,
				Servers: []topology.CacheServer{server},
			})
		}
		return targets
	}
	for _, name := range orderedGroupNames(joining) {
		servers := serversInGroup(joining, name)
		targets = append(targets, scaleTarget{Name: name, Servers: masterFirst(servers)})
	}
	return targets
}

func currentClusterVersion(
	meta *store.ClusterMeta,
	topo *topology.ClusterTopology,
) (string, error) {
	var version string
	for _, server := range topo.Servers {
		v := meta.NodeVersions[server.Address]
		if version != "" && version != v {
			return "", fmt.Errorf(
				"existing cache nodes have mixed versions; " +
					"use 'cluster upgrade' to align all versions before scale-out",
			)
		}
		version = v
	}
	return version, nil
}

func notJoinedReason(list cacheList, servers []topology.CacheServer) string {
	if list.Unregistered {
		return "cluster is not registered in ZooKeeper"
	}
	for _, server := range servers {
		if _, found := list.Nodes[server.Address]; !found {
			return server.Address + " is not in cache_list"
		}
	}
	return ""
}
