package cluster

import (
	"fmt"
	"path"
	"reflect"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func planScaleOut(topo *topology.ClusterTopology, additions *topology.ClusterScaleOut, edition topology.ClusterEdition) ([]scaleOutUnit, error) {
	if err := additions.Validate(topo); err != nil {
		return nil, err
	}
	var units []scaleOutUnit
	if edition == topology.CommunityEdition {
		for _, server := range additions.Servers {
			unit := scaleOutUnit{Name: server.Address, Servers: []topology.CacheServer{server}}
			for _, existing := range topo.Servers {
				if existing.Address != server.Address {
					continue
				}
				if !sameScaleOutServer(existing, server) {
					return nil, fmt.Errorf("cache node %s already exists with different settings", server.Address)
				}
				unit.AlreadyAdded = true
			}
			units = append(units, unit)
		}
		return units, nil
	}
	for _, name := range orderedGroupNames(additions.Servers) {
		servers := masterFirst(serversInGroup(additions.Servers, name))
		existing := serversInGroup(topo.Servers, name)
		unit := scaleOutUnit{Name: "group " + name, Servers: servers}
		if len(existing) > 0 {
			if len(existing) != len(servers) {
				return nil, fmt.Errorf("replication group %q already exists with different members; only new groups can be added", name)
			}
			for _, server := range servers {
				found := false
				for _, old := range existing {
					found = found || sameScaleOutServer(old, server)
				}
				if !found {
					return nil, fmt.Errorf("replication group %q already exists with different settings", name)
				}
			}
			unit.AlreadyAdded = true
		} else {
			for _, server := range servers {
				for _, old := range topo.Servers {
					if old.Address == server.Address {
						return nil, fmt.Errorf("cache node %s already belongs to group %q", server.Address, old.Group.Name)
					}
				}
			}
		}
		units = append(units, unit)
	}
	return units, nil
}

func sameScaleOutServer(a, b topology.CacheServer) bool {
	// An omitted config and an empty config have the same effective options.
	options := func(c *topology.CacheConfig) string {
		if c == nil {
			return ""
		}
		return c.Options
	}
	return a.Address == b.Address && reflect.DeepEqual(a.Group, b.Group) && options(a.Config) == options(b.Config)
}

func scaleOutTargets(units []scaleOutUnit) []topology.CacheServer {
	var targets []topology.CacheServer
	for _, unit := range units {
		if !unit.AlreadyAdded {
			targets = append(targets, unit.Servers...)
		}
	}
	return targets
}

func scaleOutVersion(meta *store.ClusterMeta, topo *topology.ClusterTopology, edition topology.ClusterEdition) (string, error) {
	var version string
	for _, server := range topo.Servers {
		v := meta.NodeVersions[server.Address]
		if !versionPattern.MatchString(v) || versionEdition(v) != edition {
			return "", fmt.Errorf("invalid recorded version %q for %s; repair meta.yml before scale-out", v, server.Address)
		}
		if version != "" && version != v {
			return "", fmt.Errorf("existing cache nodes have mixed versions; use 'cluster upgrade' to align all versions before scale-out")
		}
		version = v
	}
	if version == "" {
		return "", fmt.Errorf("no existing cache nodes from which to select the scale-out version")
	}
	return version, nil
}

func scaleOutMembershipReason(list cacheList, servers []topology.CacheServer, edition topology.ClusterEdition) string {
	if list.Unregistered {
		return "cluster is not registered in ZooKeeper"
	}
	for _, server := range servers {
		node, found := list.Nodes[server.Address]
		if !found {
			return server.Address + " is not in cache_list"
		}
		if edition == topology.EnterpriseEdition && (node.Group != server.Group.Name || node.Role != server.Group.Role) {
			return fmt.Sprintf("%s has group %s, role %s; expected group %s, role %s", server.Address, node.Group, node.Role, server.Group.Name, server.Group.Role)
		}
	}
	return ""
}

// scaleOutZNodes lists the ZNodes registerZNodes creates for the unit alone;
// cache_list and client_list of the service code are shared with existing nodes.
func scaleOutZNodes(topo *topology.ClusterTopology, edition topology.ClusterEdition, unit scaleOutUnit) []string {
	root := rootForEdition(edition)
	var zpaths []string
	for _, server := range unit.Servers {
		zpaths = append(zpaths, path.Join(root, internal.ZPATH_CACHE_SERVER_MAPPING, server.Address, mappingNodeName(topo, server, edition)))
	}
	if edition == topology.EnterpriseEdition {
		zpaths = append(zpaths, path.Join(root, internal.ZPATH_GROUP_LIST, topo.ServiceCode, unit.Servers[0].Group.Name))
	}
	return zpaths
}
