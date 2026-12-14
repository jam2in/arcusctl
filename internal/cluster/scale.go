package cluster

import "github.com/jam2in/arcusctl/internal/topology"

// A scale target is one community cache node or one enterprise replication group.
type scaleTarget struct {
	Name    string
	Servers []topology.CacheServer
}

func targetServers(targets []scaleTarget) []topology.CacheServer {
	var servers []topology.CacheServer
	for _, target := range targets {
		servers = append(servers, target.Servers...)
	}
	return servers
}
