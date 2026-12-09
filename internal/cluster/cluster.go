package cluster

import (
	"slices"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func loadCluster(serviceCode string) (
	*store.ClusterMeta,
	*topology.ClusterTopology,
	topology.ClusterEdition,
	error,
) {
	meta, err := store.LoadClusterMeta(serviceCode)
	if err != nil {
		return nil, nil, "", err
	}

	topo, err := store.LoadClusterTopology(serviceCode)
	if err != nil {
		return nil, nil, "", err
	}

	edition, err := topo.Edition()
	if err != nil {
		return nil, nil, "", err
	}

	return meta, topo, edition, nil
}

func currentInstallPathOnHost(
	topo *topology.ClusterTopology,
	nodeVersions map[string]string,
	host string,
) []string {
	var paths []string
	for _, server := range topo.Servers {
		if server.Host() != host {
			continue
		}

		installPath := memcachedInstallPath(topo.Path, nodeVersions[server.Address])
		if !slices.Contains(paths, installPath) {
			paths = append(paths, installPath)
		}
	}
	return paths
}

func sharingCluster(
	serviceCode string,
	installPath string,
	host string,
) (string, error) {
	registered, err := store.ListCluster()
	if err != nil {
		return "", err
	}

	for _, other := range registered {
		if other == serviceCode {
			continue
		}

		meta, topo, _, err := loadCluster(other)
		if err != nil {
			continue
		}

		if slices.Contains(currentInstallPathOnHost(topo, meta.NodeVersions, host), installPath) {
			return other, nil
		}
	}

	return "", nil
}
