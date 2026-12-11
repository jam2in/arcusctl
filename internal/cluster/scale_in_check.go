package cluster

import (
	"fmt"
	"slices"

	"github.com/jam2in/arcusctl/internal/ssh"
	"github.com/jam2in/arcusctl/internal/topology"
)

// A scale-in target is one community cache node or one enterprise replication group.
type scaleInTarget struct {
	Name    string
	Servers []topology.CacheServer
}

type scaleInPlan struct {
	Targets        []scaleInTarget
	AlreadyRemoved []string
	CacheList      cacheList
	Unreachable    map[string]bool
}

func planScaleIn(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	nodes, groups []string,
) (scaleInPlan, error) {
	plan, err := selectScaleInTargets(topo, edition, nodes, groups)
	if err != nil {
		return scaleInPlan{}, err
	}

	plan.CacheList, err = readCacheList(topo, edition)
	if err != nil {
		return scaleInPlan{}, err
	}
	servers := scaleInServers(plan.Targets)
	plan.Unreachable = make(map[string]bool)
	for _, host := range distinctHosts(servers) {
		reachable, err := ssh.Reachable(host)
		if err != nil {
			return scaleInPlan{}, err
		}
		plan.Unreachable[host] = !reachable
	}
	if err := checkUnreachableNotListed(servers, plan.CacheList, plan.Unreachable); err != nil {
		return scaleInPlan{}, err
	}

	return plan, nil
}

func selectScaleInTargets(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	nodeAddresses, groupNames []string,
) (scaleInPlan, error) {
	flag, names := "--node", nodeAddresses
	if edition == topology.CommunityEdition && len(groupNames) > 0 {
		return scaleInPlan{}, fmt.Errorf("--group is not allowed for community cluster")
	}
	if edition == topology.EnterpriseEdition {
		if len(nodeAddresses) > 0 {
			return scaleInPlan{}, fmt.Errorf("--node is not allowed for enterprise cluster")
		}
		flag, names = "--group", groupNames
	}
	var plan scaleInPlan
	removing := 0
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			return scaleInPlan{}, fmt.Errorf("%s: %q is given more than once", flag, name)
		}
		seen[name] = true

		servers := serversNamed(topo.Servers, edition, name)
		if len(servers) == 0 {
			plan.AlreadyRemoved = append(plan.AlreadyRemoved, name)
			continue
		}

		plan.Targets = append(plan.Targets, scaleInTarget{Name: name, Servers: servers})
		removing += len(servers)
	}
	if removing == len(topo.Servers) {
		return scaleInPlan{}, fmt.Errorf(
			"cannot remove every cache node; "+
				"use 'arcusctl cluster delete %s' to remove the cluster",
			topo.ServiceCode,
		)
	}

	return plan, nil
}

func scaleInServers(targets []scaleInTarget) []topology.CacheServer {
	var servers []topology.CacheServer
	for _, target := range targets {
		servers = append(servers, target.Servers...)
	}
	return servers
}

// A node we cannot stop must already have left cache_list.
func checkUnreachableNotListed(
	servers []topology.CacheServer,
	list cacheList,
	unreachable map[string]bool,
) error {
	for _, server := range servers {
		_, listed := list.Nodes[server.Address]
		if listed && unreachable[server.Host()] {
			return fmt.Errorf(
				"cache node %s cannot be reached over SSH but is still in cache_list; "+
					"restore SSH access to %s and retry",
				server.Address, server.Host(),
			)
		}
	}
	return nil
}

func topologyWithout(topo *topology.ClusterTopology, addresses []string) *topology.ClusterTopology {
	remaining := *topo
	servers := slices.Clone(topo.Servers)
	remaining.Servers = slices.DeleteFunc(servers, func(server topology.CacheServer) bool {
		return slices.Contains(addresses, server.Address)
	})
	return &remaining
}
